using System.IO;
using System.Security.Cryptography;
using System.Text;
using KbCloud.Client;

namespace KbCloud.Admin;

/// <summary>Refresh tokens encrypted with DPAPI for the current Windows user
/// (ADR-0010): another account on the PC, or a copied file, cannot use them.</summary>
public sealed class DpapiTokenStore : ITokenStore
{
    private static readonly byte[] Entropy = Encoding.UTF8.GetBytes("KB-CLOUD VALHALLA admin refresh token v1");

    private static string PathFor(string serverId)
    {
        if (!Guid.TryParse(serverId, out var id))
        {
            throw new ArgumentException("invalid server id", nameof(serverId));
        }
        return Path.Combine(Settings.Folder, "tokens", id.ToString("D") + ".bin");
    }

    public string? Load(string serverId)
    {
        var p = PathFor(serverId);
        if (!File.Exists(p))
        {
            return null;
        }
        try
        {
            return Encoding.UTF8.GetString(ProtectedData.Unprotect(File.ReadAllBytes(p), Entropy, DataProtectionScope.CurrentUser));
        }
        catch (CryptographicException)
        {
            File.Delete(p); // Unreadable (other user / profile reset): sign in again.
            return null;
        }
    }

    public void Save(string serverId, string refreshToken)
    {
        var p = PathFor(serverId);
        Directory.CreateDirectory(Path.GetDirectoryName(p)!);
        File.WriteAllBytes(p, ProtectedData.Protect(Encoding.UTF8.GetBytes(refreshToken), Entropy, DataProtectionScope.CurrentUser));
    }

    public void Clear(string serverId)
    {
        var p = PathFor(serverId);
        if (File.Exists(p))
        {
            File.Delete(p);
        }
    }
}
