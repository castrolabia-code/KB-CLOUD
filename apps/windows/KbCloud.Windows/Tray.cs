using KbCloud.Wpf;

namespace KbCloud.Windows;

/// <summary>
/// Notification-area icon: lets transfers keep running with the window
/// closed and tells the user when they finish. WPF has no tray icon, so this
/// uses the Windows Forms NotifyIcon (part of the Windows Desktop runtime).
/// </summary>
public sealed class Tray : IDisposable
{
    private readonly System.Windows.Forms.NotifyIcon _icon;
    private readonly System.Windows.Forms.ToolStripMenuItem _open;
    private readonly System.Windows.Forms.ToolStripMenuItem _exit;

    public Tray(Action show, Action quit)
    {
        _open = new System.Windows.Forms.ToolStripMenuItem("", null, (_, _) => show());
        _exit = new System.Windows.Forms.ToolStripMenuItem("", null, (_, _) => quit());
        var menu = new System.Windows.Forms.ContextMenuStrip();
        menu.Items.Add(_open);
        menu.Items.Add(new System.Windows.Forms.ToolStripSeparator());
        menu.Items.Add(_exit);
        _icon = new System.Windows.Forms.NotifyIcon
        {
            Icon = LoadIcon(),
            ContextMenuStrip = menu,
            Visible = true,
        };
        _icon.DoubleClick += (_, _) => show();
        _icon.BalloonTipClicked += (_, _) => show();
        ApplyLanguage();
        Loc.Instance.PropertyChanged += (_, _) => ApplyLanguage();
    }

    private void ApplyLanguage()
    {
        _open.Text = Loc.T("client.tray.open");
        _exit.Text = Loc.T("client.tray.exit");
        _icon.Text = Loc.T("client.title"); // tooltip, max 127 chars
    }

    private static System.Drawing.Icon LoadIcon()
    {
        try
        {
            // The executable carries the KB-CLOUD icon (ApplicationIcon), also when published as a single file.
            if (Environment.ProcessPath is { } exe && System.Drawing.Icon.ExtractAssociatedIcon(exe) is { } ico)
            {
                return ico;
            }
        }
        catch (ArgumentException)
        {
        }
        return System.Drawing.SystemIcons.Application;
    }

    public void Notify(string title, string text, bool error = false) =>
        _icon.ShowBalloonTip(5000, title, text, error ? System.Windows.Forms.ToolTipIcon.Warning : System.Windows.Forms.ToolTipIcon.Info);

    public void Dispose()
    {
        _icon.Visible = false;
        _icon.Dispose();
        _icon.ContextMenuStrip?.Dispose();
    }
}
