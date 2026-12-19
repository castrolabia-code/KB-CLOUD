namespace KbCloud.Client.Sync;

/// <summary>One file or folder as seen on one side, by its "/"-separated path relative to the synced folder.</summary>
public sealed record SyncItem(string Path, bool IsDir, long Size, DateTimeOffset Modified);

/// <summary>What both sides looked like after the last successful sync of a path (ADR-0022).</summary>
public sealed record SyncStateEntry(string Path, bool IsDir, long LocalSize, long LocalTicks, long RemoteSize, long RemoteUnix);

public enum SyncActionKind
{
    /// <summary>Both sides already match: only the state is recorded.</summary>
    Record,
    /// <summary>Gone on both sides: the state entry is dropped.</summary>
    Forget,
    MkdirLocal,
    MkdirRemote,
    Upload,
    Download,
    /// <summary>Changed on both sides: both versions are kept (the local one under a conflict name).</summary>
    Conflict,
    /// <summary>Deleted locally: the server copy goes to the server's trash (restorable).</summary>
    TrashRemote,
    /// <summary>Deleted on the server: the local copy goes to the Recycle Bin (restorable).</summary>
    TrashLocal,
    /// <summary>A file on one side and a folder on the other: left alone and reported.</summary>
    TypeClash,
}

/// <param name="Replace">For Upload/Download: an older version exists on the target side (it goes to the trash).</param>
/// <param name="Count">Files affected (a folder sent to the trash counts every file inside it).</param>
public sealed record SyncAction(SyncActionKind Kind, string Path, bool IsDir, SyncItem? Local, SyncItem? Remote, bool Replace = false, int Count = 1);

public sealed record SyncPlan(IReadOnlyList<SyncAction> Actions, int Deletions, bool NeedsConfirmation)
{
    public int Work => Actions.Count(a => a.Kind is not (SyncActionKind.Record or SyncActionKind.Forget));
}

/// <summary>
/// Three-way comparison of the local folder, the server folder and the state of the last sync. Pure: no I/O.
/// Nothing is ever overwritten or deleted without a copy: replaced versions and deletions go to a trash, and a
/// path changed on both sides keeps both versions.
/// </summary>
public static class SyncPlanner
{
    /// <summary>Remote times have one-second precision; FAT/exFAT volumes two.</summary>
    public static readonly TimeSpan TimeTolerance = TimeSpan.FromSeconds(2);

    /// <summary>A plan deleting more than this many files, and more than <see cref="MassDeleteShare"/> of the synced
    /// files, waits for the user's confirmation (a disconnected drive or an emptied folder must never propagate).</summary>
    public const int MassDeleteFloor = 20;

    public const double MassDeleteShare = 0.3;

    public static SyncPlan Plan(IReadOnlyDictionary<string, SyncItem> local, IReadOnlyDictionary<string, SyncItem> remote,
            IReadOnlyDictionary<string, SyncStateEntry> state)
    {
        ArgumentNullException.ThrowIfNull(local);
        ArgumentNullException.ThrowIfNull(remote);
        ArgumentNullException.ThrowIfNull(state);
        var paths = new SortedSet<string>(local.Keys, StringComparer.OrdinalIgnoreCase);
        paths.UnionWith(remote.Keys);
        paths.UnionWith(state.Keys);

        var actions = new Dictionary<string, SyncAction>(StringComparer.OrdinalIgnoreCase);
        foreach (var p in paths)
        {
            local.TryGetValue(p, out var l);
            remote.TryGetValue(p, out var r);
            state.TryGetValue(p, out var s);
            if (Decide(p, l, r, s) is { } a)
            {
                actions[p] = a;
            }
        }

        CollapseFolderDeletions(actions, SyncActionKind.TrashRemote, SyncActionKind.MkdirLocal);
        CollapseFolderDeletions(actions, SyncActionKind.TrashLocal, SyncActionKind.MkdirRemote);

        var ordered = actions.Values.OrderBy(a => Rank(a.Kind)).ThenBy(a => Depth(a.Path)).ThenBy(a => a.Path, StringComparer.OrdinalIgnoreCase).ToList();
        var deletions = ordered.Where(a => a.Kind is SyncActionKind.TrashLocal or SyncActionKind.TrashRemote).Sum(a => a.Count);
        var syncedFiles = state.Values.Count(e => !e.IsDir);
        var localFiles = local.Values.Count(i => !i.IsDir);
        var remoteFiles = remote.Values.Count(i => !i.IsDir);
        var massive = deletions > MassDeleteFloor && deletions > syncedFiles * MassDeleteShare;
        // One whole side empty while the last sync had files: an unplugged drive or a wiped folder, never a wish.
        var sideEmptied = syncedFiles > 0 && deletions > 0 && (localFiles == 0 || remoteFiles == 0);
        return new SyncPlan(ordered, deletions, massive || sideEmptied);
    }

