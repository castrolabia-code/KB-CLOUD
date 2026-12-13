using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;

namespace KbCloud.Client;

/// <summary>SPKI SHA-256 fingerprints, computed exactly like the server
/// (identity.SPKIFingerprint): lowercase hex of SHA-256(SubjectPublicKeyInfo).</summary>
public static class Fingerprint
{
    public static string Compute(X509Certificate certificate)
    {
        ArgumentNullException.ThrowIfNull(certificate);
        using var cert = new X509Certificate2(certificate);
        byte[] spki = cert.PublicKey.ExportSubjectPublicKeyInfo();
        return Convert.ToHexStringLower(SHA256.HashData(spki));
    }

    /// <summary>Groups a fingerprint for human comparison: AB12:CD34:…</summary>
    public static string Format(string hex)
    {
        ArgumentNullException.ThrowIfNull(hex);
        var upper = hex.ToUpperInvariant();
        return string.Join(':', Enumerable.Range(0, (upper.Length + 3) / 4)
            .Select(i => upper.Substring(i * 4, Math.Min(4, upper.Length - (i * 4)))));
    }

    /// <summary>Constant-time comparison of two hex fingerprints (case-insensitive).</summary>
    public static bool Matches(string expected, string actual)
    {
        ArgumentNullException.ThrowIfNull(expected);
        ArgumentNullException.ThrowIfNull(actual);
        var a = System.Text.Encoding.ASCII.GetBytes(expected.ToLowerInvariant());
        var b = System.Text.Encoding.ASCII.GetBytes(actual.ToLowerInvariant());
        return a.Length == 64 && CryptographicOperations.FixedTimeEquals(a, b);
    }
}
