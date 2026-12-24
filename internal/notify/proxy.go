package notify

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// NewPushHTTPClient builds an *http.Client supporting optional HTTP, HTTPS, or SOCKS5
// proxies (via OASIS_PUSH_PROXY) and optional HTTP/2 negotiation for APNs.
func NewPushHTTPClient(proxyURL string, forceHTTP2 bool, timeout time.Duration) (*http.Client, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ForceAttemptHTTP2 = forceHTTP2

	trimmed := strings.TrimSpace(proxyURL)
	if trimmed != "" {
		u, err := url.Parse(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid push proxy URL: %w", err)
		}
		switch strings.ToLower(u.Scheme) {
		case "http", "https", "socks5", "socks5h":
		default:
			return nil, fmt.Errorf("unsupported push proxy scheme %q (expected http, https, or socks5)", u.Scheme)
		}
		tr.Proxy = http.ProxyURL(u)
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}, nil
}
