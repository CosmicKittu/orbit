package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"orbit/internal/capture"
	"orbit/internal/core"

	"github.com/skip2/go-qrcode"
)

// Devices are the browser extension and the phone. They use their own
// endpoints and tokens: a phone token can deliver activity and thoughts and
// read what to do now, and nothing else.

const (
	codeLife = 10 * time.Minute
	alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // without letters that look alike
)

// Pairing holds the one code that is valid now.
type Pairing struct {
	mu      sync.Mutex
	code    string
	kind    string
	expires time.Time
	tries   int
}

func (p *Pairing) New(kind string) (string, time.Time) {
	raw := make([]byte, 8)
	rand.Read(raw)
	for i := range raw {
		raw[i] = alphabet[int(raw[i])%len(alphabet)]
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.code, p.kind, p.expires, p.tries = string(raw), kind, time.Now().Add(codeLife), 0
	return p.code, p.expires
}

// use returns the kind of device a code was made for. A code works once, and
// a few wrong guesses end it.
func (p *Pairing) use(code string) (string, bool) {
	code = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.code == "" || time.Now().After(p.expires) {
		return "", false
	}
	if code != p.code {
		if p.tries++; p.tries >= 5 {
			p.code = ""
		}
		return "", false
	}
	p.code = ""
	return p.kind, true
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

type deviceKey struct{}

// DeviceHandler serves paired devices. It is used on this computer for the
// browser, and on the local network, if the user turned that on, for a phone.
func (a *API) DeviceHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/device/v1/pair", a.wrap(a.pair))
	known := func(pattern string, h handler) {
		next := a.wrap(h)
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || token == "" {
				writeError(w, http.StatusUnauthorized, "unpaired", "This device isn't connected to Orbit.")
				return
			}
			d, err := a.Store.DeviceByToken(r.Context(), hashToken(token))
			if errors.Is(err, core.ErrNotFound) {
				writeError(w, http.StatusUnauthorized, "unpaired", "This device isn't connected to Orbit any more.")
				return
			}
			if err != nil {
				a.Log.Error("device lookup failed", "error", err)
				writeError(w, http.StatusInternalServerError, "internal", "Something went wrong inside Orbit.")
				return
			}
			next(w, r.WithContext(context.WithValue(r.Context(), deviceKey{}, d)))
		})
	}
	known("GET /api/device/v1/context", a.deviceContext)
	known("POST /api/device/v1/sync", a.deviceSync)
	known("DELETE /api/device/v1/device", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, a.Store.DeleteDevice(r.Context(), r.Context().Value(deviceKey{}).(core.Device).ID)
	})
	mux.HandleFunc("/", a.wrap(func(http.ResponseWriter, *http.Request) (any, error) { return nil, core.ErrNotFound }))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}

func (a *API) deviceRoutes(route func(string, handler)) {
	route("GET /api/v1/devices", func(_ http.ResponseWriter, r *http.Request) (any, error) { return a.Store.Devices(r.Context()) })
	route("DELETE /api/v1/devices/{id}", remove(a.Store.DeleteDevice))
	route("POST /api/v1/devices/code", a.newCode)
}

