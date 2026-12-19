using System.Collections.Concurrent;
using System.Net;
using System.Runtime.InteropServices;
using System.Runtime.Versioning;
using System.Text;
using KbCloud.Client;
using KbCloud.Client.Drive;
using Windows.Win32;
using Windows.Win32.Foundation;
using Windows.Win32.Storage.CloudFilters;

namespace KbCloud.CloudFiles;

/// <summary>What the drive is doing, for the app's status line.</summary>
public sealed record DriveStatus(DateTimeOffset? LastRefresh, string? LastProblem, string? ProblemCode, int Skipped);

/// <summary>
/// The KB-CLOUD virtual drive (ADR-0037): a folder whose files appear as soon as it is opened but are
/// downloaded only when used, through the Windows Cloud Files API. While the app runs:
/// <list type="bullet">
/// <item>opening a folder lists it on the server; opening a file downloads the bytes asked for (HTTP ranges);</item>
/// <item>deleting sends the item to the server trash (recoverable); renaming and moving are done on the server;</item>
/// <item>new and edited files are uploaded a few seconds after they change; a clash keeps both copies;</item>
/// <item>changes made elsewhere arrive every few minutes; local data of a changed file is dropped, never merged.</item>
/// </list>
/// When the app is closed Windows reports the provider as not running; nothing is lost.
/// </summary>
[SupportedOSPlatform("windows10.0.16299")]
public sealed class CloudDrive : IDisposable
{
    /// <summary>Identifies KB-CLOUD to the Cloud Files platform; never changes.</summary>
    public static readonly Guid ProviderId = new("5b0e5d7a-3c41-4c8e-9f0b-6b2a1c7d4e90");

    private const int ChunkSize = 1024 * 1024; // a multiple of 4 KiB, as Cloud Files transfers require
    private static readonly TimeSpan Period = TimeSpan.FromMinutes(5);
    private static readonly TimeSpan Settle = TimeSpan.FromSeconds(5);

    private readonly KbCloudClient _client;
    private readonly string _conflictLabel;
    private readonly CF_CALLBACK _onFetchPlaceholders;
    private readonly CF_CALLBACK _onFetchData;
    private readonly CF_CALLBACK _onCancelFetchData;
    private readonly CF_CALLBACK _onDelete;
    private readonly CF_CALLBACK _onRename;
    private readonly ConcurrentDictionary<(long Transfer, long Offset), CancellationTokenSource> _fetches = new();
    private readonly ConcurrentDictionary<string, byte> _self = new(StringComparer.OrdinalIgnoreCase);
    private readonly ConcurrentDictionary<string, byte> _dirty = new(StringComparer.OrdinalIgnoreCase);
    private readonly SemaphoreSlim _transfers = new(4, 4); // a home server on a small CPU: few downloads at once
    private readonly SemaphoreSlim _refreshGate = new(1, 1);
    private readonly CancellationTokenSource _life = new();
    private readonly object _tasksLock = new();
    private readonly HashSet<Task> _tasks = [];
    private DriveMap _map;
    private CF_CONNECTION_KEY _key;
    private bool _connected;
    private FileSystemWatcher? _watcher;
    private Timer? _periodic;
    private Timer? _debounce;
    private DriveStatus _status = new(null, null, null, 0);

    private CloudDrive(KbCloudClient client, string root, DriveMap map, string conflictLabel)
    {
        _client = client;
        Root = Path.TrimEndingDirectorySeparator(Path.GetFullPath(root));
        _map = map;
        _conflictLabel = conflictLabel;
        unsafe
        {
            _onFetchPlaceholders = OnFetchPlaceholders;
            _onFetchData = OnFetchData;
            _onCancelFetchData = OnCancelFetchData;
            _onDelete = OnDelete;
            _onRename = OnRename;
        }
    }

    public string Root { get; }

    public DriveStatus Status => _status;

    /// <summary>Raised (on a worker thread) when <see cref="Status"/> changes.</summary>
    public event Action<DriveStatus>? Changed;

    /// <summary>Optional trace of what Windows asked and how it was answered (no file contents).</summary>
    public Action<string>? Log { get; set; }

    private void Trace(string what) => Log?.Invoke(what);

    // ---- Lifecycle -----------------------------------------------------

    /// <summary>
    /// Registers <paramref name="root"/> as the drive folder for this server (idempotent), connects to
    /// it and starts keeping it current. The folder must exist; it should be empty the first time.
    /// </summary>
    public static async Task<CloudDrive> StartAsync(KbCloudClient client, string root, string serverId, string displayName,
        string conflictLabel, Action<string>? log = null, CancellationToken ct = default)
    {
        ArgumentNullException.ThrowIfNull(client);
        var roots = await client.GetFileRootsAsync(ct).ConfigureAwait(false);
        Register(root, displayName, serverId);
        var drive = new CloudDrive(client, root, new DriveMap(roots), conflictLabel) { Log = log };
        drive.Trace($"registered {drive.Root}: {roots.Count} roots");
        try
        {
            drive.Connect();
        }
        catch
        {
            drive.Dispose();
            throw;
        }
        await drive.RefreshAsync([drive.Root], ct).ConfigureAwait(false); // the area folders, before anyone looks
        drive.StartWatching();
        drive.Kick(null);
        return drive;
    }

