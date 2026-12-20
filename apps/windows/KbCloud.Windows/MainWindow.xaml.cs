using System.IO;
using System.Diagnostics;
using System.Windows;
using KbCloud.Client;
using KbCloud.Wpf;

namespace KbCloud.Windows;

[System.Diagnostics.CodeAnalysis.SuppressMessage("Reliability", "CA1001", Justification = "The sync service is disposed when the window closes.")]
public partial class MainWindow : Window
{
    private sealed record ServerRow(ServerProfile Profile)
    {
        public override string ToString() => $"{Profile.Name} — {new Uri(Profile.BaseUri).Authority}";
    }

    private readonly KbCloudClient _client;
    private readonly ServerProfile _profile;
    private readonly IDisposable _watch;
    private readonly SyncService _sync;
    private readonly DriveService _drive;
    private SyncWindow? _syncWindow;
    private DriveWindow? _driveWindow;

    /// <summary>At home, away (Tailscale / domain) or offline: shown next to the user name.</summary>
    private void ShowMode(LinkMode m) => ModeText.Text = "● " + Loc.T(m switch
    {
        LinkMode.Lan => "connectivity.mode.lan",
        LinkMode.Wan => _client.Route == Route.Public ? "connectivity.mode.wanPublic" : "connectivity.mode.wanVpn",
        _ => "connectivity.mode.offline",
    });
    private bool _leaving;
    private bool _hintShown;
    private readonly System.Windows.Threading.DispatcherTimer _updateTimer = new() { Interval = TimeSpan.FromHours(6) };
    private UpdateAdvice? _advice;
    private string? _dismissed;

    public MainWindow(KbCloudClient client, ServerProfile profile)
    {
        InitializeComponent();
        Icon = App.AppIcon;
        _client = client;
        _profile = profile;
        UserText.Text = client.CurrentUser?.DisplayName ?? profile.Username;
        ShowMode(Routes.Mode(client.Route));
        _watch = KbHost.Watch(client, profile.ServerId, m => Dispatcher.BeginInvoke(() => ShowMode(m)));
        _client.SessionLost += (_, _) => Dispatcher.Invoke(() =>
        {
            App.ShowConnect(newServer: false);
            Leave();
            MessageBox.Show(Loc.Error("unauthorized"), Loc.T("client.title"), MessageBoxButton.OK, MessageBoxImage.Information);
        });
        Explorer.Attach(client, Status);
        Explorer.Queue.Finished += OnFinished;
        FillServers();
        _sync = new SyncService(client, profile.ServerId);
        _drive = new DriveService(client, profile);
        Loaded += async (_, _) =>
        {
            await Explorer.ShowAsync();
            await _drive.ResumeAsync();
            _ = CheckUpdatesAsync();
            _updateTimer.Start();
            await _sync.RunAllAsync();
        };
        _updateTimer.Tick += (_, _) => _ = CheckUpdatesAsync();
        Closing += OnClosing;
        Closed += (_, _) =>
        {
            _watch.Dispose();
            _updateTimer.Stop();
            _sync.Dispose();
            _drive.Dispose();
            _syncWindow?.Close();
            _driveWindow?.Close();
            if (!_leaving)
            {
                _client.Dispose();
            }
        };
    }

    // ---- New versions (ADR-0038) -------------------------------------------

    /// <summary>Asks the server whether a newer app exists; the user decides when to install.</summary>
    private async Task CheckUpdatesAsync()
    {
        try
        {
            var u = await _client.GetUpdatesAsync();
            if (u is not null)
            {
                ShowUpdate(UpdateAdvice.For(u, AppVersion.WindowsInstaller, AppVersion.Current()));
            }
        }
        catch (ApiException)
        {
            // Offline or an older server without update support: try again later.
        }
    }

    private void ShowUpdate(UpdateAdvice advice)
    {
        _advice = advice;
        var version = advice.Newer?.Version;
        if (!advice.HasNews || (!advice.MustUpdate && version == _dismissed))
        {
            UpdateBar.Visibility = Visibility.Collapsed;
            return;
        }
        var current = AppVersion.Current();
        UpdateText.Text = advice switch
        {
            { Offer: not null } => Loc.T("update.available", ("version", version ?? ""), ("current", current)),
            { MustUpdate: true } => Loc.T("update.required", ("current", current)),
            _ => Loc.T("update.notYet", ("version", version ?? "")),
        };
        UpdateButton.Visibility = advice.Offer is null ? Visibility.Collapsed : Visibility.Visible;
        UpdateLater.Visibility = advice.MustUpdate && advice.Offer is null ? Visibility.Collapsed : Visibility.Visible;
        UpdateBar.Visibility = Visibility.Visible;
    }

