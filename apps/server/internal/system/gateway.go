package system

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Router public address (ADR-0039). The home router is asked for its own
// Internet address through UPnP IGD (GetExternalIPAddress): a read-only query
// on the local network, no outside service involved. Nothing is changed on
// the router: no port mapping is ever requested.

// RouterInfo is what the router answered. Address is nil when the router does
// not answer UPnP (many have it off): then the user reads the address on the
// router's status page.
type RouterInfo struct {
	Address *string `json:"address"` // the router's WAN address
	Kind    string  `json:"kind"`    // public | cgnat | private | unknown
	Model   *string `json:"model"`
	Error   *string `json:"error"` // no_answer | unsupported | invalid
}

var errNoAnswer = errors.New("no_answer")

// ReadRouter asks the router of the local network for its Internet address.
func ReadRouter(ctx context.Context) RouterInfo {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	res := RouterInfo{Kind: "unknown"}
	fail := func(reason string) RouterInfo { res.Error = &reason; return res }
	loc, err := ssdpDiscover(ctx)
	if err != nil {
		return fail("no_answer")
	}
	control, service, model, err := igdControl(ctx, loc)
	if model != "" {
		res.Model = &model
	}
	if err != nil {
		return fail("unsupported")
	}
	ip, err := externalIP(ctx, control, service)
	if err != nil {
		return fail("invalid")
	}
	s := ip.String()
	res.Address = &s
	res.Kind = ClassifyWAN(ip)
	return res
}

// ClassifyWAN tells whether a router's WAN address can receive connections.
func ClassifyWAN(ip netip.Addr) string {
	ip = ip.Unmap()
	switch {
	case netip.MustParsePrefix("100.64.0.0/10").Contains(ip):
		return "cgnat"
	case ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified():
		return "private" // another router in front of this one (double NAT)
	}
	return "public"
}

// localHTTP only lets the UPnP client talk to devices of the home network.
var localHTTP = &http.Client{
	Timeout: 4 * time.Second,
	Transport: &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			h, _, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ip, err := netip.ParseAddr(h)
			if err != nil || !ip.Unmap().IsPrivate() {
				return nil, fmt.Errorf("refusing non-local UPnP address %q", h)
			}
			return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, addr)
		},
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func ssdpDiscover(ctx context.Context) (string, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return "", err
	}
	defer conn.Close()
	dl, ok := ctx.Deadline()
	if !ok || time.Until(dl) > 3*time.Second {
		dl = time.Now().Add(3 * time.Second)
	}
	_ = conn.SetDeadline(dl)
	dst := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	for _, st := range []string{"urn:schemas-upnp-org:device:InternetGatewayDevice:1", "urn:schemas-upnp-org:device:InternetGatewayDevice:2"} {
		msg := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: " + st + "\r\n\r\n"
		if _, err := conn.WriteToUDP([]byte(msg), dst); err != nil {
			return "", err
		}
	}
	buf := make([]byte, 2048)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			return "", errNoAnswer
		}
		if fa, ok := netip.AddrFromSlice(from.IP); !ok || !fa.Unmap().IsPrivate() {
			continue
		}
		resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(buf[:n])), nil)
		if err != nil {
			continue
		}
		loc := resp.Header.Get("Location")
		u, err := url.Parse(loc)
		if err != nil || u.Scheme != "http" {
			continue
		}
		return loc, nil
	}
}

type upnpDevice struct {
	DeviceType string       `xml:"deviceType"`
	ModelName  string       `xml:"modelName"`
	Services   []upnpSvc    `xml:"serviceList>service"`
	Devices    []upnpDevice `xml:"deviceList>device"`
}

type upnpSvc struct {
	ServiceType string `xml:"serviceType"`
	ControlURL  string `xml:"controlURL"`
}

func igdControl(ctx context.Context, location string) (control, service, model string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return "", "", "", err
	}
	resp, err := localHTTP.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	var root struct {
		Device upnpDevice `xml:"device"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&root); err != nil {
		return "", "", "", err
	}
	model = root.Device.ModelName
	var walk func(d upnpDevice) *upnpSvc
	walk = func(d upnpDevice) *upnpSvc {
		for i, s := range d.Services {
			if strings.Contains(s.ServiceType, ":WANIPConnection:") || strings.Contains(s.ServiceType, ":WANPPPConnection:") {
				return &d.Services[i]
			}
		}
		for _, c := range d.Devices {
			if s := walk(c); s != nil {
				return s
			}
		}
		return nil
	}
	s := walk(root.Device)
	if s == nil {
		return "", "", model, errors.New("no WAN connection service")
	}
	base, _ := url.Parse(location)
	cu, err := base.Parse(s.ControlURL)
	if err != nil {
		return "", "", model, err
	}
	return cu.String(), s.ServiceType, model, nil
}

func externalIP(ctx context.Context, control, service string) (netip.Addr, error) {
	body := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:GetExternalIPAddress xmlns:u="` +
		service + `"/></s:Body></s:Envelope>`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, control, strings.NewReader(body))
	if err != nil {
		return netip.Addr{}, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+service+`#GetExternalIPAddress"`)
	resp, err := localHTTP.Do(req)
	if err != nil {
		return netip.Addr{}, err
	}
	defer resp.Body.Close()
	var env struct {
		IP string `xml:"Body>GetExternalIPAddressResponse>NewExternalIPAddress"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&env); err != nil {
		return netip.Addr{}, err
	}
	return netip.ParseAddr(strings.TrimSpace(env.IP))
}
