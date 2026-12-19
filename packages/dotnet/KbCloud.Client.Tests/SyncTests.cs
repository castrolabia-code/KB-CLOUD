using KbCloud.Client.Sync;
using Xunit;

namespace KbCloud.Client.Tests;

public class SyncPlannerTests
{
    private static readonly DateTimeOffset T0 = new(2026, 12, 1, 10, 0, 0, TimeSpan.Zero);

    private static Dictionary<string, SyncItem> Items(params SyncItem[] items) => items.ToDictionary(i => i.Path, StringComparer.OrdinalIgnoreCase);

    private static SyncItem F(string p, long size = 10, int sec = 0) => new(p, false, size, T0.AddSeconds(sec));

    private static SyncItem D(string p) => new(p, true, 0, T0);

    private static Dictionary<string, SyncStateEntry> State(params SyncItem[] synced) =>
        synced.ToDictionary(i => i.Path, i => new SyncStateEntry(i.Path, i.IsDir, i.Size, i.Modified.UtcTicks, i.Size, i.Modified.ToUnixTimeSeconds()), StringComparer.OrdinalIgnoreCase);

    private static SyncActionKind KindOf(SyncPlan p, string path) => p.Actions.Single(a => a.Path == path).Kind;

    [Fact]
    public void First_sync_copies_both_ways_and_records_equal_files()
    {
        var p = SyncPlanner.Plan(Items(F("a"), F("same", 5, 0)), Items(F("b"), F("same", 5, 1)), State());
        Assert.Equal(SyncActionKind.Upload, KindOf(p, "a"));
        Assert.Equal(SyncActionKind.Download, KindOf(p, "b"));
        Assert.Equal(SyncActionKind.Record, KindOf(p, "same")); // same size, within the time tolerance
        Assert.False(p.NeedsConfirmation);
    }

    [Fact]
    public void Without_state_nothing_is_deleted_and_differences_keep_both()
    {
        var p = SyncPlanner.Plan(Items(F("x", 1)), Items(F("x", 2, 60)), State());
        Assert.Equal(SyncActionKind.Conflict, KindOf(p, "x"));
        Assert.Equal(0, p.Deletions);
    }

    [Fact]
    public void Changes_go_one_way_or_become_conflicts()
    {
        var s = State(F("l"), F("r"), F("both"), F("none"));
        var p = SyncPlanner.Plan(Items(F("l", 11), F("r"), F("both", 12), F("none")), Items(F("l"), F("r", 13), F("both", 14), F("none")), s);
        Assert.Equal(SyncActionKind.Upload, KindOf(p, "l"));
        Assert.True(p.Actions.Single(a => a.Path == "l").Replace);
        Assert.Equal(SyncActionKind.Download, KindOf(p, "r"));
        Assert.Equal(SyncActionKind.Conflict, KindOf(p, "both"));
        Assert.DoesNotContain(p.Actions, a => a.Path == "none");
    }

    [Fact]
    public void Deletions_follow_only_unchanged_copies()
    {
        var s = State(F("gone-l"), F("gone-l-but-edited"), F("gone-r"), F("gone-r-but-edited"), F("gone-both"));
        var p = SyncPlanner.Plan(
            Items(F("gone-r"), F("gone-r-but-edited", 99)),
            Items(F("gone-l"), F("gone-l-but-edited", 98)), s);
        Assert.Equal(SyncActionKind.TrashRemote, KindOf(p, "gone-l"));
        Assert.Equal(SyncActionKind.Download, KindOf(p, "gone-l-but-edited")); // brought back
        Assert.Equal(SyncActionKind.TrashLocal, KindOf(p, "gone-r"));
        Assert.Equal(SyncActionKind.Upload, KindOf(p, "gone-r-but-edited"));
        Assert.Equal(SyncActionKind.Forget, KindOf(p, "gone-both"));
    }

