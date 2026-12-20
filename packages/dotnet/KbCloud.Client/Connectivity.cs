using System.Globalization;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json.Serialization;

namespace KbCloud.Client;

/// <summary>How an address reaches the server. Order is preference: home network, VPN, public domain.</summary>
public enum Route
{
    Lan,
    Vpn,
    Public,
}

/// <summary>What the user sees: at home, away (VPN or domain), or no server reachable.</summary>
public enum LinkMode
{
    Lan,
    Wan,
    Offline,
}

public static class Routes
{
    /// <summary>
    /// Classifies an address by its host, without any lookup. Tailscale: 100.64.0.0/10,
    /// fd7a:115c:a1e0::/48 and *.ts.net. Private, link-local and loopback IPs and single-label, .local,
    /// .lan names are the home network; any other IP or name is public (direct connection or a tunnel).
    /// </summary>
    public static Route Classify(Uri u)
    {
        ArgumentNullException.ThrowIfNull(u);
        var host = u.IdnHost.Trim('[', ']').TrimEnd('.').ToLowerInvariant();
        if (host.EndsWith(".ts.net", StringComparison.Ordinal))
        {
            return Route.Vpn;
        }
        if (System.Net.IPAddress.TryParse(host, out var ip))
        {
            var b = ip.GetAddressBytes();
            if (b.Length == 4)
            {
                if (b[0] == 100 && b[1] >= 64 && b[1] <= 127)
                {
                    return Route.Vpn;
                }
                // Home ranges (RFC 1918, link-local, loopback); any other IP is the house's Internet
                // address, a direct connection forwarded by the router (ADR-0039).
                return b[0] == 10 || (b[0] == 172 && b[1] >= 16 && b[1] <= 31) || (b[0] == 192 && b[1] == 168) ||
                    (b[0] == 169 && b[1] == 254) || b[0] == 127 ? Route.Lan : Route.Public;
            }
            if (b[0] == 0xfd && b[1] == 0x7a && b[2] == 0x11 && b[3] == 0x5c && b[4] == 0xa1 && b[5] == 0xe0)
            {
                return Route.Vpn;
            }
            return ip.IsIPv6LinkLocal || ip.IsIPv6UniqueLocal || System.Net.IPAddress.IsLoopback(ip) ? Route.Lan : Route.Public;
        }
        if (!host.Contains('.', StringComparison.Ordinal) || host.EndsWith(".local", StringComparison.Ordinal) ||
            host.EndsWith(".lan", StringComparison.Ordinal) || host.EndsWith(".home.arpa", StringComparison.Ordinal))
        {
            return Route.Lan;
        }
        return Route.Public;
    }

    public static LinkMode Mode(Route? r) => r switch
    {
        null => LinkMode.Offline,
        Route.Lan => LinkMode.Lan,
        _ => LinkMode.Wan,
    };

    /// <summary>Addresses in preference order (stable within a route).</summary>
    public static IReadOnlyList<Uri> Ordered(IEnumerable<Uri> uris) => uris.OrderBy(u => (int)Classify(u)).ToList();
}

/// <summary>GET /server/proof: the identity key's signature over a client nonce (ADR-0021).</summary>
public sealed record ServerProof(
    [property: JsonPropertyName("serverId")] string ServerId,
    [property: JsonPropertyName("spki")] string Spki,
    [property: JsonPropertyName("signature")] string Signature);

public static class Proof
{
    private const string Domain = "KBCLOUD-PROOF-1";

    public static string NewNonce() =>
        Convert.ToBase64String(RandomNumberGenerator.GetBytes(24)).TrimEnd('=').Replace('+', '-').Replace('/', '_');

    /// <summary>True when <paramref name="p"/> is a signature by the key whose SPKI SHA-256 is
    /// <paramref name="pin"/> over this nonce and server id (same check as identity.VerifyProof).</summary>
    public static bool Verify(ServerProof p, string pin, string serverId, string nonce)
    {
        ArgumentNullException.ThrowIfNull(p);
        try
        {
            var spki = Convert.FromBase64String(p.Spki);
            var fp = Convert.ToHexStringLower(SHA256.HashData(spki));
            if (p.ServerId != serverId || !Fingerprint.Matches(pin, fp))
            {
                return false;
            }
            using var key = ECDsa.Create();
            key.ImportSubjectPublicKeyInfo(spki, out _);
            return key.VerifyData(Encoding.UTF8.GetBytes($"{Domain}\n{serverId}\n{nonce}"), Convert.FromBase64String(p.Signature),
                HashAlgorithmName.SHA256, DSASignatureFormat.Rfc3279DerSequence);
        }
        catch (Exception e) when (e is FormatException or CryptographicException)
        {
            return false;
        }
    }
}

/// <summary>kbcloud://add?v=1&amp;id=…&amp;n=…&amp;fp=…&amp;u=… — the link behind the server panel's
/// pairing QR. It carries no secret: id, name, key fingerprint and addresses.</summary>
public sealed record PairingLink(string ServerId, string Name, string SpkiSha256, IReadOnlyList<Uri> Uris)
{
    private const int MaxUris = 8;

    public static PairingLink? Parse(string? text)
    {
        var s = text?.Trim() ?? "";
        if (!s.StartsWith("kbcloud://add?", StringComparison.OrdinalIgnoreCase))
        {
            return null;
        }
        var values = new Dictionary<string, List<string>>(StringComparer.Ordinal);
        foreach (var part in s[(s.IndexOf('?', StringComparison.Ordinal) + 1)..].Split('&', StringSplitOptions.RemoveEmptyEntries))
        {
            var eq = part.IndexOf('=', StringComparison.Ordinal);
            var k = Uri.UnescapeDataString((eq < 0 ? part : part[..eq]).Replace('+', ' '));
            var v = eq < 0 ? "" : Uri.UnescapeDataString(part[(eq + 1)..].Replace('+', ' '));
            (values.TryGetValue(k, out var l) ? l : values[k] = []).Add(v);
        }
        string? One(string k) => values.TryGetValue(k, out var l) ? l[0] : null;
        if (One("v") != "1")
        {
            return null;
        }
        var id = One("id");
        var fp = One("fp")?.ToLowerInvariant();
        if (string.IsNullOrWhiteSpace(id) || id.Length > 128 || fp is null || fp.Length != 64 || !fp.All(Uri.IsHexDigit))
        {
            return null;
        }
        var name = One("n") is { Length: > 0 } n ? n[..Math.Min(128, n.Length)] : id;
        var uris = (values.TryGetValue("u", out var us) ? us : [])
            .Select(u => Uri.TryCreate(u, UriKind.Absolute, out var x) && x.Scheme == Uri.UriSchemeHttps
                ? new Uri(x.GetLeftPart(UriPartial.Authority) + "/") : null)
            .OfType<Uri>().Distinct().Take(MaxUris).ToList();
        return uris.Count == 0 ? null : new PairingLink(id, name, fp, uris);
    }

    public override string ToString() => string.Create(CultureInfo.InvariantCulture, $"{Name} ({ServerId})");
}
