package downloads

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// SSRF protection (ADR-0032). The check runs when a connection is opened,
// against the address actually dialled, so a name that resolves (or later
// re-resolves) to an internal address is refused, and so is every redirect.

// BlockedError reports a destination the download centre may not reach.
type BlockedError struct{ Addr string }

func (e *BlockedError) Error() string { return "destination not allowed: " + e.Addr }

var (
	errTooManyRedirects = errors.New("too many redirects")
	errDowngrade        = errors.New("redirect from https to http refused")
	// ErrInvalidURL is a URL the download centre does not accept.
	ErrInvalidURL = errors.New("only http and https URLs without credentials are accepted")
)

// Always refused, whatever the configuration.
var alwaysBlocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved, broadcast
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64: embeds IPv4 addresses
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001:db8::/32"), // documentation
	netip.MustParsePrefix("2002::/16"),     // 6to4: embeds IPv4 addresses
	netip.MustParsePrefix("100::/64"),      // discard
}

// Local network and VPN ranges: refused unless the administrator allowed them.
var privateRanges = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT, Tailscale
}

// allowedAddr reports whether the download centre may connect to ip.
func allowedAddr(ip netip.Addr, allowPrivate bool) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return false
	}
	for _, p := range alwaysBlocked {
		if p.Contains(ip) {
			return false
		}
	}
	private := ip.IsPrivate()
	for _, p := range privateRanges {
		private = private || p.Contains(ip)
	}
	return !private || allowPrivate
}

// checkURL validates a URL given by a user: http or https, a host, no
// credentials (they would end up in the database and the logs), and no literal
// address that would be refused anyway.
func (s *Service) checkURL(raw string) (*url.URL, error) {
	if len(raw) > 2048 || strings.ContainsAny(raw, " \t\r\n") {
		return nil, ErrInvalidURL
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return nil, ErrInvalidURL
	}
	if p := u.Port(); p != "" {
		if n, err := net.LookupPort("tcp", p); err != nil || n <= 0 || n > 65535 {
			return nil, ErrInvalidURL
		}
	}
	if ip, err := netip.ParseAddr(strings.Trim(u.Hostname(), "[]")); err == nil && !s.allowed(ip) {
		return nil, &BlockedError{Addr: ip.String()}
	}
	if strings.EqualFold(u.Hostname(), "localhost") || strings.HasSuffix(strings.ToLower(u.Hostname()), ".localhost") {
		return nil, &BlockedError{Addr: u.Hostname()}
	}
	u.Fragment = ""
	return u, nil
}

func (s *Service) allowed(ip netip.Addr) bool {
	if s.allowAddr != nil {
		return s.allowAddr(ip)
	}
	return allowedAddr(ip, s.AllowPrivate)
}

// newClient builds the HTTP client of the download centre: no proxy from the
// environment (it would hide the real destination), full TLS verification,
// every dialled address checked, at most 10 redirects, never https → http.
func (s *Service) newClient() *http.Client { return safeClient(s.allowed) }

// NewSafeClient builds a client with the same protections for other services
// (update checks, ADR-0038). allowPrivate admits local-network addresses.
func NewSafeClient(allowPrivate bool) *http.Client {
	return safeClient(func(ip netip.Addr) bool { return allowedAddr(ip, allowPrivate) })
}

func safeClient(allowed func(netip.Addr) bool) *http.Client {
	dialer := &net.Dialer{
		Timeout:   20 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return &BlockedError{Addr: address}
			}
			ip, err := netip.ParseAddr(host)
			if err != nil || !allowed(ip) {
				return &BlockedError{Addr: host}
			}
			return nil
		},
	}
	tr := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   20 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          4,
		IdleConnTimeout:       60 * time.Second,
		DisableCompression:    true, // keep the exact bytes (hash, size, resume)
	}
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errTooManyRedirects
			}
			if req.URL.User != nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
				return ErrInvalidURL
			}
			if via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme == "http" {
				return errDowngrade
			}
			return nil
		},
	}
}

// blockedIn finds a BlockedError in err (dial errors are wrapped several times).
func blockedIn(err error) (*BlockedError, bool) {
	var be *BlockedError
	ok := errors.As(err, &be)
	return be, ok
}

// sleepCtx waits d or until ctx ends.
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
