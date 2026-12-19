using System.Net;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace KbCloud.Client.Sync;

/// <summary>A local folder kept in step with a folder of the server (ADR-0022).</summary>
/// <param name="RemotePath">Folder in the area, "/"-separated, "" for the area's top.</param>
public sealed record SyncPair(string Id, string LocalRoot, string AreaId, string RemotePath);

/// <summary>Where local files go when the sync replaces or deletes them: the Recycle Bin in the app.</summary>
public interface ILocalTrash
{
    void Delete(string fullPath, bool isDir);
}

/// <summary>A sync that must not run: the reason is a stable code (i18n key <c>sync.error.{Code}</c>).</summary>
public sealed class SyncException(string code, string message, Exception? inner = null) : Exception(message, inner)
{
    public string Code { get; } = code;
}

public sealed record SyncIssue(string Path, string Code);

public sealed record SyncResult(int Uploaded, int Downloaded, int DeletedLocal, int DeletedRemote, int Folders,
        IReadOnlyList<string> Conflicts, IReadOnlyList<SyncIssue> Issues, IReadOnlyList<string> Skipped);

public sealed record SyncProgress(int Done, int Total, string Path);

/// <summary>
/// Two-way sync of one <see cref="SyncPair"/>. Safety rules (CLAUDE.md, ADR-0022):
/// a missing local folder or server folder stops the sync (never read as "empty"); nothing is overwritten or
/// deleted without a restorable copy (server trash, Recycle Bin, conflict copy); links and junctions are
/// never followed; plans that delete many files wait for confirmation. The state is saved as work
/// progresses, so an interrupted sync continues where it stopped.
/// </summary>
public sealed class SyncEngine(KbCloudClient client, SyncPair pair, string stateFile, ILocalTrash trash, string conflictLabel = "conflict")
{
    private const int SaveEvery = 25;
    private readonly Dictionary<string, SyncStateEntry> _state = new(StringComparer.OrdinalIgnoreCase);
    private readonly List<string> _skipped = [];

    /// <summary>Names never synced: transfer scratch files, Office lock files, shell metadata.</summary>
    public static bool Ignored(string name) =>
            name.EndsWith(".kbpart", StringComparison.OrdinalIgnoreCase) || name.EndsWith(".kbsync", StringComparison.OrdinalIgnoreCase) ||
            name.StartsWith("~$", StringComparison.Ordinal) || name.EndsWith(".tmp", StringComparison.OrdinalIgnoreCase) ||
            name.Equals("desktop.ini", StringComparison.OrdinalIgnoreCase) || name.Equals("Thumbs.db", StringComparison.OrdinalIgnoreCase) ||
            name.Equals(".DS_Store", StringComparison.Ordinal) || name.Equals(LocalTrashFolder, StringComparison.OrdinalIgnoreCase);

    /// <summary>Where the app keeps replaced or deleted local files on drives without a Recycle Bin.</summary>
    public const string LocalTrashFolder = ".kbcloud-trash";

    private SyncPlan? _plan;

    public async Task<SyncPlan> PlanAsync(CancellationToken ct = default)
    {
        _plan = null;
        LoadState();
        _skipped.Clear();
        var local = ScanLocal();
        var remote = await ScanRemoteAsync(ct).ConfigureAwait(false);
        return _plan = SyncPlanner.Plan(local, remote, _state);
    }

