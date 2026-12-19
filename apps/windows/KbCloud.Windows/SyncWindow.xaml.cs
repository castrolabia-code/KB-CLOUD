using System.Diagnostics;
using System.IO;
using System.Windows;
using System.Windows.Media;
using KbCloud.Wpf;

namespace KbCloud.Windows;

/// <summary>One synced folder as the window shows it.</summary>
internal sealed record SyncRow(string Id, string Title, string Paths, string StateText, Brush StateBrush, string? Detail, bool NeedsConfirm, string PauseText)
{
    public bool HasDetail => !string.IsNullOrEmpty(Detail);
}

/// <summary>Synced folders of the connected server (ADR-0022): add, sync now, confirm, pause, remove.</summary>
public partial class SyncWindow : Window
{
    private readonly SyncService _sync;
    private readonly string _serverId;
    private readonly Func<(Client.FileRoot Root, string Path, bool CanWrite)?> _current;

    internal SyncWindow(SyncService sync, string serverId, Func<(Client.FileRoot Root, string Path, bool CanWrite)?> current)
    {
        InitializeComponent();
        Icon = App.AppIcon;
        _sync = sync;
        _serverId = serverId;
        _current = current;
        _sync.Changed += Fill;
        Closed += (_, _) => _sync.Changed -= Fill;
        Fill();
    }

    private void Fill()
    {
        var rows = _sync.Folders.Select(f =>
        {
            var st = f.Paused ? new SyncStatus("paused") : _sync.Status.GetValueOrDefault(f.Id) ?? new SyncStatus("idle");
            var when = f.LastSync is { } t ? Loc.T("sync.last", ("when", t.LocalDateTime.ToString("g", System.Globalization.CultureInfo.CurrentCulture))) : Loc.T("sync.never");
            var brush = st.State switch
            {
                "ok" => (Brush)FindResource("Success"),
                "error" or "confirm" => (Brush)FindResource("Danger"),
                _ => (Brush)FindResource("TextMuted"),
            };
            return new SyncRow(f.Id, f.RemoteLabel, Loc.T("sync.paths", ("local", f.LocalRoot), ("remote", f.RemoteLabel)),
                Loc.T("sync.state." + st.State) + " · " + when, brush, st.Detail, st.State == "confirm",
                Loc.T(f.Paused ? "sync.resume" : "sync.pause"));
        }).ToList();
        List.ItemsSource = rows;
        EmptyText.Visibility = rows.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
    }

    private static SyncFolder? Folder(object sender) =>
        (sender as FrameworkElement)?.Tag is string id ? KbHost.Settings.SyncFolders.FirstOrDefault(f => f.Id == id) : null;

    private void Add_Click(object sender, RoutedEventArgs e)
    {
        AddHint.Visibility = Visibility.Collapsed;
        if (_current() is not { } cur || !cur.CanWrite)
        {
            // The server side is the folder open in the explorer: it must be one the user can write to.
            AddHint.Text = Loc.T(_current() is null ? "sync.addHint" : "sync.readOnly");
            AddHint.Visibility = Visibility.Visible;
            return;
        }
        var remoteLabel = cur.Root.AreaName + (cur.Path.Length > 0 ? " / " + cur.Path.Replace("/", " / ", StringComparison.Ordinal) : "");
        var dlg = new Microsoft.Win32.OpenFolderDialog { Title = Loc.T("sync.pickLocal", ("remote", remoteLabel)) };
        if (dlg.ShowDialog(this) != true)
        {
            return;
        }
        var local = Path.GetFullPath(dlg.FolderName).TrimEnd(Path.DirectorySeparatorChar);
        if (Reject(local, cur.Root.AreaId, cur.Path) is { } why)
        {
            AddHint.Text = why;
            AddHint.Visibility = Visibility.Visible;
            return;
        }
        // The first sync merges both folders: nothing is deleted, and files that differ are kept in both versions.
        var (choice, _) = PromptWindow.Ask(this, Loc.T("sync.title"), Loc.T("sync.addConfirm", ("local", local), ("remote", remoteLabel)), null,
            Loc.T("sync.add"), Loc.T("common.cancel"));
        if (choice != 0)
        {
            return;
        }
        var f = new SyncFolder(Guid.NewGuid().ToString("N"), _serverId, local, cur.Root.AreaId, cur.Path, remoteLabel);
        KbHost.Settings.SyncFolders.Add(f);
        KbHost.Settings.Save();
        _sync.Rewatch();
        Fill();
        _ = _sync.RunAsync(f, confirmed: false);
    }

