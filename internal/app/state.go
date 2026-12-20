package app

import (
	"net"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/cache"
	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/AxonFlix/KalyxDNS/internal/dnsserver"
	"github.com/AxonFlix/KalyxDNS/internal/i18n"
	"github.com/AxonFlix/KalyxDNS/internal/install"
	"github.com/AxonFlix/KalyxDNS/internal/logstore"
	"github.com/AxonFlix/KalyxDNS/internal/privacy"
	"github.com/AxonFlix/KalyxDNS/internal/upstream"
)

// DataDirAttemptView describes one location tried while preparing the active
// data directory. Labels are masked; raw paths are never sent to clients.
type DataDirAttemptView struct {
	Label     string `json:"label"`
	Error     string `json:"error,omitempty"`
	Selected  bool   `json:"selected,omitempty"`
	Temporary bool   `json:"temporary,omitempty"`
}

// RuntimeView describes the process and its live listeners.
type RuntimeView struct {
	Version          string               `json:"version"`
	Language         string               `json:"language"`
	UIURL            string               `json:"ui_url"`
	DataDir          string               `json:"data_dir"`
	DataDirPrimary   string               `json:"data_dir_primary,omitempty"`
	DataDirFallback  bool                 `json:"data_dir_fallback"`
	DataDirTemporary bool                 `json:"data_dir_temporary"`
	DataDirReason    string               `json:"data_dir_reason,omitempty"`
	DataDirAttempts  []DataDirAttemptView `json:"data_dir_attempts,omitempty"`
	ConfigPath       string               `json:"config_path"`
	LogPath          string               `json:"log_path"`
	StatePath        string               `json:"state_path"`
	Endpoints        []dnsserver.Endpoint `json:"endpoints"`
	EffectiveDNSAddr string               `json:"effective_dns_addr"`
	EffectiveDNSPort int                  `json:"effective_dns_port"`
	FallbackUsed     bool                 `json:"fallback_used"`
	FallbackOwner    string               `json:"fallback_owner,omitempty"`
	FallbackReason   string               `json:"fallback_reason,omitempty"`
	IPv6Bound        bool                 `json:"ipv6_bound"`
	APIPort          int                  `json:"api_port"`
	IsAdmin          bool                 `json:"is_admin"`
	NetworkPending   bool                 `json:"network_pending"`
	ExePath          string               `json:"exe_path,omitempty"`
	InstallDir       string               `json:"install_dir,omitempty"`
	InstalledExe     string               `json:"installed_exe,omitempty"`
	InstallShortcut  string               `json:"install_shortcut,omitempty"`
	Installed        bool                 `json:"installed"`
	RunningInstalled bool                 `json:"running_installed"`
}

// StartupView describes the Task Scheduler logon entry.
type StartupView struct {
	Configured bool   `json:"configured"`
	Method     string `json:"method"`
	Target     string `json:"target,omitempty"`
	Error      string `json:"error,omitempty"`
	CanManage  bool   `json:"can_manage"`
}

// BestView identifies the currently preferred upstream.
type BestView struct {
	Available bool    `json:"available"`
	ServerID  string  `json:"server_id,omitempty"`
	Name      string  `json:"name,omitempty"`
	RTTMs     float64 `json:"rtt_ms"`
	HasRTT    bool    `json:"has_rtt"`
}

// ServerView is the API representation of one upstream server.
type ServerView struct {
	ID                  string          `json:"id"`
	Name                string          `json:"name"`
	Protocol            config.Protocol `json:"protocol"`
	Address             string          `json:"address"`
	Bootstrap           []string        `json:"bootstrap,omitempty"`
	Enabled             bool            `json:"enabled"`
	RTTMs               float64         `json:"rtt_ms"`
	HasRTT              bool            `json:"has_rtt"`
	LastRTTMs           float64         `json:"last_rtt_ms"`
	Health              string          `json:"health"`
	Role                string          `json:"role"`
	SuccessRate         float64         `json:"success_rate"`
	Successes           uint64          `json:"successes"`
	Failures            uint64          `json:"failures"`
	ConsecutiveFailures int             `json:"consecutive_failures"`
	ProbeCount          uint64          `json:"probe_count"`
	LastCheckedAt       *time.Time      `json:"last_checked_at,omitempty"`
	LastError           string          `json:"last_error,omitempty"`
}

