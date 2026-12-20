package dnsserver

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/cache"
	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/AxonFlix/KalyxDNS/internal/logstore"
	"github.com/miekg/dns"
)

type logMeta struct {
	Server string
	Cache  string
	RCode  string
	Rule   string
	Detail string
}

// ServeDNS implements dns.Handler and runs the full KalyxDNS query pipeline.
func (s *Server) ServeDNS(w dns.ResponseWriter, r *dns.Msg) {
	if r == nil {
		return
	}
	start := time.Now()
	s.metrics.queries.Add(1)
	if r.Response {
		return
	}

	finish := func(resp *dns.Msg, meta logMeta) {
		if resp == nil {
			resp = emptyResponse(r, dns.RcodeServerFailure)
		}
		resp.Id = r.Id
		// Record metrics and the live log before handing the response to the
		// socket, so a client that received its answer can immediately observe
		// the corresponding live-log row.
		s.metrics.completed.Add(1)
		s.logQuery(start, r, meta)
		s.writeResponse(w, r, resp)
	}

	if r.Opcode != dns.OpcodeQuery {
		s.metrics.errors.Add(1)
		finish(emptyResponse(r, dns.RcodeNotImplemented), logMeta{
			Server: "—", Cache: logstore.OutcomeError, RCode: "NOTIMP",
			Detail: "desteklenmeyen opcode: " + opcodeString(r.Opcode),
		})
		return
	}
	if len(r.Question) != 1 {
		s.metrics.errors.Add(1)
		finish(emptyResponse(r, dns.RcodeFormatError), logMeta{
			Server: "—", Cache: logstore.OutcomeError, RCode: "FORMERR",
			Detail: "tam olarak bir soru bekleniyor",
		})
		return
	}
	if !s.acquire() {
		s.metrics.dropped.Add(1)
		s.metrics.errors.Add(1)
		finish(emptyResponse(r, dns.RcodeServerFailure), logMeta{
			Server: "—", Cache: logstore.OutcomeError, RCode: "SERVFAIL",
			Detail: "sunucu yoğun (worker limiti aşıldı)",
		})
		return
	}
	defer s.release()

	settings := s.currentSettings()
	base := s.ctx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithTimeout(base, s.handlerTimeout(settings))
	defer cancel()

	q := r.Question[0]
	rule, matched := s.matchRule(q.Name)
	ruleLabel := ""
	if matched {
		ruleLabel = rule.Pattern
	}

	// Explicit block rules take precedence over the global AAAA filter.
	if matched && rule.Action == config.RuleBlock {
		rcode := dns.RcodeNameError
		if rule.BlockMode == config.BlockEmpty {
			rcode = dns.RcodeSuccess
		}
		s.metrics.blocked.Add(1)
		finish(emptyResponse(r, rcode), logMeta{
			Server: "Kural: Block", Cache: logstore.OutcomeBlock, RCode: rcodeString(rcode), Rule: ruleLabel,
		})
		return
	}
	if q.Qtype == dns.TypeAAAA && settings.FilterAAAA {
		s.metrics.filtered.Add(1)
		finish(emptyResponse(r, dns.RcodeSuccess), logMeta{
			Server: "AAAA filtresi", Cache: logstore.OutcomeFilter, RCode: "NOERROR", Rule: ruleLabel,
		})
		return
	}

	routeKey := "auto"
	if matched && rule.Action == config.RuleServer {
		routeKey = "server:" + rule.ServerID
	}
	doBit := false
	hasEDNS := false
	if opt := r.IsEdns0(); opt != nil {
		doBit = opt.Do()
		hasEDNS = true
	}
	filterBit := "f0"
	if settings.FilterAAAA {
		filterBit = "f1"
	}
	cacheKey := cache.KeyForQuery(q, cache.QueryFlags{
		DO:   doBit,
		RD:   r.RecursionDesired,
		CD:   r.CheckingDisabled,
		EDNS: hasEDNS,
	}, routeKey+"|"+filterBit)
	cacheable := cacheableQuestion(r) && !hasNonCacheableEDNS(r)

	var generation uint64
	if cacheable && s.opts.Cache != nil {
		generation = s.opts.Cache.Generation()
		lookup := s.opts.Cache.Get(cacheKey)
		switch lookup.State {
		case cache.Fresh:
			if lookup.Msg != nil {
				s.metrics.cacheHits.Add(1)
				finish(cachedResponse(lookup.Msg, q), logMeta{
					Server: lookup.Server, Cache: logstore.OutcomeHit,
					RCode: rcodeString(lookup.Msg.Rcode), Rule: ruleLabel,
				})
				return
			}
		case cache.Stale:
			if lookup.Msg != nil {
				s.metrics.staleHits.Add(1)
				if refreshGen, ok := s.opts.Cache.BeginRefresh(cacheKey); ok {
					s.launchRefresh(cacheKey, r.Copy(), rule, matched, settings, refreshGen)
				}
				finish(cachedResponse(lookup.Msg, q), logMeta{
					Server: lookup.Server, Cache: logstore.OutcomeStale,
					RCode: rcodeString(lookup.Msg.Rcode), Rule: ruleLabel,
				})
				return
			}
		}
		s.metrics.cacheMisses.Add(1)
	}

	upstreamReq := r.Copy()
	upstreamReq.Id = dns.Id()
	resp, serverName, err := s.resolve(ctx, upstreamReq, rule, matched)
	if err != nil {
		s.metrics.errors.Add(1)
		server := serverName
		if server == "" {
			server = "—"
		}
		finish(emptyResponse(r, dns.RcodeServerFailure), logMeta{
			Server: server, Cache: logstore.OutcomeError, RCode: "SERVFAIL", Rule: ruleLabel, Detail: err.Error(),
		})
		return
	}
	if settings.FilterAAAA && q.Qtype == dns.TypeANY {
		if stripAAAA(resp) {
			s.metrics.filtered.Add(1)
		}
	}
	if cacheable && s.opts.Cache != nil {
		s.opts.Cache.Set(cacheKey, resp, serverName, generation)
	}
	finish(resp, logMeta{
		Server: serverName, Cache: logstore.OutcomeMiss,
		RCode: rcodeString(resp.Rcode), Rule: ruleLabel,
	})
}

