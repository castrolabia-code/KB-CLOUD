using KbCloud.Client;
using Xunit;

namespace KbCloud.Client.Tests;

/// <summary>Runs the wizard's command-line driver against the real binary.</summary>
public class ServerCliTests
{
    private static ServerCli Cli()
    {
        var bin = Environment.GetEnvironmentVariable("KBCLOUD_SERVER_BIN");
        if (string.IsNullOrEmpty(bin) || !File.Exists(bin))
        {
            Assert.Skip("KBCLOUD_SERVER_BIN not set");
        }
        return new ServerCli(bin);
    }

    [Fact]
    public async Task Diagnose_init_and_fingerprint()
    {
        var cli = Cli();
        var ct = TestContext.Current.CancellationToken;
        var dir = Path.Combine(Directory.CreateTempSubdirectory("kbcloud-cli-").FullName, "data");
        try
        {
            var diag = await cli.DiagnoseAsync(dir, 18555, ct);
            Assert.Contains(diag, d => d.Id == "network.port");
            Assert.Contains(diag, d => d.Id == "datadir.writable");
            var catalog = Catalog.Load("es");
            Assert.All(diag, d => Assert.True(catalog.Contains("setup.checks." + d.Id), "no wizard title for " + d.Id));
            Assert.All(diag, d => Assert.True(catalog.Contains("diag." + d.Status), "no label for status " + d.Status));

            var weak = await cli.InitAsync(dir, "Setup test", 18555, "es", "eco", "castro", "123", ct);
            Assert.False(weak.Ok);

            var ok = await cli.InitAsync(dir, "Setup test", 18555, "es", "eco", "castro", "el perro come manzanas", ct);
            Assert.True(ok.Ok, ok.Error);
            Assert.DoesNotContain("manzanas", ok.Output + ok.Error, StringComparison.Ordinal);

            var again = await cli.InitAsync(dir, "Setup test", 18555, "es", "eco", "castro", "el perro come manzanas", ct);
            Assert.False(again.Ok); // never overwrites an existing installation

            var diag2 = await cli.DiagnoseAsync(dir, 18555, ct);
            Assert.Contains(diag2, d => d.Id == "datadir.initialized");

            var fp = await cli.FingerprintAsync(dir, ct);
            Assert.NotNull(fp);
            Assert.Matches("^([0-9A-F]{4}:){15}[0-9A-F]{4}$", fp);

            var storage = Directory.CreateTempSubdirectory("kbcloud-area-").FullName;
            var add = await cli.StorageAddAsync(dir, "Nube", storage, "folder", ct);
            if (OperatingSystem.IsWindows())
            {
                // Without the service installed, NT SERVICE\KBCloudServer does not exist yet: the grant must
                // fail with guidance (the wizard installs the service before adding storage).
                Assert.False(add.Ok);
                Assert.Contains("service install", add.Error, StringComparison.Ordinal);
                Assert.False(File.Exists(Path.Combine(storage, ".kbcloud-area.json")), "nothing is written when the grant fails");
            }
            else
            {
                Assert.True(add.Ok, add.Error);
                Assert.True(File.Exists(Path.Combine(storage, ".kbcloud-area.json")));
            }
            Directory.Delete(storage, recursive: true);
        }
        finally
        {
            try
            {
                Directory.Delete(Path.GetDirectoryName(dir)!, recursive: true);
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                // best effort
            }
        }
    }
}
