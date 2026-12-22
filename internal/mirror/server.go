package mirror

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"orbit/internal/capture"
	"orbit/internal/core"

	"github.com/google/uuid"
)

// View is one received copy, opened and ready to be looked at.
type View struct {
	Handler http.Handler
	Add     func(ctx context.Context, c core.Capture) (core.Capture, error)
	Close   func()
}

// Server is the copy. It shows what the laptop sent, takes thoughts, and
// changes nothing else.
type Server struct {
	Key      string
	Password string
	Storage  Storage
	Log      *slog.Logger
	Dir      string // for the opened copy; may be lost at any time
	Open     func(ctx context.Context, path string, at time.Time, loc *time.Location) (View, error)

	mu    sync.RWMutex
	view  *View
	loc   *time.Location
	turn  sync.Mutex // one copy is received at a time
	tries tries
}

const (
	cookieName  = "orbit"
	stayFor     = 30 * 24 * time.Hour
	maxSnapshot = 200 << 20
	minPassword = 12
)

func (s *Server) Start(ctx context.Context) error {
	if err := ValidKey(s.Key); err != nil {
		return err
	}
	if len([]rune(s.Password)) < minPassword {
		return errors.New("ORBIT_COPY_PASSWORD must have at least 12 characters, because this copy is on the open internet")
	}
	sealed, at, err := s.Storage.Load(ctx)
	if err != nil || sealed == nil {
		return err
	}
	raw, err := newBox(s.Key).open(sealed)
	if err != nil {
		s.Log.Warn("the stored copy is from another key; waiting for the laptop", "error", err)
		return nil
	}
	return s.show(ctx, raw, at)
}

// show opens a snapshot: a line with the offset from UTC, then the database.
func (s *Server) show(ctx context.Context, packed []byte, at time.Time) error {
	line, zipped, ok := bytes.Cut(packed, []byte("\n"))
	offset, err := strconv.Atoi(string(line))
	if !ok || err != nil || offset < -14*3600 || offset > 14*3600 {
		return errors.New("the copy is damaged")
	}
	z, err := gzip.NewReader(bytes.NewReader(zipped))
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(s.Dir, "orbit-")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "orbit.db")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(z, maxSnapshot+1))
	if err = errors.Join(err, f.Close()); err == nil && n > maxSnapshot {
		err = errors.New("the copy is too large")
	}
	loc := time.FixedZone("", offset)
	var v View
	if err == nil {
		v, err = s.Open(ctx, path, at, loc)
	}
	if err != nil {
		os.RemoveAll(dir)
		return err
	}
	// Thoughts that the laptop hasn't taken yet stay visible.
	waiting, err := s.waiting(ctx)
	if err != nil {
		v.Close()
		os.RemoveAll(dir)
		return err
	}
	for _, t := range waiting {
		if _, err := v.Add(ctx, asCapture(t, loc)); err != nil {
			s.Log.Warn("could not show a waiting thought", "error", err)
		}
	}
	closeStore := v.Close
	v.Close = func() { closeStore(); os.RemoveAll(dir) }
	s.mu.Lock()
	old := s.view
	s.view, s.loc = &v, loc
	s.mu.Unlock() // nobody reads the old one any more: readers hold the lock
	if old != nil {
		old.Close()
	}
	return nil
}

func asCapture(t Thought, loc *time.Location) core.Capture {
	return core.Capture{ID: t.ID, Body: t.Body, Source: "web", CreatedAt: t.At, Suggestions: capture.Suggest(t.Body, t.At.In(loc))}
}

