package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/app"
	"github.com/AxonFlix/KalyxDNS/internal/cache"
	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/AxonFlix/KalyxDNS/internal/logstore"
)

const testAuthToken = "test-only-fixture-token"

type fakeBackend struct {
	mu       sync.Mutex
	state    app.State
	entries  []logstore.Entry
	lastSeq  uint64
	calls    []string
	lastSrv  config.ServerConfig
	lastRule config.Rule
	lastUpd  app.SettingsUpdate

	serverErr   error
	ruleErr     error
	checkErr    error
	restoreErr  error
	settingsErr error
	autoErr     error
	startupErr  error
	installErr  error
	elevateErr  error
	openUIErr   error
	languageErr error
}

var _ Backend = (*fakeBackend)(nil)

func newFakeBackend() *fakeBackend {
	return &fakeBackend{state: app.State{
		Runtime: app.RuntimeView{
			Version:          app.Version,
			UIURL:            "http://127.0.0.1:19850",
			EffectiveDNSAddr: "127.0.0.1:15353",
			EffectiveDNSPort: 15353,
			APIPort:          19850,
		},
		Settings: config.DefaultSettings(),
		Network:  config.DefaultNetwork(),
		Servers: []app.ServerView{
			{ID: "srv1", Name: "One", Protocol: config.ProtocolUDP, Address: "1.1.1.1:53", Enabled: true, Role: "active", Health: "healthy"},
			{ID: "srv2", Name: "Two", Protocol: config.ProtocolUDP, Address: "8.8.8.8:53", Enabled: false, Role: "disabled", Health: "healthy"},
		},
		Rules: []config.Rule{
			{ID: "r1", Pattern: "*.example.com", Action: config.RuleAuto, Priority: 1, Enabled: true},
		},
		AutoDNS: app.AutoDNSView{Desired: false, Active: false, Compatible: true},
	}}
}

func copyState(in app.State) app.State {
	out := in
	out.Servers = append([]app.ServerView(nil), in.Servers...)
	out.Rules = append([]config.Rule(nil), in.Rules...)
	return out
}

func (b *fakeBackend) recordLocked(label string) {
	b.calls = append(b.calls, label)
}

func (b *fakeBackend) hasCall(prefix string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, call := range b.calls {
		if strings.HasPrefix(call, prefix) {
			return true
		}
	}
	return false
}

func (b *fakeBackend) setEntries(entries []logstore.Entry, lastSeq uint64) {
	b.mu.Lock()
	b.entries = entries
	b.lastSeq = lastSeq
	b.mu.Unlock()
}

func (b *fakeBackend) setError(target string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch target {
	case "server":
		b.serverErr = err
	case "rule":
		b.ruleErr = err
	case "check":
		b.checkErr = err
	case "restore":
		b.restoreErr = err
	case "settings":
		b.settingsErr = err
	case "auto":
		b.autoErr = err
	case "startup":
		b.startupErr = err
	case "install":
		b.installErr = err
	case "elevate":
		b.elevateErr = err
	case "open-ui":
		b.openUIErr = err
	case "language":
		b.languageErr = err
	}
}

func (b *fakeBackend) State() app.State {
	b.mu.Lock()
	defer b.mu.Unlock()
	return copyState(b.state)
}

func (b *fakeBackend) Logs(after uint64) []logstore.Entry {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]logstore.Entry, 0)
	for _, entry := range b.entries {
		if entry.Seq > after {
			out = append(out, entry)
		}
	}
	return out
}

func (b *fakeBackend) LastLogSeq() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lastSeq
}

func (b *fakeBackend) ClearLogs() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("ClearLogs")
	b.entries = nil
	return b.lastSeq
}

func (b *fakeBackend) FlushCache() cache.Stats {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("FlushCache")
	return cache.Stats{Entries: 0, MaxEntries: 5000}
}

func (b *fakeBackend) CheckAll(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("CheckAll")
	return b.checkErr
}

func (b *fakeBackend) AddServer(input config.ServerConfig) (config.ServerConfig, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("AddServer")
	b.lastSrv = input
	if b.serverErr != nil {
		return config.ServerConfig{}, b.serverErr
	}
	input.ID = "srv_created"
	b.state.Servers = append(b.state.Servers, app.ServerView{ID: input.ID, Name: input.Name, Protocol: input.Protocol, Address: input.Address, Bootstrap: input.Bootstrap, Enabled: input.Enabled})
	return input, nil
}

func (b *fakeBackend) UpdateServer(id string, input config.ServerConfig) (config.ServerConfig, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("UpdateServer:" + id)
	b.lastSrv = input
	if b.serverErr != nil {
		return config.ServerConfig{}, b.serverErr
	}
	for i := range b.state.Servers {
		if b.state.Servers[i].ID == id {
			input.ID = id
			b.state.Servers[i].Name = input.Name
			b.state.Servers[i].Protocol = input.Protocol
			b.state.Servers[i].Address = input.Address
			b.state.Servers[i].Bootstrap = input.Bootstrap
			b.state.Servers[i].Enabled = input.Enabled
			return input, nil
		}
	}
	return config.ServerConfig{}, fmt.Errorf("sunucu bulunamadı")
}