    private void UpdateLater_Click(object sender, RoutedEventArgs e)
    {
        _dismissed = _advice?.Newer?.Version;
        UpdateBar.Visibility = Visibility.Collapsed;
    }

    private async void Update_Click(object sender, RoutedEventArgs e)
    {
        if (_advice?.Offer is not { } art || _advice.Newer is not { } rel)
        {
            return;
        }
        var notes = string.IsNullOrWhiteSpace(rel.Notes) ? "" : "\n\n" + rel.Notes.Trim();
        var (choice, _) = PromptWindow.Ask(this, Loc.T("client.title"), Loc.T("update.confirm", ("version", rel.Version)) + notes, null,
            Loc.T("update.install"), Loc.T("common.cancel"));
        if (choice != 0)
        {
            return;
        }
        UpdateButton.IsEnabled = false;
        try
        {
            var dir = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "KB-CLOUD", "Client", "updates");
            var progress = new Progress<TransferProgress>(p => Status(Loc.T("update.downloading", ("done", Format.Bytes(p.Done)), ("total", Format.Bytes(p.Total)))));
            var path = await _client.DownloadUpdateAsync(art, dir, progress);
            Status(Loc.T("update.verified"));
            // The installer replaces the app's files: close everything first, then start it.
            if (App.QuitNow())
            {
                Process.Start(new ProcessStartInfo(path) { UseShellExecute = true });
            }
        }
        catch (Exception ex) when (ex is ApiException or IOException or System.ComponentModel.Win32Exception)
        {
            Status("");
            var msg = ex is UpdateIntegrityException ? Loc.T("update.corrupt") : ex is ApiException ae ? Loc.Error(ae.Code) : ex.Message;
            MessageBox.Show(this, msg, Loc.T("client.title"), MessageBoxButton.OK, MessageBoxImage.Warning);
        }
        finally
        {
            UpdateButton.IsEnabled = true;
        }
    }

    /// <summary>Self-test: shows the update bar with sample data so the snapshot covers it.</summary>
    internal void ShowUpdateForSnapshot() => ShowUpdate(new UpdateAdvice(false,
        new UpdateArtifact(AppVersion.WindowsInstaller, "KB-CLOUD-VALHALLA-0.4.0-Setup-x64.exe", 1_151_659, new string('0', 64), true),
        new LatestRelease("0.4.0", DateTimeOffset.UtcNow, "", "0.3.0", [])));

    private void Status(string text) =>
        StatusText.Text = string.IsNullOrEmpty(text) ? "" : $"{DateTime.Now:t} · {text}";

    private void FillServers()
    {
        ServerBox.SelectionChanged -= Server_Changed;
        ServerBox.Items.Clear();
        foreach (var p in KbHost.Settings.Servers)
        {
            ServerBox.Items.Add(new ServerRow(p));
        }
        ServerBox.SelectedItem = ServerBox.Items.Cast<ServerRow>().FirstOrDefault(r => r.Profile.ServerId == _profile.ServerId);
        ServerBox.SelectionChanged += Server_Changed;
    }

    /// <summary>Closing the window while files are moving keeps them going from the tray.</summary>
    private void OnClosing(object? sender, System.ComponentModel.CancelEventArgs e)
    {
        // Synced folders keep syncing from the tray too, and the drive needs the app to answer Windows.
        if (_leaving || App.Exiting || (!Explorer.Queue.Busy && !_sync.Folders.Any(f => !f.Paused) && !_drive.Active))
        {
            return;
        }
        e.Cancel = true;
        Hide();
        if (!_hintShown)
        {
            _hintShown = true;
            App.Tray?.Notify(Loc.T("client.title"), Loc.T("client.tray.running"));
        }
    }

    private void OnFinished(TransferItem item)
    {
        if (IsVisible && IsActive)
        {
            return; // the queue on screen already shows it
        }
        var key = item.State == "done" ? (item.Upload ? "client.tray.uploaded" : "client.tray.downloaded") : "client.tray.failed";
        App.Tray?.Notify(Loc.T("client.title"), Loc.T(key, ("name", item.Name)), item.State != "done");
        if (!IsVisible && !Explorer.Queue.Busy && item.State == "done")
        {
            Status(Loc.T(key, ("name", item.Name)));
        }
    }

    /// <summary>Asks before stopping transfers in progress; true when it is fine to go on.</summary>
    public bool ConfirmStop()
    {
        if (!Explorer.Queue.Busy)
        {
            return true;
        }
        var (choice, _) = PromptWindow.Ask(IsVisible ? this : null, Loc.T("client.title"), Loc.T("client.confirmStop"), null,
            Loc.T("client.stopTransfers"), Loc.T("common.cancel"));
        return choice == 0;
    }

    /// <summary>Closes this window for good (switching server, signing out): transfers are cancelled
    /// (uploads stay resumable on the server, downloads keep their .kbpart).</summary>
    public void Leave()
    {
        if (_leaving)
        {
            return;
        }
        _leaving = true;
        foreach (var t in Explorer.Queue.Items)
        {
            Transfers.CancelItem(t);
        }
        _sync.Stop();
        _drive.Stop();
        _client.Dispose();
        Close();
    }

    private async void Server_Changed(object sender, System.Windows.Controls.SelectionChangedEventArgs e)
    {
        if (ServerBox.SelectedItem is not ServerRow row || row.Profile.ServerId == _profile.ServerId)
        {
            return;
        }
        if (!ConfirmStop())
        {
            FillServers();
            return;
        }
        KbHost.Settings.Remember(row.Profile); // first in the list = the one StartWithLastServer opens
        App.Switching = true;
        Leave();
        await App.StartWithLastServer();
    }

    private void Sync_Click(object sender, RoutedEventArgs e)
    {
        if (_syncWindow is { IsLoaded: true })
        {
            _syncWindow.Activate();
            return;
        }
        _syncWindow = new SyncWindow(_sync, _profile.ServerId, () => Explorer.CurrentFolder) { Owner = this };
        _syncWindow.Show();
    }

    private void Drive_Click(object sender, RoutedEventArgs e)
    {
        if (_driveWindow is { IsLoaded: true })
        {
            _driveWindow.Activate();
            return;
        }
        _driveWindow = new DriveWindow(_drive) { Owner = this };
        _driveWindow.Show();
    }

    /// <summary>CI snapshot of the drive window before it is turned on.</summary>
    internal DriveWindow DriveWindowForSnapshot()
    {
        var w = new DriveWindow(_drive);
        w.ShowSampleForSnapshot();
        return w;
    }

    /// <summary>CI snapshot of the sync window with sample folders.</summary>
    internal SyncWindow SyncWindowForSnapshot()
    {
        var w = new SyncWindow(_sync, _profile.ServerId, () => null); // no owner: the main window is never shown here
        w.ShowSampleForSnapshot();
        return w;
    }

    private void AddServer_Click(object sender, RoutedEventArgs e) => App.ShowConnect(newServer: true);

    private async void ForgetServer_Click(object sender, RoutedEventArgs e)
    {
        var (choice, _) = PromptWindow.Ask(this, Loc.T("client.forgetServer"), Loc.T("client.forgetConfirm", ("name", _profile.Name)), null,
            Loc.T("client.forgetServer"), Loc.T("common.cancel"));
        if (choice != 0 || !ConfirmStop())
        {
            return;
        }
        await SignOutQuietly();
        KbHost.Settings.Servers.RemoveAll(s => s.ServerId == _profile.ServerId);
        KbHost.Settings.Save();
        KbHost.Tokens.Clear(_profile.ServerId);
        App.Switching = true;
        Leave();
        await App.StartWithLastServer();
    }

    private void Account_Click(object sender, RoutedEventArgs e)
    {
        // Password, two-step verification and devices live in the web panel; the browser checks
        // the certificate itself (the user compares the same fingerprint).
        try
        {
            Process.Start(new ProcessStartInfo(_profile.BaseUri.TrimEnd('/') + "/#/account") { UseShellExecute = true });
        }
        catch (System.ComponentModel.Win32Exception ex)
        {
            Status(ex.Message);
        }
    }

    private async void SignOut_Click(object sender, RoutedEventArgs e)
    {
        if (!ConfirmStop())
        {
            return;
        }
        await SignOutQuietly();
        App.ShowConnect(newServer: false);
        Leave();
    }

    private async Task SignOutQuietly()
    {
        try
        {
            await _client.LogoutAsync();
        }
        catch (ApiException)
        {
            // Local tokens are cleared anyway.
        }
    }
}
