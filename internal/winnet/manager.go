// Package winnet manages Windows adapter DNS configuration with two-phase
// state persistence and rollback, detects port owners and checks elevation.
package winnet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// StateVersion is the schema version of kalyxdns.state.json.
const StateVersion = 1

const networkOperationTimeout = 30 * time.Second

// Adapter is the captured state of one network adapter's IPv4 DNS settings.
type Adapter struct {
	Name            string   `json:"name"`
	InterfaceIndex  int      `json:"interface_index,omitempty"`
	InterfaceGuid   string   `json:"interface_guid,omitempty"`
	Description     string   `json:"description,omitempty"`
	WasAutomatic    bool     `json:"was_automatic"`
	OriginalServers []string `json:"original_servers,omitempty"`
	IPv4Addresses   []string `json:"ipv4_addresses,omitempty"`
	RouteMetric     int      `json:"route_metric,omitempty"`
}

// Clone returns a deep copy of the adapter.
func (a Adapter) Clone() Adapter {
	out := a
	out.OriginalServers = append([]string(nil), a.OriginalServers...)
	out.IPv4Addresses = append([]string(nil), a.IPv4Addresses...)
	return out
}

// State is the persisted DNS takeover snapshot. Active is true while KalyxDNS
// is responsible for restoring the adapters listed in Adapters.
type State struct {
	Version        int        `json:"version"`
	Active         bool       `json:"active"`
	AppliedAt      *time.Time `json:"applied_at,omitempty"`
	RestoredAt     *time.Time `json:"restored_at,omitempty"`
	AppliedServers []string   `json:"applied_servers,omitempty"`
	Adapters       []Adapter  `json:"adapters,omitempty"`
}

// Clone returns a deep copy of the state.
func (s State) Clone() State {
	out := s
	out.AppliedServers = append([]string(nil), s.AppliedServers...)
	out.Adapters = make([]Adapter, len(s.Adapters))
	for i, a := range s.Adapters {
		out.Adapters[i] = a.Clone()
	}
	if s.AppliedAt != nil {
		t := *s.AppliedAt
		out.AppliedAt = &t
	}
	if s.RestoredAt != nil {
		t := *s.RestoredAt
		out.RestoredAt = &t
	}
	return out
}

// RestoreReport summarises a rollback pass.
type RestoreReport struct {
	Restored []string `json:"restored"`
	Skipped  []string `json:"skipped,omitempty"`
}

// Runner executes a system command and returns stdout. Non-zero exits return
// an error that includes stderr where available.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

// AdapterSource discovers network adapters. Active returns adapters carrying a
// default route; All returns every known adapter (used when restoring state).
type AdapterSource interface {
	Active(ctx context.Context) ([]Adapter, error)
	All(ctx context.Context) ([]Adapter, error)
}

// Manager serialises DNS apply/restore operations and owns the state file.
type Manager struct {
	runner    Runner
	source    AdapterSource
	statePath string
	logger    *log.Logger
	now       func() time.Time
	mu        sync.Mutex
}

// NewManager creates a production manager using Windows registry discovery and
// netsh/ipconfig commands.
func NewManager(statePath string, logger *log.Logger) *Manager {
	return newManager(statePath, newSystemAdapterSource(), execRunner{}, logger, time.Now)
}

func newManager(statePath string, source AdapterSource, runner Runner, logger *log.Logger, now func() time.Time) *Manager {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	if now == nil {
		now = time.Now
	}
	return &Manager{
		runner:    runner,
		source:    source,
		statePath: statePath,
		logger:    logger,
		now:       now,
	}
}

// NewManagerWithSource creates a manager with injected discovery and command
// runner. It is exported for integration tests and alternative backends.
func NewManagerWithSource(statePath string, source AdapterSource, runner Runner, logger *log.Logger) *Manager {
	return newManager(statePath, source, runner, logger, time.Now)
}

// StatePath returns the state file location.
func (m *Manager) StatePath() string { return m.statePath }

