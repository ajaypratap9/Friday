package calls

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

type fakeRoundTrip func(*http.Request) (*http.Response, error)

func (f fakeRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestProviderEnvelopes(t *testing.T) {
	file := t.TempDir() + "/oauth"
	if err := os.WriteFile(file, []byte("rotate-me"), 0600); err != nil {
		t.Fatal(err)
	}
	n := 0
	client := &http.Client{Transport: fakeRoundTrip(func(r *http.Request) (*http.Response, error) {
		n++
		data, _ := io.ReadAll(r.Body)
		b := string(data)
		if !strings.Contains(b, "CAL-demo") || strings.Contains(b, "rotate-me") || strings.Contains(b, "notification") || strings.Contains(b, "reason") {
			t.Fatal("invalid push payload")
		}
		if r.URL.Host == "fcm.googleapis.com" {
			if r.Header.Get("Authorization") != "Bearer rotate-me" || !strings.Contains(b, `"priority":"high"`) || !strings.Contains(b, `"ttl":`) {
				t.Fatal("bad FCM")
			}
		} else if r.URL.Host != "api.push.apple.com" || r.Header.Get("apns-topic") != "com.test.voip" || r.Header.Get("apns-push-type") != "voip" || r.Header.Get("apns-expiration") != "0" {
			t.Fatal("bad APNs")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	p := Providers{FCM: client, Apple: client, AccessFile: file, Project: "demo1", Bundle: "com.test"}
	for _, provider := range []string{"fcm", "apns"} {
		v := Push{Provider: provider, Token: strings.Repeat("a", 64), CallID: "CAL-demo", Expires: time.Now().UnixMilli() + 35000}
		if err := p.Send(context.Background(), v); err != nil {
			t.Fatal(err)
		}
		v.Expires = 0
		if p.Send(context.Background(), v) != ErrUnavailable {
			t.Fatal("delayed push")
		}
	}
	if n != 2 {
		t.Fatal(n)
	}
}
