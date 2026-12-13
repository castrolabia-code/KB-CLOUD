using System.IO;
using System.Text.Json;

namespace KbCloud.Admin;

/// <summary>A trusted server. Contains no secrets: the refresh token is kept
/// separately, encrypted with DPAPI (<see cref="DpapiTokenStore"/>).</summary>
public sealed record ServerProfile(string ServerId, string Name, string BaseUri, string SpkiSha256, string Username);

public sealed class Settings
{
    public string? Language { get; set; }

    public List<ServerProfile> Servers { get; set; } = [];

    /// <summary>Transfer speed limits in MB/s; 0 = no limit.</summary>
    public int UploadLimitMBps { get; set; }

    public int DownloadLimitMBps { get; set; }

    public static string Folder { get; } = Path.Combine(
        Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "KB-CLOUD", "Admin");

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

    public void Remember(ServerProfile p)
    {
        Servers.RemoveAll(s => s.ServerId == p.ServerId);
        Servers.Insert(0, p);
        Save();
    }
}
