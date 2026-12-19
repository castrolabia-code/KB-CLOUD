using System.Runtime.Versioning;
using System.Security.Cryptography;
using KbCloud.Client;
using KbCloud.Client.Drive;
using KbCloud.Client.Tests;
using Xunit;

namespace KbCloud.CloudFiles.Tests;

/// <summary>
/// The whole drive on real Windows against a real server: listing on open, download on read, upload of
/// new and edited files, rename and delete done on the server (delete into its trash), server changes
/// arriving, and freeing space. Skipped where Windows has no Cloud Files filter.
/// </summary>
public sealed class CloudDriveTests(ServerFixture server) : IClassFixture<ServerFixture>, IDisposable
{
    private readonly string _disk = Directory.CreateTempSubdirectory("kbcloud-drive-area-").FullName;
    private readonly string _root = Directory.CreateTempSubdirectory("kbcloud-drive-").FullName;

    public void Dispose()
    {
        foreach (var d in new[] { _disk, _root })
        {
            try
            {
                Directory.Delete(d, recursive: true);
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                // Best effort: an unregistered drive folder may hold files Windows refuses to delete.
            }
        }
    }

    private static async Task Eventually(Func<Task<bool>> check, string what)
    {
        for (var i = 0; i < 50; i++)
        {
            if (await check())
            {
                return;
            }
            await Task.Delay(200);
        }
        Assert.Fail("timed out waiting for: " + what);
    }

    [Fact]
    public async Task Drive_works_end_to_end()
    {
        server.RequireServer();
        if (!OperatingSystem.IsWindowsVersionAtLeast(10, 0, 16299))
        {
            Assert.Skip("the virtual drive needs Windows 10 1709 or later");
            return;
        }
        await RunAsync();
    }

