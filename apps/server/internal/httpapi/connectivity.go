package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/buildinfo"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/identity"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/system"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/winsvc"
)

// Remote connectivity (ADR-0020, ADR-0021): what the "Conectividad remota"
// section of the panel and the Admin app shows. Read-only except for the public
// URL, which only records an address the user configured elsewhere (a tunnel);
// nothing here opens ports, changes the firewall or touches the router.

var nonceRe = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

// trustTunnelHeader: when a public URL is configured, requests that arrive from
// this PC itself (cloudflared runs here) carry the visitor's address in
// CF-Connecting-IP. Only then is that header believed (logs, throttling, devices).
var trustTunnelHeader atomic.Bool

// serverProof answers GET /server/proof?nonce=…: the identity key's signature
// over the nonce, so a client that reached the server through a proxy with a
// public certificate can still check it is the server it pinned.
func (a *API) serverProof(w http.ResponseWriter, r *http.Request) {
	nonce := r.URL.Query().Get("nonce")
	if !nonceRe.MatchString(nonce) {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, "nonce must be 16-128 characters of [A-Za-z0-9_-]")
		return
	}
	sig, err := a.ID.Prove(nonce)
	if err != nil {
		apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "could not sign")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"serverId":  a.ID.ServerID,
		"spki":      base64.StdEncoding.EncodeToString(a.ID.Cert.RawSubjectPublicKeyInfo),
		"signature": base64.StdEncoding.EncodeToString(sig),
	})
}

// RemoteCheck is the result of reaching the public URL from this PC.
type RemoteCheck struct {
	Status    string  `json:"status"` // ok | error
	Error     *string `json:"error"`  // stable reason: dns, connect, tls, http, not_this_server, invalid_response
	Detail    *string `json:"detail"`
	CheckedAt string  `json:"checkedAt"`
}

// Diagnostic is one line of the connectivity diagnosis.
type Diagnostic struct {
	ID     string  `json:"id"`
	Status string  `json:"status"` // ok | warn | error | info
	Key    string  `json:"key"`    // i18n key of the message
	Detail *string `json:"detail"`
}

// Device is an active session and the way it last reached the server.
type Device struct {
	SessionID  string  `json:"sessionId"`
	Username   string  `json:"username"`
	DeviceName string  `json:"deviceName"`
	DeviceKind string  `json:"deviceKind"`
	LastUsedAt string  `json:"lastUsedAt"`
	LastIP     *string `json:"lastIp"`
	Via        string  `json:"via"` // local | lan | vpn | internet | unknown
	Recent     bool    `json:"recent"`
}

type connState struct {
	mu        sync.Mutex
	lastCheck *RemoteCheck
	publicURL string // copy of Cfg.Remote.PublicURL, read under mu
}

// SyncRemote applies the configured public URL (startup and after changes).
func (a *API) SyncRemote() {
	a.remote.mu.Lock()
	a.remote.publicURL = a.Cfg.Remote.PublicURL
	a.remote.mu.Unlock()
	trustTunnelHeader.Store(a.Cfg.Remote.PublicURL != "")
}

func (a *API) publicURL() string {
	a.remote.mu.Lock()
	defer a.remote.mu.Unlock()
	return a.remote.publicURL
}

func (a *API) connectivity(w http.ResponseWriter, r *http.Request) {
	fresh := r.URL.Query().Get("refresh") == "1"
	acc := system.ReadAccess(r.Context(), a.Cfg.ListenAddress, a.Cfg.Port, winsvc.DisplayName, winsvc.VPNRuleName, winsvc.InternetRuleName, fresh)
	ts := system.ReadTailscale(r.Context(), fresh)
	devices, err := a.devices(r.Context())
	if err != nil {
		apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "could not list devices")
		return
	}
	a.remote.mu.Lock()
	check := a.remote.lastCheck
	a.remote.mu.Unlock()
	public := a.publicURL()
	var publicPtr *string
	if public != "" {
		publicPtr = &public
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"server": map[string]any{
			"serverId":          a.ID.ServerID,
			"serverName":        a.Cfg.ServerName,
			"version":           buildinfo.Version,
			"uptimeS":           int64(time.Since(a.Started).Seconds()),
			"port":              a.Cfg.Port,
			"fingerprint":       a.ID.Fingerprint,
			"certificateExpiry": a.ID.Cert.NotAfter.UTC().Format(time.RFC3339),
		},
		"lan":         map[string]any{"addresses": acc.Addresses, "allAddresses": acc.AllAddresses, "firewallRule": acc.FirewallRule},
		"vpn":         map[string]any{"addresses": acc.VPNAddresses, "firewallRule": acc.VPNFirewallRule, "tailscale": ts},
		"remote":      map[string]any{"publicUrl": publicPtr, "lastCheck": check},
		"direct":      a.directView(acc.InternetFirewallRule),
		"devices":     devices,
		"diagnostics": a.diagnose(acc, ts, check),
		"pairingLink": a.pairingLink(acc, ts),
	})
}