func (b *fakeBackend) DeleteServer(id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("DeleteServer:" + id)
	if b.serverErr != nil {
		return b.serverErr
	}
	for i := range b.state.Servers {
		if b.state.Servers[i].ID == id {
			b.state.Servers = append(b.state.Servers[:i], b.state.Servers[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("sunucu bulunamadı")
}

func (b *fakeBackend) AddRule(input config.Rule) (config.Rule, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("AddRule")
	b.lastRule = input
	if b.ruleErr != nil {
		return config.Rule{}, b.ruleErr
	}
	input.ID = "rule_created"
	input.Priority = len(b.state.Rules) + 1
	b.state.Rules = append(b.state.Rules, input)
	return input, nil
}

func (b *fakeBackend) UpdateRule(id string, input config.Rule) (config.Rule, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("UpdateRule:" + id)
	b.lastRule = input
	if b.ruleErr != nil {
		return config.Rule{}, b.ruleErr
	}
	for i := range b.state.Rules {
		if b.state.Rules[i].ID == id {
			input.ID = id
			input.Priority = b.state.Rules[i].Priority
			b.state.Rules[i] = input
			return input, nil
		}
	}
	return config.Rule{}, fmt.Errorf("kural bulunamadı")
}

func (b *fakeBackend) DeleteRule(id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("DeleteRule:" + id)
	if b.ruleErr != nil {
		return b.ruleErr
	}
	for i := range b.state.Rules {
		if b.state.Rules[i].ID == id {
			b.state.Rules = append(b.state.Rules[:i], b.state.Rules[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("kural bulunamadı")
}

func (b *fakeBackend) MoveRule(id string, direction int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked(fmt.Sprintf("MoveRule:%s:%d", id, direction))
	return b.ruleErr
}

func (b *fakeBackend) UpdateSettings(update app.SettingsUpdate) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("UpdateSettings")
	b.lastUpd = update
	return b.settingsErr
}

func (b *fakeBackend) SetLanguage(language string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("SetLanguage:" + language)
	return b.languageErr
}

func (b *fakeBackend) SetAutoDNS(enabled bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked(fmt.Sprintf("SetAutoDNS:%t", enabled))
	if b.autoErr != nil {
		return b.autoErr
	}
	b.state.AutoDNS.Desired = enabled
	return nil
}

func (b *fakeBackend) RestoreDNS() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("RestoreDNS")
	return b.restoreErr
}

func (b *fakeBackend) SetStartWithWindows(enabled bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked(fmt.Sprintf("SetStartWithWindows:%t", enabled))
	return b.startupErr
}

func (b *fakeBackend) Install() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("Install")
	return b.installErr
}

func (b *fakeBackend) RequestElevation() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("RequestElevation")
	return b.elevateErr
}

func (b *fakeBackend) OpenUIWindow() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordLocked("OpenUIWindow")
	return b.openUIErr
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func startAPIServer(t *testing.T, backend Backend, token string) (*Server, string, *http.Client) {
	t.Helper()
	srv, err := New(backend, Options{Port: freeTCPPort(t), Token: token, Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := srv.Start(); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})
	return srv, srv.URL(), &http.Client{Timeout: 5 * time.Second}
}

func send(t *testing.T, client *http.Client, method, url, token, host, contentType string, body []byte) (int, []byte, http.Header) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if host != "" {
		req.Host = host
	}
	if token != "" {
		req.Header.Set("X-Kalyx-Token", token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return resp.StatusCode, data, resp.Header
}

func sendJSON(t *testing.T, client *http.Client, method, url, token string, value any) (int, []byte, http.Header) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	return send(t, client, method, url, token, "", "application/json", data)
}

func sendRaw(t *testing.T, client *http.Client, method, url, token, raw string) (int, []byte, http.Header) {
	t.Helper()
	return send(t, client, method, url, token, "", "application/json", []byte(raw))
}

func TestHealthStaticAssetsSecurityAndAuth(t *testing.T) {
	backend := newFakeBackend()
	srv, base, client := startAPIServer(t, backend, testAuthToken)
	if srv.Token() != testAuthToken {
		t.Errorf("Token() = %q", srv.Token())
	}

	status, body, header := send(t, client, http.MethodGet, base+"/api/health", "", "", "", nil)
	if status != http.StatusOK || !strings.Contains(string(body), `"status":"ok"`) || !strings.Contains(string(body), app.Version) {
		t.Errorf("health = %d %s", status, body)
	}
	if header.Get("X-Content-Type-Options") != "nosniff" || header.Get("Cache-Control") != "no-store" {
		t.Errorf("security headers missing: %v", header)
	}

	status, body, header = send(t, client, http.MethodGet, base+"/", "", "", "", nil)
	if status != http.StatusOK {
		t.Fatalf("GET / = %d %s", status, body)
	}
	html := string(body)
	if !strings.Contains(html, `name="kalyx-token" content="`+testAuthToken+`"`) {
		t.Error("index HTML does not contain the injected session token")
	}
	if strings.Contains(html, "__KALYX_TOKEN__") {
		t.Error("index HTML still contains the token placeholder")
	}
	csp := header.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'self'", "script-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP missing %q: %s", want, csp)
		}
	}
	if header.Get("X-Frame-Options") != "DENY" || header.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("frame/referrer headers = %v", header)
	}
	if !strings.HasPrefix(header.Get("Content-Type"), "text/html") {
		t.Errorf("index content type = %q", header.Get("Content-Type"))
	}

	assets := []struct {
		path, contentType, needle string
	}{
		{"/assets/app.js", "javascript", "KalyxDNS"},
		{"/assets/i18n.js", "javascript", "KalyxDNS"},
		{"/assets/styles.css", "text/css", "#0c0f14"},
		{"/assets/logo.png", "image/png", ""},
		{"/favicon.ico", "image/x-icon", ""},
	}
	for _, asset := range assets {
		status, content, hdr := send(t, client, http.MethodGet, base+asset.path, "", "", "", nil)
		if status != http.StatusOK {
			t.Errorf("GET %s = %d", asset.path, status)
			continue
		}
		if !strings.Contains(hdr.Get("Content-Type"), asset.contentType) {
			t.Errorf("%s content type = %q, want %q", asset.path, hdr.Get("Content-Type"), asset.contentType)
		}
		if len(content) == 0 || (asset.needle != "" && !strings.Contains(string(content), asset.needle)) {
			t.Errorf("%s content missing or lacks %q (%d bytes)", asset.path, asset.needle, len(content))
		}
		if strings.Contains(string(content), testAuthToken) && asset.path != "/assets/app.js" {
			t.Errorf("%s unexpectedly contains the session token", asset.path)
		}
	}

	// Unknown routes and wrong methods.
	status, body, _ = send(t, client, http.MethodGet, base+"/does-not-exist", "", "", "", nil)
	if status != http.StatusNotFound || !strings.Contains(string(body), "bulunamadı") {
		t.Errorf("unknown route = %d %s", status, body)
	}
	status, _, hdr := send(t, client, http.MethodPost, base+"/api/state", testAuthToken, "", "application/json", []byte("{}"))
	if status != http.StatusMethodNotAllowed || hdr.Get("Allow") != "GET" {
		t.Errorf("POST /api/state = %d Allow=%q", status, hdr.Get("Allow"))
	}
	status, _, _ = send(t, client, http.MethodPost, base+"/", "", "", "", nil)
	if status != http.StatusMethodNotAllowed {
		t.Errorf("POST / = %d, want 405", status)
	}
	status, _, _ = send(t, client, http.MethodPost, base+"/assets/app.js", "", "", "", nil)
	if status != http.StatusMethodNotAllowed {
		t.Errorf("POST /assets/app.js = %d, want 405", status)
	}
	status, _, _ = send(t, client, http.MethodGet, base+"/assets/nope.js", "", "", "", nil)
	if status != http.StatusNotFound {
		t.Errorf("missing asset = %d, want 404", status)
	}

	// Host header validation defeats DNS rebinding.
	status, body, _ = send(t, client, http.MethodGet, base+"/", "", "evil.example", "", nil)
	if status != http.StatusForbidden || strings.Contains(string(body), testAuthToken) {
		t.Errorf("bad Host = %d %s", status, body)
	}
	status, _, _ = send(t, client, http.MethodGet, base+"/api/health", "", "evil.example:80", "", nil)
	if status != http.StatusForbidden {
		t.Errorf("bad Host health = %d, want 403", status)
	}

	// API requires the per-run token.
	status, body, _ = send(t, client, http.MethodGet, base+"/api/state", "", "", "", nil)
	if status != http.StatusUnauthorized || strings.Contains(string(body), testAuthToken) {
		t.Errorf("state without token = %d %s", status, body)
	}
	status, _, _ = send(t, client, http.MethodGet, base+"/api/state", "wrong-token", "", "", nil)
	if status != http.StatusUnauthorized {
		t.Errorf("state with wrong token = %d, want 401", status)
	}
	status, body, _ = send(t, client, http.MethodGet, base+"/api/state", testAuthToken, "", "", nil)
	if status != http.StatusOK {
		t.Fatalf("state with token = %d %s", status, body)
	}
	if strings.Contains(string(body), testAuthToken) {
		t.Error("state response leaked the session token")
	}
	var state app.State
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if state.Runtime.Version != app.Version || len(state.Servers) != 2 || len(state.Rules) != 1 {
		t.Errorf("unexpected state payload: %+v", state)
	}
	status, _, _ = send(t, client, http.MethodGet, base+"/api/nope", testAuthToken, "", "", nil)
	if status != http.StatusNotFound {
		t.Errorf("unknown API endpoint = %d, want 404", status)
	}
}

func TestLogsAndCacheEndpoints(t *testing.T) {
	backend := newFakeBackend()
	baseTime := time.Unix(1_700_000_000, 0).UTC()
	backend.setEntries([]logstore.Entry{
		{Seq: 1, Time: baseTime, Domain: "one.test", QType: "A", Server: "One", DurationMs: 1.5, Cache: "MISS", RCode: "NOERROR"},
		{Seq: 2, Time: baseTime.Add(time.Second), Domain: "two.test", QType: "AAAA", Server: "One", DurationMs: 0.4, Cache: "HIT", RCode: "NOERROR"},
	}, 2)
	_, base, client := startAPIServer(t, backend, testAuthToken)

	status, body, _ := send(t, client, http.MethodGet, base+"/api/logs?after=1", testAuthToken, "", "", nil)
	if status != http.StatusOK {
		t.Fatalf("GET logs = %d %s", status, body)
	}
	var logsResp struct {
		Logs    []logstore.Entry `json:"logs"`
		LastSeq uint64           `json:"last_seq"`
	}
	if err := json.Unmarshal(body, &logsResp); err != nil {
		t.Fatal(err)
	}
	if len(logsResp.Logs) != 1 || logsResp.Logs[0].Seq != 2 || logsResp.Logs[0].Domain != "two.test" || logsResp.LastSeq != 2 {
		t.Errorf("logs response = %+v", logsResp)
	}
	status, body, _ = send(t, client, http.MethodGet, base+"/api/logs?after=0", testAuthToken, "", "", nil)
	if status != http.StatusOK {
		t.Fatalf("GET logs all = %d", status)
	}
	if err := json.Unmarshal(body, &logsResp); err != nil || len(logsResp.Logs) != 2 {
		t.Errorf("logs after=0 = %+v, err=%v", logsResp, err)
	}
	status, _, _ = send(t, client, http.MethodGet, base+"/api/logs?after=notanumber", testAuthToken, "", "", nil)
	if status != http.StatusBadRequest {
		t.Errorf("invalid after parameter = %d, want 400", status)
	}

	status, body, _ = send(t, client, http.MethodDelete, base+"/api/logs", testAuthToken, "", "application/json", []byte("{}"))
	if status != http.StatusOK {
		t.Fatalf("DELETE logs = %d %s", status, body)
	}
	var clearResp struct {
		OK      bool             `json:"ok"`
		LastSeq uint64           `json:"last_seq"`
		Logs    []logstore.Entry `json:"logs"`
	}
	if err := json.Unmarshal(body, &clearResp); err != nil {
		t.Fatal(err)
	}
	if !clearResp.OK || clearResp.LastSeq != 2 || len(clearResp.Logs) != 0 {
		t.Errorf("clear logs response = %+v", clearResp)
	}
	if !backend.hasCall("ClearLogs") {
		t.Error("ClearLogs was not called")
	}
	status, body, _ = send(t, client, http.MethodGet, base+"/api/logs", testAuthToken, "", "", nil)
	if status != http.StatusOK {
		t.Fatalf("GET logs after clear = %d", status)
	}
	if err := json.Unmarshal(body, &logsResp); err != nil {
		t.Fatal(err)
	}
	if logsResp.Logs == nil || len(logsResp.Logs) != 0 || logsResp.LastSeq != 2 {
		t.Errorf("logs after clear = %+v (logs must be an empty array, seq monotonic)", logsResp)
	}

	status, body, _ = send(t, client, http.MethodPost, base+"/api/cache/flush", testAuthToken, "", "application/json", []byte("{}"))
	if status != http.StatusOK || !strings.Contains(string(body), `"ok":true`) || !backend.hasCall("FlushCache") {
		t.Errorf("cache flush = %d %s", status, body)
	}
	status, _, hdr := send(t, client, http.MethodGet, base+"/api/cache/flush", testAuthToken, "", "", nil)
	if status != http.StatusMethodNotAllowed || hdr.Get("Allow") != "POST" {
		t.Errorf("GET cache flush = %d Allow=%q", status, hdr.Get("Allow"))
	}

	status, body, _ = send(t, client, http.MethodPost, base+"/api/servers/check", testAuthToken, "", "application/json", []byte("{}"))
	if status != http.StatusOK || !backend.hasCall("CheckAll") {
		t.Errorf("check all = %d %s", status, body)
	}
	backend.setError("check", errors.New("probe patladı"))
	status, body, _ = send(t, client, http.MethodPost, base+"/api/servers/check", testAuthToken, "", "application/json", []byte("{}"))
	if status != http.StatusInternalServerError || !strings.Contains(string(body), "probe patladı") {
		t.Errorf("check all backend error = %d %s", status, body)
	}
}

func TestServerEndpoints(t *testing.T) {
	backend := newFakeBackend()
	_, base, client := startAPIServer(t, backend, testAuthToken)

	// enabled omitted -> true
	status, body, _ := sendJSON(t, client, http.MethodPost, base+"/api/servers", testAuthToken, map[string]any{
		"name": "New DoT", "protocol": "dot", "address": "dot.example.com:853", "bootstrap": []string{"1.1.1.1"},
	})
	if status != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("POST server = %d %s", status, body)
	}
	last := backend.lastSrv
	if !last.Enabled || last.Name != "New DoT" || last.Protocol != config.ProtocolDoT || last.Address != "dot.example.com:853" || len(last.Bootstrap) != 1 {
		t.Errorf("decoded add payload = %+v", last)
	}

	// explicitly disabled
	status, _, _ = sendJSON(t, client, http.MethodPost, base+"/api/servers", testAuthToken, map[string]any{
		"name": "Disabled", "protocol": "udp", "address": "1.1.1.1:53", "bootstrap": []string{}, "enabled": false,
	})
	if status != http.StatusOK || backend.lastSrv.Enabled {
		t.Errorf("disabled add = %d last=%+v", status, backend.lastSrv)
	}

	// unknown field is rejected by strict decoding
	status, body, _ = sendRaw(t, client, http.MethodPost, base+"/api/servers", testAuthToken, `{"name":"Bad","protocol":"udp","address":"1.1.1.1","bogus":true}`)
	if status != http.StatusBadRequest || !strings.Contains(string(body), "Bogus") && !strings.Contains(string(body), "bogus") {
		t.Errorf("unknown field = %d %s", status, body)
	}
	status, _, _ = sendRaw(t, client, http.MethodPost, base+"/api/servers", testAuthToken, `{not json`)
	if status != http.StatusBadRequest {
		t.Errorf("invalid JSON = %d, want 400", status)
	}

	// update without enabled preserves the existing enabled flag (srv1=true)
	status, body, _ = sendJSON(t, client, http.MethodPut, base+"/api/servers/srv1", testAuthToken, map[string]any{
		"name": "Updated One", "protocol": "udp", "address": "1.1.1.1:53", "bootstrap": []string{},
	})
	if status != http.StatusOK || !backend.lastSrv.Enabled || backend.lastSrv.Name != "Updated One" || backend.lastSrv.ID != "" {
		t.Errorf("PUT server preserve enabled = %d body=%s last=%+v", status, body, backend.lastSrv)
	}
	// explicit enabled=false wins
	status, _, _ = sendJSON(t, client, http.MethodPut, base+"/api/servers/srv1", testAuthToken, map[string]any{
		"name": "Updated One", "protocol": "udp", "address": "1.1.1.1:53", "enabled": false,
	})
	if status != http.StatusOK || backend.lastSrv.Enabled {
		t.Errorf("PUT server disable = %d last=%+v", status, backend.lastSrv)
	}
	// unknown server id is reported by the backend
	status, body, _ = sendJSON(t, client, http.MethodPut, base+"/api/servers/missing", testAuthToken, map[string]any{
		"name": "Missing", "protocol": "udp", "address": "1.1.1.1:53",
	})
	if status != http.StatusBadRequest || !strings.Contains(string(body), "bulunamadı") {
		t.Errorf("PUT missing server = %d %s", status, body)
	}

	status, body, _ = send(t, client, http.MethodDelete, base+"/api/servers/srv1", testAuthToken, "", "", nil)
	if status != http.StatusOK || !backend.hasCall("DeleteServer:srv1") {
		t.Errorf("DELETE server = %d %s", status, body)
	}
	status, body, _ = send(t, client, http.MethodDelete, base+"/api/servers/srv1", testAuthToken, "", "", nil)
	if status != http.StatusBadRequest || !strings.Contains(string(body), "bulunamadı") {
		t.Errorf("DELETE missing server = %d %s", status, body)
	}
	status, _, hdr := send(t, client, http.MethodGet, base+"/api/servers", testAuthToken, "", "", nil)
	if status != http.StatusMethodNotAllowed || hdr.Get("Allow") != "POST" {
		t.Errorf("GET servers = %d Allow=%q", status, hdr.Get("Allow"))
	}
	backend.setError("server", errors.New("kayıt hatası"))
	status, body, _ = sendJSON(t, client, http.MethodPost, base+"/api/servers", testAuthToken, map[string]any{
		"name": "Err", "protocol": "udp", "address": "1.1.1.1:53",
	})
	if status != http.StatusBadRequest || !strings.Contains(string(body), "kayıt hatası") {
		t.Errorf("server backend error = %d %s", status, body)
	}
}

