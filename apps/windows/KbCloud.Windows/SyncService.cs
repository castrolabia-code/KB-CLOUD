using System.IO;
using System.Windows.Threading;
using KbCloud.Client;
using KbCloud.Client.Sync;
using KbCloud.Wpf;

namespace KbCloud.Windows;

/// <summary>What the sync window shows for one folder.</summary>
internal sealed record SyncStatus(string State, string? Detail = null, SyncPlan? Pending = null);

/// <summary>
/// Runs the synced folders of the connected server while the app is open (also from the tray): every few
/// minutes, a few seconds after files change in a local folder, and when Windows reports a network change.
/// One folder at a time, so the home server is never flooded. A plan that would delete many files is not
/// run: the folder waits for the user's confirmation in the sync window.
/// </summary>
internal sealed class SyncService : IDisposable
{
    private static readonly TimeSpan Period = TimeSpan.FromMinutes(5);
    private static readonly TimeSpan Settle = TimeSpan.FromSeconds(10);

    private readonly KbCloudClient _client;
    private readonly string _serverId;
    private readonly DispatcherTimer _timer = new() { Interval = Period };
    private readonly DispatcherTimer _debounce = new() { Interval = Settle };
    private readonly Dictionary<string, FileSystemWatcher> _watchers = [];
    private readonly SemaphoreSlim _gate = new(1, 1);
    private CancellationTokenSource _cts = new();
    private bool _disposed;

    public SyncService(KbCloudClient client, string serverId)
    {
        _client = client;
        _serverId = serverId;
        _timer.Tick += async (_, _) => await RunAllAsync();
        _debounce.Tick += async (_, _) =>
        {
            _debounce.Stop();
            await RunAllAsync();
        };
        System.Net.NetworkInformation.NetworkChange.NetworkAddressChanged += OnNetwork;
        _timer.Start();
        Rewatch();
    }

    /// <summary>Folder id → last status; read on the UI thread.</summary>
    public Dictionary<string, SyncStatus> Status { get; } = [];

    /// <summary>Raised on the UI thread whenever a status changes.</summary>
    public event Action? Changed;

    public bool Busy { get; private set; }

    public IEnumerable<SyncFolder> Folders => KbHost.Settings.SyncFolders.Where(f => f.ServerId == _serverId);

    /// <summary>Watches the local folders again (after adding, removing, pausing).</summary>
    public void Rewatch()
    {
        foreach (var w in _watchers.Values)
        {
            w.Dispose();
        }
        _watchers.Clear();
        foreach (var f in Folders.Where(f => !f.Paused && Directory.Exists(f.LocalRoot)))
        {
            try
            {
                var w = new FileSystemWatcher(f.LocalRoot) { IncludeSubdirectories = true, InternalBufferSize = 64 * 1024 };
                w.Changed += OnLocalChange;
                w.Created += OnLocalChange;
                w.Deleted += OnLocalChange;
                w.Renamed += OnLocalChange;
                w.EnableRaisingEvents = true;
                _watchers[f.Id] = w;
            }
            catch (Exception e) when (e is IOException or ArgumentException or UnauthorizedAccessException)
            {
                // The periodic sync still covers this folder.
            }
        }
    }

    private void OnLocalChange(object sender, FileSystemEventArgs e)
    {
        if (SyncEngine.Ignored(Path.GetFileName(e.FullPath)) || e.FullPath.Contains(SyncEngine.LocalTrashFolder, StringComparison.OrdinalIgnoreCase))
        {
            return;
        }
        System.Windows.Application.Current?.Dispatcher.BeginInvoke(() =>
        {
            if (!_disposed && !Busy)
            {
                _debounce.Stop();
                _debounce.Start();
            }
        });
    }

    private void OnNetwork(object? sender, EventArgs e) =>
        System.Windows.Application.Current?.Dispatcher.BeginInvoke(() =>
        {
            if (!_disposed)
            {
                _debounce.Stop();
                _debounce.Start();
            }
        });

    public async Task RunAllAsync()
    {
        foreach (var f in Folders.Where(f => !f.Paused).ToList())
        {
            await RunAsync(f, confirmed: false);
        }
    }

