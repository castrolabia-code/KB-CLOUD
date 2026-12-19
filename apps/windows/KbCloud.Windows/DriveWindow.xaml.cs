using System.Diagnostics;
using System.IO;
using System.Windows;
using System.Windows.Media;
using KbCloud.Wpf;

namespace KbCloud.Windows;

/// <summary>Turns the virtual drive on and off and shows how it is doing (ADR-0037).</summary>
public partial class DriveWindow : Window
{
    private readonly DriveService _drive;
    private string _folder;
    private string? _note;

    internal DriveWindow(DriveService drive)
    {
        InitializeComponent();
        Icon = App.AppIcon;
        _drive = drive;
        _folder = drive.Folder;
        _drive.Changed += Fill;
        Closed += (_, _) => _drive.Changed -= Fill;
        Fill();
    }

    private static string Problem(string? code) => code switch
    {
        null => "",
        "io" => Loc.T("drive.ioProblem"),
        "file.changed" => Loc.T("drive.changed"),
        _ => Loc.Error(code),
    };

    private void Fill()
    {
        FolderText.Text = Loc.T("drive.folder", ("path", _drive.Active ? _drive.Folder : _folder));
        var detail = _note;
        Brush brush = (Brush)FindResource("Text");
        if (!_drive.Support.Supported)
        {
            StateText.Text = Loc.T("drive.state.unsupported");
            detail = Loc.T("drive.unsupported", ("reason", _drive.Support.Reason ?? ""));
            brush = (Brush)FindResource("Danger");
        }
        else if (_drive.Starting)
        {
            StateText.Text = Loc.T("drive.state.starting");
        }
        else if (_drive.Active && _drive.Status is { } s)
        {
            if (s.ProblemCode is { } code)
            {
                StateText.Text = Loc.T("drive.state.problem", ("reason", Problem(code)));
                brush = (Brush)FindResource("Danger");
            }
            else
            {
                StateText.Text = s.LastRefresh is { } t
                    ? Loc.T("drive.state.ok", ("when", t.LocalDateTime.ToString("t", System.Globalization.CultureInfo.CurrentCulture)))
                    : Loc.T("drive.state.on");
                brush = (Brush)FindResource("Success");
            }
            if (s.Skipped > 0)
            {
                detail = string.Join("\n", new[] { detail, Loc.T("drive.skipped", ("n", s.Skipped)) }.Where(x => !string.IsNullOrEmpty(x)));
            }
        }
        else
        {
            StateText.Text = Loc.T("drive.state.off");
            if (_drive.StartError is { } err)
            {
                detail = Loc.T("drive.error", ("reason", Problem(err)));
                brush = (Brush)FindResource("Danger");
            }
        }
        StateText.Foreground = brush;
        DetailText.Text = detail ?? "";
        DetailText.Visibility = string.IsNullOrEmpty(detail) ? Visibility.Collapsed : Visibility.Visible;
        OnButtons.Visibility = _drive.Active ? Visibility.Visible : Visibility.Collapsed;
        OffButtons.Visibility = _drive.Active || !_drive.Support.Supported ? Visibility.Collapsed : Visibility.Visible;
        EnableButton.IsEnabled = ChooseButton.IsEnabled = !_drive.Starting;
    }

    private void Choose_Click(object sender, RoutedEventArgs e)
    {
        var dlg = new Microsoft.Win32.OpenFolderDialog { Title = Loc.T("drive.pick") };
        if (dlg.ShowDialog(this) == true)
        {
            _folder = Path.GetFullPath(dlg.FolderName).TrimEnd(Path.DirectorySeparatorChar);
            _note = _drive.CanUse(_folder) ? null : Loc.T("drive.notEmpty");
            Fill();
        }
    }

    private async void Enable_Click(object sender, RoutedEventArgs e)
    {
        if (!_drive.CanUse(_folder))
        {
            _note = Loc.T("drive.notEmpty"); // existing files are never mixed into the drive
            Fill();
            return;
        }
        _note = null;
        await _drive.EnableAsync(_folder);
        if (_drive.Active)
        {
            OpenFolder();
        }
    }

    private void Open_Click(object sender, RoutedEventArgs e) => OpenFolder();

    private void OpenFolder()
    {
        try
        {
            Process.Start(new ProcessStartInfo("explorer.exe", $"\"{_drive.Folder}\"") { UseShellExecute = true })?.Dispose();
        }
        catch (Exception ex) when (ex is System.ComponentModel.Win32Exception or InvalidOperationException)
        {
            // Explorer missing (stripped Windows): the path is shown in the window.
        }
    }

    private async void Refresh_Click(object sender, RoutedEventArgs e)
    {
        _note = null;
        await _drive.RefreshAsync();
        Fill();
    }

    private async void Free_Click(object sender, RoutedEventArgs e)
    {
        var freed = await _drive.FreeSpaceAsync();
        _note = Loc.T("drive.freed", ("size", Format.Bytes(freed)));
        Fill();
    }

    private void Disable_Click(object sender, RoutedEventArgs e)
    {
        var (choice, _) = PromptWindow.Ask(this, Loc.T("drive.title"), Loc.T("drive.disableConfirm"), null, Loc.T("drive.disable"), Loc.T("common.cancel"));
        if (choice != 0)
        {
            return;
        }
        _drive.Disable();
        _note = null;
        _folder = _drive.Folder;
        Fill();
    }

    /// <summary>CI snapshot: the window as a user sees it before turning the drive on.</summary>
    internal void ShowSampleForSnapshot()
    {
        _folder = @"C:\Users\ana\KB CLOUD - Casa Castro";
        Fill();
    }
}
