package upstream

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/miekg/dns"
)

type fakeBehavior struct {
	delay   time.Duration
	err     error
	rcode   int
	ip      string
	started chan<- struct{}
}

type fakeClient struct {
	mu    sync.Mutex
	f     fakeBehavior
	calls int
}

func (f *fakeClient) setBehavior(b fakeBehavior) {
	f.mu.Lock()
	f.f = b
	f.mu.Unlock()
}

func (f *fakeClient) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeClient) Exchange(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	f.mu.Lock()
	f.calls++
	b := f.f
	f.mu.Unlock()
	if b.started != nil {
		select {
		case b.started <- struct{}{}:
		default:
		}
	}
	if b.delay > 0 {
		timer := time.NewTimer(b.delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.err != nil {
		return nil, b.err
	}
	resp := new(dns.Msg)
	resp.SetReply(req)
	resp.RecursionAvailable = true
	resp.Rcode = b.rcode
	if b.ip != "" && len(req.Question) == 1 {
		rr, err := dns.NewRR(fmt.Sprintf("%s 60 IN A %s", req.Question[0].Name, b.ip))
		if err == nil {
			resp.Answer = append(resp.Answer, rr)
		}
	}
	return resp, nil
}

func testServerConfigs(ids ...string) []config.ServerConfig {
	out := make([]config.ServerConfig, 0, len(ids))
	for i, id := range ids {
		out = append(out, config.ServerConfig{
			ID:       id,
			Name:     "Server " + id,
			Protocol: config.ProtocolUDP,
			Address:  fmt.Sprintf("127.0.0.1:%d", 21000+i),
			Enabled:  true,
		})
	}
	return out
}

func newFakeEnv(t *testing.T, opts PoolOptions, servers []config.ServerConfig, behaviors map[string]fakeBehavior) (*Pool, map[string]*fakeClient) {
	t.Helper()
	fakes := make(map[string]*fakeClient)
	var fakesMu sync.Mutex
	if opts.HedgeDelay == 0 {
		opts.HedgeDelay = 40 * time.Millisecond
	}
	if opts.QueryTimeout == 0 {
		opts.QueryTimeout = 800 * time.Millisecond
	}
	if opts.ProbeName == "" {
		opts.ProbeName = "probe.test."
	}
	if opts.ClientFactory == nil {
		opts.ClientFactory = func(cfg config.ServerConfig) (Client, error) {
			fakesMu.Lock()
			defer fakesMu.Unlock()
			f, ok := fakes[cfg.ID]
			if !ok {
				f = &fakeClient{f: behaviors[cfg.ID]}
				fakes[cfg.ID] = f
			}
			return f, nil
		}
	}
	pool := NewPool(opts)
	if err := pool.SetServers(servers); err != nil {
		t.Fatalf("SetServers() error = %v", err)
	}
	return pool, fakes
}

func fakeQuery(name string) *dns.Msg {
	m := new(dns.Msg)
	m.SetQuestion(name, dns.TypeA)
	return m
}

func snapshotsByID(list []ServerSnapshot) map[string]ServerSnapshot {
	out := make(map[string]ServerSnapshot, len(list))
	for _, snapshot := range list {
		out[snapshot.Config.ID] = snapshot
	}
	return out
}

func requireClose(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.0001 {
		t.Fatalf("value = %v, want %v", got, want)
	}
}

func TestEWMAScoringAndBestSelection(t *testing.T) {
	pool, _ := newFakeEnv(t, PoolOptions{EWMAAlpha: 0.5, HedgeDelay: 20 * time.Millisecond, QueryTimeout: 300 * time.Millisecond}, testServerConfigs("a", "b"), nil)
	srvA := pool.servers["a"]
	srvB := pool.servers["b"]
	now := time.Now()

	pool.recordProbe(srvA, 100*time.Millisecond, nil, now)
	pool.recordProbe(srvB, 80*time.Millisecond, nil, now)
	best, ok := pool.Best()
	if !ok || best.Config.ID != "b" {
		t.Fatalf("Best() = %+v, %v; want b", best, ok)
	}
	requireClose(t, best.Status.RTTMs, 80)

	// EWMA(A) = 0.5*20 + 0.5*100 = 60, which beats B's 80.
	pool.recordProbe(srvA, 20*time.Millisecond, nil, now)
	best, _ = pool.Best()
	if best.Config.ID != "a" {
		t.Fatalf("Best() after A improved = %s, want a", best.Config.ID)
	}
	requireClose(t, best.Status.RTTMs, 60)

	// EWMA(A) = 0.5*140 + 0.5*60 = 100, so B becomes best again.
	pool.recordProbe(srvA, 140*time.Millisecond, nil, now)
	best, _ = pool.Best()
	if best.Config.ID != "b" {
		t.Fatalf("Best() after A worsened = %s, want b", best.Config.ID)
	}
	// EWMA(B) = 0.5*60 + 0.5*80 = 70.
	pool.recordProbe(srvB, 60*time.Millisecond, nil, now)
	snaps := snapshotsByID(pool.Snapshot())
	requireClose(t, snaps["a"].Status.RTTMs, 100)
	requireClose(t, snaps["b"].Status.RTTMs, 70)
	if snaps["a"].Status.Successes != 3 || snaps["b"].Status.Successes != 2 {
		t.Errorf("success counters = %+v", snaps)
	}
	pool.SetTiming(50*time.Millisecond, 500*time.Millisecond)
	if best, ok := pool.Best(); !ok || best.Config.ID == "" {
		t.Errorf("Best() broken after SetTiming")
	}
}

func TestCheckAllDegradesAndRecovers(t *testing.T) {
	pool, fakes := newFakeEnv(t, PoolOptions{
		HedgeDelay:       30 * time.Millisecond,
		QueryTimeout:     500 * time.Millisecond,
		ProbeTimeout:     250 * time.Millisecond,
		FailureThreshold: 3,
	}, testServerConfigs("a", "b"), map[string]fakeBehavior{
		"a": {delay: 8 * time.Millisecond, ip: "203.0.113.1"},
		"b": {delay: 4 * time.Millisecond, ip: "203.0.113.2"},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.CheckAll(ctx); err != nil {
		t.Fatalf("CheckAll() error = %v", err)
	}
	snaps := snapshotsByID(pool.Snapshot())
	for _, id := range []string{"a", "b"} {
		st := snaps[id].Status
		if !st.HasRTT || st.Health != HealthHealthy || st.ProbeCount != 1 || st.Successes != 1 || st.RTTMs <= 0 {
			t.Errorf("%s status after first check = %+v", id, st)
		}
	}
	best, ok := pool.Best()
	if !ok || best.Status.RTTMs <= 0 {
		t.Fatalf("Best() unavailable after check")
	}

	fakes["b"].setBehavior(fakeBehavior{err: errors.New("connection refused")})
	for i := 0; i < 2; i++ {
		if err := pool.CheckAll(ctx); err != nil {
			t.Fatalf("CheckAll() error = %v", err)
		}
	}
	stB := snapshotsByID(pool.Snapshot())["b"].Status
	if stB.Health != HealthHealthy || stB.ConsecutiveFailures != 2 || stB.Failures != 2 || stB.ProbeCount != 3 {
		t.Errorf("B after two failures = %+v, want still healthy with 2 consecutive failures", stB)
	}
	if stB.LastError == "" {
		t.Errorf("B LastError is empty after failures")
	}
	if err := pool.CheckAll(ctx); err != nil {
		t.Fatalf("CheckAll() error = %v", err)
	}
	stB = snapshotsByID(pool.Snapshot())["b"].Status
	if stB.Health != HealthDown || stB.ConsecutiveFailures != 3 || stB.ProbeCount != 4 {
		t.Errorf("B after three failures = %+v, want down", stB)
	}
	best, ok = pool.Best()
	if !ok || best.Config.ID != "a" {
		t.Errorf("Best() = %+v, %v; want a while b is down", best, ok)
	}

	// Recovery: the next successful probe makes B healthy again and keeps the
	// real measurement.
	fakes["b"].setBehavior(fakeBehavior{delay: 3 * time.Millisecond, ip: "203.0.113.2"})
	if err := pool.CheckAll(ctx); err != nil {
		t.Fatalf("CheckAll() error = %v", err)
	}
	stB = snapshotsByID(pool.Snapshot())["b"].Status
	if stB.Health != HealthHealthy || stB.ConsecutiveFailures != 0 || stB.LastError != "" || !stB.HasRTT || stB.ProbeCount != 5 || stB.Successes != 2 || stB.Failures != 3 {
		t.Errorf("B after recovery = %+v", stB)
	}
	if fakes["a"].callCount() != 5 || fakes["b"].callCount() != 5 {
		t.Errorf("probe call counts = a:%d b:%d, want 5 each", fakes["a"].callCount(), fakes["b"].callCount())
	}
}

func TestHedgedQueryHidesSlowServer(t *testing.T) {
	pool, fakes := newFakeEnv(t, PoolOptions{HedgeDelay: 40 * time.Millisecond, QueryTimeout: 700 * time.Millisecond}, testServerConfigs("a", "b"), map[string]fakeBehavior{
		"a": {delay: 300 * time.Millisecond, ip: "203.0.113.1"},
		"b": {delay: 4 * time.Millisecond, ip: "203.0.113.2"},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := time.Now()
	result, err := pool.Query(ctx, fakeQuery("hedge.example.test."))
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Query() error = %v", err)
	}
	if result.ServerID != "b" || result.Msg.Answer[0].(*dns.A).A.String() != "203.0.113.2" {
		t.Errorf("result = %s / %+v, want server b", result.ServerID, result.Msg.Answer)
	}
	if elapsed >= 220*time.Millisecond {
		t.Errorf("hedged query took %v, expected it to return before the slow server", elapsed)
	}
	if fakes["a"].callCount() != 1 || fakes["b"].callCount() != 1 {
		t.Errorf("call counts = a:%d b:%d, want 1 each", fakes["a"].callCount(), fakes["b"].callCount())
	}
	// The losing attempt is cancelled, not recorded as a failure.
	time.Sleep(40 * time.Millisecond)
	snaps := snapshotsByID(pool.Snapshot())
	if snaps["a"].Status.Failures != 0 || snaps["b"].Status.Failures != 0 {
		t.Errorf("losing hedge attempt was counted as failure: %+v", snaps)
	}
	if snaps["b"].Status.Successes != 1 {
		t.Errorf("winning server successes = %d, want 1", snaps["b"].Status.Successes)
	}
}

func TestFailoverOnErrorsAndRetryableRcodes(t *testing.T) {
	pool, fakes := newFakeEnv(t, PoolOptions{HedgeDelay: 250 * time.Millisecond, QueryTimeout: 800 * time.Millisecond}, testServerConfigs("a", "b"), map[string]fakeBehavior{
		"a": {rcode: dns.RcodeServerFailure},
		"b": {delay: 3 * time.Millisecond, ip: "203.0.113.2"},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// A returns SERVFAIL, so the pool fails over to B (without waiting for the
	// hedge timer because the error result triggers the next server).
	result, err := pool.Query(ctx, fakeQuery("servfail.example.test."))
	if err != nil {
		t.Fatalf("Query() error = %v", err)
	}
	if result.ServerID != "b" {
		t.Errorf("result server = %s, want b after SERVFAIL", result.ServerID)
	}
	st := snapshotsByID(pool.Snapshot())["a"].Status
	if st.Failures != 1 || st.ConsecutiveFailures != 1 || st.Health != HealthHealthy {
		t.Errorf("A status after SERVFAIL = %+v", st)
	}

	// A returns a transport error, so the pool fails over to B.
	fakes["a"].setBehavior(fakeBehavior{err: errors.New("dial failure")})
	result, err = pool.Query(ctx, fakeQuery("dial.example.test."))
	if err != nil || result.ServerID != "b" {
		t.Fatalf("Query() after dial failure = %+v, %v", result, err)
	}
	st = snapshotsByID(pool.Snapshot())["a"].Status
	if st.Failures != 2 || st.ConsecutiveFailures != 2 {
		t.Errorf("A status after dial failure = %+v", st)
	}

	// Third failure marks A down. B still answers.
	result, err = pool.Query(ctx, fakeQuery("third.example.test."))
	if err != nil || result.ServerID != "b" {
		t.Fatalf("Query() on third failure = %+v, %v", result, err)
	}
	snaps := snapshotsByID(pool.Snapshot())
	if snaps["a"].Status.Health != HealthDown || snaps["a"].Status.Failures != 3 {
		t.Errorf("A status after third failure = %+v", snaps["a"].Status)
	}
	best, ok := pool.Best()
	if !ok || best.Config.ID != "b" {
		t.Errorf("Best() = %+v, %v; want b", best, ok)
	}
	if snaps["b"].Status.Failures != 0 {
		t.Errorf("B failures = %d, want 0", snaps["b"].Status.Failures)
	}
}

func TestDegradedServersAreLastResort(t *testing.T) {
	pool, fakes := newFakeEnv(t, PoolOptions{HedgeDelay: 30 * time.Millisecond, QueryTimeout: 500 * time.Millisecond, FailureThreshold: 3}, testServerConfigs("a", "b"), map[string]fakeBehavior{
		"a": {err: errors.New("down-a")},
		"b": {err: errors.New("down-b")},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for i := 0; i < 3; i++ {
		if err := pool.CheckAll(ctx); err != nil {
			t.Fatalf("CheckAll() error = %v", err)
		}
	}
	snaps := snapshotsByID(pool.Snapshot())
	if snaps["a"].Status.Health != HealthDown || snaps["b"].Status.Health != HealthDown {
		t.Fatalf("servers not down after 3 failures: %+v", snaps)
	}
	if best, ok := pool.Best(); ok {
		t.Errorf("Best() = %+v, want unavailable while all servers are down", best)
	}

	// Even though all servers are degraded, Query must still try them so the
	// service can recover. B succeeds and immediately becomes healthy.
	fakes["b"].setBehavior(fakeBehavior{delay: 3 * time.Millisecond, ip: "203.0.113.2"})
	result, err := pool.Query(ctx, fakeQuery("lastresort.example.test."))
	if err != nil {
		t.Fatalf("Query() with only degraded servers error = %v", err)
	}
	if result.ServerID != "b" {
		t.Errorf("result server = %s, want b", result.ServerID)
	}
	snaps = snapshotsByID(pool.Snapshot())
	if snaps["b"].Status.Health != HealthHealthy || snaps["b"].Status.ConsecutiveFailures != 0 {
		t.Errorf("B not recovered by successful query: %+v", snaps["b"].Status)
	}
}

func TestQueryAllFailAndTimeout(t *testing.T) {
	t.Run("all fail", func(t *testing.T) {
		pool, _ := newFakeEnv(t, PoolOptions{HedgeDelay: 20 * time.Millisecond, QueryTimeout: 400 * time.Millisecond}, testServerConfigs("a", "b"), map[string]fakeBehavior{
			"a": {err: errors.New("a failed")},
			"b": {rcode: dns.RcodeRefused},
		})
		if _, err := pool.Query(context.Background(), fakeQuery("fail.test.")); err == nil {
			t.Fatal("Query() succeeded when every server failed")
		}
	})
	t.Run("overall timeout", func(t *testing.T) {
		pool, fakes := newFakeEnv(t, PoolOptions{HedgeDelay: 25 * time.Millisecond, QueryTimeout: 130 * time.Millisecond}, testServerConfigs("a", "b"), map[string]fakeBehavior{
			"a": {delay: time.Second, ip: "203.0.113.1"},
			"b": {delay: time.Second, ip: "203.0.113.2"},
		})
		start := time.Now()
		_, err := pool.Query(context.Background(), fakeQuery("timeout.test."))
		elapsed := time.Since(start)
		if err == nil {
			t.Fatal("Query() succeeded despite timeout")
		}
		if elapsed > 600*time.Millisecond {
			t.Errorf("timeout query took %v", elapsed)
		}
		if fakes["a"].callCount() == 0 || fakes["b"].callCount() == 0 {
			t.Errorf("both servers should have been attempted: a=%d b=%d", fakes["a"].callCount(), fakes["b"].callCount())
		}
		snaps := snapshotsByID(pool.Snapshot())
		if snaps["a"].Status.Failures != 1 || snaps["b"].Status.Failures != 1 {
			t.Errorf("timeout failures not recorded: a=%+v b=%+v", snaps["a"].Status, snaps["b"].Status)
		}
	})
	t.Run("nil request and parent cancellation", func(t *testing.T) {
		pool, _ := newFakeEnv(t, PoolOptions{}, testServerConfigs("a"), nil)
		if _, err := pool.Query(context.Background(), nil); !errors.Is(err, ErrNilRequest) {
			t.Errorf("Query(nil) error = %v, want ErrNilRequest", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := pool.Query(ctx, fakeQuery("cancel.test.")); !errors.Is(err, context.Canceled) {
			t.Errorf("Query(canceled) error = %v, want context.Canceled", err)
		}
	})
}

func TestQueryServerStrictRoutingAndErrors(t *testing.T) {
	pool, fakes := newFakeEnv(t, PoolOptions{HedgeDelay: 20 * time.Millisecond, QueryTimeout: 500 * time.Millisecond}, testServerConfigs("a", "b"), map[string]fakeBehavior{
		"a": {ip: "203.0.113.1"},
		"b": {ip: "203.0.113.2"},
	})
	ctx := context.Background()
	result, err := pool.QueryServer(ctx, "b", fakeQuery("strict.test."))
	if err != nil {
		t.Fatalf("QueryServer(b) error = %v", err)
	}
	if result.ServerID != "b" || result.Msg.Answer[0].(*dns.A).A.String() != "203.0.113.2" {
		t.Errorf("QueryServer(b) result = %+v", result)
	}
	if fakes["a"].callCount() != 0 || fakes["b"].callCount() != 1 {
		t.Errorf("strict routing calls = a:%d b:%d, want 0/1", fakes["a"].callCount(), fakes["b"].callCount())
	}
	if _, err := pool.QueryServer(ctx, "missing", fakeQuery("x.test.")); !errors.Is(err, ErrServerNotFound) {
		t.Errorf("QueryServer(missing) error = %v, want ErrServerNotFound", err)
	}

	servers := testServerConfigs("a", "b")
	servers[1].Enabled = false
	if err := pool.SetServers(servers); err != nil {
		t.Fatal(err)
	}
	before := fakes["b"].callCount()
	if _, err := pool.QueryServer(ctx, "b", fakeQuery("disabled.test.")); !errors.Is(err, ErrServerDisabled) {
		t.Errorf("QueryServer(disabled) error = %v, want ErrServerDisabled", err)
	}
	if fakes["b"].callCount() != before {
		t.Errorf("disabled server was called")
	}
	if best, ok := pool.Best(); !ok || best.Config.ID != "a" {
		t.Errorf("Best() = %+v, %v; want a", best, ok)
	}

	servers[0].Enabled = false
	if err := pool.SetServers(servers); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Query(ctx, fakeQuery("none.test.")); !errors.Is(err, ErrNoServers) {
		t.Errorf("Query() with all servers disabled error = %v, want ErrNoServers", err)
	}
	if _, ok := pool.Best(); ok {
		t.Error("Best() succeeded with all servers disabled")
	}
}

func TestSetServersPreservesOrResetsStatus(t *testing.T) {
	pool, _ := newFakeEnv(t, PoolOptions{}, testServerConfigs("a"), nil)
	srv := pool.servers["a"]
	pool.recordProbe(srv, 30*time.Millisecond, nil, time.Now())
	before := srv.status()
	if !before.HasRTT || before.ProbeCount != 1 || before.Successes != 1 {
		t.Fatalf("test setup failed: %+v", before)
	}

	renamed := testServerConfigs("a")
	renamed[0].Name = "Renamed Server"
	if err := pool.SetServers(renamed); err != nil {
		t.Fatal(err)
	}
	snaps := pool.Snapshot()
	if len(snaps) != 1 || snaps[0].Config.Name != "Renamed Server" {
		t.Fatalf("snapshot after rename = %+v", snaps)
	}
	if snaps[0].Status != before {
		t.Errorf("status changed after name-only update: before=%+v after=%+v", before, snaps[0].Status)
	}

	changed := testServerConfigs("a")
	changed[0].Address = "127.0.0.1:29999"
	if err := pool.SetServers(changed); err != nil {
		t.Fatal(err)
	}
	reset := pool.Snapshot()[0].Status
	if reset.HasRTT || reset.ProbeCount != 0 || reset.Successes != 0 || reset.Failures != 0 || reset.Health != HealthHealthy {
		t.Errorf("status not reset after endpoint change: %+v", reset)
	}
	if err := pool.SetServers([]config.ServerConfig{{ID: "a"}, {ID: "a"}}); err == nil {
		t.Error("SetServers accepted duplicate IDs")
	}
	if err := pool.SetServers([]config.ServerConfig{{ID: ""}}); err == nil {
		t.Error("SetServers accepted an empty ID")
	}
}

func TestCanceledChecksAndQueriesDoNotPoisonHealth(t *testing.T) {
	started := make(chan struct{}, 8)
	slow := fakeBehavior{delay: time.Second, started: started}
	pool, _ := newFakeEnv(t, PoolOptions{
		HedgeDelay:   30 * time.Millisecond,
		QueryTimeout: 2 * time.Second,
	}, testServerConfigs("a", "b"), map[string]fakeBehavior{"a": slow, "b": slow})

	checkCtx, cancelCheck := context.WithCancel(context.Background())
	checkDone := make(chan error, 1)
	go func() { checkDone <- pool.CheckAll(checkCtx) }()
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("health probes did not start")
		}
	}
	cancelCheck()
	select {
	case err := <-checkDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("CheckAll() error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("CheckAll() did not stop after cancellation")
	}
	for id, snapshot := range snapshotsByID(pool.Snapshot()) {
		if snapshot.Status.Failures != 0 || snapshot.Status.ConsecutiveFailures != 0 || snapshot.Status.Health != HealthHealthy {
			t.Errorf("canceled CheckAll poisoned server %s: %+v", id, snapshot.Status)
		}
	}

	queryCtx, cancelQuery := context.WithCancel(context.Background())
	queryDone := make(chan error, 1)
	go func() {
		_, err := pool.QueryServer(queryCtx, "a", fakeQuery("canceled.example.test."))
		queryDone <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("QueryServer attempt did not start")
	}
	cancelQuery()
	select {
	case err := <-queryDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("QueryServer() error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("QueryServer() did not stop after cancellation")
	}
	if st := snapshotsByID(pool.Snapshot())["a"].Status; st.Failures != 0 || st.ConsecutiveFailures != 0 {
		t.Errorf("canceled QueryServer poisoned health: %+v", st)
	}
}

func TestAllServersDownAndRecover(t *testing.T) {
	behaviors := map[string]fakeBehavior{
		"a": {err: errors.New("offline-a")},
		"b": {err: errors.New("offline-b")},
	}
	pool, fakes := newFakeEnv(t, PoolOptions{
		HedgeDelay:       20 * time.Millisecond,
		QueryTimeout:     300 * time.Millisecond,
		ProbeTimeout:     200 * time.Millisecond,
		FailureThreshold: 2,
	}, testServerConfigs("a", "b"), behaviors)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for i := 0; i < 2; i++ {
		if err := pool.CheckAll(ctx); err != nil {
			t.Fatalf("CheckAll() error = %v", err)
		}
	}
	for id, snapshot := range snapshotsByID(pool.Snapshot()) {
		if snapshot.Status.Health != HealthDown {
			t.Errorf("server %s health = %s, want down during outage", id, snapshot.Status.Health)
		}
	}
	fakes["a"].setBehavior(fakeBehavior{ip: "203.0.113.7"})
	fakes["b"].setBehavior(fakeBehavior{ip: "203.0.113.8"})
	if err := pool.CheckAll(ctx); err != nil {
		t.Fatalf("recovery CheckAll() error = %v", err)
	}
	snaps := snapshotsByID(pool.Snapshot())
	for id, snapshot := range snaps {
		if snapshot.Status.Health != HealthHealthy || !snapshot.Status.HasRTT {
			t.Errorf("server %s did not recover: %+v", id, snapshot.Status)
		}
	}
	result, err := pool.Query(ctx, fakeQuery("recovered.example.test."))
	if err != nil || result.ServerID == "" {
		t.Fatalf("query after recovery = %+v, %v", result, err)
	}
}

type idleAwareClient struct {
	*fakeClient
	closes atomic.Int64
}

func (c *idleAwareClient) CloseIdleConnections() { c.closes.Add(1) }

func TestPoolEvictsIdleConnectionsOnTransportFailure(t *testing.T) {
	client := &idleAwareClient{fakeClient: &fakeClient{f: fakeBehavior{err: errors.New("broken connection")}}}
	pool := NewPool(PoolOptions{
		HedgeDelay:       10 * time.Millisecond,
		QueryTimeout:     300 * time.Millisecond,
		ProbeTimeout:     200 * time.Millisecond,
		FailureThreshold: 2,
		ClientFactory: func(config.ServerConfig) (Client, error) {
			return client, nil
		},
	})
	if err := pool.SetServers(testServerConfigs("a")); err != nil {
		t.Fatalf("SetServers() error = %v", err)
	}
	if err := pool.CheckAll(context.Background()); err != nil {
		t.Fatalf("CheckAll() error = %v", err)
	}
	if client.closes.Load() == 0 {
		t.Fatal("a transport failure did not evict idle HTTP connections")
	}
}

func TestAttemptContextSlicesRemainingDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	parentDeadline, _ := ctx.Deadline()
	child, cancelChild := attemptContext(ctx, 4)
	defer cancelChild()
	childDeadline, ok := child.Deadline()
	if !ok || !childDeadline.Before(parentDeadline) || !childDeadline.After(time.Now().Add(100*time.Millisecond)) {
		t.Fatalf("attempt deadline = %v (parent %v), want a fair slice of the remaining budget", childDeadline, parentDeadline)
	}
	last, cancelLast := attemptContext(ctx, 1)
	defer cancelLast()
	lastDeadline, _ := last.Deadline()
	if !lastDeadline.Equal(parentDeadline) {
		t.Errorf("last attempt deadline = %v, want parent deadline %v", lastDeadline, parentDeadline)
	}
}

func TestPoolNoServersAndClose(t *testing.T) {
	pool, _ := newFakeEnv(t, PoolOptions{}, nil, nil)
	if _, err := pool.Query(context.Background(), fakeQuery("none.test.")); !errors.Is(err, ErrNoServers) {
		t.Errorf("Query() error = %v, want ErrNoServers", err)
	}
	if _, ok := pool.Best(); ok {
		t.Error("Best() succeeded with no servers")
	}
	if err := pool.CheckAll(context.Background()); err != nil {
		t.Errorf("CheckAll() with no servers error = %v", err)
	}
	pool.Close()
}
