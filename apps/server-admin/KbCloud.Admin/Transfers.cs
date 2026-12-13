using System.Collections.ObjectModel;
using System.ComponentModel;
using System.IO;
using System.Runtime.CompilerServices;
using KbCloud.Client;

namespace KbCloud.Admin;

/// <summary>One upload or download in the queue.</summary>
public sealed class TransferItem : INotifyPropertyChanged
{
    private string _state = "queued";
    private long _done;
    private string _detail = "";

    public TransferItem(bool upload, string name, string place, long total, Func<IProgress<TransferProgress>, CancellationToken, Task<string>> run)
    {
        Upload = upload;
        Name = name;
        Place = place;
        Total = total;
        Run = run;
    }

    public event PropertyChangedEventHandler? PropertyChanged;

    public bool Upload { get; }
    public string Name { get; }
    public string Place { get; }
    public long Total { get; }

    /// <summary>Does the work; returns the text shown when done.</summary>
    public Func<IProgress<TransferProgress>, CancellationToken, Task<string>> Run { get; }

    public CancellationTokenSource? Cancel { get; set; }

    /// <summary>Best-effort cleanup after the user cancels (e.g. drop the server's partial upload).</summary>
    public Func<Task>? Cleanup { get; init; }

    /// <summary>queued, hashing, sending, receiving, retrying, done, failed, cancelled.</summary>
    public string State
    {
        get => _state;
        set
        {
            _state = value;
            Changed();
            Changed(nameof(StateText));
            Changed(nameof(Active));
            Changed(nameof(CanRetry));
        }
    }

    public long Done
    {
        get => _done;
        set
        {
            _done = value;
            Changed();
            Changed(nameof(Percent));
            Changed(nameof(Amount));
        }
    }

    public string Detail
    {
        get => _detail;
        set
        {
            _detail = value;
            Changed();
        }
    }

    public double Percent => Total > 0 ? 100.0 * Math.Min(Done, Total) / Total : State == "done" ? 100 : 0;

    public string Amount => Loc.T("web.upload.progress", ("sent", Format.Bytes(Done)), ("total", Format.Bytes(Total)));

    public string Direction => Loc.T(Upload ? "admin.files.dirUp" : "admin.files.dirDown");

    public string StateText => State switch
    {
        "done" => Loc.T(Upload ? "web.upload.done" : "admin.files.downloaded"),
        "hashing" => Loc.T("admin.files.hashing"),
        "receiving" => Loc.T("admin.files.receiving"),
        "sending" => Loc.T("web.upload.uploading"),
        _ => Loc.T("web.upload." + State),
    };

    public bool Active => State is "queued" or "hashing" or "sending" or "receiving" or "retrying";

    public bool CanRetry => State == "failed";

    private void Changed([CallerMemberName] string? name = null) =>
        PropertyChanged?.Invoke(this, new PropertyChangedEventArgs(name));
}

/// <summary>Runs transfers one at a time, in order. Must be used from the UI thread.</summary>
public sealed class Transfers
{
    private bool _running;

    public ObservableCollection<TransferItem> Items { get; } = [];

    /// <summary>Called on the UI thread after a transfer finishes successfully.</summary>
    public event Action<TransferItem>? Finished;

    public bool Busy => Items.Any(i => i.Active);

    public void Add(TransferItem item)
    {
        Items.Add(item);
        _ = Pump();
    }

    public void Retry(TransferItem item)
    {
        item.State = "queued";
        item.Detail = "";
        _ = Pump();
    }

    public static void CancelItem(TransferItem item)
    {
        if (item.State == "queued")
        {
            item.State = "cancelled";
        }
        item.Cancel?.Cancel();
    }

    public void ClearFinished()
    {
        foreach (var i in Items.Where(i => i.State is "done" or "cancelled").ToList())
        {
            Items.Remove(i);
        }
    }

    private async Task Pump()
    {
        if (_running)
        {
            return;
        }
        _running = true;
        try
        {
            while (Items.FirstOrDefault(i => i.State == "queued") is { } it)
            {
                it.Cancel = new CancellationTokenSource();
                it.State = it.Upload ? "hashing" : "receiving";
                // Progress<T> captures the UI context: updates arrive on the UI thread.
                var progress = new Progress<TransferProgress>(p =>
                {
                    if (!it.Active)
                    {
                        return;
                    }
                    it.State = p.Phase;
                    it.Done = p.Done;
                });
                try
                {
                    it.Detail = await it.Run(progress, it.Cancel.Token);
                    it.Done = it.Total;
                    it.State = "done";
                    Finished?.Invoke(it);
                }
                catch (OperationCanceledException)
                {
                    it.State = "cancelled";
                    if (it.Cleanup is { } cleanup)
                    {
                        try
                        {
                            await cleanup();
                        }
                        catch (ApiException)
                        {
                            // The server expires abandoned uploads after 7 days anyway.
                        }
                    }
                }
                catch (Exception e) when (e is ApiException or IOException or UnauthorizedAccessException)
                {
                    it.Detail = e is ApiException ? Loc.Error(e) : Loc.T("admin.files.localError", ("message", e.Message));
                    it.State = "failed";
                }
                finally
                {
                    it.Cancel.Dispose();
                    it.Cancel = null;
                }
            }
        }
        finally
        {
            _running = false;
        }
    }
}
