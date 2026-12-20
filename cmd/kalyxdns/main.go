// Command kalyxdns is the KalyxDNS Windows desktop application. It runs a
// local DNS proxy, serves the embedded control panel on 127.0.0.1 and lives in
// the system tray.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/activation"
	"github.com/AxonFlix/KalyxDNS/internal/api"
	"github.com/AxonFlix/KalyxDNS/internal/app"
	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/AxonFlix/KalyxDNS/internal/elevate"
	"github.com/AxonFlix/KalyxDNS/internal/i18n"
	"github.com/AxonFlix/KalyxDNS/internal/privacy"
	"github.com/AxonFlix/KalyxDNS/internal/singleinstance"
	"github.com/AxonFlix/KalyxDNS/internal/tray"
	"github.com/AxonFlix/KalyxDNS/internal/winmsg"
	"github.com/AxonFlix/KalyxDNS/internal/winnet"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	language := i18n.Resolve("auto")
	fs := flag.NewFlagSet("KalyxDNS", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	listen := fs.String("listen", "", "birincil DNS dinleme adresi (örn. 127.0.0.1:53); yalnızca bu çalıştırma için")
	fallback := fs.String("fallback-listen", "", "yedek DNS dinleme adresi (örn. 127.0.0.1:5353); yalnızca bu çalıştırma için")
	apiPort := fs.Int("api-port", 0, "kontrol paneli portu (varsayılan 19850); yalnızca bu çalıştırma için")
	dataDir := fs.String("data-dir", "", "yapılandırma, günlük ve durum dosyaları dizini (varsayılan %LOCALAPPDATA%\\KalyxDNS; KALYXDNS_DATA_DIR ortam değişkeni de kullanılabilir)")
	noTray := fs.Bool("no-tray", false, "sistem tepsisi ve otomatik pencere olmadan başlat (başlık/otomasyon)")
	minimized := fs.Bool("minimized", false, "pencereyi açmadan sistem tepsisinde başlat")
	noIPv6 := fs.Bool("no-ipv6", false, "IPv6 ([::1]) dinleyicisini bu çalıştırmada kapat")
	runSeconds := fs.Int("run-seconds", 0, "belirtilen saniye sonra düzgün şekilde kapan (test/otomasyon; 0 = kapalı)")
	waitForLock := fs.Duration("wait-for-lock", 0, "tek örnek kilidi için en fazla bu süre bekle (UAC ile yeniden başlatma)")
	showVersion := fs.Bool("version", false, "sürümü yazdır ve çık")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(os.Stderr, i18n.Text(language, "main.error.unexpectedArg", fs.Arg(0)))
		return 2
	}
	if *showVersion {
		fmt.Printf("KalyxDNS %s\n", app.Version)
		return 0
	}
	if *apiPort != 0 && (*apiPort < 1024 || *apiPort > 65535) {
		fmt.Fprintln(os.Stderr, i18n.Text(language, "main.error.apiPortRange"))
		return 2
	}

	headless := *noTray
	useDialogs := !headless && os.Getenv("KALYXDNS_NO_DIALOG") != "1"
	fatal := func(titleKey string, err error) int {
		title := i18n.Text(language, titleKey)
		message := privacy.MaskText(err.Error())
		fmt.Fprintf(os.Stderr, "%s: %s\n", title, message)
		if useDialogs {
			winmsg.Error(title, message)
		}
		return 1
	}

	dir := strings.TrimSpace(*dataDir)
	if dir == "" {
		if override := strings.TrimSpace(os.Getenv("KALYXDNS_DATA_DIR")); override != "" {
			dir = override
		} else {
			dir = app.DefaultDataDir()
		}
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fatal("main.title.startup", fmt.Errorf("%s: %w", i18n.Text(language, "main.error.resolveDataDir"), err))
	}
	language = startupLanguage(absDir)

	// One process per data directory: a second instance must never restore or
	// overwrite the DNS snapshot owned by the running one. An elevated relaunch
	// can wait briefly for the old process to finish restoring the system DNS.
	key := instanceKey(absDir)
	hints := activation.New(os.TempDir())
	lockName := "Local\\KalyxDNS-" + key
	var lock *singleinstance.Lock
	alreadyRunning := false
	lockDeadline := time.Now().Add(*waitForLock)
	for {
		var lockErr error
		lock, alreadyRunning, lockErr = singleinstance.Acquire(lockName)
		if lockErr != nil {
			return fatal("main.title.startup", lockErr)
		}
		if !alreadyRunning || *waitForLock <= 0 || !time.Now().Before(lockDeadline) {
			break
		}
		if lock != nil {
			lock.Release()
			lock = nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	if lock != nil {
		defer lock.Release()
	}
	if alreadyRunning {
		message := i18n.Text(language, "main.alreadyRunning")
		if useDialogs && !*minimized {
			// A normal second launch (Start menu, search, shortcut) should bring
			// up the panel of the hidden running instance instead of only
			// telling the user to use the tray.
			if err := hints.Activate(key); err != nil {
				winmsg.Info(i18n.Text(language, "main.title.alreadyRunning"), privacy.MaskText(message+"\n\n"+err.Error()))
			}
			return 0
		}
		if !*minimized {
			fmt.Fprintln(os.Stderr, message)
		}
		return 0
	}

	// A normal non-elevated launch gets an actionable warning. Hidden logon
	// starts (--minimized), headless automation and KALYXDNS_NO_DIALOG=1 skip it
	// so they never block boot or tests.
	if useDialogs && !*minimized && !winnet.IsAdmin() {
		warning := i18n.Text(language, "main.uac.message")
		if winmsg.WarnConfirm(i18n.Text(language, "main.title.uacRequired"), warning) {
			exePath, exeErr := os.Executable()
			if exeErr != nil {
				winmsg.Warning(i18n.Text(language, "main.title.relaunchFailed"),
					i18n.Text(language, "main.error.executablePath"))
			} else if err := elevate.RelaunchArgs(exePath, absDir,
				relaunchExtraArgs(*listen, *fallback, *apiPort, *noIPv6, *runSeconds)...); err != nil {
				winmsg.Warning(i18n.Text(language, "main.title.relaunchFailed"),
					privacy.MaskText(err.Error())+"\n\n"+i18n.Text(language, "main.error.continueLimited"))
			} else {
				return 0
			}
		}
	}

	svc, err := app.New(app.Options{
		DataDir:      absDir,
		ListenAddr:   *listen,
		FallbackAddr: *fallback,
		APIPort:      *apiPort,
		DisableIPv6:  *noIPv6,
	})
	if err != nil {
		return fatal("main.title.startup", err)
	}
	language = svc.EffectiveLanguage()
	logger := svc.Logger()
	rootCtx, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()
	svc.SetQuitRequester(cancelRoot)

	// Failure cleanup must be long enough for the network manager to run its
	// independent rollback (netsh/ipconfig) even if startup failed midway.
	shutdownAfterFailure := func() error {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer stopCancel()
		return svc.Shutdown(stopCtx)
	}
	withShutdownError := func(startupErr, cleanupErr error) error {
		if cleanupErr == nil {
			return startupErr
		}
		return errors.Join(startupErr, fmt.Errorf("%s: %w", i18n.Text(svc.EffectiveLanguage(), "main.error.shutdownDNS"), cleanupErr))
	}

	if err := svc.Init(rootCtx); err != nil {
		return fatal("main.title.startup", withShutdownError(err, shutdownAfterFailure()))
	}

	apiServer, err := api.New(svc, api.Options{
		Port:   svc.EffectiveAPIPort(),
		Logger: logger,
	})
	if err != nil {
		return fatal("main.title.controlPanel", withShutdownError(err, shutdownAfterFailure()))
	}
	if err := apiServer.Start(); err != nil {
		return fatal("main.title.controlPanel", withShutdownError(err, shutdownAfterFailure()))
	}
	uiURL := apiServer.URL()
	svc.SetUIURL(uiURL, apiServer.Port())
	logger.Printf("KalyxDNS hazır. Kontrol paneli: %s", uiURL)
	if err := hints.Write(key, uiURL, os.Getpid()); err != nil {
		// The panel still works without activation; the next launch will fall
		// back to the tray instruction.
		logger.Printf("Arayüz etkinleştirme bilgisi yazılamadı: %v", err)
	}
	if !headless {
		// Make the portable app discoverable from Windows Search. An installed
		// app already has its common Start Menu shortcut; otherwise a per-user
		// shortcut is kept up to date for the running executable.
		if err := svc.EnsureStartMenuShortcut(); err != nil {
			logger.Printf("Başlat Menüsü kısayolu hazırlanamadı: %v", err)
		}
	}

	var (
		cleanupOnce    sync.Once
		cleanupCode    int
		cleanupStarted = make(chan struct{})
	)
	// cleanup is shared by the normal exit path and the tray watchdog. The API
	// is stopped first, then the system DNS is restored while the DNS listener
	// is still answering, and only then are listeners and workers stopped.
	cleanup := func(interactive bool) int {
		cleanupOnce.Do(func() {
			close(cleanupStarted)
			_ = hints.Remove(key, os.Getpid())
			code := 0
			apiCtx, apiCancel := context.WithTimeout(context.Background(), 5*time.Second)
			if err := apiServer.Shutdown(apiCtx); err != nil {
				logger.Printf("Kontrol paneli kapanırken hata: %v", err)
				code = 1
			}
			apiCancel()

			svcCtx, svcCancel := context.WithTimeout(context.Background(), 60*time.Second)
			shutdownErr := svc.Shutdown(svcCtx)
			svcCancel()
			cancelRoot()
			if shutdownErr != nil {
				shutdownMessage := privacy.MaskText(shutdownErr.Error())
				shutdownTitle := i18n.Text(svc.EffectiveLanguage(), "main.title.shutdown")
				fmt.Fprintf(os.Stderr, "%s: %s\n", shutdownTitle, shutdownMessage)
				if interactive && useDialogs {
					winmsg.Error(shutdownTitle, shutdownMessage)
				}
				code = 1
			}
			cleanupCode = code
		})
		return cleanupCode
	}

	if !headless {
		// If the tray library fails to initialise (for example before the
		// Explorer shell is ready) its message loop never calls onReady and
		// systray.Quit cannot unblock it. Once a quit has been requested, give
		// the normal path eight seconds and then perform the rollback and exit
		// from this watchdog so the process can never hang with DNS pointed at
		// a listener that is about to disappear.
		go func() {
			<-rootCtx.Done()
			timer := time.NewTimer(8 * time.Second)
			defer timer.Stop()
			select {
			case <-cleanupStarted:
				// The normal path already returned from the tray loop; it owns
				// the shutdown and will exit the process when done.
				return
			case <-timer.C:
			}
			logger.Printf("Sistem tepsisi zamanında kapanmadı; zorunlu kapanış başlatılıyor")
			os.Exit(cleanup(false))
		}()
	}

	if *runSeconds > 0 {
		go func(seconds int) {
			timer := time.NewTimer(time.Duration(seconds) * time.Second)
			defer timer.Stop()
			select {
			case <-timer.C:
				logger.Printf("--run-seconds süresi doldu; düzgün kapanış başlatılıyor")
				cancelRoot()
			case <-rootCtx.Done():
			}
		}(*runSeconds)
	}

	signalCh := make(chan os.Signal, 2)
	signal.Notify(signalCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signalCh)
	go func() {
		select {
		case <-signalCh:
			cancelRoot()
		case <-rootCtx.Done():
		}
	}()

	if headless {
		fmt.Println(i18n.Text(svc.EffectiveLanguage(), "main.headless.running", app.Version, uiURL))
		<-rootCtx.Done()
	} else {
		if !*minimized {
			if err := svc.OpenUIWindow(); err != nil {
				logger.Printf("Kontrol paneli penceresi otomatik açılamadı: %v", err)
			}
		}
		tray.Run(rootCtx, tray.Callbacks{
			OpenWindow: svc.OpenUIWindow,
			ToggleDNS: func() {
				state := svc.State()
				currentlyOn := state.AutoDNS.Desired || state.AutoDNS.Active
				if err := svc.SetAutoDNS(!currentlyOn); err != nil {
					logger.Printf("Tepsi menüsü DNS değişikliği başarısız: %v", err)
				}
			},
			RestoreDNS: func() {
				if err := svc.RestoreDNS(); err != nil {
					logger.Printf("Tepsi menüsü DNS geri yükleme başarısız: %v", err)
				}
			},
			FlushCache: func() { svc.FlushCache() },
			Quit:       cancelRoot,
			OnSessionEnd: func() {
				svc.EmergencyRestoreDNS()
			},
			Status: func() tray.Status {
				state := svc.State()
				return tray.Status{
					Language:       state.Runtime.Language,
					AutoDesired:    state.AutoDNS.Desired,
					AutoActive:     state.AutoDNS.Active,
					AutoCompatible: state.AutoDNS.Compatible,
					AutoReason:     state.AutoDNS.Reason,
					AutoError:      state.AutoDNS.Error,
					DNSAddr:        state.Runtime.EffectiveDNSAddr,
				}
			},
			Logger: logger,
		})
	}

	return cleanup(true)
}

// startupLanguage reads the persisted interface language for dialogs shown
// before the service (and its final data-directory resolution) is available.
func startupLanguage(dataDir string) string {
	if cfg, _, err := config.Load(config.ConfigPath(dataDir)); err == nil {
		return i18n.Resolve(cfg.Settings.Language)
	}
	return i18n.Resolve("auto")
}

func instanceKey(dataDir string) string {
	normalized := strings.ToLower(filepath.Clean(dataDir))
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:10])
}

// relaunchExtraArgs preserves runtime-only overrides when a normal launch asks
// for elevation, so the elevated process behaves like the one the user asked
// to start. The data directory and lock-wait flags are added by elevate.
func relaunchExtraArgs(listen, fallback string, apiPort int, noIPv6 bool, runSeconds int) []string {
	args := make([]string, 0, 10)
	if listen != "" {
		args = append(args, "--listen", listen)
	}
	if fallback != "" {
		args = append(args, "--fallback-listen", fallback)
	}
	if apiPort > 0 {
		args = append(args, "--api-port", fmt.Sprintf("%d", apiPort))
	}
	if noIPv6 {
		args = append(args, "--no-ipv6")
	}
	if runSeconds > 0 {
		args = append(args, "--run-seconds", fmt.Sprintf("%d", runSeconds))
	}
	return args
}
