package httpapi

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strings"
)

func deskChannel(device string) string {
	return "desk/" + base64.RawURLEncoding.EncodeToString([]byte(device))
}

type deskBrief struct {
	ID    string `json:"id"`
	Ended int64  `json:"ended_utc"`
	Topic string `json:"topic"`
}

var deskSignoff = regexp.MustCompile(`(?i)^(bye( friday)?|goodbye( friday)?|stop listening|close card|band kar(o)?|end (the )?call)[!.,? ]*$`)

var privateDeskText = regexp.MustCompile(`(?i)(password|passcode|\bpin\b|otp|secret|token|api[ _-]?key|https?://|\d{4,}|@|cvv|verification code)`)

// Only the most recent completed voice session on this authenticated device.
// The topic is the user's own last utterance, never an inferred task status.
func (s *Server) latestDeskBrief(ctx context.Context, owner, device string) (deskBrief, error) {
	var b deskBrief
	var tx, speaker string
	now := s.store.Clock().NowUnixMS()
	err := s.store.Reader().QueryRowContext(ctx,
		`SELECT call_log_id, ended_utc, partner_name, transcript FROM call_transcripts
   WHERE owner=? AND role='admin' AND call_id=? AND ended_utc BETWEEN ? AND ?
   ORDER BY ended_utc DESC, call_log_id DESC LIMIT 1`, owner, deskChannel(device), now-7*24*60*60*1000, now).
		Scan(&b.ID, &b.Ended, &speaker, &tx)
	if err != nil {
		return deskBrief{}, err
	}
	if speaker == "" || strings.EqualFold(speaker, "FRIDAY") {
		return deskBrief{}, sql.ErrNoRows
	}
	for _, line := range strings.Split(tx, "\n") {
		if topic, ok := strings.CutPrefix(line, speaker+": "); ok {
			topic = strings.Join(strings.Fields(topic), " ")
			if !deskSignoff.MatchString(topic) {
				b.Topic = topic
			}
		}
	}
	if b.Topic == "" || privateDeskText.MatchString(b.Topic) {
		return deskBrief{}, sql.ErrNoRows
	}
	if r := []rune(b.Topic); len(r) > 180 {
		b.Topic = string(r[:179]) + "…"
	}
	return b, nil
}

func (s *Server) handleDeskBrief(w http.ResponseWriter, r *http.Request, owner, device string) {
	w.Header().Set("Cache-Control", "no-store")
	b, err := s.latestDeskBrief(r.Context(), owner, device)
	if errors.Is(err, sql.ErrNoRows) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "DESK_UNAVAILABLE", "Desk conversation unavailable")
		return
	}
	writeJSON(w, http.StatusOK, b)
}