    [Fact]
    public void A_deleted_folder_is_one_deletion_unless_something_new_is_inside()
    {
        var s = State(D("Viaje"), F("Viaje/1.jpg"), F("Viaje/2.jpg"), D("Obra"), F("Obra/plano.pdf"));
        var p = SyncPlanner.Plan(Items(),
            Items(D("Viaje"), F("Viaje/1.jpg"), F("Viaje/2.jpg"), D("Obra"), F("Obra/plano.pdf"), F("Obra/nuevo.pdf")), s);
        var viaje = p.Actions.Single(a => a.Path == "Viaje");
        Assert.Equal(SyncActionKind.TrashRemote, viaje.Kind);
        Assert.Equal(2, viaje.Count);
        Assert.DoesNotContain(p.Actions, a => a.Path.StartsWith("Viaje/", StringComparison.Ordinal));
        Assert.Equal(SyncActionKind.MkdirLocal, KindOf(p, "Obra")); // a new file arrived there: keep the folder
        Assert.Equal(SyncActionKind.Download, KindOf(p, "Obra/nuevo.pdf"));
        Assert.Equal(SyncActionKind.TrashRemote, KindOf(p, "Obra/plano.pdf"));
        // The whole local side is empty while the last sync had files: always ask.
        Assert.True(p.NeedsConfirmation);
    }

    [Fact]
    public void Many_deletions_need_confirmation()
    {
        var files = Enumerable.Range(0, 50).Select(i => F($"f{i}")).ToArray();
        var keep = F("keep");
        var p = SyncPlanner.Plan(Items(keep), Items([.. files, keep]), State([.. files, keep]));
        Assert.Equal(50, p.Deletions);
        Assert.True(p.NeedsConfirmation);

        var few = SyncPlanner.Plan(Items([.. files.Skip(3), keep]), Items([.. files, keep]), State([.. files, keep]));
        Assert.Equal(3, few.Deletions);
        Assert.False(few.NeedsConfirmation);
    }

    [Fact]
    public void File_against_folder_is_reported_not_touched()
    {
        var p = SyncPlanner.Plan(Items(F("x")), Items(D("x")), State());
        Assert.Equal(SyncActionKind.TypeClash, KindOf(p, "x"));
    }
}

public sealed class SyncEngineTests(ServerFixture server) : IClassFixture<ServerFixture>, IDisposable
{
    private readonly string _disk = Directory.CreateTempSubdirectory("kbcloud-sync-area-").FullName;
    private readonly string _local = Directory.CreateTempSubdirectory("kbcloud-sync-local-").FullName;
    private readonly string _work = Directory.CreateTempSubdirectory("kbcloud-sync-work-").FullName;

    private sealed class FolderTrash(string dir) : ILocalTrash
    {
        public List<string> Deleted { get; } = [];

        public void Delete(string fullPath, bool isDir)
        {
            var target = Path.Combine(dir, Guid.NewGuid().ToString("N") + "-" + Path.GetFileName(fullPath));
            if (isDir)
            {
                Directory.Move(fullPath, target);
            }
            else
            {
                File.Move(fullPath, target);
            }
            Deleted.Add(Path.GetFileName(fullPath));
        }
    }

