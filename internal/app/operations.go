package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/cache"
	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/AxonFlix/KalyxDNS/internal/i18n"
	"github.com/AxonFlix/KalyxDNS/internal/router"
)

// SettingsUpdate is the payload accepted by UpdateSettings. AutoApplyDNS and
// StartWithWindows have dedicated endpoints so their side effects are applied
// atomically instead of being silently changed by a generic settings save.
type SettingsUpdate struct {
	FilterAAAA     bool            `json:"filter_aaaa"`
	RTTIntervalSec int             `json:"rtt_interval_sec"`
	CacheSize      int             `json:"cache_size"`
	MinTTLSec      int             `json:"min_ttl_sec"`
	MaxTTLSec      int             `json:"max_ttl_sec"`
	ServeStale     bool            `json:"serve_stale"`
	StaleTTLSec    int             `json:"stale_ttl_sec"`
	HedgeMs        int             `json:"hedge_ms"`
	QueryTimeoutMs int             `json:"query_timeout_ms"`
	Network        *config.Network `json:"network,omitempty"`
}

func saveError(err error) error {
	return fmt.Errorf("yapılandırma kaydedilemedi: %w", err)
}

func serverIndexByID(servers []config.ServerConfig, id string) int {
	for i := range servers {
		if servers[i].ID == id {
			return i
		}
	}
	return -1
}

func ruleIndexByID(rules []config.Rule, id string) int {
	for i := range rules {
		if rules[i].ID == id {
			return i
		}
	}
	return -1
}

func rulesUsingServer(rules []config.Rule, serverID string) []string {
	var patterns []string
	for _, rule := range rules {
		if rule.ServerID == serverID {
			patterns = append(patterns, rule.Pattern)
		}
	}
	return patterns
}

func (s *Service) uniqueServerNameLocked(name, ignoreID string) error {
	for _, server := range s.cfg.Servers {
		if server.ID != ignoreID && strings.EqualFold(server.Name, name) {
			return fmt.Errorf("bu adda bir sunucu zaten var: %q", name)
		}
	}
	return nil
}

func (s *Service) newServerIDLocked() string {
	for {
		id := config.NewID("srv")
		if serverIndexByID(s.cfg.Servers, id) < 0 {
			return id
		}
	}
}

func (s *Service) newRuleIDLocked() string {
	for {
		id := config.NewID("rule")
		if ruleIndexByID(s.cfg.Rules, id) < 0 {
			return id
		}
	}
}

func (s *Service) validateRuleLocked(rule config.Rule, servers []config.ServerConfig) (config.Rule, error) {
	validated, err := router.ValidateRule(rule, servers)
	if err != nil {
		return validated, err
	}
	if validated.Action == config.RuleServer && validated.Enabled {
		for _, server := range servers {
			if server.ID == validated.ServerID && !server.Enabled {
				return validated, fmt.Errorf("hedef sunucu %q pasif; önce etkinleştirin", server.Name)
			}
		}
	}
	return validated, nil
}

// AddServer validates and appends a server, then hot-reloads the pool.
func (s *Service) AddServer(input config.ServerConfig) (config.ServerConfig, error) {
	s.mu.Lock()
	normalized, err := config.SanitizeServer(input)
	if err != nil {
		s.mu.Unlock()
		return config.ServerConfig{}, err
	}
	normalized.ID = s.newServerIDLocked()
	if err := s.uniqueServerNameLocked(normalized.Name, ""); err != nil {
		s.mu.Unlock()
		return config.ServerConfig{}, err
	}
	next := s.cfg.Clone()
	next.Servers = append(next.Servers, normalized)
	oldServers := s.cfg.Servers
	if err := s.pool.SetServers(next.Servers); err != nil {
		s.mu.Unlock()
		return config.ServerConfig{}, fmt.Errorf("sunucu istemcisi oluşturulamadı: %w", err)
	}
	if err := config.Save(s.cfgPath, next); err != nil {
		_ = s.pool.SetServers(oldServers)
		s.mu.Unlock()
		return config.ServerConfig{}, saveError(err)
	}
	s.cfg = next
	s.mu.Unlock()
	s.logger.Printf("Upstream sunucu eklendi: %s (%s %s)", normalized.Name, normalized.Protocol, normalized.Address)
	if normalized.Enabled {
		s.triggerHealthCheck()
	}
	return normalized, nil
}