func (s *Server) waiting(ctx context.Context) ([]Thought, error) {
	all, err := s.Storage.Thoughts(ctx)
	if err != nil {
		return nil, err
	}
	out := []Thought{}
	b := newBox(s.Key)
	for id, sealed := range all {
		raw, err := b.open(sealed)
		var t Thought
		if err == nil {
			err = json.Unmarshal(raw, &t)
		}
		if err != nil {
			s.Log.Warn("a waiting thought can't be read", "id", id, "error", err)
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok\n") }) // for the ping that keeps it awake
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("GET /copy/v1/thoughts", s.laptop(func(w http.ResponseWriter, r *http.Request) error {
		list, err := s.waiting(r.Context())
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(list)
	}))
	mux.HandleFunc("POST /copy/v1/push", s.laptop(s.receive))
	mux.HandleFunc("DELETE /copy/v1/copy", s.laptop(s.clear))
	mux.HandleFunc("/", s.serve)
	csrf := http.NewCrossOriginProtection()
	guarded := csrf.Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		guarded.ServeHTTP(w, r)
	})
}

func (s *Server) laptop(next func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
	want := []byte("Bearer " + pushToken(s.Key))
	return func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			http.Error(w, "unknown key", http.StatusUnauthorized)
			return
		}
		if err := next(w, r); err != nil {
			s.Log.Error("exchange with the laptop failed", "error", err)
			http.Error(w, "failed", http.StatusInternalServerError)
		}
	}
}

