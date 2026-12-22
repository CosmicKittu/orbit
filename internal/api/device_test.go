package api

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/core"
)

func (s *server) device(want int, method, path, body, token string) map[string]any {
	s.t.Helper()
	// An extension has its own origin, which the normal API refuses.
	w := s.raw(method, "/api/device/v1"+path, body, map[string]string{"Authorization": "Bearer " + token, "Origin": "chrome-extension://abc", "Sec-Fetch-Site": "cross-site"})
	if w.Code != want {
		s.t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
	}
	out := map[string]any{}
	json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func TestDevicesCanOnlyDeliverAndLook(t *testing.T) {
	s := start(t)
	s.device(401, "GET", "/context", "", "nothing")
	code := s.call(200, "POST", "/devices/code", `{"kind":"browser"}`)["code"].(string)
	s.device(400, "POST", "/pair", `{"code":"AAAA-AAAA"}`, "")
	token := s.device(200, "POST", "/pair", `{"code":"`+strings.ToLower(code)+`","name":"Firefox"}`, "")["token"].(string)
	s.device(400, "POST", "/pair", `{"code":"`+code+`"}`, "") // works once

	now := time.Now().UTC().Format(time.RFC3339)
	body := `{"events":[
		{"kind":"page_read","id":"1","at":"` + now + `","title":"net/http","url":"https://me:pw@pkg.go.dev/net/http?q=secret#x","seconds":600},
		{"kind":"page_read","id":"2","at":"` + now + `","title":"My bank","url":"https://bank.example/","seconds":600},
		{"kind":"page_read","id":"3","at":"` + now + `","title":"Go course","url":"https://www.youtube.com/watch?v=abc&list=z","seconds":60,"marked":true},
		{"kind":"commit","id":"4","at":"` + now + `","title":"Not allowed"}],
		"captures":[{"id":"` + core.NewID() + `","body":"Try generics","at":"` + now + `"}]}`
	for range 2 {
		if c := s.device(200, "POST", "/sync", body, token); c["learning_sites"] == nil {
			t.Errorf("context: %v", c)
		}
	}
	if w := s.raw("GET", "/api/v1/tasks", "", map[string]string{"Authorization": "Bearer " + token, "Host": "192.168.1.5"}); w.Code != 403 {
		t.Error("a token must not open the main API")
	}
	raw := s.raw("GET", "/api/v1/export", "", nil).Body.String()
	for want, n := range map[string]int{"https://pkg.go.dev/net/http": 1, "secret": 0, "pw@": 0, "bank": 0, "watch?v=abc": 1, "list=z": 0, "Not allowed": 0, `"body":"Try generics"`: 1, token: 0} {
		if got := strings.Count(raw, want); got != n {
			t.Errorf("%q occurs %d times, want %d", want, got, n)
		}
	}
	if d := s.call(200, "GET", "/timeline", ""); d["counts"].(map[string]any)["learning_minutes"] != 11.0 {
		t.Errorf("counts: %v", d["counts"])
	}
	id := s.call(200, "GET", "/devices", "")["list"].([]any)[0].(map[string]any)["id"].(string)
	s.call(204, "DELETE", "/devices/"+id, "")
	s.device(401, "GET", "/context", "", token)
}

func TestACodeEndsAfterWrongGuesses(t *testing.T) {
	var p Pairing
	code, _ := p.New("phone")
	for range 5 {
		p.use("WRONGONE")
	}
	if _, ok := p.use(code); ok {
		t.Error("still valid after five wrong guesses")
	}
}

func TestPhoneServerUsesThePinnedCertificate(t *testing.T) {
	p := &PhoneServer{Port: 47481, CertFile: filepath.Join(t.TempDir(), "c.pem"), Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })}
	if p.Fingerprint() != "" {
		t.Error("it must be off at first")
	}
	var seen []string
	for range 2 {
		if err := p.Set(true); err != nil {
			t.Fatal(err)
		}
		c := http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} // the fingerprint is checked below, as the phone does
		res, err := c.Get("https://127.0.0.1:47481/")
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(res.TLS.PeerCertificates[0].Raw)
		if hex.EncodeToString(sum[:]) != p.Fingerprint() {
			t.Error("another certificate")
		}
		seen = append(seen, p.Fingerprint())
		p.Set(false)
		if _, err := c.Get("https://127.0.0.1:47481/"); err == nil {
			t.Error("still listening")
		}
	}
	if seen[0] != seen[1] {
		t.Error("the certificate must stay the same, or the phone stops trusting it")
	}
}