    /// <summary>Registers a folder with the Cloud Files platform (or updates an earlier registration).</summary>
    public static unsafe void Register(string root, string displayName, string serverId)
    {
        ArgumentNullException.ThrowIfNull(root);
        ArgumentNullException.ThrowIfNull(serverId);
        var identity = Encoding.UTF8.GetBytes(serverId);
        var version = typeof(CloudDrive).Assembly.GetName().Version?.ToString(3) ?? "0";
        fixed (char* name = displayName)
        fixed (char* ver = version)
        fixed (byte* id = identity)
        {
            var reg = new CF_SYNC_REGISTRATION
            {
                StructSize = (uint)sizeof(CF_SYNC_REGISTRATION),
                ProviderName = new PCWSTR(name),
                ProviderVersion = new PCWSTR(ver),
                SyncRootIdentity = id,
                SyncRootIdentityLength = (uint)identity.Length,
                ProviderId = ProviderId,
            };
            var pol = new CF_SYNC_POLICIES
            {
                StructSize = (uint)sizeof(CF_SYNC_POLICIES),
                // Files open as soon as the bytes asked for arrive; the rest keeps coming in the background.
                Hydration = new CF_HYDRATION_POLICY
                {
                    Primary = CF_HYDRATION_POLICY_PRIMARY.CF_HYDRATION_POLICY_PROGRESSIVE,
                    Modifier = CF_HYDRATION_POLICY_MODIFIER.CF_HYDRATION_POLICY_MODIFIER_AUTO_DEHYDRATION_ALLOWED,
                },
                // Folders are listed from the server the first time they are opened.
                Population = new CF_POPULATION_POLICY { Primary = CF_POPULATION_POLICY_PRIMARY.CF_POPULATION_POLICY_FULL },
                InSync = CF_INSYNC_POLICY.CF_INSYNC_POLICY_TRACK_FILE_LAST_WRITE_TIME,
                HardLink = CF_HARDLINK_POLICY.CF_HARDLINK_POLICY_NONE,
                PlaceholderManagement = CF_PLACEHOLDER_MANAGEMENT_POLICY.CF_PLACEHOLDER_MANAGEMENT_POLICY_DEFAULT,
            };
            var path = Path.GetFullPath(root);
            // The top level (one folder per server area) is kept by the drive itself; folders below
            // are listed by Windows on demand.
            const CF_REGISTER_FLAGS Flags = CF_REGISTER_FLAGS.CF_REGISTER_FLAG_DISABLE_ON_DEMAND_POPULATION_ON_ROOT | CF_REGISTER_FLAGS.CF_REGISTER_FLAG_MARK_IN_SYNC_ON_ROOT;
            var hr = PInvoke.CfRegisterSyncRoot(path, reg, pol, Flags);
            if (hr.Failed)
            {
                var again = PInvoke.CfRegisterSyncRoot(path, reg, pol, Flags | CF_REGISTER_FLAGS.CF_REGISTER_FLAG_UPDATE);
                Native.Check(again.Succeeded ? again : hr, "CfRegisterSyncRoot");
            }
        }
    }

    /// <summary>
    /// Removes the registration. The folder and the files already downloaded stay where they are; files
    /// that were never downloaded can no longer be opened, and the folder can then be deleted by hand.
    /// </summary>
    public static void Unregister(string root)
    {
        ArgumentNullException.ThrowIfNull(root);
        Native.Check(PInvoke.CfUnregisterSyncRoot(Path.GetFullPath(root)), "CfUnregisterSyncRoot");
    }

    private unsafe void Connect()
    {
        CF_CALLBACK_REGISTRATION[] table =
        [
            new() { Type = CF_CALLBACK_TYPE.CF_CALLBACK_TYPE_FETCH_PLACEHOLDERS, Callback = _onFetchPlaceholders },
            new() { Type = CF_CALLBACK_TYPE.CF_CALLBACK_TYPE_FETCH_DATA, Callback = _onFetchData },
            new() { Type = CF_CALLBACK_TYPE.CF_CALLBACK_TYPE_CANCEL_FETCH_DATA, Callback = _onCancelFetchData },
            new() { Type = CF_CALLBACK_TYPE.CF_CALLBACK_TYPE_NOTIFY_DELETE, Callback = _onDelete },
            new() { Type = CF_CALLBACK_TYPE.CF_CALLBACK_TYPE_NOTIFY_RENAME, Callback = _onRename },
            new() { Type = CF_CALLBACK_TYPE.CF_CALLBACK_TYPE_NONE },
        ];
        Native.Check(PInvoke.CfConnectSyncRoot(Root, table, null, CF_CONNECT_FLAGS.CF_CONNECT_FLAG_REQUIRE_FULL_FILE_PATH, out _key), "CfConnectSyncRoot");
        _connected = true;
    }

