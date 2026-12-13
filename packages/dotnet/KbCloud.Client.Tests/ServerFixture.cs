using System.Diagnostics;
using System.Net;
using System.Net.Sockets;
using Xunit;

namespace KbCloud.Client.Tests;

/// <summary>
/// Starts a real kbcloud-server for integration tests. Set KBCLOUD_SERVER_BIN
/// to the compiled binary (CI builds it); without it the tests are skipped,
/// never faked.
/// </summary>
public sealed class ServerFixture : IAsyncLifetime
{
    public const string AdminUser = "castro";
    public const string AdminPassword = "el perro come manzanas";

    private Process? _proc;
    private string? _dir;

    public bool Available { get; private set; }

    private readonly Queue<string> _log = new();

    /// <summary>Last lines the server printed, for diagnosing a failed test.</summary>
    public string RecentLog
    {
        get
        {
            lock (_log)
            {
                return string.Join('\n', _log);
            }
        }
    }

    private void Keep(string? line)
    {
        if (line is null)
        {
            return;
        }
        lock (_log)
        {
            _log.Enqueue(line);
            while (_log.Count > 200)
            {
                _log.Dequeue();
            }
        }
    }

    public Uri BaseUri { get; private set; } = new("https://127.0.0.1/");

    /// <summary>Fingerprint as printed by `kbcloud-server identity show` (grouped).</summary>
    public string CliFingerprint { get; private set; } = "";

    public async ValueTask InitializeAsync()
    {
        var bin = Environment.GetEnvironmentVariable("KBCLOUD_SERVER_BIN");
        if (string.IsNullOrEmpty(bin) || !File.Exists(bin))
        {
            return;
        }
        _dir = Directory.CreateTempSubdirectory("kbcloud-it-").FullName;
        var port = FreePort();
        await Run(bin, $"init --data-dir \"{_dir}\" --name IT --port {port} --listen 127.0.0.1 --admin-user {AdminUser} --password-stdin", AdminPassword + "\n");
        var show = await Run(bin, $"identity show --data-dir \"{_dir}\"", null);
        CliFingerprint = show.Split('\n').First(l => l.StartsWith("SPKI SHA-256:", StringComparison.Ordinal))["SPKI SHA-256:".Length..].Trim();

        _proc = Process.Start(new ProcessStartInfo(bin, $"run --data-dir \"{_dir}\"")
        {
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            UseShellExecute = false,
        })!;
        // Drain the server's output: an unread pipe fills up (4 KiB on Windows)
        // and the server then blocks on its next log line.
        _proc.OutputDataReceived += (_, e) => Keep(e.Data);
        _proc.ErrorDataReceived += (_, e) => Keep(e.Data);
        _proc.BeginOutputReadLine();
        _proc.BeginErrorReadLine();
        BaseUri = new Uri($"https://127.0.0.1:{port}/");
        var deadline = DateTime.UtcNow.AddSeconds(15);
        while (DateTime.UtcNow < deadline)
        {
            try
            {
                using var c = new TcpClient();
                await c.ConnectAsync(IPAddress.Loopback, port);
                Available = true;
                return;
            }
            catch (SocketException)
            {
                await Task.Delay(200);
            }
        }
        throw new InvalidOperationException("server did not start");
    }

    public async ValueTask DisposeAsync()
    {
        if (_proc is { HasExited: false })
        {
            _proc.Kill(entireProcessTree: true);
            await _proc.WaitForExitAsync();
        }
        _proc?.Dispose();
        if (_dir is not null)
        {
            try
            {
                Directory.Delete(_dir, recursive: true);
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                // Temp dir; best effort (Windows may still hold the WAL files briefly).
            }
        }
    }

    public void RequireServer()
    {
        if (!Available)
        {
            Assert.Skip("KBCLOUD_SERVER_BIN not set: integration tests need a real kbcloud-server binary");
        }
    }

    private static int FreePort()
    {
        var l = new TcpListener(IPAddress.Loopback, 0);
        l.Start();
        var port = ((IPEndPoint)l.LocalEndpoint).Port;
        l.Stop();
        return port;
    }

    private static async Task<string> Run(string bin, string args, string? stdin)
    {
        using var p = Process.Start(new ProcessStartInfo(bin, args)
        {
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            UseShellExecute = false,
        })!;
        if (stdin is not null)
        {
            await p.StandardInput.WriteAsync(stdin);
        }
        p.StandardInput.Close();
        var output = await p.StandardOutput.ReadToEndAsync();
        var err = await p.StandardError.ReadToEndAsync();
        await p.WaitForExitAsync();
        if (p.ExitCode != 0)
        {
            throw new InvalidOperationException($"{args} failed: {err}");
        }
        return output;
    }
}