// UpdateServer edits an existing server, preserving its ID and runtime health
// data when the wire configuration is unchanged.
func (s *Service) UpdateServer(id string, input config.ServerConfig) (config.ServerConfig, error) {
	s.mu.Lock()
	idx := serverIndexByID(s.cfg.Servers, id)
	if idx < 0 {
		s.mu.Unlock()
		return config.ServerConfig{}, fmt.Errorf("sunucu bulunamadı")
	}
	normalized, err := config.SanitizeServer(input)
	if err != nil {
		s.mu.Unlock()
		return config.ServerConfig{}, err
	}
	normalized.ID = id
	if err := s.uniqueServerNameLocked(normalized.Name, id); err != nil {
		s.mu.Unlock()
		return config.ServerConfig{}, err
	}
	wasEnabled := s.cfg.Servers[idx].Enabled
	if wasEnabled && !normalized.Enabled {
		if patterns := rulesUsingServer(s.cfg.Rules, id); len(patterns) > 0 {
			s.mu.Unlock()
			return config.ServerConfig{}, fmt.Errorf("bu sunucu şu kurallar tarafından kullanılıyor, önce kuralları güncelleyin: %s", strings.Join(patterns, ", "))
		}
	}
	next := s.cfg.Clone()
	next.Servers[idx] = normalized
	if s.cfg.Settings.AutoApplyDNS && countEnabledServers(next.Servers) == 0 {
		s.mu.Unlock()
		return config.ServerConfig{}, fmt.Errorf("otomatik DNS açıkken en az bir etkin upstream sunucu kalmalıdır; önce otomatik DNS'i kapatın")
	}
	oldServers := s.cfg.Servers
	if err := s.pool.SetServers(next.Servers); err != nil {
		s.mu.Unlock()
		return config.ServerConfig{}, fmt.Errorf("sunucu istemcisi oluşturulamadı: %w", err)
	}
	if err := config.Save(s.cfgPath, next); err != nil {
		_ = s.pool.SetServers(oldServers)
		s.mu.Unlock()
		return config.ServerConfig{}, saveError(err)
	}
	s.cfg = next
	s.mu.Unlock()
	s.logger.Printf("Upstream sunucu güncellendi: %s (%s %s, etkin: %v)", normalized.Name, normalized.Protocol, normalized.Address, normalized.Enabled)
	if normalized.Enabled {
		s.triggerHealthCheck()
	} else {
		s.signalHealthReset()
	}
	return normalized, nil
}

// DeleteServer removes a server that is not referenced by any rule.
func (s *Service) DeleteServer(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := serverIndexByID(s.cfg.Servers, id)
	if idx < 0 {
		return fmt.Errorf("sunucu bulunamadı")
	}
	name := s.cfg.Servers[idx].Name
	if patterns := rulesUsingServer(s.cfg.Rules, id); len(patterns) > 0 {
		return fmt.Errorf("bu sunucu şu kurallar tarafından kullanılıyor, önce kuralları güncelleyin: %s", strings.Join(patterns, ", "))
	}
	next := s.cfg.Clone()
	next.Servers = append(next.Servers[:idx], next.Servers[idx+1:]...)
	if s.cfg.Settings.AutoApplyDNS && countEnabledServers(next.Servers) == 0 {
		return fmt.Errorf("otomatik DNS açıkken en az bir etkin upstream sunucu kalmalıdır; önce otomatik DNS'i kapatın")
	}
	oldServers := s.cfg.Servers
	if err := s.pool.SetServers(next.Servers); err != nil {
		return fmt.Errorf("upstream havuzu güncellenemedi: %w", err)
	}
	if err := config.Save(s.cfgPath, next); err != nil {
		_ = s.pool.SetServers(oldServers)
		return saveError(err)
	}
	s.cfg = next
	s.signalHealthReset()
	s.logger.Printf("Upstream sunucu silindi: %s", name)
	return nil
}