    private void StartWatching()
    {
        _debounce = new Timer(_ => Kick(TakeDirty()), null, Timeout.Infinite, Timeout.Infinite);
        _periodic = new Timer(_ => Kick(null), null, Period, Period);
        try
        {
            _watcher = new FileSystemWatcher(Root) { IncludeSubdirectories = true, InternalBufferSize = 64 * 1024 };
            _watcher.Created += OnLocalChange;
            _watcher.Changed += OnLocalChange;
            _watcher.Renamed += OnLocalChange;
            _watcher.Error += (_, _) => Kick(null); // events were lost: look at everything
            _watcher.EnableRaisingEvents = true;
        }
        catch (Exception e) when (e is IOException or ArgumentException or UnauthorizedAccessException)
        {
            _watcher = null; // the periodic refresh still uploads local changes
        }
    }

    private void OnLocalChange(object sender, FileSystemEventArgs e)
    {
        var dir = Path.GetDirectoryName(e.FullPath);
        if (dir is not null)
        {
            _dirty[dir] = 0;
            _debounce?.Change(Settle, Timeout.InfiniteTimeSpan);
        }
    }

    private List<string> TakeDirty()
    {
        var dirs = _dirty.Keys.ToList();
        foreach (var d in dirs)
        {
            _dirty.TryRemove(d, out _);
        }
        return dirs;
    }

    private void Kick(List<string>? dirs) => Spawn(async () =>
    {
        try
        {
            await RefreshAsync(dirs, _life.Token).ConfigureAwait(false);
        }
        catch (OperationCanceledException) when (_life.IsCancellationRequested)
        {
            // Stopping.
        }
    });

    public void Dispose()
    {
        _watcher?.Dispose();
        _periodic?.Dispose();
        _debounce?.Dispose();
        _life.Cancel();
        if (_connected)
        {
            PInvoke.CfDisconnectSyncRoot(_key);
            _connected = false;
        }
        Task[] pending;
        lock (_tasksLock)
        {
            pending = [.. _tasks];
        }
        try
        {
            Task.WaitAll(pending, TimeSpan.FromSeconds(10));
        }
        catch (AggregateException)
        {
            // Already reported.
        }
        _life.Dispose();
    }

    private void Spawn(Func<Task> work)
    {
        var t = Task.Run(async () =>
        {
            try
            {
                await work().ConfigureAwait(false);
            }
            catch (Exception e) when (e is not OutOfMemoryException)
            {
                Report(e);
            }
        });
        lock (_tasksLock)
        {
            _tasks.Add(t);
        }
        t.ContinueWith(done =>
        {
            lock (_tasksLock)
            {
                _tasks.Remove(done);
            }
        }, TaskScheduler.Default);
    }

    private void Report(Exception e, int skipped = -1)
    {
        Trace("problem: " + e.GetType().Name + ": " + e.Message);
        var code = e switch
        {
            ApiException a => a.Code,
            RemoteFileChangedException => "file.changed",
            _ => "io",
        };
        _status = _status with { LastProblem = e.Message, ProblemCode = code, Skipped = skipped >= 0 ? skipped : _status.Skipped };
        Changed?.Invoke(_status);
    }

    // ---- Paths ---------------------------------------------------------

    private static unsafe string Str(PCWSTR p) => p.Value is null ? "" : new string(p.Value);

    private static unsafe string FullPath(CF_CALLBACK_INFO* info) => Str(info->VolumeDosName) + Str(info->NormalizedPath);

    /// <summary>Path relative to the drive folder, or null when outside it.</summary>
    private string? Relative(string full)
    {
        var rel = Path.GetRelativePath(Root, full);
        if (rel == ".")
        {
            return "";
        }
        return rel.StartsWith("..", StringComparison.Ordinal) || Path.IsPathRooted(rel) ? null : rel;
    }

    private bool Suppressed(string full) => _self.TryRemove(full, out _);

    private static NTSTATUS StatusOf(Exception e) => e switch
    {
        ApiException { Status: 0 } or ApiException { Code: "service_unavailable" or "storage.area_unavailable" } => Native.Offline,
        ApiException { Status: HttpStatusCode.Forbidden or HttpStatusCode.Unauthorized or HttpStatusCode.Locked } => Native.Denied,
        UnauthorizedAccessException => Native.Denied,
        OperationCanceledException => Native.Canceled,
        _ => Native.Failed,
    };

    // ---- Operations sent back to Windows -------------------------------

    private readonly record struct Keys(CF_CONNECTION_KEY Connection, long Transfer, long Request);

    private static unsafe Keys KeysOf(CF_CALLBACK_INFO* info) => new(info->ConnectionKey, info->TransferKey, info->RequestKey);

    private static unsafe HRESULT Execute(CF_OPERATION_TYPE type, Keys k, ref CF_OPERATION_PARAMETERS p)
    {
        var op = new CF_OPERATION_INFO
        {
            StructSize = (uint)sizeof(CF_OPERATION_INFO),
            Type = type,
            ConnectionKey = k.Connection,
            TransferKey = k.Transfer,
            RequestKey = k.Request,
        };
        return PInvoke.CfExecute(op, ref p);
    }

    /// <summary>CF_SIZE_OF_OP_PARAM: the header plus the one union member used.</summary>
    private static unsafe uint ParamSize<T>()
        where T : unmanaged
    {
        CF_OPERATION_PARAMETERS p = default;
        return (uint)((byte*)&p.Anonymous - (byte*)&p + sizeof(T));
    }

