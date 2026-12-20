// Package api serves the embedded control panel and its local, token-protected
// JSON API on 127.0.0.1.
package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AxonFlix/KalyxDNS/assets"
	"github.com/AxonFlix/KalyxDNS/internal/app"
	"github.com/AxonFlix/KalyxDNS/internal/cache"
	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/AxonFlix/KalyxDNS/internal/logstore"
	"github.com/AxonFlix/KalyxDNS/ui"
)

const (
	maxBodyBytes  = 1 << 20
	maxPortOffset = 20
	// contentSecurityPolicy is intentionally strict: every resource, script and
	// style must come from the embedded same-origin bundle. The panel uses no
	// inline scripts or style attributes.
	contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; font-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

// Backend is implemented by *app.Service.
type Backend interface {
	State() app.State
	Logs(after uint64) []logstore.Entry
	LastLogSeq() uint64
	ClearLogs() uint64
	FlushCache() cache.Stats
	CheckAll(ctx context.Context) error
	AddServer(input config.ServerConfig) (config.ServerConfig, error)
	UpdateServer(id string, input config.ServerConfig) (config.ServerConfig, error)
	DeleteServer(id string) error
	AddRule(input config.Rule) (config.Rule, error)
	UpdateRule(id string, input config.Rule) (config.Rule, error)
	DeleteRule(id string) error
	MoveRule(id string, direction int) error
	UpdateSettings(update app.SettingsUpdate) error
	SetLanguage(language string) error
	SetAutoDNS(enabled bool) error
	RestoreDNS() error
	SetStartWithWindows(enabled bool) error
	Install() error
	RequestElevation() error
	OpenUIWindow() error
}

// Options configures the API server.
type Options struct {
	Port   int
	Token  string
	Logger *log.Logger
}

// Server is the local HTTP control panel server.
type Server struct {
	backend Backend
	logger  *log.Logger
	token   string
	port    int

	indexHTML []byte

	mu         sync.Mutex
	httpServer *http.Server
	listener   net.Listener
	actualPort int
	url        string
	started    bool
}

// New constructs the embedded UI/API server. A zero port selects 19850.
func New(backend Backend, opts Options) (*Server, error) {
	if backend == nil {
		return nil, fmt.Errorf("API arka ucu gerekli")
	}
	if opts.Port == 0 {
		opts.Port = 19850
	}
	if opts.Port < 1024 || opts.Port > 65535 {
		return nil, fmt.Errorf("arayüz portu 1024-65535 aralığında olmalıdır")
	}
	if opts.Logger == nil {
		opts.Logger = log.New(io.Discard, "", 0)
	}
	token := strings.TrimSpace(opts.Token)
	if token == "" {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return nil, fmt.Errorf("oturum anahtarı üretilemedi: %w", err)
		}
		token = hex.EncodeToString(raw)
	}
	index := bytes.ReplaceAll(ui.IndexHTML, []byte("__KALYX_TOKEN__"), []byte(token))
	return &Server{
		backend:   backend,
		logger:    opts.Logger,
		token:     token,
		port:      opts.Port,
		indexHTML: index,
	}, nil
}

// Start binds 127.0.0.1 on the configured port, or the next available port if
// it is busy, and begins serving in a background goroutine.
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return fmt.Errorf("kontrol paneli zaten çalışıyor")
	}
	port := s.port
	var listener net.Listener
	var err error
	for offset := 0; offset <= maxPortOffset; offset++ {
		candidate := s.port + offset
		if candidate > 65535 {
			break
		}
		listener, err = net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(candidate)))
		if err == nil {
			port = candidate
			break
		}
	}
	if listener == nil {
		return fmt.Errorf("kontrol paneli portu bağlanamadı (%d-%d): %w", s.port, s.port+maxPortOffset, err)
	}
	s.listener = listener
	s.actualPort = port
	s.url = "http://" + listener.Addr().String()
	s.httpServer = &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	s.started = true
	if port != s.port {
		s.logger.Printf("Kontrol paneli portu %d kullanımda; %d portu kullanılıyor", s.port, port)
	}
	s.logger.Printf("Kontrol paneli hazır: %s", s.url)
	go func(srv *http.Server, ln net.Listener) {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			s.logger.Printf("Kontrol paneli HTTP sunucusu durdu: %v", serveErr)
		}
	}(s.httpServer, listener)
	return nil
}

// URL returns the base URL selected by Start.
func (s *Server) URL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.url
}

// Port returns the actual listening port selected by Start.
func (s *Server) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.actualPort
}

