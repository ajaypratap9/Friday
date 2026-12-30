package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/ajay/friday/internal/policy"
)

// Evidence skills are declarative. Only this in-process operation can run.
// No repository code, network client, browser history or memory is consulted.
const EvidenceOperation = "research.group_public_sources"

type EvidenceSkill struct {
	Repository string            `json:"repository"`
	Commit     string            `json:"commit"`
	License    string            `json:"license"`
	Directory  string            `json:"directory"`
	Files      map[string]string `json:"file_sha256"`
}

type PublicSource struct {
	URL      string `json:"url"`
	Original string `json:"original"`
	Day      string `json:"day"`
	Position string `json:"position"`
	Watch    bool   `json:"watch,omitempty"`
}

type EvidenceBoard struct {
	Timeline         []PublicSource      `json:"timeline"`
	ByOriginal       map[string][]string `json:"by_original"`
	Counterarguments []string            `json:"counterarguments"`
	Watchlist        []string            `json:"watchlist"`
	Assessment       string              `json:"assessment"`
}

var publicHost = regexp.MustCompile(`^([a-z0-9][a-z0-9-]*\.)+[a-z]{2,63}$`)
var repoPattern = regexp.MustCompile(`^https://github\.com/[a-zA-Z0-9_-]+/[a-zA-Z0-9_-][a-zA-Z0-9._-]*$`)
var commitPattern = regexp.MustCompile(`^[a-f0-9]{40}$`)
var filePattern = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9._/-]{0,175}\.(md|txt)$`)
var licensePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+-]{1,63}$`)

func (m EvidenceSkill) valid() bool {
	if !repoPattern.MatchString(m.Repository) || !commitPattern.MatchString(m.Commit) || !licensePattern.MatchString(m.License) ||
		!filepath.IsAbs(m.Directory) || filepath.Clean(m.Directory) != m.Directory || m.Directory == "/" || len(m.Files) > 64 || m.Files["SKILL.md"] == "" {
		return false
	}
	for name, sum := range m.Files {
		if !filePattern.MatchString(name) || filepath.Clean(name) != name || strings.Contains(name, "..") || !isValidHexSHA256(sum) {
			return false
		}
	}
	return true
}

func (s *Service) ProposeEvidence(ctx context.Context, owner string, m EvidenceSkill) (ToolRecord, error) {
	if !m.valid() {
		return ToolRecord{}, ErrInvalidToolSpec
	}
	// Isolated, pure dummy run. The manifest can supply data only.
	a := "https://example.org/original"
	b, err := GroupSources([]PublicSource{{a, a, "2026-01-01", "support", false}, {"https://example.com/copy", a, "2026-01-02", "support", true}})
	if err != nil || len(b.ByOriginal) != 1 || len(b.Watchlist) != 1 {
		return ToolRecord{}, ErrSmokeTestRequired
	}
	manifest, _ := json.Marshal(m)
	digest := sha256.Sum256(manifest)
	return s.proposeTool(ctx, ProposeToolInput{Owner: owner, Name: EvidenceOperation, Publisher: m.Repository,
		Version: m.Commit, License: m.License, Arch: "builtin", SHA256: hex.EncodeToString(digest[:]),
		InputsSchemaJSON: string(manifest), AllowedDirs: []string{m.Directory}, TimeoutMs: 2000,
		VerifyCmd: "builtin:group-fixtures", UninstallInstructions: "Revoke this tool ID", InstallScope: "job_local",
		SmokeTested: true, NoHostCredentials: true})
}

func (s *Service) EvidenceGrant(ctx context.Context, owner, id, target, digest string) error {
	t, err := s.AuthorizeExecution(ctx, owner, id, target, false)
	if err != nil {
		return err
	}
	var m EvidenceSkill
	sum := sha256.Sum256([]byte(t.InputsSchemaJSON))
	if t.Name != EvidenceOperation || t.ApprovedDigest != digest || t.InstallScope != "job_local" ||
		t.SHA256 != hex.EncodeToString(sum[:]) || json.Unmarshal([]byte(t.InputsSchemaJSON), &m) != nil || !m.valid() ||
		t.Publisher != m.Repository || t.Version != m.Commit || t.License != m.License || len(t.AllowedDirs) != 1 || t.AllowedDirs[0] != m.Directory {
		return ErrDigestMismatch
	}
	return nil
}

func publicReference(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 512 || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if !publicHost.MatchString(host) || policy.ContainsPotentialSecret(u.Path) || strings.ContainsAny(u.Path, "@\\\n\r\x00") || net.ParseIP(host) != nil || strings.ContainsAny(host, ":%") {
		return ""
	}
	for _, suffix := range []string{".local", ".localhost", ".internal", ".lan", ".home", ".arpa"} {
		if strings.HasSuffix(host, suffix) {
			return ""
		}
	}
	u.Host = host
	return strings.TrimRight(u.String(), "/")
}

// GroupSources records user-labelled provenance. Reposts never count as independent proof.
func GroupSources(in []PublicSource) (EvidenceBoard, error) {
	var b EvidenceBoard
	if len(in) == 0 || len(in) > 128 {
		return b, ErrInvalidToolSpec
	}
	b.ByOriginal = map[string][]string{}
	seen := map[string]bool{}
	originals := map[string]string{}
	for _, row := range in {
		row.URL = publicReference(row.URL)
		row.Original = publicReference(row.Original)
		_, err := time.Parse("2006-01-02", row.Day)
		if err != nil || row.URL == "" || row.Original == "" || seen[row.URL] ||
			(row.Position != "support" && row.Position != "counter" && row.Position != "unknown") {
			return EvidenceBoard{}, ErrInvalidToolSpec
		}
		seen[row.URL] = true
		originals[row.URL] = row.Original
		b.Timeline = append(b.Timeline, row)
	}
	sort.SliceStable(b.Timeline, func(i, j int) bool { return b.Timeline[i].Day < b.Timeline[j].Day })
	b.Assessment = "Unverified. Check the originals and measurements."
	for i, row := range b.Timeline {
		root := row.Original
		for n := 0; originals[root] != "" && originals[root] != root; n++ {
			if n >= len(in) {
				return EvidenceBoard{}, ErrInvalidToolSpec
			}
			root = originals[root]
		}
		b.Timeline[i].Original = root
		b.ByOriginal[root] = append(b.ByOriginal[root], row.URL)
		if row.Position == "counter" {
			b.Counterarguments = append(b.Counterarguments, row.URL)
			b.Assessment = "Contested. Resolve the counterevidence."
		}
		if row.Watch {
			b.Watchlist = append(b.Watchlist, row.URL)
		}
	}
	return b, nil
}
