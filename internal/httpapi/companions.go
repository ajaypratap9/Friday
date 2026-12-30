package httpapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ajay/friday/internal/calls"
	"github.com/ajay/friday/internal/chat"
)

var installationID = regexp.MustCompile("^[a-zA-Z0-9_-]{3,100}$")

func (s *Server) handlePushRegistration(w http.ResponseWriter, r *http.Request, owner, principal, role string) {
	var in struct {
		Installation string `json:"installation"`
		Provider     string `json:"provider"`
		Token        string `json:"token"`
	}
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	if !installationID.MatchString(in.Installation) || principal == "" {
		writeErr(w, 400, "BAD_INSTALLATION", "Invalid installation")
		return
	}
	if r.Method == "DELETE" {
		_, err := s.store.Writer().ExecContext(ctx, "DELETE FROM call_endpoints WHERE owner=? AND installation=? AND principal=?", owner, in.Installation, principal)
		if err != nil {
			writeErr(w, 500, "STORAGE", "Could not remove device")
			return
		}
		w.WriteHeader(204)
		return
	}
	sc := s.resolveCallerScopes(r, owner, principal, role)
	if !sc.CanCall || !sc.CanProactiveNotify {
		writeErr(w, 403, "CALL_SCOPE", "Calls disabled")
		return
	}
	if !calls.ValidPush(in.Provider, in.Token) {
		writeErr(w, 400, "BAD_ENDPOINT", "Invalid provider registration")
		return
	}
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		writeErr(w, 500, "STORAGE", "Could not open registry")
		return
	}
	defer tx.Rollback()
	var denied int
	err = tx.QueryRowContext(ctx, "SELECT count(*) FROM devices WHERE owner=? AND device IN (?,?) AND mode='revoked'", owner, principal, in.Installation).Scan(&denied)
	if err != nil || denied > 0 {
		writeErr(w, 403, "DEVICE_REVOKED", "Registration unavailable")
		return
	}
	// A token follows the installed app across account changes, never both accounts.
	_, err = tx.ExecContext(ctx, "DELETE FROM call_endpoints WHERE token=? AND (owner<>? OR installation<>?)", in.Token, owner, in.Installation)
	if err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO call_endpoints(owner,installation,principal,provider,token,renewed,role) VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(owner,installation) DO UPDATE SET token=excluded.token,provider=excluded.provider,principal=excluded.principal,renewed=excluded.renewed,role=excluded.role`, owner, in.Installation, principal, in.Provider, in.Token, s.store.Clock().NowUnixMS(), role)
	}
	if err != nil || tx.Commit() != nil {
		writeErr(w, 500, "STORAGE", "Could not register device")
		return
	}
	w.WriteHeader(204)
}

// Provider acceptance is distinct from an authenticated report from a ringing device.
// Poll-only clients are allowed to report local ringing as well.
func (s *Server) handleRinging(w http.ResponseWriter, r *http.Request, owner, principal, role string) {
	var in struct {
		Installation string `json:"installation"`
	}
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	sc := s.resolveCallerScopes(r, owner, principal, role)
	if !sc.CanCall || !sc.CanProactiveNotify || !installationID.MatchString(in.Installation) {
		writeErr(w, 403, "RING_DENIED", "Unavailable")
		return
	}
	ctx := r.Context()
	id := r.PathValue("id")
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		writeErr(w, 500, "STORAGE", "Could not open registry")
		return
	}
	defer tx.Rollback()
	now := s.store.Clock().NowUnixMS()
	res, err := tx.ExecContext(ctx, `INSERT INTO call_delivery(owner,call_id,installation,state,changed)
 SELECT owner,call_id,?,'ringing',? FROM calls WHERE owner=? AND call_id=? AND state='offered' AND expires>?
 AND NOT EXISTS(SELECT 1 FROM devices WHERE owner=? AND device IN (?,?) AND mode='revoked')
 ON CONFLICT(owner,call_id,installation) DO UPDATE SET state='ringing',changed=excluded.changed`, in.Installation, now, owner, id, now, owner, principal, in.Installation)
	if err != nil {
		writeErr(w, 500, "STORAGE", "Could not record ringing")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeErr(w, 409, "INACTIVE", "Invite unavailable")
		return
	}
	_, err = tx.ExecContext(ctx, "UPDATE relay_missions SET state='ringing',updated_utc=? WHERE call_id=? AND target_owner=? AND state='pending'", now, id, owner)
	if err != nil || tx.Commit() != nil {
		writeErr(w, 500, "STORAGE", "Could not record delivery")
		return
	}
	w.WriteHeader(204)
}

func (s *Server) StartCompanionLoop(ctx context.Context, provider calls.Sender) {
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			if err := s.CompanionTick(ctx, provider); err != nil && ctx.Err() == nil {
				s.logger.Warn("companion_tick_failed", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (s *Server) CompanionTick(ctx context.Context, provider calls.Sender) error {
	now := s.store.Clock().NowUnixMS()
	db := s.store.Writer()
	if _, err := db.ExecContext(ctx, "UPDATE calls SET state='expired' WHERE state='offered' AND expires<=?", now); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM device_telemetry WHERE category='location' AND (updated_utc<=? OR json_extract(payload_json,'$.expires_utc')<=?)", now-60000, now); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `UPDATE devices SET mode='revoked',revoked_utc=?,epoch=epoch+1 WHERE (owner,device) IN (SELECT owner,device FROM volunteer_sessions WHERE expires<=?)`, now, now); err != nil {
		return err
	}
	if err := s.postMissedQuestions(ctx); err != nil {
		s.logger.Warn("missed_question_retry", "error", err)
	}
	if provider == nil {
		return nil
	}
	// Build work from durable active offers. This also picks up newly enrolled phones.
	_, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO call_delivery(owner,call_id,installation,state,changed)
 SELECT c.owner,c.call_id,e.installation,'waiting',? FROM calls c JOIN call_endpoints e ON e.owner=c.owner
 WHERE c.state='offered' AND c.expires>? AND e.renewed>?`, now, now, now-30*86400000)
	if err != nil {
		return err
	}
	rows, err := s.store.Reader().QueryContext(ctx, `SELECT d.owner,d.installation,e.principal,e.role,e.provider,e.token,c.call_id,c.expires,d.attempts
 FROM call_delivery d JOIN calls c USING(owner,call_id) JOIN call_endpoints e USING(owner,installation)
 WHERE d.state IN ('waiting','sending') AND d.retry_at<=? AND c.state='offered' AND c.expires>? AND e.renewed>?
 ORDER BY d.attempts,c.expires LIMIT 16`, now, now, now-30*86400000)
	if err != nil {
		return err
	}
	type job struct {
		owner, installation, principal, role string
		push                                 calls.Push
		attempts                             int
	}
	var jobs []job
	for rows.Next() {
		var j job
		if err := rows.Scan(&j.owner, &j.installation, &j.principal, &j.role, &j.push.Provider, &j.push.Token, &j.push.CallID, &j.push.Expires, &j.attempts); err != nil {
			rows.Close()
			return err
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			username := strings.TrimPrefix(j.owner, "team:")
			if _, u, ok := strings.Cut(j.principal, ":"); ok {
				username = u
			}
			sc := s.resolveUserScopes(ctx, username, j.role)
			if !sc.CanCall || !sc.CanProactiveNotify {
				_, _ = db.ExecContext(ctx, "UPDATE call_delivery SET state='failed',changed=? WHERE owner=? AND call_id=? AND installation=? AND state IN ('waiting','sending')", now, j.owner, j.push.CallID, j.installation)
				return
			}
			at := s.store.Clock().NowUnixMS()
			res, err := db.ExecContext(ctx, `UPDATE call_delivery SET state='sending',attempts=attempts+1,retry_at=?,changed=?
 WHERE owner=? AND call_id=? AND installation=? AND state IN ('waiting','sending') AND attempts=? AND retry_at<=?
 AND EXISTS(SELECT 1 FROM calls WHERE owner=? AND call_id=? AND expires>? AND state='offered')
 AND EXISTS(SELECT 1 FROM call_endpoints WHERE owner=? AND installation=? AND token=?)`,
				at+10000, at, j.owner, j.push.CallID, j.installation, j.attempts, at, j.owner, j.push.CallID, at, j.owner, j.installation, j.push.Token)
			if err != nil {
				return
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return
			}
			sendCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = provider.Send(sendCtx, j.push)
			cancel()
			state := "accepted"
			if err != nil {
				state = "waiting"
				if j.attempts >= 2 || errors.Is(err, calls.ErrUnregistered) {
					state = "failed"
				}
				if errors.Is(err, calls.ErrUnregistered) {
					_, _ = db.ExecContext(ctx, "DELETE FROM call_endpoints WHERE owner=? AND installation=? AND token=?", j.owner, j.installation, j.push.Token)
				}
			}
			at = s.store.Clock().NowUnixMS()
			_, _ = db.ExecContext(ctx, `UPDATE call_delivery SET state=?,changed=?,retry_at=? WHERE owner=? AND call_id=? AND installation=? AND state='sending' AND attempts=?`,
				state, at, at+int64(2000*(j.attempts+1)), j.owner, j.push.CallID, j.installation, j.attempts+1)
		}()
	}
	wg.Wait()
	return nil
}

