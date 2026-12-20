using System.Diagnostics;
using System.Globalization;
using System.Windows;
using System.Windows.Threading;
using KbCloud.Client;
using KbCloud.Wpf;

namespace KbCloud.Admin;

public sealed record SessionRow(Session Session, string Username);

public sealed record ActivityRow(ActivityEntry Entry, string Who, string Target, string Outcome);

public partial class MainWindow : Window
{
    private readonly KbCloudClient _client;
    private readonly ServerProfile _profile;
    private readonly DispatcherTimer _timer = new() { Interval = TimeSpan.FromSeconds(5) };
    private Dictionary<string, string> _usernames = [];
    private readonly List<ActivityRow> _activity = [];
    private bool _signingOut;
    private readonly IDisposable _watch;

    public MainWindow(KbCloudClient client, ServerProfile profile)
    {
        InitializeComponent();
        _client = client;
        _profile = profile;
        _client.SessionLost += (_, _) => Dispatcher.Invoke(() => BackToConnect(Loc.Error("unauthorized")));
        ServerText.Text = $"{profile.Name} — {profile.BaseUri}";
        UserText.Text = client.CurrentUser?.DisplayName ?? profile.Username;
        _watch = KbHost.Watch(client, profile.ServerId);
        _timer.Tick += async (_, _) => await RefreshMetrics();
        Explorer.Attach(client, Status);
        Closing += (_, e) =>
        {
            if (!_signingOut && Explorer.Queue.Busy && MessageBox.Show(this, Loc.T("admin.files.confirmClose"), Loc.T("admin.title"),
                    MessageBoxButton.YesNo, MessageBoxImage.Warning) != MessageBoxResult.Yes)
            {
                e.Cancel = true;
            }
        };
        Loaded += async (_, _) => await LoadDashboard();
        Closed += (_, _) =>
        {
            _timer.Stop();
            _watch.Dispose();
            if (!_signingOut)
            {
                _client.Dispose();
            }
        };
    }

    private void Status(string text) =>
        StatusText.Text = string.IsNullOrEmpty(text) ? "" : $"{DateTime.Now:t} · {text}";

    private async Task Guard(Func<Task> action, string? okKey = null)
    {
        try
        {
            await action();
            Status(okKey is null ? "" : Loc.T(okKey));
        }
        catch (ApiException e)
        {
            Status(Loc.Error(e));
        }
    }

    private async Task LoadDashboard() => await Guard(async () =>
    {
        var info = await _client.GetServerInfoAsync();
        if (info is not null)
        {
            InfoName.Text = info.ServerName;
            InfoVersion.Text = $"{info.Product} {info.Version} · API {info.ApiVersion}";
            InfoFingerprint.Text = Fingerprint.Format(info.SpkiSha256);
            InfoCert.Text = Loc.T("web.dashboard.certExpiry", ("date", Format.Date(info.CertificateExpiry)));
        }
        await RefreshMetrics();
        _timer.Start();
        await LoadAccess();
        await CheckServerUpdate();
    });

    /// <summary>Shows a bar when the server knows a newer, verified release.</summary>
    private async Task CheckServerUpdate()
    {
        try
        {
            var u = await _client.GetUpdatesAsync();
            ShowServerUpdate(u?.Latest is { } l && AppVersion.Compare(l.Version, u.ServerVersion) > 0 ? l.Version : null);
        }
        catch (ApiException)
        {
            // An older server without update support.
        }
    }

    private void ShowServerUpdate(string? version)
    {
        UpdateText.Text = version is null ? "" : Loc.T("admin.main.updateAvailable", ("version", version));
        UpdateBar.Visibility = version is null ? Visibility.Collapsed : Visibility.Visible;
    }

    /// <summary>Self-test: shows the update bar with a sample version.</summary>
    internal void ShowUpdateForSnapshot() => ShowServerUpdate("0.4.0");

    private void OpenUpdates_Click(object sender, RoutedEventArgs e) =>
        Process.Start(new ProcessStartInfo(_client.BaseUri + "#/updates") { UseShellExecute = true });

    private sealed record AccessRow(string Url, string Detail);

    private LanAccess? _access;

