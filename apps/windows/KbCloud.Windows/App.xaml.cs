using System.Globalization;
using System.Threading;
using System.Windows;
using System.Windows.Media.Imaging;
using KbCloud.Client;
using KbCloud.Wpf;

namespace KbCloud.Windows;

public partial class App : Application
{
    private const string InstanceName = @"Local\CastroLabs.KbCloud.Client";
    private static Mutex? _single; // process lifetime, released in OnExit
    private static EventWaitHandle? _showSignal;

    public static Tray? Tray { get; private set; }

    /// <summary>Set while quitting on purpose, so closing the main window does not hide it to the tray.</summary>
    public static bool Exiting { get; private set; }

    private static readonly Lazy<BitmapFrame?> Icon = new(() =>
    {
        try
        {
            return BitmapFrame.Create(new Uri("pack://application:,,,/KbCloud;component/Assets/kb-cloud.ico"));
        }
        catch (Exception ex) when (ex is System.IO.FileFormatException or System.IO.IOException or NotSupportedException)
        {
            return null; // a missing window icon must never stop the app
        }
    });

    public static BitmapFrame? AppIcon => Icon.Value;

    protected override async void OnStartup(StartupEventArgs e)
    {
        base.OnStartup(e);
        Settings.AppName = "Client";
        KbHost.DeviceLabel = "KB-CLOUD Windows";
        KbHost.TitleKey = "client.title";
        KbHost.RequireAdmin = false;
        KbHost.Setup = null;
        KbHost.Connected = ShowMain;

        if (e.Args.Contains("--self-test"))
        {
            var i = Array.IndexOf(e.Args, "--self-test");
            SelfTest(i + 1 < e.Args.Length && !e.Args[i + 1].StartsWith("--", StringComparison.Ordinal) ? e.Args[i + 1] : null);
            return;
        }

        // One client per Windows session: a second launch brings the first one to the front.
        _single = new Mutex(true, InstanceName, out var first);
        _showSignal = new EventWaitHandle(false, EventResetMode.AutoReset, InstanceName + ".Show");
        if (!first)
        {
            _showSignal.Set();
            Shutdown(0);
            return;
        }
        var listener = new Thread(() =>
        {
            try
            {
                while (_showSignal.WaitOne())
                {
                    Dispatcher.BeginInvoke(ShowFront);
                }
            }
            catch (ObjectDisposedException)
            {
                // The app is exiting.
            }
        }) { IsBackground = true, Name = "single-instance" };
        listener.Start();

        KbHost.Tokens = new DpapiTokenStore();
        KbHost.Settings = Settings.Load();
        Loc.Instance.Language = KbHost.Settings.Language ?? Catalog.LanguageFor(CultureInfo.CurrentUICulture);
        Tray = new Tray(ShowFront, Quit);
        await StartWithLastServer();
    }

    protected override void OnExit(ExitEventArgs e)
    {
        Tray?.Dispose();
        _single?.Dispose();
        _showSignal?.Dispose();
        base.OnExit(e);
    }

    /// <summary>Resumes the first remembered server if its session is still valid; otherwise asks to connect.</summary>
    public static async Task StartWithLastServer()
    {
        Switching = true;
        try
        {
            await OpenLastServer();
        }
        finally
        {
            Switching = false;
        }
    }

    private static async Task OpenLastServer()
    {
        if (KbHost.Settings.Servers.FirstOrDefault() is { } last)
        {
            var client = new KbCloudClient(last.Endpoint, KbHost.Tokens);
            try
            {
                if (client.HasStoredSession && await client.SelectBestAsync() is not null && await client.ResumeAsync())
                {
                    ShowMain(client, last);
                    return;
                }
            }
            catch (ApiException)
            {
                // Server offline or key changed: the connect window explains it.
            }
            client.Dispose();
        }
        ShowConnect(newServer: false);
    }

    public static void ShowConnect(bool newServer)
    {
        var w = new ConnectWindow { Icon = AppIcon };
        if (newServer)
        {
            w.PrepareNewServer();
        }
        w.Closed += (_, _) => ShutdownIfNothingLeft();
        w.Show();
    }