    private static unsafe void TransferPlaceholders(Keys k, IReadOnlyList<PlaceholderSpec> items, NTSTATUS status)
    {
        const int Batch = 200;
        var start = 0;
        do
        {
            var slice = Native.Ok(status) ? items.Skip(start).Take(Batch).ToList() : [];
            using var batch = new PlaceholderBatch(slice);
            fixed (CF_PLACEHOLDER_CREATE_INFO* arr = batch.Array)
            {
                var p = new CF_OPERATION_PARAMETERS { ParamSize = ParamSize<CF_OPERATION_PARAMETERS._Anonymous_e__Union._TransferPlaceholders_e__Struct>() };
                p.TransferPlaceholders.Flags = CF_OPERATION_TRANSFER_PLACEHOLDERS_FLAGS.CF_OPERATION_TRANSFER_PLACEHOLDERS_FLAG_DISABLE_ON_DEMAND_POPULATION;
                p.TransferPlaceholders.CompletionStatus = status;
                p.TransferPlaceholders.PlaceholderTotalCount = Native.Ok(status) ? items.Count : 0;
                p.TransferPlaceholders.PlaceholderArray = slice.Count == 0 ? null : arr;
                p.TransferPlaceholders.PlaceholderCount = (uint)slice.Count;
                if (Execute(CF_OPERATION_TYPE.CF_OPERATION_TYPE_TRANSFER_PLACEHOLDERS, k, ref p).Failed)
                {
                    return; // the request was canceled (the folder window closed): nothing to do
                }
            }
            start += Batch;
        }
        while (Native.Ok(status) && start < items.Count);
    }

    private static unsafe HRESULT TransferData(Keys k, byte[] buffer, long offset, int length, NTSTATUS status)
    {
        fixed (byte* b = buffer)
        {
            var p = new CF_OPERATION_PARAMETERS { ParamSize = ParamSize<CF_OPERATION_PARAMETERS._Anonymous_e__Union._TransferData_e__Struct>() };
            p.TransferData.CompletionStatus = status;
            p.TransferData.Buffer = Native.Ok(status) ? b : null;
            p.TransferData.Offset = offset;
            p.TransferData.Length = length;
            return Execute(CF_OPERATION_TYPE.CF_OPERATION_TYPE_TRANSFER_DATA, k, ref p);
        }
    }

    private static void AckDelete(Keys k, NTSTATUS status)
    {
        var p = new CF_OPERATION_PARAMETERS { ParamSize = ParamSize<CF_OPERATION_PARAMETERS._Anonymous_e__Union._AckDelete_e__Struct>() };
        p.AckDelete.CompletionStatus = status;
        Execute(CF_OPERATION_TYPE.CF_OPERATION_TYPE_ACK_DELETE, k, ref p);
    }

    private static void AckRename(Keys k, NTSTATUS status)
    {
        var p = new CF_OPERATION_PARAMETERS { ParamSize = ParamSize<CF_OPERATION_PARAMETERS._Anonymous_e__Union._AckRename_e__Struct>() };
        p.AckRename.CompletionStatus = status;
        Execute(CF_OPERATION_TYPE.CF_OPERATION_TYPE_ACK_RENAME, k, ref p);
    }

    // ---- Callbacks (called on a Cloud Files thread: copy what is needed, answer from a task) ----

    private unsafe void OnFetchPlaceholders(CF_CALLBACK_INFO* info, CF_CALLBACK_PARAMETERS* p)
    {
        var full = FullPath(info);
        Trace("fetch placeholders: " + full);
        FetchPlaceholders(KeysOf(info), Relative(full));
    }

    private void FetchPlaceholders(Keys keys, string? rel)
    {
        Spawn(async () =>
        {
            IReadOnlyList<PlaceholderSpec> items = [];
            var status = Native.Success;
            try
            {
                items = await ListAsync(rel ?? throw new FileNotFoundException(), _life.Token).ConfigureAwait(false);
            }
            catch (Exception e) when (e is not OutOfMemoryException)
            {
                status = StatusOf(e);
                Report(e);
            }
            Trace($"listed {rel}: {items.Count} entries, status 0x{status.Value:X8}");
            TransferPlaceholders(keys, items, status);
        });
    }

    private async Task<IReadOnlyList<PlaceholderSpec>> ListAsync(string rel, CancellationToken ct)
    {
        if (rel.Length == 0)
        {
            var now = DateTimeOffset.UtcNow;
            return _map.Roots.Select(r => new PlaceholderSpec(r.LocalName, true, now, 0)).ToList();
        }
        var t = _map.Resolve(rel) ?? throw new FileNotFoundException("not in the drive", rel);
        var remote = await ListAllAsync(t, ct).ConfigureAwait(false);
        return remote.Where(e => DriveNames.IsValid(e.Name)).Select(e => new PlaceholderSpec(e.Name, e.IsDir, e.Modified, e.Size ?? 0)).ToList();
    }

