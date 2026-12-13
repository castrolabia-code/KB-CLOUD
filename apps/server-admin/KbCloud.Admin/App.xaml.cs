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
            SelfTest();
            return;
        }
        Settings = Settings.Load();
        Loc.Instance.Language = Settings.Language ?? Catalog.LanguageFor(CultureInfo.CurrentUICulture);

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
    private void SelfTest()
    {
        try
        {
            foreach (var lang in Catalog.Languages)
            {
                Loc.Instance.Language = lang;
                var connect = new ConnectWindow();
                var endpoint = new ServerEndpoint(new Uri("https://127.0.0.1:1/"), new string('0', 64), Guid.Empty.ToString());
                using var client = new KbCloudClient(endpoint, new InMemoryTokenStore());
                var main = new MainWindow(client, new ServerProfile(Guid.Empty.ToString(), "self-test", endpoint.BaseUri.ToString(), endpoint.SpkiSha256, "test"));
                if (string.IsNullOrEmpty(connect.Title) || string.IsNullOrEmpty(main.Title) || connect.Title == "admin.title")
                {
                    throw new InvalidOperationException("window title not translated in " + lang);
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