    /// <param name="confirmed">The user accepted a plan with <see cref="SyncPlan.NeedsConfirmation"/>.</param>
    public async Task<SyncResult> RunAsync(SyncPlan plan, bool confirmed = false, IProgress<SyncProgress>? progress = null, CancellationToken ct = default)
    {
        ArgumentNullException.ThrowIfNull(plan);
        if (!ReferenceEquals(plan, _plan))
        {
            // The plan carries this engine's view of the state: running another one would lose it.
            throw new InvalidOperationException("run the plan returned by this engine's PlanAsync");
        }
        if (plan.NeedsConfirmation && !confirmed)
        {
            throw new SyncException("needs_confirmation", "the plan deletes many files and needs confirmation");
        }
        RequireLocalRoot();
        int up = 0, down = 0, delL = 0, delR = 0, dirs = 0, done = 0, sinceSave = 0;
        var conflicts = new List<string>();
        var issues = new List<SyncIssue>();
        var total = plan.Work;
        try
        {
            foreach (var a in plan.Actions)
            {
                ct.ThrowIfCancellationRequested();
                if (a.Kind is not (SyncActionKind.Record or SyncActionKind.Forget))
                {
                    progress?.Report(new SyncProgress(done++, total, a.Path));
                }
                try
                {
                    switch (a.Kind)
                    {
                        case SyncActionKind.Record:
                            Remember(a.Path, a.IsDir, a.Local!, a.Remote!);
                            break;
                        case SyncActionKind.Forget:
                            _state.Remove(a.Path);
                            break;
                        case SyncActionKind.MkdirLocal:
                            Directory.CreateDirectory(Local(a.Path));
                            Remember(a.Path, true, ItemOf(a.Path, new DirectoryInfo(Local(a.Path))), a.Remote!);
                            dirs++;
                            break;
                        case SyncActionKind.MkdirRemote:
                            Remember(a.Path, true, a.Local!, await MkdirRemoteAsync(a.Path, ct).ConfigureAwait(false));
                            dirs++;
                            break;
                        case SyncActionKind.Upload:
                            await UploadAsync(a, ct).ConfigureAwait(false);
                            up++;
                            break;
                        case SyncActionKind.Download:
                            await DownloadAsync(a, ct).ConfigureAwait(false);
                            down++;
                            break;
                        case SyncActionKind.Conflict:
                            await KeepBothAsync(a, ct).ConfigureAwait(false);
                            conflicts.Add(a.Path);
                            break;
                        case SyncActionKind.TrashRemote:
                            await TrashRemoteAsync(a, ct).ConfigureAwait(false);
                            delR += Math.Max(1, a.Count);
                            break;
                        case SyncActionKind.TrashLocal:
                            TrashLocal(a);
                            delL += Math.Max(1, a.Count);
                            break;
                        case SyncActionKind.TypeClash:
                            issues.Add(new SyncIssue(a.Path, "type_clash"));
                            break;
                    }
                }
                catch (SyncException e)
                {
                    issues.Add(new SyncIssue(a.Path, e.Code));
                }
                // These stop the whole run instead of being repeated for every file; protect.paused means the server
                // paused this device after many deletions or moves (ADR-0036) until an administrator reviews it.
                catch (ApiException e) when (e.Code is not ("unauthorized" or "service_unavailable" or "storage.area_unavailable" or "protect.paused"))
                {
                    issues.Add(new SyncIssue(a.Path, e.Code));
                }
                catch (Exception e) when (e is IOException or UnauthorizedAccessException)
                {
                    issues.Add(new SyncIssue(a.Path, e is UnauthorizedAccessException ? "local_denied" : "local_busy"));
                }
                if (++sinceSave >= SaveEvery)
                {
                    SaveState();
                    sinceSave = 0;
                }
            }
        }
        finally
        {
            SaveState(); // also when the connection drops or the user cancels: done work is not redone
        }
        return new SyncResult(up, down, delL, delR, dirs, conflicts, issues, _skipped.ToList());
    }

    // ---- scanning ----

    private void RequireLocalRoot()
    {
        if (!Directory.Exists(pair.LocalRoot))
        {
            // An unplugged drive or a removed folder is never "everything was deleted".
            throw new SyncException("local_missing", "the local folder is not available");
        }
    }

