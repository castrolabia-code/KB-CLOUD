using System.Buffers.Binary;

namespace KbCloud.Client.Drive;

// Platform-neutral half of the Windows virtual drive (ADR-0037): how local paths inside the drive
// folder map to server areas and paths, what a placeholder remembers about its server version, and
// what a refresh must change. The Cloud Files interop lives in KbCloud.CloudFiles (Windows only);
// everything here is tested on any OS.

/// <summary>One top-level folder of the drive: a root the user can open on the server.</summary>
public sealed record DriveRoot(string LocalName, FileRoot Root);

/// <summary>Where a local path inside the drive lives on the server.</summary>
/// <param name="Path">Server path relative to the area ("" = area root).</param>
public sealed record DriveTarget(DriveRoot Root, string Path, bool IsRootFolder)
{
    public string AreaId => Root.Root.AreaId;

    public bool CanWrite => Root.Root.CanWrite;

    public string Name => Path.Length == 0 ? Root.LocalName : Path[(Path.LastIndexOf('/') + 1)..];

    public string Parent => Path.LastIndexOf('/') is var i && i >= 0 ? Path[..i] : "";
}

/// <summary>Maps drive-relative local paths to server locations.</summary>
public sealed class DriveMap
{
    private readonly Dictionary<string, DriveRoot> _byName = new(StringComparer.OrdinalIgnoreCase);

    public DriveMap(IEnumerable<FileRoot> roots)
    {
        ArgumentNullException.ThrowIfNull(roots);
        var list = new List<DriveRoot>();
        foreach (var r in roots)
        {
            var name = DriveNames.SafeName(r.Name);
            var unique = name;
            for (var n = 2; _byName.ContainsKey(unique); n++)
            {
                unique = $"{name} ({n})";
            }
            var dr = new DriveRoot(unique, r);
            _byName[unique] = dr;
            list.Add(dr);
        }
        Roots = list;
    }

    public IReadOnlyList<DriveRoot> Roots { get; }

    /// <summary>
    /// Resolves a path relative to the drive folder ("Fotos\2024\a.jpg"). Null for the drive folder
    /// itself and for names that are not one of the roots.
    /// </summary>
    public DriveTarget? Resolve(string relative)
    {
        ArgumentNullException.ThrowIfNull(relative);
        var parts = relative.Split(['\\', '/'], StringSplitOptions.RemoveEmptyEntries);
        if (parts.Length == 0 || !_byName.TryGetValue(parts[0], out var root))
        {
            return null;
        }
        if (parts.Any(p => p is "." or ".."))
        {
            return null;
        }
        var rest = string.Join('/', parts.Skip(1));
        var path = root.Root.Path.Length == 0 ? rest : rest.Length == 0 ? root.Root.Path : root.Root.Path + "/" + rest;
        return new DriveTarget(root, path, parts.Length == 1);
    }
}

/// <summary>Windows file-name rules for names that come from the server (which may run Linux).</summary>
public static class DriveNames
{
    private static readonly char[] Invalid = ['<', '>', ':', '"', '/', '\\', '|', '?', '*'];
    private static readonly System.Buffers.SearchValues<char> InvalidSearch = System.Buffers.SearchValues.Create(Invalid);

    private static readonly HashSet<string> Reserved = new(StringComparer.OrdinalIgnoreCase)
    {
        "CON", "PRN", "AUX", "NUL",
        "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
        "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9",
    };

    /// <summary>True when Windows can hold a file with exactly this name.</summary>
    public static bool IsValid(string name)
    {
        if (string.IsNullOrEmpty(name) || name.Length > 255 || name is "." or "..")
        {
            return false;
        }
        if (name.AsSpan().IndexOfAny(InvalidSearch) >= 0 || name.Any(c => c < 32) || name.EndsWith('.') || name.EndsWith(' '))
        {
            return false;
        }
        var stem = name.Split('.')[0];
        return !Reserved.Contains(stem);
    }

    /// <summary>A valid folder name for a root, keeping the server name where possible.</summary>
    public static string SafeName(string name)
    {
        var chars = (name ?? "").Select(c => c < 32 || Array.IndexOf(Invalid, c) >= 0 ? '_' : c).ToArray();
        var s = new string(chars).TrimEnd('.', ' ');
        if (s.Length == 0)
        {
            s = "_";
        }
        return IsValid(s) ? s : "_" + s;
    }
}

/// <summary>
/// What a placeholder remembers about the server version it shows: the modification time and size.
/// Hydration asks the server for exactly that version (HTTP If-Range), so a file that changed on the
/// server is never filled with a mix of two versions.
/// </summary>
public readonly record struct DriveIdentity(long ModifiedUtcTicks, long Size)
{
    private const byte Version = 1;
    public const int Length = 17;

    /// <summary>The identity every folder placeholder carries (Windows requires one).</summary>
    public static DriveIdentity Folder => new(0, 0);

    public DateTimeOffset Modified => new(ModifiedUtcTicks, TimeSpan.Zero);

    public static DriveIdentity Of(FileEntry e)
    {
        ArgumentNullException.ThrowIfNull(e);
        return new(e.Modified.UtcTicks, e.Size ?? 0);
    }

    public byte[] ToBytes()
    {
        var b = new byte[Length];
        b[0] = Version;
        BinaryPrimitives.WriteInt64LittleEndian(b.AsSpan(1), ModifiedUtcTicks);
        BinaryPrimitives.WriteInt64LittleEndian(b.AsSpan(9), Size);
        return b;
    }

    public static DriveIdentity? From(ReadOnlySpan<byte> b) =>
        b.Length == Length && b[0] == Version
            ? new DriveIdentity(BinaryPrimitives.ReadInt64LittleEndian(b[1..]), BinaryPrimitives.ReadInt64LittleEndian(b[9..]))
            : null;

    /// <summary>Same server version, at the second precision HTTP dates carry.</summary>
    public bool SameVersion(FileEntry e) =>
        e is not null && (e.Size ?? 0) == Size && Math.Abs(e.Modified.UtcTicks - ModifiedUtcTicks) < TimeSpan.TicksPerSecond;
}
