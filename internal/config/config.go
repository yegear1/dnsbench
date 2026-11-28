package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Protocol represents a DNS transport protocol supported by dnsbench.
type Protocol string

const (
	ProtocolUDP Protocol = "udp"
	ProtocolTCP Protocol = "tcp"
	ProtocolDoT Protocol = "dot"
	ProtocolDoH Protocol = "doh"
)

// DomainProfile categorizes test domains by caching and routing behavior.
type DomainProfile string

const (
	ProfileCached   DomainProfile = "cached"
	ProfileUncached DomainProfile = "uncached"
	ProfileGaming   DomainProfile = "gaming"
)

// Resolver defines a target DNS resolver and its supported transport endpoints.
type Resolver struct {
	Name      string     `json:"name"`
	Address   string     `json:"address"` // IP:port for UDP/TCP (e.g. "1.1.1.1:53")
	DoTAddr   string     `json:"dot_addr,omitempty"`
	DoTHost   string     `json:"dot_host,omitempty"`
	DoHURL    string     `json:"doh_url,omitempty"`
	Protocols []Protocol `json:"protocols"`
	IsCustom  bool       `json:"is_custom,omitempty"`
}

// TargetDomain defines a domain and profile to query during probe cycles.
type TargetDomain struct {
	Domain  string        `json:"domain"`
	Profile DomainProfile `json:"profile"`
}

// Config holds runtime configuration for the dnsbench probe engine and store.
type Config struct {
	DBPath         string         `json:"db_path"`
	Interval       time.Duration  `json:"interval"`
	Timeout        time.Duration  `json:"timeout"`
	RetentionDays  int            `json:"retention_days"`
	HTTPAddr       string         `json:"http_addr"`
	StaggerSpacing time.Duration  `json:"stagger_spacing"`
	Resolvers      []Resolver     `json:"resolvers"`
	Domains        []TargetDomain `json:"domains"`
	HTTPTargets    []string       `json:"http_targets"`
}

// DefaultConfig returns a Config populated with defaults and environment overrides.
func DefaultConfig() (Config, error) {
	cfg := Config{
		DBPath:         "./data/dnsbench.db",
		Interval:       2 * time.Minute,
		Timeout:        2 * time.Second,
		RetentionDays:  14,
		HTTPAddr:       "127.0.0.1:8080",
		StaggerSpacing: 200 * time.Millisecond,
		Resolvers:      DefaultResolvers(),
		Domains:        DefaultDomains(),
		HTTPTargets:    DefaultHTTPTargets(),
	}

	if err := cfg.applyEnv(); err != nil {
		return Config{}, err
	}
	if strings.TrimSpace(os.Getenv("DNSBENCH_RESOLVERS_FILE")) == "" && !hasResolverNamed(cfg.Resolvers, "isp") {
		if isp, ok := DiscoverISPResolver(cfg.Resolvers); ok {
			cfg.Resolvers = append(cfg.Resolvers, isp)
		}
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) applyEnv() error {
	if v := strings.TrimSpace(os.Getenv("DNSBENCH_DB_PATH")); v != "" {
		c.DBPath = v
	}
	if v := strings.TrimSpace(os.Getenv("DNSBENCH_INTERVAL")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return fmt.Errorf("invalid DNSBENCH_INTERVAL %q: %w", v, err)
		}
		c.Interval = d
	}
	if v := strings.TrimSpace(os.Getenv("DNSBENCH_TIMEOUT")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return fmt.Errorf("invalid DNSBENCH_TIMEOUT %q: %w", v, err)
		}
		c.Timeout = d
	}
	if v := strings.TrimSpace(os.Getenv("DNSBENCH_RETENTION_DAYS")); v != "" {
		days, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid DNSBENCH_RETENTION_DAYS %q: %w", v, err)
		}
		c.RetentionDays = days
	}
	if v := strings.TrimSpace(os.Getenv("DNSBENCH_HTTP_ADDR")); v != "" {
		c.HTTPAddr = v
	}
	if v := strings.TrimSpace(os.Getenv("DNSBENCH_RESOLVERS_FILE")); v != "" {
		resolvers, err := LoadResolversFile(v)
		if err != nil {
			return fmt.Errorf("invalid DNSBENCH_RESOLVERS_FILE %q: %w", v, err)
		}
		c.Resolvers = resolvers
	}
	if v := strings.TrimSpace(os.Getenv("DNSBENCH_RESOLVERS")); v != "" {
		for _, item := range strings.Split(v, ",") {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				continue
			}
			r, err := ParseCustomResolverSpec(trimmed)
			if err != nil {
				return fmt.Errorf("invalid DNSBENCH_RESOLVERS entry %q: %w", trimmed, err)
			}
			c.Resolvers = ReplaceOrAppendResolver(c.Resolvers, r)
		}
	}
	if v := strings.TrimSpace(os.Getenv("DNSBENCH_ISP_RESOLVER")); v != "" {
		r, err := ParseCustomResolver("isp", v)
		if err != nil {
			return fmt.Errorf("invalid DNSBENCH_ISP_RESOLVER %q: %w", v, err)
		}
		c.Resolvers = ReplaceOrAppendResolver(c.Resolvers, r)
	}
	return nil
}