// AddRule appends a rule at the end of the priority order.
func (s *Service) AddRule(input config.Rule) (config.Rule, error) {
	s.mu.Lock()
	validated, err := s.validateRuleLocked(input, s.cfg.Servers)
	if err != nil {
		s.mu.Unlock()
		return config.Rule{}, err
	}
	validated.ID = s.newRuleIDLocked()
	validated.Priority = len(s.cfg.Rules) + 1
	next := s.cfg.Clone()
	next.Rules = append(next.Rules, validated)
	oldRules := s.cfg.Rules
	if err := s.router.SetRules(next.Rules); err != nil {
		s.mu.Unlock()
		return config.Rule{}, err
	}
	s.cache.Flush()
	if err := config.Save(s.cfgPath, next); err != nil {
		_ = s.router.SetRules(oldRules)
		s.cache.Flush()
		s.mu.Unlock()
		return config.Rule{}, saveError(err)
	}
	s.cfg = next
	s.mu.Unlock()
	s.logger.Printf("Kural eklendi: %s -> %s (öncelik %d)", validated.Pattern, validated.Action, validated.Priority)
	return validated, nil
}

// UpdateRule edits a rule while preserving its ID and priority position.
func (s *Service) UpdateRule(id string, input config.Rule) (config.Rule, error) {
	s.mu.Lock()
	idx := ruleIndexByID(s.cfg.Rules, id)
	if idx < 0 {
		s.mu.Unlock()
		return config.Rule{}, fmt.Errorf("kural bulunamadı")
	}
	validated, err := s.validateRuleLocked(input, s.cfg.Servers)
	if err != nil {
		s.mu.Unlock()
		return config.Rule{}, err
	}
	validated.ID = id
	validated.Priority = s.cfg.Rules[idx].Priority
	next := s.cfg.Clone()
	next.Rules[idx] = validated
	oldRules := s.cfg.Rules
	if err := s.router.SetRules(next.Rules); err != nil {
		s.mu.Unlock()
		return config.Rule{}, err
	}
	s.cache.Flush()
	if err := config.Save(s.cfgPath, next); err != nil {
		_ = s.router.SetRules(oldRules)
		s.cache.Flush()
		s.mu.Unlock()
		return config.Rule{}, saveError(err)
	}
	s.cfg = next
	s.mu.Unlock()
	s.logger.Printf("Kural güncellendi: %s -> %s", validated.Pattern, validated.Action)
	return validated, nil
}

// DeleteRule removes a rule and renumbers the remaining priorities.
func (s *Service) DeleteRule(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := ruleIndexByID(s.cfg.Rules, id)
	if idx < 0 {
		return fmt.Errorf("kural bulunamadı")
	}
	nextRules := append([]config.Rule(nil), s.cfg.Rules[:idx]...)
	nextRules = append(nextRules, s.cfg.Rules[idx+1:]...)
	for i := range nextRules {
		nextRules[i].Priority = i + 1
	}
	next := s.cfg.Clone()
	next.Rules = nextRules
	oldRules := s.cfg.Rules
	if err := s.router.SetRules(next.Rules); err != nil {
		return err
	}
	s.cache.Flush()
	if err := config.Save(s.cfgPath, next); err != nil {
		_ = s.router.SetRules(oldRules)
		s.cache.Flush()
		return saveError(err)
	}
	s.cfg = next
	s.logger.Printf("Kural silindi: %s", id)
	return nil
}

