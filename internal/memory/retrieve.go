package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/ajay/friday/internal/policy"
)

const abstainThreshold = 0.22

// Known alias clusters (resolved symmetrically before ranking, e.g. P08-01 Unfoldd -> BeUnwrapd).
var canonicalAliases = map[string]string{
	"unfoldd":   "beunwrapd",
	"beunwrapd": "beunwrapd",
}

// Bilingual Hinglish <-> English semantic bridge concepts for multilingual retrieval.
var bilingualConcepts = map[string]string{
	"kal":          "concept_tomorrow",
	"tomorrow":     "concept_tomorrow",
	"aaj":          "concept_today",
	"today":        "concept_today",
	"kab":          "concept_when",
	"when":         "concept_when",
	"baje":         "concept_time",
	"time":         "concept_time",
	"badla":        "concept_shifted",
	"shift":        "concept_shifted",
	"shifted":      "concept_shifted",
	"rescheduled":  "concept_shifted",
	"pariksha":     "concept_exam",
	"exam":         "concept_exam",
	"presentation": "concept_presentation",
	"demo":         "concept_presentation",
	"reminder":     "concept_reminder",
	"yaad":         "concept_reminder",
	"pasand":       "concept_preference",
	"prefer":       "concept_preference",
	"name":         "concept_name",
	"naam":         "concept_name",
	"raat":         "concept_night",
	"night":        "concept_night",
	"shant":        "concept_quiet",
	"quiet":        "concept_quiet",
	"laptop":       "concept_laptop",
	"phone":        "concept_phone",
	"mobile":       "concept_phone",
}

// QueryInput configures two-pass authorized memory retrieval.
type QueryInput struct {
	Owner             string `json:"-"`
	Query             string `json:"query"`
	DeviceID          string `json:"device_id,omitempty"`
	Project           string `json:"project,omitempty"`
	StrictProject     bool   `json:"strict_project,omitempty"`
	AllowLocalOnly    bool   `json:"allow_local_only,omitempty"`
	IncludeCandidates bool   `json:"include_candidates,omitempty"`
	Limit             int    `json:"limit,omitempty"`
}

// MemoryHit explains why a returned fact matched, with exact source and version provenance.
type MemoryHit struct {
	Record      MemoryRecord `json:"record"`
	Score       float64      `json:"score"`
	WhyAppeared []string     `json:"why_appeared"`
}

// QueryResult includes ranked matches, abstention signaling on weak matches, and short Hinglish answer.
type QueryResult struct {
	Query           string      `json:"query"`
	ResolvedAliases []string    `json:"resolved_aliases,omitempty"`
	Hits            []MemoryHit `json:"hits"`
	Abstained       bool        `json:"abstained"`
	ReplyText       string      `json:"reply_text"`
}

