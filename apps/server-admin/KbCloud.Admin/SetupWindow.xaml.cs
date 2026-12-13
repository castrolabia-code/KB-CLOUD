using System.Diagnostics;
using System.IO;
using System.Windows;
using KbCloud.Client;
using KbCloud.Wpf;
using Microsoft.Win32;

namespace KbCloud.Admin;

public sealed record DiagRow(string Title, string Status, string Detail);

/// <summary>
/// First-run wizard (elevated). It drives kbcloud-server's own commands in the
/// order a console installation uses: diagnose → init → service install →
/// storage add → firewall (only with consent) → service start. It never creates
/// or formats storage roots and never touches an existing installation.
/// </summary>
public partial class SetupWindow : Window
{
    private static readonly string[] Profiles = ["eco", "balanced", "performance"];
    private readonly UIElement[] _pages;
    private int _page;
    private bool _existing;
    private bool _finished;

    public SetupWindow()
    {
        InitializeComponent();
        _pages = [PageWelcome, PageDiag, PageServer, PageStorage, PageRun];
        foreach (var (code, name) in new[] { ("es", "Español"), ("en", "English"), ("pt", "Português") })
        {
            LanguageBox.Items.Add(new KeyValuePair<string, string>(code, name));
        }
        LanguageBox.DisplayMemberPath = "Value";
        LanguageBox.SelectedIndex = Catalog.Languages.ToList().IndexOf(Loc.Instance.Language);

        var nextToMe = Path.Combine(AppContext.BaseDirectory, "kbcloud-server.exe");
        var programFiles = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), "KB-CLOUD", "kbcloud-server.exe");
        ExePath.Text = File.Exists(nextToMe) ? nextToMe : programFiles;
        DataDir.Text = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.CommonApplicationData), "KB-CLOUD");
        ServerName.Text = Environment.MachineName;
        RefreshLists();
        Show(0);
    }

    private void RefreshLists()
    {
        var p = ProfileBox.SelectedIndex;
        ProfileBox.Items.Clear();
        foreach (var x in Profiles)
        {
            ProfileBox.Items.Add(Loc.T("setup.profiles." + x));
        }
        ProfileBox.SelectedIndex = p < 0 ? 0 : p;
        var k = KindBox.SelectedIndex;
        KindBox.Items.Clear();
        foreach (var x in KbKinds)
        {
            KindBox.Items.Add(Loc.T("storage.kind." + x));
        }
        KindBox.SelectedIndex = k < 0 ? Array.IndexOf(KbKinds, "folder") : k;
    }

    private static readonly string[] KbKinds = ["internal_ssd", "internal_hdd", "external_ssd", "external_hdd", "usb", "folder"];

    private ServerCli Cli => new(ExePath.Text.Trim());

    private int PortValue => int.TryParse(Port.Text.Trim(), out var p) && p is > 0 and < 65536 ? p : 0;

    private void Show(int page)
    {
        _page = page;
        for (var i = 0; i < _pages.Length; i++)
        {
            _pages[i].Visibility = i == page ? Visibility.Visible : Visibility.Collapsed;
        }
        StepTitle.Text = Loc.T("setup.steps." + page) + $"  ({page + 1}/{_pages.Length})";
        BackButton.IsEnabled = page > 0 && page < 4;
        NextButton.Content = Loc.T(page == 3 ? "setup.install" : page == 4 ? "common.close" : "setup.next");
        Error(null);
    }

    /// <summary>Self-test only: shows a page without running its logic.</summary>
    internal void ShowPageForSnapshot(int page) => Show(page);

    private void Error(string? text)
    {
        ErrorText.Text = text ?? "";
        ErrorText.Visibility = string.IsNullOrEmpty(text) ? Visibility.Collapsed : Visibility.Visible;
    }

    private void Back_Click(object sender, RoutedEventArgs e) => Show(Math.Max(0, _page - 1));

    private async void Next_Click(object sender, RoutedEventArgs e)
    {
        NextButton.IsEnabled = false;
        try
        {
            switch (_page)
            {
                case 0:
                    if (!File.Exists(ExePath.Text.Trim()))
                    {
                        Error(Loc.T("setup.exeMissing"));
                        return;
                    }
                    Show(1);
                    await RunDiagnostics();
                    break;
                case 1:
                    if (await RunDiagnostics())
                    {
                        ExistingNote.Visibility = _existing ? Visibility.Visible : Visibility.Collapsed;
                        NewServerFields.Visibility = _existing ? Visibility.Collapsed : Visibility.Visible;
                        Show(2);
                    }
                    break;
                case 2:
                    if (ValidateServer())
                    {
                        Show(3);
                    }
                    break;
                case 3:
                    if (ValidateStorage())
                    {
                        Show(4);
                        await Install();
                    }
                    break;
                default:
                    Close();
                    break;
            }
        }
        finally
        {
            NextButton.IsEnabled = !(_page == 4 && !_finished);
        }
    }

    private async void Recheck_Click(object sender, RoutedEventArgs e) => await RunDiagnostics();

    /// <returns>true when nothing blocks the installation.</returns>
    private async Task<bool> RunDiagnostics()
    {
        if (PortValue == 0)
        {
            Error(Loc.T("setup.invalidPort"));
            return false;
        }
        try
        {
            var results = await Cli.DiagnoseAsync(DataDir.Text.Trim(), PortValue);
            _existing = results.Any(r => r.Id == "datadir.initialized" && r.Status == "info");
            DiagGrid.ItemsSource = results.Select(r => new DiagRow(Loc.T("setup.checks." + r.Id), Loc.T("diag." + r.Status),
                string.IsNullOrEmpty(r.Hint) ? r.Message : r.Message + " — " + r.Hint)).ToList();
            var failed = results.Where(r => r.IsFailure).ToList();
            DiagSummary.Text = failed.Count == 0 ? Loc.T("setup.diagOk") : Loc.T("setup.diagFail");
            DiagSummary.Foreground = (System.Windows.Media.Brush)FindResource(failed.Count == 0 ? "Success" : "Danger");
            return failed.Count == 0;
        }
        catch (Exception ex) when (ex is InvalidOperationException or System.ComponentModel.Win32Exception)
        {
            Error(Loc.T("setup.exeMissing"));
            return false;
        }
    }

    private bool ValidateServer()
    {
        if (_existing)
        {
            return true;
        }
        if (string.IsNullOrWhiteSpace(ServerName.Text) || string.IsNullOrWhiteSpace(AdminUser.Text))
        {
            Error(Loc.T("setup.required"));
            return false;
        }
        if (AdminPassword.Password != AdminPassword2.Password)
        {
            Error(Loc.T("web.account.mismatch"));
            return false;
        }
        if (AdminPassword.Password.Length < 10)
        {
            Error(Loc.Error("auth.password_too_short"));
            return false;
        }
        return true;
    }

    private bool ValidateStorage()
    {
        var path = StoragePath.Text.Trim();
        if (path.Length == 0)
        {
            return true; // optional
        }
        if (!Directory.Exists(path))
        {
            // Storage roots are never created by KB-CLOUD.
            Error(Loc.Error("storage.not_directory"));
            return false;
        }
        if (string.IsNullOrWhiteSpace(StorageName.Text))
        {
            StorageName.Text = new DirectoryInfo(path).Name;
        }
        return true;
    }

    private void Log(string key, bool ok, string? detail = null)
    {
        var mark = ok ? "✓" : "✗";
        RunLog.Items.Add($"{mark}  {Loc.T(key)}" + (string.IsNullOrWhiteSpace(detail) ? "" : $"\n     {detail.Trim()}"));
        RunLog.ScrollIntoView(RunLog.Items[^1]);
    }

    /// <summary>Where the service runs from: the service account cannot read user profiles (e.g. Downloads).</summary>
    private static string InstalledExePath =>
        Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), "KB-CLOUD", "kbcloud-server.exe");

    /// <summary>
    /// Copies kbcloud-server.exe to Program Files (stopping a running service first, as an update would)
    /// and returns the CLI for the installed copy, or null on failure.
    /// </summary>
    private async Task<ServerCli?> CopyToProgramFiles()
    {
        var source = Path.GetFullPath(ExePath.Text.Trim());
        var target = InstalledExePath;
        if (string.Equals(source, target, StringComparison.OrdinalIgnoreCase))
        {
            return new ServerCli(target);
        }
        if (File.Exists(target))
        {
            await new ServerCli(target).ServiceStopAsync(); // "not installed" is fine here
        }
        string? error = null;
        for (var attempt = 0; attempt < 10; attempt++)
        {
            try
            {
                Directory.CreateDirectory(Path.GetDirectoryName(target)!);
                File.Copy(source, target, overwrite: true);
                Log("setup.run.copy", true, target);
                return new ServerCli(target);
            }
            catch (IOException ex)
            {
                error = ex.Message; // the old process may still be releasing the file
                await Task.Delay(1000);
            }
            catch (UnauthorizedAccessException ex)
            {
                error = ex.Message;
                break;
            }
        }
        Log("setup.run.copy", false, error);
        return null;
    }

    private async Task Install()
    {
        var dir = DataDir.Text.Trim();

        async Task<bool> Step(string key, Func<Task<CliResult>> run)
        {
            var r = await run();
            Log(key, r.Ok, r.Ok ? null : r.Error);
            return r.Ok;
        }

        var installed = await CopyToProgramFiles();
        var ok = installed is not null;
        var cli = installed ?? Cli;
        if (ok && !_existing)
        {
            var password = AdminPassword.Password;
            AdminPassword.Clear();
            AdminPassword2.Clear();
            ok = await Step("setup.run.init", () => cli.InitAsync(dir, ServerName.Text.Trim(), PortValue, Loc.Instance.Language,
                Profiles[Math.Max(0, ProfileBox.SelectedIndex)], AdminUser.Text.Trim(), password));
        }
        else if (ok)
        {
            Log("setup.run.keep", true);
        }

        if (ok)
        {
            var status = await cli.ServiceStatusAsync();
            ok = status.Output.Contains("not installed", StringComparison.Ordinal)
                ? await Step("setup.run.service", () => cli.ServiceInstallAsync(dir))
                : LogAndReturn("setup.run.serviceExists");
        }
        if (ok && StoragePath.Text.Trim().Length > 0)
        {
            // A storage failure is reported but does not undo the installation.
            await Step("setup.run.storage", () => cli.StorageAddAsync(dir, StorageName.Text.Trim(), StoragePath.Text.Trim(), KbKinds[Math.Max(0, KindBox.SelectedIndex)]));
        }
        if (ok && Firewall.IsChecked == true)
        {
            await Step("setup.run.firewall", () => cli.FirewallAddAsync(dir));
        }
        if (ok)
        {
            ok = await Step("setup.run.start", () => cli.ServiceStartAsync());
        }
        if (ok)
        {
            DoneUrl.Text = $"https://127.0.0.1:{(_existing ? ConfiguredPort(dir) : PortValue).ToString(System.Globalization.CultureInfo.InvariantCulture)}/";
            DoneFingerprint.Text = await cli.FingerprintAsync(dir) ?? Loc.T("common.unavailable");
            DonePanel.Visibility = Visibility.Visible;
        }
        else
        {
            Error(Loc.T("setup.failed"));
        }
        _finished = true;
        NextButton.IsEnabled = true;
        BackButton.IsEnabled = !ok;
    }

    /// <summary>Port of an existing installation, read from its config.json.</summary>
    private int ConfiguredPort(string dir)
    {
        try
        {
            using var doc = System.Text.Json.JsonDocument.Parse(File.ReadAllText(Path.Combine(dir, "config.json")));
            return doc.RootElement.GetProperty("port").GetInt32();
        }
        catch (Exception ex) when (ex is IOException or UnauthorizedAccessException or System.Text.Json.JsonException or KeyNotFoundException or InvalidOperationException)
        {
            return PortValue;
        }
    }

    private bool LogAndReturn(string key)
    {
        Log(key, true);
        return true;
    }

    private void BrowseExe_Click(object sender, RoutedEventArgs e)
    {
        var d = new OpenFileDialog { Filter = "kbcloud-server.exe|kbcloud-server.exe", CheckFileExists = true };
        if (d.ShowDialog(this) == true)
        {
            ExePath.Text = d.FileName;
        }
    }

    private void BrowseFolder_Click(object sender, RoutedEventArgs e)
    {
        var d = new OpenFolderDialog { Multiselect = false };
        if (d.ShowDialog(this) == true)
        {
            StoragePath.Text = d.FolderName;
        }
    }

    private void OpenPanel_Click(object sender, RoutedEventArgs e)
    {
        if (DoneUrl.Text.StartsWith("https://", StringComparison.Ordinal))
        {
            Process.Start(new ProcessStartInfo(DoneUrl.Text) { UseShellExecute = true });
        }
    }

    private void OpenAdmin_Click(object sender, RoutedEventArgs e)
    {
        // Relaunch without elevation is not possible from an elevated process in a
        // supported way; the admin app does not need it, so ask the user to open it.
        MessageBox.Show(this, Loc.T("setup.openAdminHint"), Loc.T("setup.title"), MessageBoxButton.OK, MessageBoxImage.Information);
    }

    private void Language_Changed(object sender, System.Windows.Controls.SelectionChangedEventArgs e)
    {
        if (LanguageBox.SelectedItem is KeyValuePair<string, string> kv && kv.Key != Loc.Instance.Language)
        {
            Loc.Instance.Language = kv.Key;
            RefreshLists();
            Show(_page);
        }
    }
}