// MoveRule swaps a rule with its neighbour. direction must be -1 (up) or +1
// (down). Moving beyond the ends is a no-op.
func (s *Service) MoveRule(id string, direction int) error {
	if direction != -1 && direction != 1 {
		return fmt.Errorf("geçersiz yön")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := ruleIndexByID(s.cfg.Rules, id)
	if idx < 0 {
		return fmt.Errorf("kural bulunamadı")
	}
	target := idx + direction
	if target < 0 || target >= len(s.cfg.Rules) {
		return nil
	}
	nextRules := append([]config.Rule(nil), s.cfg.Rules...)
	nextRules[idx], nextRules[target] = nextRules[target], nextRules[idx]
	for i := range nextRules {
		nextRules[i].Priority = i + 1
	}
	next := s.cfg.Clone()
	next.Rules = nextRules
	oldRules := s.cfg.Rules
	if err := s.router.SetRules(next.Rules); err != nil {
		return err
	}
	s.cache.Flush()
	if err := config.Save(s.cfgPath, next); err != nil {
		_ = s.router.SetRules(oldRules)
		s.cache.Flush()
		return saveError(err)
	}
	s.cfg = next
	s.logger.Printf("Kural sırası değişti: %s yön %d", id, direction)
	return nil
}

func (s *Service) applyRuntimeSettings(settings config.Settings) {
	s.pool.SetTiming(
		time.Duration(settings.HedgeMs)*time.Millisecond,
		time.Duration(settings.QueryTimeoutMs)*time.Millisecond,
	)
	s.cache.Configure(
		settings.CacheSize,
		time.Duration(settings.MinTTLSec)*time.Second,
		time.Duration(settings.MaxTTLSec)*time.Second,
		settings.ServeStale,
		time.Duration(settings.StaleTTLSec)*time.Second,
	)
	s.storeSettings(settings)
}

// EffectiveLanguage returns the language currently used by the tray and native
// dialogs. The caller must not hold s.mu.
func (s *Service) EffectiveLanguage() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return i18n.Resolve(s.cfg.Settings.Language)
}

// SetLanguage updates the persisted language preference. The effective language
// is resolved from "auto" using the Windows display language.
func (s *Service) SetLanguage(language string) error {
	normalized := i18n.NormalizeSetting(language)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.Settings.Language == normalized {
		return nil
	}
	next := s.cfg.Clone()
	next.Settings.Language = normalized
	if err := config.Save(s.cfgPath, next); err != nil {
		return saveError(err)
	}
	s.cfg = next
	s.storeSettings(next.Settings)
	s.logger.Printf("Arayüz dili güncellendi: %s", normalized)
	return nil
}

// UpdateSettings validates and atomically applies runtime settings. Network
// fields are stored for the next restart.
func (s *Service) UpdateSettings(update SettingsUpdate) error {
	s.mu.Lock()
	oldSettings := s.cfg.Settings
	merged := oldSettings
	merged.FilterAAAA = update.FilterAAAA
	merged.RTTIntervalSec = update.RTTIntervalSec
	merged.CacheSize = update.CacheSize
	merged.MinTTLSec = update.MinTTLSec
	merged.MaxTTLSec = update.MaxTTLSec
	merged.ServeStale = update.ServeStale
	merged.StaleTTLSec = update.StaleTTLSec
	merged.HedgeMs = update.HedgeMs
	merged.QueryTimeoutMs = update.QueryTimeoutMs
	normalized, err := config.NormalizeSettings(merged)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	next := s.cfg.Clone()
	next.Settings = normalized
	networkChanged := false
	if update.Network != nil {
		netw, netErr := config.NormalizeNetwork(*update.Network)
		if netErr != nil {
			s.mu.Unlock()
			return netErr
		}
		if netw != next.Network {
			networkChanged = true
		}
		next.Network = netw
	}
	filterChanged := oldSettings.FilterAAAA != normalized.FilterAAAA
	intervalChanged := oldSettings.RTTIntervalSec != normalized.RTTIntervalSec
	s.applyRuntimeSettings(normalized)
	if filterChanged {
		s.cache.Flush()
	}
	if err := config.Save(s.cfgPath, next); err != nil {
		s.applyRuntimeSettings(oldSettings)
		if filterChanged {
			s.cache.Flush()
		}
		s.mu.Unlock()
		return saveError(err)
	}
	s.cfg = next
	s.mu.Unlock()
	if intervalChanged {
		s.signalHealthReset()
	}
	if filterChanged {
		s.logger.Printf("AAAA filtresi %s; önbellek temizlendi", map[bool]string{true: "açıldı", false: "kapatıldı"}[normalized.FilterAAAA])
	}
	if networkChanged {
		s.logger.Printf("Ağ ayarları kaydedildi; değişiklikler sonraki başlatmada etkin olacak")
	}
	return nil
}