    public static void ShowMain(KbCloudClient client, ServerProfile profile)
    {
        var old = Current.Windows.OfType<MainWindow>().ToList();
        var w = new MainWindow(client, profile);
        w.Closed += (_, _) => ShutdownIfNothingLeft();
        w.Show();
        foreach (var o in old)
        {
            o.Leave();
        }
    }

    /// <summary>Set while one window replaces another (switching server, signing out).</summary>
    public static bool Switching { get; set; }

    /// <summary>With no window left (hidden ones count) there is no reason to stay in the tray.
    /// Checked once the dispatcher is idle, so a window that is being replaced does not end the app.</summary>
    private static void ShutdownIfNothingLeft() =>
        Current.Dispatcher.BeginInvoke(() =>
        {
            if (Current.Windows.Count == 0 && !Switching)
            {
                Current.Shutdown();
            }
        }, System.Windows.Threading.DispatcherPriority.ApplicationIdle);

    private static void ShowFront()
    {
        var w = Current.Windows.OfType<Window>().FirstOrDefault();
        if (w is null)
        {
            ShowConnect(newServer: false);
            return;
        }
        w.Show();
        if (w.WindowState == WindowState.Minimized)
        {
            w.WindowState = WindowState.Normal;
        }
        w.Activate();
    }

    /// <summary>Closes the app for good (tray included), asking first if files are moving.</summary>
    public static bool QuitNow()
    {
        var main = Current.Windows.OfType<MainWindow>().FirstOrDefault();
        if (main is not null && !main.ConfirmStop())
        {
            return false;
        }
        Exiting = true;
        Current.Shutdown();
        return true;
    }

    private static void Quit()
    {
        var main = Current.Windows.OfType<MainWindow>().FirstOrDefault();
        if (main is not null && !main.ConfirmStop())
        {
            return;
        }
        Exiting = true;
        Current.Shutdown();
    }

    /// <summary>CI check on real Windows: builds the windows in every language and renders them to PNG.</summary>
    private void SelfTest(string? snapshotDir)
    {
        try
        {
            KbHost.Settings = new Settings();
            foreach (var lang in Catalog.Languages)
            {
                Loc.Instance.Language = lang;
                var connect = new ConnectWindow { Icon = AppIcon };
                var endpoint = new ServerEndpoint(new Uri("https://127.0.0.1:1/"), new string('0', 64), Guid.Empty.ToString());
                using var client = new KbCloudClient(endpoint, new InMemoryTokenStore());
                var profile = new ServerProfile(Guid.Empty.ToString(), "Casa Castro", "https://192.168.1.110:8443/", endpoint.SpkiSha256, "ana");
                KbHost.Settings.Servers = [profile, new ServerProfile(Guid.NewGuid().ToString(), "Casa de la abuela", "https://192.168.0.20:8443/", endpoint.SpkiSha256, "ana")];
                var main = new MainWindow(client, profile);
                if (connect.Title == "client.title" || string.IsNullOrEmpty(main.Title) || main.Title == "client.title")
                {
                    throw new InvalidOperationException("window title not translated in " + lang);
                }
                if (snapshotDir is not null)
                {
                    Snapshots.Save(connect, snapshotDir, $"client-{lang}-connect");
                    main.Explorer.ShowSampleForSnapshot();
                    main.ShowUpdateForSnapshot();
                    Snapshots.Save(main, snapshotDir, $"client-{lang}-main");
                    var sync = main.SyncWindowForSnapshot();
                    Snapshots.Save(sync, snapshotDir, $"client-{lang}-sync");
                    sync.Close();
                    var drive = main.DriveWindowForSnapshot();
                    Snapshots.Save(drive, snapshotDir, $"client-{lang}-drive");
                    drive.Close();
                    main.Explorer.Queue.Items.Clear();
                }
                main.Leave();
            }
            Shutdown(0);
        }
        catch (Exception ex) when (ex is not OutOfMemoryException)
        {
            System.IO.File.WriteAllText(System.IO.Path.Combine(System.IO.Path.GetTempPath(), "kbcloud-client-selftest.log"), ex.ToString());
            Shutdown(1);
        }
    }
}