func (s *Server) currentSettings() config.Settings {
	if s.opts.GetSettings == nil {
		return config.DefaultSettings()
	}
	return s.opts.GetSettings()
}

func (s *Server) handlerTimeout(settings config.Settings) time.Duration {
	ms := settings.QueryTimeoutMs
	if ms <= 0 {
		ms = 4000
	}
	timeout := time.Duration(ms)*time.Millisecond + time.Second
	if timeout < 1500*time.Millisecond {
		timeout = 1500 * time.Millisecond
	}
	return timeout
}

func (s *Server) matchRule(qname string) (config.Rule, bool) {
	if s.opts.Router == nil {
		return config.Rule{}, false
	}
	match, ok := s.opts.Router.Match(qname)
	if !ok {
		return config.Rule{}, false
	}
	return match.Rule, true
}

func (s *Server) resolve(ctx context.Context, req *dns.Msg, rule config.Rule, matched bool) (*dns.Msg, string, error) {
	if s.opts.Pool == nil {
		return nil, "", fmt.Errorf("upstream havuzu yapılandırılmadı")
	}
	if matched {
		switch rule.Action {
		case config.RuleServer:
			res, err := s.opts.Pool.QueryServer(ctx, rule.ServerID, req)
			return res.Msg, res.ServerName, err
		case config.RuleBlock:
			return nil, "", fmt.Errorf("blok kuralı upstream'e gönderilemez")
		}
	}
	res, err := s.opts.Pool.Query(ctx, req)
	return res.Msg, res.ServerName, err
}

func (s *Server) launchRefresh(cacheKey string, req *dns.Msg, rule config.Rule, matched bool, settings config.Settings, generation uint64) {
	select {
	case s.refreshSem <- struct{}{}:
	default:
		// Keep the stale answer and let a later request retry. This bounds
		// background refresh goroutines during upstream outages.
		s.opts.Cache.EndRefresh(cacheKey, generation)
		return
	}
	go func() {
		defer func() { <-s.refreshSem }()
		base := s.ctx
		if base == nil {
			base = context.Background()
		}
		ctx, cancel := context.WithTimeout(base, s.handlerTimeout(settings))
		defer cancel()
		resp, serverName, err := s.resolve(ctx, req, rule, matched)
		if err != nil {
			s.opts.Cache.EndRefresh(cacheKey, generation)
			s.logf("Önbellek arka plan yenilemesi başarısız: %v", err)
			return
		}
		if settings.FilterAAAA && len(req.Question) == 1 && req.Question[0].Qtype == dns.TypeANY {
			stripAAAA(resp)
		}
		if !s.opts.Cache.Set(cacheKey, resp, serverName, generation) {
			s.opts.Cache.EndRefresh(cacheKey, generation)
		}
	}()
}

func (s *Server) acquire() bool {
	select {
	case s.sem <- struct{}{}:
		return true
	default:
	}
	timer := time.NewTimer(s.opts.AcquireTimeout)
	defer timer.Stop()
	var done <-chan struct{}
	if s.ctx != nil {
		done = s.ctx.Done()
	}
	select {
	case s.sem <- struct{}{}:
		return true
	case <-timer.C:
		return false
	case <-done:
		return false
	}
}

func (s *Server) release() {
	<-s.sem
}

