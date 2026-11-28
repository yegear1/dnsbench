package config

import (
	"errors"
	"fmt"
	"net"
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
		Interval:       30 * time.Second,
		Timeout:        2 * time.Second,
		RetentionDays:  30,
		HTTPAddr:       "127.0.0.1:8080",
		StaggerSpacing: 200 * time.Millisecond,
		Resolvers:      DefaultResolvers(),
		Domains:        DefaultDomains(),
		HTTPTargets:    DefaultHTTPTargets(),
	}

	if err := cfg.applyEnv(); err != nil {
		return Config{}, err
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
	if v := strings.TrimSpace(os.Getenv("DNSBENCH_ISP_RESOLVER")); v != "" {
		r, err := ParseCustomResolver("isp", v)
		if err != nil {
			return fmt.Errorf("invalid DNSBENCH_ISP_RESOLVER %q: %w", v, err)
		}
		c.Resolvers = append(c.Resolvers, r)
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
	if len(c.Domains) == 0 {
		return errors.New("at least one target domain is required")
	}
	return nil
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
