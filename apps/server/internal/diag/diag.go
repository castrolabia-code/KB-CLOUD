// Package diag runs the pre-installation / troubleshooting compatibility
// checks. Each check reports what it could actually verify; it never claims a
// condition it did not measure.
package diag

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/system"
)

// Status of a check.
type Status string

const (
	OK   Status = "ok"
	Info Status = "info"
	Warn Status = "warn"
	Fail Status = "fail"
)

// Result of one check. ID is stable and used as an i18n key by the wizard.
type Result struct {
	ID      string `json:"id"`
	Status  Status `json:"status"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

// Report is the full diagnostic output.
type Report struct {
	GeneratedAt time.Time `json:"generatedAt"`
	Results     []Result  `json:"results"`
}

// Worst returns the most severe status in the report.
func (r Report) Worst() Status {
	rank := map[Status]int{Info: 0, OK: 0, Warn: 1, Fail: 2}
	w := OK
	for _, x := range r.Results {
		if rank[x.Status] > rank[w] {
			w = x.Status
		}
	}
	return w
}

// Options select what to check.
type Options struct {
	DataDir string
	Port    int
	// SkipPort skips the port probe (e.g. when the service is already running on it).
	SkipPort bool
}

const (
	minFreeBytesFail = 1 << 30 // 1 GiB
	minFreeBytesWarn = 5 << 30 // 5 GiB
	minRAMWarn       = 3 << 30 // reference hardware has 4 GB
)

// Run executes all checks.
func Run(o Options) Report {
	var rs []Result
	rs = append(rs, checkPlatform()...)
	rs = append(rs, osChecks()...)
	rs = append(rs, checkMemory())
	rs = append(rs, checkClock())
	rs = append(rs, checkDataDir(o.DataDir)...)
	if !o.SkipPort {
		rs = append(rs, checkPort(o.Port))
	}
	rs = append(rs, checkInterfaces())
	return Report{GeneratedAt: time.Now().UTC(), Results: rs}
}

func checkPlatform() []Result {
	r := Result{ID: "platform.arch", Status: OK, Message: runtime.GOOS + "/" + runtime.GOARCH}
	if runtime.GOOS == "windows" && runtime.GOARCH != "amd64" {
		r.Status, r.Hint = Warn, "Only Windows x64 is supported in the first product generation."
	}
	if runtime.GOOS != "windows" {
		r.Status, r.Hint = Info, "Non-Windows hosts are supported for development; production Linux support is planned."
	}
	return []Result{r}
}

func checkMemory() Result {
	m, err := system.ReadMemory()
	if err != nil {
		return Result{ID: "host.memory", Status: Info, Message: "physical memory could not be read: " + err.Error()}
	}
	r := Result{ID: "host.memory", Status: OK, Message: fmt.Sprintf("%.1f GiB total, %.1f GiB available", gib(m.TotalBytes), gib(m.AvailableBytes))}
	if m.TotalBytes < minRAMWarn {
		r.Status, r.Hint = Warn, "Less than 3 GiB of RAM: use the Eco performance profile."
	}
	return r
}

func checkClock() Result {
	now := time.Now()
	if now.Year() < 2025 {
		return Result{ID: "host.clock", Status: Fail, Message: "system clock reads " + now.Format(time.RFC3339),
			Hint: "Fix the date and time: TLS certificates and TOTP depend on it."}
	}
	return Result{ID: "host.clock", Status: OK, Message: now.Format(time.RFC3339)}
}

func checkDataDir(dir string) []Result {
	var rs []Result
	if dir == "" {
		return rs
	}
	probeDir := dir
	for {
		if _, err := os.Stat(probeDir); err == nil {
			break
		}
		parent := filepath.Dir(probeDir)
		if parent == probeDir {
			break
		}
		probeDir = parent
	}
	w := Result{ID: "datadir.writable", Status: OK, Message: dir}
	f, err := os.CreateTemp(probeDir, ".kbcloud-diag-*")
	if err != nil {
		w.Status, w.Message, w.Hint = Fail, "cannot write to "+probeDir+": "+err.Error(), "Run the installer as Administrator or choose another data folder."
	} else {
		f.Close()
		os.Remove(f.Name())
	}
	rs = append(rs, w)

	d, err := system.ReadDisk(probeDir)
	if err != nil {
		rs = append(rs, Result{ID: "datadir.space", Status: Info, Message: "free space could not be read: " + err.Error()})
	} else {
		r := Result{ID: "datadir.space", Status: OK, Message: fmt.Sprintf("%.1f GiB free of %.1f GiB", gib(d.FreeBytes), gib(d.TotalBytes))}
		switch {
		case d.FreeBytes < minFreeBytesFail:
			r.Status, r.Hint = Fail, "Less than 1 GiB free: the database and logs need room to operate safely."
		case d.FreeBytes < minFreeBytesWarn:
			r.Status, r.Hint = Warn, "Less than 5 GiB free on the data folder's disk."
		}
		rs = append(rs, r)
	}

	if _, err := config.Load(dir); err == nil {
		rs = append(rs, Result{ID: "datadir.initialized", Status: Info, Message: "an existing KB-CLOUD installation was found; it will be preserved"})
	} else if !errors.Is(err, config.ErrNotInitialized) {
		rs = append(rs, Result{ID: "datadir.initialized", Status: Warn, Message: "existing configuration is unreadable: " + err.Error()})
	}
	return rs
}

func checkPort(port int) Result {
	ln, err := net.Listen("tcp", net.JoinHostPort("", strconv.Itoa(port)))
	if err != nil {
		return Result{ID: "network.port", Status: Fail, Message: fmt.Sprintf("TCP port %d is not available: %v", port, err),
			Hint: "Another program (for example FileBrowser) may be using it. Choose a different port; existing programs are not modified."}
	}
	ln.Close()
	return Result{ID: "network.port", Status: OK, Message: fmt.Sprintf("TCP port %d is available", port)}
}

func checkInterfaces() Result {
	ifs, err := net.Interfaces()
	if err != nil {
		return Result{ID: "network.lan", Status: Info, Message: "network interfaces could not be listed: " + err.Error()}
	}
	var addrs []string
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && ipn.IP.IsPrivate() {
				addrs = append(addrs, i.Name+"="+ipn.IP.String())
			}
		}
	}
	if len(addrs) == 0 {
		return Result{ID: "network.lan", Status: Warn, Message: "no private IPv4 LAN address detected",
			Hint: "Connect the server to your home network (Wi-Fi or Ethernet). Consider a DHCP reservation in your router."}
	}
	return Result{ID: "network.lan", Status: OK, Message: fmt.Sprintf("LAN addresses: %v", addrs),
		Hint: "Addresses can change; clients rediscover the server by identity. A DHCP reservation is recommended."}
}

func gib(b uint64) float64 { return float64(b) / (1 << 30) }