func operationContext(parent context.Context) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(parent, networkOperationTimeout)
}

// ListAdapters returns active adapters or all known adapters.
func (m *Manager) ListAdapters(ctx context.Context, activeOnly bool) ([]Adapter, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ctx, cancel := operationContext(ctx)
	defer cancel()
	if activeOnly {
		return m.source.Active(ctx)
	}
	return m.source.All(ctx)
}

// Status reads the persisted state. A missing file is an inactive state.
func (m *Manager) Status() (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadState()
}

// Apply snapshots the active adapters, persists the snapshot before touching
// the system, then points their IPv4 DNS at the supplied servers. On a command
// failure every adapter it touched is rolled back.
func (m *Manager) Apply(ctx context.Context, dnsServers []string) (*State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applyLocked(ctx, dnsServers)
}

func (m *Manager) applyLocked(ctx context.Context, dnsServers []string) (*State, error) {
	servers, err := NormalizeDNSServers(dnsServers)
	if err != nil {
		return nil, err
	}
	ctx, cancel := operationContext(ctx)
	defer cancel()

	existing, loadErr := m.loadState()
	if loadErr != nil {
		return nil, fmt.Errorf("mevcut ağ durumu okunamadı: %w", loadErr)
	}
	if existing.Active && len(existing.Adapters) > 0 {
		return &existing, nil
	}

	adapters, err := m.source.Active(ctx)
	if err != nil {
		return nil, fmt.Errorf("etkin ağ bağdaştırıcıları listelenemedi: %w", err)
	}
	if len(adapters) == 0 {
		return nil, fmt.Errorf("etkin bir ağ bağdaştırıcısı bulunamadı; internet bağlantınızı kontrol edin")
	}
	for _, ad := range adapters {
		if err := validateNewSnapshot(ad, servers); err != nil {
			return nil, err
		}
	}
	now := m.now().UTC()
	next := State{
		Version:        StateVersion,
		Active:         true,
		AppliedAt:      &now,
		AppliedServers: append([]string(nil), servers...),
		Adapters:       cloneAdapters(adapters),
	}
	if err := m.saveState(next); err != nil {
		return nil, fmt.Errorf("ağ durumu kaydedilemedi: %w", err)
	}

	for i, ad := range adapters {
		if err := m.setAdapterDNS(ctx, ad.Name, servers); err != nil {
			m.logger.Printf("DNS uygulanamadı (%s): %v; geri alma başlatılıyor", ad.Name, err)
			touched := cloneAdapters(adapters[:i+1])
			// Rollback must not inherit an expired apply deadline.
			rollbackCtx, rollbackCancel := operationContext(context.Background())
			remaining, rollbackErr := m.rollback(rollbackCtx, touched)
			rollbackCancel()
			m.persistAfterFailedApply(remaining, servers, &now)
			m.flushDNSCache(context.Background())
			if rollbackErr != nil {
				return nil, fmt.Errorf("%q için DNS uygulanamadı (%v); geri alma tamamlanamadı: %w", ad.Name, err, rollbackErr)
			}
			return nil, fmt.Errorf("%q için DNS uygulanamadı; değişiklikler geri alındı: %w", ad.Name, err)
		}
	}
	m.flushDNSCache(ctx)
	m.logger.Printf("Sistem DNS'i şu adreslere yönlendirildi: %s (bağdaştırıcılar: %s)", strings.Join(servers, ", "), adapterNames(adapters))
	return &next, nil
}

