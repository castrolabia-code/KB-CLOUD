package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/audit"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/system"
)

// Direct connections (ADR-0039): the user's own router forwards a port to this
// PC, so phones on mobile data reach the server with no third party in between.
// KB-CLOUD never opens the router port itself. Requests whose TCP peer is an
// Internet address are:
//   - refused while direct connections are off (a forwarded port alone is not enough);
//   - never allowed into /api/v1/admin/ (administration stays at home);
//   - allowed to sign in only to accounts with two-factor authentication.
// The peer is the real TCP address: a tunnel on this PC arrives from loopback
// and keeps its own rules (ADR-0021).

type ctxKeyInternet struct{}

// fromInternet reports whether the request's TCP peer is on the Internet.
func fromInternet(r *http.Request) bool {
	v, _ := r.Context().Value(ctxKeyInternet{}).(bool)
	return v
}

// localNets caches the networks of this PC's interfaces (an IPv6 address of
// the house is global but still local).
var localNets struct {
	mu   sync.Mutex
	nets []*net.IPNet
	at   time.Time
}

func onLocalInterfaceNet(ip net.IP) bool {
	localNets.mu.Lock()
	defer localNets.mu.Unlock()
	if time.Since(localNets.at) > time.Minute {
		localNets.nets = nil
		if addrs, err := net.InterfaceAddrs(); err == nil {
			for _, a := range addrs {
				if n, ok := a.(*net.IPNet); ok {
					localNets.nets = append(localNets.nets, n)
				}
			}
		}
		localNets.at = time.Now()
	}
	for _, n := range localNets.nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// internetPeer: the address is not loopback, private, link-local, VPN/CGNAT
// (100.64/10) or on one of this PC's own networks.
func internetPeer(remoteAddr string) bool {
	h, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		h = remoteAddr
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	switch {
	case ip.IsLoopback(), ip.IsPrivate(), ip.IsLinkLocalUnicast(), tailscaleV4.Contains(ip), tailscaleV6.Contains(ip):
		return false
	}
	return !onLocalInterfaceNet(ip)
}

func (a *API) directSettings() config.DirectConfig {
	a.remote.mu.Lock()
	defer a.remote.mu.Unlock()
	return a.Cfg.Remote.Direct
}

// directGate applies the rules above.
func (a *API) directGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !internetPeer(r.RemoteAddr) {
			next.ServeHTTP(w, r)
			return
		}
		if !a.directSettings().Enabled {
			apierr.Write(w, r, http.StatusForbidden, apierr.RemoteDirectOff, "direct connections from the Internet are turned off on this server")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/admin/") {
			apierr.Write(w, r, http.StatusForbidden, apierr.RemoteAdminLocalOnly, "administration is only available from the home network")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKeyInternet{}, true)))
	})
}

// directURL is the address phones use from outside, or "" when off.
func (a *API) directURL() string {
	d := a.directSettings()
	if !d.Enabled || d.Address == "" {
		return ""
	}
	p := d.Port
	if p == 0 {
		p = a.Cfg.Port
	}
	return fmt.Sprintf("https://%s/", net.JoinHostPort(d.Address, fmt.Sprint(p)))
}

// setDirect saves the direct-connection settings (PUT /admin/connectivity/direct).
func (a *API) setDirect(w http.ResponseWriter, r *http.Request) {
	var req config.DirectConfig
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Address = strings.TrimSpace(req.Address)
	if err := config.ValidateDirect(req); err != nil {
		code := apierr.RemoteInvalidAddress
		switch {
		case errors.Is(err, config.ErrDirectPrivate):
			code = apierr.RemotePrivateAddress
		case errors.Is(err, config.ErrDirectCGNAT):
			code = apierr.RemoteCGNAT
		}
		apierr.Write(w, r, http.StatusBadRequest, code, err.Error())
		return
	}
	a.remote.mu.Lock()
	next := *a.Cfg
	next.Remote.Direct = req
	if err := config.Save(a.Cfg.DataDir(), &next); err != nil {
		a.remote.mu.Unlock()
		apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "could not save the configuration")
		return
	}
	a.Cfg.Remote.Direct = req
	a.remote.mu.Unlock()
	_ = audit.Record(r.Context(), a.DB, audit.Entry{Actor: principal(r).User.ID, Action: "connectivity.direct_set", Target: req.Address, Success: true, RemoteIP: remoteIP(r),
		Details: map[string]any{"enabled": req.Enabled, "port": req.Port}})
	writeJSON(w, http.StatusOK, a.directView(nil))
}

// directView is the "direct" part of GET /admin/connectivity.
func (a *API) directView(firewallRule *bool) map[string]any {
	d := a.directSettings()
	p := d.Port
	if p == 0 {
		p = a.Cfg.Port
	}
	return map[string]any{
		"enabled":      d.Enabled,
		"address":      nullIfEmpty(d.Address),
		"port":         p,
		"serverPort":   a.Cfg.Port,
		"url":          nullIfEmpty(a.directURL()),
		"firewallRule": firewallRule,
	}
}

// ReadRouter is replaceable in tests.
var ReadRouter = system.ReadRouter

// routerInfo asks the home router for its Internet address (UPnP, read-only).
func (a *API) routerInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, ReadRouter(r.Context()))
}
