using System.Windows;
using KbCloud.Client;

namespace KbCloud.Wpf;

public partial class ConnectWindow : Window
{
    private static readonly Dictionary<string, string> LanguageNames = new() { ["es"] = "Español", ["en"] = "English", ["pt"] = "Português" };
    private ProbeResult? _probe;
    private ServerProfile? _known;

    public ConnectWindow()
    {
        InitializeComponent();
        SetupButton.Visibility = KbHost.Setup is null ? Visibility.Collapsed : Visibility.Visible;
        ApplyTitle();
        foreach (var (code, name) in LanguageNames)
        {
            LanguageBox.Items.Add(new KeyValuePair<string, string>(code, name));
        }
        LanguageBox.DisplayMemberPath = "Value";
        LanguageBox.SelectedIndex = Catalog.Languages.ToList().IndexOf(Loc.Instance.Language);

        if (KbHost.Settings.Servers.FirstOrDefault() is { } last)
        {
            Address.Text = last.BaseUri.TrimEnd('/');
            Username.Text = last.Username;
        }
    }

    /// <summary>"Add a server": start from an empty address instead of the last server.</summary>
    public void PrepareNewServer()
    {
        Address.Text = "https://";
        Username.Text = "";
        Address.Focus();
        Address.CaretIndex = Address.Text.Length;
    }

    private void ApplyTitle() => Title = AppTitle.Text = Loc.T(KbHost.TitleKey);

    private void ShowError(string? text)
    {
        ErrorText.Text = text ?? "";
        ErrorText.Visibility = string.IsNullOrEmpty(text) ? Visibility.Collapsed : Visibility.Visible;
    }

    private void ShowStep(UIElement step)
    {
        foreach (var s in new UIElement[] { StepAddress, StepTrust, StepLogin })
        {
            s.Visibility = s == step ? Visibility.Visible : Visibility.Collapsed;
        }
    }

    private async void Probe_Click(object sender, RoutedEventArgs e)
    {
        ShowError(null);
        var text = Address.Text.Trim();
        if (!text.Contains("://", StringComparison.Ordinal))
        {
            text = "https://" + text;
        }
        if (!Uri.TryCreate(text, UriKind.Absolute, out var uri) || uri.Scheme != Uri.UriSchemeHttps)
        {
            ShowError(Loc.T("admin.connect.invalidAddress"));
            return;
        }
        ProbeButton.IsEnabled = false;
        try
        {
            _probe = await KbCloudClient.ProbeAsync(uri);
            _known = KbHost.Settings.Servers.FirstOrDefault(s => s.ServerId == _probe.Info.ServerId);
            if (_known is not null && !Fingerprint.Matches(_known.SpkiSha256, _probe.ObservedSpkiSha256))
            {
                // Same server id, different key: possible impersonation. Never continue silently.
                ShowError(Loc.T("admin.connect.keyChanged"));
                _known = null;
            }
            if (_known is not null)
            {
                GoToLogin();
                return;
            }
            ServerName.Text = _probe.Info.ServerName;
            FingerprintText.Text = Fingerprint.Format(_probe.ObservedSpkiSha256);
            ShowStep(StepTrust);
        }
        catch (ApiException ex)
        {
            ShowError(Loc.Error(ex));
        }
        finally
        {
            ProbeButton.IsEnabled = true;
        }
    }

    private void Setup_Click(object sender, RoutedEventArgs e) => KbHost.Setup?.Invoke();

    private void Trust_Click(object sender, RoutedEventArgs e) => GoToLogin();

    private void GoToLogin()
    {
        LoginServer.Text = $"{_probe!.Info.ServerName} — {_probe.BaseUri}";
        ShowStep(StepLogin);
        (string.IsNullOrEmpty(Username.Text) ? (UIElement)Username : Password).Focus();
    }

    private void Back_Click(object sender, RoutedEventArgs e)
    {
        ShowError(null);
        CodePanel.Visibility = Visibility.Collapsed;
        ShowStep(StepAddress);
    }

    private async void Login_Click(object sender, RoutedEventArgs e)
    {
        if (_probe is null)
        {
            return;
        }
        ShowError(null);
        LoginButton.IsEnabled = false;
        var endpoint = new ServerEndpoint(_probe.BaseUri, _probe.ObservedSpkiSha256, _probe.Info.ServerId);
        var client = new KbCloudClient(endpoint, KbHost.Tokens);
        try
        {
            var code = CodePanel.Visibility == Visibility.Visible ? Code.Text : null;
            var device = $"{Environment.MachineName} · {KbHost.DeviceLabel}";
            var user = await client.LoginAsync(Username.Text.Trim(), Password.Password, device[..Math.Min(64, device.Length)],
                totpCode: UseRecovery.IsChecked == true ? null : code,
                recoveryCode: UseRecovery.IsChecked == true ? code : null,
                remember: Remember.IsChecked == true);
            Password.Clear();
            if (KbHost.RequireAdmin && !user.IsAdmin)
            {
                await client.LogoutAsync();
                client.Dispose();
                ShowError(Loc.Error("forbidden"));
                return;
            }
            var profile = new ServerProfile(_probe.Info.ServerId, _probe.Info.ServerName, _probe.BaseUri.ToString(), _probe.ObservedSpkiSha256, user.Username);
            KbHost.Settings.Remember(profile);
            KbHost.Connected?.Invoke(client, profile);
            Close();
        }
        catch (ApiException ex) when (ex.Code == "auth.totp_required")
        {
            client.Dispose();
            CodePanel.Visibility = Visibility.Visible;
            Code.Focus();
        }
        catch (ApiException ex)
        {
            client.Dispose();
            ShowError(Loc.Error(ex));
        }
        finally
        {
            LoginButton.IsEnabled = true;
        }
    }

    private void Language_Changed(object sender, System.Windows.Controls.SelectionChangedEventArgs e)
    {
        if (LanguageBox.SelectedItem is KeyValuePair<string, string> kv && kv.Key != Loc.Instance.Language)
        {
            Loc.Instance.Language = kv.Key;
            ApplyTitle();
            KbHost.Settings.Language = kv.Key;
            KbHost.Settings.Save();
        }
    }
}