    /// <summary>The firewall rule can only be created from the server PC itself.</summary>
    private bool ServerIsLocal
    {
        get
        {
            if (!Uri.TryCreate(_profile.BaseUri, UriKind.Absolute, out var b))
            {
                return false;
            }
            if (b.IsLoopback)
            {
                return true;
            }
            try
            {
                return System.Net.IPAddress.TryParse(b.Host, out var ip)
                    && System.Net.NetworkInformation.NetworkInterface.GetAllNetworkInterfaces()
                        .SelectMany(n => n.GetIPProperties().UnicastAddresses).Any(u => u.Address.Equals(ip));
            }
            catch (System.Net.NetworkInformation.NetworkInformationException)
            {
                return false;
            }
        }
    }

    private static string ServerExe =>
        System.IO.Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), "KB-CLOUD", "kbcloud-server.exe");

    private async Task LoadAccess(bool refresh = false)
    {
        try
        {
            _access = await _client.GetLanAccessAsync(refresh);
        }
        catch (ApiException)
        {
            _access = null; // older server or no permission: the card stays hidden
        }
        ShowAccess(_access);
    }

    internal void ShowAccess(LanAccess? a)
    {
        AccessCard.Visibility = a is null ? Visibility.Collapsed : Visibility.Visible;
        if (a is null)
        {
            return;
        }
        AccessList.ItemsSource = a.Addresses.Select(x => new AccessRow(x.Url, x.Network is { } n
            ? $"{x.Interface} · {Loc.T("access.network", ("name", n.Name), ("category", Loc.T("access.category." + n.Category)))}"
            : x.Interface)).ToList();
        AccessHint.Text = a.Addresses.Count > 0 ? Loc.T("access.hint")
            : a.AllAddresses ? Loc.T("access.none") : Loc.T("access.localOnly", ("address", "127.0.0.1"));
        var pub = a.Addresses.Where(x => x.Network?.Category == "public").Select(x => x.Network!.Name).Distinct().ToList();
        AccessWarn.Text = string.Join("\n", pub.Select(n => Loc.T("access.publicWarning", ("name", n))));
        AccessWarn.Visibility = pub.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        NetworkSettingsButton.Visibility = pub.Count > 0 && ServerIsLocal ? Visibility.Visible : Visibility.Collapsed;
        AccessFirewall.Text = a.FirewallRule switch
        {
            true => Loc.T("access.firewallOk"),
            false => Loc.T("access.firewallMissing") + " " + (ServerIsLocal ? "" : Loc.T("admin.access.remote")),
            null => "",
        };
        AccessFirewall.Visibility = a.FirewallRule is null ? Visibility.Collapsed : Visibility.Visible;
        AllowAccessButton.Visibility = a.FirewallRule == false && ServerIsLocal && System.IO.File.Exists(ServerExe) ? Visibility.Visible : Visibility.Collapsed;

        // Access from outside through Tailscale (no router change; ADR-0020).
        var vpn = a.VpnAddresses ?? [];
        RemoteList.ItemsSource = vpn.Select(x => new AccessRow(x.Url, x.Interface)).ToList();
        RemoteHint.Text = vpn.Count > 0 ? Loc.T("access.remoteHint") : Loc.T("access.remoteNone");
        RemoteFirewall.Text = vpn.Count == 0 ? "" : a.VpnFirewallRule switch
        {
            true => Loc.T("access.remoteFirewallOk") + "\n" + Loc.T("access.remote2fa"),
            false => Loc.T("access.remoteFirewallMissing") + " " + (ServerIsLocal ? "" : Loc.T("admin.access.remote")),
            null => Loc.T("access.remote2fa"),
        };
        RemoteFirewall.Visibility = RemoteFirewall.Text.Length > 0 ? Visibility.Visible : Visibility.Collapsed;
        // Direct connection (ADR-0039): offered whenever its rule is missing; the router port is the user's step.
        AllowDirectButton.Visibility = a.InternetFirewallRule == false && ServerIsLocal && System.IO.File.Exists(ServerExe) ? Visibility.Visible : Visibility.Collapsed;
        AllowRemoteButton.Visibility = vpn.Count > 0 && a.VpnFirewallRule == false && ServerIsLocal && System.IO.File.Exists(ServerExe) ? Visibility.Visible : Visibility.Collapsed;
    }

    private void CopyUrl_Click(object sender, RoutedEventArgs e)
    {
        if (sender is FrameworkElement { Tag: string url })
        {
            try
            {
                Clipboard.SetText(url);
                Status(Loc.T("access.copied"));
            }
            catch (System.Runtime.InteropServices.COMException)
            {
                // Another app holds the clipboard; the address stays selectable in the box.
            }
        }
    }

    private async void RefreshAccess_Click(object sender, RoutedEventArgs e) => await LoadAccess(true);

    private void NetworkSettings_Click(object sender, RoutedEventArgs e)
    {
        try
        {
            System.Diagnostics.Process.Start(new System.Diagnostics.ProcessStartInfo("ms-settings:network-status") { UseShellExecute = true });
        }
        catch (System.ComponentModel.Win32Exception ex)
        {
            Status(ex.Message);
        }
    }

    /// <summary>
    /// Runs "kbcloud-server firewall add --yes --port N" elevated, after an
    /// explicit confirmation. The rule is Private-profile and local-subnet only.
    /// </summary>
    private async void AllowAccess_Click(object sender, RoutedEventArgs e) =>
        await AddFirewallRule(AllowAccessButton, "admin.access.allow", "admin.access.allowConfirm", vpn: false);

    /// <summary>
    /// Same for "--vpn": the rule only accepts Tailscale's address ranges, so only
    /// the user's own tailnet devices reach the server; nothing is opened on the router.
    /// </summary>
    private async void AllowRemote_Click(object sender, RoutedEventArgs e) =>
        await AddFirewallRule(AllowRemoteButton, "admin.access.allowRemote", "admin.access.allowRemoteConfirm", vpn: true);

    /// <summary>
    /// Same for "--internet": any source, Private profile only, for a port the user forwards on
    /// their own router (ADR-0039). KB-CLOUD never touches the router.
    /// </summary>
    private async void AllowDirect_Click(object sender, RoutedEventArgs e) =>
        await AddFirewallRule(AllowDirectButton, "admin.access.allowDirect", "admin.access.allowDirectConfirm", vpn: false, internet: true);

    private async Task AddFirewallRule(System.Windows.Controls.Button button, string titleKey, string confirmKey, bool vpn, bool internet = false)
    {
        if (_access is null)
        {
            return;
        }
        var port = _access.Port.ToString(CultureInfo.InvariantCulture);
        var (choice, _) = PromptWindow.Ask(this, Loc.T(titleKey), Loc.T(confirmKey, ("port", port)), null,
            Loc.T(titleKey), Loc.T("common.cancel"));
        if (choice != 0)
        {
            return;
        }
        button.IsEnabled = false;
        try
        {
            var psi = new System.Diagnostics.ProcessStartInfo(ServerExe) { UseShellExecute = true, Verb = "runas", WindowStyle = System.Diagnostics.ProcessWindowStyle.Hidden };
            var mode = internet ? "--internet" : vpn ? "--vpn" : null;
            foreach (var arg in mode is null ? new[] { "firewall", "add", "--yes", "--port", port } : new[] { "firewall", "add", "--yes", mode, "--port", port })
            {
                psi.ArgumentList.Add(arg);
            }
            using var p = System.Diagnostics.Process.Start(psi);
            if (p is null)
            {
                return;
            }
            await p.WaitForExitAsync();
            Status(p.ExitCode == 0 ? Loc.T(internet ? "admin.access.directAdded" : "admin.access.allowDone", ("port", port))
                : Loc.T("admin.access.allowFailed", ("detail", "exit " + p.ExitCode.ToString(CultureInfo.InvariantCulture))));
        }
        catch (System.ComponentModel.Win32Exception ex) when (ex.NativeErrorCode == 1223)
        {
            Status(Loc.T("admin.access.allowCancelled")); // ERROR_CANCELLED: UAC declined
        }
        catch (System.ComponentModel.Win32Exception ex)
        {
            Status(Loc.T("admin.access.allowFailed", ("detail", ex.Message)));
        }
        finally
        {
            button.IsEnabled = true;
        }
        await LoadAccess(true);
    }

    private async Task RefreshMetrics()
    {
        if (Tabs.SelectedItem != DashboardTab || !IsVisible)
        {
            return;
        }
        await Guard(async () =>
        {
            var m = await _client.GetMetricsAsync();
            if (m is null)
            {
                return;
            }
            var na = Loc.T("common.unavailable");
            CpuText.Text = m.CpuPercent is double cpu ? cpu.ToString("0.#", CultureInfo.CurrentCulture) + " %" : na;
            CpuBar.Value = m.CpuPercent ?? 0;
            if (m.Memory is { } mem)
            {
                MemText.Text = Format.Bytes(mem.UsedBytes);
                MemTotal.Text = Loc.T("web.dashboard.ofTotal", ("total", Format.Bytes(mem.TotalBytes)));
                MemBar.Value = mem.TotalBytes > 0 ? 100.0 * mem.UsedBytes / mem.TotalBytes : 0;
            }
            else
            {
                MemText.Text = na;
                MemTotal.Text = "";
            }
            EngineText.Text = Format.Bytes(m.Process.ResidentBytes);
            DiskText.Text = m.DataDirDisk is { } d ? Format.Bytes(d.FreeBytes) : na;
            DiskTotal.Text = m.DataDirDisk is { } d2 ? Loc.T("web.dashboard.freeOf", ("total", Format.Bytes(d2.TotalBytes))) : "";
            UptimeText.Text = Format.Duration(m.ServerUptimeS);
            HostUptimeText.Text = Loc.T("web.dashboard.hostUptime", ("value", Format.Duration(m.HostUptimeS)));
            if (m.DataDirIO is { } io)
            {
                DiskReadText.Text = Loc.T("web.dashboard.diskRead", ("value", Format.Bytes((long)io.ReadBytesPerSec)));
                DiskWriteText.Text = Loc.T("web.dashboard.diskWrite", ("value", Format.Bytes((long)io.WriteBytesPerSec)));
                DiskBusyText.Text = io.BusyPercent is double b
                    ? Loc.T("web.dashboard.diskBusy", ("value", b.ToString("0", CultureInfo.CurrentCulture) + " %"))
                    : "";
                DiskBusyBar.Value = io.BusyPercent ?? 0;
                DiskBusyBar.Visibility = io.BusyPercent is null ? Visibility.Collapsed : Visibility.Visible;
            }
            else
            {
                DiskReadText.Text = na;
                DiskWriteText.Text = "";
                DiskBusyText.Text = "";
                DiskBusyBar.Visibility = Visibility.Collapsed;
            }
            if (m.Network is { } net)
            {
                NetRxText.Text = Loc.T("web.dashboard.networkRx", ("value", Format.Bytes((long)net.RxBytesPerSec)));
                NetTxText.Text = Loc.T("web.dashboard.networkTx", ("value", Format.Bytes((long)net.TxBytesPerSec)));
                NetAdaptersText.Text = Loc.T("web.dashboard.networkAdapters", ("count", net.Adapters.ToString(CultureInfo.CurrentCulture)));
            }
            else
            {
                NetRxText.Text = na;
                NetTxText.Text = "";
                NetAdaptersText.Text = "";
            }
        });
    }

    private async void Tabs_SelectionChanged(object sender, System.Windows.Controls.SelectionChangedEventArgs e)
    {
        if (e.Source != Tabs || !IsLoaded)
        {
            return;
        }
        if (Tabs.SelectedItem == DashboardTab)
        {
            await RefreshMetrics();
        }
        else if (Tabs.SelectedItem == FilesTab)
        {
            await Explorer.ShowAsync();
        }
        else if (Tabs.SelectedItem == StorageTab)
        {
            await LoadAreas();
        }
        else if (Tabs.SelectedItem == UsersTab)
        {
            await LoadUsers();
        }
        else if (Tabs.SelectedItem == SessionsTab)
        {
            await LoadSessions();
        }
        else if (Tabs.SelectedItem == ActivityTab)
        {
            _activity.Clear();
            await LoadActivity();
        }
    }

    private Task LoadAreas() => Guard(async () => AreasGrid.ItemsSource = await _client.GetAreasAsync());

    private async void CheckAreas_Click(object sender, RoutedEventArgs e) =>
        await Guard(async () =>
        {
            await _client.CheckAreasAsync();
            AreasGrid.ItemsSource = await _client.GetAreasAsync();
        }, "web.storage.checked");

    private async Task LoadUsers() => await Guard(async () =>
    {
        var users = await _client.GetUsersAsync();
        _usernames = users.ToDictionary(u => u.Id, u => u.Username);
        UsersGrid.ItemsSource = users;
    });

    private async void ToggleUser_Click(object sender, RoutedEventArgs e)
    {
        if (UsersGrid.SelectedItem is not User u || u.Id == _client.CurrentUser?.Id)
        {
            Status(Loc.T("admin.main.selectOtherUser"));
            return;
        }
        await Guard(async () =>
        {
            await _client.SetUserStatusAsync(u.Id, !u.IsActive);
            await LoadUsers();
        });
        Status(Loc.T("web.users.updated", ("name", u.Username)));
    }

    private async Task LoadSessions() => await Guard(async () =>
    {
        if (_usernames.Count == 0)
        {
            _usernames = (await _client.GetUsersAsync()).ToDictionary(u => u.Id, u => u.Username);
        }
        var list = await _client.GetAllSessionsAsync();
        SessionsGrid.ItemsSource = list.Select(s => new SessionRow(s, _usernames.GetValueOrDefault(s.UserId, s.UserId))).ToList();
    });

    private async void Revoke_Click(object sender, RoutedEventArgs e)
    {
        if (SessionsGrid.SelectedItem is not SessionRow row || row.Session.Current)
        {
            Status(Loc.T("admin.main.selectOtherSession"));
            return;
        }
        var ok = MessageBox.Show(this, Loc.T("web.sessions.confirmRevoke", ("device", row.Session.DeviceName)),
            Loc.T("admin.title"), MessageBoxButton.YesNo, MessageBoxImage.Question) == MessageBoxResult.Yes;
        if (ok)
        {
            await Guard(async () =>
            {
                await _client.RevokeSessionAsync(row.Session.Id);
                await LoadSessions();
            });
        }
    }

    private async Task LoadActivity() => await Guard(async () =>
    {
        if (_usernames.Count == 0)
        {
            _usernames = (await _client.GetUsersAsync()).ToDictionary(u => u.Id, u => u.Username);
        }
        long? before = _activity.Count > 0 ? _activity[^1].Entry.Id : null;
        var page = await _client.GetActivityAsync(100, before);
        _activity.AddRange(page.Select(a => new ActivityRow(a,
            _usernames.GetValueOrDefault(a.Actor ?? "", a.Actor ?? ""),
            _usernames.GetValueOrDefault(a.Target ?? "", a.Target ?? ""),
            Loc.T(a.Outcome == "success" ? "web.activity.success" : "web.activity.failure"))));
        ActivityGrid.ItemsSource = _activity.ToList();
        MoreButton.IsEnabled = page.Count == 100;
    });

    private async void MoreActivity_Click(object sender, RoutedEventArgs e) => await LoadActivity();

    private void OpenWeb_Click(object sender, RoutedEventArgs e) =>
        // The default browser verifies the certificate itself (the user compares the same fingerprint).
        Process.Start(new ProcessStartInfo(_profile.BaseUri) { UseShellExecute = true });

    /// <summary>Remote connectivity (pairing QR, public domain, diagnosis) lives in the web panel.</summary>
    private void OpenConnectivity_Click(object sender, RoutedEventArgs e) =>
        Process.Start(new ProcessStartInfo(_client.BaseUri + "#/connectivity") { UseShellExecute = true });

    private async void SignOut_Click(object sender, RoutedEventArgs e)
    {
        try
        {
            await _client.LogoutAsync();
        }
        catch (ApiException)
        {
            // Local tokens are cleared anyway.
        }
        BackToConnect(null);
    }

    private void BackToConnect(string? message)
    {
        if (_signingOut)
        {
            return;
        }
        foreach (var t in Explorer.Queue.Items)
        {
            Transfers.CancelItem(t);
        }
        _signingOut = true;
        _timer.Stop();
        _client.Dispose();
        App.ShowConnect();
        if (message is not null)
        {
            MessageBox.Show(message, Loc.T("admin.title"), MessageBoxButton.OK, MessageBoxImage.Information);
        }
        Close();
    }
}
