package probe

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	randv2 "math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/miekg/dns"
	"github.com/ye-sandbox/dnsbench/internal/config"
)

// GeoDNSSample represents a TCP/TLS route quality measurement to a resolved CDN or gaming IP.
type GeoDNSSample struct {
	Timestamp  time.Time       `json:"timestamp"`
	Resolver   string          `json:"resolver"`
	Protocol   config.Protocol `json:"protocol"`
	Domain     string          `json:"domain"`
	ResolvedIP string          `json:"resolved_ip"`
	IPFamily   string          `json:"ip_family"`
	Port       int             `json:"port"`
	TCPRTTMs   float64         `json:"tcp_rtt_ms"`
	TLSRTTMs   float64         `json:"tls_rtt_ms"`
	TotalRTTMs float64         `json:"total_rtt_ms"`
	Error      string          `json:"error,omitempty"`
}

// GeoDNSOptions configures GeoDNS/CDN endpoint probing.
type GeoDNSOptions struct {
	Port      int
	UseTLS    bool
	TLSConfig *tls.Config
}

// DefaultGeoDNSOptions returns default GeoDNS probe options (TCP+TLS on port 443).
func DefaultGeoDNSOptions() GeoDNSOptions {
	return GeoDNSOptions{
		Port:   443,
		UseTLS: true,
	}
}

type resolvedRecord struct {
	ip     string
	family string
}

type geoDNSTask struct {
	resolver config.Resolver
	protocol config.Protocol
	domain   string
}

func normalizeGeoDNSOptions(opts GeoDNSOptions) GeoDNSOptions {
	if opts.Port <= 0 {
		if opts.UseTLS {
			opts.Port = 443
		} else {
			opts.Port = 80
		}
	}
	return opts
}

// RunGeoDNSCycle probes TCP/TLS route quality for all ProfileGaming domains across resolvers.
// Each resolver is queried once per gaming domain using its primary configured protocol.
func (p *Prober) RunGeoDNSCycle(
	ctx context.Context,
	resolvers []config.Resolver,
	domains []config.TargetDomain,
	opts GeoDNSOptions,
) ([]GeoDNSSample, error) {
	var tasks []geoDNSTask
	for _, r := range resolvers {
		if len(r.Protocols) == 0 {
			continue
		}
		proto := selectPrimaryProtocol(r.Protocols)
		for _, d := range domains {
			if d.Profile != config.ProfileGaming {
				continue
			}
			tasks = append(tasks, geoDNSTask{
				resolver: r,
				protocol: proto,
				domain:   d.Domain,
			})
		}
	}

	if len(tasks) == 0 {
		return nil, nil
	}

	randv2.Shuffle(len(tasks), func(i, j int) {
		tasks[i], tasks[j] = tasks[j], tasks[i]
	})

	var samples []GeoDNSSample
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
		samples = append(samples, p.ProbeGeoDNS(ctx, task.resolver, task.protocol, task.domain, opts)...)
	}

	return samples, nil
}

func selectPrimaryProtocol(protocols []config.Protocol) config.Protocol {
	for _, proto := range protocols {
		if proto == config.ProtocolUDP {
			return proto
		}
	}
	return protocols[0]
}

// ProbeGeoDNS resolves A and AAAA records for domain via resolver/proto and measures
// TCP connect and optional TLS handshake RTT to each unique resolved IP.
func (p *Prober) ProbeGeoDNS(
	ctx context.Context,
	resolver config.Resolver,
	proto config.Protocol,
	domain string,
	opts GeoDNSOptions,
) []GeoDNSSample {
	cfg := normalizeGeoDNSOptions(opts)
	now := time.Now().UTC()

	records, err := p.resolveAddressRecords(ctx, resolver, proto, domain)
	if err != nil {
		return []GeoDNSSample{{
			Timestamp: now,
			Resolver:  resolver.Name,
			Protocol:  proto,
			Domain:    domain,
			Port:      cfg.Port,
			Error:     err.Error(),
		}}
	}

	if len(records) == 0 {
		return []GeoDNSSample{{
			Timestamp: now,
			Resolver:  resolver.Name,
			Protocol:  proto,
			Domain:    domain,
			Port:      cfg.Port,
			Error:     "no A or AAAA records returned",
		}}
	}

	samples := make([]GeoDNSSample, 0, len(records))
	for _, rec := range records {
		samples = append(samples, p.probeEndpoint(ctx, resolver.Name, proto, domain, rec, cfg))
	}
	return samples
}

