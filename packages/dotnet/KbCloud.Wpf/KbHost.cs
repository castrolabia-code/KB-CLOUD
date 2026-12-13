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
}
