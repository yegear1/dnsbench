package probe

import (
	"bytes"
	"context"
	cryptorand "crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"io"
	randv2 "math/rand/v2"
	"net/http"
	"net/http/httptrace"
	"sync"
	"time"

	"github.com/miekg/dns"
	"github.com/ye-sandbox/dnsbench/internal/config"
)

// ProbeSample represents a single DNS probe measurement.
type ProbeSample struct {
	Timestamp     time.Time            `json:"timestamp"`
	Resolver      string               `json:"resolver"`
	Protocol      config.Protocol      `json:"protocol"`
	DomainProfile config.DomainProfile `json:"domain_profile"`
	Domain        string               `json:"domain"`
	RTTMs         float64              `json:"rtt_ms"`
	RCode         string               `json:"rcode"`
	ColdTLS       bool                 `json:"cold_tls"`
	Error         string               `json:"error,omitempty"`
}

// Options configures a Prober instance.
type Options struct {
	Timeout        time.Duration
	StaggerSpacing time.Duration
	TLSConfig      *tls.Config
	HTTPClient     *http.Client
}

// Prober executes direct DNS queries across UDP, TCP, DoT, and DoH.
type Prober struct {
	timeout    time.Duration
	stagger    time.Duration
	baseTLS    *tls.Config
	httpClient *http.Client

	mu       sync.Mutex
	dotConns map[string]*dns.Conn
}

// NewProber creates a Prober with the provided options.
func NewProber(opts Options) *Prober {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	stagger := opts.StaggerSpacing
	if stagger < 0 {
		stagger = 0
	}

	httpClient := opts.HTTPClient
	if httpClient == nil {
		transport := &http.Transport{
			MaxIdleConns:        32,
			IdleConnTimeout:     90 * time.Second,
			TLSHandshakeTimeout: timeout,
			ForceAttemptHTTP2:   true,
		}
		if opts.TLSConfig != nil {
			transport.TLSClientConfig = opts.TLSConfig.Clone()
		}
		httpClient = &http.Client{
			Timeout:   timeout,
			Transport: transport,
		}
	}

	return &Prober{
		timeout:    timeout,
		stagger:    stagger,
		baseTLS:    opts.TLSConfig,
		httpClient: httpClient,
		dotConns:   make(map[string]*dns.Conn),
	}
}

// Close releases pooled DoT and DoH connections.
func (p *Prober) Close() error {
	p.mu.Lock()
	for k, conn := range p.dotConns {
		_ = conn.Close()
		delete(p.dotConns, k)
	}
	p.mu.Unlock()
	p.httpClient.CloseIdleConnections()
	return nil
}

// ResetTLSState closes all cached DoT and DoH connections so subsequent probes measure cold TLS handshakes.
func (p *Prober) ResetTLSState() {
	_ = p.Close()
}

type probeTask struct {
	resolver config.Resolver
	protocol config.Protocol
	target   config.TargetDomain
}

// RunCycle executes a randomized, staggered probe cycle across all resolver/protocol/domain combinations.
func (p *Prober) RunCycle(ctx context.Context, resolvers []config.Resolver, domains []config.TargetDomain) ([]ProbeSample, error) {
	tasks := make([]probeTask, 0, len(resolvers)*len(domains)*2)
	for _, r := range resolvers {
		for _, proto := range r.Protocols {
			for _, d := range domains {
				tasks = append(tasks, probeTask{
					resolver: r,
					protocol: proto,
					target:   d,
				})
			}
		}
	}

	randv2.Shuffle(len(tasks), func(i, j int) {
		tasks[i], tasks[j] = tasks[j], tasks[i]
	})

	samples := make([]ProbeSample, 0, len(tasks))
	for i, task := range tasks {
		if i > 0 && p.stagger > 0 {
			timer := time.NewTimer(p.stagger)
			select {
			case <-ctx.Done():
				timer.Stop()
				return samples, ctx.Err()
			case <-timer.C:
			}
		}
		if ctx.Err() != nil {
			return samples, ctx.Err()
		}
		samples = append(samples, p.ProbeOne(ctx, task.resolver, task.protocol, task.target))
	}

	return samples, nil
}

// ProbeOne executes a single DNS probe for the specified resolver, protocol, and target domain.
func (p *Prober) ProbeOne(ctx context.Context, resolver config.Resolver, proto config.Protocol, target config.TargetDomain) ProbeSample {
	qname := buildQueryName(target)
	sample := ProbeSample{
		Timestamp:     time.Now().UTC(),
		Resolver:      resolver.Name,
		Protocol:      proto,
		DomainProfile: target.Profile,
		Domain:        target.Domain,
	}

	req := new(dns.Msg)
	req.SetQuestion(dns.Fqdn(qname), dns.TypeA)
	req.RecursionDesired = true

	switch proto {
	case config.ProtocolUDP:
		p.probeWire(ctx, req, resolver.Address, "udp", &sample)
	case config.ProtocolTCP:
		p.probeWire(ctx, req, resolver.Address, "tcp", &sample)
	case config.ProtocolDoT:
		p.probeDoT(ctx, req, resolver, &sample)
	case config.ProtocolDoH:
		p.probeDoH(ctx, req, resolver, &sample)
	default:
		sample.Error = fmt.Sprintf("unsupported protocol: %s", proto)
	}

	return sample
}

