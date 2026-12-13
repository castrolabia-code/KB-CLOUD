// Package winsvc integrates the engine with the Windows Service Control
// Manager. On other platforms the functions return ErrUnsupported.
package winsvc

import "errors"

// ServiceName is the SCM service name; it also defines the per-service SID
// "NT SERVICE\KBCloudServer" that data-directory ACLs are granted to.
const ServiceName = "KBCloudServer"

// DisplayName is shown in services.msc.
const DisplayName = "KB-CLOUD VALHALLA Server"

// Description is shown in services.msc.
const Description = "Private cloud storage engine by Castro Labs. Closing the admin panel does not stop this service."

// ErrUnsupported is returned on non-Windows platforms.
var ErrUnsupported = errors.New("Windows service management is only available on Windows")