func TestRuleEndpoints(t *testing.T) {
	backend := newFakeBackend()
	_, base, client := startAPIServer(t, backend, testAuthToken)

	status, body, _ := sendJSON(t, client, http.MethodPost, base+"/api/rules", testAuthToken, map[string]any{
		"pattern": "*.discord.com", "action": "auto",
	})
	if status != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("POST rule = %d %s", status, body)
	}
	if !backend.lastRule.Enabled || backend.lastRule.Pattern != "*.discord.com" || backend.lastRule.Action != config.RuleAuto {
		t.Errorf("decoded rule = %+v", backend.lastRule)
	}
	status, _, _ = sendJSON(t, client, http.MethodPost, base+"/api/rules", testAuthToken, map[string]any{
		"pattern": "blocked.test", "action": "block", "block_mode": "nxdomain", "enabled": false,
	})
	if status != http.StatusOK || backend.lastRule.Enabled || backend.lastRule.BlockMode != config.BlockNXDOMAIN {
		t.Errorf("disabled rule = %d last=%+v", status, backend.lastRule)
	}
	status, _, _ = sendRaw(t, client, http.MethodPost, base+"/api/rules", testAuthToken, `{"pattern":"x.test","action":"auto","extra":1}`)
	if status != http.StatusBadRequest {
		t.Errorf("rule unknown field = %d, want 400", status)
	}
	status, _, _ = sendRaw(t, client, http.MethodPost, base+"/api/rules", testAuthToken, `{"pattern":`)
	if status != http.StatusBadRequest {
		t.Errorf("rule invalid JSON = %d, want 400", status)
	}

	// Update without enabled preserves the existing enabled flag (r1=true).
	status, body, _ = sendJSON(t, client, http.MethodPut, base+"/api/rules/r1", testAuthToken, map[string]any{
		"pattern": "exact.test", "action": "server", "server_id": "srv1",
	})
	if status != http.StatusOK || !backend.lastRule.Enabled || backend.lastRule.Action != config.RuleServer || backend.lastRule.ServerID != "srv1" {
		t.Errorf("PUT rule preserve enabled = %d body=%s last=%+v", status, body, backend.lastRule)
	}
	status, _, _ = sendJSON(t, client, http.MethodPut, base+"/api/rules/r1", testAuthToken, map[string]any{
		"pattern": "exact.test", "action": "server", "server_id": "srv1", "enabled": false,
	})
	if status != http.StatusOK || backend.lastRule.Enabled {
		t.Errorf("PUT rule disable = %d last=%+v", status, backend.lastRule)
	}
	status, body, _ = sendJSON(t, client, http.MethodPut, base+"/api/rules/missing", testAuthToken, map[string]any{
		"pattern": "x.test", "action": "auto",
	})
	if status != http.StatusBadRequest || !strings.Contains(string(body), "bulunamadı") {
		t.Errorf("PUT missing rule = %d %s", status, body)
	}

	status, body, _ = sendJSON(t, client, http.MethodPost, base+"/api/rules/r1/move", testAuthToken, map[string]any{"direction": "up"})
	if status != http.StatusOK || !backend.hasCall("MoveRule:r1:-1") {
		t.Errorf("move up = %d %s", status, body)
	}
	status, _, _ = sendJSON(t, client, http.MethodPost, base+"/api/rules/r1/move", testAuthToken, map[string]any{"direction": "down"})
	if status != http.StatusOK || !backend.hasCall("MoveRule:r1:1") {
		t.Errorf("move down = %d", status)
	}
	status, body, _ = sendJSON(t, client, http.MethodPost, base+"/api/rules/r1/move", testAuthToken, map[string]any{"direction": "sideways"})
	if status != http.StatusBadRequest || !strings.Contains(string(body), "up veya down") {
		t.Errorf("invalid move direction = %d %s", status, body)
	}
	status, _, hdr := send(t, client, http.MethodGet, base+"/api/rules/r1/move", testAuthToken, "", "", nil)
	if status != http.StatusMethodNotAllowed || hdr.Get("Allow") != "POST" {
		t.Errorf("GET move = %d Allow=%q", status, hdr.Get("Allow"))
	}
	status, _, _ = send(t, client, http.MethodDelete, base+"/api/rules/r1", testAuthToken, "", "", nil)
	if status != http.StatusOK || !backend.hasCall("DeleteRule:r1") {
		t.Errorf("DELETE rule = %d", status)
	}
	status, _, _ = send(t, client, http.MethodDelete, base+"/api/rules/r1", testAuthToken, "", "", nil)
	if status != http.StatusBadRequest {
		t.Errorf("DELETE missing rule = %d, want 400", status)
	}
	status, _, hdr = send(t, client, http.MethodGet, base+"/api/rules", testAuthToken, "", "", nil)
	if status != http.StatusMethodNotAllowed || hdr.Get("Allow") != "POST" {
		t.Errorf("GET rules = %d Allow=%q", status, hdr.Get("Allow"))
	}
	status, _, _ = send(t, client, http.MethodGet, base+"/api/rules/xx/yy", testAuthToken, "", "", nil)
	if status != http.StatusNotFound {
		t.Errorf("unknown nested rule path = %d, want 404", status)
	}
}

