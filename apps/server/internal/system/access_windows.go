//go:build windows

package system

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const osQueryTimeout = 8 * time.Second

// networkProfiles asks Windows for the category of each connected network,
// keyed by adapter alias (the same friendly name net.Interfaces reports).
// Any failure yields nil: the category is then shown as unknown.
func networkProfiles(ctx context.Context) map[string]NetworkProfile {
	ctx, cancel := context.WithTimeout(ctx, osQueryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"Get-NetConnectionProfile | Select-Object Name,InterfaceAlias,@{n='Category';e={[string]$_.NetworkCategory}} | ConvertTo-Json -Compress")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parseProfiles(out)
}

func parseProfiles(out []byte) map[string]NetworkProfile {
	type row struct{ Name, InterfaceAlias, Category string }
	var rows []row
	s := strings.TrimSpace(string(out))
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "{") { // a single profile is not wrapped in an array
		s = "[" + s + "]"
	}
	if json.Unmarshal([]byte(s), &rows) != nil {
		return nil
	}
	m := make(map[string]NetworkProfile, len(rows))
	for _, r := range rows {
		cat := strings.ToLower(r.Category)
		if cat == "domainauthenticated" {
			cat = "domain"
		}
		if cat != "private" && cat != "public" && cat != "domain" {
			continue
		}
		m[r.InterfaceAlias] = NetworkProfile{Name: r.Name, Category: cat}
	}
	return m
}

// firewallRuleExists reports whether the inbound rule created by
// "firewall add" is present. netsh exits with 1 when no rule matches.
func firewallRuleExists(ctx context.Context, name string) *bool {
	ctx, cancel := context.WithTimeout(ctx, osQueryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "netsh", "advfirewall", "firewall", "show", "rule", "name="+name, "dir=in")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		t := true
		return &t
	case errors.As(err, &ee) && ee.ExitCode() == 1:
		f := false
		return &f
	}
	return nil
}
