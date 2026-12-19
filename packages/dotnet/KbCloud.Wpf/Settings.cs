using System.IO;
using System.Text.Json;
using KbCloud.Client;

namespace KbCloud.Wpf;

/// <summary>A trusted server. Contains no secrets: the refresh token is kept
/// separately, encrypted with DPAPI (<see cref="DpapiTokenStore"/>).</summary>
/// <param name="AltUris">Other addresses of the same server (home network, Tailscale, a public domain);
/// all of them prove the same pinned key.</param>
public sealed record ServerProfile(string ServerId, string Name, string BaseUri, string SpkiSha256, string Username,
    IReadOnlyList<string>? AltUris = null)
{
    public const int MaxAddresses = 4;

    public ServerEndpoint Endpoint => new(new Uri(BaseUri), SpkiSha256, ServerId,
        (AltUris ?? []).Select(u => Uri.TryCreate(u, UriKind.Absolute, out var x) ? x : null).OfType<Uri>().ToList());

    /// <summary>All known addresses, <paramref name="preferred"/> first.</summary>
    public ServerProfile WithPreferred(string preferred) => this with
    {
        BaseUri = preferred,
        AltUris = new[] { BaseUri }.Concat(AltUris ?? []).Where(u => u != preferred).Distinct().Take(MaxAddresses - 1).ToList(),
    };
}

/// <summary>A local folder kept in step with a server folder (ADR-0022). Holds no secret.</summary>
/// <param name="RemoteLabel">What the user sees for the server folder, e.g. "Fotos / Viaje".</param>
public sealed record SyncFolder(string Id, string ServerId, string LocalRoot, string AreaId, string RemotePath, string RemoteLabel,
    bool Paused = false, DateTimeOffset? LastSync = null)
{
    public KbCloud.Client.Sync.SyncPair Pair => new(Id, LocalRoot, AreaId, RemotePath);

    /// <summary>The state of the last sync, per folder, next to the settings.</summary>
    public string StateFile => Path.Combine(Settings.Folder, "sync", Id + ".json");
}

/// <summary>The virtual drive of one server (ADR-0037): where its folder is and whether it is on. Holds no secret.</summary>
public sealed record DriveSetting(string ServerId, string LocalRoot, bool Enabled = true);

public sealed class Settings
{
    public List<SyncFolder> SyncFolders { get; set; } = [];

    public List<DriveSetting> Drives { get; set; } = [];

    public string? Language { get; set; }

    public List<ServerProfile> Servers { get; set; } = [];

    /// <summary>Transfer speed limits in MB/s; 0 = no limit.</summary>
    public int UploadLimitMBps { get; set; }

    public int DownloadLimitMBps { get; set; }

    /// <summary>Per-app folder name under %LOCALAPPDATA%\KB-CLOUD (set once at startup).</summary>
    public static string AppName { get; set; } = "Admin";

    public static string Folder => Path.Combine(
        Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "KB-CLOUD", AppName);

    private static string FilePath => Path.Combine(Folder, "settings.json");

    private static readonly JsonSerializerOptions Options = new() { WriteIndented = true };

    public static Settings Load()
    {
        try
        {
            return File.Exists(FilePath)
                ? JsonSerializer.Deserialize<Settings>(File.ReadAllText(FilePath), Options) ?? new Settings()
                : new Settings();
        }
        catch (JsonException)
        {
            return new Settings(); // A corrupt settings file must not block the app.
        }
    }

    public void Save()
    {
        Directory.CreateDirectory(Folder);
        var tmp = FilePath + ".tmp";
        File.WriteAllText(tmp, JsonSerializer.Serialize(this, Options));
        File.Move(tmp, FilePath, overwrite: true);
    }

    /// <summary>Remembers which address answered, keeping the server's place in the list.</summary>
    public void PreferAddress(string serverId, string baseUri)
    {
        var i = Servers.FindIndex(s => s.ServerId == serverId);
        if (i >= 0 && Servers[i].BaseUri != baseUri)
        {
            Servers[i] = Servers[i].WithPreferred(baseUri);
            Save();
        }
    }

    public void Remember(ServerProfile p)
    {
        Servers.RemoveAll(s => s.ServerId == p.ServerId);
        Servers.Insert(0, p);
        Save();
    }
}
