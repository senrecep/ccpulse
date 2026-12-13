// Package relay forwards selected stdin fields to a local HTTP endpoint, for tools that want to
// know a session's context size or id without their own hook. It is off by default, never blocks
// rendering for more than dial_timeout_ms + wait_ms, and only talks to loopback unless told otherwise.
package relay

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/senrecep/ccpulse/internal/config"
	"github.com/senrecep/ccpulse/internal/state"
)

// Body builds the JSON body from raw stdin; ok is false while any configured field is missing.
func Body(raw []byte, cfg config.Relay) (body []byte, sid string, ok bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var root any
	if dec.Decode(&root) != nil {
		return nil, "", false
	}
	out := map[string]any{}
	for k, v := range cfg.Extra {
		out[k] = v
	}
	for _, f := range cfg.Fields {
		v := lookup(root, f)
		if v == nil {
			return nil, "", false
		}
		out[f[strings.LastIndexByte(f, '.')+1:]] = v
	}
	if s, ok := lookup(root, "session_id").(string); ok {
		sid = s
	}
	body, err := json.Marshal(out)
	return body, sid, err == nil
}

func lookup(v any, path string) any {
	for _, k := range strings.Split(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

// Send posts the body once per change (when dedupe is on). Errors are silent: a relay target that
// is down must never affect the status line.
func Send(raw []byte, cfg config.Relay) {
	u, err := cfg.CheckURL()
	if err != nil {
		return
	}
	body, sid, ok := Body(raw, cfg)
	if !ok {
		return
	}
	dir := state.Dir()
	mark := filepath.Join(dir, "relay-"+state.Sha8(cfg.URL)+"-"+state.SafeID(sid))
	sum := state.Sha8(string(body))
	dedupe := cfg.Dedupe && dir != "" // no safe dir: send every change rather than trust stray files
	if dedupe {
		if b, err := os.ReadFile(mark); err == nil && string(b) == sum {
			return
		}
	}
	q := u.Query()
	keys := make([]string, 0, len(cfg.QueryFromEnv))
	for k := range cfg.QueryFromEnv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if v := os.Getenv(cfg.QueryFromEnv[k]); cfg.QueryFromEnv[k] != "" && v != "" {
			q.Set(k, v)
		}
	}
	u.RawQuery = q.Encode()
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), "80")
	}
	conn, err := net.DialTimeout("tcp", host, time.Duration(cfg.DialTimeoutMS)*time.Millisecond)
	if err != nil {
		return // target down: retry next render, nothing written
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(time.Duration(cfg.WaitMS+cfg.DialTimeoutMS) * time.Millisecond))
	if _, err := fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", u.RequestURI(), u.Host, len(body), body); err != nil {
		return
	}
	conn.Read(make([]byte, 64)) // give the server up to wait_ms to take the request
	if dedupe {
		state.WriteAtomic(mark, []byte(sum))
	}
}
