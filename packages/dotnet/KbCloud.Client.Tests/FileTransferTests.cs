using System.Diagnostics;
using System.Security.Cryptography;
using KbCloud.Client;
using Xunit;

namespace KbCloud.Client.Tests;

public sealed class FileTransferTests(ServerFixture server) : IClassFixture<ServerFixture>, IDisposable
{
    private readonly string _disk = Directory.CreateTempSubdirectory("kbcloud-area-").FullName;
    private readonly string _local = Directory.CreateTempSubdirectory("kbcloud-local-").FullName;

    public void Dispose()
    {
        foreach (var d in new[] { _disk, _local })
        {
            try
            {
                Directory.Delete(d, recursive: true);
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                // Best effort.
            }
        }
    }

    private async Task<(KbCloudClient Client, string Area)> Admin(CancellationToken ct)
    {
        var probe = await KbCloudClient.ProbeAsync(server.BaseUri, ct);
        var c = new KbCloudClient(new ServerEndpoint(probe.BaseUri, probe.ObservedSpkiSha256, probe.Info.ServerId), new InMemoryTokenStore());
        await c.LoginAsync(ServerFixture.AdminUser, ServerFixture.AdminPassword, "it-files", ct: ct);
        var area = await c.CreateAreaAsync("Disco " + Path.GetFileName(_disk), _disk, ct: ct);
        return (c, area.Id);
    }

    private string LocalFile(string name, int size)
    {
        var p = Path.Combine(_local, name);
        File.WriteAllBytes(p, RandomNumberGenerator.GetBytes(size));
        return p;
    }

    [Fact]
    public async Task Range_reads_return_exact_bytes_and_refuse_a_changed_file()
    {
        server.RequireServer();
        var ct = TestContext.Current.CancellationToken;
        var (c, area) = await Admin(ct);
        using (c)
        {
            var data = RandomNumberGenerator.GetBytes(300_000);
            await File.WriteAllBytesAsync(Path.Combine(_disk, "v.bin"), data, ct);
            var st = await c.StatAsync(area, "v.bin", ct);
            using var got = new MemoryStream();
            await c.ReadRangeAsync(area, "v.bin", 4096, 200_000, st.Modified, async (m, t) => await got.WriteAsync(m, t), ct);
            Assert.Equal(data.AsSpan(4096, 200_000).ToArray(), got.ToArray());

            // A new version on the server: the old one can no longer be read piecemeal.
            await File.WriteAllBytesAsync(Path.Combine(_disk, "v.bin"), RandomNumberGenerator.GetBytes(300_000), ct);
            File.SetLastWriteTimeUtc(Path.Combine(_disk, "v.bin"), st.Modified.UtcDateTime.AddMinutes(5));
            await Assert.ThrowsAsync<RemoteFileChangedException>(() =>
                c.ReadRangeAsync(area, "v.bin", 0, 4096, st.Modified, (_, _) => ValueTask.CompletedTask, ct));
        }
    }

    [Fact]
    public async Task Explorer_operations_round_trip()
    {
        server.RequireServer();
        var ct = TestContext.Current.CancellationToken;
        var (c, area) = await Admin(ct);
        using (c)
        {
            Assert.Contains(await c.GetFileRootsAsync(ct), r => r.AreaId == area && r.CanWrite);
            await c.MkdirAsync(area, "", "Fotos", ct: ct);
            var e = await Assert.ThrowsAsync<ApiException>(() => c.MkdirAsync(area, "", "Fotos", ct: ct));
            Assert.Equal("file.exists", e.Code);
            Assert.Equal("Fotos (2)", (await c.MkdirAsync(area, "", "Fotos", ConflictPolicy.Rename, ct)).Name);
            await File.WriteAllTextAsync(Path.Combine(_disk, "Fotos", "a.txt"), "hola", ct);
            Assert.Equal("b.txt", (await c.RenameAsync(area, "Fotos/a.txt", "b.txt", ct: ct)).Name);
            Assert.Equal("Fotos (2)/b.txt", (await c.CopyAsync(area, "Fotos/b.txt", area, "Fotos (2)", ct: ct)).Entry.Path);
            var listing = await c.ListAsync(area, "Fotos (2)", ct: ct);
            Assert.Single(listing.Entries);
            Assert.True(listing.CanWrite);
            var t = await c.TrashAsync(area, "Fotos/b.txt", ct);
            Assert.Contains(await c.ListTrashAsync(area, ct), x => x.Id == t.Id);
            Assert.Null(await c.TryStatAsync(area, "Fotos/b.txt", ct));
            Assert.Equal("Fotos/b.txt", (await c.RestoreAsync(t.Id, ct: ct)).Path);
            Assert.True((await c.GetMyUsageAsync(ct)).UsedBytes >= 0);
        }
    }