// AutoDNSView describes Windows DNS takeover state.
type AutoDNSView struct {
	Desired        bool       `json:"desired"`
	Active         bool       `json:"active"`
	Compatible     bool       `json:"compatible"`
	Reason         string     `json:"reason,omitempty"`
	Error          string     `json:"error,omitempty"`
	AppliedAt      *time.Time `json:"applied_at,omitempty"`
	RestoredAt     *time.Time `json:"restored_at,omitempty"`
	AppliedServers []string   `json:"applied_servers,omitempty"`
	AdapterNames   []string   `json:"adapter_names,omitempty"`
}

// State is the complete snapshot consumed by the web control panel.
type State struct {
	Runtime     RuntimeView       `json:"runtime"`
	Best        BestView          `json:"best"`
	Servers     []ServerView      `json:"servers"`
	Rules       []config.Rule     `json:"rules"`
	Settings    config.Settings   `json:"settings"`
	Network     config.Network    `json:"network"`
	AutoDNS     AutoDNSView       `json:"auto_dns"`
	Startup     StartupView       `json:"startup"`
	Cache       cache.Stats       `json:"cache"`
	Metrics     dnsserver.Metrics `json:"metrics"`
	Initialized bool              `json:"initialized"`
}

func countEnabledServers(servers []config.ServerConfig) int {
	count := 0
	for _, server := range servers {
		if server.Enabled {
			count++
		}
	}
	return count
}

func autoDNSCompatibility(language string, isAdmin bool, rt dnsserver.RuntimeInfo, dataDirFallback bool, enabledServers int) (bool, string) {
	if dataDirFallback {
		return false, i18n.Text(language, "auto.reason.dataDirFallback")
	}
	if !isAdmin {
		return false, i18n.Text(language, "auto.reason.adminRequired")
	}
	if enabledServers == 0 {
		return false, i18n.Text(language, "auto.reason.noServer")
	}
	host, port, err := net.SplitHostPort(rt.EffectiveAddr)
	if err != nil || rt.EffectiveAddr == "" {
		return false, i18n.Text(language, "auto.reason.listenerNotReady")
	}
	if rt.FallbackUsed || port != "53" || host != "127.0.0.1" {
		return false, i18n.Text(language, "auto.reason.wrongAddress", rt.EffectiveAddr)
	}
	return true, ""
}

