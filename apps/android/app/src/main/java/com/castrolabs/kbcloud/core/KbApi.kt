package com.castrolabs.kbcloud.core

import java.io.IOException
import java.io.InputStream
import java.security.MessageDigest
import kotlinx.serialization.KSerializer
import kotlinx.serialization.json.Json
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okio.BufferedSink

/**
 * A server the user confirmed: address, pinned key and identity. Contains no secret.
 * [altUrls] are other addresses of the same server (e.g. the home Wi-Fi one and the Tailscale one);
 * every address is checked against the same pinned key.
 */
data class ServerEndpoint(val baseUrl: String, val spkiSha256: String, val serverId: String, val altUrls: List<String> = emptyList())

/**
 * First contact. [observedSpkiSha256] is the server's own key: seen directly on the connection, or, behind a public
 * domain ([viaProxy]), proven by the server's signature over a fresh nonce.
 */
data class ProbeResult(val baseUrl: String, val observedSpkiSha256: String, val info: ServerInfo, val viaProxy: Boolean = false)

/** Something to upload: a file in tests, a content:// document in the app. */
interface UploadSource {
    val name: String
    val size: Long
    /** Modification time, RFC 3339 UTC, or null when unknown. */
    val modified: String?
    fun open(offset: Long): InputStream
}

/**
 * Blocking client for the KB-CLOUD API (call it from a background thread or
 * Dispatchers.IO). Mirrors the .NET client: SPKI pinning, short-lived access
 * token refreshed with the rotating refresh token, stable error codes, and
 * resumable uploads verified by SHA-256 before the server publishes them.
 */
class KbApi(val endpoint: ServerEndpoint, private val tokens: TokenStore, http: OkHttpClient? = null) {
    private val http: OkHttpClient = http ?: httpClient(PinnedTrustManager(endpoint.spkiSha256))
    private val bases: List<HttpUrl> = (listOf(endpoint.baseUrl) + endpoint.altUrls).map { normalize(it).toHttpUrl() }.distinct()
    @Volatile private var base: HttpUrl = bases.first()
    private val lock = Any()
    /** Addresses where the server's identity was confirmed in this process (pinned key or signed proof). */
    private val verified: MutableSet<HttpUrl> = java.util.concurrent.ConcurrentHashMap.newKeySet()

    /** How the address in use reaches the server. */
    val route: Route get() = Routes.classify(base)

    /** The address in use; it changes when the current one cannot be reached and another one answers. */
    val baseUrl: String get() = base.toString()

    /** Called after switching to another address, so it can be tried first next time. */
    var onBaseChanged: ((String) -> Unit)? = null

    @Volatile private var accessToken: String? = null
    @Volatile private var memoryRefresh: String? = null // "don't remember me": kept only while the app runs

    @Volatile var currentUser: User? = null
        private set

    /** Called when the session can no longer be refreshed (sign in again). */
    var onSessionLost: (() -> Unit)? = null

    val hasStoredSession get() = tokens.load(endpoint.serverId) != null

    fun login(username: String, password: String, deviceName: String, totpCode: String? = null, recoveryCode: String? = null, remember: Boolean = true): User {
        val body = LoginRequest(username, password, deviceName.take(64), "android", totpCode?.trim()?.ifEmpty { null }, recoveryCode?.trim()?.ifEmpty { null })
        val t = call("POST", "auth/login", json(LoginRequest.serializer(), body), Tokens.serializer(), authenticated = false)!!
        accept(t, remember)
        return t.user
    }

    /** Resumes a remembered session with the stored refresh token. */
    fun resume(): Boolean {
        if (!refresh()) return false
        currentUser = call("GET", "auth/me", null, MeResponse.serializer())!!.user
        return true
    }

    fun logout() {
        try {
            if (accessToken != null) call<Unit>("POST", "auth/logout", "{}".toRequestBody(JSON), null)
        } finally {
            tokens.clear(endpoint.serverId)
            accessToken = null
            memoryRefresh = null
            currentUser = null
        }
    }

