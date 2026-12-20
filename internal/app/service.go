// Package app orchestrates configuration, DNS engine, upstream pool, cache,
// Windows network takeover, background health checks and the web control panel
// backend.
package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/autostart"
	"github.com/AxonFlix/KalyxDNS/internal/cache"
	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/AxonFlix/KalyxDNS/internal/datadir"
	"github.com/AxonFlix/KalyxDNS/internal/dnsserver"
	"github.com/AxonFlix/KalyxDNS/internal/elevate"
	"github.com/AxonFlix/KalyxDNS/internal/i18n"
	"github.com/AxonFlix/KalyxDNS/internal/install"
	"github.com/AxonFlix/KalyxDNS/internal/logstore"
	"github.com/AxonFlix/KalyxDNS/internal/privacy"
	"github.com/AxonFlix/KalyxDNS/internal/router"
	"github.com/AxonFlix/KalyxDNS/internal/upstream"
	"github.com/AxonFlix/KalyxDNS/internal/winnet"
)

// Options configures the application service.
type Options struct {
	DataDir      string
	ListenAddr   string // optional override for this run only
	FallbackAddr string // optional override for this run only
	APIPort      int    // optional override for this run only
	DisableIPv6  bool
	Logger       *log.Logger // optional injected logger (tests)
	ExePath      string      // optional override for autostart/window launcher
}

// Service is the central application object.
type Service struct {
	mu       sync.Mutex
	opts     Options
	dataDir  string
	cfgPath  string
	cfg      config.Config
	logger   *log.Logger
	closeLog func()
	exePath  string
	labels   *privacy.Redactor

	dataDirFallback       bool
	dataDirTemporary      bool
	dataDirReason         string
	dataDirRequested      string
	dataDirRequestedLabel string
	dataDirAttempts       []datadir.Attempt

	installPaths install.Paths
	installMu    sync.Mutex
	requestQuit  func()
	relaunch     func(exePath, dataDir string) error
	elevating    bool

	logs      *logstore.Store
	cache     *cache.Cache
	router    *router.Engine
	pool      *upstream.Pool
	dnsServer *dnsserver.Server
	winNet    *winnet.Manager
	startup   startupController
	settings  atomic.Pointer[config.Settings]

	effectiveNet       config.Network
	networkAtStartup   config.Network
	networkRestartNote bool

	ctx          context.Context
	cancel       context.CancelFunc
	healthReset  chan struct{}
	wg           sync.WaitGroup
	initialized  bool
	shuttingDown bool

	uiURL      string
	apiPort    int
	isAdmin    bool
	autoErr    string
	networkErr string
	startErr   string

	shutdownOnce sync.Once
	shutdownErr  error
}

// startupController abstracts the HKCU Run registry entry so tests can inject
// a fake without touching the developer's real autostart configuration.
type startupController interface {
	Enable(exePath string, args ...string) error
	Disable() error
}

type systemStartupController struct{}

func (systemStartupController) Enable(exePath string, args ...string) error {
	return autostart.Enable(exePath, args...)
}

func (systemStartupController) Disable() error {
	return autostart.Disable()
}

// DefaultDataDir returns %LOCALAPPDATA%\KalyxDNS.
func DefaultDataDir() string {
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return filepath.Join(local, "KalyxDNS")
	}
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, "KalyxDNS")
	}
	return filepath.Join(".", "KalyxDNS-data")
}

