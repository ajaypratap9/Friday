package httpapi

import (
	"image"
	"image/color"
	"image/png"
	"net/http"

	"github.com/ajay/friday/internal/auth"
	"github.com/ajay/friday/internal/companion"
)

// A volunteer signature can only advance its own short session. It is never
// accepted by the coordinator's device or account authentication middleware.
func (s *Server) handleVolunteerSync(w http.ResponseWriter, r *http.Request) {
	var in companion.Update
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	deny := func() { writeErr(w, 403, "SESSION_CLOSED", "Wait for approval or start a new session") }
	ctx := r.Context()
	var pub, owner string
	now := s.store.Clock().NowUnixMS()
	err := s.store.Reader().QueryRowContext(ctx, `SELECT k.public_key_pem,v.owner FROM volunteer_sessions v JOIN device_keys k USING(owner,device) WHERE v.device=? AND v.expires>?`, in.Device, now).Scan(&pub, &owner)
	if err != nil {
		deny()
		return
	}
	key, err := auth.ParseEd25519PublicKeyPEM(pub)
	if err != nil || !auth.VerifyEd25519Signature(key, in.Proof(), in.Signature) {
		deny()
		return
	}
	if len(in.Pixels) != 0 && (len(in.Pixels) != companion.PixelBytes || !companion.Allowed(in.Preset)) {
		deny()
		return
	}
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		deny()
		return
	}
	defer tx.Rollback()
	var next string
	err = tx.QueryRowContext(ctx, `UPDATE volunteer_sessions SET sequence=?,pixels=CASE WHEN preset=? AND ? THEN ? ELSE pixels END
 WHERE device=? AND owner=? AND sequence<? AND expires>? AND EXISTS(SELECT 1 FROM devices d WHERE d.owner=? AND d.device=? AND d.mode<>'revoked' AND d.revoked_utc IS NULL)
 RETURNING CASE WHEN pixels IS NULL THEN preset ELSE '' END`, in.Sequence, in.Preset, len(in.Pixels) > 0, in.Pixels, in.Device, owner, in.Sequence, now, owner, in.Device).Scan(&next)
	if err != nil {
		deny()
		return
	}
	if in.Stop {
		_, err = tx.ExecContext(ctx, `UPDATE devices SET mode='revoked',revoked_utc=?,epoch=epoch+1 WHERE owner=? AND device=?`, now, owner, in.Device)
		next = ""
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE devices SET last_seen_utc=? WHERE owner=? AND device=?`, now, owner, in.Device)
	}
	if err != nil || tx.Commit() != nil {
		deny()
		return
	}
	writeJSON(w, 200, map[string]string{"preset": next})
}

func (s *Server) handleVolunteerPreview(w http.ResponseWriter, r *http.Request, owner, _ string) {
	ctx := r.Context()
	id := r.PathValue("id")
	now := s.store.Clock().NowUnixMS()
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "PUT" {
		var in struct {
			Preset string `json:"preset"`
		}
		if !decodeBoundedJSON(w, r, &in) {
			return
		}
		if !companion.Allowed(in.Preset) {
			writeErr(w, 400, "BAD_PRESET", "Choose sunset or nebula")
			return
		}
		res, err := s.store.Writer().ExecContext(ctx, "UPDATE volunteer_sessions SET preset=?,pixels=NULL WHERE owner=? AND device=? AND expires>? AND sequence>0 AND (preset='' OR pixels IS NOT NULL)", in.Preset, owner, id, now)
		if err == nil {
			if n, _ := res.RowsAffected(); n == 1 {
				w.WriteHeader(202)
				return
			}
		}
		writeErr(w, 409, "UNAVAILABLE", "No available volunteer slot")
		return
	}
	var data []byte
	err := s.store.Reader().QueryRowContext(ctx, "SELECT pixels FROM volunteer_sessions WHERE owner=? AND device=? AND expires>?", owner, id, now).Scan(&data)
	if err != nil || len(data) != companion.PixelBytes {
		writeErr(w, 404, "UNAVAILABLE", "No preview")
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, companion.Width, companion.Height))
	for i := 0; i < len(data); i += 3 {
		img.SetRGBA(i/3%companion.Width, i/3/companion.Width, color.RGBA{data[i], data[i+1], data[i+2], 255})
	}
	w.Header().Set("Content-Type", "image/png")
	_ = png.Encode(w, img)
}