    // ---- files (ADR-0014) ----

    fun roots(): List<FileRoot> = call("GET", "files/roots", null, ItemList.serializer(FileRoot.serializer()))!!.items

    fun list(area: String, path: String, offset: Int = 0, limit: Int = 500): FileListing =
        call("GET", "files/list", null, FileListing.serializer(), query = mapOf("area" to area, "path" to path, "offset" to "$offset", "limit" to "$limit"))!!

    fun stat(area: String, path: String): FileEntry =
        call("GET", "files/stat", null, FileEntry.serializer(), query = mapOf("area" to area, "path" to path))!!

    /** Photos and videos under [path] and its subfolders, newest first. */
    fun media(area: String, path: String, offset: Int = 0, limit: Int = 300): MediaPage =
        call("GET", "files/media", null, MediaPage.serializer(), query = mapOf("area" to area, "path" to path, "offset" to "$offset", "limit" to "$limit"))!!

    /** A JPEG preview made by the server ([size] 256 or 1024); 415 file.no_preview for formats it cannot read. */
    fun thumbnail(area: String, path: String, size: Int): ByteArray =
        execute(authenticated = true) { Request.Builder().url(url("files/thumbnail", mapOf("area" to area, "path" to path, "size" to "$size"))).get() }.use { res ->
            ensureSuccess(res)
            res.body.bytes()
        }

    fun mkdir(area: String, path: String, name: String): FileEntry =
        call("POST", "files/mkdir", json(MkdirRequest.serializer(), MkdirRequest(area, path, name)), FileEntry.serializer())!!

    /** Moves to the area's trash; nothing is deleted. */
    fun trash(area: String, path: String) {
        call<Unit>("POST", "files/trash", json(PathRequest.serializer(), PathRequest(area, path)), null)
    }

    /** Renames in place; never overwrites (a clash fails with file.exists). */
    fun rename(area: String, path: String, newName: String): FileEntry =
        call("POST", "files/rename", json(RenameRequest.serializer(), RenameRequest(area, path, newName)), FileEntry.serializer())!!

    /** Trash items of an area the caller may restore, newest first. */
    fun listTrash(area: String): List<TrashItem> =
        call("GET", "files/trash", null, ItemList.serializer(TrashItem.serializer()), query = mapOf("area" to area))!!.items

    /** Restores to the original path; Rename keeps both when the name was taken meanwhile. */
    fun restore(id: String, policy: ConflictPolicy? = null): FileEntry =
        call("POST", "files/trash/$id/restore", json(RestoreRequest.serializer(), RestoreRequest(policy?.wire)), FileEntry.serializer())!!

    fun usage(): UserUsage = call("GET", "files/usage", null, UserUsage.serializer())!!

    // ---- uploads (ADR-0016) ----

    fun listUploads(): List<UploadSession> = call("GET", "files/uploads", null, UploadList.serializer())!!.items

    fun getUpload(id: String): UploadSession = call("GET", "files/uploads/$id", null, UploadSession.serializer())!!

    fun abortUpload(id: String) {
        call<Unit>("DELETE", "files/uploads/$id", null, null)
    }

    fun completeUpload(id: String, policy: ConflictPolicy? = null): UploadResult =
        call("POST", "files/uploads/$id/complete", json(PolicyRequest.serializer(), PolicyRequest(policy?.wire)), UploadResult.serializer())!!