    private Dictionary<string, SyncItem> ScanLocal()
    {
        RequireLocalRoot();
        var items = new Dictionary<string, SyncItem>(StringComparer.OrdinalIgnoreCase);
        var pending = new Stack<(DirectoryInfo Dir, string Rel)>();
        pending.Push((new DirectoryInfo(pair.LocalRoot), ""));
        while (pending.Count > 0)
        {
            var (dir, rel) = pending.Pop();
            IEnumerable<FileSystemInfo> children;
            try
            {
                children = dir.EnumerateFileSystemInfos().ToList();
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                if (rel.Length == 0)
                {
                    throw new SyncException("local_missing", "the local folder cannot be read", e);
                }
                // An unreadable subfolder must not look deleted: keep its synced content out of the plan.
                KeepAsIs(rel, local: true, items);
                _skipped.Add(rel);
                continue;
            }
            foreach (var c in children)
            {
                var p = rel.Length == 0 ? c.Name : rel + "/" + c.Name;
                if (Ignored(c.Name))
                {
                    continue;
                }
                if (c.LinkTarget is not null || c.Attributes.HasFlag(FileAttributes.ReparsePoint))
                {
                    _skipped.Add(p); // links and junctions are never followed
                    continue;
                }
                if (items.ContainsKey(p))
                {
                    _skipped.Add(p); // differs only in letter case from another name
                    continue;
                }
                items[p] = ItemOf(p, c);
                if (c is DirectoryInfo d)
                {
                    pending.Push((d, p));
                }
            }
        }
        return items;
    }

    private async Task<Dictionary<string, SyncItem>> ScanRemoteAsync(CancellationToken ct)
    {
        var items = new Dictionary<string, SyncItem>(StringComparer.OrdinalIgnoreCase);
        try
        {
            var top = await client.StatAsync(pair.AreaId, pair.RemotePath, ct).ConfigureAwait(false);
            if (!top.IsDir)
            {
                throw new SyncException("remote_missing", "the server folder is not a folder");
            }
        }
        catch (ApiException e) when (e.Status == HttpStatusCode.NotFound)
        {
            throw new SyncException("remote_missing", "the server folder does not exist", e);
        }
        var pending = new Stack<string>();
        pending.Push(pair.RemotePath);
        while (pending.Count > 0)
        {
            var dir = pending.Pop();
            for (var offset = 0; ;)
            {
                var page = await client.ListAsync(pair.AreaId, dir, offset, 1000, ct).ConfigureAwait(false);
                foreach (var e in page.Entries)
                {
                    var p = Rel(e.Path);
                    if (Ignored(e.Name) || p.Length == 0)
                    {
                        continue;
                    }
                    if (e.Link || (!e.IsDir && !ValidLocalName(e.Name)) || items.ContainsKey(p))
                    {
                        _skipped.Add(p);
                        continue;
                    }
                    items[p] = new SyncItem(p, e.IsDir, e.Size ?? 0, e.Modified);
                    if (e.IsDir)
                    {
                        pending.Push(e.Path);
                    }
                }
                offset += page.Entries.Count;
                if (page.Entries.Count == 0 || offset >= page.Total)
                {
                    break;
                }
            }
        }
        return items;
    }

    /// <summary>Puts the last synced state of an unreadable subtree back in the scan, so it is neither deleted nor re-sent.</summary>
    private void KeepAsIs(string rel, bool local, Dictionary<string, SyncItem> items)
    {
        var prefix = rel + "/";
        foreach (var s in _state.Values.Where(s => s.Path.Equals(rel, StringComparison.OrdinalIgnoreCase) || s.Path.StartsWith(prefix, StringComparison.OrdinalIgnoreCase)))
        {
            items[s.Path] = local
                    ? new SyncItem(s.Path, s.IsDir, s.LocalSize, new DateTimeOffset(s.LocalTicks, TimeSpan.Zero))
                    : new SyncItem(s.Path, s.IsDir, s.RemoteSize, DateTimeOffset.FromUnixTimeSeconds(s.RemoteUnix));
        }
    }

    private static bool ValidLocalName(string name) =>
            name.IndexOfAny(['<', '>', ':', '"', '\\', '|', '?', '*']) < 0 && !name.EndsWith('.') && !name.EndsWith(' ');

    private string Rel(string remotePath) =>
            pair.RemotePath.Length == 0 ? remotePath : remotePath.Length > pair.RemotePath.Length ? remotePath[(pair.RemotePath.Length + 1)..] : "";

    private string Remote(string rel) => pair.RemotePath.Length == 0 ? rel : pair.RemotePath + "/" + rel;

