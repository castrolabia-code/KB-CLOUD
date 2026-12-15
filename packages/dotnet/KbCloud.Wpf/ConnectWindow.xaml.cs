using System.Windows;
using KbCloud.Client;

namespace KbCloud.Wpf;

public partial class ConnectWindow : Window
{
    private static readonly Dictionary<string, string> LanguageNames = new() { ["es"] = "Español", ["en"] = "English", ["pt"] = "Português" };
    private ProbeResult? _probe;
    private ServerProfile? _known;
    /// <summary>Further addresses of the same server that proved its key (from a pairing link).</summary>
    private List<Uri> _alt = [];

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
        _alt = [];
        if (PairingLink.Parse(text) is { } link)
        {
            await PairAsync(link);
            return;
        }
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
            AfterProbe();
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

    private void AfterProbe()
    {
        _known = KbHost.Settings.Servers.FirstOrDefault(s => s.ServerId == _probe!.Info.ServerId);
        if (_known is not null && !Fingerprint.Matches(_known.SpkiSha256, _probe!.ObservedSpkiSha256))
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
        ServerName.Text = _probe!.Info.ServerName;
        FingerprintText.Text = Fingerprint.Format(_probe.ObservedSpkiSha256);
        ShowStep(StepTrust);
    }

    /// <summary>
    /// A pairing link (the panel's QR, kbcloud://add?…): tries every address in parallel and keeps those
    /// where the server proves the link's fingerprint. The link may come from anywhere, so a new server is
    /// still confirmed on the trust step; addresses that cannot prove the key are never kept.
    /// </summary>
    private async Task PairAsync(PairingLink link)
    {
        ProbeButton.IsEnabled = false;
        try
        {
            var tasks = link.Uris.Select(async u =>
            {
                try
                {
                    return (Probe: await KbCloudClient.ProbeAsync(u), Error: (ApiException?)null);
                }
                catch (ApiException ex)
                {
                    return (Probe: (ProbeResult?)null, Error: ex);
                }
            }).ToList();
            var results = await Task.WhenAll(tasks);
            var answered = results.Where(r => r.Probe is not null).Select(r => r.Probe!).ToList();
            var good = answered.Where(p => p.Info.ServerId == link.ServerId && Fingerprint.Matches(link.SpkiSha256, p.ObservedSpkiSha256)).ToList();
            if (good.Count == 0)
            {
                ShowError(answered.Count > 0 ? Loc.T("connectivity.link.mismatch") : Loc.Error(results.First(r => r.Error is not null).Error!));
                return;
            }
            var ordered = Routes.Ordered(good.Select(g => g.BaseUri));
            _probe = good.First(g => g.BaseUri == ordered[0]);
            _alt = ordered.Skip(1).ToList();
            AfterProbe();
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
        // Every address known for this server: the one just used first, then the link's, then the saved ones.
        var alt = _alt.Select(u => u.ToString())
            .Concat(_known is null ? [] : new[] { _known.BaseUri }.Concat(_known.AltUris ?? []))
            .Where(u => u != _probe.BaseUri.ToString()).Distinct().Take(ServerProfile.MaxAddresses - 1).ToList();
        var endpoint = new ServerEndpoint(_probe.BaseUri, _probe.ObservedSpkiSha256, _probe.Info.ServerId, alt.Select(u => new Uri(u)).ToList());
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
            var profile = new ServerProfile(_probe.Info.ServerId, _probe.Info.ServerName, _probe.BaseUri.ToString(), _probe.ObservedSpkiSha256, user.Username, alt);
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
