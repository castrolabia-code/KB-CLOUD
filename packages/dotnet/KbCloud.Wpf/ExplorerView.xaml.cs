using System.Globalization;
using System.IO;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Threading;
using KbCloud.Client;
using Microsoft.Win32;

namespace KbCloud.Wpf;

public sealed record RootRow(FileRoot Root)
{
    public string Name => Root.Name;

    public string Badge => !Root.IsAvailable ? Loc.T("storage.status." + Root.Status)
        : Root.CanWrite ? "" : Loc.T("web.files.readOnly");
}

public sealed record EntryRow(FileEntry Entry)
{
    public string Display => (Entry.Link ? "↪  " : Entry.IsDir ? "▸  " : "     ") + Entry.Name;

    public string SizeText => Entry.IsDir || Entry.Link ? "" : Format.Bytes(Entry.Size);
}

/// <summary>
/// File explorer over the server's areas (ADR-0014) with a queue of resumable
/// uploads and downloads (ADR-0016). Every write goes through the server, which
/// checks permissions and quotas; nothing is overwritten without asking, and a
/// replaced file goes to the server's trash.
/// </summary>
public partial class ExplorerView : UserControl
{
    private static readonly int[] Limits = [0, 1, 2, 5, 10, 25, 50, 100];

    private KbCloudClient? _client;
    private Action<string> _status = _ => { };
    private FileRoot? _root;
    private string _path = "";
    private FileListing? _listing;
    private (bool Move, string Area, FileEntry Entry)? _clip;
    private bool _trash;
    private bool _loaded;
    private readonly DispatcherTimer _reload = new() { Interval = TimeSpan.FromMilliseconds(700) };

    public ExplorerView()
    {
        InitializeComponent();
        TransfersList.ItemsSource = Queue.Items;
        Queue.Finished += OnFinished;
        _reload.Tick += async (_, _) =>
        {
            _reload.Stop();
            if (!_trash && _root is not null)
            {
                await Open(_root, _path, quiet: true);
            }
        };
        foreach (var box in new[] { UpLimit, DownLimit })
        {
            box.ItemsSource = Limits.Select(n => n == 0 ? Loc.T("admin.files.noLimit") : Loc.T("admin.files.mbps", ("n", n))).ToList();
        }
        UpLimit.SelectedIndex = Math.Max(0, Array.IndexOf(Limits, KbHost.Settings.UploadLimitMBps));
        DownLimit.SelectedIndex = Math.Max(0, Array.IndexOf(Limits, KbHost.Settings.DownloadLimitMBps));
        Refresh();
    }

    public Transfers Queue { get; } = new();

    /// <summary>The folder on screen, or null on the list of locations or in the trash.</summary>
    public (FileRoot Root, string Path, bool CanWrite)? CurrentFolder =>
        _root is null || _trash ? null : (_root, _path, _listing?.CanWrite ?? _root.CanWrite);

    private Window? Owner => Window.GetWindow(this);

    public void Attach(KbCloudClient client, Action<string> status)
    {
        _client = client;
        _status = status;
        ApplyLimits();
    }

    /// <summary>Loads the locations the first time the tab is shown.</summary>
    public async Task ShowAsync()
    {
        if (_loaded || _client is null)
        {
            return;
        }
        _loaded = true;
        await LoadRoots();
    }

    private KbCloudClient C => _client ?? throw new InvalidOperationException("not attached");

    private async Task<bool> Guard(Func<Task> action, string? okText = null)
    {
        try
        {
            await action();
            if (okText is not null)
            {
                _status(okText);
            }
            return true;
        }
        catch (ApiException e)
        {
            _status(Loc.Error(e));
            return false;
        }
    }

    private async Task LoadRoots() => await Guard(async () =>
    {
        var roots = (await C.GetFileRootsAsync()).Select(r => new RootRow(r)).ToList();
        RootsList.ItemsSource = roots;
        if (roots.Count == 0)
        {
            EmptyText.Text = Loc.T("web.files.noAreasAdmin");
            EmptyText.Visibility = Visibility.Visible;
        }
        else
        {
            RootsList.SelectedIndex = 0;
        }
    });

