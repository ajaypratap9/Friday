package calls

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Push receives only a short-lived identifier. Never send an incident, question,
// media ticket, bearer credential or contact data to a push provider.
type Push struct {
	Provider, Token, CallID string
	Expires                 int64
}
type Sender interface {
	Send(context.Context, Push) error
}
type Providers struct {
	Project, AccessFile, Bundle string
	FCM, Apple                  *http.Client
}

func NewProviders() (*Providers, error) {
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	p := &Providers{Project: os.Getenv("FRIDAY_FCM_PROJECT"), AccessFile: os.Getenv("FRIDAY_FCM_ACCESS_FILE"), Bundle: os.Getenv("FRIDAY_APNS_BUNDLE")}
	if p.Project != "" || p.AccessFile != "" {
		if !regexp.MustCompile("^[a-z][a-z0-9-]{4,29}$").MatchString(p.Project) || p.AccessFile == "" {
			return nil, errors.New("set both FCM project and OAuth token file")
		}
		p.FCM = &http.Client{Timeout: 5 * time.Second, CheckRedirect: noRedirect}
	}
	if p.Bundle != "" {
		cert, err := tls.LoadX509KeyPair(os.Getenv("FRIDAY_APNS_CERT"), os.Getenv("FRIDAY_APNS_KEY"))
		if err != nil {
			return nil, errors.New("check APNs VoIP certificate and key")
		}
		p.Apple = &http.Client{Timeout: 5 * time.Second, CheckRedirect: noRedirect, Transport: &http.Transport{ForceAttemptHTTP2: true, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}}}
	}
	return p, nil
}

var ErrUnavailable = errors.New("push provider unavailable")
var ErrUnregistered = errors.New("push registration removed")
var appleToken = regexp.MustCompile("^[a-fA-F0-9]{64,200}$")
var firebaseToken = regexp.MustCompile("^[a-zA-Z0-9:_-]{20,}$")

func ValidPush(provider, token string) bool {
	return (provider == "apns" && appleToken.MatchString(token)) || (provider == "fcm" && len(token) <= 4096 && firebaseToken.MatchString(token))
}

func (p *Providers) Send(ctx context.Context, v Push) error {
	ttl := (v.Expires - time.Now().UnixMilli()) / 1000
	if ttl < 1 || ttl > 120 || !ValidPush(v.Provider, v.Token) {
		return ErrUnavailable
	}
	var client *http.Client
	var address string
	var body any
	header := http.Header{"Content-Type": []string{"application/json"}}
	if v.Provider == "fcm" {
		client = p.FCM
		if client == nil {
			return ErrUnavailable
		}
		raw, err := os.ReadFile(p.AccessFile)
		if err != nil || len(raw) > 8192 || strings.TrimSpace(string(raw)) == "" {
			return ErrUnavailable
		}
		header.Set("Authorization", "Bearer "+strings.TrimSpace(string(raw)))
		address = "https://fcm.googleapis.com/v1/projects/" + p.Project + "/messages:send"
		body = map[string]any{"message": map[string]any{"token": v.Token, "data": map[string]string{"call_id": v.CallID, "expires_utc": strconv.FormatInt(v.Expires, 10)}, "android": map[string]string{"priority": "high", "ttl": fmt.Sprintf("%ds", ttl)}}}
	} else {
		client = p.Apple
		if client == nil {
			return ErrUnavailable
		}
		address = "https://api.push.apple.com/3/device/" + v.Token
		header.Set("apns-push-type", "voip")
		header.Set("apns-topic", p.Bundle+".voip")
		header.Set("apns-expiration", "0")
		header.Set("apns-priority", "10")
		body = map[string]any{"aps": map[string]int{"content-available": 1}, "call_id": v.CallID, "expires_utc": v.Expires}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, "POST", address, bytes.NewReader(raw))
	if err != nil {
		return ErrUnavailable
	}
	req.Header = header
	res, err := client.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer res.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(res.Body, 8192))
	if res.StatusCode == 410 || (res.StatusCode == 404 && bytes.Contains(payload, []byte("UNREGISTERED"))) {
		return ErrUnregistered
	}
	if res.StatusCode != 200 {
		return ErrUnavailable
	}
	return nil
}