    private static SyncAction? Decide(string p, SyncItem? l, SyncItem? r, SyncStateEntry? s)
    {
        if (l is not null && r is not null && l.IsDir != r.IsDir)
        {
            return new SyncAction(SyncActionKind.TypeClash, p, false, l, r);
        }
        var isDir = (l ?? r)?.IsDir ?? s!.IsDir;
        if (isDir)
        {
            return (l, r, s) switch
            {
                ({ }, { }, _) => new SyncAction(SyncActionKind.Record, p, true, l, r),
                ({ }, null, null) => new SyncAction(SyncActionKind.MkdirRemote, p, true, l, null),
                (null, { }, null) => new SyncAction(SyncActionKind.MkdirLocal, p, true, null, r),
                // Deleted on one side: decided per folder in CollapseFolderDeletions (anything new inside keeps it).
                ({ }, null, { }) => new SyncAction(SyncActionKind.TrashLocal, p, true, l, null, Count: 0),
                (null, { }, { }) => new SyncAction(SyncActionKind.TrashRemote, p, true, null, r, Count: 0),
                _ => new SyncAction(SyncActionKind.Forget, p, true, null, null),
            };
        }

        if (s is null || s.IsDir)
        {
            return (l, r) switch
            {
                ({ }, { }) => Same(l, r) ? new SyncAction(SyncActionKind.Record, p, false, l, r) : new SyncAction(SyncActionKind.Conflict, p, false, l, r),
                ({ }, null) => new SyncAction(SyncActionKind.Upload, p, false, l, null),
                (null, { }) => new SyncAction(SyncActionKind.Download, p, false, null, r),
                _ => new SyncAction(SyncActionKind.Forget, p, false, null, null),
            };
        }

        var lChanged = l is null || l.Size != s.LocalSize || l.Modified.UtcTicks != s.LocalTicks;
        var rChanged = r is null || r.Size != s.RemoteSize || r.Modified.ToUnixTimeSeconds() != s.RemoteUnix;
        return (l, r) switch
        {
            (null, null) => new SyncAction(SyncActionKind.Forget, p, false, null, null),
            ({ }, { }) when !lChanged && !rChanged => null,
            ({ }, { }) when lChanged && !rChanged => new SyncAction(SyncActionKind.Upload, p, false, l, r, Replace: true),
            ({ }, { }) when !lChanged && rChanged => new SyncAction(SyncActionKind.Download, p, false, l, r, Replace: true),
            ({ }, { }) => Same(l, r) ? new SyncAction(SyncActionKind.Record, p, false, l, r) : new SyncAction(SyncActionKind.Conflict, p, false, l, r),
            // Deleted locally: propagate only if the server copy is still the synced one; otherwise bring it back.
            (null, { }) => rChanged ? new SyncAction(SyncActionKind.Download, p, false, null, r) : new SyncAction(SyncActionKind.TrashRemote, p, false, null, r),
            // Deleted on the server: same rule the other way.
            ({ }, null) => lChanged ? new SyncAction(SyncActionKind.Upload, p, false, l, null) : new SyncAction(SyncActionKind.TrashLocal, p, false, l, null),
        };
    }

    /// <summary>
    /// A folder deleted on one side is deleted on the other only if everything inside it would be deleted too
    /// (nothing new or changed there); then a single folder deletion replaces the per-file ones. Otherwise the
    /// folder is recreated and only the unchanged files inside follow the deletion.
    /// </summary>
    private static void CollapseFolderDeletions(Dictionary<string, SyncAction> actions, SyncActionKind delete, SyncActionKind recreate)
    {
        var folders = actions.Values.Where(a => a.IsDir && a.Kind == delete).OrderBy(a => Depth(a.Path)).ToList();
        foreach (var f in folders)
        {
            if (!actions.TryGetValue(f.Path, out var current) || current.Kind != delete)
            {
                continue; // already folded into a parent
            }
            var prefix = f.Path + "/";
            var inside = actions.Values.Where(a => a.Path.StartsWith(prefix, StringComparison.OrdinalIgnoreCase)).ToList();
            var allGo = inside.All(a => a.Kind is SyncActionKind.Forget || a.Kind == delete);
            if (allGo)
            {
                foreach (var a in inside)
                {
                    actions.Remove(a.Path);
                }
                actions[f.Path] = f with { Count = inside.Count(a => !a.IsDir && a.Kind == delete) };
            }
            else
            {
                actions[f.Path] = new SyncAction(recreate, f.Path, true, f.Local, f.Remote);
            }
        }
        // Folders kept because of their content must also keep their parents.
        foreach (var keep in actions.Values.Where(a => a.Kind == recreate).Select(a => a.Path).ToList())
        {
            for (var parent = Parent(keep); parent.Length > 0; parent = Parent(parent))
            {
                if (actions.TryGetValue(parent, out var pa) && pa.Kind == delete && pa.IsDir)
                {
                    actions[parent] = new SyncAction(recreate, parent, true, pa.Local, pa.Remote);
                }
            }
        }
    }

    private static bool Same(SyncItem l, SyncItem r) => l.Size == r.Size && (l.Modified - r.Modified).Duration() <= TimeTolerance;

    private static int Rank(SyncActionKind k) => k switch
    {
        SyncActionKind.MkdirLocal or SyncActionKind.MkdirRemote => 0,
        SyncActionKind.Upload or SyncActionKind.Download or SyncActionKind.Conflict => 1,
        SyncActionKind.TrashLocal or SyncActionKind.TrashRemote => 2,
        _ => 3,
    };

    internal static int Depth(string p) => p.Count(c => c == '/');

    internal static string Parent(string p) => p.LastIndexOf('/') is var i and > 0 ? p[..i] : "";
}
