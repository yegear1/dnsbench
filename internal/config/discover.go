package config

import (
	"bufio"
	"io"
	"net"
	"os"
	"strings"
)

var defaultResolvConfPaths = []string{
	"/run/systemd/resolve/resolv.conf",
	"/etc/resolv.conf",
}

// DiscoverISPResolver inspects system resolver files to find an upstream ISP DNS IP
// that is not a loopback/unspecified address and does not duplicate existing resolvers.
func DiscoverISPResolver(existing []Resolver) (Resolver, bool) {
	return discoverISPResolverFromFiles(defaultResolvConfPaths, existing)
}

func discoverISPResolverFromFiles(paths []string, existing []Resolver) (Resolver, bool) {
	knownIPs := make(map[string]struct{}, len(existing))
	for _, r := range existing {
		if host, _, err := net.SplitHostPort(r.Address); err == nil {
			if ip := net.ParseIP(host); ip != nil {
				knownIPs[ip.String()] = struct{}{}
			}
		}
	}

	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		ips := ParseResolvConfNameservers(f)
		_ = f.Close()

		for _, ip := range ips {
			// INVARIANT: Skip loopback/unspecified addresses (e.g., 127.0.0.53 systemd-resolved stub)
			// so probes bypass local OS caches and measure real upstream resolver latency.
			if ip.IsLoopback() || ip.IsUnspecified() {
				continue
			}
			if _, exists := knownIPs[ip.String()]; exists {
				continue
			}
			r, err := ParseCustomResolver("isp", ip.String())
			if err != nil {
				continue
			}
			return r, true
		}
	}

	return Resolver{}, false
}

// ParseResolvConfNameservers extracts valid IP addresses from `nameserver` lines in resolv.conf format.
func ParseResolvConfNameservers(r io.Reader) []net.IP {
	var ips []net.IP
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if idx := strings.IndexAny(line, "#;"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		// Strip IPv6 zone index (e.g., fe80::1%eth0) before parsing.
		addr := fields[1]
		if zoneIdx := strings.IndexByte(addr, '%'); zoneIdx >= 0 {
			addr = addr[:zoneIdx]
		}
		if ip := net.ParseIP(addr); ip != nil {
			ips = append(ips, ip)
		}
	}
	return ips
}

func hasResolverNamed(resolvers []Resolver, name string) bool {
	for _, r := range resolvers {
		if r.Name == name {
			return true
		}
	}
	return false
}
