package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"MyAnonRefresher/internal/config"
	"MyAnonRefresher/internal/httpx"
	"MyAnonRefresher/internal/state"
)

// fakeServers serves MAM's jsonIp.php and dynamicSeedbox.php plus ipinfo.io's /json.
type fakeServers struct {
	mu            sync.Mutex
	mamIP         string
	ipinfoIP      string
	update        func(w http.ResponseWriter, r *http.Request)
	ipinfoCalls   int
	ipinfoBadOnce bool
	ipinfo429     bool
	cookiesSeen   []string
	userAgents    []string
}

func newFake(t *testing.T) (*fakeServers, *httptest.Server) {
	f := &fakeServers{mamIP: "1.1.1.1", ipinfoIP: "1.1.1.1"}
	f.update = func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"Success": true, "msg": "No Change", "ip": f.mamIP, "ASN": 64500, "AS": "Example"})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.userAgents = append(f.userAgents, r.UserAgent())
		switch r.URL.Path {
		case "/json/jsonIp.php":
			writeJSON(w, 200, map[string]any{"ip": f.mamIP, "ASN": 64500, "AS": "Example"})
		case "/json/dynamicSeedbox.php":
			ck, _ := r.Cookie("mam_id")
			if ck != nil {
				f.cookiesSeen = append(f.cookiesSeen, ck.Value)
			}
			f.update(w, r)
		case "/ipinfo":
			f.ipinfoCalls++
			if f.ipinfo429 {
				writeJSON(w, 429, map[string]any{"status": 429, "error": map[string]any{"title": "Rate limit hit"}})
				return
			}
			if f.ipinfoBadOnce && f.ipinfoCalls == 1 {
				w.Write([]byte("<html>not json"))
				return
			}
			writeJSON(w, 200, map[string]any{"ip": f.ipinfoIP, "org": "AS64500 Example"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func runOnce(t *testing.T, srv *httptest.Server, stateFile, mamID string) (error, string) {
	t.Helper()
	var buf bytes.Buffer
	err := Run(context.Background(), Options{
		Config:     config.Config{MAMID: mamID, StateFile: stateFile},
		Log:        zerolog.New(&buf),
		HTTP:       httpx.NewClient(5*time.Second, "MyAnonRefresher/test"),
		MAMBaseURL: srv.URL,
		IPInfoURL:  srv.URL + "/ipinfo",
		Attempts:   3,
		Backoff:    time.Millisecond,
		Now:        time.Now,
	})
	return err, buf.String()
}

func loadState(t *testing.T, path string) state.State {
	t.Helper()
	s, err := state.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRotatedCookieIsSavedAndUsed(t *testing.T) {
	f, srv := newFake(t)
	stateFile := filepath.Join(t.TempDir(), "state.json")
	f.update = func(w http.ResponseWriter, r *http.Request) {
		if ck, _ := r.Cookie("mam_id"); ck.Value == "configured-aaaa" {
			http.SetCookie(w, &http.Cookie{Name: "mam_id", Value: "rotated-bbbb"})
		}
		writeJSON(w, 200, map[string]any{"Success": true, "msg": "Completed", "ip": "1.1.1.1", "ASN": 64500, "AS": "Example"})
	}

	err, logs := runOnce(t, srv, stateFile, "configured-aaaa")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs, "The mam_id cookie has changed: MAM replaced configu… with rotate…") {
		t.Errorf("missing rotation log:\n%s", logs)
	}
	if strings.Contains(logs, "configured-aaaa") || strings.Contains(logs, "rotated-bbbb") {
		t.Errorf("full cookie leaked into logs:\n%s", logs)
	}
	if got := loadState(t, stateFile).MAMID; got != "rotated-bbbb" {
		t.Fatalf("state mam_id = %q", got)
	}

	if err, _ := runOnce(t, srv, stateFile, "configured-aaaa"); err != nil {
		t.Fatal(err)
	}
	// A new configured mam_id replaces the rotated one.
	err, logs = runOnce(t, srv, stateFile, "new-config-cccc")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"configured-aaaa", "rotated-bbbb", "new-config-cccc"}
	if strings.Join(f.cookiesSeen, ",") != strings.Join(want, ",") {
		t.Errorf("cookies sent = %v, want %v", f.cookiesSeen, want)
	}
	if !strings.Contains(logs, "configured mam_id has changed") {
		t.Errorf("missing config change log:\n%s", logs)
	}
	for _, ua := range f.userAgents {
		if ua != "MyAnonRefresher/test" {
			t.Errorf("User-Agent = %q", ua)
		}
	}
}

func TestPreviewShowsOnlyTheStart(t *testing.T) {
	tests := map[string]string{
		"abcdefghXYZ%3D%3D": "abcdefgh…",
		"abcd":              "ab…",
		"":                  "(empty)",
	}
	for cookie, want := range tests {
		if got := preview(cookie); got != want {
			t.Errorf("preview(%q) = %q, want %q", cookie, got, want)
		}
	}
}

func TestIPMismatchMAMWinsAndChangeIsLogged(t *testing.T) {
	f, srv := newFake(t)
	stateFile := filepath.Join(t.TempDir(), "state.json")
	if err, _ := runOnce(t, srv, stateFile, "cookie"); err != nil {
		t.Fatal(err)
	}

	f.mamIP, f.ipinfoIP = "2.2.2.2", "3.3.3.3"
	err, logs := runOnce(t, srv, stateFile, "cookie")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs, `"level":"warn"`) || !strings.Contains(logs, "IP mismatch: MAM sees 2.2.2.2 (AS64500), ipinfo.io sees 3.3.3.3") {
		t.Errorf("missing mismatch warning:\n%s", logs)
	}
	if !strings.Contains(logs, "Network change: IP 1.1.1.1 → 2.2.2.2") {
		t.Errorf("missing change log:\n%s", logs)
	}
	s := loadState(t, stateFile)
	if s.IP != "2.2.2.2" || s.IPInfoIP != "3.3.3.3" {
		t.Errorf("state IP = %q, ipinfo IP = %q", s.IP, s.IPInfoIP)
	}
}

func TestBadJSONIsRetried(t *testing.T) {
	f, srv := newFake(t)
	f.ipinfoBadOnce = true
	stateFile := filepath.Join(t.TempDir(), "state.json")
	if err, _ := runOnce(t, srv, stateFile, "cookie"); err != nil {
		t.Fatal(err)
	}
	if f.ipinfoCalls != 2 {
		t.Errorf("ipinfo calls = %d, want 2", f.ipinfoCalls)
	}
	if got := loadState(t, stateFile).IPInfoIP; got != "1.1.1.1" {
		t.Errorf("ipinfo IP = %q", got)
	}
}

func TestIPInfoRateLimitFallsBackToMAM(t *testing.T) {
	f, srv := newFake(t)
	f.ipinfo429 = true
	stateFile := filepath.Join(t.TempDir(), "state.json")
	err, logs := runOnce(t, srv, stateFile, "cookie")
	if err != nil {
		t.Fatal(err)
	}
	if f.ipinfoCalls != 1 {
		t.Errorf("ipinfo calls = %d, want 1", f.ipinfoCalls)
	}
	if !strings.Contains(logs, "ipinfo.io rate-limited this IP") || !strings.Contains(logs, "set ipinfo_token") {
		t.Errorf("missing rate-limit warning:\n%s", logs)
	}
	if strings.Contains(logs, "Rate limit hit") {
		t.Errorf("raw ipinfo.io body leaked into logs:\n%s", logs)
	}
	if s := loadState(t, stateFile); s.IP != "1.1.1.1" || s.IPInfoIP != "" {
		t.Errorf("state IP = %q, ipinfo IP = %q", s.IP, s.IPInfoIP)
	}
}

func TestUpdateFailures(t *testing.T) {
	tests := []struct {
		name    string
		handler func(w http.ResponseWriter, r *http.Request)
		calls   int
		status  int
		log     string
	}{
		{
			name: "429 throttled",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, 429, map[string]any{"Success": false, "msg": "Last Change too recent", "ip": "1.1.1.1", "ASN": 64500, "AS": "Example"})
			},
			calls: 1, status: 429, log: "MAM throttled the update (429 Too Many Requests): Last Change too recent",
		},
		{
			name: "403 rejected",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, 403, map[string]any{"Success": false, "msg": "Incorrect session type", "ip": "1.1.1.1", "ASN": 64500, "AS": "Example"})
			},
			calls: 1, status: 403, log: "MAM rejected the update (403 Forbidden): Incorrect session type",
		},
		{
			name: "redirect not followed",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "/login.php", http.StatusFound)
			},
			calls: 1, status: 302, log: "the mam_id cookie is probably invalid or expired",
		},
		{
			name: "5xx retried",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "boom", http.StatusBadGateway)
			},
			calls: 3, status: 502, log: "MAM update request failed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, srv := newFake(t)
			f.update = tt.handler
			stateFile := filepath.Join(t.TempDir(), "state.json")
			err, logs := runOnce(t, srv, stateFile, "cookie")
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(logs, tt.log) {
				t.Errorf("missing %q in logs:\n%s", tt.log, logs)
			}
			if len(f.cookiesSeen) != tt.calls {
				t.Errorf("update calls = %d, want %d", len(f.cookiesSeen), tt.calls)
			}
			s := loadState(t, stateFile)
			if s.LastUpdate == nil || s.LastUpdate.HTTPStatus != tt.status || s.LastSuccessAt != nil {
				t.Errorf("state last update = %+v, last success = %v", s.LastUpdate, s.LastSuccessAt)
			}
		})
	}
}