// State builds a consistent snapshot of configuration and live runtime data.
func (s *Service) State() State {
	s.mu.Lock()
	cfg := s.cfg.Clone()
	language := i18n.Resolve(cfg.Settings.Language)
	runtimeInfo := s.dnsServer.Runtime()
	metrics := s.dnsServer.Metrics()
	autoState, statusErr := s.winNet.Status()
	uiURL := s.uiURL
	apiPort := s.apiPort
	isAdmin := s.isAdmin
	autoErr := s.autoErr
	networkErr := s.networkErr
	startErr := s.startErr
	initialized := s.initialized
	networkPending := cfg.Network != s.networkAtStartup
	exePath := s.exePath
	installPaths := s.installPaths
	labels := s.labels
	dataDirFallback := s.dataDirFallback
	dataDirTemporary := s.dataDirTemporary
	dataDirReason := s.dataDirReason
	dataDirRequestedLabel := s.dataDirRequestedLabel
	var dataDirAttempts []DataDirAttemptView
	if dataDirFallback {
		for _, attempt := range s.dataDirAttempts {
			dataDirAttempts = append(dataDirAttempts, DataDirAttemptView{
				Label:     attempt.Label,
				Error:     attempt.Error,
				Selected:  attempt.Selected,
				Temporary: attempt.Temporary,
			})
		}
	}
	s.mu.Unlock()
	if labels == nil {
		labels = privacy.NewEnvironmentRedactor()
	}
	autoErr = labels.Apply(autoErr)
	startErr = labels.Apply(startErr)

	installed := install.IsInstalled(installPaths)
	runningInstalled := install.SamePath(exePath, installPaths.ExePath)
	startupTarget := exePath
	if installed {
		startupTarget = installPaths.ExePath
	}
	startupMethod := "none"
	if cfg.Settings.StartWithWindows {
		startupMethod = "task"
	}

	cacheStats := s.cache.Snapshot()
	poolSnaps := s.pool.Snapshot()
	best, bestOK := s.pool.Best()

	state := State{
		Cache:    cacheStats,
		Metrics:  metrics,
		Rules:    append([]config.Rule{}, cfg.Rules...),
		Settings: cfg.Settings,
		Network:  cfg.Network,
		Runtime: RuntimeView{
			Version:          Version,
			Language:         language,
			UIURL:            uiURL,
			DataDir:          labels.PathLabel(s.dataDir),
			DataDirPrimary:   dataDirRequestedLabel,
			DataDirFallback:  dataDirFallback,
			DataDirTemporary: dataDirTemporary,
			DataDirReason:    dataDirReason,
			DataDirAttempts:  dataDirAttempts,
			ConfigPath:       labels.PathLabel(s.cfgPath),
			LogPath:          labels.PathLabel(config.LogPath(s.dataDir)),
			StatePath:        labels.PathLabel(s.winNet.StatePath()),
			Endpoints:        append([]dnsserver.Endpoint(nil), runtimeInfo.Endpoints...),
			EffectiveDNSAddr: runtimeInfo.EffectiveAddr,
			EffectiveDNSPort: runtimeInfo.EffectivePort,
			FallbackUsed:     runtimeInfo.FallbackUsed,
			FallbackOwner:    runtimeInfo.FallbackOwner,
			FallbackReason:   runtimeInfo.FallbackReason,
			IPv6Bound:        runtimeInfo.IPv6Bound,
			APIPort:          apiPort,
			IsAdmin:          isAdmin,
			NetworkPending:   networkPending,
			ExePath:          labels.PathLabel(exePath),
			InstallDir:       labels.PathLabel(installPaths.InstallDir),
			InstalledExe:     labels.PathLabel(installPaths.ExePath),
			InstallShortcut:  labels.PathLabel(installPaths.ShortcutPath),
			Installed:        installed,
			RunningInstalled: runningInstalled,
		},
		Startup: StartupView{
			Configured: cfg.Settings.StartWithWindows,
			Method:     startupMethod,
			Target:     labels.PathLabel(startupTarget),
			Error:      startErr,
			CanManage:  isAdmin,
		},
		Initialized: initialized,
	}
	if bestOK {
		state.Best = BestView{
			Available: true,
			ServerID:  best.Config.ID,
			Name:      best.Config.Name,
			RTTMs:     best.Status.RTTMs,
			HasRTT:    best.Status.HasRTT,
		}
	}

	state.Servers = make([]ServerView, 0, len(poolSnaps))
	for _, snap := range poolSnaps {
		st := snap.Status
		role := "standby"
		switch {
		case !snap.Config.Enabled:
			role = "disabled"
		case st.Health != upstream.HealthHealthy:
			role = "offline"
		case bestOK && snap.Config.ID == best.Config.ID:
			role = "active"
		}
		total := st.Successes + st.Failures
		rate := 0.0
		if total > 0 {
			rate = float64(st.Successes) / float64(total)
		}
		view := ServerView{
			ID:                  snap.Config.ID,
			Name:                snap.Config.Name,
			Protocol:            snap.Config.Protocol,
			Address:             snap.Config.Address,
			Bootstrap:           append([]string(nil), snap.Config.Bootstrap...),
			Enabled:             snap.Config.Enabled,
			RTTMs:               st.RTTMs,
			HasRTT:              st.HasRTT,
			LastRTTMs:           st.LastRTTMs,
			Health:              st.Health,
			Role:                role,
			SuccessRate:         rate,
			Successes:           st.Successes,
			Failures:            st.Failures,
			ConsecutiveFailures: st.ConsecutiveFailures,
			ProbeCount:          st.ProbeCount,
			LastError:           st.LastError,
		}
		if !st.LastCheckedAt.IsZero() {
			checked := st.LastCheckedAt
			view.LastCheckedAt = &checked
		}
		state.Servers = append(state.Servers, view)
	}

	compatible, reason := autoDNSCompatibility(language, isAdmin, runtimeInfo, dataDirFallback, countEnabledServers(cfg.Servers))
	autoErrText := autoErr
	if autoErrText == "" && networkErr != "" {
		autoErrText = labels.Apply(networkErr)
	}
	if statusErr != nil && autoErrText == "" {
		autoErrText = labels.Apply("Ağ durum dosyası okunamadı: " + statusErr.Error())
	}
	autoView := AutoDNSView{
		Desired:    cfg.Settings.AutoApplyDNS,
		Active:     autoState.Active,
		Compatible: compatible,
		Reason:     reason,
		Error:      autoErrText,
		AppliedAt:  autoState.AppliedAt,
		RestoredAt: autoState.RestoredAt,
	}
	autoView.AppliedServers = append([]string(nil), autoState.AppliedServers...)
	for _, adapter := range autoState.Adapters {
		autoView.AdapterNames = append(autoView.AdapterNames, adapter.Name)
	}
	state.AutoDNS = autoView
	return state
}

// Logs returns buffered live records newer than after.
func (s *Service) Logs(after uint64) []logstore.Entry {
	return s.logs.Since(after)
}