    /**
     * Uploads [src] into [dir]. The content is checksummed first and the server
     * verifies it before publishing, so a damaged transfer is never stored. An
     * interrupted upload resumes: calling this again with the same content finds
     * the unfinished session and continues from the last confirmed byte.
     */
    fun upload(
        src: UploadSource,
        area: String,
        dir: String,
        policy: ConflictPolicy = ConflictPolicy.Fail,
        progress: (TransferProgress) -> Unit = {},
        cancelled: () -> Boolean = { false },
    ): UploadResult {
        val sha = hash(src, progress, cancelled)
        val session = listUploads().firstOrNull {
            it.areaId == area && it.path == dir && it.name == src.name && it.size == src.size && it.sha256.equals(sha, ignoreCase = true)
        } ?: call(
            "POST", "files/uploads",
            json(UploadCreate.serializer(), UploadCreate(area, dir, src.name, src.size, sha, policy.wire, src.modified ?: "")),
            UploadSession.serializer(),
        )!!
        var offset = session.received
        var failures = 0
        progress(TransferProgress("sending", offset, src.size))
        while (offset < src.size) {
            if (cancelled()) throw java.util.concurrent.CancellationException("cancelled")
            val len = minOf(session.chunkSize, src.size - offset)
            try {
                offset = putChunk(session.id, src, offset, len, progress)
                failures = 0
            } catch (e: UploadOffsetException) {
                offset = e.expected // the server is the source of truth
            } catch (e: ApiException) {
                if (!e.transient || ++failures > MAX_RETRIES || cancelled()) throw e
                progress(TransferProgress("retrying", offset, src.size))
                Thread.sleep(minOf(30_000L, 1000L shl (failures - 1)))
                offset = try { getUpload(session.id).received } catch (e2: ApiException) { if (e2.transient) offset else throw e2 }
            }
        }
        return completeUpload(session.id, if (policy == ConflictPolicy.Fail) null else policy)
    }

    private fun putChunk(id: String, src: UploadSource, offset: Long, len: Long, progress: (TransferProgress) -> Unit): Long {
        val body = object : RequestBody() {
            override fun contentType() = OCTET
            override fun contentLength() = len
            override fun writeTo(sink: BufferedSink) {
                src.open(offset).use { input ->
                    val buf = ByteArray(64 * 1024)
                    var sent = 0L
                    while (sent < len) {
                        val n = input.read(buf, 0, minOf(buf.size.toLong(), len - sent).toInt())
                        if (n < 0) throw IOException("the file got shorter while it was being sent")
                        sink.write(buf, 0, n)
                        sent += n
                        progress(TransferProgress("sending", offset + sent, src.size))
                    }
                }
            }
        }
        execute(authenticated = true) {
            Request.Builder().url(url("files/uploads/$id", mapOf("offset" to "$offset"))).put(body)
        }.use { res ->
            val confirmed = res.header("Upload-Offset")?.toLongOrNull()
            if (res.code == 409 && confirmed != null && readError(res).code == "upload.offset_mismatch") throw UploadOffsetException(confirmed)
            ensureSuccess(res)
            return confirmed ?: (offset + len)
        }
    }

    private fun hash(src: UploadSource, progress: (TransferProgress) -> Unit, cancelled: () -> Boolean): String {
        val md = MessageDigest.getInstance("SHA-256")
        var done = 0L
        var last = 0L
        src.open(0).use { input ->
            val buf = ByteArray(1 shl 20)
            while (true) {
                if (cancelled()) throw java.util.concurrent.CancellationException("cancelled")
                val n = input.read(buf)
                if (n < 0) break
                md.update(buf, 0, n)
                done += n
                if (done - last >= 16L shl 20) { progress(TransferProgress("hashing", done, src.size)); last = done }
            }
        }
        if (done != src.size) throw IOException("the file changed while it was being read")
        progress(TransferProgress("hashing", done, src.size))
        return md.digest().joinToString("") { "%02x".format(it) }
    }