// New loads configuration and constructs all components without starting any
// listeners or touching the network.
func New(opts Options) (*Service, error) {
	if opts.DataDir == "" {
		opts.DataDir = DefaultDataDir()
	}
	resolution, err := datadir.Resolve(opts.DataDir)
	if err != nil {
		return nil, err
	}
	opts.DataDir = resolution.Dir
	labels := privacy.NewEnvironmentRedactor()
	logger, closeLog := newServiceLogger(opts.DataDir, opts.Logger)
	if resolution.Fallback {
		logger.Printf("Veri dizini yedek konumu kullanılıyor: %s", resolution.Reason)
	}
	cfgPath := config.ConfigPath(opts.DataDir)

	cfg, warnings, loadErr := config.Load(cfgPath)
	if loadErr != nil {
		backup := fmt.Sprintf("%s.bozuk-%s", cfgPath, time.Now().Format("20060102-150405"))
		if renameErr := os.Rename(cfgPath, backup); renameErr == nil {
			logger.Printf("Yapılandırma dosyası bozuk (%v); yedek dosyası oluşturuldu: %s", loadErr, filepath.Base(backup))
		} else {
			logger.Printf("Yapılandırma dosyası bozuk (%v); yedeklenemedi", loadErr)
		}
		cfg = config.Defaults()
		warnings = nil
	}
	warnings = append(warnings, router.SanitizeRules(&cfg)...)
	for _, w := range warnings {
		logger.Printf("Yapılandırma uyarısı: %s", w)
	}
	if err := config.Save(cfgPath, cfg); err != nil {
		logger.Printf("Yapılandırma kaydedilemedi: %v", err)
	}

	effectiveInput := cfg.Network
	if opts.ListenAddr != "" {
		effectiveInput.ListenAddr = opts.ListenAddr
	}
	if opts.FallbackAddr != "" {
		effectiveInput.FallbackAddr = opts.FallbackAddr
	}
	if opts.APIPort > 0 {
		effectiveInput.APIPort = opts.APIPort
	}
	if opts.DisableIPv6 {
		effectiveInput.ListenIPv6 = false
	}
	effectiveNet, err := config.NormalizeNetwork(effectiveInput)
	if err != nil {
		closeLog()
		return nil, fmt.Errorf("ağ ayarları geçersiz: %w", err)
	}

	settings := cfg.Settings
	logs := logstore.New(2000)
	ttlCache := cache.New(cache.Options{
		MaxEntries: settings.CacheSize,
		MinTTL:     time.Duration(settings.MinTTLSec) * time.Second,
		MaxTTL:     time.Duration(settings.MaxTTLSec) * time.Second,
		ServeStale: settings.ServeStale,
		StaleTTL:   time.Duration(settings.StaleTTLSec) * time.Second,
	})
	ruleEngine, err := router.New(cfg.Rules)
	if err != nil {
		closeLog()
		return nil, fmt.Errorf("kural motoru: %w", err)
	}
	pool := upstream.NewPool(upstream.PoolOptions{
		HedgeDelay:       time.Duration(settings.HedgeMs) * time.Millisecond,
		QueryTimeout:     time.Duration(settings.QueryTimeoutMs) * time.Millisecond,
		ProbeName:        "example.com.",
		FailureThreshold: 3,
		EWMAAlpha:        0.3,
		Logger:           logger,
	})
	if err := pool.SetServers(cfg.Servers); err != nil {
		pool.Close()
		closeLog()
		return nil, fmt.Errorf("upstream havuzu: %w", err)
	}
	winNet := winnet.NewManager(config.StatePath(opts.DataDir), logger)

	exePath := opts.ExePath
	if exePath == "" {
		if exe, exeErr := os.Executable(); exeErr == nil {
			exePath = exe
		}
	}

	s := &Service{
		opts:                  opts,
		dataDir:               opts.DataDir,
		cfgPath:               cfgPath,
		cfg:                   cfg,
		logger:                logger,
		closeLog:              closeLog,
		exePath:               exePath,
		labels:                labels,
		dataDirFallback:       resolution.Fallback,
		dataDirTemporary:      resolution.Temporary,
		dataDirReason:         resolution.Reason,
		dataDirRequested:      resolution.Requested,
		dataDirRequestedLabel: resolution.RequestedLabel,
		dataDirAttempts:       resolution.Attempts,
		installPaths:          install.DefaultPaths(),
		relaunch:              elevate.Relaunch,
		logs:                  logs,
		cache:                 ttlCache,
		router:                ruleEngine,
		pool:                  pool,
		winNet:                winNet,
		startup:               systemStartupController{},
		healthReset:           make(chan struct{}, 1),
		effectiveNet:          effectiveNet,
		networkAtStartup:      cfg.Network,
		apiPort:               effectiveNet.APIPort,
		isAdmin:               winnet.IsAdmin(),
	}
	s.settings.Store(&settings)
	s.dnsServer = dnsserver.New(dnsserver.Options{
		PrimaryAddr:      effectiveNet.ListenAddr,
		FallbackAddr:     effectiveNet.FallbackAddr,
		ListenIPv6:       effectiveNet.ListenIPv6,
		MaxWorkers:       512,
		AcquireTimeout:   750 * time.Millisecond,
		Pool:             pool,
		Cache:            ttlCache,
		Router:           ruleEngine,
		Logs:             logs,
		GetSettings:      s.currentSettings,
		Logger:           logger,
		EnforceElevation: true,
		Elevated:         s.isAdmin,
	})
	logger.Printf("KalyxDNS %s başlatılıyor (yönetici: %v)", Version, s.isAdmin)
	return s, nil
}

func (s *Service) currentSettings() config.Settings {
	p := s.settings.Load()
	if p == nil {
		return config.DefaultSettings()
	}
	return *p
}