func (a *API) newCode(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Kind string `json:"kind"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	switch in.Kind {
	case "browser":
		code, until := a.Pairing.New(in.Kind)
		return map[string]any{"code": code[:4] + "-" + code[4:], "expires_at": until}, nil
	case "phone":
		if a.Phone == nil || a.Phone.Fingerprint() == "" {
			return nil, core.InvalidError("Turn on phone sync first.")
		}
		ip := lanAddress()
		if ip == "" {
			return nil, core.InvalidError("This computer isn't on a network, so a phone can't reach it.")
		}
		code, until := a.Pairing.New(in.Kind)
		link := "orbit://pair?" + url.Values{"u": {"https://" + net.JoinHostPort(ip, strconv.Itoa(a.Phone.Port))}, "c": {code}, "f": {a.Phone.Fingerprint()}, "h": {hostURL(a.Phone.Port)}}.Encode()
		png, err := qrcode.Encode(link, qrcode.Medium, 512)
		if err != nil {
			return nil, err
		}
		return map[string]any{"link": link, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), "expires_at": until}, nil
	}
	return nil, core.InvalidError("The kind is browser or phone.")
}

func (a *API) pair(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	kind, ok := a.Pairing.use(in.Code)
	if !ok {
		return nil, core.InvalidError("That code isn't valid any more. Make a new one in Orbit.")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 80 {
		name = map[string]string{"browser": "Browser", "phone": "Phone"}[kind]
	}
	raw := make([]byte, 32)
	rand.Read(raw)
	token := base64.RawURLEncoding.EncodeToString(raw)
	d, err := a.Store.AddDevice(r.Context(), name, kind, hashToken(token))
	if err != nil {
		return nil, err
	}
	return map[string]any{"token": token, "device": d}, nil
}

// deviceContext is what a device keeps, so that it is useful on its own.
func (a *API) deviceContext(_ http.ResponseWriter, r *http.Request) (any, error) {
	set, err := a.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	focus, action, err := a.Brief.Now(r.Context(), 0)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"focus": focus, "action": action, "paused": set.Paused(time.Now()), "at": time.Now().UTC(), "breaks": set.Breaks}
	if r.Context().Value(deviceKey{}).(core.Device).Kind == "browser" {
		out["learning_sites"], out["learning_words"] = set.LearningSites, set.LearningWords
	}
	return out, nil
}

type deviceEvent struct {
	Kind    string     `json:"kind"`
	ID      string     `json:"id"` // the same for the same thing, however often it is sent
	At      time.Time  `json:"at"`
	Until   *time.Time `json:"until"`
	Title   string     `json:"title"`
	URL     string     `json:"url"`
	Seconds int        `json:"seconds"`
	Count   int        `json:"count"`
	Choice  string     `json:"choice"` // back | open
	Marked  bool       `json:"marked"` // chosen as distracting by the user
}

// deviceSync takes what a device collected while it was on its own.
func (a *API) deviceSync(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Events   []deviceEvent `json:"events"`
		Captures []struct {
			ID   string    `json:"id"`
			Body string    `json:"body"`
			At   time.Time `json:"at"`
		} `json:"captures"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	ctx := r.Context()
	d := ctx.Value(deviceKey{}).(core.Device)
	set, err := a.Store.Settings(ctx)
	if err != nil {
		return nil, err
	}
	allowed := map[string][]string{"browser": {"page_read"}, "phone": {"phone_used", "phone_pickups", "phone_pause"}}[d.Kind]
	var events []core.Event
	for _, e := range in.Events {
		title := strings.TrimSpace(e.Title)
		if !slices.Contains(allowed, e.Kind) || e.ID == "" || len(e.ID) > 200 || title == "" || e.At.After(time.Now().Add(5*time.Minute)) || time.Since(e.At) > 60*24*time.Hour {
			continue
		}
		if r := []rune(title); len(r) > 300 {
			title = string(r[:300])
		}
		link := ""
		if e.Kind == "page_read" {
			if link = cleanURL(e.URL); link == "" || !learning(set, link) && !e.Marked {
				continue // only what counts as learning is kept
			}
		}
		category := "other"
		if e.Kind == "page_read" {
			category = "learning"
		} else if e.Marked {
			category = "distracting"
		}
		payload, _ := json.Marshal(map[string]any{"seconds": min(max(0, e.Seconds), 24*3600), "count": max(0, e.Count), "choice": e.Choice, "category": category, "url": link})
		events = append(events, core.Event{Source: d.Kind, Kind: e.Kind, ExternalID: d.ID + "|" + e.ID, OccurredAt: e.At.UTC(), EndedAt: e.Until, Title: title, Payload: payload})
	}
	if !set.Paused(time.Now()) {
		if err := a.Store.PutEvents(ctx, events); err != nil {
			return nil, err
		}
	}
	for _, c := range in.Captures {
		if len(c.ID) != 36 || strings.TrimSpace(c.Body) == "" {
			continue
		}
		at := c.At
		if at.IsZero() || at.After(time.Now()) {
			at = time.Now()
		}
		if _, err := a.Store.AddCapture(ctx, core.Capture{ID: c.ID, Body: c.Body, Source: d.Kind, CreatedAt: at, Suggestions: capture.Suggest(c.Body, at.In(a.Brief.Loc))}); err != nil {
			return nil, err
		}
	}
	a.Scheduler.TriggerIfOlder(SortJob, 0)
	return a.deviceContext(w, r)
}

// cleanURL keeps the address of a page and drops everything that may carry
// something personal: logins, searches and fragments.
func cleanURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || len(raw) > 4000 {
		return ""
	}
	out := url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}
	if v := u.Query().Get("v"); v != "" && strings.HasSuffix(u.Hostname(), "youtube.com") {
		out.RawQuery = "v=" + url.QueryEscape(v)
	}
	return out.String()
}

// learning checks an address against the user's list. YouTube is decided by
// the browser, which sees the title, so it arrives marked.
func learning(set core.Settings, link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return slices.ContainsFunc(set.LearningSites, func(site string) bool {
		domain, path, _ := strings.Cut(site, "/")
		return (host == domain || strings.HasSuffix(host, "."+domain)) && strings.HasPrefix(u.Path, "/"+path)
	})
}

// PhoneServer listens on the local network while phone sync is on.
type PhoneServer struct {
	Port     int
	CertFile string // certificate and key together, readable by the user only
	Handler  http.Handler

	mu          sync.Mutex
	server      *http.Server
	fingerprint string
}

func (p *PhoneServer) Fingerprint() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.server == nil {
		return ""
	}
	return p.fingerprint
}

// Set starts or stops listening.
func (p *PhoneServer) Set(on bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if on == (p.server != nil) {
		return nil
	}
	if !on {
		err := p.server.Close()
		p.server = nil
		return err
	}
	cert, err := certificate(p.CertFile)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", ":"+strconv.Itoa(p.Port))
	if err != nil {
		return core.InvalidError("Orbit can't listen on port " + strconv.Itoa(p.Port) + ". Another program may be using it.")
	}
	sum := sha256.Sum256(cert.Certificate[0])
	p.fingerprint = hex.EncodeToString(sum[:])
	p.server = &http.Server{Handler: p.Handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}
	go p.server.ServeTLS(l, "", "")
	return nil
}

// certificate loads this computer's own certificate, or makes one. The phone
// learns its fingerprint from the QR code and trusts no other.
func certificate(path string) (tls.Certificate, error) {
	if raw, err := os.ReadFile(path); err == nil {
		return tls.X509KeyPair(raw, raw)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return tls.Certificate{}, err
	}
	template := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "Orbit"}, DNSNames: []string{"orbit.local"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(20, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	raw := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})...)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(raw, raw)
}

// hostURL still works after the router gives this computer another address,
// where the network can look up names like laptop.local.
func hostURL(port int) string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return ""
	}
	name, _, _ = strings.Cut(name, ".")
	return "https://" + net.JoinHostPort(name+".local", strconv.Itoa(port))
}

// lanAddress is this computer's address on its local network. Nothing is
// sent; asking for a route is enough to learn it.
func lanAddress() string {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer c.Close()
	ip := c.LocalAddr().(*net.UDPAddr).IP
	if ip.IsLoopback() {
		return ""
	}
	return ip.String()
}