    /// <summary>Why a local folder cannot be synced with this server folder, or null.</summary>
    internal static string? Reject(string local, string areaId, string remotePath)
    {
        if (Path.GetPathRoot(local)?.TrimEnd(Path.DirectorySeparatorChar) == local)
        {
            return Loc.T("sync.reject.driveRoot"); // a whole drive is too much to sync by accident
        }
        if (local.StartsWith(Settings.Folder, StringComparison.OrdinalIgnoreCase))
        {
            return Loc.T("sync.reject.appFolder");
        }
        foreach (var f in KbHost.Settings.SyncFolders)
        {
            var other = f.LocalRoot.TrimEnd(Path.DirectorySeparatorChar);
            if (Nested(local, other) || Nested(other, local))
            {
                return Loc.T("sync.reject.overlapLocal", ("folder", other));
            }
            if (f.AreaId == areaId && (NestedRemote(remotePath, f.RemotePath) || NestedRemote(f.RemotePath, remotePath)))
            {
                return Loc.T("sync.reject.overlapRemote", ("folder", f.RemoteLabel));
            }
        }
        return null;
    }

    private static bool Nested(string a, string b) =>
        a.Equals(b, StringComparison.OrdinalIgnoreCase) || a.StartsWith(b + Path.DirectorySeparatorChar, StringComparison.OrdinalIgnoreCase);

    private static bool NestedRemote(string a, string b) =>
        a.Equals(b, StringComparison.OrdinalIgnoreCase) || b.Length == 0 || a.StartsWith(b + "/", StringComparison.OrdinalIgnoreCase);

    private async void SyncAll_Click(object sender, RoutedEventArgs e) => await _sync.RunAllAsync();

    private async void Now_Click(object sender, RoutedEventArgs e)
    {
        if (Folder(sender) is { } f)
        {
            await _sync.RunAsync(f, confirmed: false);
        }
    }

    private async void Confirm_Click(object sender, RoutedEventArgs e)
    {
        if (Folder(sender) is not { } f || _sync.Status.GetValueOrDefault(f.Id)?.Pending is not { } plan)
        {
            return;
        }
        var (choice, _) = PromptWindow.Ask(this, Loc.T("sync.title"), Loc.T("sync.confirmAsk", ("n", plan.Deletions), ("folder", f.RemoteLabel)), null,
            Loc.T("sync.confirmYes"), Loc.T("common.cancel"));
        if (choice == 0)
        {
            await _sync.RunAsync(f, confirmed: true);
        }
    }

    private void Pause_Click(object sender, RoutedEventArgs e)
    {
        if (Folder(sender) is not { } f)
        {
            return;
        }
        var list = KbHost.Settings.SyncFolders;
        list[list.FindIndex(x => x.Id == f.Id)] = f with { Paused = !f.Paused };
        KbHost.Settings.Save();
        _sync.Rewatch();
        Fill();
    }

    private void Open_Click(object sender, RoutedEventArgs e)
    {
        if (Folder(sender) is { } f && Directory.Exists(f.LocalRoot))
        {
            Process.Start(new ProcessStartInfo(f.LocalRoot) { UseShellExecute = true });
        }
    }

    /// <summary>Stops syncing the folder. Files stay where they are, on the PC and on the server.</summary>
    private void Remove_Click(object sender, RoutedEventArgs e)
    {
        if (Folder(sender) is not { } f)
        {
            return;
        }
        var (choice, _) = PromptWindow.Ask(this, Loc.T("sync.title"), Loc.T("sync.removeConfirm", ("folder", f.RemoteLabel)), null,
            Loc.T("sync.remove"), Loc.T("common.cancel"));
        if (choice != 0)
        {
            return;
        }
        KbHost.Settings.SyncFolders.RemoveAll(x => x.Id == f.Id);
        KbHost.Settings.Save();
        try
        {
            File.Delete(f.StateFile); // only the app's bookkeeping, never a user file
        }
        catch (IOException)
        {
        }
        _sync.Rewatch();
        Fill();
    }

    /// <summary>CI snapshot: a few folders in each state, nothing touches the disk or the network.</summary>
    internal void ShowSampleForSnapshot()
    {
        var ok = (Brush)FindResource("Success");
        var bad = (Brush)FindResource("Danger");
        List.ItemsSource = new[]
        {
            new SyncRow("1", "Fotos / Viaje 2026", Loc.T("sync.paths", ("local", @"C:\Users\ana\Pictures\Viaje"), ("remote", "Fotos / Viaje 2026")),
                Loc.T("sync.state.ok") + " · " + Loc.T("sync.never"), ok, Loc.T("sync.summary", ("up", 12), ("down", 3), ("deleted", 1)), false, Loc.T("sync.pause")),
            new SyncRow("2", "Documentos", Loc.T("sync.paths", ("local", @"D:\Documentos"), ("remote", "Documentos")),
                Loc.T("sync.state.confirm"), bad, Loc.T("sync.confirmDetail", ("n", 240)), true, Loc.T("sync.pause")),
        };
        EmptyText.Visibility = Visibility.Collapsed;
    }
}
