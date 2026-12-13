//go:build windows

package diag

import (
	"fmt"
	"strconv"

	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

func osChecks() []Result {
	var rs []Result
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err != nil {
		return append(rs, Result{ID: "os.version", Status: Warn, Message: "Windows version could not be read: " + err.Error()})
	}
	defer k.Close()
	product, _, _ := k.GetStringValue("ProductName")
	display, _, _ := k.GetStringValue("DisplayVersion")
	buildStr, _, _ := k.GetStringValue("CurrentBuildNumber")
	ubr, _, _ := k.GetIntegerValue("UBR")
	build, _ := strconv.Atoi(buildStr)
	msg := fmt.Sprintf("%s %s (build %d.%d)", product, display, build, ubr)
	// Windows 11 still reports "Windows 10" in ProductName; the build number decides.
	switch {
	case build == 0:
		rs = append(rs, Result{ID: "os.version", Status: Warn, Message: msg + ": build number unavailable",
			Hint: "This may be a modified Windows distribution; compatibility cannot be confirmed."})
	case build < 19041:
		rs = append(rs, Result{ID: "os.version", Status: Fail, Message: msg, Hint: "Windows 10 version 2004 (build 19041) or later is required."})
	case build < 22000:
		rs = append(rs, Result{ID: "os.support", Status: Warn, Message: msg,
			Hint: "Microsoft ended regular security updates for Windows 10 on 14 Oct 2025 (unless enrolled in Extended Security Updates). Use KB-CLOUD on your LAN or through a private VPN only; never expose this computer directly to the Internet."})
	default:
		rs = append(rs, Result{ID: "os.version", Status: OK, Message: msg + " (Windows 11)",
			Hint: "Keep Windows Update enabled to receive security fixes."})
	}

	m, err := mgr.Connect()
	if err != nil {
		return append(rs, Result{ID: "os.services", Status: Info, Message: "service states could not be read (run as Administrator for a full report)"})
	}
	defer m.Disconnect()
	type want struct {
		name, id, missing, stopped string
		failIfMissing              bool
	}
	for _, w := range []want{
		{"mpssvc", "os.firewall", "Windows Defender Firewall service is missing; this distribution may have removed it.", "Windows Defender Firewall is not running. KB-CLOUD will not change it; consider enabling it.", false},
		{"wuauserv", "os.updates", "Windows Update service is missing: this system cannot receive security updates.", "Windows Update is disabled: this system is not receiving security updates.", false},
		{"Dnscache", "os.dns", "DNS Client service is missing.", "DNS Client service is not running.", false},
		{"BFE", "os.bfe", "Base Filtering Engine is missing; firewall rules cannot be created.", "Base Filtering Engine is not running; firewall rules cannot be created.", false},
	} {
		s, err := m.OpenService(w.name)
		if err != nil {
			rs = append(rs, Result{ID: w.id, Status: Warn, Message: w.missing})
			continue
		}
		cfg, cerr := s.Config()
		st, qerr := s.Query()
		s.Close()
		switch {
		case cerr == nil && cfg.StartType == mgr.StartDisabled:
			rs = append(rs, Result{ID: w.id, Status: Warn, Message: w.stopped})
		case w.name == "wuauserv":
			// Windows Update is a demand-start service: stopped is normal.
			rs = append(rs, Result{ID: w.id, Status: OK, Message: "Windows Update service is enabled"})
		case qerr == nil && st.State != svc.Running:
			rs = append(rs, Result{ID: w.id, Status: Warn, Message: w.stopped})
		default:
			rs = append(rs, Result{ID: w.id, Status: OK, Message: w.name + " running"})
		}
	}
	return rs
}