func (p *Prober) probeEndpoint(
	ctx context.Context,
	resolverName string,
	proto config.Protocol,
	domain string,
	rec resolvedRecord,
	opts GeoDNSOptions,
) GeoDNSSample {
	sample := GeoDNSSample{
		Timestamp:  time.Now().UTC(),
		Resolver:   resolverName,
		Protocol:   proto,
		Domain:     domain,
		ResolvedIP: rec.ip,
		IPFamily:   rec.family,
		Port:       opts.Port,
	}

	targetAddr := net.JoinHostPort(rec.ip, strconv.Itoa(opts.Port))
	dialer := &net.Dialer{Timeout: p.timeout}

	tcpStart := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp", targetAddr)
	sample.TCPRTTMs = elapsedMs(tcpStart)
	if err != nil {
		sample.TotalRTTMs = sample.TCPRTTMs
		sample.Error = fmt.Sprintf("tcp dial %s: %v", targetAddr, err)
		return sample
	}
	defer conn.Close()

	if !opts.UseTLS {
		sample.TotalRTTMs = sample.TCPRTTMs
		return sample
	}

	tlsCfg := p.buildGeoDNSTLSConfig(domain, opts.TLSConfig)
	tlsConn := tls.Client(conn, tlsCfg)

	hsCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	tlsStart := time.Now()
	err = tlsConn.HandshakeContext(hsCtx)
	sample.TLSRTTMs = elapsedMs(tlsStart)
	sample.TotalRTTMs = sample.TCPRTTMs + sample.TLSRTTMs
	if err != nil {
		sample.Error = fmt.Sprintf("tls handshake %s: %v", targetAddr, err)
		return sample
	}

	return sample
}

func (p *Prober) buildGeoDNSTLSConfig(domain string, override *tls.Config) *tls.Config {
	var cfg *tls.Config
	switch {
	case override != nil:
		cfg = override.Clone()
	case p.baseTLS != nil:
		cfg = p.baseTLS.Clone()
	default:
		cfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if cfg.ServerName == "" {
		cfg.ServerName = strings.TrimSuffix(domain, ".")
	}
	return cfg
}

func (p *Prober) resolveAddressRecords(
	ctx context.Context,
	resolver config.Resolver,
	proto config.Protocol,
	domain string,
) ([]resolvedRecord, error) {
	seen := make(map[string]struct{})
	var records []resolvedRecord
	var errs []string

	for _, qt := range []struct {
		qtype  uint16
		family string
	}{
		{qtype: dns.TypeA, family: "A"},
		{qtype: dns.TypeAAAA, family: "AAAA"},
	} {
		resp, err := p.exchangeRecord(ctx, resolver, proto, domain, qt.qtype)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", qt.family, err))
			continue
		}
		if resp.Rcode != dns.RcodeSuccess {
			errs = append(errs, fmt.Sprintf("%s: rcode %s", qt.family, dns.RcodeToString[resp.Rcode]))
			continue
		}
		for _, ans := range resp.Answer {
			var ip net.IP
			switch rr := ans.(type) {
			case *dns.A:
				if qt.qtype == dns.TypeA {
					ip = rr.A
				}
			case *dns.AAAA:
				if qt.qtype == dns.TypeAAAA {
					ip = rr.AAAA
				}
			}
			if ip == nil {
				continue
			}
			ipStr := ip.String()
			if _, ok := seen[ipStr]; ok {
				continue
			}
			seen[ipStr] = struct{}{}
			records = append(records, resolvedRecord{ip: ipStr, family: qt.family})
		}
	}

	if len(records) == 0 && len(errs) > 0 {
		return nil, fmt.Errorf("dns resolution failed (%s)", strings.Join(errs, "; "))
	}
	return records, nil
}

func (p *Prober) exchangeRecord(
	ctx context.Context,
	resolver config.Resolver,
	proto config.Protocol,
	domain string,
	qtype uint16,
) (*dns.Msg, error) {
	req := new(dns.Msg)
	req.SetQuestion(dns.Fqdn(domain), qtype)
	req.RecursionDesired = true

	switch proto {
	case config.ProtocolUDP, config.ProtocolTCP:
		if resolver.Address == "" {
			return nil, fmt.Errorf("empty %s address for resolver %s", proto, resolver.Name)
		}
		client := &dns.Client{Net: string(proto), Timeout: p.timeout}
		resp, _, err := client.ExchangeContext(ctx, req, resolver.Address)
		return resp, err
	case config.ProtocolDoT:
		if resolver.DoTAddr == "" {
			return nil, fmt.Errorf("empty DoT address for resolver %s", resolver.Name)
		}
		tlsCfg := p.buildGeoDNSTLSConfig(resolver.DoTHost, nil)
		client := &dns.Client{Net: "tcp-tls", Timeout: p.timeout, TLSConfig: tlsCfg}
		resp, _, err := client.ExchangeContext(ctx, req, resolver.DoTAddr)
		return resp, err
	case config.ProtocolDoH:
		return p.exchangeDoHRecord(ctx, resolver, req)
	default:
		return nil, fmt.Errorf("unsupported protocol: %s", proto)
	}
}

func (p *Prober) exchangeDoHRecord(ctx context.Context, resolver config.Resolver, req *dns.Msg) (*dns.Msg, error) {
	if resolver.DoHURL == "" {
		return nil, fmt.Errorf("empty DoH URL for resolver %s", resolver.Name)
	}
	wire, err := req.Pack()
	if err != nil {
		return nil, fmt.Errorf("pack dns query: %w", err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, resolver.DoHURL, bytes.NewReader(wire))
	if err != nil {
		return nil, fmt.Errorf("build doh request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/dns-message")
	httpReq.Header.Set("Accept", "application/dns-message")

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return nil, fmt.Errorf("read doh body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("doh status %d", resp.StatusCode)
	}

	respMsg := new(dns.Msg)
	if err := respMsg.Unpack(body); err != nil {
		return nil, fmt.Errorf("unpack doh response: %w", err)
	}
	return respMsg, nil
}
