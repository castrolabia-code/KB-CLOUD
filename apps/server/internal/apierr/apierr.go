// Package apierr defines the stable, machine-readable error codes returned by
// the API. Clients translate codes with the shared i18n catalogs
// (packages/i18n); the English message is only a developer fallback.
package apierr

import (
	"encoding/json"
	"net/http"
)

// Code is a stable error identifier. Never rename an existing code.
type Code string

const (
	BadRequest       Code = "bad_request"
	InvalidPath      Code = "invalid_path"
	PathTraversal    Code = "path_traversal"
	LinkNotAllowed   Code = "link_not_allowed"
	NotFound         Code = "not_found"
	Conflict         Code = "conflict"
	Forbidden        Code = "forbidden"
	LocalOnly        Code = "local_only"
	CSRFRejected     Code = "csrf_rejected"
	PayloadTooLarge  Code = "payload_too_large"
	UnsupportedMedia Code = "unsupported_media_type"
	MethodNotAllowed Code = "method_not_allowed"
	Internal         Code = "internal_error"
	Unavailable      Code = "service_unavailable"

	StorageAreaExists      Code = "storage.area_exists"
	StorageOverlap         Code = "storage.overlap"
	StorageForbiddenPath   Code = "storage.forbidden_path"
	StorageForeignMarker   Code = "storage.foreign_marker"
	StorageMarkerMismatch  Code = "storage.marker_mismatch"
	StorageNotDirectory    Code = "storage.not_directory"
	StorageAreaUnavailable Code = "storage.area_unavailable"

	FileNotFound     Code = "file.not_found"
	FileExists       Code = "file.exists"
	FileNotDirectory Code = "file.not_directory"
	FileIsDirectory  Code = "file.is_directory"
	FileInvalidMove  Code = "file.invalid_move"
	FileAccessDenied Code = "file.access_denied"
	FileTooDeep      Code = "file.too_deep"
	FileInvalidGrant Code = "file.invalid_grant"
	FileNoPreview    Code = "file.no_preview"

	ArchiveInvalid  Code = "archive.invalid"
	ArchiveUnsafe   Code = "archive.unsafe"
	ArchiveTooLarge Code = "archive.too_large"
	VersionNotFound Code = "version.not_found"

	DropNotFound  Code = "drop.not_found"
	DropLimit     Code = "drop.limit_exceeded"
	DropThrottled Code = "drop.throttled"

	DownloadNotFound   Code = "download.not_found"
	DownloadInvalidURL Code = "download.invalid_url"
	DownloadBlocked    Code = "download.blocked"
	DownloadQueueFull  Code = "download.queue_full"
	DownloadState      Code = "download.state"

	VaultNone         Code = "vault.none"
	VaultExists       Code = "vault.exists"
	VaultLocked       Code = "vault.locked"
	VaultWrongSecret  Code = "vault.wrong_secret"
	VaultPaused       Code = "vault.paused"
	VaultSameAsLogin  Code = "vault.same_as_login"
	VaultNotFound     Code = "vault.not_found"
	VaultDamaged      Code = "vault.damaged"
	VaultIncomplete   Code = "vault.incomplete"
	VaultNotConfirmed Code = "vault.not_confirmed"

	// Server backups (ADR-0034).
	BackupNotFound         Code = "backup.not_found"
	BackupBusy             Code = "backup.busy"
	BackupInvalidDest      Code = "backup.invalid_dest"
	BackupDestNotWritable  Code = "backup.dest_not_writable"
	BackupNeedPassword     Code = "backup.need_password"
	BackupSnapshotNotFound Code = "backup.snapshot_not_found"
	ImportNotFound         Code = "import.not_found"
	ImportInvalidSource    Code = "import.invalid_source"
	ImportBusy             Code = "import.busy"
	ProtectPaused          Code = "protect.paused"
	IntegrationNotFound    Code = "integration.not_found"
	IntegrationForbidden   Code = "integration.forbidden"

	UpdateNoKeys        Code = "update.no_keys"
	UpdateBadSignature  Code = "update.bad_signature"
	UpdateInvalid       Code = "update.invalid"
	UpdateNoSource      Code = "update.no_source"
	UpdateInvalidSource Code = "update.invalid_source"
	UpdateInvalidKey    Code = "update.invalid_key"
	UpdateNotAvailable  Code = "update.not_available"
	UpdateBusy          Code = "update.busy"
	UpdateFetchFailed   Code = "update.fetch_failed"

	AlbumNotFound     Code = "album.not_found"
	AlbumItemNotFound Code = "album.item_not_found"
	AlbumUserNotFound Code = "album.user_not_found"
	AlbumNotMedia     Code = "album.not_media"
	AlbumFull         Code = "album.full"
	TrashNotFound     Code = "trash.not_found"

	QuotaDiskFull     Code = "quota.disk_full"
	QuotaAreaExceeded Code = "quota.area_exceeded"
	QuotaUserExceeded Code = "quota.user_exceeded"

	UploadNotFound       Code = "upload.not_found"
	UploadOffsetMismatch Code = "upload.offset_mismatch"
	UploadBusy           Code = "upload.busy"
	UploadIncomplete     Code = "upload.incomplete"
	UploadHashMismatch   Code = "upload.hash_mismatch"
	UploadSizeExceeded   Code = "upload.size_exceeded"

	Unauthorized           Code = "unauthorized"
	AuthInvalidCredentials Code = "auth.invalid_credentials"
	AuthThrottled          Code = "auth.throttled"
	AuthAccountDisabled    Code = "auth.account_disabled"
	AuthTOTPRequired       Code = "auth.totp_required"
	AuthTOTPSetupRequired  Code = "auth.totp_setup_required"
	RemoteDirectOff        Code = "remote.direct_off"
	RemoteAdminLocalOnly   Code = "remote.admin_local_only"
	RemoteInvalidAddress   Code = "remote.invalid_address"
	RemotePrivateAddress   Code = "remote.private_address"
	RemoteCGNAT            Code = "remote.cgnat"
	AuthTOTPInvalid        Code = "auth.totp_invalid"
	AuthTOTPState          Code = "auth.totp_state"
	AuthPasswordTooShort   Code = "auth.password_too_short"
	AuthPasswordTooLong    Code = "auth.password_too_long"
	AuthPasswordWeak       Code = "auth.password_weak"
	UserExists             Code = "user.exists"
	UserLastAdmin          Code = "user.last_admin"
)

// Body is the JSON error envelope: {"error":{"code":..,"message":..,"requestId":..}}.
type Body struct {
	Error Detail `json:"error"`
}

// Detail describes one error.
type Detail struct {
	Code      Code   `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"requestId,omitempty"`
}

// Write sends an error response.
func Write(w http.ResponseWriter, r *http.Request, status int, code Code, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Body{Error: Detail{Code: code, Message: msg, RequestID: w.Header().Get("X-Request-Id")}})
}