    private async Task<List<FileEntry>> ListAllAsync(DriveTarget t, CancellationToken ct)
    {
        var all = new List<FileEntry>();
        for (var offset = 0; ;)
        {
            var page = await _client.ListAsync(t.AreaId, t.Path, offset, 1000, ct).ConfigureAwait(false);
            all.AddRange(page.Entries);
            offset += page.Entries.Count;
            if (page.Entries.Count == 0 || offset >= page.Total)
            {
                return all;
            }
        }
    }

    private unsafe void OnFetchData(CF_CALLBACK_INFO* info, CF_CALLBACK_PARAMETERS* p)
    {
        var keys = KeysOf(info);
        var full = FullPath(info);
        var rel = Relative(full);
        var fileSize = info->FileSize;
        var id = info->FileIdentityLength > 0
            ? DriveIdentity.From(new ReadOnlySpan<byte>(info->FileIdentity, (int)info->FileIdentityLength))
            : null;
        var (offset, length) = DriveTransfer.Clamp(p->FetchData.RequiredFileOffset, p->FetchData.RequiredLength, fileSize);
        Trace($"fetch data: {full} [{offset}+{length}] of {fileSize}");
        FetchData(keys, rel, id, offset, length);
    }

    private void FetchData(Keys keys, string? rel, DriveIdentity? id, long offset, long length)
    {
        var cts = CancellationTokenSource.CreateLinkedTokenSource(_life.Token);
        _fetches[(keys.Transfer, offset)] = cts;
        Spawn(async () =>
        {
            try
            {
                await _transfers.WaitAsync(cts.Token).ConfigureAwait(false);
                try
                {
                    await HydrateAsync(keys, rel, id, offset, length, cts.Token).ConfigureAwait(false);
                }
                finally
                {
                    _transfers.Release();
                }
            }
            catch (Exception e) when (e is not OutOfMemoryException)
            {
                if (!cts.IsCancellationRequested)
                {
                    Report(e);
                }
                TransferData(keys, [], offset, (int)Math.Min(length, int.MaxValue), StatusOf(e));
                if (e is RemoteFileChangedException && rel is not null && Path.GetDirectoryName(Path.Combine(Root, rel)) is { } dir)
                {
                    Kick([dir]); // show the new version
                }
            }
            finally
            {
                _fetches.TryRemove((keys.Transfer, offset), out _);
                cts.Dispose();
            }
        });
    }

    private async Task HydrateAsync(Keys keys, string? rel, DriveIdentity? id, long offset, long length, CancellationToken ct)
    {
        var t = (rel is null ? null : _map.Resolve(rel)) ?? throw new FileNotFoundException("not in the drive", rel);
        if (id is not { } version)
        {
            throw new RemoteFileChangedException(t.Path);
        }
        var buffer = new byte[(int)Math.Min(ChunkSize, Math.Max(length, 1))];
        var filled = 0;
        var pos = offset;
        await _client.ReadRangeAsync(t.AreaId, t.Path, offset, length, version.Modified, (data, _) =>
        {
            var span = data.Span;
            while (span.Length > 0)
            {
                var n = Math.Min(span.Length, buffer.Length - filled);
                span[..n].CopyTo(buffer.AsSpan(filled));
                filled += n;
                span = span[n..];
                if (filled == buffer.Length)
                {
                    Native.Check(TransferData(keys, buffer, pos, filled, Native.Success), "CfExecute(TRANSFER_DATA)");
                    pos += filled;
                    filled = 0;
                }
            }
            return ValueTask.CompletedTask;
        }, ct).ConfigureAwait(false);
        if (filled > 0)
        {
            Native.Check(TransferData(keys, buffer, pos, filled, Native.Success), "CfExecute(TRANSFER_DATA)");
        }
    }

    private unsafe void OnCancelFetchData(CF_CALLBACK_INFO* info, CF_CALLBACK_PARAMETERS* p)
    {
        var transfer = info->TransferKey;
        foreach (var (key, cts) in _fetches)
        {
            if (key.Transfer == transfer)
            {
                try
                {
                    cts.Cancel();
                }
                catch (ObjectDisposedException)
                {
                    // Already finished.
                }
            }
        }
    }

    private unsafe void OnDelete(CF_CALLBACK_INFO* info, CF_CALLBACK_PARAMETERS* p)
    {
        var keys = KeysOf(info);
        var full = FullPath(info);
        var undelete = p->Delete.Flags.HasFlag(CF_CALLBACK_DELETE_FLAGS.CF_CALLBACK_DELETE_FLAG_IS_UNDELETE);
        Trace("delete: " + full);
        if (undelete || Suppressed(full))
        {
            AckDelete(keys, Native.Success);
            return;
        }
        DeleteLater(keys, Relative(full));
    }

    private void DeleteLater(Keys keys, string? rel) =>
        Spawn(async () => AckDelete(keys, await TrashRemoteAsync(rel).ConfigureAwait(false)));

    /// <summary>Sends an item deleted in the drive to the server trash, where it can be restored.</summary>
    private async Task<NTSTATUS> TrashRemoteAsync(string? rel)
    {
        var t = rel is null ? null : _map.Resolve(rel);
        if (t is null)
        {
            return Native.Success; // not something the server has
        }
        if (t.IsRootFolder || !t.CanWrite)
        {
            return Native.Denied;
        }
        try
        {
            await _client.TrashAsync(t.AreaId, t.Path, _life.Token).ConfigureAwait(false);
            return Native.Success;
        }
        catch (ApiException e) when (e.Code == "file.not_found")
        {
            return Native.Success;
        }
        catch (Exception e) when (e is ApiException or OperationCanceledException)
        {
            Report(e);
            return StatusOf(e);
        }
    }