// pairingLink lists every address of the server with its name, id and key
// fingerprint, for a QR code or to paste into a client. No secret: a device
// still needs a user and password (and 2FA if enabled) to get in.
func (a *API) pairingLink(acc system.Access, ts system.Tailscale) string {
	q := url.Values{}
	q.Set("v", "1")
	q.Set("id", a.ID.ServerID)
	q.Set("n", a.Cfg.ServerName)
	q.Set("fp", a.ID.Fingerprint)
	seen := map[string]bool{}
	add := func(u string) {
		if u != "" && !seen[u] {
			seen[u] = true
			q.Add("u", u)
		}
	}
	for _, x := range acc.Addresses {
		add(x.URL)
	}
	if ts.DNSName != nil {
		add(fmt.Sprintf("https://%s/", net.JoinHostPort(*ts.DNSName, fmt.Sprint(a.Cfg.Port))))
	}
	for _, x := range acc.VPNAddresses {
		add(x.URL)
	}
	add(a.directURL())
	if p := a.publicURL(); p != "" {
		add(strings.TrimSuffix(p, "/") + "/")
	}
	return "kbcloud://add?" + q.Encode()
}

func ptr(s string) *string { return &s }

func (a *API) diagnose(acc system.Access, ts system.Tailscale, check *RemoteCheck) []Diagnostic {
	d := []Diagnostic{}
	add := func(id, status, key string, detail *string) {
		d = append(d, Diagnostic{ID: id, Status: status, Key: key, Detail: detail})
	}
	if !acc.AllAddresses {
		add("listener", "warn", "connectivity.diag.listenerLocal", ptr(a.Cfg.ListenAddress))
	} else {
		add("listener", "ok", "connectivity.diag.listenerAll", nil)
	}
	switch {
	case acc.FirewallRule == nil:
		add("lanFirewall", "info", "connectivity.diag.firewallUnknown", nil)
	case *acc.FirewallRule:
		add("lanFirewall", "ok", "connectivity.diag.lanFirewallOk", nil)
	default:
		add("lanFirewall", "warn", "connectivity.diag.lanFirewallMissing", nil)
	}
	for _, x := range acc.Addresses {
		if x.Network != nil && x.Network.Category == "public" {
			add("publicNetwork", "warn", "connectivity.diag.publicNetwork", ptr(x.Network.Name))
		}
	}
	switch {
	case !ts.Installed:
		add("tailscale", "info", "connectivity.diag.tailscaleMissing", nil)
	case ts.BackendState == nil:
		if len(acc.VPNAddresses) > 0 {
			add("tailscale", "ok", "connectivity.diag.tailscaleAddress", nil)
		} else {
			add("tailscale", "warn", "connectivity.diag.tailscaleUnknown", nil)
		}
	case *ts.BackendState == "Running":
		add("tailscale", "ok", "connectivity.diag.tailscaleRunning", ts.DNSName)
	case *ts.BackendState == "NeedsLogin" || *ts.BackendState == "NeedsMachineAuth":
		add("tailscale", "error", "connectivity.diag.tailscaleLogin", ts.BackendState)
	default:
		add("tailscale", "error", "connectivity.diag.tailscaleStopped", ts.BackendState)
	}
	if len(acc.VPNAddresses) > 0 {
		switch {
		case acc.VPNFirewallRule == nil:
			add("vpnFirewall", "info", "connectivity.diag.firewallUnknown", nil)
		case *acc.VPNFirewallRule:
			add("vpnFirewall", "ok", "connectivity.diag.vpnFirewallOk", nil)
		default:
			add("vpnFirewall", "error", "connectivity.diag.vpnFirewallMissing", nil)
		}
	}
	pub := a.publicURL()
	switch {
	case pub == "":
		add("publicUrl", "info", "connectivity.diag.publicUrlNone", nil)
	case check == nil:
		add("publicUrl", "info", "connectivity.diag.publicUrlUnchecked", nil)
	case check.Status == "ok":
		add("publicUrl", "ok", "connectivity.diag.publicUrlOk", nil)
	default:
		add("publicUrl", "error", "connectivity.diag.publicUrl."+*check.Error, check.Detail)
	}
	direct := a.directSettings()
	if direct.Enabled {
		add("direct", "ok", "connectivity.diag.directOn", ptr(a.directURL()))
		switch {
		case acc.InternetFirewallRule == nil:
			add("directFirewall", "info", "connectivity.diag.firewallUnknown", nil)
		case *acc.InternetFirewallRule:
			add("directFirewall", "ok", "connectivity.diag.directFirewallOk", nil)
		default:
			add("directFirewall", "error", "connectivity.diag.directFirewallMissing", nil)
		}
	}
	if len(acc.VPNAddresses) == 0 && pub == "" && !direct.Enabled {
		add("remote", "warn", "connectivity.diag.noRemote", nil)
	}
	if left := time.Until(a.ID.Cert.NotAfter); left < identity.RenewBefore {
		add("certificate", "warn", "connectivity.diag.certExpiring", ptr(a.ID.Cert.NotAfter.UTC().Format(time.RFC3339)))
	}
	return d
}