// EnsureApplied reconciles the active adapter set with the persisted takeover
// while that takeover is already active. It adds snapshots for newly active
// adapters, preserves every original snapshot, and reapplies DNS when an
// adapter was reset by a reconnect, sleep/resume or external change. It returns
// true when it captured a new adapter or issued a DNS update.
func (m *Manager) EnsureApplied(ctx context.Context, dnsServers []string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	servers, err := NormalizeDNSServers(dnsServers)
	if err != nil {
		return false, err
	}
	state, err := m.loadState()
	if err != nil {
		return false, fmt.Errorf("mevcut ağ durumu okunamadı: %w", err)
	}
	if !state.Active || len(state.Adapters) == 0 {
		if _, err := m.applyLocked(ctx, servers); err != nil {
			return false, err
		}
		return true, nil
	}
	ctx, cancel := operationContext(ctx)
	defer cancel()
	active, err := m.source.Active(ctx)
	if err != nil {
		return false, fmt.Errorf("etkin ağ bağdaştırıcıları listelenemedi: %w", err)
	}
	if len(active) == 0 {
		return false, nil
	}

	type target struct {
		snapshot Adapter
		name     string
	}
	before := state.Clone()
	next := state.Clone()
	next.AppliedServers = append([]string(nil), servers...)
	var newSnapshots []Adapter
	var targets []target
	for _, ad := range active {
		if idx, ok := findSnapshotForActive(ad, before.Adapters); ok {
			if !adapterUsesServers(ad, servers) {
				targets = append(targets, target{snapshot: before.Adapters[idx].Clone(), name: ad.Name})
			}
			continue
		}
		if err := validateNewSnapshot(ad, servers); err != nil {
			return false, err
		}
		snapshot := ad.Clone()
		newSnapshots = append(newSnapshots, snapshot)
		next.Adapters = append(next.Adapters, snapshot)
		targets = append(targets, target{snapshot: snapshot, name: ad.Name})
	}
	stateChanged := len(newSnapshots) > 0 || !sameStringList(before.AppliedServers, servers)
	if stateChanged {
		// Persist new original snapshots before the first network mutation.
		if err := m.saveState(next); err != nil {
			return false, fmt.Errorf("ağ durumu kaydedilemedi: %w", err)
		}
	}
	if len(targets) == 0 {
		return stateChanged, nil
	}

	for i, tgt := range targets {
		if err := m.setAdapterDNS(ctx, tgt.name, servers); err != nil {
			m.logger.Printf("DNS yeniden uygulanamadı (%s): %v; geri alma başlatılıyor", tgt.name, err)
			touched := make([]Adapter, 0, i+1)
			for _, done := range targets[:i+1] {
				touched = append(touched, done.snapshot.Clone())
			}
			rollbackCtx, rollbackCancel := operationContext(context.Background())
			remaining, rollbackErr := m.rollback(rollbackCtx, touched)
			rollbackCancel()
			if persistErr := m.persistAfterReconcileFailure(before, remaining); persistErr != nil {
				m.logger.Printf("Uzlaştırma sonrası durum dosyası güncellenemedi: %v", persistErr)
			}
			m.flushDNSCache(context.Background())
			if rollbackErr != nil {
				return false, fmt.Errorf("%q için DNS yeniden uygulanamadı (%v); geri alma tamamlanamadı: %w", tgt.name, err, rollbackErr)
			}
			return false, fmt.Errorf("%q için DNS yeniden uygulanamadı; değişiklikler geri alındı: %w", tgt.name, err)
		}
	}
	m.flushDNSCache(ctx)
	if len(newSnapshots) > 0 {
		names := make([]string, 0, len(newSnapshots))
		for _, ad := range newSnapshots {
			names = append(names, ad.Name)
		}
		m.logger.Printf("Yeni etkin bağdaştırıcılar sisteme eklendi: %s", strings.Join(names, ", "))
	}
	if !stateChanged {
		m.logger.Printf("Sistem DNS ayarları etkin bağdaştırıcılara yeniden uygulandı")
	}
	return true, nil
}

func (m *Manager) persistAfterReconcileFailure(before State, remaining []Adapter) error {
	persist := before.Clone()
	for _, snapshot := range remaining {
		if !snapshotInList(persist.Adapters, snapshot) {
			persist.Adapters = append(persist.Adapters, snapshot.Clone())
		}
	}
	return m.saveState(persist)
}

