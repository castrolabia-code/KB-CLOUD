// Package buildinfo exposes version metadata injected at link time with
// -ldflags "-X github.com/castrolabia-code/kb-cloud/apps/server/internal/buildinfo.Version=...".
package buildinfo

import "runtime"

var (
	// Version is the semantic version of the server build.
	Version = "0.3.0-dev"
	// Commit is the git commit the binary was built from.
	Commit = "unknown"
	// Date is the UTC build timestamp (RFC 3339).
	Date = "unknown"
	// UpdateKeys lists the Ed25519 public keys ("kbup1:…", comma-separated)
	// trusted to sign update manifests (ADR-0038). Empty in builds made without
	// KBCLOUD_UPDATE_KEYS; the administrator can still add keys in the panel.
	UpdateKeys = ""
)

// MinClientVersion is the oldest app version (Windows and Android) that works
// with this server; clients older than this ask the user to update.
const MinClientVersion = "0.3.0-dev"

// APIVersion is the major version of the public REST API served under /api/v1.
const APIVersion = "v1"

// ProductName is the commercial product name.
const ProductName = "KB-CLOUD VALHALLA Server"

// Info is a serialisable snapshot of build metadata.
type Info struct {
	Product    string `json:"product"`
	Version    string `json:"version"`
	Commit     string `json:"commit"`
	BuildDate  string `json:"buildDate"`
	GoVersion  string `json:"goVersion"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	APIVersion string `json:"apiVersion"`
}

// Get returns the build metadata of the running binary.
func Get() Info {
	return Info{
		Product:    ProductName,
		Version:    Version,
		Commit:     Commit,
		BuildDate:  Date,
		GoVersion:  runtime.Version(),
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		APIVersion: APIVersion,
	}
}