// SetStartWithWindows applies the Task Scheduler logon task immediately and
// persists the preference only if the task change succeeds.
func (s *Service) SetStartWithWindows(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exePath == "" {
		return fmt.Errorf("çalıştırılabilir dosya yolu belirlenemedi")
	}
	wasEnabled := s.cfg.Settings.StartWithWindows
	target := s.startupTargetLocked()
	var err error
	if enabled {
		err = s.startup.Enable(target, "--minimized")
	} else {
		err = s.startup.Disable()
	}
	if err != nil {
		s.startErr = err.Error()
		return fmt.Errorf("başlangıç ayarı uygulanamadı: %w", err)
	}
	next := s.cfg.Clone()
	next.Settings.StartWithWindows = enabled
	if err := config.Save(s.cfgPath, next); err != nil {
		if enabled {
			_ = s.startup.Disable()
		} else if wasEnabled {
			_ = s.startup.Enable(target, "--minimized")
		}
		s.startErr = saveError(err).Error()
		return saveError(err)
	}
	s.cfg = next
	s.storeSettings(next.Settings)
	s.startErr = ""
	s.logger.Printf("Windows başlangıcında otomatik başlatma %s", map[bool]string{true: "açıldı", false: "kapatıldı"}[enabled])
	return nil
}

func (s *Service) clearAutoDesiredLocked() {
	if !s.cfg.Settings.AutoApplyDNS {
		return
	}
	s.cfg.Settings.AutoApplyDNS = false
	s.storeSettings(s.cfg.Settings)
	if err := config.Save(s.cfgPath, s.cfg); err != nil {
		s.logger.Printf("Otomatik DNS tercihi kapatılırken yapılandırma kaydedilemedi: %v", err)
	}
}

// applyAutoDNSLocked applies or removes the Windows DNS takeover. The caller
// must hold s.mu. startup is true only for the logon/startup attempt: transient
// apply failures then keep the saved preference so a later network-ready
// reconciliation can retry instead of silently disabling the user's choice.
func (s *Service) applyAutoDNSLocked(enable bool, startup bool) error {
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if enable {
		rt := s.dnsServer.Runtime()
		if ok, reason := autoDNSCompatibility(i18n.Resolve(s.cfg.Settings.Language), s.isAdmin, rt, s.dataDirFallback, countEnabledServers(s.cfg.Servers)); !ok {
			// Compatibility reasons are recomputed by State in the active language;
			// keeping the translated text here would become stale after a language switch.
			s.autoErr = ""
			s.clearAutoDesiredLocked()
			return fmt.Errorf("%s", reason)
		}
		// A stale active state that is not desired must be cleaned before a new
		// snapshot is taken, otherwise the original DNS values would be lost.
		if existing, statusErr := s.winNet.Status(); statusErr != nil {
			s.autoErr = "Ağ durum dosyası okunamadı: " + statusErr.Error()
			s.clearAutoDesiredLocked()
			return fmt.Errorf("%s", s.autoErr)
		} else if existing.Active && !s.cfg.Settings.AutoApplyDNS {
			if _, rbErr := s.winNet.Restore(ctx); rbErr != nil {
				s.autoErr = "Önceki yarım kalan DNS durumu temizlenemedi: " + rbErr.Error()
				s.logger.Printf("%s", s.autoErr)
				return fmt.Errorf("%s", s.autoErr)
			}
		}
		if _, err := s.winNet.Apply(ctx, []string{"127.0.0.1"}); err != nil {
			s.autoErr = "Sistem DNS'i yönlendirilemedi: " + err.Error()
			s.logger.Printf("%s", s.autoErr)
			if !startup {
				s.clearAutoDesiredLocked()
			}
			return fmt.Errorf("%s", s.autoErr)
		}
		s.cfg.Settings.AutoApplyDNS = true
		s.storeSettings(s.cfg.Settings)
		if err := config.Save(s.cfgPath, s.cfg); err != nil {
			msg := "Sistem DNS ayarı uygulandı ancak yapılandırma kaydedilemedi: " + err.Error()
			if _, rbErr := s.winNet.Restore(ctx); rbErr != nil {
				msg += "; geri alma da başarısız: " + rbErr.Error()
			}
			if !startup {
				s.cfg.Settings.AutoApplyDNS = false
				s.storeSettings(s.cfg.Settings)
			}
			s.autoErr = msg
			return fmt.Errorf("%s", msg)
		}
		s.autoErr = ""
		s.logger.Printf("Sistem DNS'i 127.0.0.1 adresine yönlendirildi")
		return nil
	}

	report, restoreErr := s.winNet.Restore(ctx)
	wasDesired := s.cfg.Settings.AutoApplyDNS
	s.cfg.Settings.AutoApplyDNS = false
	s.storeSettings(s.cfg.Settings)
	var saveErr error
	if wasDesired {
		saveErr = config.Save(s.cfgPath, s.cfg)
	}
	if restoreErr != nil {
		s.autoErr = "Sistem DNS ayarları geri yüklenemedi: " + restoreErr.Error()
		if saveErr != nil {
			s.autoErr += "; ayar kaydedilemedi: " + saveErr.Error()
		}
		s.logger.Printf("%s", s.autoErr)
		return fmt.Errorf("%s", s.autoErr)
	}
	s.autoErr = ""
	if len(report.Restored) > 0 {
		s.logger.Printf("Sistem DNS ayarları geri yüklendi: %s", strings.Join(report.Restored, ", "))
	}
	if len(report.Skipped) > 0 {
		s.logger.Printf("Artık mevcut olmayan bağdaştırıcılar atlandı: %s", strings.Join(report.Skipped, ", "))
	}
	if saveErr != nil {
		s.autoErr = "Sistem DNS ayarları geri yüklendi ancak yapılandırma kaydedilemedi: " + saveErr.Error()
		return fmt.Errorf("%s", s.autoErr)
	}
	return nil
}