// Token returns the per-run API session token. It is used by tests and must
// not be logged.
func (s *Server) Token() string { return s.token }

// Shutdown gracefully stops the HTTP server.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	srv := s.httpServer
	started := s.started
	s.mu.Unlock()
	if !started || srv == nil {
		return nil
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
	}
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
		return err
	}
	return nil
}

func (s *Server) allowedHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	port := strconv.Itoa(s.actualPort)
	switch host {
	case "127.0.0.1:" + port, "localhost:" + port, "[::1]:" + port:
		return true
	default:
		return false
	}
}

func (s *Server) authorized(r *http.Request) bool {
	provided := r.Header.Get("X-Kalyx-Token")
	if provided == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(s.token)) == 1
}

func setSecurityHeaders(w http.ResponseWriter) {
	header := w.Header()
	header.Set("Content-Security-Policy", contentSecurityPolicy)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	header.Set("Cache-Control", "no-store")
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeBytes(w http.ResponseWriter, r *http.Request, contentType string, data []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(data)
}

// allowReadMethod restricts read-only static routes to GET/HEAD.
func allowReadMethod(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	w.Header().Set("Allow", "GET, HEAD")
	writeError(w, http.StatusMethodNotAllowed, "yalnızca GET desteklenir")
	return false
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setSecurityHeaders(w)
	if !s.allowedHost(r.Host) {
		writeError(w, http.StatusForbidden, "geçersiz Host başlığı")
		return
	}
	path := r.URL.Path
	switch path {
	case "/api/health":
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "yalnızca GET desteklenir")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": app.Version})
		return
	case "/", "/index.html":
		if !allowReadMethod(w, r) {
			return
		}
		writeBytes(w, r, "text/html; charset=utf-8", s.indexHTML)
		return
	case "/favicon.ico":
		if !allowReadMethod(w, r) {
			return
		}
		writeBytes(w, r, "image/x-icon", assets.LogoICO)
		return
	case "/assets/logo.png":
		if !allowReadMethod(w, r) {
			return
		}
		writeBytes(w, r, "image/png", assets.LogoPNG)
		return
	case "/assets/i18n.js":
		if !allowReadMethod(w, r) {
			return
		}
		writeBytes(w, r, "application/javascript; charset=utf-8", ui.I18NJS)
		return
	case "/assets/app.js":
		if !allowReadMethod(w, r) {
			return
		}
		writeBytes(w, r, "application/javascript; charset=utf-8", ui.AppJS)
		return
	case "/assets/styles.css":
		if !allowReadMethod(w, r) {
			return
		}
		writeBytes(w, r, "text/css; charset=utf-8", ui.StylesCSS)
		return
	}
	if strings.HasPrefix(path, "/api/") {
		if !s.authorized(r) {
			writeError(w, http.StatusUnauthorized, "yetkisiz istek: geçerli X-Kalyx-Token gerekli")
			return
		}
		s.handleAPI(w, r)
		return
	}
	writeError(w, http.StatusNotFound, "sayfa bulunamadı")
}

type serverPayload struct {
	Name      string          `json:"name"`
	Protocol  config.Protocol `json:"protocol"`
	Address   string          `json:"address"`
	Bootstrap []string        `json:"bootstrap"`
	Enabled   *bool           `json:"enabled"`
}

func (p serverPayload) toServer(enabled bool) config.ServerConfig {
	return config.ServerConfig{
		Name:      p.Name,
		Protocol:  p.Protocol,
		Address:   p.Address,
		Bootstrap: p.Bootstrap,
		Enabled:   enabled,
	}
}

type rulePayload struct {
	Pattern   string            `json:"pattern"`
	Action    config.RuleAction `json:"action"`
	ServerID  string            `json:"server_id"`
	BlockMode string            `json:"block_mode"`
	Enabled   *bool             `json:"enabled"`
}

func (p rulePayload) toRule(enabled bool) config.Rule {
	return config.Rule{
		Pattern:   p.Pattern,
		Action:    p.Action,
		ServerID:  p.ServerID,
		BlockMode: p.BlockMode,
		Enabled:   enabled,
	}
}

type togglePayload struct {
	Enabled *bool `json:"enabled"`
}

func decodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return fmt.Errorf("istek gövdesi boş")
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("geçersiz JSON gövdesi: %v", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("JSON gövdesi tek bir nesne içermelidir")
	}
	return nil
}

func (s *Server) existingServer(id string) (app.ServerView, bool) {
	state := s.backend.State()
	for _, server := range state.Servers {
		if server.ID == id {
			return server, true
		}
	}
	return app.ServerView{}, false
}

