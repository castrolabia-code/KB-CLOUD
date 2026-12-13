using System.Globalization;
using System.Windows;
using KbCloud.Client;

namespace KbCloud.Admin;

public partial class App : Application
{
    public static Settings Settings { get; private set; } = new();

    public static ITokenStore Tokens { get; } = new DpapiTokenStore();

    protected override async void OnStartup(StartupEventArgs e)
    {
        base.OnStartup(e);
        if (e.Args.Contains("--self-test"))
        {
            // --self-test [snapshot-dir]: optional folder for PNG renders of every window.
            var i = Array.IndexOf(e.Args, "--self-test");
            SelfTest(i + 1 < e.Args.Length && !e.Args[i + 1].StartsWith("--", StringComparison.Ordinal) ? e.Args[i + 1] : null);
            return;
        }
        Settings = Settings.Load();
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
            var client = new KbCloudClient(new ServerEndpoint(new Uri(last.BaseUri), last.SpkiSha256, last.ServerId), Tokens);
            try
            {
                if (client.HasStoredSession && await client.ResumeAsync() && client.CurrentUser?.IsAdmin == true)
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
    /// <summary>
    /// Renders a window's client area (window background + content) to PNG without showing it,
    /// so no Loaded handler runs and nothing touches the network. Used by the CI to look at the UI.
    /// </summary>
    private static void Snapshot(Window w, string dir, string name)
    {
        var content = (FrameworkElement)w.Content;
        var width = double.IsNaN(w.Width) ? 800 : w.Width - 16;
        var height = double.IsNaN(w.Height) ? double.PositiveInfinity : w.Height - 39;
        content.Measure(new Size(width, height));
        var h = Math.Ceiling(double.IsInfinity(height) ? content.DesiredSize.Height : height);
        content.Arrange(new Rect(0, 0, width, h));
        content.UpdateLayout();
        var bmp = new System.Windows.Media.Imaging.RenderTargetBitmap((int)width, (int)h, 96, 96, System.Windows.Media.PixelFormats.Pbgra32);
        var bg = new System.Windows.Media.DrawingVisual();
        using (var dc = bg.RenderOpen())
        {
            // What Windows paints behind the content: the window's own background.
            dc.DrawRectangle(w.Background ?? System.Windows.SystemColors.WindowBrush, null, new Rect(0, 0, width, h));
        }
        bmp.Render(bg);
        bmp.Render(content);
        var png = new System.Windows.Media.Imaging.PngBitmapEncoder();
        png.Frames.Add(System.Windows.Media.Imaging.BitmapFrame.Create(bmp));
        System.IO.Directory.CreateDirectory(dir);
        using var f = System.IO.File.Create(System.IO.Path.Combine(dir, name + ".png"));
        png.Save(f);
    }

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
                    Snapshot(connect, snapshotDir, $"{lang}-connect");
                    main.ShowAccess(new LanAccess(8443, true, [new LanAddress("Wi-Fi", "192.168.1.110", "https://192.168.1.110:8443/", new NetworkProfile("Casa", "public"))], false));
                    Snapshot(main, snapshotDir, $"{lang}-main");
                    main.Tabs.SelectedItem = main.FilesTab;
                    main.Explorer.ShowSampleForSnapshot();
                    Snapshot(main, snapshotDir, $"{lang}-files");
                    main.Explorer.Queue.Items.Clear(); // the sample "sending" row would make Closing ask for confirmation
                    for (var page = 0; page < 5; page++)
                    {
                        var setup = new SetupWindow();
                        setup.ShowPageForSnapshot(page);
                        Snapshot(setup, snapshotDir, $"{lang}-setup-{page}");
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