func (s *Server) postMissedQuestions(ctx context.Context) error {
	rows, err := s.store.Reader().QueryContext(ctx, `SELECT m.mission_id,m.target_owner,m.requester_name,m.question_text,m.requester_owner,m.requester_thread_id,m.target_name
 FROM missed_questions q JOIN relay_missions m USING(mission_id) WHERE q.posted=0 AND m.state='missed' LIMIT 24`)
	if err != nil {
		return err
	}
	type item struct{ id, to, from, question, requester, thread, name string }
	var batch []item
	for rows.Next() {
		var x item
		if err := rows.Scan(&x.id, &x.to, &x.from, &x.question, &x.requester, &x.thread, &x.name); err != nil {
			rows.Close()
			return err
		}
		batch = append(batch, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, x := range batch {
		if x.thread == "" {
			x.thread = "thread-proactive"
		}
		for _, m := range []chat.PostMessageInput{
			{Owner: x.to, SenderDevice: "friday", ThreadID: "thread-proactive", ThreadTitle: "Missed questions", ClientID: "missed-question-" + x.id, Body: x.from + " asked you via FRIDAY. " + x.question},
			{Owner: x.requester, SenderDevice: "friday", ThreadID: x.thread, ThreadTitle: "FRIDAY", ClientID: "missed-status-" + x.id, Body: x.name + " did not answer. I left the question in their FRIDAY inbox."},
		} {
			if _, err := s.chatSvc.PostMessage(ctx, m); err != nil {
				return err
			}
		}
		if _, err := s.store.Writer().ExecContext(ctx, "UPDATE missed_questions SET posted=1 WHERE mission_id=?", x.id); err != nil {
			return err
		}
	}
	return nil
}