func (s *Service) storeSettings(settings config.Settings) {
	cp := settings
	s.settings.Store(&cp)
}

// Logger returns the shared application logger.
func (s *Service) Logger() *log.Logger { return s.logger }

// SetQuitRequester installs the callback that begins a graceful shutdown after
// an elevated restart has been launched. main wires this to its root context.
func (s *Service) SetQuitRequester(fn func()) {
	s.mu.Lock()
	s.requestQuit = fn
	s.mu.Unlock()
}

// startupTargetLocked chooses the executable used for the logon task. An
// existing Program Files installation always wins over the current process.
// The caller must hold s.mu.
func (s *Service) startupTargetLocked() string {
	if install.IsInstalled(s.installPaths) {
		return s.installPaths.ExePath
	}
	return s.exePath
}

// EnsureStartMenuShortcut makes the app discoverable from Windows Search. An
// existing common shortcut (usually created by the Program Files installer) is
// left alone; otherwise a per-user shortcut for the installed or current
// executable is created. It needs no elevation because it writes to the
// current user's Start Menu.
func (s *Service) EnsureStartMenuShortcut() error {
	s.mu.Lock()
	target := s.exePath
	paths := s.installPaths
	if install.IsInstalled(paths) {
		target = paths.ExePath
	}
	s.mu.Unlock()
	if strings.TrimSpace(paths.ShortcutPath) != "" {
		if _, err := os.Stat(paths.ShortcutPath); err == nil {
			return nil
		}
	}
	if strings.TrimSpace(paths.UserShortcutPath) == "" {
		return fmt.Errorf("kullanıcı Başlat Menüsü kısayol yolu belirlenemedi")
	}
	return install.EnsureShortcut(paths.UserShortcutPath, target)
}

// Install copies the running executable into Program Files and creates its
// Start Menu shortcut. The operation requires an elevated process.
func (s *Service) Install() error {
	s.installMu.Lock()
	defer s.installMu.Unlock()

	s.mu.Lock()
	if !s.isAdmin {
		s.mu.Unlock()
		return fmt.Errorf("Program Files'a kurulum için KalyxDNS'i yönetici olarak çalıştırın")
	}
	sourceExe := s.exePath
	paths := s.installPaths
	s.mu.Unlock()

	if err := install.Install(sourceExe, paths); err != nil {
		return err
	}
	s.logger.Printf("KalyxDNS Program Files dizinine kuruldu")

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.Settings.StartWithWindows {
		if err := s.startup.Enable(s.startupTargetLocked(), "--minimized"); err != nil {
			s.startErr = "Kurulum sonrası otomatik başlatma güncellenemedi: " + err.Error()
			s.logger.Printf("%s", s.startErr)
		} else {
			s.startErr = ""
		}
	}
	return nil
}

// RequestElevation launches an elevated copy with the same data directory and
// schedules the current process to exit after the new process has been started.
func (s *Service) RequestElevation() error {
	s.mu.Lock()
	if s.isAdmin {
		s.mu.Unlock()
		return fmt.Errorf("KalyxDNS zaten yönetici olarak çalışıyor")
	}
	if s.requestQuit == nil {
		s.mu.Unlock()
		return fmt.Errorf("yeniden başlatma kancası hazır değil")
	}
	if s.elevating {
		s.mu.Unlock()
		return fmt.Errorf("yönetici olarak yeniden başlatma zaten başlatıldı")
	}
	s.elevating = true
	exePath := s.exePath
	// Keep the originally requested directory for the elevated relaunch. If the
	// current process is using a fallback directory, the elevated copy should
	// try the real primary path again instead of treating the temporary
	// fallback as its permanent data directory.
	dataDir := s.dataDirRequested
	if dataDir == "" {
		dataDir = s.dataDir
	}
	quit := s.requestQuit
	s.mu.Unlock()

	if s.relaunch == nil {
		s.mu.Lock()
		s.elevating = false
		s.mu.Unlock()
		return fmt.Errorf("yükseltme başlatıcısı hazır değil")
	}
	if err := s.relaunch(exePath, dataDir); err != nil {
		s.mu.Lock()
		s.elevating = false
		s.mu.Unlock()
		return err
	}
	s.logger.Printf("Yönetici olarak yeniden başlatma başlatıldı")
	go func() {
		time.Sleep(700 * time.Millisecond)
		quit()
	}()
	return nil
}

