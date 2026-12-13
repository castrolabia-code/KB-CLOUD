package system

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strings"
)

// NetworkProfile is the category Windows assigned to the network an adapter
// is connected to. The firewall rule created by "firewall add" only applies to
// "private" networks, so a "public" profile explains why other PCs of the
// house cannot connect.
type NetworkProfile struct {
	Name     string `json:"name"`
	Category string `json:"category"` // private | public | domain
}

// LANAddress is an address other devices of the local network can use to
// reach the server.
type LANAddress struct {
	Interface string          `json:"interface"`
	Address   string          `json:"address"`
	URL       string          `json:"url"`
	Network   *NetworkProfile `json:"network"` // nil when the OS cannot tell
}

// Access describes how the server is reachable from the local network.
// Fields the platform cannot report are nil, never guessed.
type Access struct {
	Port         int          `json:"port"`
	AllAddresses bool         `json:"allAddresses"` // listening on every interface
	Addresses    []LANAddress `json:"addresses"`
	FirewallRule *bool        `json:"firewallRule"`
}

// virtualAdapter matches adapters of hypervisors and container runtimes. Their
// private addresses are not reachable from other PCs and would only confuse.
func virtualAdapter(name string) bool {
	n := strings.ToLower(name)
	for _, s := range []string{"vethernet", "virtualbox", "vmware", "docker", "wsl", "hyper-v", "loopback", "tailscale", "zerotier", "vpn", "veth", "br-", "virbr"} {
		if strings.Contains(n, s) {
			return true
		}
	}
	return false
}

// ReadAccess lists the private IPv4 addresses of physical adapters that are
// up. listen is config.ListenAddress ("" = all interfaces). profiles and
// firewall information come from the OS where available.
func ReadAccess(ctx context.Context, listen string, port int, ruleName string) Access {
	acc := Access{Port: port, AllAddresses: listen == "" || listen == "0.0.0.0" || listen == "::", Addresses: []LANAddress{}}
	ifaces, err := net.Interfaces()
	if err != nil {
		return acc
	}
	profiles := networkProfiles(ctx)
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || virtualAdapter(ifc.Name) {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipn.IP.To4()
			if ip == nil || !ip.IsPrivate() {
				continue // link-local (169.254) and public addresses are not offered
			}
			if !acc.AllAddresses && ip.String() != listen {
				continue
			}
			la := LANAddress{Interface: ifc.Name, Address: ip.String(), URL: fmt.Sprintf("https://%s/", net.JoinHostPort(ip.String(), fmt.Sprint(port)))}
			if p, ok := profiles[ifc.Name]; ok {
				la.Network = &p
			}
			acc.Addresses = append(acc.Addresses, la)
		}
	}
	sort.SliceStable(acc.Addresses, func(i, j int) bool { return acc.Addresses[i].Interface < acc.Addresses[j].Interface })
	acc.FirewallRule = firewallRuleExists(ctx, ruleName)
	return acc
}
