package probe

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	randv2 "math/rand/v2"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/config"
)

// HTTPSample represents an end-to-end HTTP/HTTPS page-start latency measurement
// resolved directly through a specific DNS resolver without OS DNS caching.
type HTTPSample struct {
	Timestamp  time.Time       `json:"timestamp"`
	Resolver   string          `json:"resolver"`
	Protocol   config.Protocol `json:"protocol"`
	URL        string          `json:"url"`
	Domain     string          `json:"domain"`
	ResolvedIP string          `json:"resolved_ip"`
	StatusCode int             `json:"status_code"`
	DNSMs      float64         `json:"dns_ms"`
	TCPMs      float64         `json:"tcp_ms"`
	TLSMs      float64         `json:"tls_ms"`
	TTFBMs     float64         `json:"ttfb_ms"`
	TotalMs    float64         `json:"total_ms"`
	Error      string          `json:"error,omitempty"`
}

type httpTask struct {
	resolver config.Resolver
	protocol config.Protocol
	url      string
}

// RunHTTPCycle probes end-to-end HTTP/HTTPS latency for all target URLs across resolvers.
// Each resolver is queried using its primary configured protocol.
func (p *Prober) RunHTTPCycle(
	ctx context.Context,
	resolvers []config.Resolver,
	urls []string,
) ([]HTTPSample, error) {
	var tasks []httpTask
	for _, r := range resolvers {
		if len(r.Protocols) == 0 {
			continue
		}
		proto := selectPrimaryProtocol(r.Protocols)
		for _, rawURL := range urls {
			trimmed := strings.TrimSpace(rawURL)
			if trimmed == "" {
				continue
			}
			tasks = append(tasks, httpTask{
				resolver: r,
				protocol: proto,
				url:      trimmed,
			})
		}
	}

	if len(tasks) == 0 {
		return nil, nil
	}

	randv2.Shuffle(len(tasks), func(i, j int) {
		tasks[i], tasks[j] = tasks[j], tasks[i]
	})

	samples := make([]HTTPSample, 0, len(tasks))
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
		samples = append(samples, p.ProbeHTTP(ctx, task.resolver, task.protocol, task.url))
	}

	return samples, nil
}

// ProbeHTTP resolves the URL hostname directly via the given DNS resolver (bypassing OS DNS cache)
// and measures DNS, TCP, TLS, TTFB, and total HTTP latency using a fresh connection.
func (p *Prober) ProbeHTTP(
	ctx context.Context,
	resolver config.Resolver,
	proto config.Protocol,
	targetURL string,
) HTTPSample {
	totalStart := time.Now()
	sample := HTTPSample{
		Timestamp: totalStart.UTC(),
		Resolver:  resolver.Name,
		Protocol:  proto,
		URL:       targetURL,
	}

	parsed, domain, port, err := parseHTTPTarget(targetURL)
	if err != nil {
		sample.TotalMs = elapsedMs(totalStart)
		sample.Error = err.Error()
		return sample
	}
	sample.Domain = domain

	dnsStart := time.Now()
	records, err := p.resolveAddressRecords(ctx, resolver, proto, domain)
	sample.DNSMs = elapsedMs(dnsStart)
	if err != nil {
		sample.TotalMs = elapsedMs(totalStart)
		sample.Error = err.Error()
		return sample
	}
	if len(records) == 0 {
		sample.TotalMs = elapsedMs(totalStart)
		sample.Error = "no A or AAAA records returned"
		return sample
	}

	sample.ResolvedIP = records[0].ip

	statusCode, tcpMs, tlsMs, ttfbMs, reqErr := p.executeHTTPProbe(ctx, parsed, domain, port, records[0].ip)
	sample.StatusCode = statusCode
	sample.TCPMs = tcpMs
	sample.TLSMs = tlsMs
	sample.TTFBMs = ttfbMs
	sample.TotalMs = elapsedMs(totalStart)
	if reqErr != nil {
		sample.Error = reqErr.Error()
	}

	return sample
}

func parseHTTPTarget(rawURL string) (*url.URL, string, string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, "", "", fmt.Errorf("invalid url %q: %w", rawURL, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, "", "", fmt.Errorf("unsupported url scheme %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return nil, "", "", fmt.Errorf("missing host in url %q", rawURL)
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return u, host, port, nil
}

func (p *Prober) executeHTTPProbe(
	ctx context.Context,
	target *url.URL,
	domain string,
	port string,
	resolvedIP string,
) (statusCode int, tcpMs float64, tlsMs float64, ttfbMs float64, err error) {
	statusCode, tcpMs, tlsMs, ttfbMs, err = p.doSingleHTTPRequest(ctx, http.MethodHead, target, domain, port, resolvedIP)
	if err == nil && statusCode != http.StatusMethodNotAllowed && statusCode != http.StatusNotImplemented {
		return statusCode, tcpMs, tlsMs, ttfbMs, nil
	}
	// Fall back to GET (discarding body) if HEAD is rejected by the origin server.
	if err == nil && (statusCode == http.StatusMethodNotAllowed || statusCode == http.StatusNotImplemented) {
		return p.doSingleHTTPRequest(ctx, http.MethodGet, target, domain, port, resolvedIP)
	}
	return statusCode, tcpMs, tlsMs, ttfbMs, err
}

func (p *Prober) doSingleHTTPRequest(
	ctx context.Context,
	method string,
	target *url.URL,
	domain string,
	port string,
	resolvedIP string,
) (statusCode int, tcpMs float64, tlsMs float64, ttfbMs float64, err error) {
	targetAddr := net.JoinHostPort(resolvedIP, port)
	dialer := &net.Dialer{Timeout: p.timeout}

	var tlsCfg *tls.Config
	if target.Scheme == "https" {
		tlsCfg = p.buildGeoDNSTLSConfig(domain, nil)
	}

	// INVARIANT: DisableKeepAlives ensures every probe measures a fresh TCP+TLS handshake
	// to the IP returned by the tested DNS resolver rather than reusing a pooled socket.
	transport := &http.Transport{
		DialContext: func(dialCtx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(dialCtx, "tcp", targetAddr)
		},
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: p.timeout,
		ForceAttemptHTTP2:   true,
		TLSClientConfig:     tlsCfg,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Timeout:   p.timeout,
		Transport: transport,
	}

	var connectStart time.Time
	var tlsStart time.Time
	var reqStart time.Time

	trace := &httptrace.ClientTrace{
		ConnectStart: func(_, _ string) {
			connectStart = time.Now()
		},
		ConnectDone: func(_, _ string, dialErr error) {
			if !connectStart.IsZero() {
				tcpMs = elapsedMs(connectStart)
			}
		},
		TLSHandshakeStart: func() {
			tlsStart = time.Now()
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, tlsErr error) {
			if !tlsStart.IsZero() {
				tlsMs = elapsedMs(tlsStart)
			}
		},
		GotFirstResponseByte: func() {
			if !reqStart.IsZero() {
				ttfbMs = elapsedMs(reqStart)
			}
		},
	}

	reqCtx, cancel := context.WithTimeout(httptrace.WithClientTrace(ctx, trace), p.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, method, target.String(), nil)
	if err != nil {
		return 0, tcpMs, tlsMs, ttfbMs, fmt.Errorf("build http request: %w", err)
	}

	reqStart = time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, tcpMs, tlsMs, ttfbMs, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	return resp.StatusCode, tcpMs, tlsMs, ttfbMs, nil
}
