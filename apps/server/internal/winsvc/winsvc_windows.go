//go:build windows

package winsvc

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// IsService reports whether the process was started by the SCM.
func IsService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

type handler struct {
	run func(ctx context.Context) error
}

func (h *handler) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.run(ctx) }()
	status <- svc.Status{State: svc.Running, Accepts: accepted}
	for {
		select {
		case err := <-done:
			cancel()
			if err != nil {
				// Non-zero exit lets SCM recovery actions restart us.
				return true, 1
			}
			return false, 0
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending, WaitHint: 30000}
				cancel()
				err := <-done
				if err != nil {
					return true, 1
				}
				return false, 0
			}
		}
	}
}

// RunService runs fn under the SCM until stopped.
func RunService(fn func(ctx context.Context) error) error {
	return svc.Run(ServiceName, &handler{run: fn})
}

// Install registers the service to run exePath with the given data dir under
// the low-privilege LocalService account with a per-service SID, delayed
// automatic start and restart-on-failure recovery actions.
func Install(exePath, dataDir string) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to service manager (run as Administrator): %w", err)
	}
	defer m.Disconnect()
	if s, err := m.OpenService(ServiceName); err == nil {
		s.Close()
		return fmt.Errorf("service %s already exists", ServiceName)
	}
	s, err := m.CreateService(ServiceName, exePath, mgr.Config{
		DisplayName:      DisplayName,
		Description:      Description,
		StartType:        mgr.StartAutomatic,
		DelayedAutoStart: true,
		ServiceStartName: `NT AUTHORITY\LocalService`,
		SidType:          windows.SERVICE_SID_TYPE_UNRESTRICTED,
		ErrorControl:     mgr.ErrorNormal,
	}, "service-run", "--data-dir", dataDir)
	if err != nil {
		return fmt.Errorf("create service: %w", err)
	}
	defer s.Close()
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 2 * time.Minute},
	}, uint32((24 * time.Hour).Seconds())); err != nil {
		return fmt.Errorf("set recovery actions: %w", err)
	}
	if err := s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return fmt.Errorf("set recovery flag: %w", err)
	}
	return nil
}

// Uninstall stops (if running) and removes the service. Data is untouched.
func Uninstall() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return fmt.Errorf("service %s not installed", ServiceName)
	}
	defer s.Close()
	_, _ = s.Control(svc.Stop)
	return s.Delete()
}

// Start starts the installed service.
func Start() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return err
	}
	defer s.Close()
	// Idempotent: an already running service is the desired state.
	if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return err
	}
	return nil
}

// Stop stops the service and waits up to 40 s; a stopped service is not an error.
func Stop() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return err
	}
	defer s.Close()
	st, err := s.Control(svc.Stop)
	if errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return nil // already stopped
	}
	if err != nil {
		return err
	}
	deadline := time.Now().Add(40 * time.Second)
	for st.State != svc.Stopped {
		if time.Now().After(deadline) {
			return fmt.Errorf("timeout waiting for service to stop")
		}
		time.Sleep(500 * time.Millisecond)
		if st, err = s.Query(); err != nil {
			return err
		}
	}
	return nil
}

// Status returns a human-readable service state.
func Status() (string, error) {
	m, err := mgr.Connect()
	if err != nil {
		return "", err
	}
	defer m.Disconnect()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return "not installed", nil
	}
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return "", err
	}
	return map[svc.State]string{
		svc.Stopped: "stopped", svc.StartPending: "starting", svc.StopPending: "stopping",
		svc.Running: "running", svc.ContinuePending: "resuming", svc.PausePending: "pausing", svc.Paused: "paused",
	}[st.State], nil
}