func TestSettingsAndSystemEndpoints(t *testing.T) {
	backend := newFakeBackend()
	_, base, client := startAPIServer(t, backend, testAuthToken)

	payload := map[string]any{
		"filter_aaaa":      true,
		"rtt_interval_sec": 30,
		"cache_size":       2500,
		"min_ttl_sec":      15,
		"max_ttl_sec":      1200,
		"serve_stale":      false,
		"stale_ttl_sec":    600,
		"hedge_ms":         250,
		"query_timeout_ms": 3000,
		"network": map[string]any{
			"listen_addr":   "127.0.0.1:53",
			"fallback_addr": "127.0.0.1:5353",
			"listen_ipv6":   false,
			"api_port":      19851,
		},
	}
	status, body, _ := sendJSON(t, client, http.MethodPut, base+"/api/settings", testAuthToken, payload)
	if status != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("PUT settings = %d %s", status, body)
	}
	update := backend.lastUpd
	if !update.FilterAAAA || update.RTTIntervalSec != 30 || update.CacheSize != 2500 || update.ServeStale || update.StaleTTLSec != 600 || update.HedgeMs != 250 || update.QueryTimeoutMs != 3000 {
		t.Errorf("settings update = %+v", update)
	}
	if update.Network == nil || update.Network.APIPort != 19851 || update.Network.ListenIPv6 || update.Network.FallbackAddr != "127.0.0.1:5353" {
		t.Errorf("network update = %+v", update.Network)
	}

	status, _, _ = sendJSON(t, client, http.MethodPut, base+"/api/settings", testAuthToken, map[string]any{"filter_aaaa": true, "unknown": 1})
	if status != http.StatusBadRequest {
		t.Errorf("settings unknown field = %d, want 400", status)
	}
	backend.mu.Lock()
	backend.lastUpd = app.SettingsUpdate{}
	backend.mu.Unlock()
	status, _, _ = sendJSON(t, client, http.MethodPut, base+"/api/settings", testAuthToken, map[string]any{"filter_aaaa": true})
	if status != http.StatusOK || backend.lastUpd.Network != nil || !backend.lastUpd.FilterAAAA {
		t.Errorf("settings without network = %d last=%+v", status, backend.lastUpd)
	}
	status, _, hdr := send(t, client, http.MethodGet, base+"/api/settings", testAuthToken, "", "", nil)
	if status != http.StatusMethodNotAllowed || hdr.Get("Allow") != "PUT" {
		t.Errorf("GET settings = %d Allow=%q", status, hdr.Get("Allow"))
	}
	backend.setError("settings", errors.New("ayar hatası"))
	status, body, _ = sendJSON(t, client, http.MethodPut, base+"/api/settings", testAuthToken, map[string]any{"filter_aaaa": false})
	if status != http.StatusBadRequest || !strings.Contains(string(body), "ayar hatası") {
		t.Errorf("settings backend error = %d %s", status, body)
	}
	backend.setError("settings", nil)

	// language preference
	status, body, _ = sendJSON(t, client, http.MethodPost, base+"/api/system/language", testAuthToken, map[string]any{"language": "en"})
	if status != http.StatusOK || !backend.hasCall("SetLanguage:en") {
		t.Errorf("language = %d %s", status, body)
	}
	status, body, _ = sendRaw(t, client, http.MethodPost, base+"/api/system/language", testAuthToken, `{}`)
	if status != http.StatusBadRequest || !strings.Contains(string(body), "language") {
		t.Errorf("language missing field = %d %s", status, body)
	}
	status, _, _ = send(t, client, http.MethodGet, base+"/api/system/language", testAuthToken, "", "", nil)
	if status != http.StatusMethodNotAllowed {
		t.Errorf("GET language = %d, want 405", status)
	}
	backend.setError("language", errors.New("dil kaydedilemedi"))
	status, body, _ = sendJSON(t, client, http.MethodPost, base+"/api/system/language", testAuthToken, map[string]any{"language": "tr"})
	if status != http.StatusBadRequest || !strings.Contains(string(body), "dil kaydedilemedi") {
		t.Errorf("language backend error = %d %s", status, body)
	}
	backend.setError("language", nil)

	// auto-dns toggle
	status, body, _ = sendJSON(t, client, http.MethodPost, base+"/api/system/auto-dns", testAuthToken, map[string]any{"enabled": true})
	if status != http.StatusOK || !backend.hasCall("SetAutoDNS:true") {
		t.Errorf("auto-dns on = %d %s", status, body)
	}
	status, _, _ = sendJSON(t, client, http.MethodPost, base+"/api/system/auto-dns", testAuthToken, map[string]any{"enabled": false})
	if status != http.StatusOK || !backend.hasCall("SetAutoDNS:false") {
		t.Errorf("auto-dns off = %d", status)
	}
	status, body, _ = sendRaw(t, client, http.MethodPost, base+"/api/system/auto-dns", testAuthToken, `{}`)
	if status != http.StatusBadRequest || !strings.Contains(string(body), "enabled") {
		t.Errorf("auto-dns missing enabled = %d %s", status, body)
	}
	status, _, _ = sendRaw(t, client, http.MethodPost, base+"/api/system/auto-dns", testAuthToken, `{"enabled":"yes"}`)
	if status != http.StatusBadRequest {
		t.Errorf("auto-dns wrong type = %d, want 400", status)
	}
	status, _, _ = send(t, client, http.MethodGet, base+"/api/system/auto-dns", testAuthToken, "", "", nil)
	if status != http.StatusMethodNotAllowed {
		t.Errorf("GET auto-dns = %d, want 405", status)
	}
	backend.setError("auto", errors.New("yetki yok"))
	status, body, _ = sendJSON(t, client, http.MethodPost, base+"/api/system/auto-dns", testAuthToken, map[string]any{"enabled": true})
	if status != http.StatusBadRequest || !strings.Contains(string(body), "yetki yok") {
		t.Errorf("auto-dns backend error = %d %s", status, body)
	}
	backend.setError("auto", nil)

	status, body, _ = send(t, client, http.MethodPost, base+"/api/system/restore-dns", testAuthToken, "", "application/json", []byte("{}"))
	if status != http.StatusOK || !backend.hasCall("RestoreDNS") {
		t.Errorf("restore-dns = %d %s", status, body)
	}
	backend.setError("restore", errors.New("geri alma hatası"))
	status, body, _ = send(t, client, http.MethodPost, base+"/api/system/restore-dns", testAuthToken, "", "application/json", []byte("{}"))
	if status != http.StatusBadRequest || !strings.Contains(string(body), "geri alma hatası") {
		t.Errorf("restore-dns backend error = %d %s", status, body)
	}
	backend.setError("restore", nil)

	status, _, _ = sendJSON(t, client, http.MethodPost, base+"/api/system/startup", testAuthToken, map[string]any{"enabled": true})
	if status != http.StatusOK || !backend.hasCall("SetStartWithWindows:true") {
		t.Errorf("startup on = %d", status)
	}
	status, _, _ = sendJSON(t, client, http.MethodPost, base+"/api/system/startup", testAuthToken, map[string]any{"enabled": false})
	if status != http.StatusOK || !backend.hasCall("SetStartWithWindows:false") {
		t.Errorf("startup off = %d", status)
	}
	backend.setError("startup", errors.New("zamanlanmış görev hatası"))
	status, body, _ = sendJSON(t, client, http.MethodPost, base+"/api/system/startup", testAuthToken, map[string]any{"enabled": true})
	if status != http.StatusBadRequest || !strings.Contains(string(body), "zamanlanmış görev hatası") {
		t.Errorf("startup backend error = %d %s", status, body)
	}

	status, body, _ = send(t, client, http.MethodPost, base+"/api/system/install", testAuthToken, "", "application/json", []byte("{}"))
	if status != http.StatusOK || !backend.hasCall("Install") {
		t.Errorf("install = %d %s", status, body)
	}
	backend.setError("install", errors.New("kurulum için yönetici izni gerekir"))
	status, body, _ = send(t, client, http.MethodPost, base+"/api/system/install", testAuthToken, "", "", nil)
	if status != http.StatusBadRequest || !strings.Contains(string(body), "yönetici izni") {
		t.Errorf("install backend error = %d %s", status, body)
	}
	backend.setError("install", nil)

	status, body, _ = send(t, client, http.MethodPost, base+"/api/system/elevate", testAuthToken, "", "application/json", []byte("{}"))
	if status != http.StatusOK || !backend.hasCall("RequestElevation") {
		t.Errorf("elevate = %d %s", status, body)
	}
	backend.setError("elevate", errors.New("yönetici izni iptal edildi"))
	status, body, _ = send(t, client, http.MethodPost, base+"/api/system/elevate", testAuthToken, "", "", nil)
	if status != http.StatusBadRequest || !strings.Contains(string(body), "iptal edildi") {
		t.Errorf("elevate backend error = %d %s", status, body)
	}
	backend.setError("elevate", nil)

	status, body, _ = send(t, client, http.MethodPost, base+"/api/system/open-ui", testAuthToken, "", "application/json", []byte("{}"))
	if status != http.StatusOK || !backend.hasCall("OpenUIWindow") {
		t.Errorf("open-ui = %d %s", status, body)
	}
	backend.setError("open-ui", errors.New("arayüz penceresi açılamadı"))
	status, body, _ = send(t, client, http.MethodPost, base+"/api/system/open-ui", testAuthToken, "", "", nil)
	if status != http.StatusBadRequest || !strings.Contains(string(body), "arayüz penceresi") {
		t.Errorf("open-ui backend error = %d %s", status, body)
	}
	backend.setError("open-ui", nil)

	status, _, _ = send(t, client, http.MethodGet, base+"/api/system/install", testAuthToken, "", "", nil)
	if status != http.StatusMethodNotAllowed {
		t.Errorf("GET install = %d, want 405", status)
	}
}