func (m *Manager) persistAfterFailedApply(remaining []Adapter, servers []string, appliedAt *time.Time) {
	now := m.now().UTC()
	var next State
	if len(remaining) > 0 {
		next = State{Version: StateVersion, Active: true, AppliedAt: appliedAt, AppliedServers: append([]string(nil), servers...), Adapters: remaining}
	} else {
		next = State{Version: StateVersion, Active: false, RestoredAt: &now}
	}
	if err := m.saveState(next); err != nil {
		m.logger.Printf("Geri alma sonrası durum dosyası güncellenemedi: %v", err)
	}
}

func (m *Manager) rollback(ctx context.Context, snapshots []Adapter) ([]Adapter, error) {
	all, err := m.source.All(ctx)
	if err != nil {
		return cloneAdapters(snapshots), fmt.Errorf("geri alma için bağdaştırıcılar listelenemedi: %w", err)
	}
	var remaining []Adapter
	var errs []error
	for _, snapshot := range snapshots {
		target, ok := matchAdapter(snapshot, all)
		if !ok {
			// The adapter vanished while applying; nothing can be restored now.
			continue
		}
		if restoreErr := m.restoreAdapterDNS(ctx, snapshot, target); restoreErr != nil {
			remaining = append(remaining, snapshot)
			errs = append(errs, fmt.Errorf("%s: %w", target.Name, restoreErr))
		}
	}
	return remaining, errors.Join(errs...)
}

// Restore rolls back every adapter recorded in an active state file. Adapters
// that no longer exist are skipped and dropped. If a restore command fails the
// failed adapters remain in the state file so a later attempt can retry them.
func (m *Manager) Restore(ctx context.Context) (RestoreReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ctx, cancel := operationContext(ctx)
	defer cancel()
	return m.restoreLocked(ctx)
}

// Recover restores an active state left behind by a previous process. The
// returned boolean reports whether an active takeover was found.
func (m *Manager) Recover(ctx context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.loadState()
	if err != nil {
		return false, fmt.Errorf("ağ durumu dosyası okunamadı: %w", err)
	}
	if !state.Active {
		return false, nil
	}
	ctx, cancel := operationContext(ctx)
	defer cancel()
	_, err = m.restoreLocked(ctx)
	return true, err
}

func (m *Manager) restoreLocked(ctx context.Context) (RestoreReport, error) {
	report := RestoreReport{Restored: []string{}}
	state, err := m.loadState()
	if err != nil {
		return report, fmt.Errorf("ağ durumu dosyası okunamadı: %w", err)
	}
	if !state.Active {
		return report, nil
	}
	now := m.now().UTC()
	if len(state.Adapters) == 0 {
		// Corrupt/partial active state without snapshots: close it cleanly
		// instead of leaving Recover() stuck thinking a takeover is pending.
		if saveErr := m.saveState(State{Version: StateVersion, Active: false, RestoredAt: &now}); saveErr != nil {
			return report, fmt.Errorf("durum dosyası güncellenemedi: %w", saveErr)
		}
		return report, nil
	}
	all, err := m.source.All(ctx)
	if err != nil {
		return report, fmt.Errorf("bağdaştırıcılar listelenemedi: %w", err)
	}
	var remaining []Adapter
	var errs []error
	for _, snapshot := range state.Adapters {
		target, ok := matchAdapter(snapshot, all)
		if !ok {
			report.Skipped = append(report.Skipped, snapshot.Name)
			continue
		}
		if err := m.restoreAdapterDNS(ctx, snapshot, target); err != nil {
			remaining = append(remaining, snapshot)
			errs = append(errs, fmt.Errorf("%s: %w", target.Name, err))
			continue
		}
		report.Restored = append(report.Restored, target.Name)
	}
	var next State
	if len(remaining) > 0 {
		errs = append(errs, fmt.Errorf("%d bağdaştırıcı geri yüklenemedi ve durum dosyasında bekletiliyor", len(remaining)))
		next = state.Clone()
		next.Version = StateVersion
		next.Active = true
		next.Adapters = remaining
	} else {
		next = State{Version: StateVersion, Active: false, RestoredAt: &now}
	}
	if saveErr := m.saveState(next); saveErr != nil {
		errs = append(errs, fmt.Errorf("durum dosyası güncellenemedi: %w", saveErr))
	}
	m.flushDNSCache(ctx)
	if len(errs) > 0 {
		return report, errors.Join(errs...)
	}
	if len(report.Restored) > 0 {
		m.logger.Printf("Sistem DNS ayarları geri yüklendi: %s", strings.Join(report.Restored, ", "))
	}
	return report, nil
}