// EmergencyRestoreDNS is a best-effort rollback used from the tray's
// session-end path. It restores the system DNS without changing the saved
// auto-DNS preference, so the next launch can apply it again.
func (s *Service) EmergencyRestoreDNS() {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.initialized {
		return
	}
	state, statusErr := s.winNet.Status()
	if statusErr != nil {
		s.logger.Printf("Acil DNS geri yükleme durumu okunamadı: %v", statusErr)
		return
	}
	if !state.Active && !s.cfg.Settings.AutoApplyDNS {
		return
	}
	report, err := s.winNet.Restore(ctx)
	if err != nil {
		s.logger.Printf("Acil DNS geri yükleme tamamlanamadı: %v", err)
		return
	}
	if len(report.Restored) > 0 {
		s.logger.Printf("Acil DNS geri yükleme tamamlandı: %d bağdaştırıcı", len(report.Restored))
	}
}

// EffectiveAPIPort returns the API port selected by configuration and CLI
// overrides before the HTTP server auto-increments it if the port is busy.
func (s *Service) EffectiveAPIPort() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.effectiveNet.APIPort
}

// SetUIURL records the actual control-panel URL and port selected by the API
// server (the port may differ from the configured one if it was busy).
func (s *Service) SetUIURL(url string, port int) {
	s.mu.Lock()
	s.uiURL = url
	if port > 0 {
		s.apiPort = port
	}
	s.mu.Unlock()
}

// Init recovers stale DNS state, starts listeners and background workers, then
// applies the auto-DNS and autostart preferences.
func (s *Service) Init(parent context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.initialized {
		return fmt.Errorf("servis zaten başlatıldı")
	}
	if s.shuttingDown {
		return fmt.Errorf("servis kapatılıyor")
	}
	if parent == nil {
		parent = context.Background()
	}
	// The DNS engine and background workers must keep serving while Shutdown
	// rolls the system DNS back, so they are detached from the caller's
	// cancellation and stopped explicitly by Shutdown after rollback.
	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	s.ctx = ctx
	s.cancel = cancel

	recoveryFailed := false
	recovered, recErr := s.winNet.Recover(ctx)
	if recErr != nil {
		recoveryFailed = true
		s.autoErr = "Önceki oturumdan kalan DNS ayarları tamamen geri yüklenemedi: " + recErr.Error()
		s.logger.Printf("%s", s.autoErr)
		if s.cfg.Settings.AutoApplyDNS {
			s.cfg.Settings.AutoApplyDNS = false
			s.storeSettings(s.cfg.Settings)
			if saveErr := config.Save(s.cfgPath, s.cfg); saveErr != nil {
				s.logger.Printf("Yapılandırma kaydedilemedi: %v", saveErr)
			}
		}
	} else if recovered {
		s.logger.Printf("Önceki oturumdan kalan sistem DNS ayarları geri yüklendi")
	}

	if err := s.dnsServer.Start(ctx); err != nil {
		cancel()
		return fmt.Errorf("DNS dinleyicisi başlatılamadı: %w", err)
	}
	rt := s.dnsServer.Runtime()
	if rt.FallbackUsed {
		s.logger.Printf("UYARI: DNS birincil portu kullanılamadığı için yedek adres etkin: %s. Sistem DNS yönlendirmesi bu modda kullanılamaz.", rt.EffectiveAddr)
	}

	s.wg.Add(3)
	go s.healthLoop()
	go s.pruneLoop()
	go s.networkLoop()

	if s.cfg.Settings.AutoApplyDNS && !recoveryFailed {
		if err := s.applyAutoDNSLocked(true, true); err != nil {
			s.logger.Printf("Otomatik DNS başlangıçta uygulanamadı: %v", err)
		}
	}

	s.syncAutostartLocked()
	s.initialized = true
	return nil
}

func (s *Service) healthLoop() {
	defer s.wg.Done()
	if s.ctx.Err() == nil {
		_ = s.pool.CheckAll(s.ctx)
	}
	for {
		interval := time.Duration(s.currentSettings().RTTIntervalSec) * time.Second
		if interval < 3*time.Second {
			interval = 3 * time.Second
		}
		timer := time.NewTimer(interval)
		select {
		case <-s.ctx.Done():
			timer.Stop()
			return
		case <-s.healthReset:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			if s.ctx.Err() == nil {
				_ = s.pool.CheckAll(s.ctx)
			}
		case <-timer.C:
			if s.ctx.Err() == nil {
				_ = s.pool.CheckAll(s.ctx)
			}
		}
	}
}