func (s *Server) receive(w http.ResponseWriter, r *http.Request) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSnapshot))
	if err != nil {
		return err
	}
	var got []string
	if err := json.Unmarshal([]byte(r.Header.Get("X-Orbit-Got")), &got); err != nil {
		return err
	}
	offset, err := strconv.Atoi(r.Header.Get("X-Orbit-Offset"))
	if err != nil {
		return err
	}
	packed := append([]byte(strconv.Itoa(offset)+"\n"), body...)
	now := time.Now().UTC()
	// Opened before it is kept, so a damaged one never replaces a good one.
	if err := s.show(r.Context(), packed, now); err != nil {
		return err
	}
	if err := s.Storage.Save(r.Context(), newBox(s.Key).seal(packed), now); err != nil {
		return err
	}
	if err := s.Storage.Forget(r.Context(), got); err != nil { // they are in the snapshot now
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) clear(w http.ResponseWriter, r *http.Request) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	if err := s.Storage.Clear(r.Context()); err != nil {
		return err
	}
	s.mu.Lock()
	old := s.view
	s.view = nil
	s.mu.Unlock()
	if old != nil {
		old.Close()
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func problem(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	isAPI := strings.HasPrefix(r.URL.Path, "/api/")
	if !s.signedIn(r) {
		if isAPI {
			problem(w, http.StatusUnauthorized, "signed_out", "Sign in first.")
		} else if r.Method == http.MethodGet {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
		} else {
			http.Error(w, "sign in first", http.StatusUnauthorized)
		}
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.view == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		page.Execute(w, pageData{Message: "Nothing has arrived from your laptop yet. It sends a copy every 15 minutes while Orbit runs there."})
		return
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/captures":
		s.addThought(w, r)
		return
	case isAPI && r.Method != http.MethodGet && r.Method != http.MethodHead && r.URL.Path != "/api/v1/ask",
		strings.HasPrefix(r.URL.Path, "/api/device/"), strings.HasPrefix(r.URL.Path, "/api/v1/ai/"):
		problem(w, http.StatusForbidden, "copy", "This is a copy, for reading and saving thoughts. Make this change on your laptop.")
		return
	}
	// The handler inside only answers to this computer. The sign-in above and
	// the origin check around it stand in for that here.
	inner := r.Clone(r.Context())
	inner.Host = "localhost"
	inner.Header.Del("Origin")
	inner.Header.Del("Sec-Fetch-Site")
	inner.Header.Del("Cookie")
	if isAPI {
		w.Header().Set("Cache-Control", "no-store")
	}
	s.view.Handler.ServeHTTP(w, inner)
}

func (s *Server) addThought(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID        string     `json:"id"`
		Body      string     `json:"body"`
		CreatedAt *time.Time `json:"created_at"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil || strings.TrimSpace(in.Body) == "" {
		problem(w, http.StatusBadRequest, "invalid", "Write something first.")
		return
	}
	if _, err := uuid.Parse(in.ID); err != nil {
		in.ID = core.NewID()
	}
	t := Thought{ID: in.ID, Body: in.Body, At: time.Now().UTC()}
	if in.CreatedAt != nil && in.CreatedAt.Before(t.At) {
		t.At = *in.CreatedAt
	}
	raw, _ := json.Marshal(t)
	// Kept where it survives a restart before anyone is told it is saved.
	err := s.Storage.AddThought(r.Context(), t.ID, newBox(s.Key).seal(raw))
	var c core.Capture
	if err == nil {
		c, err = s.view.Add(r.Context(), asCapture(t, s.loc))
	}
	if err != nil {
		s.Log.Error("could not keep a thought", "error", err)
		problem(w, http.StatusInternalServerError, "internal", "That could not be saved. Your text is still here.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(c)
}

// A session is its end time, signed with the key and the password. Changing
// either one signs every device out.
func (s *Server) sign(until string) string {
	m := hmac.New(sha256.New, derive(s.Key+"\n"+s.Password, "session"))
	m.Write([]byte(until))
	return hex.EncodeToString(m.Sum(nil))
}

func (s *Server) signedIn(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	until, mac, _ := strings.Cut(c.Value, ".")
	end, err := strconv.ParseInt(until, 10, 64)
	return err == nil && hmac.Equal([]byte(mac), []byte(s.sign(until))) && time.Now().Unix() < end
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if s.signedIn(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	page.Execute(w, pageData{Form: true})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	fail := func(status int, message string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		page.Execute(w, pageData{Form: true, Message: message})
	}
	if !s.tries.take(time.Now()) {
		fail(http.StatusTooManyRequests, "Too many tries. Wait a minute.")
		return
	}
	given, want := sha256.Sum256([]byte(r.PostFormValue("password"))), sha256.Sum256([]byte(s.Password))
	if subtle.ConstantTimeCompare(given[:], want[:]) != 1 {
		fail(http.StatusUnauthorized, "That isn't the password.")
		return
	}
	end := time.Now().Add(stayFor)
	until := strconv.FormatInt(end.Unix(), 10)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: until + "." + s.sign(until), Path: "/", Expires: end, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// tries allows ten passwords a minute, from everyone together. An address
// tells little behind a host's proxy, and only one person signs in here.
type tries struct {
	mu    sync.Mutex
	since time.Time
	n     int
}

func (t *tries) take(now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if now.Sub(t.since) > time.Minute {
		t.since, t.n = now, 0
	}
	t.n++
	return t.n <= 10
}

type pageData struct {
	Form    bool
	Message string
}

var page = template.Must(template.New("").Parse(`<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>Orbit</title>
<style>
:root{color-scheme:dark}body{margin:0;min-height:100dvh;display:grid;place-items:center;background:#0f1615;color:#e6ecea;font:17px/1.5 system-ui,sans-serif}
main{width:min(340px,86vw)}h1{font-size:26px;font-weight:550;margin:0 0 20px}label{display:block;color:#9fb0ab;font-size:15px}
input,button{width:100%;box-sizing:border-box;font:inherit;border-radius:9px;padding:11px 13px}input{margin:5px 0 14px;border:1px solid #2a3735;background:#182221;color:inherit}
button{border:0;background:#a9d3bd;color:#10201a;font-weight:600;cursor:pointer}:focus-visible{outline:2px solid #a9d3bd;outline-offset:2px}p{color:#e0b36a}
</style><main><h1>Orbit</h1>{{if .Message}}<p role="alert">{{.Message}}</p>{{end}}{{if .Form}}<form method="post" action="/login"><label>Password<input type="password" name="password" autocomplete="current-password" required autofocus></label><button>Sign in</button></form>{{end}}</main></html>`))