// Validate checks that all required configuration fields and bounds are valid.
func (c Config) Validate() error {
	if strings.TrimSpace(c.DBPath) == "" {
		return errors.New("db_path must not be empty")
	}
	if c.Interval <= 0 {
		return errors.New("interval must be positive")
	}
	if c.Timeout <= 0 {
		return errors.New("timeout must be positive")
	}
	if c.RetentionDays < 1 {
		return errors.New("retention_days must be >= 1")
	}
	if c.StaggerSpacing < 0 {
		return errors.New("stagger_spacing must be >= 0")
	}
	if len(c.Resolvers) == 0 {
		return errors.New("at least one resolver is required")
	}
	for _, r := range c.Resolvers {
		if err := ValidateResolver(r); err != nil {
			return err
		}
	}
	if len(c.Domains) == 0 {
		return errors.New("at least one target domain is required")
	}
	return nil
}

// ValidateResolver checks that a resolver has a name, protocols, and matching endpoints.
func ValidateResolver(r Resolver) error {
	if strings.TrimSpace(r.Name) == "" {
		return errors.New("resolver name must not be empty")
	}
	if len(r.Protocols) == 0 {
		return fmt.Errorf("resolver %q must configure at least one protocol", r.Name)
	}
	for _, proto := range r.Protocols {
		switch proto {
		case ProtocolUDP, ProtocolTCP:
			if strings.TrimSpace(r.Address) == "" {
				return fmt.Errorf("resolver %q missing address for %s", r.Name, proto)
			}
		case ProtocolDoT:
			if strings.TrimSpace(r.DoTAddr) == "" {
				return fmt.Errorf("resolver %q missing dot_addr for dot", r.Name)
			}
		case ProtocolDoH:
			if strings.TrimSpace(r.DoHURL) == "" {
				return fmt.Errorf("resolver %q missing doh_url for doh", r.Name)
			}
		default:
			return fmt.Errorf("resolver %q has unsupported protocol %q", r.Name, proto)
		}
	}
	return nil
}

// ParseCustomResolverSpec parses `[name=]ip[:port]` or `[name=]https://...` into a Resolver.
func ParseCustomResolverSpec(spec string) (Resolver, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return Resolver{}, errors.New("resolver spec must not be empty")
	}
	name := ""
	target := trimmed
	if eqIdx := strings.IndexByte(trimmed, '='); eqIdx >= 0 {
		name = strings.TrimSpace(trimmed[:eqIdx])
		target = strings.TrimSpace(trimmed[eqIdx+1:])
		if name == "" || target == "" {
			return Resolver{}, fmt.Errorf("invalid resolver spec %q: expected name=target", spec)
		}
	}
	if strings.HasPrefix(target, "https://") {
		u, err := url.ParseRequestURI(target)
		if err != nil || u.Host == "" {
			return Resolver{}, fmt.Errorf("invalid DoH URL %q", target)
		}
		if name == "" {
			name = u.Hostname()
		}
		return Resolver{
			Name:      name,
			DoHURL:    target,
			Protocols: []Protocol{ProtocolDoH},
			IsCustom:  true,
		}, nil
	}
	if name == "" {
		name = target
	}
	return ParseCustomResolver(name, target)
}

// LoadResolversFile reads and validates a JSON array of Resolver definitions from disk.
func LoadResolversFile(path string) ([]Resolver, error) {
	data, err := os.ReadFile(strings.TrimSpace(path))
	if err != nil {
		return nil, err
	}
	var resolvers []Resolver
	if err := json.Unmarshal(data, &resolvers); err != nil {
		return nil, fmt.Errorf("parse resolvers JSON: %w", err)
	}
	if len(resolvers) == 0 {
		return nil, errors.New("resolvers file must contain at least one resolver")
	}
	for i := range resolvers {
		resolvers[i].IsCustom = true
		if err := ValidateResolver(resolvers[i]); err != nil {
			return nil, err
		}
	}
	return resolvers, nil
}

// ReplaceOrAppendResolver replaces an existing resolver with the same name or appends it.
func ReplaceOrAppendResolver(resolvers []Resolver, target Resolver) []Resolver {
	for i, r := range resolvers {
		if r.Name == target.Name {
			resolvers[i] = target
			return resolvers
		}
	}
	return append(resolvers, target)
}

