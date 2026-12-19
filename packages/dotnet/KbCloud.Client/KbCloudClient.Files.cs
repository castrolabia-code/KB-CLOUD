using System.Globalization;
using System.Net;
using System.Net.Http.Headers;
using System.Net.Http.Json;
using System.Security.Authentication;
using System.Security.Cryptography;

namespace KbCloud.Client;

// Explorer API (ADR-0014/0015) and resumable transfers (ADR-0016).
public sealed partial class KbCloudClient
{
    private const int MaxRetries = 6;
    private const int IoBuffer = 64 * 1024;

    /// <summary>Upload speed limit shared by every upload of this client (0 = none).</summary>
    public BandwidthLimit UploadLimit { get; } = new();

    /// <summary>Download speed limit shared by every download of this client (0 = none).</summary>
    public BandwidthLimit DownloadLimit { get; } = new();

    private static string Q(string area, string path) =>
        $"area={Uri.EscapeDataString(area)}&path={Uri.EscapeDataString(path)}";

    internal static string PolicyName(ConflictPolicy p) => p switch
    {
        ConflictPolicy.Rename => "rename",
        ConflictPolicy.Replace => "replace",
        _ => "fail",
    };

    public async Task<IReadOnlyList<FileRoot>> GetFileRootsAsync(CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "files/roots", null, FileJson.Default.ItemListFileRoot, true, ct).ConfigureAwait(false))!.Items;

    public async Task<FileListing> ListAsync(string area, string path, int offset = 0, int limit = 500, CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, $"files/list?{Q(area, path)}&offset={offset}&limit={limit}", null, FileJson.Default.FileListing, true, ct).ConfigureAwait(false))!;

    public async Task<FileEntry> StatAsync(string area, string path, CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, $"files/stat?{Q(area, path)}", null, FileJson.Default.FileEntry, true, ct).ConfigureAwait(false))!;

    /// <summary>Stat that reports a missing name as null instead of throwing.</summary>
    public async Task<FileEntry?> TryStatAsync(string area, string path, CancellationToken ct = default)
    {
        try
        {
            return await StatAsync(area, path, ct).ConfigureAwait(false);
        }
        catch (ApiException e) when (e.Code == "file.not_found")
        {
            return null;
        }
    }

    public async Task<FileEntry> MkdirAsync(string area, string path, string name, ConflictPolicy policy = ConflictPolicy.Fail, CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Post, "files/mkdir",
            JsonContent.Create(new MkdirRequest(area, path, name, PolicyName(policy)), FileJson.Default.MkdirRequest),
            FileJson.Default.FileEntry, true, ct).ConfigureAwait(false))!;

    public async Task<FileEntry> RenameAsync(string area, string path, string newName, ConflictPolicy policy = ConflictPolicy.Fail, CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Post, "files/rename",
            JsonContent.Create(new RenameRequest(area, path, newName, PolicyName(policy)), FileJson.Default.RenameRequest),
            FileJson.Default.FileEntry, true, ct).ConfigureAwait(false))!;

    public Task<TransferResult> CopyAsync(string area, string path, string toArea, string toPath, ConflictPolicy policy = ConflictPolicy.Fail, CancellationToken ct = default) =>
        Transfer("files/copy", area, path, toArea, toPath, policy, ct);

    public Task<TransferResult> MoveAsync(string area, string path, string toArea, string toPath, ConflictPolicy policy = ConflictPolicy.Fail, CancellationToken ct = default) =>
        Transfer("files/move", area, path, toArea, toPath, policy, ct);

    private async Task<TransferResult> Transfer(string op, string area, string path, string toArea, string toPath, ConflictPolicy policy, CancellationToken ct) =>
        (await SendAsync(HttpMethod.Post, op,
            JsonContent.Create(new TransferRequest(area, path, toArea, toPath, PolicyName(policy)), FileJson.Default.TransferRequest),
            FileJson.Default.TransferResult, true, ct).ConfigureAwait(false))!;

    public async Task<TrashItem> TrashAsync(string area, string path, CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Post, "files/trash",
            JsonContent.Create(new PathRequest(area, path), FileJson.Default.PathRequest),
            FileJson.Default.TrashItem, true, ct).ConfigureAwait(false))!;

    public async Task<IReadOnlyList<TrashItem>> ListTrashAsync(string? area = null, CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "files/trash" + (area is null ? "" : "?area=" + Uri.EscapeDataString(area)), null,
            FileJson.Default.ItemListTrashItem, true, ct).ConfigureAwait(false))!.Items;

    public async Task<FileEntry> RestoreAsync(string trashId, ConflictPolicy policy = ConflictPolicy.Fail, CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Post, $"files/trash/{Uri.EscapeDataString(trashId)}/restore",
            JsonContent.Create(new PolicyRequest(PolicyName(policy)), FileJson.Default.PolicyRequest),
            FileJson.Default.FileEntry, true, ct).ConfigureAwait(false))!;

    /// <summary>Deletes a trash item for good (administrators only).</summary>
    public Task PurgeAsync(string trashId, CancellationToken ct = default) =>
        SendAsync<object>(HttpMethod.Delete, $"files/trash/{Uri.EscapeDataString(trashId)}", null, null, true, ct);

    public async Task<UserUsage> GetMyUsageAsync(CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "files/usage", null, FileJson.Default.UserUsage, true, ct).ConfigureAwait(false))!;

    /// <summary>Registers a storage area (administrators, from the server itself).</summary>
    public async Task<StorageArea> CreateAreaAsync(string name, string path, string kind = "folder", CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Post, "admin/storage/areas",
            JsonContent.Create(new AreaCreate(name, path, kind), FileJson.Default.AreaCreate),
            FileJson.Default.StorageArea, true, ct).ConfigureAwait(false))!;

    // ---- Uploads -------------------------------------------------------

    public async Task<IReadOnlyList<UploadSession>> ListUploadsAsync(CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "files/uploads", null, FileJson.Default.UploadList, true, ct).ConfigureAwait(false))!.Items;

    public async Task<UploadSession> GetUploadAsync(string id, CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "files/uploads/" + Uri.EscapeDataString(id), null, FileJson.Default.UploadSession, true, ct).ConfigureAwait(false))!;

    /// <summary>Cancels an upload; the server deletes its partial data.</summary>
    public Task AbortUploadAsync(string id, CancellationToken ct = default) =>
        SendAsync<object>(HttpMethod.Delete, "files/uploads/" + Uri.EscapeDataString(id), null, null, true, ct);

    /// <summary>
    /// Uploads a local file into <paramref name="dir"/> of an area. The file is
    /// checksummed first and the server verifies the SHA-256 before publishing,
    /// so a damaged transfer is never stored. An interrupted upload (dropped
    /// connection, app closed) resumes from the last confirmed byte: calling
    /// this again with the same file finds the unfinished session. On a name
    /// clash with <see cref="ConflictPolicy.Fail"/> it throws <c>file.exists</c>
    /// and keeps the session, so a second call with another policy publishes
    /// without sending the data again.
    /// </summary>
    public async Task<UploadResult> UploadFileAsync(string localPath, string area, string dir, string? name = null,
        ConflictPolicy policy = ConflictPolicy.Fail, IProgress<TransferProgress>? progress = null, CancellationToken ct = default)
    {
        var info = new FileInfo(localPath);
        if (!info.Exists)
        {
            throw new FileNotFoundException("local file not found", localPath);
        }
        name ??= info.Name;
        var size = info.Length;
        var modified = new DateTimeOffset(info.LastWriteTimeUtc, TimeSpan.Zero);
        var sha = await HashFileAsync(localPath, progress, ct).ConfigureAwait(false);
        if (new FileInfo(localPath).Length != size)
        {
            throw new IOException("the file changed while it was being read");
        }

        var session = (await ListUploadsAsync(ct).ConfigureAwait(false)).FirstOrDefault(u =>
            u.AreaId == area && u.Path == dir && u.Name == name && u.Size == size &&
            string.Equals(u.Sha256, sha, StringComparison.OrdinalIgnoreCase));
        session ??= (await SendAsync(HttpMethod.Post, "files/uploads",
            JsonContent.Create(new UploadCreate(area, dir, name, size, sha, PolicyName(policy),
                modified.ToString("yyyy-MM-ddTHH:mm:ss.fffZ", CultureInfo.InvariantCulture)), FileJson.Default.UploadCreate),
            FileJson.Default.UploadSession, true, ct).ConfigureAwait(false))!;

        var offset = session.Received;
        var failures = 0;
        progress?.Report(new TransferProgress("sending", offset, size));
        while (offset < size)
        {
            var limit = UploadLimit.BytesPerSecond;
            // Smaller chunks under a speed limit keep each request short (~10 s).
            var chunk = limit > 0 ? Math.Clamp(limit * 10, 256L << 10, session.ChunkSize) : session.ChunkSize;
            var len = Math.Min(chunk, size - offset);
            try
            {
                offset = await PutChunkAsync(session.Id, localPath, offset, len, size, progress, ct).ConfigureAwait(false);
                failures = 0;
            }
            catch (UploadOffsetException e)
            {
                offset = e.Expected; // the server is the source of truth
            }
            catch (ApiException e) when (IsTransient(e) && ++failures <= MaxRetries && !ct.IsCancellationRequested)
            {
                progress?.Report(new TransferProgress("retrying", offset, size));
                await Task.Delay(Backoff(failures), ct).ConfigureAwait(false);
                try
                {
                    offset = (await GetUploadAsync(session.Id, ct).ConfigureAwait(false)).Received;
                }
                catch (ApiException e2) when (IsTransient(e2))
                {
                    // Still offline; the next attempt retries.
                }
            }
        }
        return await CompleteUploadAsync(session.Id, policy == ConflictPolicy.Fail ? null : policy, ct).ConfigureAwait(false);
    }

    /// <summary>Publishes a fully received upload. policy overrides the one chosen at creation.</summary>
    public async Task<UploadResult> CompleteUploadAsync(string id, ConflictPolicy? policy = null, CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Post, $"files/uploads/{Uri.EscapeDataString(id)}/complete",
            JsonContent.Create(new PolicyRequest(policy is { } p ? PolicyName(p) : null), FileJson.Default.PolicyRequest),
            FileJson.Default.UploadResult, true, ct).ConfigureAwait(false))!;

    private static bool IsTransient(ApiException e) =>
        e.Status == 0 || (int)e.Status >= 500 || e.Status == HttpStatusCode.TooManyRequests ||
        e.Code is "service_unavailable" or "storage.area_unavailable";

    private static TimeSpan Backoff(int failures) =>
        TimeSpan.FromMilliseconds(Math.Min(30_000, 1000 * Math.Pow(2, failures - 1)));

    private static async Task<string> HashFileAsync(string path, IProgress<TransferProgress>? progress, CancellationToken ct)
    {
        using var h = IncrementalHash.CreateHash(HashAlgorithmName.SHA256);
        await using var fs = new FileStream(path, FileMode.Open, FileAccess.Read, FileShare.Read, IoBuffer, FileOptions.Asynchronous | FileOptions.SequentialScan);
        var buf = new byte[1 << 20];
        long done = 0;
        var total = fs.Length;
        var lastReport = 0L;
        int n;
        while ((n = await fs.ReadAsync(buf, ct).ConfigureAwait(false)) > 0)
        {
            h.AppendData(buf, 0, n);
            done += n;
            if (done - lastReport >= 16 << 20 || done == total)
            {
                progress?.Report(new TransferProgress("hashing", done, total));
                lastReport = done;
            }
        }
        return Convert.ToHexStringLower(h.GetHashAndReset());
    }

    /// <summary>Sends one chunk; returns the new confirmed offset.</summary>
    private async Task<long> PutChunkAsync(string id, string localPath, long offset, long len, long total,
        IProgress<TransferProgress>? progress, CancellationToken ct)
    {
        var limit = UploadLimit.BytesPerSecond;
        // Generous deadline: the minimum plus the time the speed limit implies.
        var timeout = TimeSpan.FromSeconds(120 + (limit > 0 ? len / (double)limit : 0));
        using var res = await SendRawAsync(() =>
        {
            var fs = new FileStream(localPath, FileMode.Open, FileAccess.Read, FileShare.Read, IoBuffer, FileOptions.Asynchronous);
            fs.Seek(offset, SeekOrigin.Begin);
            var body = new SliceStream(fs, len, UploadLimit, n => progress?.Report(new TransferProgress("sending", offset + n, total)));
            var content = new StreamContent(body, IoBuffer);
            content.Headers.ContentType = new MediaTypeHeaderValue("application/octet-stream");
            content.Headers.ContentLength = len;
            return new HttpRequestMessage(HttpMethod.Put, Url($"files/uploads/{Uri.EscapeDataString(id)}?offset={offset}"))
            {
                Content = content,
            };
        }, HttpCompletionOption.ResponseContentRead, timeout, ct).ConfigureAwait(false);
        var confirmed = res.Headers.TryGetValues("Upload-Offset", out var v) && long.TryParse(v.FirstOrDefault(), out var o) ? o : (long?)null;
        if (res.StatusCode == HttpStatusCode.Conflict && confirmed is long expected)
        {
            var err = await ReadError(res, ct).ConfigureAwait(false);
            if (err == "upload.offset_mismatch")
            {
                throw new UploadOffsetException(expected);
            }
        }
        await EnsureSuccess(res, ct).ConfigureAwait(false);
        return confirmed ?? offset + len;
    }

    private static async Task<string?> ReadError(HttpResponseMessage res, CancellationToken ct)
    {
        try
        {
            await res.Content.LoadIntoBufferAsync(ct).ConfigureAwait(false);
            return (await res.Content.ReadFromJsonAsync(ApiJson.Default.ErrorEnvelope, ct).ConfigureAwait(false))?.Error?.Code;
        }
        catch (System.Text.Json.JsonException)
        {
            return null;
        }
    }

    // ---- Downloads -----------------------------------------------------

    /// <summary>
    /// Downloads a file to <paramref name="destination"/>. Data goes to
    /// "destination.kbpart" first and is renamed only when complete and of the
    /// expected size; an existing destination is never overwritten. A dropped
    /// connection resumes with an HTTP range request, and a ".kbpart" left by
    /// an earlier attempt is continued if the server file has not changed.
    /// </summary>
    public async Task<FileEntry> DownloadFileAsync(string area, string path, string destination,
        IProgress<TransferProgress>? progress = null, CancellationToken ct = default)
    {
        var st = await StatAsync(area, path, ct).ConfigureAwait(false);
        if (st.IsDir || st.Size is not long size)
        {
            throw new ApiException(HttpStatusCode.UnprocessableEntity, "file.is_directory", "folders cannot be downloaded as a file");
        }
        if (File.Exists(destination))
        {
            throw new IOException("destination already exists");
        }
        var part = destination + ".kbpart";
        var failures = 0;
        for (; ; )
        {
            var have = File.Exists(part) ? new FileInfo(part).Length : 0;
            if (have > size)
            {
                File.Delete(part);
                have = 0;
            }
            try
            {
                if (have < size || size == 0)
                {
                    await ReceiveAsync(area, path, part, have, size, st.Modified, progress, ct).ConfigureAwait(false);
                }
                if (new FileInfo(part).Length != size)
                {
                    throw new ApiException("server unreachable", new IOException("incomplete download"));
                }
                File.Move(part, destination, overwrite: false);
                progress?.Report(new TransferProgress("receiving", size, size));
                return st;
            }
            catch (ApiException e) when (IsTransient(e) && ++failures <= MaxRetries && !ct.IsCancellationRequested)
            {
                progress?.Report(new TransferProgress("retrying", File.Exists(part) ? new FileInfo(part).Length : 0, size));
                await Task.Delay(Backoff(failures), ct).ConfigureAwait(false);
            }
        }
    }

    private async Task ReceiveAsync(string area, string path, string part, long have, long size, DateTimeOffset modified,
        IProgress<TransferProgress>? progress, CancellationToken ct)
    {
        using var res = await SendRawAsync(() =>
        {
            var req = new HttpRequestMessage(HttpMethod.Get, Url($"files/download?{Q(area, path)}"));
            if (have > 0)
            {
                req.Headers.Range = new RangeHeaderValue(have, null);
                // Only continue if the file is the one we started with.
                req.Headers.IfRange = new RangeConditionHeaderValue(modified);
            }
            return req;
        }, HttpCompletionOption.ResponseHeadersRead, TimeSpan.FromSeconds(60), ct).ConfigureAwait(false);
        if (res.StatusCode == HttpStatusCode.RequestedRangeNotSatisfiable)
        {
            File.Delete(part);
            throw new ApiException("server unreachable", new IOException("range no longer valid; restarting"));
        }
        await EnsureSuccess(res, ct).ConfigureAwait(false);
        var append = res.StatusCode == HttpStatusCode.PartialContent;
        var done = append ? have : 0;
        await using var file = new FileStream(part, append ? FileMode.Append : FileMode.Create, FileAccess.Write, FileShare.None, IoBuffer, FileOptions.Asynchronous);
        try
        {
            await using var body = await res.Content.ReadAsStreamAsync(ct).ConfigureAwait(false);
            var buf = new byte[IoBuffer];
            int n;
            while (true)
            {
                // A stalled connection (no bytes for 60 s) counts as dropped.
                using var stall = CancellationTokenSource.CreateLinkedTokenSource(ct);
                stall.CancelAfter(TimeSpan.FromSeconds(60));
                n = await body.ReadAsync(buf, stall.Token).ConfigureAwait(false);
                if (n == 0)
                {
                    break;
                }
                await DownloadLimit.WaitAsync(n, ct).ConfigureAwait(false);
                await file.WriteAsync(buf.AsMemory(0, n), ct).ConfigureAwait(false);
                done += n;
                progress?.Report(new TransferProgress("receiving", done, size));
            }
            await file.FlushAsync(ct).ConfigureAwait(false);
        }
        catch (Exception e) when (e is IOException or HttpRequestException || (e is OperationCanceledException && !ct.IsCancellationRequested))
        {
            await file.FlushAsync(CancellationToken.None).ConfigureAwait(false);
            throw new ApiException("server unreachable", e);
        }
    }

    /// <summary>
    /// Streams bytes [<paramref name="offset"/>, offset + <paramref name="length"/>) of a server file to
    /// <paramref name="sink"/>, but only while the file is still the version last modified at
    /// <paramref name="modified"/> (HTTP If-Range): if it changed, nothing is sent and
    /// <see cref="RemoteFileChangedException"/> is thrown, so on-demand files never mix two versions.
    /// </summary>
    public async Task ReadRangeAsync(string area, string path, long offset, long length, DateTimeOffset modified,
        Func<ReadOnlyMemory<byte>, CancellationToken, ValueTask> sink, CancellationToken ct = default)
    {
        ArgumentNullException.ThrowIfNull(sink);
        ArgumentOutOfRangeException.ThrowIfNegative(offset);
        if (length <= 0)
        {
            return;
        }
        using var res = await SendRawAsync(() =>
        {
            var req = new HttpRequestMessage(HttpMethod.Get, Url($"files/download?{Q(area, path)}"));
            req.Headers.Range = new RangeHeaderValue(offset, offset + length - 1);
            req.Headers.IfRange = new RangeConditionHeaderValue(modified);
            return req;
        }, HttpCompletionOption.ResponseHeadersRead, TimeSpan.FromSeconds(60), ct).ConfigureAwait(false);
        if (res.StatusCode is HttpStatusCode.OK or HttpStatusCode.RequestedRangeNotSatisfiable)
        {
            // 200 means If-Range did not match (the whole new file would follow); 416 that it shrank.
            throw new RemoteFileChangedException(path);
        }
        await EnsureSuccess(res, ct).ConfigureAwait(false);
        var buf = new byte[IoBuffer];
        long done = 0;
        try
        {
            await using var body = await res.Content.ReadAsStreamAsync(ct).ConfigureAwait(false);
            while (done < length)
            {
                using var stall = CancellationTokenSource.CreateLinkedTokenSource(ct);
                stall.CancelAfter(TimeSpan.FromSeconds(60));
                var n = await body.ReadAsync(buf.AsMemory(0, (int)Math.Min(buf.Length, length - done)), stall.Token).ConfigureAwait(false);
                if (n == 0)
                {
                    break;
                }
                await DownloadLimit.WaitAsync(n, ct).ConfigureAwait(false);
                await sink(buf.AsMemory(0, n), ct).ConfigureAwait(false);
                done += n;
            }
        }
        catch (Exception e) when (e is IOException or HttpRequestException || (e is OperationCanceledException && !ct.IsCancellationRequested))
        {
            throw new ApiException("server unreachable", e);
        }
        if (done != length)
        {
            throw new ApiException("server unreachable", new IOException("incomplete range"));
        }
    }

    // ---- Raw requests --------------------------------------------------

    /// <summary>Sends a request built by <paramref name="build"/> (called again
    /// after a token refresh) and returns the response unchecked.</summary>
    private async Task<HttpResponseMessage> SendRawAsync(Func<HttpRequestMessage> build, HttpCompletionOption completion,
        TimeSpan timeout, CancellationToken ct)
    {
        var failedOver = false;
        for (var attempt = 0; ; attempt++)
        {
            using var req = build();
            if (_accessToken is not null)
            {
                req.Headers.Authorization = new AuthenticationHeaderValue("Bearer", _accessToken);
            }
            HttpResponseMessage res;
            HttpRequestException? connectError = null;
            using var deadline = CancellationTokenSource.CreateLinkedTokenSource(ct);
            deadline.CancelAfter(timeout);
            try
            {
                await EnsureVerifiedAsync(_base, ct).ConfigureAwait(false);
                res = await Http(_base).SendAsync(req, completion, deadline.Token).ConfigureAwait(false);
            }
            catch (HttpRequestException e) when (ConnectFailure(e) && !failedOver)
            {
                connectError = e;
                res = null!;
            }
            catch (HttpRequestException e)
            {
                throw new ApiException(e.InnerException is AuthenticationException ? "server identity changed" : "server unreachable", e);
            }
            catch (OperationCanceledException e) when (!ct.IsCancellationRequested)
            {
                throw new ApiException("server unreachable", new TimeoutException("request timed out", e));
            }
            catch (IOException e)
            {
                throw new ApiException("server unreachable", e);
            }
            if (connectError is not null)
            {
                failedOver = true; // nothing was sent: try the server's other addresses once
                if (await FailoverAsync(ct).ConfigureAwait(false))
                {
                    attempt--;
                    continue;
                }
                throw new ApiException("server unreachable", connectError);
            }
            if (res.StatusCode == HttpStatusCode.Unauthorized && attempt == 0)
            {
                res.Dispose();
                if (await RefreshAsync(ct).ConfigureAwait(false))
                {
                    continue;
                }
                SessionLost?.Invoke(this, EventArgs.Empty);
                throw new ApiException(HttpStatusCode.Unauthorized, "unauthorized", "session expired");
            }
            return res;
        }
    }
}

