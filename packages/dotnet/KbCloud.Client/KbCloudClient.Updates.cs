using System.Globalization;
using System.Net.Http.Json;
using System.Reflection;
using System.Security.Cryptography;
using System.Text.RegularExpressions;

namespace KbCloud.Client;

// New-version notifications (ADR-0038): the server verified the signed
// manifest; the app checks the package's SHA-256 again before offering to run it.

public sealed record UpdateArtifact(string Kind, string Name, long Size, string Sha256, bool Available);

public sealed record LatestRelease(string Version, DateTimeOffset Released, string Notes, string? MinClientVersion,
    IReadOnlyList<UpdateArtifact> Artifacts);

internal sealed record UpdateSettingsRequest(string Source, IReadOnlyList<string> TrustedKeys, bool AutoCheck);

public sealed record ClientUpdates(string ServerVersion, string MinClientVersion, LatestRelease? Latest);

/// <summary>What the app should tell the user.</summary>
/// <param name="MustUpdate">This app is older than the server accepts.</param>
/// <param name="Offer">A newer package of this app, downloaded and verified on the server.</param>
/// <param name="Newer">A newer version exists, but its package is not on the server yet.</param>
public sealed record UpdateAdvice(bool MustUpdate, UpdateArtifact? Offer, LatestRelease? Newer)
{
    public bool HasNews => MustUpdate || Offer is not null || Newer is not null;

    /// <summary>Decides what to show for an app of <paramref name="kind"/> at <paramref name="current"/>.</summary>
    public static UpdateAdvice For(ClientUpdates u, string kind, string current)
    {
        ArgumentNullException.ThrowIfNull(u);
        var must = AppVersion.Compare(current, u.MinClientVersion) < 0;
        if (u.Latest is not { } l || AppVersion.Compare(l.Version, current) <= 0)
        {
            return new UpdateAdvice(must, null, null);
        }
        var art = l.Artifacts.FirstOrDefault(a => a.Kind == kind);
        return art is { Available: true } ? new UpdateAdvice(must, art, l) : new UpdateAdvice(must, null, art is null ? null : l);
    }
}

/// <summary>Semantic-version helpers shared by the apps (same rules as the server).</summary>
public static partial class AppVersion
{
    public const string WindowsInstaller = "client-installer";
    public const string AndroidApk = "android-apk";

    [GeneratedRegex(@"^(\d{1,6})\.(\d{1,6})\.(\d{1,6})(?:-([0-9A-Za-z.-]{1,32}))?$")]
    private static partial Regex Pattern();

    /// <summary>The running app's version (informational version without the "+commit" suffix).</summary>
    public static string Current(Assembly? assembly = null)
    {
        var a = assembly ?? Assembly.GetEntryAssembly() ?? typeof(AppVersion).Assembly;
        var v = a.GetCustomAttribute<AssemblyInformationalVersionAttribute>()?.InformationalVersion
            ?? a.GetName().Version?.ToString(3) ?? "0.0.0";
        var plus = v.IndexOf('+', StringComparison.Ordinal);
        return plus >= 0 ? v[..plus] : v;
    }

    /// <summary>-1, 0 or 1. A pre-release sorts before its release; invalid versions sort first.</summary>
    public static int Compare(string a, string b)
    {
        var ma = Pattern().Match(a ?? "");
        var mb = Pattern().Match(b ?? "");
        if (!ma.Success || !mb.Success)
        {
            return ma.Success.CompareTo(mb.Success);
        }
        for (var i = 1; i <= 3; i++)
        {
            var c = int.Parse(ma.Groups[i].Value, CultureInfo.InvariantCulture).CompareTo(int.Parse(mb.Groups[i].Value, CultureInfo.InvariantCulture));
            if (c != 0)
            {
                return Math.Sign(c);
            }
        }
        string pa = ma.Groups[4].Value, pb = mb.Groups[4].Value;
        if (pa == pb)
        {
            return 0;
        }
        if (pa.Length == 0 || pb.Length == 0)
        {
            return pa.Length == 0 ? 1 : -1;
        }
        var fa = pa.Split('.');
        var fb = pb.Split('.');
        for (var i = 0; i < fa.Length && i < fb.Length; i++)
        {
            var na = int.TryParse(fa[i], NumberStyles.None, CultureInfo.InvariantCulture, out var x);
            var nb = int.TryParse(fb[i], NumberStyles.None, CultureInfo.InvariantCulture, out var y);
            int c = (na, nb) switch
            {
                (true, true) => x.CompareTo(y),
                (true, false) => -1,
                (false, true) => 1,
                _ => string.CompareOrdinal(fa[i], fb[i]),
            };
            if (c != 0)
            {
                return Math.Sign(c);
            }
        }
        return Math.Sign(fa.Length.CompareTo(fb.Length));
    }
}