    private unsafe void OnRename(CF_CALLBACK_INFO* info, CF_CALLBACK_PARAMETERS* p)
    {
        var keys = KeysOf(info);
        var source = FullPath(info);
        var target = Str(info->VolumeDosName) + Str(p->Rename.TargetPath);
        var targetInScope = p->Rename.Flags.HasFlag(CF_CALLBACK_RENAME_FLAGS.CF_CALLBACK_RENAME_FLAG_TARGET_IN_SCOPE);
        Trace($"rename: {source} -> {target} (in scope: {targetInScope})");
        if (Suppressed(source))
        {
            AckRename(keys, Native.Success);
            return;
        }
        RenameLater(keys, Relative(source), targetInScope ? Relative(target) : null);
    }

    private void RenameLater(Keys keys, string? srcRel, string? dstRel)
    {
        Spawn(async () =>
        {
            // Moved out of the drive (the Recycle Bin included): it leaves the server too, into its trash.
            var status = dstRel is null
                ? await TrashRemoteAsync(srcRel).ConfigureAwait(false)
                : await MoveRemoteAsync(srcRel, dstRel).ConfigureAwait(false);
            AckRename(keys, status);
        });
    }

    private async Task<NTSTATUS> MoveRemoteAsync(string? srcRel, string dstRel)
    {
        var src = srcRel is null ? null : _map.Resolve(srcRel);
        var dst = _map.Resolve(dstRel);
        if (src is null || dst is null || src.IsRootFolder || dst.IsRootFolder || !src.CanWrite || !dst.CanWrite)
        {
            return Native.Denied; // the top folders are the server's areas: they cannot be renamed here
        }
        try
        {
            if (src.AreaId == dst.AreaId && src.Parent == dst.Parent)
            {
                await _client.RenameAsync(src.AreaId, src.Path, dst.Name, ct: _life.Token).ConfigureAwait(false);
                return Native.Success;
            }
            var moved = await _client.MoveAsync(src.AreaId, src.Path, dst.AreaId, dst.Parent, ct: _life.Token).ConfigureAwait(false);
            if (!moved.Entry.Name.Equals(dst.Name, StringComparison.Ordinal))
            {
                var at = dst.Parent.Length == 0 ? moved.Entry.Name : dst.Parent + "/" + moved.Entry.Name;
                await _client.RenameAsync(dst.AreaId, at, dst.Name, ct: _life.Token).ConfigureAwait(false);
            }
            return Native.Success;
        }
        catch (ApiException e) when (e.Code == "file.not_found")
        {
            return Native.Success; // already gone on the server: let Windows finish
        }
        catch (Exception e) when (e is ApiException or OperationCanceledException)
        {
            Report(e);
            return StatusOf(e);
        }
    }

    // ---- Refresh: server changes in, local changes out ------------------

    /// <summary>
    /// Brings the listed folders up to date (null: every folder already opened, after reloading the
    /// roots). One refresh at a time.
    /// </summary>
    public async Task RefreshAsync(IReadOnlyCollection<string>? dirs, CancellationToken ct = default)
    {
        await _refreshGate.WaitAsync(ct).ConfigureAwait(false);
        var skipped = 0;
        try
        {
            if (dirs is null)
            {
                _map = new DriveMap(await _client.GetFileRootsAsync(ct).ConfigureAwait(false));
                skipped += await RefreshTopAsync(recursive: true, ct).ConfigureAwait(false);
            }
            else
            {
                foreach (var dir in dirs.Distinct(StringComparer.OrdinalIgnoreCase))
                {
                    var rel = Relative(dir);
                    if (rel is null || !Directory.Exists(dir))
                    {
                        continue;
                    }
                    if (rel.Length == 0)
                    {
                        skipped += await RefreshTopAsync(recursive: false, ct).ConfigureAwait(false);
                    }
                    else if (_map.Resolve(rel) is { } t)
                    {
                        skipped += await RefreshDirAsync(dir, t, recursive: false, ct).ConfigureAwait(false);
                    }
                }
            }
            _status = new DriveStatus(DateTimeOffset.Now, null, null, skipped);
            Changed?.Invoke(_status);
        }
        catch (Exception e) when (e is ApiException or IOException or UnauthorizedAccessException)
        {
            Report(e, skipped);
        }
        finally
        {
            _refreshGate.Release();
        }
    }

    private LocalEntry? Local(string path)
    {
        try
        {
            var st = Native.State(path);
            return new LocalEntry(Path.GetFileName(path), Directory.Exists(path), st.IsPlaceholder, st.InSync, st.Identity, st.Partial);
        }
        catch (IOException)
        {
            return null; // in use or just removed: looked at again next time
        }
        catch (UnauthorizedAccessException)
        {
            return null;
        }
    }

    private List<LocalEntry> LocalEntries(string dir) =>
        Directory.EnumerateFileSystemEntries(dir).Select(Local).OfType<LocalEntry>().ToList();