    /// <param name="confirmed">The user accepted the pending plan of this folder (many deletions).</param>
    public async Task RunAsync(SyncFolder folder, bool confirmed)
    {
        if (_disposed || !await _gate.WaitAsync(0))
        {
            return; // one sync at a time; the next tick picks it up
        }
        Busy = true;
        try
        {
            var seen = Status.GetValueOrDefault(folder.Id)?.Pending; // read before "running" replaces it
            Set(folder.Id, new SyncStatus("running"));
            var engine = new SyncEngine(_client, folder.Pair, folder.StateFile, new LocalTrash(folder.LocalRoot), Loc.T("sync.conflictLabel"));
            var plan = await engine.PlanAsync(_cts.Token);
            // A confirmation covers what the user saw: more deletions than that ask again.
            var accepted = confirmed && seen is not null && plan.Deletions <= seen.Deletions;
            if (plan.NeedsConfirmation && !accepted)
            {
                Set(folder.Id, new SyncStatus("confirm", Loc.T("sync.confirmDetail", ("n", plan.Deletions)), plan));
                App.Tray?.Notify(Loc.T("client.title"), Loc.T("sync.notify.confirm", ("folder", folder.RemoteLabel)), error: true);
                return;
            }
            var r = await engine.RunAsync(plan, accepted, progress: new Progress<SyncProgress>(p =>
                Set(folder.Id, new SyncStatus("running", Loc.T("sync.progress", ("done", p.Done), ("total", p.Total))))), ct: _cts.Token);
            Touch(folder.Id);
            var summary = Loc.T("sync.summary", ("up", r.Uploaded), ("down", r.Downloaded), ("deleted", r.DeletedLocal + r.DeletedRemote));
            if (r.Conflicts.Count > 0)
            {
                App.Tray?.Notify(Loc.T("client.title"), Loc.T("sync.notify.conflicts", ("n", r.Conflicts.Count), ("folder", folder.RemoteLabel)));
            }
            var issues = r.Issues.Select(i => Loc.T("sync.issue", ("path", i.Path), ("reason", Reason(i.Code)))).ToList();
            Set(folder.Id, new SyncStatus(issues.Count > 0 ? "issues" : "ok",
                string.Join("\n", new[] { summary, r.Conflicts.Count > 0 ? Loc.T("sync.conflicts", ("n", r.Conflicts.Count)) : null }
                    .Concat(issues.Take(5)).Where(s => s is not null))));
        }
        catch (SyncException e)
        {
            Set(folder.Id, new SyncStatus("error", Loc.T("sync.error." + e.Code)));
        }
        catch (ApiException e)
        {
            Set(folder.Id, new SyncStatus(e.Code == "service_unavailable" ? "offline" : "error", Loc.Error(e)));
        }
        catch (OperationCanceledException)
        {
            Set(folder.Id, new SyncStatus("idle"));
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            Set(folder.Id, new SyncStatus("error", Loc.T("sync.error.local_io", ("message", e.Message))));
        }
        finally
        {
            Busy = false;
            _gate.Release();
        }
    }

    private static string Reason(string code) => code switch
    {
        "changed_meanwhile" or "type_clash" or "local_busy" or "local_denied" => Loc.T("sync.reason." + code),
        _ => Loc.Error(code),
    };

    private void Set(string id, SyncStatus s)
    {
        Status[id] = s;
        Changed?.Invoke();
    }

    /// <summary>Records the time of the last sync on the current settings (a pause made meanwhile stays).</summary>
    private static void Touch(string id)
    {
        var list = KbHost.Settings.SyncFolders;
        var i = list.FindIndex(x => x.Id == id);
        if (i >= 0)
        {
            list[i] = list[i] with { LastSync = DateTimeOffset.Now };
            KbHost.Settings.Save();
        }
    }

    /// <summary>Stops the running sync (the state keeps what was done).</summary>
    public void Stop()
    {
        _cts.Cancel();
        _cts = new CancellationTokenSource();
    }

    public void Dispose()
    {
        _disposed = true;
        System.Net.NetworkInformation.NetworkChange.NetworkAddressChanged -= OnNetwork;
        _timer.Stop();
        _debounce.Stop();
        _cts.Cancel();
        foreach (var w in _watchers.Values)
        {
            w.Dispose();
        }
        _watchers.Clear();
    }
}