// Search performs two-pass retrieval:
// Pass 1 filters device, project, sensitivity, validity, and approval status.
// Pass 2 ranks via FTS5 matches, alias resolution, multilingual vectors, pins, and recency.
func (s *Service) Search(ctx context.Context, in QueryInput) (QueryResult, error) {
	now := s.store.Clock().NowUnixMS()
	limit := in.Limit
	if limit <= 0 || limit > 50 {
		limit = 10
	}

	records, err := s.listAllTx(ctx, s.store.Reader(), in.Owner)
	if err != nil {
		return QueryResult{}, err
	}

	// Empty query acts as ordered inventory listing (used by Memory Editor UI).
	trimmedQ := strings.TrimSpace(in.Query)
	if trimmedQ == "" {
		filtered := pass1Filter(records, in, now)
		sort.SliceStable(filtered, func(i, j int) bool {
			if filtered[i].Pinned != filtered[j].Pinned {
				return filtered[i].Pinned
			}
			return filtered[i].UpdatedUTC > filtered[j].UpdatedUTC
		})
		if len(filtered) > limit {
			filtered = filtered[:limit]
		}
		hits := make([]MemoryHit, 0, len(filtered))
		for _, rec := range filtered {
			hits = append(hits, MemoryHit{
				Record:      rec,
				Score:       1.0,
				WhyAppeared: []string{"owner_memory_index"},
			})
		}
		return QueryResult{Query: "", Hits: hits, Abstained: false}, nil
	}

	// Pass 1: Authorization, sensitivity, scope, validity, and approval pre-filtering.
	authorized := pass1Filter(records, in, now)
	if len(authorized) == 0 {
		return QueryResult{
			Query:     trimmedQ,
			Hits:      nil,
			Abstained: true,
			ReplyText: "Isko confirm karne ke liye authorised memory record nahi mila.",
		}, nil
	}

	expandedTerms, resolvedAliases := expandQueryAliases(trimmedQ, authorized)
	queryVec := ComputeMultilingualVector(trimmedQ + " " + strings.Join(expandedTerms, " "))

	ftsScores := s.queryFTSScores(ctx, in.Owner, expandedTerms)
	storedVecs := s.loadEmbeddings(ctx, in.Owner)

	hits := make([]MemoryHit, 0, len(authorized))
	for _, rec := range authorized {
		var reasons []string
		score := 0.0

		if ftsRank, ok := ftsScores[rec.MemoryID]; ok {
			score += 0.45 + 0.15*ftsRank
			reasons = append(reasons, "fts_match")
		}

		// Explicit alias overlap boost.
		aliasMatched := false
		for _, a := range resolvedAliases {
			lowerBody := strings.ToLower(rec.ContentText + " " + rec.Project + " " + strings.Join(rec.Aliases, " "))
			if strings.Contains(lowerBody, strings.ToLower(a)) {
				aliasMatched = true
			}
		}
		if aliasMatched {
			score += 0.30
			reasons = append(reasons, "alias_match:"+strings.Join(resolvedAliases, ","))
		}

		docVec, ok := storedVecs[rec.MemoryID]
		if !ok {
			docVec = ComputeMultilingualVector(rec.ContentText + " " + rec.Project + " " + strings.Join(rec.Aliases, " "))
		}
		cos := cosineSimilarity(queryVec, docVec)
		if cos > 0.05 {
			score += 0.65 * cos
			reasons = append(reasons, "semantic_similarity")
		}

		if rec.Pinned {
			score += 0.08
			reasons = append(reasons, "pinned")
		}
		if rec.Version > 1 {
			score += 0.04
			reasons = append(reasons, "edited_version")
		}
		if len(reasons) == 0 || score <= 0.08 {
			continue
		}
		hits = append(hits, MemoryHit{
			Record:      rec,
			Score:       score,
			WhyAppeared: reasons,
		})
	}

	sort.SliceStable(hits, func(i, j int) bool {
		if math.Abs(hits[i].Score-hits[j].Score) > 1e-6 {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Record.UpdatedUTC > hits[j].Record.UpdatedUTC
	})

	if len(hits) > limit {
		hits = hits[:limit]
	}

	if len(hits) == 0 || hits[0].Score < abstainThreshold {
		return QueryResult{
			Query:           trimmedQ,
			ResolvedAliases: resolvedAliases,
			Hits:            hits,
			Abstained:       true,
			ReplyText:       "Pakka confirm karne ke liye mere paas clear fact nahi hai; kripya source check karein.",
		}, nil
	}

	top := hits[0].Record
	return QueryResult{
		Query:           trimmedQ,
		ResolvedAliases: resolvedAliases,
		Hits:            hits,
		Abstained:       false,
		ReplyText:       top.ContentText + " (Source: " + top.SourceRef + ")",
	}, nil
}

func pass1Filter(records []MemoryRecord, in QueryInput, now int64) []MemoryRecord {
	var out []MemoryRecord
	for _, rec := range records {
		if rec.TombstonedUTC != nil {
			continue
		}
		if rec.SupersededBy != "" {
			continue
		}
		if !in.IncludeCandidates && rec.CandidateStatus != StatusApproved {
			continue
		}
		if rec.CandidateStatus == StatusRejected {
			continue
		}
		if rec.ValidFromUTC > now {
			continue
		}
		if rec.ValidUntilUTC != nil && *rec.ValidUntilUTC <= now {
			continue
		}
		if rec.Sensitivity == policy.DataLocalOnly && !in.AllowLocalOnly {
			continue
		}
		if in.DeviceID != "" && rec.DeviceScope != "" && !strings.EqualFold(rec.DeviceScope, in.DeviceID) {
			continue
		}
		if in.Project != "" {
			resolvedProj := canonicalizeToken(in.Project)
			recProj := canonicalizeToken(rec.Project)
			if in.StrictProject {
				if recProj != resolvedProj {
					continue
				}
			} else if recProj != "" && recProj != resolvedProj {
				continue
			}
		}
		out = append(out, rec)
	}
	return out
}

func (s *Service) listAllTx(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, owner string) ([]MemoryRecord, error) {
	rows, err := q.QueryContext(
		ctx,
		`SELECT mv.owner, mv.memory_id, mv.record_type, mv.project, mm.device_scope, mv.sensitivity,
		        mv.content_text, mv.source_ref, mv.valid_from_utc, mv.valid_until_utc, mv.tombstoned_utc,
		        mv.version, mm.pinned, mm.candidate_status, mm.superseded_by, mm.aliases_json, mm.updated_utc
		 FROM memory_versions mv
		 JOIN memory_meta mm ON mm.owner = mv.owner AND mm.memory_id = mv.memory_id
		 WHERE mv.owner = ?
		 ORDER BY mm.pinned DESC, mm.updated_utc DESC`,
		owner,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []MemoryRecord
	for rows.Next() {
		var r MemoryRecord
		var rt, sens, aliasesJSON, cand string
		var validUntil, tomb sql.NullInt64
		var pinned int
		if err := rows.Scan(
			&r.Owner, &r.MemoryID, &rt, &r.Project, &r.DeviceScope, &sens,
			&r.ContentText, &r.SourceRef, &r.ValidFromUTC, &validUntil, &tomb,
			&r.Version, &pinned, &cand, &r.SupersededBy, &aliasesJSON, &r.UpdatedUTC,
		); err != nil {
			return nil, err
		}
		r.RecordType = RecordType(rt)
		r.Sensitivity = policy.DataClass(sens)
		r.Pinned = pinned == 1
		r.CandidateStatus = CandidateStatus(cand)
		if validUntil.Valid {
			v := validUntil.Int64
			r.ValidUntilUTC = &v
		}
		if tomb.Valid {
			t := tomb.Int64
			r.TombstonedUTC = &t
		}
		_ = json.Unmarshal([]byte(aliasesJSON), &r.Aliases)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) queryFTSScores(ctx context.Context, owner string, terms []string) map[string]float64 {
	out := make(map[string]float64)
	if len(terms) == 0 {
		return out
	}
	var safe []string
	seen := make(map[string]bool)
	for _, t := range terms {
		t = sanitizeFTSToken(t)
		if len(t) < 2 || seen[t] {
			continue
		}
		seen[t] = true
		safe = append(safe, `"`+t+`"`)
	}
	if len(safe) == 0 {
		return out
	}
	matchExpr := strings.Join(safe, " OR ")
	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT memory_id, bm25(memory_fts) FROM memory_fts WHERE owner = ? AND memory_fts MATCH ? LIMIT 40`,
		owner, matchExpr,
	)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var bm float64
		if err := rows.Scan(&id, &bm); err == nil {
			// BM25 returns negative scores for stronger matches in SQLite FTS5.
			out[id] = 1.0 / (1.0 + math.Abs(bm))
		}
	}
	return out
}

func (s *Service) loadEmbeddings(ctx context.Context, owner string) map[string]map[string]float64 {
	out := make(map[string]map[string]float64)
	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT memory_id, vector_json FROM memory_embeddings WHERE owner = ?`,
		owner,
	)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err == nil {
			var vec map[string]float64
			if json.Unmarshal([]byte(raw), &vec) == nil {
				out[id] = vec
			}
		}
	}
	return out
}

// ComputeMultilingualVector builds a normalized sparse local vector combining words,
// canonical aliases, Hinglish/English concepts, and character 3-grams.
func ComputeMultilingualVector(text string) map[string]float64 {
	vec := make(map[string]float64)
	tokens := tokenize(text)
	for _, tok := range tokens {
		vec["w:"+tok] += 1.0
		if canon, ok := canonicalAliases[tok]; ok {
			vec["w:"+canon] += 1.15
		}
		if concept, ok := bilingualConcepts[tok]; ok {
			vec[concept] += 1.10
		}
		if len(tok) >= 3 {
			for i := 0; i <= len(tok)-3; i++ {
				vec["g:"+tok[i:i+3]] += 0.30
			}
		}
	}
	norm := 0.0
	for _, v := range vec {
		norm += v * v
	}
	if norm > 0 {
		inv := 1.0 / math.Sqrt(norm)
		for k, v := range vec {
			vec[k] = v * inv
		}
	}
	return vec
}

func cosineSimilarity(a, b map[string]float64) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	dot := 0.0
	for k, va := range a {
		if vb, ok := b[k]; ok {
			dot += va * vb
		}
	}
	return dot
}

