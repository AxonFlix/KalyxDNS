package winnet

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeSource struct {
	mu        sync.Mutex
	active    []Adapter
	all       []Adapter
	activeErr error
	allErr    error
}

func (f *fakeSource) Active(context.Context) ([]Adapter, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.activeErr != nil {
		return nil, f.activeErr
	}
	return cloneAdapters(f.active), nil
}

func (f *fakeSource) All(context.Context) ([]Adapter, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.allErr != nil {
		return nil, f.allErr
	}
	return cloneAdapters(f.all), nil
}

type recordedCommand struct {
	name string
	args []string
}

type fakeRunner struct {
	mu   sync.Mutex
	cmds []recordedCommand
	fail func(name string, args []string) error
}

func (r *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	copied := append([]string(nil), args...)
	r.mu.Lock()
	r.cmds = append(r.cmds, recordedCommand{name: name, args: copied})
	fail := r.fail
	r.mu.Unlock()
	if fail != nil {
		if err := fail(name, copied); err != nil {
			return []byte("command failed"), err
		}
	}
	return []byte("Ok."), nil
}

func (r *fakeRunner) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.cmds)
}

func (r *fakeRunner) commands() []recordedCommand {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]recordedCommand, len(r.cmds))
	copy(out, r.cmds)
	return out
}

func (r *fakeRunner) has(name string, args ...string) bool {
	for _, c := range r.commands() {
		if c.name == name && reflect.DeepEqual(c.args, args) {
			return true
		}
	}
	return false
}

