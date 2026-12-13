//go:build !windows

package system

import "context"

// Network categories and the Windows firewall only exist on Windows.
func networkProfiles(context.Context) map[string]NetworkProfile { return nil }

func firewallRuleExists(context.Context, string) *bool { return nil }
