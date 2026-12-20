//go:build !windows

package winsvc

import "context"

func IsService() bool                                  { return false }
func RunService(func(ctx context.Context) error) error { return ErrUnsupported }
func Install(string, string) error                     { return ErrUnsupported }
func Uninstall() error                                 { return ErrUnsupported }
func Start() error                                     { return ErrUnsupported }
func Stop() error                                      { return ErrUnsupported }
func Status() (string, error)                          { return "", ErrUnsupported }
func SecureDataDir(string) error                       { return nil }
func GrantStorageAccess(string) error                  { return nil }
func AddFirewallRule(string, int) error                { return ErrUnsupported }
func RemoveFirewallRule() error                        { return ErrUnsupported }
func AddVPNFirewallRule(string, int) error             { return ErrUnsupported }
func AddInternetFirewallRule(string, int) error        { return ErrUnsupported }
func RemoveInternetFirewallRule() error                { return ErrUnsupported }
