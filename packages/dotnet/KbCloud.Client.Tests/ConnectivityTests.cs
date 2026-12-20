using System.Net.Http.Json;
using System.Security.Cryptography;
using System.Text;
using KbCloud.Client;
using Xunit;

namespace KbCloud.Client.Tests;

public class RouteTests
{
    private static readonly string[] Mixed = ["https://nube.example.com/", "https://100.70.0.1:8443/", "https://192.168.1.110:8443/"];

    [Theory]
    [InlineData("https://192.168.1.110:8443/", Route.Lan)]
    [InlineData("https://kb-server:8443/", Route.Lan)]
    [InlineData("https://kb-server.local:8443/", Route.Lan)]
    [InlineData("https://100.101.102.103:8443/", Route.Vpn)]
    [InlineData("https://100.63.0.1:8443/", Route.Public)]
    [InlineData("https://100.128.0.1:8443/", Route.Public)]
    [InlineData("https://181.45.10.20:8443/", Route.Public)]
    [InlineData("https://10.0.0.5:8443/", Route.Lan)]
    [InlineData("https://172.20.1.1:8443/", Route.Lan)]
    [InlineData("https://[2800:810::5]:8443/", Route.Public)]
    [InlineData("https://kb.tail1234.ts.net:8443/", Route.Vpn)]
    [InlineData("https://[fd7a:115c:a1e0::1]:8443/", Route.Vpn)]
    [InlineData("https://[fe80::1]:8443/", Route.Lan)]
    [InlineData("https://nube.example.com/", Route.Public)]
    public void Classifies_addresses(string url, Route expected) => Assert.Equal(expected, Routes.Classify(new Uri(url)));

    [Fact]
    public void Prefers_home_then_vpn_then_domain()
    {
        var ordered = Routes.Ordered(Mixed.Select(u => new Uri(u)));
        Assert.Equal(["https://192.168.1.110:8443/", "https://100.70.0.1:8443/", "https://nube.example.com/"], ordered.Select(u => u.ToString()));
        Assert.Equal(LinkMode.Offline, Routes.Mode(null));
        Assert.Equal(LinkMode.Wan, Routes.Mode(Route.Public));
    }

    [Fact]
    public void Parses_pairing_links_like_the_server_writes_them()
    {
        var fp = string.Concat(Enumerable.Repeat("0123456789abcdef", 4));
        var l = PairingLink.Parse($"kbcloud://add?fp={fp}&id=srv-1&n=KB-SERVER+casa&u=https%3A%2F%2F192.168.1.110%3A8443%2F&u=https%3A%2F%2F100.70.0.1%3A8443%2F&v=1")!;
        Assert.Equal("srv-1", l.ServerId);
        Assert.Equal("KB-SERVER casa", l.Name);
        Assert.Equal(fp, l.SpkiSha256);
        Assert.Equal(["https://192.168.1.110:8443/", "https://100.70.0.1:8443/"], l.Uris.Select(u => u.ToString()));
        Assert.Null(PairingLink.Parse("https://192.168.1.110:8443/"));
        Assert.Null(PairingLink.Parse($"kbcloud://add?v=2&id=x&fp={fp}&u=https%3A%2F%2Fa%2F"));
        Assert.Null(PairingLink.Parse("kbcloud://add?v=1&id=x&fp=short&u=https%3A%2F%2Fa%2F"));
        Assert.Null(PairingLink.Parse($"kbcloud://add?v=1&id=x&fp={fp}&u=http%3A%2F%2Fa%2F"));
    }

    [Fact]
    public void Verifies_a_proof_signed_like_the_server()
    {
        using var key = ECDsa.Create(ECCurve.NamedCurves.nistP256);
        var spki = key.ExportSubjectPublicKeyInfo();
        var pin = Convert.ToHexStringLower(SHA256.HashData(spki));
        var nonce = Proof.NewNonce();
        var sig = key.SignData(Encoding.UTF8.GetBytes($"KBCLOUD-PROOF-1\nsrv-1\n{nonce}"), HashAlgorithmName.SHA256, DSASignatureFormat.Rfc3279DerSequence);
        var p = new ServerProof("srv-1", Convert.ToBase64String(spki), Convert.ToBase64String(sig));
        Assert.True(Proof.Verify(p, pin, "srv-1", nonce));
        Assert.False(Proof.Verify(p, pin, "srv-1", Proof.NewNonce()));
        Assert.False(Proof.Verify(p with { ServerId = "srv-2" }, pin, "srv-2", nonce));
        Assert.False(Proof.Verify(p, new string('a', 64), "srv-1", nonce));
        Assert.False(Proof.Verify(p with { Signature = "AAAA" }, pin, "srv-1", nonce));
    }
}

public class ConnectivityIntegrationTests(ServerFixture server) : IClassFixture<ServerFixture>
{
    [Fact]
    public async Task Server_proof_verifies_with_the_pinned_key()
    {
        server.RequireServer();
        var ct = TestContext.Current.CancellationToken;
        var probe = await KbCloudClient.ProbeAsync(server.BaseUri, ct);
        using var http = new HttpClient(KbCloudClient.CreatePinnedHandler(probe.ObservedSpkiSha256));
        var nonce = Proof.NewNonce();
        var p = await http.GetFromJsonAsync(new Uri(probe.BaseUri, "api/v1/server/proof?nonce=" + nonce), ApiJson.Default.ServerProof, ct);
        Assert.True(Proof.Verify(p!, probe.ObservedSpkiSha256, probe.Info.ServerId, nonce));
        Assert.False(Proof.Verify(p!, probe.ObservedSpkiSha256, probe.Info.ServerId, Proof.NewNonce()));
    }

    [Fact]
    public async Task Switches_to_another_address_of_the_same_server()
    {
        server.RequireServer();
        var ct = TestContext.Current.CancellationToken;
        var probe = await KbCloudClient.ProbeAsync(server.BaseUri, ct);
        // A closed port stands in for the home address when the laptop is elsewhere.
        int closed;
        using (var l = new System.Net.Sockets.TcpListener(System.Net.IPAddress.Loopback, 0))
        {
            l.Start();
            closed = ((System.Net.IPEndPoint)l.LocalEndpoint).Port;
        }
        var unreachable = new Uri($"https://127.0.0.1:{closed}/");
        using var c = new KbCloudClient(new ServerEndpoint(unreachable, probe.ObservedSpkiSha256, probe.Info.ServerId, [probe.BaseUri]), new InMemoryTokenStore());
        Uri? changed = null;
        c.BaseChanged += (_, u) => changed = u;
        // An ordinary request fails over by itself…
        await c.LoginAsync(ServerFixture.AdminUser, ServerFixture.AdminPassword, "it", ct: ct);
        Assert.Equal(probe.BaseUri, c.BaseUri);
        Assert.Equal(probe.BaseUri, changed);
        // …and the explicit check picks the address that answers.
        Assert.Equal(probe.BaseUri, await c.SelectBestAsync(TimeSpan.FromSeconds(3), ct));

        using var other = new KbCloudClient(new ServerEndpoint(unreachable, probe.ObservedSpkiSha256, probe.Info.ServerId), new InMemoryTokenStore());
        Assert.Null(await other.SelectBestAsync(TimeSpan.FromSeconds(3), ct));
    }
}
