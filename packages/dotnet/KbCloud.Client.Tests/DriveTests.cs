using KbCloud.Client.Drive;
using Xunit;

namespace KbCloud.Client.Tests;

public class DriveTests
{
    private static readonly DateTimeOffset T0 = new(2026, 12, 1, 10, 0, 0, TimeSpan.Zero);

    private static FileRoot Root(string id, string name, string path = "", string access = "write") => new(id, name, path, name, access, "available");

    private static FileEntry F(string name, long size = 10, int sec = 0) => new(name, name, false, size, T0.AddSeconds(sec), false);

    private static FileEntry D(string name) => new(name, name, true, null, T0, false);

    private static LocalEntry Ph(string name, FileEntry version, bool inSync = true) =>
        new(name, false, true, inSync, DriveIdentity.Of(version));

    private static DriveActionKind? KindOf(IReadOnlyList<DriveAction> plan, string name) =>
        plan.SingleOrDefault(a => a.Name == name)?.Kind;

    [Fact]
    public void Map_resolves_roots_and_subpaths_and_dedupes_names()
    {
        var map = new DriveMap([Root("a1", "Familia"), Root("a2", "Fotos", "castro/2024"), Root("a3", "familia"), Root("a4", "Mis:Cosas")]);
        Assert.Equal(["Familia", "Fotos", "familia (2)", "Mis_Cosas"], map.Roots.Select(r => r.LocalName));
        Assert.Null(map.Resolve(""));
        Assert.Null(map.Resolve("Otra\\x"));
        var t = map.Resolve("Fotos\\enero\\a.jpg")!;
        Assert.Equal(("a2", "castro/2024/enero/a.jpg", false), (t.AreaId, t.Path, t.IsRootFolder));
        Assert.Equal("castro/2024/enero", t.Parent);
        Assert.Equal("a.jpg", t.Name);
        var top = map.Resolve("fotos")!; // Windows names are case-insensitive
        Assert.Equal(("castro/2024", true), (top.Path, top.IsRootFolder));
        Assert.Equal("", map.Resolve("Familia")!.Path);
        Assert.Equal("a3", map.Resolve("familia (2)/x")!.AreaId);
        Assert.Null(map.Resolve("Familia\\..\\Fotos"));
    }

    [Theory]
    [InlineData("foto.jpg", true)]
    [InlineData("a:b", false)]
    [InlineData("con", false)]
    [InlineData("CON.txt", false)]
    [InlineData("consola.txt", true)]
    [InlineData("final.", false)]
    [InlineData("espacio ", false)]
    [InlineData("tab\there", false)]
    public void Windows_names(string name, bool ok) => Assert.Equal(ok, DriveNames.IsValid(name));

    [Fact]
    public void Identity_round_trips_and_compares_at_second_precision()
    {
        var e = F("a", 1234, 0) with { Modified = T0.AddTicks(1234567) };
        var id = DriveIdentity.Of(e);
        Assert.Equal(id, DriveIdentity.From(id.ToBytes()));
        Assert.Null(DriveIdentity.From(new byte[3]));
        Assert.True(id.SameVersion(e with { Modified = T0 }));
        Assert.False(id.SameVersion(e with { Size = 1235 }));
        Assert.False(id.SameVersion(e with { Modified = T0.AddSeconds(2) }));
    }

    [Fact]
    public void Plan_creates_updates_and_removes_only_what_is_safe()
    {
        var v1 = F("same");
        var changed = F("changed", 20, 60);
        var plan = DrivePlanner.Plan(
            [F("new"), v1, changed, D("dir"), F("bad:name")],
            [Ph("same", v1), Ph("changed", F("changed")), Ph("gone", F("gone")), new LocalEntry("dir", true, true, true, null)],
            canWrite: true, out var skipped);
        Assert.Equal(DriveActionKind.CreatePlaceholder, KindOf(plan, "new"));
        Assert.Null(KindOf(plan, "same"));
        Assert.Equal(DriveActionKind.UpdatePlaceholder, KindOf(plan, "changed"));
        Assert.Equal(DriveActionKind.RemoveLocal, KindOf(plan, "gone"));
        Assert.Equal(DriveActionKind.Descend, KindOf(plan, "dir"));
        Assert.Equal(1, skipped);
    }

    [Fact]
    public void Plan_never_drops_local_work()
    {
        var server = F("edited");
        var plan = DrivePlanner.Plan(
            [server, F("both", 10, 120), F("clash")],
            [
                Ph("edited", server, inSync: false),          // edited here only
                Ph("both", F("both"), inSync: false),         // edited here and on the server
                new LocalEntry("clash", false, false, false, null), // made here, same name exists there
                new LocalEntry("mine.docx", false, false, false, null),
                Ph("deleted-there", F("deleted-there"), inSync: false),
                new LocalEntry("~$mine.docx", false, false, false, null),
                new LocalEntry("unopened", true, true, true, null, Partial: true),
            ],
            canWrite: true, out _);
        Assert.Equal(DriveActionKind.UploadChange, KindOf(plan, "edited"));
        Assert.Equal(DriveActionKind.UploadConflict, KindOf(plan, "both"));
        Assert.Equal(DriveActionKind.UploadConflict, KindOf(plan, "clash"));
        Assert.Equal(DriveActionKind.Upload, KindOf(plan, "mine.docx"));
        Assert.Equal(DriveActionKind.Upload, KindOf(plan, "deleted-there"));
        Assert.Null(KindOf(plan, "~$mine.docx")); // Office lock files stay local
        // Only the never-opened folder gone from the server is removed: nothing local was in it.
        Assert.Equal(["unopened"], plan.Where(a => a.Kind == DriveActionKind.RemoveLocal).Select(a => a.Name));
    }

    [Fact]
    public void Plan_in_a_read_only_folder_uploads_nothing()
    {
        var plan = DrivePlanner.Plan([F("a")], [Ph("a", F("a", 5), inSync: false), new LocalEntry("b", false, false, false, null)], canWrite: false, out _);
        Assert.Empty(plan);
    }

    [Fact]
    public void Plan_leaves_a_folder_that_is_a_file_on_the_other_side()
    {
        var plan = DrivePlanner.Plan([D("x")], [new LocalEntry("x", false, true, true, null)], canWrite: true, out _);
        Assert.Empty(plan);
    }

    [Theory]
    [InlineData(0, 100, 10_000, 0, 4096)]
    [InlineData(5000, 10, 10_000, 4096, 4096)]
    [InlineData(8192, 100_000, 10_000, 8192, 1808)]
    [InlineData(12_288, 4096, 10_000, 12_288, 0)]
    public void Transfers_are_aligned_and_clamped(long off, long len, long size, long wantOff, long wantLen) =>
        Assert.Equal((wantOff, wantLen), DriveTransfer.Clamp(off, len, size));
}
