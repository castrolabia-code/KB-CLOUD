using System.Net;
using KbCloud.Client;
using Xunit;

namespace KbCloud.Client.Tests;

public class IntegrationTests(ServerFixture server) : IClassFixture<ServerFixture>
{
    private async Task<(KbCloudClient Client, InMemoryTokenStore Store)> Pinned()
    {
        var probe = await KbCloudClient.ProbeAsync(server.BaseUri, TestContext.Current.CancellationToken);
        var store = new InMemoryTokenStore();
        return (new KbCloudClient(new ServerEndpoint(probe.BaseUri, probe.ObservedSpkiSha256, probe.Info.ServerId), store), store);
    }

    [Fact]
    public async Task Probe_reports_the_same_fingerprint_as_the_cli()
    {
        server.RequireServer();
        var probe = await KbCloudClient.ProbeAsync(server.BaseUri, TestContext.Current.CancellationToken);
        Assert.Equal(server.CliFingerprint, Fingerprint.Format(probe.ObservedSpkiSha256));
        Assert.Equal("IT", probe.Info.ServerName);
    }

    [Fact]
    public async Task Wrong_pin_is_rejected_before_any_request()
    {
        server.RequireServer();
        var probe = await KbCloudClient.ProbeAsync(server.BaseUri, TestContext.Current.CancellationToken);
        using var c = new KbCloudClient(new ServerEndpoint(server.BaseUri, new string('0', 64), probe.Info.ServerId), new InMemoryTokenStore());
        var e = await Assert.ThrowsAsync<ApiException>(() => c.LoginAsync(ServerFixture.AdminUser, ServerFixture.AdminPassword, "it", ct: TestContext.Current.CancellationToken));
        Assert.Equal("service_unavailable", e.Code);
        Assert.Equal("server identity changed", e.Message);
    }

    [Fact]
    public async Task Login_admin_calls_refresh_and_logout()
    {
        server.RequireServer();
        var ct = TestContext.Current.CancellationToken;
        var (c, store) = await Pinned();
        using (c)
        {
            var bad = await Assert.ThrowsAsync<ApiException>(() => c.LoginAsync(ServerFixture.AdminUser, "no no no no no", "it", ct: ct));
            Assert.Equal(HttpStatusCode.Unauthorized, bad.Status);
            Assert.Equal("auth.invalid_credentials", bad.Code);

            var me = await c.LoginAsync(ServerFixture.AdminUser, ServerFixture.AdminPassword, "Windows admin (test)", ct: ct);
            Assert.True(me.IsAdmin);
            Assert.NotNull(store.Load(c.Endpoint.ServerId));

            var m = await c.GetMetricsAsync(ct);
            Assert.NotNull(m);
            Assert.True(m.ServerUptimeS >= 0);
            var access = await c.GetLanAccessAsync(true, ct);
            Assert.NotNull(access);
            Assert.True(access.Port > 0);
            Assert.All(access.Addresses, a => Assert.StartsWith("https://" + a.Address + ":", a.Url, StringComparison.Ordinal));
            Assert.Empty(await c.GetAreasAsync(ct));
            await c.CheckAreasAsync(ct);
            Assert.Contains(await c.GetUsersAsync(ct), u => u.Username == ServerFixture.AdminUser);
            var sessions = await c.GetAllSessionsAsync(ct);
            Assert.Contains(sessions, s => s.Current && s.DeviceKind == "windows");
            Assert.Contains(await c.GetActivityAsync(10, ct: ct), a => a.Action == "auth.login");

            // A new client resumes from the stored refresh token (rotation).
            var oldRefresh = store.Load(c.Endpoint.ServerId);
            using var resumed = new KbCloudClient(c.Endpoint, store);
            Assert.True(await resumed.ResumeAsync(ct));
            Assert.NotEqual(oldRefresh, store.Load(c.Endpoint.ServerId));
            Assert.Equal(ServerFixture.AdminUser, resumed.CurrentUser?.Username);

            await resumed.LogoutAsync(ct);
            Assert.Null(store.Load(c.Endpoint.ServerId));
        }
    }
}