/// <summary>The downloaded bytes do not match the signed manifest.</summary>
public sealed class UpdateIntegrityException(string message) : IOException(message);

public sealed partial class KbCloudClient
{
    public Task<ClientUpdates?> GetUpdatesAsync(CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, "updates", null, ApiJson.Default.ClientUpdates, true, ct);

    /// <summary>Administrators: sets the update source, the trusted public keys ("kbup1:…") and the daily check.</summary>
    public Task SetUpdateSettingsAsync(string source, IReadOnlyList<string> trustedKeys, bool autoCheck, CancellationToken ct = default) =>
        SendAsync<object>(HttpMethod.Put, "admin/updates/settings",
            JsonContent.Create(new UpdateSettingsRequest(source, trustedKeys, autoCheck), ApiJson.Default.UpdateSettingsRequest), null, true, ct);

    /// <summary>Administrators: hands the server a signed manifest file (kbcloud-update.json).</summary>
    public Task ImportUpdateManifestAsync(string manifestJson, CancellationToken ct = default) =>
        SendAsync<object>(HttpMethod.Post, "admin/updates/manifest", Json(manifestJson), null, true, ct);

    /// <summary>
    /// Downloads a package kept by the server into <paramref name="directory"/> and returns its path,
    /// only if its size and SHA-256 match the signed manifest; otherwise nothing is left behind and
    /// <see cref="UpdateIntegrityException"/> is thrown.
    /// </summary>
    public async Task<string> DownloadUpdateAsync(UpdateArtifact artifact, string directory,
        IProgress<TransferProgress>? progress = null, CancellationToken ct = default)
    {
        ArgumentNullException.ThrowIfNull(artifact);
        if (artifact.Name.Length == 0 || artifact.Name != Path.GetFileName(artifact.Name) || artifact.Name.StartsWith('.'))
        {
            throw new UpdateIntegrityException("invalid package name");
        }
        Directory.CreateDirectory(directory);
        var final = Path.Combine(directory, artifact.Name);
        var part = final + ".kbpart";
        using var res = await SendRawAsync(() => new HttpRequestMessage(HttpMethod.Get, Url("updates/files/" + Uri.EscapeDataString(artifact.Name))),
            HttpCompletionOption.ResponseHeadersRead, TimeSpan.FromSeconds(60), ct).ConfigureAwait(false);
        await EnsureSuccess(res, ct).ConfigureAwait(false);
        try
        {
            using var sha = IncrementalHash.CreateHash(HashAlgorithmName.SHA256);
            long done = 0;
            await using (var file = new FileStream(part, FileMode.Create, FileAccess.Write, FileShare.None, IoBuffer, FileOptions.Asynchronous))
            await using (var body = await res.Content.ReadAsStreamAsync(ct).ConfigureAwait(false))
            {
                var buf = new byte[IoBuffer];
                int n;
                while ((n = await body.ReadAsync(buf, ct).ConfigureAwait(false)) > 0)
                {
                    done += n;
                    if (done > artifact.Size)
                    {
                        throw new UpdateIntegrityException("the package is larger than announced");
                    }
                    sha.AppendData(buf, 0, n);
                    await file.WriteAsync(buf.AsMemory(0, n), ct).ConfigureAwait(false);
                    progress?.Report(new TransferProgress("receiving", done, artifact.Size));
                }
                await file.FlushAsync(ct).ConfigureAwait(false);
            }
            var hex = Convert.ToHexStringLower(sha.GetHashAndReset());
            if (done != artifact.Size || !string.Equals(hex, artifact.Sha256, StringComparison.Ordinal))
            {
                throw new UpdateIntegrityException("the package does not match the signed manifest");
            }
            File.Move(part, final, overwrite: true);
            return final;
        }
        catch
        {
            try { File.Delete(part); } catch (IOException) { } catch (UnauthorizedAccessException) { }
            throw;
        }
    }
}