    [SupportedOSPlatform("windows10.0.16299")]
    private async Task RunAsync()
    {
        var support = DriveSupport.Check();
        if (!support.Supported)
        {
            Assert.Skip("Cloud Files is not available on this Windows: " + support.Reason);
        }
        var ct = TestContext.Current.CancellationToken;
        var probe = await KbCloudClient.ProbeAsync(server.BaseUri, ct);
        using var c = new KbCloudClient(new ServerEndpoint(probe.BaseUri, probe.ObservedSpkiSha256, probe.Info.ServerId), new InMemoryTokenStore());
        await c.LoginAsync(ServerFixture.AdminUser, ServerFixture.AdminPassword, "it-drive", ct: ct);
        var area = await c.CreateAreaAsync("Disco", _disk, ct: ct);

        var big = RandomNumberGenerator.GetBytes(3 * 1024 * 1024 + 123); // several 1 MiB transfers plus a short tail
        Directory.CreateDirectory(Path.Combine(_disk, "docs", "sub"));
        await File.WriteAllBytesAsync(Path.Combine(_disk, "docs", "a.bin"), big, ct);
        await File.WriteAllTextAsync(Path.Combine(_disk, "docs", "sub", "b.txt"), "bee", ct);
        await File.WriteAllTextAsync(Path.Combine(_disk, "top.txt"), "version 1", ct);

        var localName = new DriveMap(await c.GetFileRootsAsync(ct)).Roots.Single(r => r.Root.AreaId == area.Id).LocalName;
        var log = TestContext.Current.TestOutputHelper;
        var drive = await CloudDrive.StartAsync(c, _root, probe.Info.ServerId, "KB-CLOUD test", "conflicto",
            m => log?.WriteLine($"{DateTime.Now:HH:mm:ss.fff} {m}"), ct);
        try
        {
            // Opening folders lists them from the server; nothing is downloaded yet.
            var top = Path.Combine(_root, localName);
            Assert.Contains(top, Directory.GetDirectories(_root));
            // Like the Explorer, browse each folder before going into it: Windows lists a folder when it is
            // enumerated, not when a path below it is opened directly.
            Assert.Equal(["docs", "top.txt"], Directory.GetFileSystemEntries(top).Select(Path.GetFileName).Order());
            var docs = Path.Combine(top, "docs");
            Assert.Equal(["a.bin", "sub"], Directory.GetFileSystemEntries(docs).Select(Path.GetFileName).Order());
            var a = Path.Combine(docs, "a.bin");
            Assert.Equal(big.Length, new FileInfo(a).Length);
            var st = Native.State(a);
            Assert.True(st.IsPlaceholder && st.InSync && st.Partial, "a fresh placeholder holds no data");

            // Reading downloads exactly the server bytes.
            Assert.Equal(big, await File.ReadAllBytesAsync(a, ct));
            Assert.Equal(["b.txt"], Directory.GetFileSystemEntries(Path.Combine(docs, "sub")).Select(Path.GetFileName));
            Assert.Equal("bee", await File.ReadAllTextAsync(Path.Combine(docs, "sub", "b.txt"), ct));

            // A new local file is uploaded and becomes part of the drive.
            await File.WriteAllTextAsync(Path.Combine(docs, "nuevo.txt"), "hola", ct);
            await drive.RefreshAsync([docs], ct);
            Assert.Equal(4, (await c.StatAsync(area.Id, "docs/nuevo.txt", ct)).Size);
            Assert.True(Native.State(Path.Combine(docs, "nuevo.txt")).InSync);

            // An edited file is uploaded over the server version (which goes to the trash).
            await File.AppendAllTextAsync(a, "!", ct);
            await drive.RefreshAsync([docs], ct);
            Assert.Equal(big.Length + 1, (await c.StatAsync(area.Id, "docs/a.bin", ct)).Size);

            // Renaming and deleting are done on the server; deleting is recoverable from its trash.
            File.Move(Path.Combine(docs, "nuevo.txt"), Path.Combine(docs, "renombrado.txt"));
            Assert.NotNull(await c.TryStatAsync(area.Id, "docs/renombrado.txt", ct));
            Assert.Null(await c.TryStatAsync(area.Id, "docs/nuevo.txt", ct));
            File.Delete(Path.Combine(docs, "renombrado.txt"));
            Assert.Null(await c.TryStatAsync(area.Id, "docs/renombrado.txt", ct));
            Assert.Contains(await c.ListTrashAsync(area.Id, ct), t => t.Name == "renombrado.txt");

            // The top folders are the server's areas: they cannot be renamed from the drive.
            var refused = Record.Exception(() => Directory.Move(top, Path.Combine(_root, "otro")));
            Assert.True(refused is IOException or UnauthorizedAccessException, "renaming a top folder must be refused, got " + refused);
            Assert.True(Directory.Exists(top));

            // Changes made elsewhere arrive on refresh: new files appear, changed ones show the new version.
            await File.WriteAllTextAsync(Path.Combine(_disk, "docs", "remoto.txt"), "desde el servidor", ct);
            await File.WriteAllTextAsync(Path.Combine(_disk, "top.txt"), "version 2, longer", ct);
            File.SetLastWriteTimeUtc(Path.Combine(_disk, "top.txt"), DateTime.UtcNow.AddMinutes(1));
            await drive.RefreshAsync(null, ct);
            Assert.Equal("desde el servidor", await File.ReadAllTextAsync(Path.Combine(docs, "remoto.txt"), ct));
            Assert.Equal("version 2, longer", await File.ReadAllTextAsync(Path.Combine(top, "top.txt"), ct));

            // Deleted on the server: the untouched local placeholder goes away too.
            File.Delete(Path.Combine(_disk, "docs", "sub", "b.txt"));
            await drive.RefreshAsync(null, ct);
            Assert.False(File.Exists(Path.Combine(docs, "sub", "b.txt")));

            // Freeing space drops downloaded data but keeps the files listed.
            Assert.True(drive.FreeSpace() > 0);
            Assert.True(Native.State(a).Partial);
            Assert.Equal(big.Length + 1, new FileInfo(a).Length);
            await Eventually(async () => (await File.ReadAllBytesAsync(a, ct)).Length == big.Length + 1, "download after freeing space");
            Assert.Null(drive.Status.LastProblem);
        }
        finally
        {
            drive.Dispose();
            CloudDrive.Unregister(_root);
        }
    }
}