// networkLoop periodically reconciles the persisted DNS takeover with the
// adapters that actually carry the default route. This covers Wi-Fi/Ethernet
// switches, sleep/resume, recreated adapters and DNS resets after reconnects.
func (s *Service) networkLoop() {
	defer s.wg.Done()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	lastLog := ""
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.mu.Lock()
			if s.shuttingDown || !s.cfg.Settings.AutoApplyDNS {
				s.mu.Unlock()
				lastLog = ""
				continue
			}
			compatible, _ := autoDNSCompatibility(i18n.Resolve(s.cfg.Settings.Language), s.isAdmin, s.dnsServer.Runtime(), s.dataDirFallback, countEnabledServers(s.cfg.Servers))
			if !compatible {
				s.mu.Unlock()
				continue
			}
			changed, err := s.winNet.EnsureApplied(s.ctx, []string{"127.0.0.1"})
			if err != nil {
				s.networkErr = "Ağ değişikliği sonrası sistem DNS ayarları doğrulanamadı: " + err.Error()
			} else {
				s.networkErr = ""
				s.autoErr = ""
			}
			logLine := s.networkErr
			s.mu.Unlock()
			if logLine != "" && logLine != lastLog {
				s.logger.Printf("%s", logLine)
			}
			lastLog = logLine
			if err == nil && changed {
				s.logger.Printf("Ağ bağdaştırıcısı değişikliği algılandı; sistem DNS ayarları güncellendi")
				s.pool.CloseIdleConnections()
				s.triggerHealthCheck()
			}
		}
	}
}

func (s *Service) pruneLoop() {
	defer s.wg.Done()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.cache.Prune()
		}
	}
}

func (s *Service) signalHealthReset() {
	select {
	case s.healthReset <- struct{}{}:
	default:
	}
}

func (s *Service) triggerHealthCheck() {
	// The health worker coalesces repeated trigger signals and performs the
	// check in its own tracked goroutine, so callers never spawn untracked
	// probe goroutines.
	s.signalHealthReset()
}

func (s *Service) syncAutostartLocked() {
	if s.exePath == "" {
		return
	}
	if s.cfg.Settings.StartWithWindows {
		if err := s.startup.Enable(s.startupTargetLocked(), "--minimized"); err != nil {
			// Keep the preference: the user can elevate, install, or fix the
			// Task Scheduler problem and the next sync will retry.
			s.startErr = err.Error()
			s.logger.Printf("Başlangıçta otomatik başlatma uygulanamadı: %v", err)
			return
		}
		s.startErr = ""
		return
	}
	if err := s.startup.Disable(); err != nil {
		s.logger.Printf("Başlangıç kaydı temizlenemedi: %v", err)
	}
	s.startErr = ""
}

// Shutdown restores the system DNS if needed, stops listeners and background
// workers, and closes the log file. It is safe to call more than once.
func (s *Service) Shutdown(ctx context.Context) error {
	s.shutdownOnce.Do(func() {
		if ctx == nil {
			ctx = context.Background()
		}
		var errs []error

		s.mu.Lock()
		wasInitialized := s.initialized
		s.shuttingDown = true
		if s.winNet != nil {
			state, statusErr := s.winNet.Status()
			needsRestore := s.cfg.Settings.AutoApplyDNS || (statusErr == nil && state.Active)
			if needsRestore {
				report, restoreErr := s.winNet.Restore(ctx)
				if restoreErr != nil {
					s.autoErr = "Kapanışta sistem DNS ayarları tamamen geri yüklenemedi: " + restoreErr.Error()
					s.logger.Printf("%s", s.autoErr)
					errs = append(errs, fmt.Errorf("DNS geri yükleme: %w", restoreErr))
				} else if len(report.Restored) > 0 {
					s.autoErr = ""
					s.logger.Printf("Kapanışta sistem DNS ayarları geri yüklendi: %d bağdaştırıcı", len(report.Restored))
				}
			}
			// The system DNS has been restored; keep AutoApplyDNS as the
			// user's saved preference so a logon start applies it again.
		}
		cancel := s.cancel
		s.mu.Unlock()

		if cancel != nil {
			cancel()
		}
		if wasInitialized && s.dnsServer != nil {
			if err := s.dnsServer.Stop(ctx); err != nil {
				errs = append(errs, err)
			}
		}
		if s.pool != nil {
			s.pool.Close()
		}
		if wasInitialized {
			done := make(chan struct{})
			go func() {
				s.wg.Wait()
				close(done)
			}()
			select {
			case <-done:
			case <-ctx.Done():
				errs = append(errs, fmt.Errorf("arka plan görevleri zamanında durmadı: %w", ctx.Err()))
			}
		}
		s.shutdownErr = errors.Join(errs...)
		if s.closeLog != nil {
			s.closeLog()
			s.closeLog = nil
		}
	})
	return s.shutdownErr
}