    private async Task<int> RefreshTopAsync(bool recursive, CancellationToken ct)
    {
        var local = LocalEntries(Root).ToDictionary(e => e.Name, StringComparer.OrdinalIgnoreCase);
        var create = new List<PlaceholderSpec>();
        var skipped = 0;
        foreach (var r in _map.Roots)
        {
            if (!local.TryGetValue(r.LocalName, out var le))
            {
                create.Add(new PlaceholderSpec(r.LocalName, true, DateTimeOffset.UtcNow, 0));
            }
            else if (le.IsDir && !le.Partial && recursive)
            {
                skipped += await RefreshDirAsync(Path.Combine(Root, le.Name), _map.Resolve(le.Name)!, recursive, ct).ConfigureAwait(false);
            }
        }
        Trace($"top: {create.Count} new area folders");
        var (hr, done, first) = Native.Create(Root, create);
        Trace($"top: created {done}/{create.Count} (0x{hr:X8}, first entry error 0x{first:X8})");
        foreach (var le in local.Values)
        {
            // A top folder the user can no longer open: removed when nothing in it is waiting to upload.
            if (le.IsDir && le.IsPlaceholder && _map.Resolve(le.Name) is null && Clean(Path.Combine(Root, le.Name)))
            {
                RemoveLocal(Path.Combine(Root, le.Name), dir: true);
            }
        }
        return skipped;
    }

    private static DriveTarget Child(DriveTarget t, string name) =>
        new(t.Root, t.Path.Length == 0 ? name : t.Path + "/" + name, false);

    private async Task<int> RefreshDirAsync(string dir, DriveTarget t, bool recursive, CancellationToken ct)
    {
        List<FileEntry> remote;
        try
        {
            remote = await ListAllAsync(t, ct).ConfigureAwait(false);
        }
        catch (ApiException e) when (e.Code is "file.not_found" or "auth.forbidden")
        {
            return 0; // the parent's refresh deals with it
        }
        var plan = DrivePlanner.Plan(remote, LocalEntries(dir), t.CanWrite, out var skipped);
        var create = new List<PlaceholderSpec>();
        foreach (var a in plan)
        {
            ct.ThrowIfCancellationRequested();
            var path = Path.Combine(dir, a.Name);
            var child = Child(t, a.Name);
            if (a.Kind != DriveActionKind.Descend)
            {
                Trace($"refresh {a.Kind}: {path}");
            }
            try
            {
                switch (a.Kind)
                {
                    case DriveActionKind.CreatePlaceholder:
                        create.Add(new PlaceholderSpec(a.Remote!.Name, a.Remote.IsDir, a.Remote.Modified, a.Remote.Size ?? 0));
                        break;
                    case DriveActionKind.UpdatePlaceholder:
                        Native.Replace(path, new FileEntryInfo(a.Remote!.Modified, a.Remote.Size ?? 0));
                        break;
                    case DriveActionKind.RemoveLocal:
                        if (!a.Local!.IsDir || Clean(path))
                        {
                            RemoveLocal(path, a.Local.IsDir);
                        }
                        else
                        {
                            await UploadFolderAsync(path, t, a.Local, ct).ConfigureAwait(false); // keep local work
                        }
                        break;
                    case DriveActionKind.Upload when a.Local!.IsDir:
                        await UploadFolderAsync(path, t, a.Local, ct).ConfigureAwait(false);
                        break;
                    case DriveActionKind.Upload:
                        await UploadFileAsync(dir, t, a.Local, ConflictPolicy.Rename, ct).ConfigureAwait(false);
                        break;
                    case DriveActionKind.UploadChange:
                        await UploadFileAsync(dir, t, a.Local!, ConflictPolicy.Replace, ct).ConfigureAwait(false);
                        break;
                    case DriveActionKind.UploadConflict:
                        await KeepBothAsync(dir, t, a, ct).ConfigureAwait(false);
                        create.Add(new PlaceholderSpec(a.Remote!.Name, false, a.Remote.Modified, a.Remote.Size ?? 0));
                        break;
                    case DriveActionKind.Descend:
                        if (!a.Local!.IsPlaceholder)
                        {
                            Native.Convert(path, null);
                        }
                        if (recursive || !a.Local.IsPlaceholder)
                        {
                            skipped += await RefreshDirAsync(path, child, recursive, ct).ConfigureAwait(false);
                        }
                        break;
                }
            }
            catch (ApiException e) when (e.Code == "protect.paused")
            {
                throw; // the server paused this device: stop until the user resumes it in the panel
            }
            catch (Exception e) when (e is ApiException or IOException or UnauthorizedAccessException)
            {
                Report(e); // this item is retried on the next refresh
            }
        }
        if (create.Count > 0)
        {
            var (chr, cdone, cfirst) = Native.Create(dir, create);
            Trace($"{dir}: created {cdone}/{create.Count} (0x{chr:X8}, first entry error 0x{cfirst:X8})");
        }
        return skipped;
    }

