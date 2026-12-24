package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

// HTTPClientOptions configures an SSRF-safe HTTP client built from NetworkPolicy.
type HTTPClientOptions struct {
	Policy         NetworkPolicy
	Timeout        time.Duration
	AllowedSchemes []string
	ErrorPrefix    string
	MaxRedirects   int
	Dialer         *net.Dialer
	DialContext    func(ctx context.Context, network, addr string) (net.Conn, error)
	LookupIP       func(ctx context.Context, host string) ([]net.IP, error)
}

// NewHTTPClient builds an HTTP client that disables proxies, validates every
// redirect against Policy and AllowedSchemes, and resolves/pins concrete IP
// addresses against Policy before dialing.
func NewHTTPClient(opts HTTPClientOptions) *http.Client {
	schemes := opts.AllowedSchemes
	if len(schemes) == 0 {
		schemes = []string{"http", "https"}
	}
	prefix := strings.TrimSpace(opts.ErrorPrefix)
	if prefix == "" {
		prefix = "net"
	}
	maxRedirects := opts.MaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = 10
	}
	dialCtx := opts.DialContext
	if dialCtx == nil {
		d := opts.Dialer
		if d == nil {
			d = &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		}
		dialCtx = d.DialContext
	}
	transport := NewSafeTransport(opts.Policy, dialCtx, opts.LookupIP, prefix)
	return &http.Client{
		Timeout:   opts.Timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("%s: stopped after %d redirects", prefix, maxRedirects)
			}
			if !slices.Contains(schemes, strings.ToLower(req.URL.Scheme)) {
				return fmt.Errorf("%s: unsupported redirect scheme %q", prefix, req.URL.Scheme)
			}
			if err := opts.Policy.AllowURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
}

// NewSafeTransport clones http.DefaultTransport, disables proxy auto-use, and
// validates resolved destination IPs against policy before dialing.
func NewSafeTransport(policy NetworkPolicy, dialContext func(ctx context.Context, network, addr string) (net.Conn, error), lookupIP func(ctx context.Context, host string) ([]net.IP, error), errPrefix string) *http.Transport {
	if dialContext == nil {
		dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		dialContext = dialer.DialContext
	}
	if lookupIP == nil {
		lookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
			return net.DefaultResolver.LookupIP(ctx, "ip", host)
		}
	}
	base, ok := http.DefaultTransport.(*http.Transport)
	var transport *http.Transport
	if ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{}
	}
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("%s: invalid address %q: %w", errPrefix, addr, err)
		}
		var ips []net.IP
		if parsed := net.ParseIP(host); parsed != nil {
			ips = []net.IP{parsed}
		} else {
			ips, err = lookupIP(ctx, host)
			if err != nil {
				return nil, fmt.Errorf("%s: resolve %q: %w", errPrefix, host, err)
			}
		}
		if err := policy.ValidateResolvedAddresses(ips); err != nil {
			return nil, err
		}
		var lastErr error
		for _, ip := range ips {
			conn, dialErr := dialContext(ctx, network, net.JoinHostPort(ip.String(), port))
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
	return transport
}