    private string Local(string rel) => Path.Combine(pair.LocalRoot, rel.Replace('/', Path.DirectorySeparatorChar));

    private static SyncItem ItemOf(string rel, FileSystemInfo i) =>
            new(rel, i is DirectoryInfo, i is FileInfo f ? f.Length : 0, new DateTimeOffset(i.LastWriteTimeUtc, TimeSpan.Zero));

    // ---- actions ----

    private async Task<SyncItem> MkdirRemoteAsync(string rel, CancellationToken ct)
    {
        var remote = Remote(rel);
        try
        {
            await client.MkdirAsync(pair.AreaId, SyncPlanner.Parent(remote), Name(remote), ct: ct).ConfigureAwait(false);
        }
        catch (ApiException e) when (e.Code == "file.exists")
        {
            // Created meanwhile: fine.
        }
        var st = await client.StatAsync(pair.AreaId, remote, ct).ConfigureAwait(false);
        return new SyncItem(rel, true, 0, st.Modified);
    }

    private async Task UploadAsync(SyncAction a, CancellationToken ct)
    {
        var full = Local(a.Path);
        var now = ItemOf(a.Path, new FileInfo(full));
        if (now.Size != a.Local!.Size || now.Modified != a.Local.Modified)
        {
            throw new SyncException("changed_meanwhile", "the local file changed after the scan"); // next sync
        }
        var remote = Remote(a.Path);
        // Replace sends the previous server version to the trash; Fail never overwrites a file that appeared meanwhile.
        var res = await client.UploadFileAsync(full, pair.AreaId, SyncPlanner.Parent(remote), Name(remote),
                a.Replace ? ConflictPolicy.Replace : ConflictPolicy.Fail, ct: ct).ConfigureAwait(false);
        Remember(a.Path, false, now, new SyncItem(a.Path, false, res.Entry.Size ?? now.Size, res.Entry.Modified));
    }

    private async Task DownloadAsync(SyncAction a, CancellationToken ct)
    {
        var full = Local(a.Path);
        Directory.CreateDirectory(Path.GetDirectoryName(full)!);
        var temp = full + ".kbsync";
        if (File.Exists(temp))
        {
            File.Delete(temp); // our own scratch file from an interrupted sync
        }
        var entry = await client.DownloadFileAsync(pair.AreaId, Remote(a.Path), temp, ct: ct).ConfigureAwait(false);
        File.SetLastWriteTimeUtc(temp, entry.Modified.UtcDateTime);
        if (File.Exists(full))
        {
            var before = ItemOf(a.Path, new FileInfo(full));
            if (a.Local is null || before.Size != a.Local.Size || before.Modified != a.Local.Modified)
            {
                File.Delete(temp);
                throw new SyncException("changed_meanwhile", "the local file changed after the scan");
            }
            trash.Delete(full, false); // the replaced version stays in the Recycle Bin
        }
        File.Move(temp, full);
        Remember(a.Path, false, ItemOf(a.Path, new FileInfo(full)), new SyncItem(a.Path, false, entry.Size ?? 0, entry.Modified));
    }

    /// <summary>Changed on both sides: the local version is renamed "name (label yyyy-MM-dd HHmm).ext" and uploaded,
    /// and the server version is downloaded under the original name. Nobody's edits are lost.</summary>
    private async Task KeepBothAsync(SyncAction a, CancellationToken ct)
    {
        var full = Local(a.Path);
        var dir = Path.GetDirectoryName(full)!;
        var stamp = DateTime.Now.ToString("yyyy-MM-dd HHmm", System.Globalization.CultureInfo.InvariantCulture);
        var baseName = $"{Path.GetFileNameWithoutExtension(full)} ({conflictLabel} {Environment.MachineName} {stamp})";
        var copy = Path.Combine(dir, baseName + Path.GetExtension(full));
        for (var n = 2; File.Exists(copy) || Directory.Exists(copy); n++)
        {
            copy = Path.Combine(dir, $"{baseName} {n}{Path.GetExtension(full)}");
        }
        File.Move(full, copy);
        var copyRel = SyncPlanner.Parent(a.Path) is { Length: > 0 } parent ? parent + "/" + Path.GetFileName(copy) : Path.GetFileName(copy);
        var copyItem = ItemOf(copyRel, new FileInfo(copy));
        var res = await client.UploadFileAsync(copy, pair.AreaId, SyncPlanner.Parent(Remote(a.Path)), Path.GetFileName(copy), ConflictPolicy.Rename, ct: ct).ConfigureAwait(false);
        if (res.Entry.Name == Path.GetFileName(copy))
        {
            Remember(copyRel, false, copyItem, new SyncItem(copyRel, false, res.Entry.Size ?? copyItem.Size, res.Entry.Modified));
        }
        await DownloadAsync(a with { Local = null }, ct).ConfigureAwait(false);
    }

