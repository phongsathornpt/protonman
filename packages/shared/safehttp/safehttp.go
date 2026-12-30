// Package safehttp constructs origin-allowlisted, DNS-pinned HTTPS clients
// that block private/loopback/metadata addresses, disable implicit proxies,
// bound redirects, and strip Authorization headers on cross-host hops.
package safehttp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// ErrNetworkDenied is returned when a URL or resolved destination IP violates policy.
var ErrNetworkDenied = errors.New("network access denied")

// Origin represents a normalized scheme://host:port allowlist entry.
type Origin struct {
	Scheme string
	Host   string
	Port   string
}

// String renders the normalized origin.
func (o Origin) String() string {
	if (o.Scheme == "https" && o.Port == "443") || (o.Scheme == "http" && o.Port == "80") || o.Port == "" {
		return o.Scheme + "://" + o.Host
	}
	return fmt.Sprintf("%s://%s:%s", o.Scheme, o.Host, o.Port)
}

// ParseOrigin validates and normalizes an http/https origin string.
func ParseOrigin(raw string) (Origin, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return Origin{}, fmt.Errorf("%w: invalid origin %q: %v", ErrNetworkDenied, raw, err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return Origin{}, fmt.Errorf("%w: unsupported origin scheme %q", ErrNetworkDenied, parsed.Scheme)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return Origin{}, fmt.Errorf("%w: origin must not include userinfo, query, or fragment", ErrNetworkDenied)
	}
	host := strings.TrimRight(strings.ToLower(parsed.Hostname()), ".")
	if host == "" {
		return Origin{}, fmt.Errorf("%w: origin missing host", ErrNetworkDenied)
	}
	port := parsed.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return Origin{Scheme: scheme, Host: host, Port: port}, nil
}

// Policy defines allowed origins and schemes for an HTTP client.
type Policy struct {
	AllowedOrigins []Origin
	AllowedSchemes []string
	AllowLocalhost bool
	ErrorPrefix    string
}

// AllowURL validates that raw uses an allowed scheme and exact allowlisted origin.
func (p Policy) AllowURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("%w: invalid URL: %v", ErrNetworkDenied, err)
	}
	if parsed.User != nil {
		return fmt.Errorf("%w: userinfo in URL is not allowed", ErrNetworkDenied)
	}
	scheme := strings.ToLower(parsed.Scheme)
	schemes := p.AllowedSchemes
	if len(schemes) == 0 {
		schemes = []string{"https"}
	}
	if !slices.Contains(schemes, scheme) {
		return fmt.Errorf("%w: scheme %q is not allowed", ErrNetworkDenied, parsed.Scheme)
	}
	host := strings.TrimRight(strings.ToLower(parsed.Hostname()), ".")
	if host == "" {
		return fmt.Errorf("%w: URL missing host", ErrNetworkDenied)
	}
	if host == "metadata.google.internal" || host == "instance-data" {
		return fmt.Errorf("%w: cloud metadata endpoint %s is blocked", ErrNetworkDenied, host)
	}
	port := parsed.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	origin := Origin{Scheme: scheme, Host: host, Port: port}
	if !slices.Contains(p.AllowedOrigins, origin) {
		return fmt.Errorf("%w: origin %s is not allowlisted", ErrNetworkDenied, origin)
	}
	return nil
}

var blockedSpecialCIDRs = func() []*net.IPNet {
	raw := []string{
		"100.64.0.0/10",
		"192.0.0.0/24",
		"198.18.0.0/15",
		"240.0.0.0/4",
		"64:ff9b::/96",
		"64:ff9b:1::/48",
		"100::/64",
	}
	out := make([]*net.IPNet, 0, len(raw))
	for _, cidr := range raw {
		_, parsed, err := net.ParseCIDR(cidr)
		if err != nil {
			panic("invalid blocked CIDR: " + cidr)
		}
		out = append(out, parsed)
	}
	return out
}()

// ValidateResolvedIPs fails closed if any resolved IP is non-public or disallowed.
func (p Policy) ValidateResolvedIPs(ips []net.IP) error {
	if len(ips) == 0 {
		return fmt.Errorf("%w: host resolved to no addresses", ErrNetworkDenied)
	}
	for _, ip := range ips {
		if err := validateDestinationIP(ip, p.AllowLocalhost); err != nil {
			return err
		}
	}
	return nil
}

func validateDestinationIP(ip net.IP, allowLocalhost bool) error {
	if ip == nil {
		return fmt.Errorf("%w: invalid destination address", ErrNetworkDenied)
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return fmt.Errorf("%w: link-local/metadata address %s is blocked", ErrNetworkDenied, ip)
	}
	if ip.IsMulticast() {
		return fmt.Errorf("%w: multicast address %s is blocked", ErrNetworkDenied, ip)
	}
	if ip.IsLoopback() {
		if allowLocalhost {
			return nil
		}
		return fmt.Errorf("%w: loopback address %s is blocked", ErrNetworkDenied, ip)
	}
	if ip.IsUnspecified() {
		return fmt.Errorf("%w: unspecified address %s is blocked", ErrNetworkDenied, ip)
	}
	if ip.Equal(net.IPv4bcast) {
		return fmt.Errorf("%w: broadcast address %s is blocked", ErrNetworkDenied, ip)
	}
	if ip.IsPrivate() {
		return fmt.Errorf("%w: private network address %s is blocked", ErrNetworkDenied, ip)
	}
	for _, blocked := range blockedSpecialCIDRs {
		if blocked.Contains(ip) {
			return fmt.Errorf("%w: reserved/non-public address %s is blocked", ErrNetworkDenied, ip)
		}
	}
	return nil
}

// ClientOptions configures an SSRF-safe HTTP client.
type ClientOptions struct {
	Policy       Policy
	Timeout      time.Duration
	MaxRedirects int
	DialContext  func(ctx context.Context, network, addr string) (net.Conn, error)
	LookupIP     func(ctx context.Context, host string) ([]net.IP, error)
}

// NewClient builds an http.Client enforcing origin allowlists, DNS IP pinning,
// disabled proxies, redirect limits, and cross-host Authorization stripping.
func NewClient(opts ClientOptions) *http.Client {
	prefix := strings.TrimSpace(opts.Policy.ErrorPrefix)
	if prefix == "" {
		prefix = "safehttp"
	}
	maxRedirects := opts.MaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = 10
	}
	dialCtx := opts.DialContext
	if dialCtx == nil {
		d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		dialCtx = d.DialContext
	}
	lookupIP := opts.LookupIP
	if lookupIP == nil {
		lookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
			return net.DefaultResolver.LookupIP(ctx, "ip", host)
		}
	}
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{}
	}
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("%s: invalid address %q: %w", prefix, addr, err)
		}
		var ips []net.IP
		if parsed := net.ParseIP(host); parsed != nil {
			ips = []net.IP{parsed}
		} else {
			ips, err = lookupIP(ctx, host)
			if err != nil {
				return nil, fmt.Errorf("%s: resolve %q: %w", prefix, host, err)
			}
		}
		if err := opts.Policy.ValidateResolvedIPs(ips); err != nil {
			return nil, err
		}
		var lastErr error
		for _, ip := range ips {
			conn, dialErr := dialCtx(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr == nil {
			lastErr = errors.New("no dialable addresses")
		}
		return nil, lastErr
	}
	return &http.Client{
		Timeout:   opts.Timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("%s: stopped after %d redirects", prefix, maxRedirects)
			}
			if err := opts.Policy.AllowURL(req.URL.String()); err != nil {
				return err
			}
			if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[len(via)-1].URL.Host) {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}
}
