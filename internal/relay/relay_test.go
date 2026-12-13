package relay

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/senrecep/ccpulse/internal/config"
)

const payload = `{"session_id":"s-1","context_window":{"context_window_size":200000},"model":{"id":"m"}}`

func TestBody(t *testing.T) {
	cfg := config.Default().Relay
	b, sid, ok := Body([]byte(payload), cfg)
	if !ok || sid != "s-1" {
		t.Fatalf("ok=%v sid=%q", ok, sid)
	}
	var m map[string]any
	json.Unmarshal(b, &m)
	if m["session_id"] != "s-1" || m["context_window_size"] != float64(200000) || m["hook_type"] != "StatusLine" {
		t.Errorf("body: %s", b)
	}
	if _, _, ok := Body([]byte(`{"session_id":"s-1"}`), cfg); ok {
		t.Error("missing field must skip the send")
	}
	if _, _, ok := Body([]byte(`not json`), cfg); ok {
		t.Error("bad json must skip the send")
	}
}

func TestCheckURL(t *testing.T) {
	ok := []string{"http://127.0.0.1:1/x", "http://localhost/x", "http://[::1]:9/x"}
	bad := []string{"https://127.0.0.1/x", "http://example.test/x", "http://10.0.0.1/x", "file:///etc/passwd", "http:///x", "ftp://127.0.0.1/"}
	for _, u := range ok {
		if _, err := (config.Relay{URL: u}).CheckURL(); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	for _, u := range bad {
		if _, err := (config.Relay{URL: u}).CheckURL(); err == nil {
			t.Errorf("%s: want error", u)
		}
	}
	if _, err := (config.Relay{URL: "http://example.test/x", AllowRemote: true}).CheckURL(); err != nil {
		t.Errorf("allow_remote: %v", err)
	}
}

func TestSendDedupe(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("CHIRP_NOTIFICATION_ID", "n-42")
	var hits atomic.Int32
	var last atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		last.Store(r.URL.RequestURI() + " " + string(b))
		hits.Add(1)
	}))
	defer srv.Close()
	cfg := config.Default().Relay
	cfg.URL = srv.URL + "/hook"
	cfg.DialTimeoutMS, cfg.WaitMS = 500, 500
	Send([]byte(payload), cfg)
	Send([]byte(payload), cfg)
	if hits.Load() != 1 {
		t.Errorf("dedupe: %d hits", hits.Load())
	}
	if s, _ := last.Load().(string); !strings.HasPrefix(s, "/hook?chirp_session_id=n-42 ") || !strings.Contains(s, `"session_id":"s-1"`) {
		t.Errorf("request: %q", s)
	}
	cfg.Dedupe = false
	Send([]byte(payload), cfg)
	if hits.Load() != 2 {
		t.Errorf("no dedupe: %d hits", hits.Load())
	}
	// Remote targets are refused without allow_remote, even when reachable.
	cfg.URL = "http://example.test/hook"
	Send([]byte(payload), cfg)
	if hits.Load() != 2 {
		t.Error("remote send")
	}
}