    private async Task TrashRemoteAsync(SyncAction a, CancellationToken ct)
    {
        var st = await client.TryStatAsync(pair.AreaId, Remote(a.Path), ct).ConfigureAwait(false);
        if (st is not null)
        {
            if (!a.IsDir && (st.Size != a.Remote!.Size || st.Modified.ToUnixTimeSeconds() != a.Remote.Modified.ToUnixTimeSeconds()))
            {
                throw new SyncException("changed_meanwhile", "the server file changed after the scan");
            }
            await client.TrashAsync(pair.AreaId, Remote(a.Path), ct).ConfigureAwait(false);
        }
        Forget(a.Path);
    }

    private void TrashLocal(SyncAction a)
    {
        var full = Local(a.Path);
        if (a.IsDir ? Directory.Exists(full) : File.Exists(full))
        {
            if (!a.IsDir)
            {
                var now = ItemOf(a.Path, new FileInfo(full));
                if (now.Size != a.Local!.Size || now.Modified != a.Local.Modified)
                {
                    throw new SyncException("changed_meanwhile", "the local file changed after the scan");
                }
            }
            trash.Delete(full, a.IsDir);
        }
        Forget(a.Path);
    }

    // ---- state ----

    private void Remember(string rel, bool isDir, SyncItem local, SyncItem remote) =>
            _state[rel] = new SyncStateEntry(rel, isDir, local.Size, local.Modified.UtcTicks, remote.Size, remote.Modified.ToUnixTimeSeconds());

    private void Forget(string rel)
    {
        var prefix = rel + "/";
        foreach (var k in _state.Keys.Where(k => k.Equals(rel, StringComparison.OrdinalIgnoreCase) || k.StartsWith(prefix, StringComparison.OrdinalIgnoreCase)).ToList())
        {
            _state.Remove(k);
        }
    }

    private static string Name(string path) => path[(path.LastIndexOf('/') + 1)..];

    private void LoadState()
    {
        _state.Clear();
        if (!File.Exists(stateFile))
        {
            return;
        }
        try
        {
            var doc = JsonSerializer.Deserialize(File.ReadAllText(stateFile), SyncJson.Default.SyncStateFile);
            if (doc is null || doc.PairId != pair.Id)
            {
                return;
            }
            foreach (var e in doc.Entries)
            {
                _state[e.Path] = e;
            }
        }
        catch (JsonException)
        {
            // A damaged state only costs a full comparison: with no state nothing is deleted, equal files are
            // recorded and differing ones are kept both ways as conflicts.
        }
    }

    private void SaveState()
    {
        Directory.CreateDirectory(Path.GetDirectoryName(Path.GetFullPath(stateFile))!);
        var tmp = stateFile + ".tmp";
        File.WriteAllText(tmp, JsonSerializer.Serialize(new SyncStateFile(1, pair.Id, _state.Values.ToList()), SyncJson.Default.SyncStateFile));
        File.Move(tmp, stateFile, overwrite: true);
    }
}

internal sealed record SyncStateFile(int Version, string PairId, IReadOnlyList<SyncStateEntry> Entries);

[JsonSourceGenerationOptions(PropertyNamingPolicy = JsonKnownNamingPolicy.CamelCase)]
[JsonSerializable(typeof(SyncStateFile))]
internal sealed partial class SyncJson : JsonSerializerContext;
