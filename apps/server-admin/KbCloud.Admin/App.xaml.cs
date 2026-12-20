using System.Globalization;
using System.Windows;
using KbCloud.Client;
using KbCloud.Wpf;

namespace KbCloud.Admin;

public partial class App : Application
{
    public static Settings Settings => KbHost.Settings;

    public static ITokenStore Tokens => KbHost.Tokens;

    protected override async void OnStartup(StartupEventArgs e)
    {
        base.OnStartup(e);
        Settings.AppName = "Admin";
        KbHost.Tokens = new DpapiTokenStore();
        KbHost.DeviceLabel = "KB-CLOUD Admin";
        KbHost.TitleKey = "admin.title";
        KbHost.RequireAdmin = true;
        KbHost.Setup = LaunchSetupElevated;
        KbHost.Connected = ShowMain;
        if (e.Args.Contains("--self-test"))
        {
            // --self-test [snapshot-dir]: optional folder for PNG renders of every window.
            var i = Array.IndexOf(e.Args, "--self-test");
            SelfTest(i + 1 < e.Args.Length && !e.Args[i + 1].StartsWith("--", StringComparison.Ordinal) ? e.Args[i + 1] : null);
            return;
        }
        KbHost.Settings = Settings.Load();
        Loc.Instance.Language = Settings.Language ?? Catalog.LanguageFor(CultureInfo.CurrentUICulture);

        if (e.Args.Contains("--setup"))
        {
            if (!IsElevated())
            {
                LaunchSetupElevated();
                Shutdown(0);
                return;
            }
            var setup = new SetupWindow();
            setup.Closed += (_, _) => Shutdown(0);
            setup.Show();
            return;
        }

        // Resume the last trusted server if a remembered session is still valid.
        if (Settings.Servers.FirstOrDefault() is { } last)
        {
            var client = new KbCloudClient(last.Endpoint, Tokens);
            try
            {
                if (client.HasStoredSession && await client.SelectBestAsync() is not null && await client.ResumeAsync() && client.CurrentUser?.IsAdmin == true)
                {
                    ShowMain(client, last);
                    return;
                }
            }
            catch (ApiException)
            {
                // Server offline or key changed: fall through to the connect window.
            }
            client.Dispose();
        }
        ShowConnect();
    }

    /// <summary>CI check on real Windows: builds every window (XAML parsing,
    /// resources, converters) in each language without showing them or using
    /// the network, then exits 0, or 1 with the error in %TEMP%.</summary>
    private void SelfTest(string? snapshotDir)
    {
        try
        {
            foreach (var lang in Catalog.Languages)
            {
                Loc.Instance.Language = lang;
                var connect = new ConnectWindow();
                _ = new SetupWindow();
                var endpoint = new ServerEndpoint(new Uri("https://127.0.0.1:1/"), new string('0', 64), Guid.Empty.ToString());
                using var client = new KbCloudClient(endpoint, new InMemoryTokenStore());
                var main = new MainWindow(client, new ServerProfile(Guid.Empty.ToString(), "self-test", endpoint.BaseUri.ToString(), endpoint.SpkiSha256, "test"));
                if (string.IsNullOrEmpty(connect.Title) || string.IsNullOrEmpty(main.Title) || connect.Title == "admin.title")
                {
                    throw new InvalidOperationException("window title not translated in " + lang);
                }
                if (snapshotDir is not null)
                {
                    Snapshots.Save(connect, snapshotDir, $"{lang}-connect");
                    main.ShowAccess(new LanAccess(8443, true, [new LanAddress("Wi-Fi", "192.168.1.110", "https://192.168.1.110:8443/", new NetworkProfile("Casa", "public"))], false,
                        [new LanAddress("Tailscale", "100.101.102.5", "https://100.101.102.5:8443/", null)], false));
                    main.ShowUpdateForSnapshot();
                    Snapshots.Save(main, snapshotDir, $"{lang}-main");
                    main.Tabs.SelectedItem = main.FilesTab;
                    main.Explorer.ShowSampleForSnapshot();
                    Snapshots.Save(main, snapshotDir, $"{lang}-files");
                    main.Explorer.Queue.Items.Clear(); // the sample "sending" row would make Closing ask for confirmation
                    for (var page = 0; page < 5; page++)
                    {
                        var setup = new SetupWindow();
                        setup.ShowPageForSnapshot(page);
                        Snapshots.Save(setup, snapshotDir, $"{lang}-setup-{page}");
                    }
                }
            }
            Shutdown(0);
        }
        catch (Exception ex) when (ex is not OutOfMemoryException)
        {
            System.IO.File.WriteAllText(System.IO.Path.Combine(System.IO.Path.GetTempPath(), "kbcloud-admin-selftest.log"), ex.ToString());
            Shutdown(1);
        }
    }

    /// <summary>The wizard installs a service and ACLs: relaunch with --setup through UAC.</summary>
    public static void LaunchSetupElevated()
    {
        try
        {
            System.Diagnostics.Process.Start(new System.Diagnostics.ProcessStartInfo(Environment.ProcessPath!, "--setup") { UseShellExecute = true, Verb = "runas" });
        }
        catch (System.ComponentModel.Win32Exception)
        {
            // The user declined the UAC prompt.
        }
    }

    private static bool IsElevated()
    {
        using var id = System.Security.Principal.WindowsIdentity.GetCurrent();
        return new System.Security.Principal.WindowsPrincipal(id).IsInRole(System.Security.Principal.WindowsBuiltInRole.Administrator);
    }

    public static void ShowConnect()
    {
        var w = new ConnectWindow();
        w.Closed += (_, _) => { if (Current.Windows.Count == 0) { Current.Shutdown(); } };
        w.Show();
    }

    public static void ShowMain(KbCloudClient client, ServerProfile profile)
    {
        var w = new MainWindow(client, profile);
        w.Closed += (_, _) => { if (Current.Windows.Count == 0) { Current.Shutdown(); } };
        w.Show();
    }
}