// SecureDataDir restricts the data directory to SYSTEM, Administrators and
// the service's own SID. Well-known SIDs are used instead of account names so
// it works on localized Windows (e.g. "Administradores").
func SecureDataDir(dir string) error {
	return icacls(dir, "/inheritance:r",
		"/grant:r", "*S-1-5-18:(OI)(CI)F", // SYSTEM
		"/grant:r", "*S-1-5-32-544:(OI)(CI)F", // BUILTIN\Administrators
		"/grant:r", `NT SERVICE\`+ServiceName+`:(OI)(CI)M`)
}

// GrantStorageAccess lets the service read and write an authorised storage
// area without changing other permissions on it.
func GrantStorageAccess(dir string) error {
	return icacls(dir, "/grant", `NT SERVICE\`+ServiceName+`:(OI)(CI)M`)
}

func icacls(dir string, args ...string) error {
	out, err := exec.Command("icacls", append([]string{dir}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("icacls: %v: %s", err, out)
	}
	return nil
}

// AddFirewallRule creates an inbound rule restricted to the Private profile
// and the local subnet. It is only called after explicit confirmation; the
// firewall is never disabled and no router is touched (spec §6.2).
func AddFirewallRule(exePath string, port int) error {
	// Replace a previous rule of ours so repeated runs (or a port change) do
	// not pile up duplicates; netsh fails harmlessly when there is none.
	_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+DisplayName, "dir=in").Run()
	out, err := exec.Command("netsh", "advfirewall", "firewall", "add", "rule",
		"name="+DisplayName, "dir=in", "action=allow", "protocol=TCP",
		fmt.Sprintf("localport=%d", port), "profile=private", "remoteip=localsubnet",
		"program="+exePath, "enable=yes").CombinedOutput()
	if err != nil {
		return fmt.Errorf("netsh: %v: %s", err, out)
	}
	return nil
}

// AddVPNFirewallRule creates the inbound rule for remote access through
// Tailscale: TCP on the server port, only from Tailscale's address ranges.
// Every network profile is allowed because Windows may classify the Tailscale
// adapter as any category; the source restriction is what limits it. Only
// called after explicit confirmation ("firewall add --vpn --yes").
func AddVPNFirewallRule(exePath string, port int) error {
	_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+VPNRuleName, "dir=in").Run()
	out, err := exec.Command("netsh", "advfirewall", "firewall", "add", "rule",
		"name="+VPNRuleName, "dir=in", "action=allow", "protocol=TCP",
		fmt.Sprintf("localport=%d", port), "profile=any", "remoteip="+VPNRemoteIPs,
		"program="+exePath, "enable=yes").CombinedOutput()
	if err != nil {
		return fmt.Errorf("netsh: %v: %s", err, out)
	}
	return nil
}

// AddInternetFirewallRule creates the inbound rule for direct connections
// from the Internet that the user's router forwards to this PC: TCP on the
// server port, any source, only while this PC is on a Private network (at
// home), so it never applies on a café or hotel Wi-Fi. The router port is
// opened by the user, never by KB-CLOUD. Only called after explicit
// confirmation ("firewall add --internet --yes").
func AddInternetFirewallRule(exePath string, port int) error {
	_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+InternetRuleName, "dir=in").Run()
	out, err := exec.Command("netsh", "advfirewall", "firewall", "add", "rule",
		"name="+InternetRuleName, "dir=in", "action=allow", "protocol=TCP",
		fmt.Sprintf("localport=%d", port), "profile=private", "remoteip=any",
		"program="+exePath, "enable=yes").CombinedOutput()
	if err != nil {
		return fmt.Errorf("netsh: %v: %s", err, out)
	}
	return nil
}

// RemoveInternetFirewallRule deletes only the rule for direct connections.
func RemoveInternetFirewallRule() error {
	out, err := exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+InternetRuleName).CombinedOutput()
	if err != nil {
		return fmt.Errorf("netsh: %v: %s", err, out)
	}
	return nil
}

// RemoveFirewallRule deletes the rules created by AddFirewallRule,
// AddVPNFirewallRule and AddInternetFirewallRule. It fails only when none existed.
func RemoveFirewallRule() error {
	out, err := exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+DisplayName).CombinedOutput()
	vpn := exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+VPNRuleName).Run()
	inet := exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+InternetRuleName).Run()
	if vpn == nil || inet == nil {
		return nil
	}
	if err != nil {
		return fmt.Errorf("netsh: %v: %s", err, out)
	}
	return nil
}