var (
	tailscaleV4 = mustCIDR("100.64.0.0/10")
	tailscaleV6 = mustCIDR("fd7a:115c:a1e0::/48")
)

func mustCIDR(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return n
}

// classifyIP tells how a device reached the server, from its last address.
func classifyIP(s *string) string {
	if s == nil {
		return "unknown"
	}
	ip := net.ParseIP(*s)
	switch {
	case ip == nil:
		return "unknown"
	case ip.IsLoopback():
		return "local"
	case tailscaleV4.Contains(ip) || tailscaleV6.Contains(ip):
		return "vpn"
	case ip.IsPrivate() || ip.IsLinkLocalUnicast():
		return "lan"
	default:
		return "internet"
	}
}

func (a *API) devices(ctx context.Context) ([]Device, error) {
	sessions, err := a.Auth.ListSessions(ctx, "", "")
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	rows, err := a.DB.QueryContext(ctx, `SELECT id, username FROM users`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, n string
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return nil, err
		}
		names[id] = n
	}
	rows.Close()
	out := []Device{}
	for _, s := range sessions {
		recent := false
		if t, err := time.Parse(time.RFC3339, s.LastUsedAt); err == nil {
			recent = time.Since(t) < 30*time.Minute
		}
		out = append(out, Device{SessionID: s.ID, Username: names[s.UserID], DeviceName: s.DeviceName, DeviceKind: s.DeviceKind,
			LastUsedAt: s.LastUsedAt, LastIP: s.LastIP, Via: classifyIP(s.LastIP), Recent: recent})
	}
	return out, nil
}

// setPublicURL records the public HTTPS address of a tunnel the user set up.
func (a *API) setPublicURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PublicURL string `json:"publicUrl"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	u := strings.TrimSpace(req.PublicURL)
	if err := config.ValidatePublicURL(u); err != nil {
		apierr.Write(w, r, http.StatusBadRequest, apierr.BadRequest, err.Error())
		return
	}
	if u != "" {
		u = strings.TrimSuffix(u, "/")
	}
	a.remote.mu.Lock()
	next := *a.Cfg
	next.Remote.PublicURL = u
	if err := config.Save(a.Cfg.DataDir(), &next); err != nil {
		a.remote.mu.Unlock()
		apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "could not save the configuration")
		return
	}
	a.Cfg.Remote.PublicURL = u // later saves of other settings start from this
	a.remote.publicURL, a.remote.lastCheck = u, nil
	a.remote.mu.Unlock()
	trustTunnelHeader.Store(u != "")
	_ = audit.Record(r.Context(), a.DB, audit.Entry{Actor: principal(r).User.ID, Action: "connectivity.public_url_set", Target: u, Success: true, RemoteIP: remoteIP(r)})
	writeJSON(w, http.StatusOK, map[string]any{"publicUrl": nullIfEmpty(u)})
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ProbePublicURL fetches <publicUrl>/api/v1/server/proof with the system's
// certificate authorities (normal TLS validation) and checks that the answer
// is signed by this server's key: the domain really leads here.
// PublicURLTransport overrides the transport of that check (tests); nil = default.
var PublicURLTransport http.RoundTripper

var ProbePublicURL = func(ctx context.Context, publicURL string, id *identity.Identity) RemoteCheck {
	res := RemoteCheck{Status: "error", CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	fail := func(reason string, err error) RemoteCheck {
		res.Error = &reason
		if err != nil {
			d := err.Error()
			res.Detail = &d
		}
		return res
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	nonce := base64.RawURLEncoding.EncodeToString(b)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(publicURL, "/")+"/api/v1/server/proof?nonce="+nonce, nil)
	if err != nil {
		return fail("invalid_response", err)
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second, Transport: PublicURLTransport}).Do(req)
	if err != nil {
		var dnsErr *net.DNSError
		switch {
		case errors.As(err, &dnsErr):
			return fail("dns", err)
		case strings.Contains(err.Error(), "certificate") || strings.Contains(err.Error(), "tls"):
			return fail("tls", err)
		default:
			return fail("connect", err)
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fail("http", fmt.Errorf("HTTP %d", resp.StatusCode))
	}
	var p struct{ ServerID, Spki, Signature string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&p); err != nil {
		return fail("invalid_response", err)
	}
	spki, err1 := base64.StdEncoding.DecodeString(p.Spki)
	sig, err2 := base64.StdEncoding.DecodeString(p.Signature)
	if err1 != nil || err2 != nil || p.ServerID != id.ServerID || !identity.VerifyProof(spki, id.Fingerprint, id.ServerID, nonce, sig) {
		return fail("not_this_server", nil)
	}
	res.Status = "ok"
	return res
}

func (a *API) checkPublicURL(w http.ResponseWriter, r *http.Request) {
	u := a.publicURL()
	if u == "" {
		apierr.Write(w, r, http.StatusConflict, apierr.Conflict, "no public URL configured")
		return
	}
	c := ProbePublicURL(r.Context(), u, a.ID)
	a.remote.mu.Lock()
	a.remote.lastCheck = &c
	a.remote.mu.Unlock()
	writeJSON(w, http.StatusOK, c)
}