    /**
     * Opens a download, resuming from [have] bytes when [ifRange] (the entry's
     * modification time) still matches; the caller writes to a partial file and
     * renames it only when complete. Returns the response (206 resumes, 200 restarts).
     */
    fun openDownload(area: String, path: String, have: Long = 0, ifRange: String? = null): Response {
        val res = execute(authenticated = true) {
            Request.Builder().url(url("files/download", mapOf("area" to area, "path" to path))).get().apply {
                if (have > 0 && ifRange != null) {
                    header("Range", "bytes=$have-")
                    // HTTP-date form, compared by the server with Last-Modified: if the
                    // file changed, it answers 200 with the whole file instead of a mismatched tail.
                    header("If-Range", httpDate(ifRange))
                }
            }
        }
        if (!res.isSuccessful) res.use { ensureSuccess(it) }
        return res
    }

    /** Server version, oldest accepted app version and the latest verified release (ADR-0038). */
    fun updates(): ClientUpdates = call("GET", "updates", null, ClientUpdates.serializer())!!

    /** Opens a package kept by the server; [UpdateFiles.download] checks it. */
    fun openUpdate(name: String): Response {
        val res = execute(authenticated = true) {
            Request.Builder().url(url("updates/files/" + name.replace("/", ""), emptyMap())).get()
        }
        if (!res.isSuccessful) res.use { ensureSuccess(it) }
        return res
    }

    /** Admin-only API, not used by the app: lets the integration tests register a storage area. */
    internal fun adminCreateArea(name: String, path: String) {
        call<Unit>("POST", "admin/storage/areas", json(AreaCreate.serializer(), AreaCreate(name, path, "folder")), null)
    }

    // ---- plumbing ----

    private fun accept(t: Tokens, remember: Boolean) {
        accessToken = t.accessToken
        currentUser = t.user
        if (remember) {
            tokens.save(endpoint.serverId, t.refreshToken)
            memoryRefresh = null
        } else {
            tokens.clear(endpoint.serverId)
            memoryRefresh = t.refreshToken
        }
    }

    private fun refresh(): Boolean = synchronized(lock) {
        val stored = tokens.load(endpoint.serverId)
        val rt = stored ?: memoryRefresh ?: return false
        try {
            val t = call("POST", "auth/refresh", json(RefreshRequest.serializer(), RefreshRequest(rt)), Tokens.serializer(), authenticated = false)!!
            accept(t, remember = stored != null)
            true
        } catch (e: ApiException) {
            if (e.transient) throw e
            tokens.clear(endpoint.serverId) // revoked, expired or reused: sign in again
            memoryRefresh = null
            accessToken = null
            false
        }
    }

    private fun <T> call(
        method: String,
        path: String,
        body: RequestBody?,
        serializer: KSerializer<T>?,
        authenticated: Boolean = true,
        query: Map<String, String> = emptyMap(),
    ): T? {
        execute(authenticated) { Request.Builder().url(url(path, query)).method(method, body) }.use { res ->
            ensureSuccess(res)
            if (serializer == null || res.code == 204) return null
            return JSON_CODEC.decodeFromString(serializer, res.body.string())
        }
    }

    /** Sends a request; on 401 refreshes once and retries (bodies here are replayable). */
    private fun execute(authenticated: Boolean, build: () -> Request.Builder): Response {
        for (attempt in 0..1) {
            val b = build().header("Accept", "application/json")
            if (authenticated) accessToken?.let { b.header("Authorization", "Bearer $it") }
            val res = try {
                ensureVerified(base)
                http.newCall(b.build()).execute()
            } catch (e: IOException) {
                failover(e, authenticated, build) ?: throw ApiException.unreachable(e)
            }
            if (res.code == 401 && authenticated && attempt == 0) {
                res.close()
                if (refresh()) continue
                onSessionLost?.invoke()
                throw ApiException(401, "unauthorized", "session expired")
            }
            return res
        }
        throw IllegalStateException("unreachable")
    }

