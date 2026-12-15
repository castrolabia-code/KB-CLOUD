using KbCloud.Client;

namespace KbCloud.Wpf;

/// <summary>
/// What each app (admin, Windows client) plugs into the shared windows:
/// its settings, token store and what happens after a successful login.
/// Set once at startup, before any shared window is created.
/// </summary>
public static class KbHost
{
    public static Settings Settings { get; set; } = new();

    public static ITokenStore Tokens { get; set; } = new InMemoryTokenStore();

    /// <summary>Shown to the server as the device name suffix (e.g. "KB-CLOUD Admin").</summary>
    public static string DeviceLabel { get; set; } = "KB-CLOUD";

    /// <summary>The admin app only accepts administrators; the client accepts every role.</summary>
    public static bool RequireAdmin { get; set; }

    /// <summary>"Install the server on this PC" action; the button is hidden when null.</summary>
    public static Action? Setup { get; set; }

    /// <summary>i18n key of the window titles (admin.title, client.title).</summary>
    public static string TitleKey { get; set; } = "admin.title";

    public static Action<KbCloudClient, ServerProfile>? Connected { get; set; }

    /// <summary>
    /// Keeps a client on the best address of its server: remembers the address that answered and,
    /// when Windows reports a network change (Wi-Fi, cable, VPN up or down), checks the addresses again.
    /// <paramref name="changed"/> is called on any thread with the new mode. Dispose the result to stop.
    /// </summary>
    public static IDisposable Watch(KbCloudClient client, string serverId, Action<LinkMode>? changed = null)
    {
        ArgumentNullException.ThrowIfNull(client);
        void OnBase(object? s, Uri u) => System.Windows.Application.Current?.Dispatcher.BeginInvoke(() => Settings.PreferAddress(serverId, u.ToString()));
        async void OnNetwork(object? s, EventArgs e)
        {
            try
            {
                await Task.Delay(TimeSpan.FromSeconds(2)); // let the new network settle
                var best = await client.SelectBestAsync();
                changed?.Invoke(best is null ? LinkMode.Offline : Routes.Mode(client.Route));
            }
            catch (ObjectDisposedException)
            {
                // The window closed meanwhile.
            }
        }
        client.BaseChanged += OnBase;
        System.Net.NetworkInformation.NetworkChange.NetworkAddressChanged += OnNetwork;
        return new Unwatch(() =>
        {
            client.BaseChanged -= OnBase;
            System.Net.NetworkInformation.NetworkChange.NetworkAddressChanged -= OnNetwork;
        });
    }

    private sealed class Unwatch(Action a) : IDisposable
    {
        public void Dispose() => a();
    }
}
