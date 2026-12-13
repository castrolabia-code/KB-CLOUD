using System.Text.Json.Serialization;

namespace KbCloud.Client;

// Files (ADR-0014), quotas (ADR-0015) and uploads (ADR-0016); mirrors openapi.yaml.

/// <summary>What to do when the target name exists. There is no silent overwrite:
/// <see cref="Replace"/> (uploads only) moves the existing file to the trash.</summary>
public enum ConflictPolicy
{
    Fail,
    Rename,
    Replace,
}

public sealed record FileRoot(string AreaId, string AreaName, string Path, string Name, string Access, string Status)
{
    public bool CanWrite => Access == "write";
    public bool IsAvailable => Status == "available";
}

public sealed record FileEntry(string Name, string Path, bool IsDir, long? Size, DateTimeOffset Modified, bool Link);

public sealed record FileListing(string AreaId, string Path, string Access, IReadOnlyList<FileEntry> Entries, int Total, int Offset)
{
    public bool CanWrite => Access == "write";
}

public sealed record TrashItem(string Id, string AreaId, string OriginalPath, string Name, bool IsDir, long? Size,
    string? DeletedBy, DateTimeOffset DeletedAt);

public sealed record TransferResult(FileEntry Entry, int SkippedLinks, bool SourceKept);

public sealed record UserUsage(long UsedBytes, long? QuotaBytes);

public sealed record UploadSession(string Id, string AreaId, string Path, string Name, long Size, long Received,
    long ChunkSize, string? Sha256, string OnConflict, DateTimeOffset? Modified, DateTimeOffset CreatedAt, DateTimeOffset UpdatedAt);

public sealed record UploadResult(FileEntry Entry, string Sha256);

/// <summary>Progress of one transfer. <see cref="Phase"/> is "hashing" while the
/// local file is checksummed before an upload, then "sending" or "receiving";
/// "retrying" after a dropped connection.</summary>
public sealed record TransferProgress(string Phase, long Done, long Total);

internal sealed record UploadList(IReadOnlyList<UploadSession> Items, long MaxChunk);

internal sealed record MkdirRequest(string Area, string Path, string Name, string OnConflict);

internal sealed record RenameRequest(string Area, string Path, string NewName, string OnConflict);

internal sealed record TransferRequest(string Area, string Path, string ToArea, string ToPath, string OnConflict);

internal sealed record PathRequest(string Area, string Path);

internal sealed record PolicyRequest(
    [property: JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? OnConflict);

internal sealed record UploadCreate(string Area, string Path, string Name, long Size, string Sha256, string OnConflict, string Modified);

internal sealed record AreaCreate(string Name, string Path, string Kind);

[JsonSourceGenerationOptions(PropertyNamingPolicy = JsonKnownNamingPolicy.CamelCase)]
[JsonSerializable(typeof(ItemList<FileRoot>))]
[JsonSerializable(typeof(ItemList<TrashItem>))]
[JsonSerializable(typeof(FileListing))]
[JsonSerializable(typeof(FileEntry))]
[JsonSerializable(typeof(TrashItem))]
[JsonSerializable(typeof(TransferResult))]
[JsonSerializable(typeof(UserUsage))]
[JsonSerializable(typeof(UploadSession))]
[JsonSerializable(typeof(UploadResult))]
[JsonSerializable(typeof(UploadList))]
[JsonSerializable(typeof(MkdirRequest))]
[JsonSerializable(typeof(RenameRequest))]
[JsonSerializable(typeof(TransferRequest))]
[JsonSerializable(typeof(PathRequest))]
[JsonSerializable(typeof(PolicyRequest))]
[JsonSerializable(typeof(UploadCreate))]
[JsonSerializable(typeof(AreaCreate))]
[JsonSerializable(typeof(StorageArea))]
internal sealed partial class FileJson : JsonSerializerContext;