    /**
     * The address in use could not even be connected to (the request never left the phone): tries the
     * server's other addresses, e.g. the Tailscale one when away from home Wi-Fi. Errors after the
     * connection was made are not retried here, so a request is never sent twice.
     */
    private fun failover(e: IOException, authenticated: Boolean, build: () -> Request.Builder): Response? {
        if (bases.size < 2 || !connectFailure(e)) return null
        val failed = base
        for (candidate in bases) {
            if (candidate == failed) continue
            base = candidate
            val b = build().header("Accept", "application/json")
            if (authenticated) accessToken?.let { b.header("Authorization", "Bearer $it") }
            try {
                try {
                    ensureVerified(candidate)
                } catch (notThisServer: ApiException) {
                    continue // answers, but is not this server: never send it the request
                }
                val res = http.newCall(b.build()).execute()
                onBaseChanged?.invoke(candidate.toString())
                return res
            } catch (next: IOException) {
                if (!connectFailure(next)) {
                    onBaseChanged?.invoke(candidate.toString())
                    throw ApiException.unreachable(next)
                }
            }
        }
        base = failed
        return null
    }

    /**
     * Confirms, once per address, that the server answering there is the pinned one before anything else is
     * sent to it: either the connection presented the pinned key, or (behind a public domain whose certificate
     * the system CAs trust) the server signed a fresh nonce with that key. Throws ApiException when it is not
     * this server, IOException when the address cannot be reached.
     */
    private fun ensureVerified(b: HttpUrl) {
        if (b in verified) return
        if (!identityAt(http, b, endpoint.spkiSha256, endpoint.serverId)) {
            throw ApiException(0, "service_unavailable", "the server at ${b.host} could not prove it is ${endpoint.serverId}")
        }
        verified += b
    }

    /**
     * Probes every known address in parallel and switches to the preferred one that answers and proves its
     * identity: the home network first, then the VPN, then a public domain. Returns the address now in use,
     * or null when none answered (offline). Nothing but the public proof endpoint is contacted.
     */
    fun selectBest(timeoutSeconds: Long = 5): String? {
        val quick = http.newBuilder()
            .connectTimeout(timeoutSeconds, java.util.concurrent.TimeUnit.SECONDS)
            .callTimeout(timeoutSeconds + 3, java.util.concurrent.TimeUnit.SECONDS)
            .build()
        val pool = java.util.concurrent.Executors.newFixedThreadPool(bases.size)
        try {
            val tasks = bases.associateWith { b ->
                pool.submit<Boolean> { runCatching { identityAt(quick, b, endpoint.spkiSha256, endpoint.serverId) }.getOrDefault(false) }
            }
            val ok = Routes.ordered(bases) { it }.firstOrNull { b ->
                runCatching { tasks.getValue(b).get(timeoutSeconds + 4, java.util.concurrent.TimeUnit.SECONDS) }.getOrDefault(false)
            } ?: return null
            verified += ok
            if (ok != base) {
                base = ok
                onBaseChanged?.invoke(ok.toString())
            }
            return ok.toString()
        } finally {
            pool.shutdownNow()
        }
    }

    /** The phone changed networks (Wi-Fi ↔ mobile data): drop connections made on the previous one. */
    fun networkChanged() {
        http.connectionPool.evictAll()
    }

    private fun url(path: String, query: Map<String, String>): HttpUrl {
        val b = base.newBuilder()
        API_PREFIX.trim('/').split('/').forEach { b.addPathSegment(it) }
        path.split('/').forEach { b.addPathSegment(it) } // ids and fixed segments only; user paths go in the query
        query.forEach { (k, v) -> b.addQueryParameter(k, v) }
        return b.build()
    }

