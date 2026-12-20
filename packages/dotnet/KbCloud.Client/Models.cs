using System.Text.Json.Serialization;

namespace KbCloud.Client;

// Mirrors packages/api-contracts/openapi.yaml (components.schemas).

public sealed record ServerInfo(string ServerId, string ServerName, string Product, string Version,
    string ApiVersion, string SpkiSha256, DateTimeOffset CertificateExpiry, string? MinClientVersion = null);

public sealed record User(string Id, string Username, string DisplayName, string Role, string Status,
    bool TotpEnabled, long? QuotaBytes, int FailedLogins, DateTimeOffset PasswordChangedAt,
    DateTimeOffset CreatedAt, DateTimeOffset UpdatedAt)
{
    public bool IsAdmin => Role == "admin";
    public bool IsActive => Status == "active";
}

public sealed record Tokens(string AccessToken, DateTimeOffset AccessExpiresAt, string RefreshToken,
    DateTimeOffset RefreshExpiresAt, string SessionId, User User);

public sealed record Disk(long TotalBytes, long FreeBytes);

public sealed record MemoryInfo(long TotalBytes, long AvailableBytes, long UsedBytes);

public sealed record ProcessMetrics(int Pid, long? ResidentBytes, long GoHeapBytes, long GoSysBytes, int Goroutines);

public sealed record SystemMetrics(DateTimeOffset CollectedAt, double? CpuPercent, MemoryInfo? Memory,
    ProcessMetrics Process, Disk? DataDirDisk, long ServerUptimeS, long? HostUptimeS, NetworkMetrics? Network,
    DiskIO? DataDirIO = null);

public sealed record DiskIO(double ReadBytesPerSec, double WriteBytesPerSec, double? BusyPercent);

public sealed record NetworkMetrics(double RxBytesPerSec, double TxBytesPerSec, int Adapters);

public sealed record StorageArea(string Id, string Name, string Path, string Kind, string Status,
    string? VolumeHint, long? QuotaBytes, DateTimeOffset CreatedAt, DateTimeOffset? LastSeenAt,
    DateTimeOffset? LastCheckedAt, Disk? Capacity);

public sealed record Session(string Id, string UserId, string DeviceName, string DeviceKind,
    DateTimeOffset CreatedAt, DateTimeOffset LastUsedAt, string? LastIp, DateTimeOffset ExpiresAt,
    DateTimeOffset? RevokedAt, bool Current);

public sealed record ActivityEntry(long Id, DateTimeOffset At, string? Actor, string Action, string? Target,
    string Outcome, string? RemoteIp, string? Details);

/// <summary>How other devices of the home network reach the server (GET admin/system/access).</summary>
public sealed record LanAccess(int Port, bool AllAddresses, IReadOnlyList<LanAddress> Addresses, bool? FirewallRule,
    IReadOnlyList<LanAddress>? VpnAddresses = null, bool? VpnFirewallRule = null, bool? InternetFirewallRule = null);

public sealed record LanAddress(string Interface, string Address, string Url, NetworkProfile? Network);

/// <summary>Windows network category: private, public or domain.</summary>
public sealed record NetworkProfile(string Name, string Category);

internal sealed record ItemList<T>(IReadOnlyList<T> Items);

internal sealed record ErrorEnvelope(ErrorBody? Error);

internal sealed record ErrorBody(string Code, string Message, string? RequestId);

internal sealed record MeResponse(User User, string SessionId);

internal sealed record LoginRequest(string Username, string Password, string DeviceName, string DeviceKind,
    [property: JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? TotpCode,
    [property: JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? RecoveryCode);

internal sealed record RefreshRequest(string RefreshToken);

[JsonSourceGenerationOptions(PropertyNamingPolicy = JsonKnownNamingPolicy.CamelCase)]
[JsonSerializable(typeof(ServerInfo))]
[JsonSerializable(typeof(ClientUpdates))]
[JsonSerializable(typeof(UpdateSettingsRequest))]
[JsonSerializable(typeof(ServerProof))]
[JsonSerializable(typeof(Tokens))]
[JsonSerializable(typeof(SystemMetrics))]
[JsonSerializable(typeof(LanAccess))]
[JsonSerializable(typeof(ItemList<StorageArea>))]
[JsonSerializable(typeof(ItemList<User>))]
[JsonSerializable(typeof(ItemList<Session>))]
[JsonSerializable(typeof(ItemList<ActivityEntry>))]
[JsonSerializable(typeof(ErrorEnvelope))]
[JsonSerializable(typeof(MeResponse))]
[JsonSerializable(typeof(LoginRequest))]
[JsonSerializable(typeof(RefreshRequest))]
[JsonSerializable(typeof(User))]
[JsonSerializable(typeof(Dictionary<string, string>))]
[JsonSerializable(typeof(Dictionary<string, object>))]
internal sealed partial class ApiJson : JsonSerializerContext;