    public void Dispose()
    {
        foreach (var d in new[] { _disk, _local, _work })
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

    private static void Write(string path, string text, int minutes)
    {
        Directory.CreateDirectory(Path.GetDirectoryName(path)!);
        File.WriteAllText(path, text);
        File.SetLastWriteTimeUtc(path, new DateTime(2026, 12, 1, 12, 0, 0, DateTimeKind.Utc).AddMinutes(minutes));
    }

    [Fact]
    public async Task Two_way_sync_keeps_every_version()
    {
        server.RequireServer();
        var ct = TestContext.Current.CancellationToken;
        var probe = await KbCloudClient.ProbeAsync(server.BaseUri, ct);
        using var c = new KbCloudClient(new ServerEndpoint(probe.BaseUri, probe.ObservedSpkiSha256, probe.Info.ServerId), new InMemoryTokenStore());
        await c.LoginAsync(ServerFixture.AdminUser, ServerFixture.AdminPassword, "it-sync", ct: ct);
        var area = (await c.CreateAreaAsync("Sync " + Path.GetFileName(_disk), _disk, ct: ct)).Id;
        await c.MkdirAsync(area, "", "Casa", ct: ct);
        var remoteDir = Path.Combine(_disk, "Casa");

        var trash = new FolderTrash(_work);
        var pair = new SyncPair("p1", _local, area, "Casa");
        SyncEngine Engine() => new(c, pair, Path.Combine(_work, "state.json"), trash, "conflicto");
        async Task<SyncResult> Sync(bool confirmed = false)
        {
            var e = Engine();
            return await e.RunAsync(await e.PlanAsync(ct), confirmed, ct: ct);
        }

        // 1. First sync: both sides end up with everything.
        Write(Path.Combine(_local, "a.txt"), "local a", 0);
        Write(Path.Combine(_local, "Docs", "b.txt"), "local b", 1);
        Write(Path.Combine(remoteDir, "c.txt"), "server c", 2);
        var r = await Sync();
        Assert.Equal((2, 1), (r.Uploaded, r.Downloaded));
        Assert.Equal("local b", File.ReadAllText(Path.Combine(remoteDir, "Docs", "b.txt")));
        Assert.Equal("server c", File.ReadAllText(Path.Combine(_local, "c.txt")));
        Assert.Equal(0, (await Engine().PlanAsync(ct)).Work); // nothing left to do

        // 2. Edited locally: uploaded; the previous server version goes to the server trash.
        Write(Path.Combine(_local, "a.txt"), "local a v2", 10);
        // 3. Edited on the server: downloaded; the previous local version goes to the Recycle Bin.
        Write(Path.Combine(remoteDir, "c.txt"), "server c v2", 11);
        r = await Sync();
        Assert.Equal((1, 1), (r.Uploaded, r.Downloaded));
        Assert.Equal("local a v2", File.ReadAllText(Path.Combine(remoteDir, "a.txt")));
        Assert.Equal("server c v2", File.ReadAllText(Path.Combine(_local, "c.txt")));
        Assert.Contains(await c.ListTrashAsync(area, ct), t => t.Name == "a.txt");
        Assert.Contains("c.txt", trash.Deleted);

        // 4. Edited on both sides: both versions are kept everywhere.
        Write(Path.Combine(_local, "a.txt"), "local a v3", 20);
        Write(Path.Combine(remoteDir, "a.txt"), "server a v3", 21);
        r = await Sync();
        Assert.Equal(["a.txt"], r.Conflicts);
        Assert.Equal("server a v3", File.ReadAllText(Path.Combine(_local, "a.txt")));
        var copy = Directory.GetFiles(_local, "a (conflicto *").Single();
        Assert.Equal("local a v3", File.ReadAllText(copy));
        Assert.Equal("local a v3", File.ReadAllText(Path.Combine(remoteDir, Path.GetFileName(copy))));
        Assert.Equal(0, (await Engine().PlanAsync(ct)).Work);

        // 5. Folder deleted locally: one deletion on the server, restorable from its trash.
        Directory.Delete(Path.Combine(_local, "Docs"), recursive: true);
        // 6. File deleted on the server: the local copy goes to the Recycle Bin.
        File.Delete(Path.Combine(remoteDir, "c.txt"));
        r = await Sync();
        Assert.Equal((1, 1), (r.DeletedRemote, r.DeletedLocal));
        Assert.False(Directory.Exists(Path.Combine(remoteDir, "Docs")));
        Assert.Contains(await c.ListTrashAsync(area, ct), t => t.Name == "Docs" && t.IsDir);
        Assert.False(File.Exists(Path.Combine(_local, "c.txt")));

        // 7. Emptied local folder: nothing is deleted on the server without confirmation.
        foreach (var f in Directory.GetFiles(_local))
        {
            File.Delete(f);
        }
        var e7 = Engine();
        var plan = await e7.PlanAsync(ct);
        Assert.True(plan.NeedsConfirmation);
        var ex = await Assert.ThrowsAsync<SyncException>(() => e7.RunAsync(plan, ct: ct));
        // A plan from another engine (another view of the state) is refused.
        await Assert.ThrowsAsync<InvalidOperationException>(() => Engine().RunAsync(plan, confirmed: true, ct: ct));
        Assert.Equal("needs_confirmation", ex.Code);
        Assert.True(File.Exists(Path.Combine(remoteDir, "a.txt")));

        // 8. Missing local folder (unplugged drive): the sync stops, it never reads as "everything deleted".
        var gone = new SyncEngine(c, pair with { LocalRoot = Path.Combine(_work, "no-such-drive") }, Path.Combine(_work, "state.json"), trash);
        Assert.Equal("local_missing", (await Assert.ThrowsAsync<SyncException>(() => gone.PlanAsync(ct))).Code);
        // Missing server folder: same.
        var noRemote = new SyncEngine(c, pair with { RemotePath = "NoExiste" }, Path.Combine(_work, "state2.json"), trash);
        Assert.Equal("remote_missing", (await Assert.ThrowsAsync<SyncException>(() => noRemote.PlanAsync(ct))).Code);
    }
}