func (p *Prober) probeWire(ctx context.Context, req *dns.Msg, addr string, network string, sample *ProbeSample) {
	if addr == "" {
		sample.Error = fmt.Sprintf("empty %s address for resolver %s", network, sample.Resolver)
		return
	}
	client := &dns.Client{
		Net:     network,
		Timeout: p.timeout,
	}
	start := time.Now()
	resp, _, err := client.ExchangeContext(ctx, req, addr)
	sample.RTTMs = elapsedMs(start)
	if err != nil {
		sample.Error = err.Error()
		return
	}
	sample.RCode = dns.RcodeToString[resp.Rcode]
}

func (p *Prober) probeDoT(ctx context.Context, req *dns.Msg, resolver config.Resolver, sample *ProbeSample) {
	addr := resolver.DoTAddr
	if addr == "" {
		sample.Error = fmt.Sprintf("empty DoT address for resolver %s", resolver.Name)
		return
	}

	tlsCfg := &tls.Config{
		ServerName: resolver.DoTHost,
		MinVersion: tls.VersionTLS12,
	}
	if p.baseTLS != nil {
		tlsCfg = p.baseTLS.Clone()
		if tlsCfg.ServerName == "" {
			tlsCfg.ServerName = resolver.DoTHost
		}
	}

	client := &dns.Client{
		Net:       "tcp-tls",
		Timeout:   p.timeout,
		TLSConfig: tlsCfg,
	}

	key := resolver.Name + "|" + addr

	// Attempt warm connection reuse first.
	p.mu.Lock()
	conn := p.dotConns[key]
	if conn != nil {
		delete(p.dotConns, key)
	}
	p.mu.Unlock()

	if conn != nil {
		deadline := deadlineFromContext(ctx, p.timeout)
		_ = conn.SetDeadline(deadline)
		start := time.Now()
		resp, _, err := client.ExchangeWithConn(req, conn)
		if err == nil {
			sample.RTTMs = elapsedMs(start)
			sample.RCode = dns.RcodeToString[resp.Rcode]
			sample.ColdTLS = false
			p.storeDoTConn(key, conn)
			return
		}
		_ = conn.Close()
	}

	// INVARIANT: Cold DoT probes dial a fresh TLS connection inside the timed window
	// so ColdTLS=true captures the full TCP + TLS handshake + DNS query RTT.
	sample.ColdTLS = true
	start := time.Now()
	newConn, err := client.DialContext(ctx, addr)
	if err != nil {
		sample.RTTMs = elapsedMs(start)
		sample.Error = err.Error()
		return
	}

	deadline := deadlineFromContext(ctx, p.timeout)
	_ = newConn.SetDeadline(deadline)
	resp, _, err := client.ExchangeWithConn(req, newConn)
	sample.RTTMs = elapsedMs(start)
	if err != nil {
		_ = newConn.Close()
		sample.Error = err.Error()
		return
	}

	sample.RCode = dns.RcodeToString[resp.Rcode]
	p.storeDoTConn(key, newConn)
}

func (p *Prober) storeDoTConn(key string, conn *dns.Conn) {
	p.mu.Lock()
	if existing, ok := p.dotConns[key]; ok && existing != nil {
		_ = existing.Close()
	}
	p.dotConns[key] = conn
	p.mu.Unlock()
}

func (p *Prober) probeDoH(ctx context.Context, req *dns.Msg, resolver config.Resolver, sample *ProbeSample) {
	if resolver.DoHURL == "" {
		sample.Error = fmt.Sprintf("empty DoH URL for resolver %s", resolver.Name)
		return
	}

	wire, err := req.Pack()
	if err != nil {
		sample.Error = fmt.Sprintf("pack dns query: %v", err)
		return
	}

	var coldTLS bool
	trace := &httptrace.ClientTrace{
		TLSHandshakeStart: func() {
			coldTLS = true
		},
	}
	reqCtx, cancel := context.WithTimeout(httptrace.WithClientTrace(ctx, trace), p.timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, resolver.DoHURL, bytes.NewReader(wire))
	if err != nil {
		sample.Error = fmt.Sprintf("build doh request: %v", err)
		return
	}
	httpReq.Header.Set("Content-Type", "application/dns-message")
	httpReq.Header.Set("Accept", "application/dns-message")

	start := time.Now()
	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		sample.RTTMs = elapsedMs(start)
		sample.ColdTLS = coldTLS
		sample.Error = err.Error()
		return
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	sample.RTTMs = elapsedMs(start)
	sample.ColdTLS = coldTLS
	if err != nil {
		sample.Error = fmt.Sprintf("read doh body: %v", err)
		return
	}
	if resp.StatusCode != http.StatusOK {
		sample.Error = fmt.Sprintf("doh status %d", resp.StatusCode)
		return
	}

	respMsg := new(dns.Msg)
	if err := respMsg.Unpack(body); err != nil {
		sample.Error = fmt.Sprintf("unpack doh response: %v", err)
		return
	}
	sample.RCode = dns.RcodeToString[respMsg.Rcode]
}

func buildQueryName(target config.TargetDomain) string {
	if target.Profile != config.ProfileUncached {
		return target.Domain
	}
	var buf [6]byte
	if _, err := cryptorand.Read(buf[:]); err != nil {
		return fmt.Sprintf("bench-%d.%s", time.Now().UnixNano(), target.Domain)
	}
	return fmt.Sprintf("bench-%s.%s", hex.EncodeToString(buf[:]), target.Domain)
}

func deadlineFromContext(ctx context.Context, fallback time.Duration) time.Time {
	d := time.Now().Add(fallback)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(d) {
		return ctxDeadline
	}
	return d
}

func elapsedMs(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000.0
}