    private async void Roots_SelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        if (RootsList.SelectedItem is RootRow r)
        {
            await Open(r.Root, r.Root.Path);
        }
    }

    private async Task Open(FileRoot root, string path, bool quiet = false)
    {
        var ok = await Guard(async () =>
        {
            var first = await C.ListAsync(root.AreaId, path, 0, 1000);
            var entries = first.Entries.ToList();
            while (entries.Count < first.Total)
            {
                var more = await C.ListAsync(root.AreaId, path, entries.Count, 1000);
                if (more.Entries.Count == 0)
                {
                    break;
                }
                entries.AddRange(more.Entries);
            }
            _root = root;
            _path = first.Path;
            _listing = first;
            _trash = false;
            EntriesGrid.ItemsSource = entries.Select(x => new EntryRow(x)).ToList();
            EmptyText.Text = Loc.T("web.files.emptyFolder");
            EmptyText.Visibility = entries.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
        });
        if (!ok && !quiet)
        {
            _root = root;
            _path = path;
            _listing = null;
            EntriesGrid.ItemsSource = null;
        }
        Refresh();
    }

    /// <summary>Updates the path line and which buttons apply.</summary>
    private void Refresh()
    {
        var write = _listing?.CanWrite == true && !_trash;
        PathText.Text = _root is null ? "" : _root.AreaName + (_path.Length > 0 ? " / " + _path.Replace("/", " / ", StringComparison.Ordinal) : "");
        UpButton.IsEnabled = !_trash && _root is not null && _path.Length > _root.Path.Length;
        foreach (var b in new[] { UploadButton, UploadFolderButton, NewFolderButton, RenameButton, MoveButton, TrashButton })
        {
            b.IsEnabled = write;
        }
        DownloadButton.IsEnabled = !_trash && _listing is not null;
        PasteButton.IsEnabled = write && _clip is not null;
        EntriesGrid.Visibility = _trash ? Visibility.Collapsed : Visibility.Visible;
        TrashGrid.Visibility = _trash ? Visibility.Visible : Visibility.Collapsed;
        RestoreButton.Visibility = _trash ? Visibility.Visible : Visibility.Collapsed;
        PurgeButton.Visibility = _trash && C0?.CurrentUser?.IsAdmin == true ? Visibility.Visible : Visibility.Collapsed;
        TrashViewButton.Content = Loc.T(_trash ? "web.files.backToFiles" : "web.files.trash");
        if (_clip is { } c)
        {
            ClipText.Text = Loc.T(c.Move ? "web.files.clipMove" : "web.files.clipCopy", ("name", c.Entry.Name));
            ClipText.Visibility = Visibility.Visible;
        }
        else
        {
            ClipText.Visibility = Visibility.Collapsed;
        }
    }

    private KbCloudClient? C0 => _client;

    private static string Join(string dir, string name) => dir.Length == 0 ? name : dir + "/" + name;

    private EntryRow? Selected => EntriesGrid.SelectedItem as EntryRow;

    private async void Up_Click(object sender, RoutedEventArgs e)
    {
        if (_root is null)
        {
            return;
        }
        var i = _path.LastIndexOf('/');
        var parent = i < 0 ? "" : _path[..i];
        await Open(_root, parent.Length < _root.Path.Length ? _root.Path : parent);
    }

    private async void Refresh_Click(object sender, RoutedEventArgs e)
    {
        if (_trash)
        {
            await ShowTrash();
        }
        else if (_root is not null)
        {
            await Open(_root, _path);
        }
        else
        {
            await LoadRoots();
        }
    }

    private async void Entries_DoubleClick(object sender, System.Windows.Input.MouseButtonEventArgs e)
    {
        if (Selected is not { } row || _root is null || row.Entry.Link)
        {
            return;
        }
        if (row.Entry.IsDir)
        {
            await Open(_root, row.Entry.Path);
        }
        else
        {
            DownloadEntries([row.Entry]);
        }
    }

    /// <summary>Runs a server operation; on a name clash offers to keep both (never overwrites).</summary>
    private async Task<bool> WithConflict(Func<ConflictPolicy, Task> op, string okText)
    {
        try
        {
            try
            {
                await op(ConflictPolicy.Fail);
            }
            catch (ApiException e) when (e.Code == "file.exists")
            {
                var (choice, _) = PromptWindow.Ask(Owner, Loc.T("web.upload.nameTaken"), Loc.T("web.files.keepBoth"), null,
                    Loc.T("web.upload.keepBoth"), Loc.T("common.cancel"));
                if (choice != 0)
                {
                    return false;
                }
                await op(ConflictPolicy.Rename);
            }
            _status(okText);
            return true;
        }
        catch (ApiException e)
        {
            _status(Loc.Error(e));
            return false;
        }
    }

    private async void NewFolder_Click(object sender, RoutedEventArgs e)
    {
        if (_root is null || PromptWindow.AskText(Owner, Loc.T("web.files.newFolder"), Loc.T("web.files.folderName")) is not { } name)
        {
            return;
        }
        var root = _root;
        var path = _path;
        if (await WithConflict(p => C.MkdirAsync(root.AreaId, path, name, p), Loc.T("web.files.created")))
        {
            await Open(root, path);
        }
    }

    private async void Rename_Click(object sender, RoutedEventArgs e)
    {
        if (_root is null || Selected is not { } row)
        {
            _status(Loc.T("admin.files.selectItem"));
            return;
        }
        if (PromptWindow.AskText(Owner, Loc.T("web.files.rename"), Loc.T("web.files.newName"), row.Entry.Name) is not { } name || name == row.Entry.Name)
        {
            return;
        }
        var root = _root;
        if (await WithConflict(p => C.RenameAsync(root.AreaId, row.Entry.Path, name, p), Loc.T("web.files.renamed")))
        {
            await Open(root, _path);
        }
    }

    private void Copy_Click(object sender, RoutedEventArgs e) => SetClip(false);

    private void Move_Click(object sender, RoutedEventArgs e) => SetClip(true);

    private void SetClip(bool move)
    {
        if (_root is null || Selected is not { } row || row.Entry.Link)
        {
            _status(Loc.T("admin.files.selectItem"));
            return;
        }
        _clip = (move, _root.AreaId, row.Entry);
        Refresh();
    }

    private async void Paste_Click(object sender, RoutedEventArgs e)
    {
        if (_root is null || _clip is not { } c)
        {
            return;
        }
        var root = _root;
        var path = _path;
        TransferResult? res = null;
        var ok = await WithConflict(async p => res = c.Move
                ? await C.MoveAsync(c.Area, c.Entry.Path, root.AreaId, path, p)
                : await C.CopyAsync(c.Area, c.Entry.Path, root.AreaId, path, p),
            Loc.T(c.Move ? "web.files.moved" : "web.files.copied"));
        if (ok)
        {
            if (res is { } r)
            {
                var extra = (r.SkippedLinks > 0 ? " " + Loc.T("web.files.skippedLinks", ("n", r.SkippedLinks)) : "")
                    + (r.SourceKept ? " " + Loc.T("web.files.sourceKept") : "");
                if (extra.Length > 0)
                {
                    _status(Loc.T(c.Move ? "web.files.moved" : "web.files.copied") + extra);
                }
            }
            _clip = null;
            await Open(root, path);
        }
    }

    private async void Trash_Click(object sender, RoutedEventArgs e)
    {
        if (_root is null || Selected is not { } row)
        {
            _status(Loc.T("admin.files.selectItem"));
            return;
        }
        var (choice, _) = PromptWindow.Ask(Owner, Loc.T("web.files.toTrash"), Loc.T("web.files.confirmTrash", ("name", row.Entry.Name)), null,
            Loc.T("web.files.toTrash"), Loc.T("common.cancel"));
        if (choice != 0)
        {
            return;
        }
        var root = _root;
        if (await Guard(() => C.TrashAsync(root.AreaId, row.Entry.Path), Loc.T("web.files.trashed")))
        {
            await Open(root, _path);
        }
    }

    private async void TrashView_Click(object sender, RoutedEventArgs e)
    {
        if (_trash)
        {
            if (_root is not null)
            {
                await Open(_root, _path);
            }
            return;
        }
        await ShowTrash();
    }

    private async Task ShowTrash() => await Guard(async () =>
    {
        var items = await C.ListTrashAsync();
        TrashGrid.ItemsSource = items;
        _trash = true;
        EmptyText.Text = Loc.T("web.files.trashEmpty");
        EmptyText.Visibility = items.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
        Refresh();
    });

    private async void Restore_Click(object sender, RoutedEventArgs e)
    {
        if (TrashGrid.SelectedItem is not TrashItem it)
        {
            _status(Loc.T("admin.files.selectItem"));
            return;
        }
        if (await WithConflict(p => C.RestoreAsync(it.Id, p), Loc.T("web.files.restored")))
        {
            await ShowTrash();
        }
    }

    private async void Purge_Click(object sender, RoutedEventArgs e)
    {
        if (TrashGrid.SelectedItem is not TrashItem it)
        {
            _status(Loc.T("admin.files.selectItem"));
            return;
        }
        var (choice, _) = PromptWindow.Ask(Owner, Loc.T("web.files.purge"), Loc.T("web.files.confirmPurge", ("name", it.Name)), null,
            Loc.T("web.files.purge"), Loc.T("common.cancel"));
        if (choice == 0 && await Guard(() => C.PurgeAsync(it.Id), Loc.T("web.files.purged")))
        {
            await ShowTrash();
        }
    }

    // ---- Transfers -------------------------------------------------------

    private void Limit_Changed(object sender, SelectionChangedEventArgs e)
    {
        if (!IsInitialized || UpLimit.SelectedIndex < 0 || DownLimit.SelectedIndex < 0)
        {
            return;
        }
        KbHost.Settings.UploadLimitMBps = Limits[UpLimit.SelectedIndex];
        KbHost.Settings.DownloadLimitMBps = Limits[DownLimit.SelectedIndex];
        ApplyLimits();
        if (_client is not null)
        {
            try
            {
                KbHost.Settings.Save();
            }
            catch (IOException)
            {
                // Settings are a convenience; the limit applies anyway.
            }
        }
    }

    private void ApplyLimits()
    {
        if (_client is null)
        {
            return;
        }
        _client.UploadLimit.BytesPerSecond = KbHost.Settings.UploadLimitMBps * 1_000_000L;
        _client.DownloadLimit.BytesPerSecond = KbHost.Settings.DownloadLimitMBps * 1_000_000L;
    }

    private void ClearFinished_Click(object sender, RoutedEventArgs e) => Queue.ClearFinished();

    private void RetryTransfer_Click(object sender, RoutedEventArgs e)
    {
        if ((sender as FrameworkElement)?.DataContext is TransferItem it)
        {
            Queue.Retry(it);
        }
    }

    private void CancelTransfer_Click(object sender, RoutedEventArgs e)
    {
        if ((sender as FrameworkElement)?.DataContext is TransferItem it)
        {
            Transfers.CancelItem(it);
        }
    }

    private void OnFinished(TransferItem it)
    {
        if (it.Upload)
        {
            _reload.Stop();
            _reload.Start();
        }
    }

    private void Entries_DragOver(object sender, DragEventArgs e)
    {
        e.Effects = e.Data.GetDataPresent(DataFormats.FileDrop) && _listing?.CanWrite == true && !_trash
            ? DragDropEffects.Copy : DragDropEffects.None;
        e.Handled = true;
    }

    private async void Entries_Drop(object sender, DragEventArgs e)
    {
        if (e.Data.GetData(DataFormats.FileDrop) is not string[] paths || _listing?.CanWrite != true || _trash)
        {
            return;
        }
        await QueueUploads(paths);
    }

    private async void UploadFiles_Click(object sender, RoutedEventArgs e)
    {
        var dlg = new OpenFileDialog { Multiselect = true, Title = Loc.T("web.upload.upload") };
        if (dlg.ShowDialog(Owner) == true)
        {
            await QueueUploads(dlg.FileNames);
        }
    }

    private async void UploadFolder_Click(object sender, RoutedEventArgs e)
    {
        var dlg = new OpenFolderDialog { Multiselect = true, Title = Loc.T("web.upload.uploadFolder") };
        if (dlg.ShowDialog(Owner) == true)
        {
            await QueueUploads(dlg.FolderNames);
        }
    }

    /// <summary>
    /// Queues local files and folders for upload into the current folder.
    /// Folders keep their structure (merged into an existing folder of the same
    /// name). Name clashes are asked about before anything is sent.
    /// </summary>
    private async Task QueueUploads(IEnumerable<string> localPaths)
    {
        if (_root is null || _listing?.CanWrite != true)
        {
            return;
        }
        var area = _root.AreaId;
        var areaName = _root.AreaName;
        var baseDir = _path;
        var plan = new List<(string Local, string RemoteDir, long Size, bool MayExist)>();
        var skipped = 0;
        foreach (var p in localPaths)
        {
            if (Directory.Exists(p))
            {
                var top = Path.GetFileName(Path.TrimEndingDirectorySeparator(p));
                var exists = await C.TryStatAsync(area, Join(baseDir, top)) is not null;
                var opts = new EnumerationOptions
                {
                    RecurseSubdirectories = true,
                    IgnoreInaccessible = true,
                    // Never follow junctions or symbolic links out of the chosen folder.
                    AttributesToSkip = FileAttributes.ReparsePoint | FileAttributes.System,
                };
                foreach (var f in Directory.EnumerateFiles(p, "*", opts))
                {
                    var rel = Path.GetRelativePath(p, Path.GetDirectoryName(f)!).Replace('\\', '/');
                    var dir = Join(Join(baseDir, top), rel == "." ? "" : rel).TrimEnd('/');
                    plan.Add((f, dir, new FileInfo(f).Length, exists));
                }
            }
            else if (File.Exists(p))
            {
                plan.Add((p, baseDir, new FileInfo(p).Length, true));
            }
            else
            {
                skipped++;
            }
        }

        ConflictPolicy? all = null;
        var made = new HashSet<string>(StringComparer.Ordinal);
        foreach (var (local, dir, size, mayExist) in plan)
        {
            var name = Path.GetFileName(local);
            var policy = ConflictPolicy.Fail;
            if (mayExist && await C.TryStatAsync(area, Join(dir, name)) is not null)
            {
                if (all is { } a)
                {
                    policy = a;
                }
                else
                {
                    var (choice, applyAll) = PromptWindow.Ask(Owner, Loc.T("web.upload.nameTaken"),
                        Loc.T("admin.files.conflictText", ("name", name), ("place", areaName + (dir.Length > 0 ? "/" + dir : ""))),
                        plan.Count > 1 ? Loc.T("admin.files.applyAll") : null,
                        Loc.T("web.upload.keepBoth"), Loc.T("web.upload.replace"), Loc.T("admin.files.skip"));
                    if (choice is not (0 or 1))
                    {
                        if (applyAll)
                        {
                            break;
                        }
                        continue;
                    }
                    policy = choice == 0 ? ConflictPolicy.Rename : ConflictPolicy.Replace;
                    if (applyAll)
                    {
                        all = policy;
                    }
                }
            }
            var remoteDir = dir;
            var chosen = policy;
            var top = baseDir;
            Queue.Add(new TransferItem(true, name, areaName + (dir.Length > 0 ? "/" + dir : ""), size, async (progress, ct) =>
            {
                await EnsureDirs(area, top, remoteDir, made, ct);
                var r = await C.UploadFileAsync(local, area, remoteDir, name, chosen, progress, ct);
                return r.Entry.Name == name ? "" : Loc.T("admin.files.savedAs", ("name", r.Entry.Name));
            })
            {
                Cleanup = async () =>
                {
                    foreach (var u in (await C.ListUploadsAsync()).Where(u => u.AreaId == area && u.Path == remoteDir && u.Name == name))
                    {
                        await C.AbortUploadAsync(u.Id);
                    }
                },
            });
        }
        if (skipped > 0)
        {
            _status(Loc.T("admin.files.notFound", ("n", skipped)));
        }
    }

    /// <summary>Creates the folders below <paramref name="baseDir"/> one level at a
    /// time; an existing folder is reused, never replaced.</summary>
    private async Task EnsureDirs(string area, string baseDir, string dir, HashSet<string> made, CancellationToken ct)
    {
        if (dir.Length <= baseDir.Length)
        {
            return;
        }
        var parts = dir.Split('/');
        var from = baseDir.Length == 0 ? 1 : baseDir.Split('/').Length + 1;
        for (var i = from; i <= parts.Length; i++)
        {
            var p = string.Join('/', parts[..i]);
            if (!made.Add(p))
            {
                continue;
            }
            try
            {
                await C.MkdirAsync(area, string.Join('/', parts[..(i - 1)]), parts[i - 1], ConflictPolicy.Fail, ct);
            }
            catch (ApiException e) when (e.Code == "file.exists")
            {
                // Already there: upload into it.
            }
        }
    }

    private void Download_Click(object sender, RoutedEventArgs e)
    {
        var files = EntriesGrid.SelectedItems.OfType<EntryRow>().Where(r => !r.Entry.IsDir && !r.Entry.Link).Select(r => r.Entry).ToList();
        if (files.Count == 0)
        {
            _status(Loc.T("admin.files.selectFiles"));
            return;
        }
        DownloadEntries(files);
    }

    /// <summary>Asks where to save and queues the downloads. Existing local files
    /// are never overwritten: the new one gets a free "name (n).ext".</summary>
    private void DownloadEntries(List<FileEntry> files)
    {
        if (_root is null)
        {
            return;
        }
        string folder;
        string? single = null;
        if (files.Count == 1)
        {
            var dlg = new SaveFileDialog { FileName = files[0].Name, OverwritePrompt = false, Title = Loc.T("web.files.download") };
            if (dlg.ShowDialog(Owner) != true)
            {
                return;
            }
            folder = Path.GetDirectoryName(dlg.FileName)!;
            single = Path.GetFileName(dlg.FileName);
        }
        else
        {
            var dlg = new OpenFolderDialog { Title = Loc.T("web.files.download") };
            if (dlg.ShowDialog(Owner) != true)
            {
                return;
            }
            folder = dlg.FolderName;
        }
        var area = _root.AreaId;
        var place = _root.AreaName + (_path.Length > 0 ? "/" + _path : "");
        foreach (var f in files)
        {
            var wanted = single ?? f.Name;
            var entry = f;
            Queue.Add(new TransferItem(false, f.Name, place, f.Size ?? 0, async (progress, ct) =>
            {
                var dest = FreeLocalName(folder, wanted);
                await C.DownloadFileAsync(area, entry.Path, dest, progress, ct);
                var saved = Path.GetFileName(dest);
                return saved == wanted ? Loc.T("admin.files.savedIn", ("folder", folder)) : Loc.T("admin.files.savedRenamed", ("name", saved));
            }));
        }
    }

    /// <summary>Self-test only: fills the view with sample rows (no network) so the
    /// CI can render it.</summary>
    public void ShowSampleForSnapshot()
    {
        var now = DateTimeOffset.Now;
        var root = new FileRoot("00000000-0000-0000-0000-000000000001", "Nube Castro", "", "Nube Castro", "write", "available");
        RootsList.ItemsSource = new List<RootRow>
        {
            new(new FileRoot("2", "Backup USB", "", "Backup USB", "read", "unavailable")),
            new(root),
        };
        RootsList.SelectionChanged -= Roots_SelectionChanged;
        RootsList.SelectedIndex = 1;
        _root = root;
        _path = "Fotos";
        _listing = new FileListing(root.AreaId, "Fotos", "write", [], 3, 0);
        EntriesGrid.ItemsSource = new List<EntryRow>
        {
            new(new FileEntry("2024", "Fotos/2024", true, null, now.AddDays(-30), false)),
            new(new FileEntry("asado.jpg", "Fotos/asado.jpg", false, 2_400_000, now.AddDays(-2), false)),
            new(new FileEntry("video-viaje.mp4", "Fotos/video-viaje.mp4", false, 4_200_000_000, now.AddHours(-3), false)),
        };
        static Task<string> None(IProgress<TransferProgress> p, CancellationToken c) => Task.FromResult("");
        Queue.Items.Add(new TransferItem(true, "backup-grande.zip", "Nube Castro/Fotos", 6_000_000_000, None) { State = "sending", Done = 2_500_000_000 });
        Queue.Items.Add(new TransferItem(false, "presupuesto.pdf", "Nube Castro/Documentos", 900_000, None) { State = "done", Done = 900_000, Detail = Loc.T("admin.files.savedIn", ("folder", @"C:\Users\castro\Descargas")) });
        Queue.Items.Add(new TransferItem(true, "dos-megas.bin", "Backup USB", 2_000_000, None) { State = "failed", Detail = Loc.Error("quota.user_exceeded") });
        Refresh();
    }

    private static string FreeLocalName(string folder, string name)
    {
        var path = Path.Combine(folder, name);
        if (!File.Exists(path))
        {
            return path; // a leftover "name.kbpart" is resumed by the client
        }
        var stem = Path.GetFileNameWithoutExtension(name);
        var ext = Path.GetExtension(name);
        for (var i = 2; ; i++)
        {
            var candidate = Path.Combine(folder, string.Create(CultureInfo.InvariantCulture, $"{stem} ({i}){ext}"));
            if (!File.Exists(candidate))
            {
                return candidate;
            }
        }
    }
}
