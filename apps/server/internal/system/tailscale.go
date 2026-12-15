package system

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Tailscale is what this PC's Tailscale client reports, read from
// "tailscale status --json --peers=false" (ipnstate.Status). Nil fields mean
// the CLI did not say; the server never changes Tailscale's settings.
type Tailscale struct {
	Installed    bool     `json:"installed"`
	BackendState *string  `json:"backendState"` // "Running", "NeedsLogin", "Stopped"…
	DNSName      *string  `json:"dnsName"`      // MagicDNS name of this PC, without the trailing dot
	IPs          []string `json:"ips"`
	Online       *bool    `json:"online"`
}

var (
	tsMu  sync.Mutex
	tsVal Tailscale
	tsAt  time.Time
)

// ReadTailscale returns the cached status (30 s), querying the CLI with a 5 s limit.
func ReadTailscale(ctx context.Context, fresh bool) Tailscale {
	tsMu.Lock()
	defer tsMu.Unlock()
	if !fresh && time.Since(tsAt) < accessMaxAge {
		return tsVal
	}
	tsVal, tsAt = queryTailscale(ctx), time.Now()
	return tsVal
}

func tailscaleCLI() string {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
			if dir := os.Getenv(env); dir != "" {
				p := filepath.Join(dir, "Tailscale", "tailscale.exe")
				if _, err := os.Stat(p); err == nil {
					return p
				}
			}
		}
	}
	return ""
}

func queryTailscale(ctx context.Context) Tailscale {
	ts := Tailscale{IPs: []string{}}
	cli := tailscaleCLI()
	if cli == "" {
		return ts
	}
	ts.Installed = true
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cli, "status", "--json", "--peers=false")
	hideWindow(cmd)
	out, err := cmd.Output()
	if len(out) == 0 && err != nil {
		return ts // daemon not running or not reachable from this account
	}
	return parseTailscale(out, ts)
}

// parseTailscale reads the fields KB-CLOUD shows. The CLI warns that the JSON
// format may change, so anything missing simply stays nil.
func parseTailscale(out []byte, ts Tailscale) Tailscale {
	var st struct {
		BackendState string
		TailscaleIPs []string
		Self         *struct {
			DNSName string
			Online  *bool
		}
	}
	if json.Unmarshal(out, &st) != nil {
		return ts
	}
	if st.BackendState != "" {
		s := st.BackendState
		ts.BackendState = &s
	}
	for _, ip := range st.TailscaleIPs {
		ts.IPs = append(ts.IPs, ip)
	}
	if st.Self != nil {
		if n := strings.TrimSuffix(st.Self.DNSName, "."); n != "" {
			ts.DNSName = &n
		}
		ts.Online = st.Self.Online
	}
	return ts
}