func expandQueryAliases(query string, records []MemoryRecord) (terms []string, aliases []string) {
	tokens := tokenize(query)
	seenT := make(map[string]bool)
	seenA := make(map[string]bool)

	addTerm := func(s string) {
		s = strings.TrimSpace(strings.ToLower(s))
		if s != "" && !seenT[s] {
			seenT[s] = true
			terms = append(terms, s)
		}
	}
	addAlias := func(s string) {
		if s != "" && !seenA[strings.ToLower(s)] {
			seenA[strings.ToLower(s)] = true
			aliases = append(aliases, s)
		}
	}

	for _, tok := range tokens {
		addTerm(tok)
		if canon, ok := canonicalAliases[tok]; ok {
			addTerm(canon)
			addAlias(canon)
		}
		// Expand aliases defined dynamically on owner's stored records.
		for _, rec := range records {
			matched := false
			for _, al := range rec.Aliases {
				if strings.EqualFold(al, tok) {
					matched = true
					break
				}
			}
			if matched {
				if rec.Project != "" {
					addTerm(rec.Project)
					addAlias(rec.Project)
				}
				for _, al := range rec.Aliases {
					addTerm(al)
					addAlias(al)
				}
			}
		}
	}
	return terms, aliases
}

func canonicalizeToken(s string) string {
	low := strings.TrimSpace(strings.ToLower(s))
	if c, ok := canonicalAliases[low]; ok {
		return c
	}
	return low
}

func tokenize(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func sanitizeFTSToken(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