func TestStartPortFallbackInvalidOptionsAndShutdown(t *testing.T) {
	backend := newFakeBackend()
	if _, err := New(nil, Options{}); err == nil {
		t.Error("New(nil backend) succeeded")
	}
	for _, port := range []int{80, 70000} {
		if _, err := New(backend, Options{Port: port}); err == nil {
			t.Errorf("New(port=%d) succeeded, want validation error", port)
		}
	}
	bare, err := New(backend, Options{})
	if err != nil {
		t.Fatalf("New() default error = %v", err)
	}
	if bare.port != 19850 {
		t.Errorf("default port = %d, want 19850", bare.port)
	}
	if len(bare.Token()) != 64 {
		t.Errorf("generated token length = %d, want 64 hex chars", len(bare.Token()))
	}

	// Occupy a port and make sure Start moves to the next free port.
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	busyPort := occupied.Addr().(*net.TCPAddr).Port
	srv, err := New(backend, Options{Port: busyPort, Token: testAuthToken, Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := srv.Start(); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if srv.Port() == busyPort {
		t.Errorf("Start() bound the occupied port %d", busyPort)
	}
	wantURL := fmt.Sprintf("http://127.0.0.1:%d", srv.Port())
	if srv.URL() != wantURL {
		t.Errorf("URL() = %q, want %q", srv.URL(), wantURL)
	}
	if err := srv.Start(); err == nil {
		t.Error("second Start() succeeded")
	}
	client := &http.Client{Timeout: 3 * time.Second}
	status, _, _ := send(t, client, http.MethodGet, srv.URL()+"/api/health", "", "", "", nil)
	if status != http.StatusOK {
		t.Errorf("health on fallback port = %d", status)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	closedClient := &http.Client{Timeout: 300 * time.Millisecond}
	if _, err := closedClient.Get(srv.URL() + "/api/health"); err == nil {
		t.Error("request succeeded after Shutdown()")
	}
}
