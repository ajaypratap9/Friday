// friday-companion volunteers one ephemeral fixed-size preview renderer.
// No persistent registration, shell, filesystem access, or desktop permissions.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"time"

	"github.com/ajay/friday/internal/companion"
)

var client = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func post(ctx context.Context, uri string, in, out any) (int, error) {
	b, err := json.Marshal(in)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", uri, bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return res.StatusCode, errors.New(res.Status)
	}
	return 200, json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(out)
}

func render(preset string) []byte {
	data := make([]byte, companion.PixelBytes)
	for i := 0; i < len(data); i += 3 {
		x, y := float64(i/3%companion.Width)/80-1, float64(i/3/companion.Width)/45-1
		var z complex128
		c := complex(x*1.65-.55, y*1.15)
		n := 0
		for ; n < 96 && real(z)*real(z)+imag(z)*imag(z) < 4; n++ {
			z = z*z + c
		}
		if n == 96 {
			continue
		}
		for k := 0; k < 3; k++ {
			channel := k
			if preset == "nebula" {
				channel = 2 - k
			}
			data[i+channel] = uint8(128 + 125*math.Cos(float64(n)*.15+float64(k)*1.1))
		}
	}
	return data
}

func run() error {
	root := flag.String("server", "", "HTTPS coordinator origin")
	name := flag.String("name", "Guest renderer", "display name")
	flag.Parse()
	u, err := url.Parse(*root)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return errors.New("supply -server https://your-coordinator")
	}
	base := strings.TrimRight(*root, "/")
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return err
	}
	key := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	sign := func(b []byte) string { return base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, b)) }
	fmt.Println("Volunteer a 160 × 90 fractal preview renderer for up to 15 minutes. Ctrl+C stops sharing.")
	fmt.Print("To join, paste the pairing ID and challenge separated by a space: ")
	var id, challenge string
	if _, err := fmt.Fscan(bufio.NewReader(os.Stdin), &id, &challenge); err != nil {
		return err
	}
	label := strings.TrimSpace(*name)
	body := map[string]string{"device_name": label, "challenge": challenge, "platform": runtime.GOOS, "public_key_pem": key, "requested_mode": "wake_only", "challenge_signature": sign([]byte(id + "|" + challenge + "|" + label))}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var result struct {
		Code string `json:"short_code"`
	}
	if _, err := post(ctx, base+"/v1/pairings/"+url.PathEscape(id)+"/claim", body, &result); err != nil {
		return err
	}
	update := companion.Update{Device: companion.ID(key)}
	fmt.Println("Compare code with the admin:", result.Code, "·", update.Device)
	syncURL := base + "/v1/volunteers/sync"
	start := time.Now()
	active := false
	defer func() {
		if !active {
			return
		}
		msg := companion.Update{Device: update.Device, Sequence: update.Sequence + 1, Stop: true}
		msg.Signature = sign(msg.Proof())
		_, _ = post(context.Background(), syncURL, msg, &struct{}{})
	}()
	for time.Since(start) < 15*time.Minute && ctx.Err() == nil {
		update.Sequence++
		update.Signature = sign(update.Proof())
		var reply struct {
			Preset string `json:"preset"`
		}
		code, err := post(ctx, syncURL, update, &reply)
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			if active || code != 403 || time.Since(start) > 2*time.Minute {
				return fmt.Errorf("session closed: %w", err)
			}
		} else {
			if !active {
				fmt.Println("Render sharing active · Ctrl+C to stop")
				active = true
			}
			update.Pixels = nil
			update.Preset = reply.Preset
			if companion.Allowed(reply.Preset) {
				fmt.Println("Rendering", reply.Preset)
				update.Pixels = render(reply.Preset)
				continue
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
	}
	fmt.Println("Render sharing stopped")
	return nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
