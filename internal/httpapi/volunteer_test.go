package httpapi_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http/httptest"
	"testing"

	"github.com/ajay/friday/internal/auth"
	"github.com/ajay/friday/internal/companion"
)

func TestVolunteerPreviewAndStop(t *testing.T) {
	for _, stop := range []string{"local", "admin", "expiry"} {
		t.Run(stop, func(t *testing.T) {
			srv, clk, st := setupHTTPTest(t)
			api := func(method, path string, body any, status int) []byte {
				t.Helper()
				b, _ := json.Marshal(body)
				rec := httptest.NewRecorder()
				req := authedReq(method, "/v1/"+path, b)
				if path == "volunteers/sync" {
					req.Header.Del("Authorization")
				}
				srv.ServeHTTP(rec, req)
				if rec.Code != status {
					t.Fatalf("%s %d %s", path, rec.Code, rec.Body.String())
				}
				return rec.Body.Bytes()
			}
			var ch auth.PairingChallenge
			if err := json.Unmarshal(api("POST", "pairings", map[string]string{"device_name": "Test"}, 201), &ch); err != nil {
				t.Fatal(err)
			}
			pub, private, _ := ed25519.GenerateKey(rand.Reader)
			key, _ := auth.EncodeEd25519PublicKeyPEM(pub)
			sign := func(b []byte) string { return base64.RawURLEncoding.EncodeToString(ed25519.Sign(private, b)) }
			api("POST", "pairings/"+ch.PairingID+"/claim", auth.ClaimPairingInput{Challenge: ch.Challenge, DeviceName: "Test", Platform: "darwin", PublicKeyPEM: key, ChallengeSignature: sign([]byte(ch.PairingID + "|" + ch.Challenge + "|Test"))}, 200)
			var a auth.ApprovedSession
			raw := api("POST", "pairings/"+ch.PairingID+"/approve", auth.ApprovePairingInput{ShortCode: ch.ShortCode, Volunteer: true}, 200)
			if json.Unmarshal(raw, &a) != nil || a.AccessToken != "" || a.RefreshToken != "" || a.DeviceID != companion.ID(key) {
				t.Fatal("unexpected session")
			}
			msg := companion.Update{Device: a.DeviceID, Sequence: 1}
			send := func(want int) []byte {
				t.Helper()
				msg.Signature = sign(msg.Proof())
				return api("POST", "volunteers/sync", msg, want)
			}
			api("POST", "volunteers/sync", msg, 403)
			send(200)
			send(403)
			path := "volunteers/" + a.DeviceID + "/preview"
			api("PUT", path, map[string]string{"preset": "other"}, 400)
			api("PUT", path, map[string]string{"preset": "sunset"}, 202)
			msg.Sequence++
			if !bytes.Contains(send(200), []byte("sunset")) {
				t.Fatal("missing preset")
			}
			msg.Sequence++
			msg.Pixels = make([]byte, companion.PixelBytes)
			msg.Preset = "sunset"
			send(200)
			cfg, err := png.DecodeConfig(bytes.NewReader(api("GET", path, nil, 200)))
			if err != nil || cfg.Width != 160 || cfg.Height != 90 {
				t.Fatal("bad preview")
			}
			switch stop {
			case "admin":
				api("DELETE", "devices/"+a.DeviceID, map[string]bool{"confirm": true}, 200)
			case "expiry":
				clk.AdvanceMS(900001)
				if err := srv.CompanionTick(t.Context(), nil); err != nil {
					t.Fatal(err)
				}
			case "local":
				msg.Sequence++
				msg.Stop = true
				send(200)
			}
			msg.Sequence++
			send(403)
			api("GET", path, nil, 404)
			var n int
			if err := st.Reader().QueryRow("SELECT count(*) FROM volunteer_sessions").Scan(&n); err != nil || n != 0 {
				t.Fatal("session survived revoke", err)
			}
		})
	}
}
