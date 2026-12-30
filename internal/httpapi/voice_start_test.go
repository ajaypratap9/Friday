package httpapi

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ajay/friday/internal/calls"
	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/memory"
	"github.com/ajay/friday/internal/store"
)

type localUpgrade struct {
	*httptest.ResponseRecorder
	conn net.Conn
}

func (w localUpgrade) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.conn, bufio.NewReadWriter(bufio.NewReader(w.conn), bufio.NewWriter(w.conn)), nil
}

// Use the real coordinator handshake and relay over two pipes. No cloud or audio hardware.
func TestVoiceStartWithSlowRecall(t *testing.T) {
	t.Setenv("GEMINI_LIVE_KEY", "fixture")
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "voice.db"), clock.NewFakeClock(1766590000000), store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err = st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = st.EnsureOwner(ctx, "demo", "Demo"); err != nil {
		t.Fatal(err)
	}
	s := NewServer(st, DevTokenAuthenticator{}, nil)
	started := make(chan struct{}, 1)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-time.After(1200 * time.Millisecond):
		}
	}))
	defer slow.Close()
	s.SetCogneeClient(memory.NewCogneeClient(slow.URL))
	inv, err := s.calls.CreateInvite(ctx, calls.CreateInviteInput{Owner: "demo", Reason: "test question"})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := s.calls.AcceptCall(ctx, calls.AcceptCallInput{Owner: "demo", CallID: inv.CallID, DeviceID: "demo-device"})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("GET", "/v1/live/duplex?call_id="+inv.CallID, nil)
	request.Header.Set("Upgrade", "websocket")
	request.Header.Set("Sec-WebSocket-Key", "fixture")
	request.Header.Set("X-Friday-Media", claim.MediaTicket)
	phone, downstream := net.Pipe()
	defer phone.Close()
	server, cloud := net.Pipe()
	defer cloud.Close()
	deadline := time.Now().Add(5 * time.Second)
	_ = phone.SetDeadline(deadline)
	_ = cloud.SetDeadline(deadline)
	done := make(chan struct{})
	begin := time.Now()
	go func() {
		defer close(done)
		s.serveLiveDuplex(localUpgrade{httptest.NewRecorder(), downstream}, request, "demo", "demo-device", "admin", func(string) (*wsConn, error) {
			return &wsConn{conn: server, reader: bufio.NewReader(server)}, nil
		})
	}()
	client := wsConn{conn: phone, reader: bufio.NewReader(phone)}
	provider := wsConn{conn: cloud, reader: bufio.NewReader(cloud), isServ: true}
	for {
		line, err := client.reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
	}
	receive := func(ws *wsConn, part string) {
		t.Helper()
		_, data, err := ws.readMessage()
		if err != nil || !strings.Contains(string(data), part) {
			t.Fatalf("expected %s, got %d bytes, %v", part, len(data), err)
		}
	}
	receive(&provider, "\"setup\"")
	elapsed := time.Since(begin)
	select {
	case <-started:
	default:
		t.Fatal("recall not attempted")
	}
	if elapsed > time.Second {
		t.Fatalf("slow graph blocked setup for %s", elapsed)
	}
	if err = provider.writeJSON(map[string]any{"setupComplete": map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	receive(&provider, "test question")
	receive(&client, "\"ready\"")
	audio := bytes.Repeat([]byte{11, 22}, 320)
	if err = client.writeFrame(2, audio); err != nil {
		t.Fatal(err)
	}
	receive(&provider, base64.StdEncoding.EncodeToString(audio))
	t.Logf("simulated setup %s, first 20ms frame forwarded at %s", elapsed, time.Since(begin))
	_ = cloud.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("bridge did not release")
	}
	final, err := s.calls.GetCall(ctx, "demo", inv.CallID)
	if err != nil || final.State != "ended" || final.MediaTicket != "" {
		t.Fatalf("session not cleared %s %v", final.State, err)
	}
}
