package flights

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// ExpandTemplate performs a single-pass scan over tmpl replacing %KEY% placeholders
// from vars. Substituted values are never re-scanned, preventing double expansion.
func ExpandTemplate(tmpl string, vars map[string]string) string {
	var b strings.Builder
	b.Grow(len(tmpl))
	for i := 0; i < len(tmpl); {
		if tmpl[i] == '%' {
			end := strings.IndexByte(tmpl[i+1:], '%')
			if end >= 0 {
				key := tmpl[i+1 : i+1+end]
				if val, ok := vars[key]; ok {
					b.WriteString(val)
					i = i + 1 + end + 1
					continue
				}
			}
		}
		b.WriteByte(tmpl[i])
		i++
	}
	return b.String()
}

// ParsePoolURL parses IPv4, hostnames, IPv6 ([2001:db8::1]:3333), scheme-prefixed
// stratum URLs, and URL paths using net/url and net.SplitHostPort.
func ParsePoolURL(rawURL string) (host, port string, err error) {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return "", "", fmt.Errorf("pool url is empty")
	}
	parseTarget := s
	if !strings.Contains(s, "://") {
		parseTarget = "stratum+tcp://" + s
	}
	u, err := url.Parse(parseTarget)
	if err != nil {
		return "", "", fmt.Errorf("invalid pool url %q: %w", rawURL, err)
	}
	if u.Host == "" {
		return "", "", fmt.Errorf("pool url %q missing host", rawURL)
	}
	if strings.Contains(u.Host, ":") {
		h, p, splitErr := net.SplitHostPort(u.Host)
		if splitErr == nil {
			if h == "" {
				return "", "", fmt.Errorf("pool url %q missing host", rawURL)
			}
			return h, p, nil
		}
		// Could be bare IPv6 without port like "[::1]".
		trimmed := strings.TrimPrefix(strings.TrimSuffix(u.Host, "]"), "[")
		if net.ParseIP(trimmed) != nil {
			return trimmed, "", nil
		}
		return "", "", fmt.Errorf("invalid host:port in pool url %q: %w", rawURL, splitErr)
	}
	return u.Host, "", nil
}
