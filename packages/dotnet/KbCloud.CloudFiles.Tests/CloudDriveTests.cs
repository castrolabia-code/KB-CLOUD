using System.Diagnostics;
using System.Runtime.Versioning;
using System.Text;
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
    private readonly string _scratch = Directory.CreateTempSubdirectory("kbcloud-drive-scratch-").FullName;

    public void Dispose()
    {
        foreach (var d in new[] { _disk, _root, _scratch })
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
            // Every file operation below goes through cmd.exe, a separate process like the Explorer:
            // Windows does not send on-demand requests for the provider process's own accesses.
            var top = Path.Combine(_root, localName);
            Assert.Equal([localName], Shell.List(_root));
            // Browse each folder before going into it, as the Explorer does: Windows lists a folder when it is
            // enumerated, not when a path below it is opened directly.
            Assert.Equal(["docs", "top.txt"], Shell.List(top).Order());
            var docs = Path.Combine(top, "docs");
            Assert.Equal(["a.bin", "sub"], Shell.List(docs).Order());
            var a = Path.Combine(docs, "a.bin");
            Assert.Equal(big.Length, new FileInfo(a).Length);
            var st = Native.State(a);
            Assert.True(st.IsPlaceholder && st.InSync && st.Partial, "a fresh placeholder holds no data");

            // Reading downloads exactly the server bytes.
            Assert.Equal(big, Shell.Read(a, _scratch));
            Assert.Equal(["b.txt"], Shell.List(Path.Combine(docs, "sub")));
            Assert.Equal("bee", Encoding.UTF8.GetString(Shell.Read(Path.Combine(docs, "sub", "b.txt"), _scratch)));

            // A new local file is uploaded and becomes part of the drive.
            Shell.Write(Path.Combine(docs, "nuevo.txt"), "hola", _scratch);
            await drive.RefreshAsync([docs], ct);
            Assert.Equal(4, (await c.StatAsync(area.Id, "docs/nuevo.txt", ct)).Size);
            Assert.True(Native.State(Path.Combine(docs, "nuevo.txt")).InSync);

            // An edited file is uploaded over the server version (which goes to the trash).
            Shell.Append(a, "!", _scratch);
            await drive.RefreshAsync([docs], ct);
            Assert.Equal(big.Length + 1, (await c.StatAsync(area.Id, "docs/a.bin", ct)).Size);

            // Renaming and deleting are done on the server; deleting is recoverable from its trash.
            Assert.Equal(0, Shell.Run($"ren \"{Path.Combine(docs, "nuevo.txt")}\" renombrado.txt"));
            Assert.NotNull(await c.TryStatAsync(area.Id, "docs/renombrado.txt", ct));
            Assert.Null(await c.TryStatAsync(area.Id, "docs/nuevo.txt", ct));
            Assert.Equal(0, Shell.Run($"del /q \"{Path.Combine(docs, "renombrado.txt")}\""));
            Assert.Null(await c.TryStatAsync(area.Id, "docs/renombrado.txt", ct));
            Assert.Contains(await c.ListTrashAsync(area.Id, ct), t => t.Name == "renombrado.txt");

            // The top folders are the server's areas: they cannot be renamed from the drive.
            Shell.Run($"ren \"{top}\" otro");
            Assert.True(Directory.Exists(top), "renaming a top folder must be refused");

            // Changes made elsewhere arrive on refresh: new files appear, changed ones show the new version.
            await File.WriteAllTextAsync(Path.Combine(_disk, "docs", "remoto.txt"), "desde el servidor", ct);
            await File.WriteAllTextAsync(Path.Combine(_disk, "top.txt"), "version 2, longer", ct);
            File.SetLastWriteTimeUtc(Path.Combine(_disk, "top.txt"), DateTime.UtcNow.AddMinutes(1));
            await drive.RefreshAsync(null, ct);
            Assert.Equal("desde el servidor", Encoding.UTF8.GetString(Shell.Read(Path.Combine(docs, "remoto.txt"), _scratch)));
            Assert.Equal("version 2, longer", Encoding.UTF8.GetString(Shell.Read(Path.Combine(top, "top.txt"), _scratch)));

            // Deleted on the server: the untouched local placeholder goes away too.
            File.Delete(Path.Combine(_disk, "docs", "sub", "b.txt"));
            await drive.RefreshAsync(null, ct);
            Assert.False(File.Exists(Path.Combine(docs, "sub", "b.txt")));

            // Freeing space drops downloaded data but keeps the files listed.
            Assert.True(drive.FreeSpace() > 0);
            Assert.True(Native.State(a).Partial);
            Assert.Equal(big.Length + 1, new FileInfo(a).Length);
            Assert.Equal(big.Length + 1, Shell.Read(a, _scratch).Length);
            Assert.Null(drive.Status.LastProblem);
        }
        finally
        {
            drive.Dispose();
            CloudDrive.Unregister(_root);
        }
    }
}

/// <summary>File operations done by cmd.exe, another process, as the Explorer or any program would.</summary>
internal static class Shell
{
    public static int Run(string command) => Run(command, out _);

    public static int Run(string command, out string output)
    {
        var psi = new ProcessStartInfo("cmd.exe", "/d /c " + command)
        {
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            UseShellExecute = false,
            CreateNoWindow = true,
            StandardOutputEncoding = Encoding.UTF8,
        };
        using var p = Process.Start(psi)!;
        output = p.StandardOutput.ReadToEnd();
        p.StandardError.ReadToEnd();
        if (!p.WaitForExit(120_000))
        {
            p.Kill();
            throw new TimeoutException(command);
        }
        return p.ExitCode;
    }

    public static List<string> List(string dir)
    {
        Run($"chcp 65001 >nul & dir /b /a \"{dir}\"", out var o);
        return o.Split(['\r', '\n'], StringSplitOptions.RemoveEmptyEntries).ToList();
    }

    public static byte[] Read(string path, string scratch)
    {
        var copy = Path.Combine(scratch, Guid.NewGuid().ToString("N"));
        Assert.Equal(0, Run($"copy /b /y \"{path}\" \"{copy}\" >nul"));
        return File.ReadAllBytes(copy);
    }

    public static void Write(string path, string text, string scratch)
    {
        var src = Path.Combine(scratch, Guid.NewGuid().ToString("N"));
        File.WriteAllText(src, text);
        Assert.Equal(0, Run($"copy /b /y \"{src}\" \"{path}\" >nul"));
    }

    public static void Append(string path, string text, string scratch)
    {
        var src = Path.Combine(scratch, Guid.NewGuid().ToString("N"));
        File.WriteAllText(src, text);
        Assert.Equal(0, Run($"copy /b /y \"{path}\"+\"{src}\" \"{path}\" >nul"));
    }
}