func (r *fakeRunner) dump() string {
	var b strings.Builder
	for _, c := range r.commands() {
		b.WriteString(c.name)
		for _, a := range c.args {
			b.WriteString(" [")
			b.WriteString(a)
			b.WriteString("]")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func hasArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func testAdapters() (automatic, static Adapter) {
	automatic = Adapter{
		Name:            "Ethernet 2",
		InterfaceIndex:  15,
		InterfaceGuid:   "{11111111-1111-4111-8111-111111111111}",
		Description:     "USB NIC",
		WasAutomatic:    true,
		OriginalServers: []string{"192.0.2.23"},
		IPv4Addresses:   []string{"192.0.2.84"},
		RouteMetric:     75,
	}
	static = Adapter{
		Name:            "Wi-Fi",
		InterfaceIndex:  5,
		InterfaceGuid:   "{22222222-2222-4222-8222-222222222222}",
		Description:     "Wireless NIC",
		WasAutomatic:    false,
		OriginalServers: []string{"1.1.1.1", "8.8.8.8"},
		IPv4Addresses:   []string{"198.51.100.100"},
		RouteMetric:     35,
	}
	return automatic, static
}

func newTestManager(t *testing.T, active, all []Adapter, runner *fakeRunner) (*Manager, string) {
	t.Helper()
	statePath := filepath.Join(t.TempDir(), "kalyxdns.state.json")
	source := &fakeSource{active: active, all: all}
	mgr := NewManagerWithSource(statePath, source, runner, log.New(io.Discard, "", 0))
	return mgr, statePath
}

func readStateFile(t *testing.T, path string) State {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read state file: %v", err)
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("parse state file: %v", err)
	}
	return state
}

func TestMatchAdapterRequiresMatchingGUID(t *testing.T) {
	_, static := testAdapters()
	sameNameDifferentGUID := static
	sameNameDifferentGUID.InterfaceGuid = "{99999999-9999-4999-8999-999999999999}"
	if _, ok := matchAdapter(static, []Adapter{sameNameDifferentGUID}); ok {
		t.Fatal("a GUID snapshot matched an adapter with the same name but a different GUID")
	}
	renamed := static
	renamed.Name = "Yeni Ad"
	if _, ok := matchAdapter(static, []Adapter{renamed}); !ok {
		t.Error("a GUID snapshot did not match the same adapter after a name change")
	}
	noGUID := static
	noGUID.InterfaceGuid = ""
	if _, ok := matchAdapter(noGUID, []Adapter{sameNameDifferentGUID}); !ok {
		t.Error("a no-GUID snapshot should retain its name fallback")
	}
}

func TestApplyRefusesLoopbackAsOriginalDNS(t *testing.T) {
	_, static := testAdapters()
	static.OriginalServers = []string{"127.0.0.1"}
	runner := &fakeRunner{}
	mgr, statePath := newTestManager(t, []Adapter{static}, []Adapter{static}, runner)
	if _, err := mgr.Apply(context.Background(), []string{"127.0.0.1"}); err == nil {
		t.Fatal("Apply() accepted 127.0.0.1 as the original DNS snapshot")
	}
	if runner.count() != 0 {
		t.Errorf("refused apply still executed %d command(s):\n%s", runner.count(), runner.dump())
	}
	if _, err := os.Stat(statePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("refused apply created a state file: %v", err)
	}
}

func TestApplyRefusesUnverifiedSnapshots(t *testing.T) {
	_, static := testAdapters()
	noGUID := static
	noGUID.InterfaceGuid = ""
	noServers := static
	noServers.OriginalServers = nil
	for name, adapter := range map[string]Adapter{"no-guid": noGUID, "empty-static": noServers} {
		t.Run(name, func(t *testing.T) {
			runner := &fakeRunner{}
			mgr, _ := newTestManager(t, []Adapter{adapter}, []Adapter{adapter}, runner)
			if _, err := mgr.Apply(context.Background(), []string{"127.0.0.1"}); err == nil {
				t.Fatal("Apply() accepted an adapter without a reversible snapshot")
			}
			if runner.count() != 0 {
				t.Errorf("unsafe apply executed %d command(s):\n%s", runner.count(), runner.dump())
			}
		})
	}
}

type rollbackContextRunner struct {
	mu             sync.Mutex
	calls          int
	rollbackCancel bool
}

func (r *rollbackContextRunner) Run(ctx context.Context, _ string, _ ...string) ([]byte, error) {
	r.mu.Lock()
	r.calls++
	call := r.calls
	r.mu.Unlock()
	if call == 1 {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if ctx.Err() != nil {
		r.mu.Lock()
		r.rollbackCancel = true
		r.mu.Unlock()
		return nil, ctx.Err()
	}
	return []byte("Ok."), nil
}

func TestApplyRollbackUsesFreshContext(t *testing.T) {
	auto, static := testAdapters()
	runner := &rollbackContextRunner{}
	source := &fakeSource{active: []Adapter{auto, static}, all: []Adapter{auto, static}}
	statePath := filepath.Join(t.TempDir(), "kalyxdns.state.json")
	mgr := NewManagerWithSource(statePath, source, runner, log.New(io.Discard, "", 0))
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if _, err := mgr.Apply(ctx, []string{"127.0.0.1"}); err == nil {
		t.Fatal("Apply() succeeded despite its apply context expiring")
	}
	runner.mu.Lock()
	calls := runner.calls
	canceledRollback := runner.rollbackCancel
	runner.mu.Unlock()
	if calls < 2 {
		t.Fatalf("rollback did not run after the apply deadline; calls = %d", calls)
	}
	if canceledRollback {
		t.Error("rollback inherited the expired apply deadline")
	}
}

func TestEnsureAppliedReconcilesNewAdaptersAndDrift(t *testing.T) {
	auto, static := testAdapters()
	source := &fakeSource{active: []Adapter{auto, static}, all: []Adapter{auto, static}}
	runner := &fakeRunner{}
	statePath := filepath.Join(t.TempDir(), "kalyxdns.state.json")
	mgr := NewManagerWithSource(statePath, source, runner, log.New(io.Discard, "", 0))
	ctx := context.Background()
	if _, err := mgr.Apply(ctx, []string{"127.0.0.1"}); err != nil {
		t.Fatalf("initial Apply() error = %v", err)
	}
	applied := func(ad Adapter) Adapter {
		ad.WasAutomatic = false
		ad.OriginalServers = []string{"127.0.0.1"}
		return ad
	}
	newAdapter := Adapter{
		Name:            "VPN",
		InterfaceIndex:  23,
		InterfaceGuid:   "{33333333-3333-4333-8333-333333333333}",
		Description:     "VPN adapter",
		WasAutomatic:    true,
		OriginalServers: []string{"192.0.2.53"},
	}
	source.mu.Lock()
	source.active = []Adapter{applied(auto), applied(static), newAdapter}
	source.all = cloneAdapters(source.active)
	source.mu.Unlock()
	changed, err := mgr.EnsureApplied(ctx, []string{"127.0.0.1"})
	if err != nil {
		t.Fatalf("EnsureApplied() error = %v\n%s", err, runner.dump())
	}
	if !changed {
		t.Fatal("EnsureApplied() did not report the new adapter")
	}
	state := readStateFile(t, statePath)
	if len(state.Adapters) != 3 {
		t.Fatalf("state adapters = %d, want 3", len(state.Adapters))
	}
	if !state.Active || !state.Adapters[0].WasAutomatic || !reflect.DeepEqual(state.Adapters[0].OriginalServers, auto.OriginalServers) {
		t.Errorf("existing original snapshot was not preserved: %+v", state.Adapters[0])
	}
	if !reflect.DeepEqual(state.Adapters[2].OriginalServers, newAdapter.OriginalServers) {
		t.Errorf("new adapter snapshot = %+v", state.Adapters[2])
	}
	drifted := static
	drifted.WasAutomatic = true
	drifted.OriginalServers = []string{"192.0.2.23"}
	source.mu.Lock()
	source.active = []Adapter{applied(auto), drifted, newAdapter}
	source.all = cloneAdapters(source.active)
	source.mu.Unlock()
	changed, err = mgr.EnsureApplied(ctx, []string{"127.0.0.1"})
	if err != nil {
		t.Fatalf("EnsureApplied() after drift error = %v\n%s", err, runner.dump())
	}
	if !changed {
		t.Fatal("EnsureApplied() did not repair the reset adapter")
	}
	after := readStateFile(t, statePath)
	if len(after.Adapters) != 3 || !reflect.DeepEqual(after.Adapters[1].OriginalServers, static.OriginalServers) {
		t.Errorf("drift repair overwrote original snapshots: %+v", after.Adapters)
	}
	if !runner.has("netsh", "interface", "ipv4", "set", "dnsservers", "Wi-Fi", "static", "127.0.0.1", "primary", "validate=no") {
		t.Errorf("drift repair did not reapply DNS to Wi-Fi:\n%s", runner.dump())
	}
}

func TestApplyPersistsAndRestoreRollsBack(t *testing.T) {
	auto, static := testAdapters()
	runner := &fakeRunner{}
	mgr, statePath := newTestManager(t, []Adapter{auto, static}, []Adapter{auto, static}, runner)
	ctx := context.Background()

	state, err := mgr.Apply(ctx, []string{"127.0.0.1"})
	if err != nil {
		t.Fatalf("Apply() error = %v\n%s", err, runner.dump())
	}
	if !state.Active || len(state.Adapters) != 2 || !reflect.DeepEqual(state.AppliedServers, []string{"127.0.0.1"}) {
		t.Fatalf("Apply() state = %+v", state)
	}
	if state.AppliedAt == nil || state.AppliedAt.IsZero() {
		t.Errorf("AppliedAt not set")
	}
	if len(state.Adapters) != 2 || state.Adapters[0].Name != auto.Name || state.Adapters[1].Name != static.Name {
		t.Errorf("snapshots = %+v", state.Adapters)
	}
	setArgs := func(name string) []string {
		return []string{"interface", "ipv4", "set", "dnsservers", name, "static", "127.0.0.1", "primary", "validate=no"}
	}
	if !runner.has("netsh", setArgs(auto.Name)...) {
		t.Errorf("missing apply command for %s\n%s", auto.Name, runner.dump())
	}
	if !runner.has("netsh", setArgs(static.Name)...) {
		t.Errorf("missing apply command for %s\n%s", static.Name, runner.dump())
	}
	if !runner.has("ipconfig", "/flushdns") {
		t.Errorf("missing DNS cache flush\n%s", runner.dump())
	}

	onDisk := readStateFile(t, statePath)
	if !onDisk.Active || len(onDisk.Adapters) != 2 {
		t.Fatalf("state file after Apply = %+v", onDisk)
	}
	// The persisted state is written before the first netsh command.
	commands := runner.commands()
	if len(commands) < 3 || commands[len(commands)-1].name != "ipconfig" {
		t.Errorf("unexpected command order:\n%s", runner.dump())
	}

	// Apply is idempotent while a takeover is active and must not overwrite
	// the original snapshot.
	before := runner.count()
	again, err := mgr.Apply(ctx, []string{"127.0.0.1"})
	if err != nil {
		t.Fatalf("second Apply() error = %v", err)
	}
	if !again.Active || len(again.Adapters) != 2 {
		t.Errorf("second Apply() = %+v", again)
	}
	if runner.count() != before {
		t.Errorf("second Apply() ran extra commands:\n%s", runner.dump())
	}

	report, err := mgr.Restore(ctx)
	if err != nil {
		t.Fatalf("Restore() error = %v\n%s", err, runner.dump())
	}
	if !reflect.DeepEqual(report.Restored, []string{auto.Name, static.Name}) {
		t.Errorf("Restore() report = %+v", report)
	}
	if len(report.Skipped) != 0 {
		t.Errorf("unexpected skipped adapters: %v", report.Skipped)
	}
	if !runner.has("netsh", "interface", "ipv4", "set", "dnsservers", auto.Name, "source=dhcp") {
		t.Errorf("missing DHCP restore for automatic adapter\n%s", runner.dump())
	}
	if !runner.has("netsh", "interface", "ipv4", "set", "dnsservers", static.Name, "static", "1.1.1.1", "primary", "validate=no") {
		t.Errorf("missing static restore for first original server\n%s", runner.dump())
	}
	if !runner.has("netsh", "interface", "ipv4", "add", "dnsservers", static.Name, "8.8.8.8", "index=2", "validate=no") {
		t.Errorf("missing static restore for second original server\n%s", runner.dump())
	}
	final := readStateFile(t, statePath)
	if final.Active || final.RestoredAt == nil || len(final.Adapters) != 0 {
		t.Errorf("state after Restore = %+v", final)
	}
	status, err := mgr.Status()
	if err != nil || status.Active {
		t.Errorf("Status() after Restore = %+v, %v", status, err)
	}
}

func TestApplyRejectsInvalidServersAndNoAdapters(t *testing.T) {
	auto, static := testAdapters()
	runner := &fakeRunner{}
	mgr, statePath := newTestManager(t, []Adapter{auto}, []Adapter{auto, static}, runner)
	if _, err := mgr.Apply(context.Background(), nil); err == nil {
		t.Error("Apply(nil servers) succeeded")
	}
	if _, err := mgr.Apply(context.Background(), []string{"dns.example.com"}); err == nil {
		t.Error("Apply(non-IP server) succeeded")
	}
	if _, err := mgr.Apply(context.Background(), []string{"2001:db8::1"}); err == nil {
		t.Error("Apply(IPv6 server) succeeded")
	}
	if runner.count() != 0 {
		t.Errorf("commands ran for invalid input:\n%s", runner.dump())
	}
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Errorf("state file created for invalid input")
	}

	emptyMgr, _ := newTestManager(t, nil, nil, runner)
	if _, err := emptyMgr.Apply(context.Background(), []string{"127.0.0.1"}); err == nil {
		t.Error("Apply() with no active adapters succeeded")
	}
}

func TestApplyRollbackSuccess(t *testing.T) {
	auto, static := testAdapters()
	runner := &fakeRunner{}
	runner.fail = func(name string, args []string) error {
		// Fail only the apply command for the static adapter (server 127.0.0.1);
		// rollback commands use its original DNS servers and must succeed.
		if name == "netsh" && hasArg(args, static.Name) && hasArg(args, "127.0.0.1") {
			return errors.New("erişim reddedildi")
		}
		return nil
	}
	mgr, statePath := newTestManager(t, []Adapter{auto, static}, []Adapter{auto, static}, runner)
	_, err := mgr.Apply(context.Background(), []string{"127.0.0.1"})
	if err == nil {
		t.Fatal("Apply() succeeded despite a failing adapter")
	}
	if !strings.Contains(err.Error(), static.Name) || !strings.Contains(err.Error(), "geri alındı") {
		t.Errorf("error = %v, want rollback message", err)
	}
	// auto was already configured, so rollback must reset it to DHCP.
	if !runner.has("netsh", "interface", "ipv4", "set", "dnsservers", auto.Name, "source=dhcp") {
		t.Errorf("rollback did not restore automatic adapter\n%s", runner.dump())
	}
	final := readStateFile(t, statePath)
	if final.Active || len(final.Adapters) != 0 || final.RestoredAt == nil {
		t.Errorf("state after successful rollback = %+v", final)
	}
}

func TestApplyRollbackFailureKeepsPendingAdapter(t *testing.T) {
	auto, static := testAdapters()
	runner := &fakeRunner{}
	runner.fail = func(name string, args []string) error {
		if name == "netsh" && hasArg(args, static.Name) {
			return errors.New("erişim reddedildi")
		}
		return nil
	}
	mgr, statePath := newTestManager(t, []Adapter{auto, static}, []Adapter{auto, static}, runner)
	_, err := mgr.Apply(context.Background(), []string{"127.0.0.1"})
	if err == nil {
		t.Fatal("Apply() succeeded despite persistent failure")
	}
	if !strings.Contains(err.Error(), "geri alma tamamlanamadı") {
		t.Errorf("error = %v, want rollback failure message", err)
	}
	pending := readStateFile(t, statePath)
	if !pending.Active || len(pending.Adapters) != 1 || pending.Adapters[0].Name != static.Name {
		t.Fatalf("pending state = %+v, want only failed static adapter", pending)
	}
	if !runner.has("netsh", "interface", "ipv4", "set", "dnsservers", auto.Name, "source=dhcp") {
		t.Errorf("successful adapter was not rolled back\n%s", runner.dump())
	}
}

func TestRestoreKeepsFailedAdapterAndRetries(t *testing.T) {
	auto, static := testAdapters()
	runner := &fakeRunner{}
	mgr, statePath := newTestManager(t, []Adapter{auto, static}, []Adapter{auto, static}, runner)
	if _, err := mgr.Apply(context.Background(), []string{"127.0.0.1"}); err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	runner.mu.Lock()
	runner.fail = func(name string, args []string) error {
		if name == "netsh" && hasArg(args, static.Name) {
			return errors.New("geçici hata")
		}
		return nil
	}
	runner.mu.Unlock()
	report, err := mgr.Restore(context.Background())
	if err == nil {
		t.Fatal("Restore() succeeded despite a failing adapter")
	}
	if !reflect.DeepEqual(report.Restored, []string{auto.Name}) {
		t.Errorf("first restore report = %+v", report)
	}
	pending := readStateFile(t, statePath)
	if !pending.Active || len(pending.Adapters) != 1 || pending.Adapters[0].Name != static.Name {
		t.Fatalf("pending state after partial restore = %+v", pending)
	}

	runner.mu.Lock()
	runner.fail = nil
	runner.mu.Unlock()
	report, err = mgr.Restore(context.Background())
	if err != nil {
		t.Fatalf("second Restore() error = %v", err)
	}
	if !reflect.DeepEqual(report.Restored, []string{static.Name}) {
		t.Errorf("second restore report = %+v", report)
	}
	final := readStateFile(t, statePath)
	if final.Active || len(final.Adapters) != 0 {
		t.Errorf("final state = %+v", final)
	}
}

func TestRecoverAndSkippedAdapters(t *testing.T) {
	auto, static := testAdapters()
	runner := &fakeRunner{}
	mgr, statePath := newTestManager(t, []Adapter{auto, static}, []Adapter{auto, static}, runner)
	if _, err := mgr.Apply(context.Background(), []string{"127.0.0.1"}); err != nil {
		t.Fatalf("Apply() error = %v", err)
	}

	// A new process opens the same state file. One adapter has disappeared and
	// must be skipped; the remaining adapter must be restored.
	missing := Adapter{Name: "Old USB NIC", InterfaceGuid: "{00000000-0000-0000-0000-000000000000}", WasAutomatic: true}
	runner2 := &fakeRunner{}
	source2 := &fakeSource{all: []Adapter{auto}}
	mgr2 := NewManagerWithSource(statePath, source2, runner2, log.New(io.Discard, "", 0))
	recovered, err := mgr2.Recover(context.Background())
	if err != nil {
		t.Fatalf("Recover() error = %v", err)
	}
	if !recovered {
		t.Fatal("Recover() = false, want true")
	}
	report, err := mgr2.Restore(context.Background())
	if err != nil {
		t.Fatalf("second Restore() on already inactive state error = %v", err)
	}
	if len(report.Restored) != 0 {
		t.Errorf("inactive state restored adapters: %+v", report)
	}
	verified, err := mgr2.Status()
	if err != nil || verified.Active {
		t.Errorf("state after Recover = %+v, %v", verified, err)
	}
	recovered, err = mgr2.Recover(context.Background())
	if err != nil || recovered {
		t.Errorf("second Recover() = %v, %v; want false, nil", recovered, err)
	}

	// Missing adapter handling in a direct restore.
	if err := os.WriteFile(statePath, mustJSON(t, State{Version: StateVersion, Active: true, Adapters: []Adapter{auto, missing}}), 0o644); err != nil {
		t.Fatal(err)
	}
	runner3 := &fakeRunner{}
	mgr3 := NewManagerWithSource(statePath, source2, runner3, log.New(io.Discard, "", 0))
	report, err = mgr3.Restore(context.Background())
	if err != nil {
		t.Fatalf("Restore() with missing adapter error = %v", err)
	}
	if !reflect.DeepEqual(report.Restored, []string{auto.Name}) || !reflect.DeepEqual(report.Skipped, []string{missing.Name}) {
		t.Errorf("report = %+v, want restored auto and skipped missing", report)
	}
	if verified, _ := mgr3.Status(); verified.Active {
		t.Errorf("state still active after skipping missing adapter")
	}
}

func TestRestoreHandlesEmptyActiveState(t *testing.T) {
	runner := &fakeRunner{}
	statePath := filepath.Join(t.TempDir(), "kalyxdns.state.json")
	if err := os.WriteFile(statePath, mustJSON(t, State{Version: StateVersion, Active: true}), 0o644); err != nil {
		t.Fatal(err)
	}
	mgr := NewManagerWithSource(statePath, &fakeSource{}, runner, log.New(io.Discard, "", 0))
	report, err := mgr.Restore(context.Background())
	if err != nil || len(report.Restored) != 0 {
		t.Fatalf("Restore() = %+v, %v", report, err)
	}
	state, err := mgr.Status()
	if err != nil || state.Active {
		t.Errorf("empty active state not cleared: %+v, %v", state, err)
	}
}

func TestStatusCorruptState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kalyxdns.state.json")
	if err := os.WriteFile(path, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	mgr := NewManagerWithSource(path, &fakeSource{}, &fakeRunner{}, log.New(io.Discard, "", 0))
	if _, err := mgr.Status(); err == nil {
		t.Error("Status() with corrupt state succeeded")
	}
	if _, err := mgr.Apply(context.Background(), []string{"127.0.0.1"}); err == nil {
		t.Error("Apply() with corrupt state succeeded")
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestNormalizeDNSServers(t *testing.T) {
	got, err := NormalizeDNSServers([]string{" 127.0.0.1 ", "127.0.0.1", "", "1.1.1.1"})
	if err != nil {
		t.Fatalf("NormalizeDNSServers() error = %v", err)
	}
	if !reflect.DeepEqual(got, []string{"127.0.0.1", "1.1.1.1"}) {
		t.Errorf("servers = %v", got)
	}
	for _, bad := range [][]string{nil, {}, {"not-an-ip"}, {"::1"}} {
		if _, err := NormalizeDNSServers(bad); err == nil {
			t.Errorf("NormalizeDNSServers(%v) succeeded", bad)
		}
	}
}

func TestParseNetstatOwner(t *testing.T) {
	output := `Active Connections

  Proto  Local Address          Foreign Address        State           PID
  TCP    127.0.0.1:53           0.0.0.0:0              LISTENING       111
  TCP    127.0.0.1:15353        0.0.0.0:0              LISTENING       222
  TCP    127.0.0.1:50336        127.0.0.1:15353        TIME_WAIT       0
  UDP    127.0.0.1:53           *:*                                    333
  UDP    [::1]:53                *:*                                    444
  UDP    0.0.0.0:5353           *:*                                    555
`
	tests := []struct {
		port    int
		network string
		want    int
	}{
		{53, "tcp", 111},
		{53, "udp", 333},
		{15353, "tcp", 222},
		{15353, "udp", 0},
		{5353, "udp4", 555},
		{5353, "tcp", 0},
		{9999, "any", 0},
		{53, "any", 111},
		{0, "udp", 0},
	}
	for _, tc := range tests {
		if got := ParseNetstatOwner(output, tc.port, tc.network); got != tc.want {
			t.Errorf("ParseNetstatOwner(port=%d, net=%s) = %d, want %d", tc.port, tc.network, got, tc.want)
		}
	}
}

func TestWindowsAdapterDiscoveryDoesNotModifyNetwork(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows registry discovery")
	}
	mgr := NewManager(filepath.Join(t.TempDir(), "unused.state.json"), log.New(io.Discard, "", 0))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	active, err := mgr.ListAdapters(ctx, true)
	if err != nil {
		t.Fatalf("ListAdapters(active) error = %v", err)
	}
	all, err := mgr.ListAdapters(ctx, false)
	if err != nil {
		t.Fatalf("ListAdapters(all) error = %v", err)
	}
	for _, adapter := range append(append([]Adapter(nil), active...), all...) {
		if strings.TrimSpace(adapter.Name) == "" {
			t.Errorf("adapter with empty name: %+v", adapter)
		}
	}
	t.Logf("active=%d all=%d; active adapters: %+v", len(active), len(all), active)
}
