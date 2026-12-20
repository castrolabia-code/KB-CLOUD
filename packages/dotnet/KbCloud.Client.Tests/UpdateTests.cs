using System.Diagnostics;
using KbCloud.Client;
using Xunit;

namespace KbCloud.Client.Tests;

public sealed class UpdateTests(ServerFixture server) : IClassFixture<ServerFixture>, IDisposable
{
    private readonly string _dir = Directory.CreateTempSubdirectory("kbcloud-rel-").FullName;

    public void Dispose()
    {
        try { Directory.Delete(_dir, recursive: true); } catch (IOException) { } catch (UnauthorizedAccessException) { }
    }

    [Theory]
    [InlineData("0.3.0", "0.3.0", 0)]
    [InlineData("0.4.0", "0.3.9", 1)]
    [InlineData("0.3.0-dev", "0.3.0", -1)]
    [InlineData("0.3.10", "0.3.9", 1)]
    [InlineData("0.3.0-rc.2", "0.3.0-rc.10", -1)]
    [InlineData("0.3.0-alpha", "0.3.0-beta", -1)]
    [InlineData("1.0.0-rc.1", "1.0.0-rc", 1)]
    [InlineData("garbage", "0.0.1", -1)]
    public void Versions_compare_like_the_server(string a, string b, int want)
    {
        Assert.Equal(want, AppVersion.Compare(a, b));
        Assert.Equal(-want, AppVersion.Compare(b, a));
    }

    [Fact]
    public void Advice_offers_only_newer_verified_packages_of_this_app()
    {
        var win = new UpdateArtifact(AppVersion.WindowsInstaller, "KB-Setup.exe", 10, new string('a', 64), true);
        var apk = new UpdateArtifact(AppVersion.AndroidApk, "KB.apk", 10, new string('b', 64), false);
        var latest = new LatestRelease("0.4.0", DateTimeOffset.UtcNow, "notas", "0.3.0", [win, apk]);
        var u = new ClientUpdates("0.4.0", "0.3.0", latest);

        var a = UpdateAdvice.For(u, AppVersion.WindowsInstaller, "0.3.0");
        Assert.Same(win, a.Offer);
        Assert.False(a.MustUpdate);
        Assert.True(a.HasNews);

        var b = UpdateAdvice.For(u, AppVersion.AndroidApk, "0.3.0");
        Assert.Null(b.Offer);
        Assert.Same(latest, b.Newer); // known, not on the server yet

        Assert.False(UpdateAdvice.For(u, AppVersion.WindowsInstaller, "0.4.0").HasNews);
        Assert.True(UpdateAdvice.For(u with { Latest = null }, AppVersion.WindowsInstaller, "0.2.9").MustUpdate);
        Assert.False(UpdateAdvice.For(u with { Latest = null }, AppVersion.WindowsInstaller, "0.3.0").HasNews);
    }

    [Fact]
    public async Task Apps_see_a_release_signed_with_a_trusted_key()
    {
        server.RequireServer();
        var ct = TestContext.Current.CancellationToken;
        var probe = await KbCloudClient.ProbeAsync(server.BaseUri, ct);
        Assert.False(string.IsNullOrEmpty(probe.Info.MinClientVersion));
        using var c = new KbCloudClient(new ServerEndpoint(probe.BaseUri, probe.ObservedSpkiSha256, probe.Info.ServerId), new InMemoryTokenStore());
        await c.LoginAsync(ServerFixture.AdminUser, ServerFixture.AdminPassword, "it-updates", ct: ct);

        var before = await c.GetUpdatesAsync(ct);
        Assert.NotNull(before);
        Assert.Null(before.Latest);

        // Sign a release with the real tool, as the maintainer would.
        var bin = Environment.GetEnvironmentVariable("KBCLOUD_SERVER_BIN")!;
        var pub = (await Run(bin, $"release keygen --out \"{Path.Combine(_dir, "priv.key")}\"", ct)).Trim().Split('\n')[^1].Trim();
        var pkg = Path.Combine(_dir, "KB-CLOUD-VALHALLA-99.0.0-Setup-x64.exe");
        await File.WriteAllTextAsync(pkg, "instalador", ct);
        var manifest = Path.Combine(_dir, "kbcloud-update.json");
        await Run(bin, $"release sign --key \"{Path.Combine(_dir, "priv.key")}\" --version 99.0.0 --out \"{manifest}\" \"{pkg}\"", ct);

        // Not trusted yet.
        var err = await Assert.ThrowsAsync<ApiException>(() => c.ImportUpdateManifestAsync(File.ReadAllText(manifest), ct));
        Assert.Equal("update.no_keys", err.Code);
        await c.SetUpdateSettingsAsync("", [pub], false, ct);
        await c.ImportUpdateManifestAsync(File.ReadAllText(manifest), ct);

        var u = await c.GetUpdatesAsync(ct);
        Assert.NotNull(u?.Latest);
        Assert.Equal("99.0.0", u.Latest.Version);
        var advice = UpdateAdvice.For(u, AppVersion.WindowsInstaller, "0.3.0");
        Assert.Null(advice.Offer); // the server has not downloaded it
        Assert.NotNull(advice.Newer);
        var art = Assert.Single(u.Latest.Artifacts);
        var nf = await Assert.ThrowsAsync<ApiException>(() => c.DownloadUpdateAsync(art, _dir, ct: ct));
        Assert.Equal("update.not_available", nf.Code);

        await c.SetUpdateSettingsAsync("", [], false, ct);
        Assert.Null((await c.GetUpdatesAsync(ct))?.Latest);
    }

    private static async Task<string> Run(string bin, string args, CancellationToken ct)
    {
        using var p = Process.Start(new ProcessStartInfo(bin, args) { RedirectStandardOutput = true, RedirectStandardError = true, UseShellExecute = false })!;
        var o = await p.StandardOutput.ReadToEndAsync(ct);
        var e = await p.StandardError.ReadToEndAsync(ct);
        await p.WaitForExitAsync(ct);
        Assert.True(p.ExitCode == 0, e);
        return o;
    }
}