// NormalizeDNSServers validates a list of IPv4 DNS servers.
func NormalizeDNSServers(servers []string) ([]string, error) {
	out := make([]string, 0, len(servers))
	seen := make(map[string]bool)
	for _, raw := range servers {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		ip := net.ParseIP(raw)
		if ip == nil || ip.To4() == nil {
			return nil, fmt.Errorf("geçersiz IPv4 DNS adresi: %q", raw)
		}
		norm := ip.To4().String()
		if seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("en az bir DNS sunucusu gerekli")
	}
	return out, nil
}

func staticServersFromSnapshot(snapshot Adapter) []string {
	out := make([]string, 0, len(snapshot.OriginalServers))
	seen := make(map[string]bool)
	for _, raw := range snapshot.OriginalServers {
		ip := net.ParseIP(strings.TrimSpace(raw))
		if ip == nil || ip.To4() == nil {
			continue
		}
		norm := ip.To4().String()
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out
}

func (m *Manager) setAdapterDNS(ctx context.Context, interfaceName string, servers []string) error {
	if len(servers) == 0 {
		return fmt.Errorf("DNS sunucusu yok")
	}
	if _, err := m.runner.Run(ctx, "netsh", "interface", "ipv4", "set", "dnsservers", interfaceName, "static", servers[0], "primary", "validate=no"); err != nil {
		return err
	}
	for i, server := range servers[1:] {
		if _, err := m.runner.Run(ctx, "netsh", "interface", "ipv4", "add", "dnsservers", interfaceName, server, fmt.Sprintf("index=%d", i+2), "validate=no"); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) resetAdapterDNS(ctx context.Context, interfaceName string) error {
	_, err := m.runner.Run(ctx, "netsh", "interface", "ipv4", "set", "dnsservers", interfaceName, "source=dhcp")
	return err
}

func (m *Manager) restoreAdapterDNS(ctx context.Context, snapshot Adapter, target Adapter) error {
	if snapshot.WasAutomatic {
		return m.resetAdapterDNS(ctx, target.Name)
	}
	servers := staticServersFromSnapshot(snapshot)
	if len(servers) == 0 {
		// A static configuration with no parseable address is equivalent to
		// automatic DNS from the user's point of view.
		return m.resetAdapterDNS(ctx, target.Name)
	}
	return m.setAdapterDNS(ctx, target.Name, servers)
}

func (m *Manager) flushDNSCache(ctx context.Context) {
	flushCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := m.runner.Run(flushCtx, "ipconfig", "/flushdns"); err != nil {
		m.logger.Printf("DNS önbelleği temizlenemedi: %v", err)
	}
}

func (m *Manager) loadState() (State, error) {
	data, err := os.ReadFile(m.statePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return State{Version: StateVersion}, nil
		}
		return State{}, err
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return State{}, fmt.Errorf("durum dosyası bozuk (%s): %w", m.statePath, err)
	}
	if state.Version == 0 {
		state.Version = StateVersion
	}
	return state, nil
}

func (m *Manager) saveState(state State) error {
	state.Version = StateVersion
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(m.statePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".kalyxdns-state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, m.statePath); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func matchAdapter(snapshot Adapter, all []Adapter) (Adapter, bool) {
	snapshotGUID := normalizedGUID(snapshot.InterfaceGuid)
	if snapshotGUID != "" {
		// A GUID identifies one physical/logical interface. If it is gone, a
		// newly created adapter with the same friendly name must not receive the
		// old snapshot's DNS settings.
		for _, candidate := range all {
			if normalizedGUID(candidate.InterfaceGuid) == snapshotGUID {
				return candidate, true
			}
		}
		return Adapter{}, false
	}
	for _, candidate := range all {
		if sameAdapterName(snapshot.Name, candidate.Name) {
			return candidate, true
		}
	}
	return Adapter{}, false
}

func findSnapshotForActive(active Adapter, snapshots []Adapter) (int, bool) {
	activeGUID := normalizedGUID(active.InterfaceGuid)
	if activeGUID != "" {
		for i, snapshot := range snapshots {
			if normalizedGUID(snapshot.InterfaceGuid) == activeGUID {
				return i, true
			}
		}
	}
	for i, snapshot := range snapshots {
		if normalizedGUID(snapshot.InterfaceGuid) != "" {
			continue
		}
		if sameAdapterName(snapshot.Name, active.Name) {
			return i, true
		}
	}
	return 0, false
}

func snapshotInList(snapshots []Adapter, wanted Adapter) bool {
	wantedGUID := normalizedGUID(wanted.InterfaceGuid)
	for _, snapshot := range snapshots {
		if wantedGUID != "" {
			if normalizedGUID(snapshot.InterfaceGuid) == wantedGUID {
				return true
			}
			continue
		}
		if normalizedGUID(snapshot.InterfaceGuid) == "" && sameAdapterName(snapshot.Name, wanted.Name) {
			return true
		}
	}
	return false
}

func normalizedGUID(value string) string {
	return strings.ToUpper(strings.Trim(strings.TrimSpace(value), "{}"))
}

func sameAdapterName(a, b string) bool {
	a = strings.ToLower(strings.TrimSpace(a))
	b = strings.ToLower(strings.TrimSpace(b))
	return a != "" && a == b
}

func validateNewSnapshot(adapter Adapter, target []string) error {
	name := strings.TrimSpace(adapter.Name)
	if name == "" {
		return fmt.Errorf("etkin bağdaştırıcının adı okunamadı; DNS ayarları değiştirilmedi")
	}
	if normalizedGUID(adapter.InterfaceGuid) == "" {
		return fmt.Errorf("%q bağdaştırıcısı güvenilir biçimde tanımlanamadı (arayüz GUID'i yok); DNS ayarları değiştirilmedi", name)
	}
	if adapter.WasAutomatic {
		return nil
	}
	current := staticServersFromSnapshot(adapter)
	if len(current) == 0 {
		return fmt.Errorf("%q bağdaştırıcısının mevcut DNS ayarları okunamadı; özgün ayarlar güvenle yedeklenemediği için değişiklik yapılmadı", name)
	}
	if sameStringList(current, target) {
		return fmt.Errorf("%q bağdaştırıcısı zaten %s DNS'ini kullanıyor; özgün DNS ayarları bilinmiyor, önce Windows ağ ayarlarından özgün değere dönün", name, strings.Join(target, ", "))
	}
	return nil
}

func adapterUsesServers(adapter Adapter, servers []string) bool {
	if adapter.WasAutomatic {
		return false
	}
	return sameStringList(staticServersFromSnapshot(adapter), servers)
}

func sameStringList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func cloneAdapters(in []Adapter) []Adapter {
	out := make([]Adapter, len(in))
	for i, a := range in {
		out[i] = a.Clone()
	}
	return out
}

func adapterNames(adapters []Adapter) string {
	names := make([]string, 0, len(adapters))
	for _, a := range adapters {
		names = append(names, a.Name)
	}
	return strings.Join(names, ", ")
}