// ensureStartupForAutoDNSLocked enables the hidden Task Scheduler logon task
// when automatic DNS takeover is turned on. The logon task runs with
// --minimized so KalyxDNS re-applies the saved DNS preference after a reboot
// without showing the UI. The caller must hold s.mu.
func (s *Service) ensureStartupForAutoDNSLocked() {
	if !s.isAdmin || s.cfg.Settings.StartWithWindows || s.exePath == "" {
		return
	}
	target := s.startupTargetLocked()
	if err := s.startup.Enable(target, "--minimized"); err != nil {
		s.startErr = err.Error()
		s.logger.Printf("Otomatik DNS'in yeniden açılışta uygulanması için başlangıç görevi oluşturulamadı: %v", err)
		return
	}
	next := s.cfg.Clone()
	next.Settings.StartWithWindows = true
	if err := config.Save(s.cfgPath, next); err != nil {
		_ = s.startup.Disable()
		s.startErr = saveError(err).Error()
		s.logger.Printf("Otomatik DNS için başlangıç görevi kaydedilemedi: %v", err)
		return
	}
	s.cfg = next
	s.storeSettings(next.Settings)
	s.startErr = ""
	s.logger.Printf("Sistem DNS'inin her açılışta uygulanması için Windows başlangıç görevi etkinleştirildi")
}

// SetAutoDNS enables or disables the Windows system DNS takeover. Turning it
// on also schedules a hidden logon start so the same DNS preference is
// re-applied after Windows restarts.
func (s *Service) SetAutoDNS(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.applyAutoDNSLocked(enabled, false); err != nil {
		return err
	}
	if enabled {
		s.ensureStartupForAutoDNSLocked()
	}
	return nil
}

// RestoreDNS forces a rollback and turns off the auto-DNS preference.
func (s *Service) RestoreDNS() error {
	return s.SetAutoDNS(false)
}

// CheckAll probes every enabled upstream once.
func (s *Service) CheckAll(ctx context.Context) error {
	return s.pool.CheckAll(ctx)
}

// FlushCache clears all DNS cache entries and returns the updated statistics.
func (s *Service) FlushCache() cache.Stats {
	s.cache.Flush()
	s.logger.Printf("DNS önbelleği temizlendi")
	return s.cache.Snapshot()
}

// ClearLogs empties the live log buffer and returns the last sequence number.
func (s *Service) ClearLogs() uint64 {
	return s.logs.Clear()
}

// LastLogSeq returns the most recently assigned live-log sequence number.
func (s *Service) LastLogSeq() uint64 {
	return s.logs.LastSeq()
}