    /// <summary>
    /// Removes a placeholder that is gone from the server. A folder is emptied item by item, deepest first,
    /// touching only in-sync placeholders; it is removed only if it ends up empty, so a file saved into it
    /// meanwhile survives (and is uploaded on the next refresh).
    /// </summary>
    private void RemoveLocal(string path, bool dir)
    {
        if (!dir)
        {
            _self[path] = 0;
            File.Delete(path);
            return;
        }
        foreach (var sub in Directory.EnumerateDirectories(path))
        {
            RemoveLocal(sub, dir: true);
        }
        foreach (var file in Directory.EnumerateFiles(path))
        {
            var st = Native.State(file);
            if (st.IsPlaceholder && st.InSync)
            {
                _self[file] = 0;
                File.Delete(file);
            }
        }
        if (!Directory.EnumerateFileSystemEntries(path).Any())
        {
            _self[path] = 0;
            Directory.Delete(path);
        }
    }

    /// <summary>True when every file below is an in-sync placeholder (nothing waits to be uploaded).</summary>
    private static bool Clean(string dir)
    {
        try
        {
            foreach (var p in Directory.EnumerateFileSystemEntries(dir, "*", SearchOption.AllDirectories))
            {
                if (DrivePlanner.IsIgnoredLocal(Path.GetFileName(p)))
                {
                    continue;
                }
                var st = Native.State(p);
                if (!st.IsPlaceholder || (!st.InSync && !Directory.Exists(p)))
                {
                    return false;
                }
            }
            return true;
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            return false;
        }
    }

    private async Task UploadFolderAsync(string path, DriveTarget parent, LocalEntry le, CancellationToken ct)
    {
        try
        {
            await _client.MkdirAsync(parent.AreaId, parent.Path, le.Name, ct: ct).ConfigureAwait(false);
        }
        catch (ApiException e) when (e.Code == "file.exists")
        {
            // Made meanwhile (or a file of that name: its contents then fail one by one and are retried).
        }
        if (!le.IsPlaceholder)
        {
            Native.Convert(path, null);
        }
        await RefreshDirAsync(path, Child(parent, le.Name), recursive: true, ct).ConfigureAwait(false);
    }

    private async Task UploadFileAsync(string dir, DriveTarget parent, LocalEntry le, ConflictPolicy policy, CancellationToken ct)
    {
        var path = Path.Combine(dir, le.Name);
        var before = new FileInfo(path);
        var (size, stamp) = (before.Length, before.LastWriteTimeUtc);
        var res = await _client.UploadFileAsync(path, parent.AreaId, parent.Path, le.Name, policy, ct: ct).ConfigureAwait(false);
        var final = path;
        if (!res.Entry.Name.Equals(le.Name, StringComparison.Ordinal))
        {
            final = Path.Combine(dir, res.Entry.Name);
            if (File.Exists(final) || Directory.Exists(final))
            {
                return; // looked at again on the next refresh
            }
            if (le.IsPlaceholder)
            {
                _self[path] = 0;
            }
            File.Move(path, final);
        }
        var after = new FileInfo(final);
        if (after.Length != size || after.LastWriteTimeUtc != stamp)
        {
            return; // still being written: uploaded again once it settles
        }
        var id = DriveIdentity.Of(res.Entry);
        if (le.IsPlaceholder)
        {
            Native.MarkInSync(final, id);
        }
        else
        {
            Native.Convert(final, id);
        }
    }

    /// <summary>Edited here and changed on the server: the local edit is kept under a conflict name.</summary>
    private async Task KeepBothAsync(string dir, DriveTarget parent, DriveAction a, CancellationToken ct)
    {
        var full = Path.Combine(dir, a.Name);
        var stamp = DateTime.Now.ToString("yyyy-MM-dd HHmm", System.Globalization.CultureInfo.InvariantCulture);
        var baseName = $"{Path.GetFileNameWithoutExtension(full)} ({_conflictLabel} {Environment.MachineName} {stamp})";
        var copy = Path.Combine(dir, baseName + Path.GetExtension(full));
        for (var n = 2; File.Exists(copy) || Directory.Exists(copy); n++)
        {
            copy = Path.Combine(dir, $"{baseName} {n}{Path.GetExtension(full)}");
        }
        if (a.Local!.IsPlaceholder)
        {
            _self[full] = 0;
        }
        File.Move(full, copy);
        await UploadFileAsync(dir, parent, a.Local with { Name = Path.GetFileName(copy) }, ConflictPolicy.Rename, ct).ConfigureAwait(false);
    }

    // ---- Free space ------------------------------------------------------

    /// <summary>
    /// Drops the local copy of every downloaded file that is in sync and not pinned ("always keep on
    /// this device"); they stay listed and download again when opened. Returns the bytes freed.
    /// </summary>
    public long FreeSpace()
    {
        long freed = 0;
        foreach (var p in Directory.EnumerateFiles(Root, "*", SearchOption.AllDirectories))
        {
            try
            {
                var st = Native.State(p);
                if (!st.IsPlaceholder || !st.InSync || st.Pinned || (st.Partial && !st.PartiallyOnDisk))
                {
                    continue;
                }
                var size = new FileInfo(p).Length;
                Native.Dehydrate(p);
                freed += size;
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                // In use: skipped.
            }
        }
        return freed;
    }
}
