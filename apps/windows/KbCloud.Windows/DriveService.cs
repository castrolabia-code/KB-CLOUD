using System.IO;
using System.Runtime.Versioning;
using KbCloud.Client;
using KbCloud.CloudFiles;
using KbCloud.Wpf;

namespace KbCloud.Windows;

/// <summary>
/// The KB-CLOUD virtual drive of the connected server (ADR-0037) while the app runs: started when the
/// server opens if the user turned it on, stopped when the app leaves the server. Windows without the
/// Cloud Files filter get an explanation and keep the synced folders.
/// </summary>
internal sealed class DriveService : IDisposable
{
    private readonly KbCloudClient _client;
    private readonly ServerProfile _profile;
    private object? _drive; // CloudDrive, typed loosely so this class loads on any Windows
    private bool _disposed;

    public DriveService(KbCloudClient client, ServerProfile profile)
    {
        _client = client;
        _profile = profile;
        Support = DriveSupport.Check();
    }

    public DriveSupport Support { get; }

    public DriveSetting? Setting => KbHost.Settings.Drives.FirstOrDefault(d => d.ServerId == _profile.ServerId);

    public bool Active => _drive is not null;

    public bool Starting { get; private set; }

    /// <summary>Last refresh, problem and skipped names; null while off.</summary>
    public DriveStatus? Status { get; private set; }

    /// <summary>Error code of the last failed start, if any.</summary>
    public string? StartError { get; private set; }

    /// <summary>Raised on the UI thread whenever something shown changes.</summary>
    public event Action? Changed;

    /// <summary>The folder the drive uses (or would use): one per server, in the user's profile.</summary>
    public string DefaultFolder
    {
        get
        {
            var name = string.Concat($"KB CLOUD - {_profile.Name}".Select(c => Path.GetInvalidFileNameChars().Contains(c) ? '_' : c)).TrimEnd('.', ' ');
            return Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.UserProfile), name);
        }
    }

    public string Folder => Setting?.LocalRoot ?? DefaultFolder;

    /// <summary>Starts the drive if it was left on.</summary>
    public async Task ResumeAsync()
    {
        if (Setting is { Enabled: true } s && Support.Supported && Directory.Exists(s.LocalRoot))
        {
            await StartAsync(s.LocalRoot);
        }
    }

    /// <summary>True when <paramref name="folder"/> can become the drive: new, empty, or already this server's drive.</summary>
    public bool CanUse(string folder) =>
        !Directory.Exists(folder)
        || !Directory.EnumerateFileSystemEntries(folder).Any()
        || string.Equals(Setting?.LocalRoot, folder, StringComparison.OrdinalIgnoreCase);

    public async Task<bool> EnableAsync(string folder)
    {
        Directory.CreateDirectory(folder); // the drive's own folder, never a storage area
        KbHost.Settings.Drives.RemoveAll(d => d.ServerId == _profile.ServerId);
        KbHost.Settings.Drives.Add(new DriveSetting(_profile.ServerId, folder));
        KbHost.Settings.Save();
        return await StartAsync(folder);
    }

    private async Task<bool> StartAsync(string folder)
    {
        if (!OperatingSystem.IsWindowsVersionAtLeast(10, 0, 16299) || _drive is not null || _disposed)
        {
            return _drive is not null;
        }
        Starting = true;
        StartError = null;
        Changed?.Invoke();
        try
        {
            var drive = await CloudDrive.StartAsync(_client, folder, _profile.ServerId, $"KB CLOUD - {_profile.Name}", Loc.T("sync.conflictLabel"), WriteLog);
            if (_disposed)
            {
                drive.Dispose();
                return false;
            }
            drive.Changed += OnDriveChanged;
            _drive = drive;
            Status = drive.Status;
            return true;
        }
        catch (Exception e) when (e is ApiException or IOException or UnauthorizedAccessException)
        {
            StartError = e is ApiException a ? a.Code : "io";
            return false;
        }
        finally
        {
            Starting = false;
            Changed?.Invoke();
        }
    }

    private static readonly object LogLock = new();

    /// <summary>Trace for diagnosing the drive on a real PC: paths and results only, never file contents. Kept under 1 MB.</summary>
    private static void WriteLog(string line)
    {
        try
        {
            lock (LogLock)
            {
                var path = Path.Combine(Settings.Folder, "drive.log");
                Directory.CreateDirectory(Settings.Folder);
                if (File.Exists(path) && new FileInfo(path).Length > 1024 * 1024)
                {
                    File.Move(path, path + ".old", overwrite: true);
                }
                File.AppendAllText(path, $"{DateTime.Now:yyyy-MM-dd HH:mm:ss.fff} {line}{Environment.NewLine}");
            }
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            // Logging must never break the drive.
        }
    }

    private void OnDriveChanged(DriveStatus s) =>
        System.Windows.Application.Current?.Dispatcher.BeginInvoke(() =>
        {
            Status = s;
            Changed?.Invoke();
        });

    /// <summary>Turns the drive off: disconnects and unregisters; the folder and downloaded files stay.</summary>
    public void Disable()
    {
        Stop();
        if (Setting is { } s)
        {
            if (OperatingSystem.IsWindowsVersionAtLeast(10, 0, 16299))
            {
                try
                {
                    CloudDrive.Unregister(s.LocalRoot);
                }
                catch (IOException)
                {
                    // Not registered any more (or never was): nothing to undo.
                }
            }
            KbHost.Settings.Drives.Remove(s);
            KbHost.Settings.Save();
        }
        Changed?.Invoke();
    }

    public async Task RefreshAsync()
    {
        if (OperatingSystem.IsWindowsVersionAtLeast(10, 0, 16299) && _drive is CloudDrive d)
        {
            await d.RefreshAsync(null);
        }
    }

    /// <summary>Drops downloaded data that is in sync; returns the bytes freed.</summary>
    public async Task<long> FreeSpaceAsync() =>
        OperatingSystem.IsWindowsVersionAtLeast(10, 0, 16299) && _drive is CloudDrive d ? await Task.Run(d.FreeSpace) : 0;

    /// <summary>Disconnects while keeping the setting (the app is leaving this server).</summary>
    public void Stop()
    {
        if (OperatingSystem.IsWindowsVersionAtLeast(10, 0, 16299) && _drive is CloudDrive d)
        {
            d.Changed -= OnDriveChanged;
            d.Dispose();
        }
        _drive = null;
        Status = null;
    }

    public void Dispose()
    {
        _disposed = true;
        Stop();
    }
}