func (s *Server) existingRule(id string) (config.Rule, bool) {
	state := s.backend.State()
	for _, rule := range state.Rules {
		if rule.ID == id {
			return rule, true
		}
	}
	return config.Rule{}, false
}

func (s *Server) methodNotAllowed(w http.ResponseWriter, allowed string) {
	w.Header().Set("Allow", allowed)
	writeError(w, http.StatusMethodNotAllowed, "bu uç nokta için desteklenmeyen HTTP metodu")
}

func (s *Server) backendError(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

func (s *Server) handleAPI(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/"), "/")
	switch path {
	case "state":
		if r.Method != http.MethodGet {
			s.methodNotAllowed(w, http.MethodGet)
			return
		}
		writeJSON(w, http.StatusOK, s.backend.State())
		return

	case "logs":
		switch r.Method {
		case http.MethodGet:
			after := uint64(0)
			if raw := r.URL.Query().Get("after"); raw != "" {
				parsed, err := strconv.ParseUint(raw, 10, 64)
				if err != nil {
					writeError(w, http.StatusBadRequest, "after parametresi geçersiz")
					return
				}
				after = parsed
			}
			// Read the high-water mark before snapshotting entries. A log
			// appended between the two reads must never be advertised in
			// last_seq without also being present in logs, otherwise an
			// incremental poller would skip it forever. If entries include a
			// newer sequence (append raced after the first read), advance
			// last_seq to the last included entry.
			lastSeq := s.backend.LastLogSeq()
			entries := s.backend.Logs(after)
			if entries == nil {
				entries = []logstore.Entry{}
			}
			if n := len(entries); n > 0 && entries[n-1].Seq > lastSeq {
				lastSeq = entries[n-1].Seq
			}
			writeJSON(w, http.StatusOK, struct {
				Logs    []logstore.Entry `json:"logs"`
				LastSeq uint64           `json:"last_seq"`
			}{Logs: entries, LastSeq: lastSeq})
		case http.MethodDelete:
			lastSeq := s.backend.ClearLogs()
			writeJSON(w, http.StatusOK, struct {
				OK      bool             `json:"ok"`
				LastSeq uint64           `json:"last_seq"`
				Logs    []logstore.Entry `json:"logs"`
			}{OK: true, LastSeq: lastSeq, Logs: []logstore.Entry{}})
		default:
			s.methodNotAllowed(w, "GET, DELETE")
		}
		return

	case "cache/flush":
		if r.Method != http.MethodPost {
			s.methodNotAllowed(w, http.MethodPost)
			return
		}
		stats := s.backend.FlushCache()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cache": stats})
		return

	case "servers/check":
		if r.Method != http.MethodPost {
			s.methodNotAllowed(w, http.MethodPost)
			return
		}
		if err := s.backend.CheckAll(r.Context()); err != nil {
			if !errors.Is(err, context.Canceled) {
				writeError(w, http.StatusInternalServerError, "sağlık testi tamamlanamadı: "+err.Error())
			}
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return

	case "servers":
		if r.Method != http.MethodPost {
			s.methodNotAllowed(w, http.MethodPost)
			return
		}
		var payload serverPayload
		if err := decodeJSON(r, &payload); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		enabled := true
		if payload.Enabled != nil {
			enabled = *payload.Enabled
		}
		created, err := s.backend.AddServer(payload.toServer(enabled))
		if err != nil {
			s.backendError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "server": created})
		return

	case "rules":
		if r.Method != http.MethodPost {
			s.methodNotAllowed(w, http.MethodPost)
			return
		}
		var payload rulePayload
		if err := decodeJSON(r, &payload); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		enabled := true
		if payload.Enabled != nil {
			enabled = *payload.Enabled
		}
		created, err := s.backend.AddRule(payload.toRule(enabled))
		if err != nil {
			s.backendError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rule": created})
		return

	case "settings":
		if r.Method != http.MethodPut {
			s.methodNotAllowed(w, http.MethodPut)
			return
		}
		var update app.SettingsUpdate
		if err := decodeJSON(r, &update); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.backend.UpdateSettings(update); err != nil {
			s.backendError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return

	case "system/auto-dns", "system/restore-dns", "system/startup", "system/install", "system/elevate", "system/open-ui", "system/language":
		s.handleSystem(w, r, path)
		return
	}

	switch {
	case strings.HasPrefix(path, "servers/"):
		idPart := strings.TrimPrefix(path, "servers/")
		if idPart == "" || strings.Contains(idPart, "/") {
			writeError(w, http.StatusNotFound, "API uç noktası bulunamadı")
			return
		}
		id, err := url.PathUnescape(idPart)
		if err != nil {
			writeError(w, http.StatusBadRequest, "geçersiz sunucu kimliği")
			return
		}
		switch r.Method {
		case http.MethodPut:
			var payload serverPayload
			if err := decodeJSON(r, &payload); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			enabled := true
			if payload.Enabled != nil {
				enabled = *payload.Enabled
			} else if existing, ok := s.existingServer(id); ok {
				enabled = existing.Enabled
			}
			updated, err := s.backend.UpdateServer(id, payload.toServer(enabled))
			if err != nil {
				s.backendError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "server": updated})
		case http.MethodDelete:
			if err := s.backend.DeleteServer(id); err != nil {
				s.backendError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		default:
			s.methodNotAllowed(w, "PUT, DELETE")
		}
		return

	case strings.HasPrefix(path, "rules/"):
		rest := strings.TrimPrefix(path, "rules/")
		if strings.HasSuffix(rest, "/move") {
			idPart := strings.TrimSuffix(rest, "/move")
			if idPart == "" || strings.Contains(idPart, "/") {
				writeError(w, http.StatusNotFound, "API uç noktası bulunamadı")
				return
			}
			if r.Method != http.MethodPost {
				s.methodNotAllowed(w, http.MethodPost)
				return
			}
			id, err := url.PathUnescape(idPart)
			if err != nil {
				writeError(w, http.StatusBadRequest, "geçersiz kural kimliği")
				return
			}
			var move struct {
				Direction string `json:"direction"`
			}
			if err := decodeJSON(r, &move); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			var delta int
			switch strings.ToLower(strings.TrimSpace(move.Direction)) {
			case "up":
				delta = -1
			case "down":
				delta = 1
			default:
				writeError(w, http.StatusBadRequest, "direction alanı up veya down olmalıdır")
				return
			}
			if err := s.backend.MoveRule(id, delta); err != nil {
				s.backendError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
		if rest == "" || strings.Contains(rest, "/") {
			writeError(w, http.StatusNotFound, "API uç noktası bulunamadı")
			return
		}
		id, err := url.PathUnescape(rest)
		if err != nil {
			writeError(w, http.StatusBadRequest, "geçersiz kural kimliği")
			return
		}
		switch r.Method {
		case http.MethodPut:
			var payload rulePayload
			if err := decodeJSON(r, &payload); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			enabled := true
			if payload.Enabled != nil {
				enabled = *payload.Enabled
			} else if existing, ok := s.existingRule(id); ok {
				enabled = existing.Enabled
			}
			updated, err := s.backend.UpdateRule(id, payload.toRule(enabled))
			if err != nil {
				s.backendError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rule": updated})
		case http.MethodDelete:
			if err := s.backend.DeleteRule(id); err != nil {
				s.backendError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		default:
			s.methodNotAllowed(w, "PUT, DELETE")
		}
		return
	}

	writeError(w, http.StatusNotFound, "API uç noktası bulunamadı")
}

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w, http.MethodPost)
		return
	}
	switch path {
	case "system/language":
		var payload struct {
			Language string `json:"language"`
		}
		if err := decodeJSON(r, &payload); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(payload.Language) == "" {
			writeError(w, http.StatusBadRequest, "language alanı gerekli")
			return
		}
		if err := s.backend.SetLanguage(payload.Language); err != nil {
			s.backendError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "system/restore-dns":
		if err := s.backend.RestoreDNS(); err != nil {
			s.backendError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "system/install":
		if err := s.backend.Install(); err != nil {
			s.backendError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "system/elevate":
		if err := s.backend.RequestElevation(); err != nil {
			s.backendError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "system/open-ui":
		if err := s.backend.OpenUIWindow(); err != nil {
			s.backendError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "system/auto-dns", "system/startup":
		// system/startup historically used the same toggle shape; decode once.
		var payload struct {
			Enabled *bool `json:"enabled"`
		}
		if err := decodeJSON(r, &payload); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if payload.Enabled == nil {
			writeError(w, http.StatusBadRequest, "enabled alanı gerekli")
			return
		}
		if path == "system/auto-dns" {
			if err := s.backend.SetAutoDNS(*payload.Enabled); err != nil {
				s.backendError(w, err)
				return
			}
		} else {
			if err := s.backend.SetStartWithWindows(*payload.Enabled); err != nil {
				s.backendError(w, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}