/// <summary>The server confirmed a different offset than the one sent.</summary>
internal sealed class UploadOffsetException(long expected) : Exception("upload offset mismatch")
{
    public long Expected { get; } = expected;
}

/// <summary>
/// Token-bucket speed limit. 0 means unlimited; the value can change while
/// transfers run and applies from their next read.
/// </summary>
public sealed class BandwidthLimit
{
    private readonly Lock _lock = new();
    private long _bytesPerSecond;
    private double _tokens;
    private long _last = System.Diagnostics.Stopwatch.GetTimestamp();

    public long BytesPerSecond
    {
        get => Interlocked.Read(ref _bytesPerSecond);
        set => Interlocked.Exchange(ref _bytesPerSecond, Math.Max(0, value));
    }

    public async ValueTask WaitAsync(int bytes, CancellationToken ct)
    {
        for (; ; )
        {
            var bps = BytesPerSecond;
            if (bps <= 0)
            {
                return;
            }
            double missing;
            lock (_lock)
            {
                var now = System.Diagnostics.Stopwatch.GetTimestamp();
                _tokens = Math.Min(bps, _tokens + (now - _last) * (double)bps / System.Diagnostics.Stopwatch.Frequency);
                _last = now;
                if (_tokens >= bytes || _tokens >= bps)
                {
                    _tokens -= bytes;
                    return;
                }
                missing = Math.Min(bytes, bps) - _tokens;
            }
            await Task.Delay(TimeSpan.FromSeconds(Math.Max(0.005, missing / bps)), ct).ConfigureAwait(false);
        }
    }
}