func (s *Server) writeResponse(w dns.ResponseWriter, req, resp *dns.Msg) {
	if w == nil || resp == nil {
		return
	}
	resp.Id = req.Id
	if req.IsEdns0() == nil {
		// RFC 6891: OPT is only meaningful when the requester used EDNS.
		resp.Extra = withoutOPT(resp.Extra)
	}
	network := ""
	if w.LocalAddr() != nil {
		network = w.LocalAddr().Network()
	}
	if strings.HasPrefix(network, "udp") {
		size := dns.MinMsgSize
		if opt := req.IsEdns0(); opt != nil {
			if advertised := int(opt.UDPSize()); advertised > size {
				size = advertised
			}
		}
		if size > dns.MaxMsgSize {
			size = dns.MaxMsgSize
		}
		resp.Truncate(size)
	}
	if err := w.WriteMsg(resp); err != nil {
		s.metrics.errors.Add(1)
		s.logf("DNS yanıtı yazılamadı: %v", err)
	}
}

func cachedResponse(msg *dns.Msg, q dns.Question) *dns.Msg {
	if msg == nil {
		return msg
	}
	// The cache stores canonical lowercase names. Echo the current requester's
	// exact QNAME case so 0x20-validating clients accept the response.
	msg.Question = []dns.Question{q}
	return msg
}

func withoutOPT(records []dns.RR) []dns.RR {
	out := records[:0]
	for _, rr := range records {
		if rr == nil || rr.Header().Rrtype == dns.TypeOPT {
			continue
		}
		out = append(out, rr)
	}
	return out
}

func (s *Server) logQuery(start time.Time, req *dns.Msg, meta logMeta) {
	if s.opts.Logs == nil {
		return
	}
	domain := "—"
	qtype := "—"
	if len(req.Question) == 1 {
		q := req.Question[0]
		domain = strings.TrimSuffix(strings.ToLower(q.Name), ".")
		if domain == "" {
			domain = "."
		}
		qtype = typeString(q.Qtype)
	}
	if meta.Server == "" {
		meta.Server = "—"
	}
	s.opts.Logs.Add(logstore.Entry{
		Time:       start.UTC(),
		Domain:     domain,
		QType:      qtype,
		Server:     meta.Server,
		DurationMs: float64(time.Since(start).Microseconds()) / 1000,
		Cache:      meta.Cache,
		RCode:      meta.RCode,
		Rule:       meta.Rule,
		Detail:     meta.Detail,
	})
}

func emptyResponse(req *dns.Msg, rcode int) *dns.Msg {
	m := new(dns.Msg)
	m.SetRcode(req, rcode)
	m.RecursionAvailable = true
	if req != nil && req.IsEdns0() != nil {
		m.SetEdns0(1232, false)
	}
	return m
}

func cacheableQuestion(req *dns.Msg) bool {
	if req == nil || req.Opcode != dns.OpcodeQuery || len(req.Question) != 1 {
		return false
	}
	switch req.Question[0].Qtype {
	case dns.TypeAXFR, dns.TypeIXFR, dns.TypeOPT, dns.TypeTKEY, dns.TypeTSIG:
		return false
	}
	return true
}

func hasNonCacheableEDNS(req *dns.Msg) bool {
	opt := req.IsEdns0()
	if opt == nil {
		return false
	}
	for _, option := range opt.Option {
		switch option.(type) {
		case *dns.EDNS0_SUBNET, *dns.EDNS0_COOKIE:
			return true
		}
	}
	return false
}

// stripAAAA removes AAAA records and their RRSIGs from an ANY response.
func stripAAAA(msg *dns.Msg) bool {
	if msg == nil {
		return false
	}
	removed := false
	filter := func(rrs []dns.RR) []dns.RR {
		out := rrs[:0]
		for _, rr := range rrs {
			switch v := rr.(type) {
			case *dns.AAAA:
				removed = true
				continue
			case *dns.RRSIG:
				if v.TypeCovered == dns.TypeAAAA {
					removed = true
					continue
				}
			}
			out = append(out, rr)
		}
		return out
	}
	msg.Answer = filter(msg.Answer)
	msg.Extra = filter(msg.Extra)
	if removed {
		msg.AuthenticatedData = false
	}
	return removed
}

func typeString(qtype uint16) string {
	if name, ok := dns.TypeToString[qtype]; ok {
		return name
	}
	return "TYPE" + strconv.Itoa(int(qtype))
}

func rcodeString(rcode int) string {
	if name, ok := dns.RcodeToString[rcode]; ok {
		return name
	}
	return "RCODE" + strconv.Itoa(rcode)
}

func opcodeString(opcode int) string {
	if name, ok := dns.OpcodeToString[opcode]; ok {
		return name
	}
	return strconv.Itoa(opcode)
}
