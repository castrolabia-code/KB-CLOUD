package com.castrolabs.kbcloud.core

import kotlinx.serialization.Serializable

// Mirrors packages/api-contracts/openapi.yaml (components.schemas). Unknown
// fields are ignored so a newer server does not break an older app.

@Serializable
data class ServerInfo(
    val serverId: String,
    val serverName: String,
    val product: String,
    val version: String,
    val apiVersion: String,
    val spkiSha256: String,
    val certificateExpiry: String,
)

@Serializable
data class User(
    val id: String,
    val username: String,
    val displayName: String,
    val role: String,
    val status: String,
    val totpEnabled: Boolean = false,
    val quotaBytes: Long? = null,
) {
    val isAdmin get() = role == "admin"
}

@Serializable
data class Tokens(val accessToken: String, val refreshToken: String, val sessionId: String, val user: User)

@Serializable
internal data class MeResponse(val user: User, val sessionId: String)

@Serializable
internal data class LoginRequest(
    val username: String,
    val password: String,
    val deviceName: String,
    val deviceKind: String,
    val totpCode: String? = null,
    val recoveryCode: String? = null,
)

@Serializable
internal data class RefreshRequest(val refreshToken: String)

@Serializable
internal data class ErrorBody(val code: String, val message: String = "")

@Serializable
internal data class ErrorEnvelope(val error: ErrorBody? = null)

@Serializable
data class FileRoot(val areaId: String, val areaName: String, val path: String, val name: String, val access: String, val status: String) {
    val canWrite get() = access == "write"
    val isAvailable get() = status == "available"
}

@Serializable
data class FileEntry(val name: String, val path: String, val isDir: Boolean, val size: Long? = null, val modified: String, val link: Boolean = false)

@Serializable
data class FileListing(val areaId: String, val path: String, val access: String, val entries: List<FileEntry>, val total: Int, val offset: Int) {
    val canWrite get() = access == "write"
}

@Serializable
data class UserUsage(val usedBytes: Long, val quotaBytes: Long? = null)

@Serializable
data class UploadSession(
    val id: String,
    val areaId: String,
    val path: String,
    val name: String,
    val size: Long,
    val received: Long,
    val chunkSize: Long,
    val sha256: String? = null,
    val onConflict: String,
)

@Serializable
data class UploadResult(val entry: FileEntry, val sha256: String)

@Serializable
internal data class UploadList(val items: List<UploadSession>, val maxChunk: Long)

@Serializable
internal data class UploadCreate(val area: String, val path: String, val name: String, val size: Long, val sha256: String, val onConflict: String, val modified: String)

@Serializable
internal data class PolicyRequest(val onConflict: String? = null)

@Serializable
internal data class MkdirRequest(val area: String, val path: String, val name: String, val onConflict: String = "fail")

@Serializable
internal data class PathRequest(val area: String, val path: String)

@Serializable
internal data class ItemList<T>(val items: List<T>)

/** One transfer's progress; phase is hashing, sending, receiving or retrying. */
data class TransferProgress(val phase: String, val done: Long, val total: Long)

/** What to do when the name exists. There is no silent overwrite: replace moves the old file to the trash. */
enum class ConflictPolicy(val wire: String) { Fail("fail"), Rename("rename"), Replace("replace") }

@Serializable
internal data class AreaCreate(val name: String, val path: String, val kind: String)

@Serializable
data class TrashItem(
    val id: String,
    val areaId: String,
    val originalPath: String,
    val name: String,
    val isDir: Boolean,
    val size: Long? = null,
    val deletedAt: String,
)

@Serializable
internal data class RenameRequest(val area: String, val path: String, val newName: String, val onConflict: String = "fail")

@Serializable
internal data class RestoreRequest(val onConflict: String? = null)

/** A photo or video found under a folder (GET /files/media); kind is image or video. */
@Serializable
data class MediaItem(val name: String, val path: String, val size: Long? = null, val modified: String, val kind: String) {
    val isVideo get() = kind == "video"
    fun entry() = FileEntry(name, path, isDir = false, size = size, modified = modified)
}

@Serializable
data class MediaPage(val areaId: String, val path: String, val items: List<MediaItem>, val total: Int, val offset: Int, val truncated: Boolean = false)