// ParseCustomResolver builds a UDP/TCP resolver from an IP or host:port string.
func ParseCustomResolver(name string, addr string) (Resolver, error) {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return Resolver{}, errors.New("resolver address must not be empty")
	}
	if _, _, err := net.SplitHostPort(trimmed); err != nil {
		if ip := net.ParseIP(trimmed); ip != nil {
			trimmed = net.JoinHostPort(ip.String(), "53")
		} else {
			return Resolver{}, fmt.Errorf("invalid resolver address %q: %w", addr, err)
		}
	}
	return Resolver{
		Name:      name,
		Address:   trimmed,
		Protocols: []Protocol{ProtocolUDP, ProtocolTCP},
		IsCustom:  true,
	}, nil
}

// DefaultResolvers returns the built-in public DNS resolvers.
func DefaultResolvers() []Resolver {
	return []Resolver{
		{
			Name:      "cloudflare",
			Address:   "1.1.1.1:53",
			DoTAddr:   "1.1.1.1:853",
			DoTHost:   "cloudflare-dns.com",
			DoHURL:    "https://1.1.1.1/dns-query",
			Protocols: []Protocol{ProtocolUDP, ProtocolTCP, ProtocolDoT, ProtocolDoH},
		},
		{
			Name:      "google",
			Address:   "8.8.8.8:53",
			DoTAddr:   "8.8.8.8:853",
			DoTHost:   "dns.google",
			DoHURL:    "https://8.8.8.8/dns-query",
			Protocols: []Protocol{ProtocolUDP, ProtocolTCP, ProtocolDoT, ProtocolDoH},
		},
		{
			Name:      "quad9",
			Address:   "9.9.9.9:53",
			DoTAddr:   "9.9.9.9:853",
			DoTHost:   "dns.quad9.net",
			DoHURL:    "https://9.9.9.9:5053/dns-query",
			Protocols: []Protocol{ProtocolUDP, ProtocolTCP, ProtocolDoT, ProtocolDoH},
		},
		{
			Name:      "quad9-ecs",
			Address:   "9.9.9.11:53",
			DoTAddr:   "9.9.9.11:853",
			DoTHost:   "dns11.quad9.net",
			DoHURL:    "https://dns11.quad9.net/dns-query",
			Protocols: []Protocol{ProtocolUDP, ProtocolTCP, ProtocolDoT, ProtocolDoH},
		},
		{
			Name:      "opendns",
			Address:   "208.67.222.222:53",
			DoHURL:    "https://doh.opendns.com/dns-query",
			Protocols: []Protocol{ProtocolUDP, ProtocolTCP, ProtocolDoH},
		},
		{
			Name:      "controld",
			Address:   "76.76.2.0:53",
			DoTAddr:   "76.76.2.0:853",
			DoTHost:   "p0.freedns.controld.com",
			DoHURL:    "https://freedns.controld.com/p0",
			Protocols: []Protocol{ProtocolUDP, ProtocolTCP, ProtocolDoT, ProtocolDoH},
		},
		{
			Name:      "nextdns",
			Address:   "45.90.28.0:53",
			DoTAddr:   "45.90.28.0:853",
			DoTHost:   "dns.nextdns.io",
			DoHURL:    "https://dns.nextdns.io",
			Protocols: []Protocol{ProtocolUDP, ProtocolTCP, ProtocolDoT, ProtocolDoH},
		},
		{
			Name:      "adguard",
			Address:   "94.140.14.14:53",
			DoTAddr:   "94.140.14.14:853",
			DoTHost:   "dns.adguard-dns.com",
			DoHURL:    "https://dns.adguard-dns.com/dns-query",
			Protocols: []Protocol{ProtocolUDP, ProtocolTCP, ProtocolDoT, ProtocolDoH},
		},
	}
}

// DefaultDomains returns representative domains across cached, uncached, and gaming/CDN profiles.
func DefaultDomains() []TargetDomain {
	return []TargetDomain{
		{Domain: "cloudflare.com", Profile: ProfileCached},
		{Domain: "google.com", Profile: ProfileCached},
		{Domain: "example.com", Profile: ProfileUncached},
		{Domain: "leagueoflegends.com", Profile: ProfileGaming},
		{Domain: "steampowered.com", Profile: ProfileGaming},
	}
}

// DefaultHTTPTargets returns representative HTTPS URLs for end-to-end HTTP probing.
func DefaultHTTPTargets() []string {
	return []string{
		"https://www.cloudflare.com/",
		"https://www.google.com/",
		"https://example.com/",
	}
}