/// <summary>Read-only window of <c>length</c> bytes over a stream it owns,
/// paced by a <see cref="BandwidthLimit"/> and reporting bytes read.</summary>
internal sealed class SliceStream(Stream inner, long length, BandwidthLimit limit, Action<long> onRead) : Stream
{
    private long _read;

    public override bool CanRead => true;
    public override bool CanSeek => false;
    public override bool CanWrite => false;
    public override long Length => length;
    public override long Position { get => _read; set => throw new NotSupportedException(); }

    public override int Read(byte[] buffer, int offset, int count) =>
        ReadAsync(buffer.AsMemory(offset, count)).AsTask().GetAwaiter().GetResult();

    public override async ValueTask<int> ReadAsync(Memory<byte> buffer, CancellationToken cancellationToken = default)
    {
        var want = (int)Math.Min(buffer.Length, length - _read);
        if (want <= 0)
        {
            return 0;
        }
        await limit.WaitAsync(want, cancellationToken).ConfigureAwait(false);
        var n = await inner.ReadAsync(buffer[..want], cancellationToken).ConfigureAwait(false);
        if (n == 0)
        {
            throw new IOException("the local file became shorter during the upload");
        }
        _read += n;
        onRead(_read);
        return n;
    }

    public override Task<int> ReadAsync(byte[] buffer, int offset, int count, CancellationToken cancellationToken) =>
        ReadAsync(buffer.AsMemory(offset, count), cancellationToken).AsTask();

    public override void Flush() { }
    public override long Seek(long offset, SeekOrigin origin) => throw new NotSupportedException();
    public override void SetLength(long value) => throw new NotSupportedException();
    public override void Write(byte[] buffer, int offset, int count) => throw new NotSupportedException();

    protected override void Dispose(bool disposing)
    {
        if (disposing)
        {
            inner.Dispose();
        }
        base.Dispose(disposing);
    }
}

/// <summary>The server file is no longer the version the caller knew (changed or deleted since).</summary>
public sealed class RemoteFileChangedException : IOException
{
    public RemoteFileChangedException()
    {
    }

    public RemoteFileChangedException(string path)
        : base("the server file changed: " + path)
    {
        Path = path;
    }

    public RemoteFileChangedException(string message, Exception inner)
        : base(message, inner)
    {
    }

    public string? Path { get; }
}
