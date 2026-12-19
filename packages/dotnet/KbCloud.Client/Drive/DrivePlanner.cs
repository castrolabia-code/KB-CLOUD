namespace KbCloud.Client.Drive;

/// <summary>What the drive folder holds under one name (read from the Cloud Files state on Windows).</summary>
/// <param name="IsPlaceholder">Managed by the drive; false for files and folders the user just made.</param>
/// <param name="InSync">The local content is the server version the identity names.</param>
/// <param name="Partial">A folder whose content has not been listed yet (Windows asks for it on first open).</param>
public sealed record LocalEntry(string Name, bool IsDir, bool IsPlaceholder, bool InSync, DriveIdentity? Identity, bool Partial = false);

public enum DriveActionKind
{
    /// <summary>New on the server: show it locally, without data.</summary>
    CreatePlaceholder,

    /// <summary>Changed on the server, unchanged here: new size and date, local data dropped.</summary>
    UpdatePlaceholder,

    /// <summary>Gone from the server (it is in the server trash), untouched here: remove the local placeholder.</summary>
    RemoveLocal,

    /// <summary>Made here: send it to the server under a free name, then manage it.</summary>
    Upload,

    /// <summary>Edited here, unchanged on the server: send the new content (the old one goes to the server trash).</summary>
    UploadChange,

    /// <summary>Edited here and changed on the server: keep both, the local edit under a new name.</summary>
    UploadConflict,

    /// <summary>A listed folder on both sides: visit it.</summary>
    Descend,
}

public sealed record DriveAction(DriveActionKind Kind, string Name, FileEntry? Remote, LocalEntry? Local);

/// <summary>
/// Compares one folder of the drive with the server listing of the same folder. Nothing local that is
/// not in sync is ever removed or overwritten: local work is uploaded, and a clash keeps both copies.
/// </summary>
public static class DrivePlanner
{
    /// <summary>Local names that are never uploaded: Office lock and temporary files, shell metadata, partial downloads.</summary>
    public static bool IsIgnoredLocal(string name)
    {
        ArgumentNullException.ThrowIfNull(name);
        return name.StartsWith("~$", StringComparison.Ordinal)
            || name.EndsWith(".tmp", StringComparison.OrdinalIgnoreCase)
            || name.EndsWith(".kbpart", StringComparison.OrdinalIgnoreCase)
            || name.Equals("desktop.ini", StringComparison.OrdinalIgnoreCase)
            || name.Equals("Thumbs.db", StringComparison.OrdinalIgnoreCase)
            || name.StartsWith(".kbcloud-", StringComparison.Ordinal);
    }

    /// <param name="skipped">Server names Windows cannot hold (for example "a:b" from a Linux disk).</param>
    public static IReadOnlyList<DriveAction> Plan(IEnumerable<FileEntry> remote, IEnumerable<LocalEntry> local, bool canWrite, out int skipped)
    {
        ArgumentNullException.ThrowIfNull(remote);
        ArgumentNullException.ThrowIfNull(local);
        skipped = 0;
        var r = new Dictionary<string, FileEntry>(StringComparer.OrdinalIgnoreCase);
        foreach (var e in remote)
        {
            if (!DriveNames.IsValid(e.Name) || r.ContainsKey(e.Name))
            {
                skipped++; // invalid on Windows, or differs from another name only by case
                continue;
            }
            r[e.Name] = e;
        }
        var l = new Dictionary<string, LocalEntry>(StringComparer.OrdinalIgnoreCase);
        foreach (var e in local)
        {
            if (!IsIgnoredLocal(e.Name))
            {
                l[e.Name] = e;
            }
        }
        var actions = new List<DriveAction>();
        foreach (var (name, re) in r)
        {
            if (!l.TryGetValue(name, out var le))
            {
                actions.Add(new(DriveActionKind.CreatePlaceholder, re.Name, re, null));
                continue;
            }
            if (re.IsDir != le.IsDir)
            {
                continue; // a file here, a folder there: leave both alone
            }
            if (re.IsDir)
            {
                if (!le.Partial)
                {
                    actions.Add(new(DriveActionKind.Descend, le.Name, re, le));
                }
                continue;
            }
            if (!le.IsPlaceholder)
            {
                if (canWrite)
                {
                    actions.Add(new(DriveActionKind.UploadConflict, le.Name, re, le));
                }
                continue;
            }
            var same = le.Identity is { } id && id.SameVersion(re);
            if (le.InSync)
            {
                if (!same)
                {
                    actions.Add(new(DriveActionKind.UpdatePlaceholder, le.Name, re, le));
                }
            }
            else if (canWrite)
            {
                actions.Add(new(same ? DriveActionKind.UploadChange : DriveActionKind.UploadConflict, le.Name, re, le));
            }
        }
        foreach (var (name, le) in l)
        {
            if (r.ContainsKey(name))
            {
                continue;
            }
            if (le.IsPlaceholder && le.InSync)
            {
                actions.Add(new(DriveActionKind.RemoveLocal, le.Name, null, le));
            }
            else if (canWrite)
            {
                actions.Add(new(DriveActionKind.Upload, le.Name, null, le));
            }
        }
        return actions;
    }
}

/// <summary>Cloud Files transfers must be 4 KiB aligned, except the last one, which ends at the end of the file.</summary>
public static class DriveTransfer
{
    public const int Alignment = 4096;

    /// <summary>The range to request for a hydration, clamped to the file and aligned as Windows requires.</summary>
    public static (long Offset, long Length) Clamp(long offset, long length, long fileSize)
    {
        var start = Math.Max(0, offset / Alignment * Alignment);
        var end = Math.Min(fileSize, offset + length);
        if (end < fileSize)
        {
            end = Math.Min(fileSize, (end + Alignment - 1) / Alignment * Alignment);
        }
        return start >= end ? (start, 0) : (start, end - start);
    }
}