    [Fact]
    public async Task Upload_resumes_verifies_and_resolves_conflicts()
    {
        server.RequireServer();
        var ct = TestContext.Current.CancellationToken;
        var (c, area) = await Admin(ct);
        using (c)
        {
            var src = LocalFile("video.bin", 20 << 20);
            // Interrupt the first attempt part-way (slow it down so it can be cut).
            c.UploadLimit.BytesPerSecond = 8L << 20;
            using (var cut = CancellationTokenSource.CreateLinkedTokenSource(ct))
            {
                // Synchronous: Progress<T> posts to the thread pool, so a late report
                // could reach the token source after it is disposed.
                var p = new SyncProgress(x =>
                {
                    if (x.Phase == "sending" && x.Done >= 9L << 20)
                    {
                        cut.Cancel();
                    }
                });
                await Assert.ThrowsAnyAsync<OperationCanceledException>(() => c.UploadFileAsync(src, area, "", progress: p, ct: cut.Token));
            }
            var open = Assert.Single(await c.ListUploadsAsync(ct));
            Assert.True(open.Received >= 8L << 20, $"received {open.Received}");

            // Second attempt continues from the confirmed offset, unthrottled.
            c.UploadLimit.BytesPerSecond = 0;
            long firstSend = -1;
            var progress = new SyncProgress(x =>
            {
                if (x.Phase == "sending" && firstSend < 0)
                {
                    firstSend = x.Done;
                }
            });
            var r = await c.UploadFileAsync(src, area, "", progress: progress, ct: ct);
            Assert.Equal(open.Received, firstSend);
            Assert.Equal("video.bin", r.Entry.Name);
            Assert.Equal(Convert.ToHexStringLower(SHA256.HashData(await File.ReadAllBytesAsync(src, ct))), r.Sha256);
            Assert.Equal(await File.ReadAllBytesAsync(src, ct), await File.ReadAllBytesAsync(Path.Combine(_disk, "video.bin"), ct));
            Assert.Empty(await c.ListUploadsAsync(ct));

            // Same name again: refused, session kept, then "keep both" without resending.
            var e = await Assert.ThrowsAsync<ApiException>(() => c.UploadFileAsync(src, area, "", ct: ct));
            Assert.Equal("file.exists", e.Code);
            var kept = Assert.Single(await c.ListUploadsAsync(ct));
            Assert.Equal(kept.Size, kept.Received);
            Assert.Equal("video (2).bin", (await c.UploadFileAsync(src, area, "", policy: ConflictPolicy.Rename, ct: ct)).Entry.Name);

            // Replace sends the old file to the trash.
            var small = LocalFile("video.bin", 1000);
            await c.UploadFileAsync(small, area, "", policy: ConflictPolicy.Replace, ct: ct);
            Assert.Equal(1000, new FileInfo(Path.Combine(_disk, "video.bin")).Length);
            Assert.Contains(await c.ListTrashAsync(area, ct), x => x.OriginalPath == "video.bin");

            // Cancel deletes the partial data.
            var other = LocalFile("otro.bin", 3 << 20);
            c.UploadLimit.BytesPerSecond = 1L << 20;
            using (var cut = new CancellationTokenSource(TimeSpan.FromMilliseconds(1500)))
            {
                await Assert.ThrowsAnyAsync<OperationCanceledException>(() => c.UploadFileAsync(other, area, "", ct: cut.Token));
            }
            c.UploadLimit.BytesPerSecond = 0;
            var s = Assert.Single(await c.ListUploadsAsync(ct));
            await c.AbortUploadAsync(s.Id, ct);
            Assert.Empty(await c.ListUploadsAsync(ct));
            Assert.Empty(Directory.GetFiles(Path.Combine(_disk, ".kbcloud-uploads")));
        }
    }

    [Fact]
    public async Task Download_resumes_respects_limit_and_never_overwrites()
    {
        server.RequireServer();
        var ct = TestContext.Current.CancellationToken;
        var (c, area) = await Admin(ct);
        using (c)
        {
            var data = RandomNumberGenerator.GetBytes(6 << 20);
            await File.WriteAllBytesAsync(Path.Combine(_disk, "grande.bin"), data, ct);
            var dest = Path.Combine(_local, "grande.bin");

            // A partial left behind by an interrupted download is continued.
            await File.WriteAllBytesAsync(dest + ".kbpart", data.AsSpan(0, 2 << 20).ToArray(), ct);
            long first = -1;
            await c.DownloadFileAsync(area, "grande.bin", dest, new SyncProgress(x =>
            {
                if (x.Phase == "receiving" && first < 0)
                {
                    first = x.Done;
                }
            }), ct);
            Assert.True(first > 2 << 20 && first <= (2 << 20) + (1 << 20), $"first report {first}");
            Assert.Equal(data, await File.ReadAllBytesAsync(dest, ct));
            Assert.False(File.Exists(dest + ".kbpart"));

            await Assert.ThrowsAsync<IOException>(() => c.DownloadFileAsync(area, "grande.bin", dest, ct: ct));

            // 6 MiB at 2 MiB/s takes about three seconds.
            c.DownloadLimit.BytesPerSecond = 2L << 20;
            var sw = Stopwatch.StartNew();
            await c.DownloadFileAsync(area, "grande.bin", dest + "2", ct: ct);
            Assert.True(sw.Elapsed > TimeSpan.FromSeconds(2), $"took {sw.Elapsed}");
        }
    }

    /// <summary>Progress&lt;T&gt; posts to the thread pool; tests need the callback inline.</summary>
    private sealed class SyncProgress(Action<TransferProgress> f) : IProgress<TransferProgress>
    {
        public void Report(TransferProgress value) => f(value);
    }
}