    companion object {
        /** Failures that happen before any byte of the request is sent: safe to try another address. */
        internal fun connectFailure(e: IOException): Boolean = when (e) {
            is java.net.ConnectException, is java.net.NoRouteToHostException, is java.net.UnknownHostException -> true
            is java.net.SocketTimeoutException -> e.message?.contains("connect", ignoreCase = true) == true
            else -> false
        }

        private const val API_PREFIX = "/api/v1/"
        private const val MAX_RETRIES = 6
        internal val JSON = "application/json; charset=utf-8".toMediaType()
        private val OCTET = "application/octet-stream".toMediaType()
        internal val JSON_CODEC = Json { ignoreUnknownKeys = true; explicitNulls = false }

        private fun <T> json(s: KSerializer<T>, v: T) = JSON_CODEC.encodeToString(s, v).toRequestBody(JSON)

        internal fun httpDate(rfc3339: String): String =
            java.time.format.DateTimeFormatter.RFC_1123_DATE_TIME.format(java.time.OffsetDateTime.parse(rfc3339).atZoneSameInstant(java.time.ZoneOffset.UTC))

        fun normalize(url: String): String {
            val u = url.trim().let { if ("://" in it) it else "https://$it" }.trimEnd('/') + "/"
            require(u.startsWith("https://")) { "only https:// servers are supported" }
            return u
        }

        internal fun readError(res: Response): ErrorBody =
            try { JSON_CODEC.decodeFromString(ErrorEnvelope.serializer(), res.body.string()).error } catch (_: Exception) { null }
                ?: ErrorBody(if (res.code >= 500) "service_unavailable" else "bad_request")

        internal fun ensureSuccess(res: Response) {
            if (res.isSuccessful) return
            val e = readError(res)
            throw ApiException(res.code, e.code, e.message)
        }

        /**
         * First contact (trust on first use): fetches the public /server/info and
         * reports the key actually presented. No credentials are sent before the
         * user compares the fingerprint with the one shown on the server.
         */
        fun probe(baseUrl: String): ProbeResult {
            val norm = normalize(baseUrl)
            val tm = RecordingTrustManager()
            val client = httpClient(tm, readTimeoutSeconds = 15)
            val info = try {
                client.newCall(Request.Builder().url(norm.toHttpUrl().newBuilder().addPathSegments("api/v1/server/info").build()).build()).execute().use { res ->
                    ensureSuccess(res)
                    JSON_CODEC.decodeFromString(ServerInfo.serializer(), res.body.string())
                }
            } catch (e: IOException) {
                throw ApiException.unreachable(e)
            }
            val observed = tm.observed
            if (observed != null && Fingerprint.matches(info.spkiSha256, observed)) return ProbeResult(norm, observed, info)
            // Another key on the wire: only acceptable for a public domain in front of the server, with a
            // certificate the system CAs trust for that name, and if the server proves it holds the key it claims.
            val proved = try {
                identityAt(httpClient(PinnedTrustManager(info.spkiSha256), readTimeoutSeconds = 15), norm.toHttpUrl(), info.spkiSha256, info.serverId)
            } catch (e: IOException) {
                throw ApiException(0, "service_unavailable", "presented key does not match the server identity", e)
            }
            if (!proved) throw ApiException(0, "service_unavailable", "presented key does not match the server identity")
            return ProbeResult(norm, info.spkiSha256, info, viaProxy = true)
        }

        /**
         * True when the server at [base] is the one with key [pin]: the connection presented that key, or the
         * server signed a fresh nonce with it (GET /server/proof, public). False when it answered but is not;
         * IOException when it could not be reached or its certificate is not trusted.
         */
        internal fun identityAt(client: OkHttpClient, base: HttpUrl, pin: String, serverId: String): Boolean {
            val nonce = Proof.nonce()
            val url = base.newBuilder().addPathSegments("api/v1/server/proof").addQueryParameter("nonce", nonce).build()
            client.newCall(Request.Builder().url(url).header("Accept", "application/json").build()).execute().use { res ->
                val leaf = res.handshake?.peerCertificates?.firstOrNull() as? java.security.cert.X509Certificate
                if (leaf != null && Fingerprint.matches(pin, Fingerprint.compute(leaf))) return true
                if (!res.isSuccessful) return false
                val p = try { JSON_CODEC.decodeFromString(ServerProof.serializer(), res.body.string()) } catch (e: Exception) { return false }
                return Proof.verify(p, pin, serverId, nonce)
            }
        }
    }
}
