// Package winsvc integrates the engine with the Windows Service Control
// Manager. On other platforms the functions return ErrUnsupported.
package winsvc

import "errors"

// ServiceName is the SCM service name; it also defines the per-service SID
// "NT SERVICE\KBCloudServer" that data-directory ACLs are granted to.
const ServiceName = "KBCloudServer"

// DisplayName is shown in services.msc.
const DisplayName = "KB-CLOUD VALHALLA Server"

// VPNRuleName names the separate inbound rule for remote access through
// Tailscale ("firewall add --vpn"). It is never created implicitly.
const VPNRuleName = DisplayName + " (Tailscale)"

// VPNRemoteIPs are the address ranges Tailscale assigns to the devices of a
// tailnet (tailscale.com/docs/reference/reserved-ip-addresses). The VPN rule
// only accepts these sources: packets from them arrive through the encrypted
// WireGuard tunnel of the user's own tailnet, never from the open Internet,
// and no port is opened on the router.
const VPNRemoteIPs = "100.64.0.0/10,fd7a:115c:a1e0::/48"

// InternetRuleName names the inbound rule for direct connections that the
// user's router forwards to this PC ("firewall add --internet", ADR-0039).
// It is never created implicitly: the user decides to open the port.
const InternetRuleName = DisplayName + " (Internet)"

// Description is shown in services.msc.
const Description = "Private cloud storage engine by Castro Labs. Closing the admin panel does not stop this service."

// ErrUnsupported is returned on non-Windows platforms.
var ErrUnsupported = errors.New("Windows service management is only available on Windows")
