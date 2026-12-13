using System.Diagnostics;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace KbCloud.Client;

public sealed record DiagnosticResult(string Id, string Status, string Message, string? Hint)
{
    public bool IsFailure => Status == "fail";
}

internal sealed record DiagnosticReport(DateTimeOffset GeneratedAt, IReadOnlyList<DiagnosticResult> Results);

[JsonSourceGenerationOptions(PropertyNamingPolicy = JsonKnownNamingPolicy.CamelCase)]
[JsonSerializable(typeof(DiagnosticReport))]
internal sealed partial class CliJson : JsonSerializerContext;

public sealed record CliResult(int ExitCode, string Output, string Error)
{
    public bool Ok => ExitCode == 0;
}

/// <summary>
/// Drives the kbcloud-server command line for the setup wizard, so the wizard
/// reuses the same tested code paths as a console installation. Arguments are
/// passed with ArgumentList (no shell, no quoting issues) and the administrator
/// password only through standard input, never on the command line.
/// </summary>
public sealed class ServerCli
{
    public ServerCli(string executablePath)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(executablePath);
        ExecutablePath = executablePath;
    }

    public string ExecutablePath { get; }

    public async Task<IReadOnlyList<DiagnosticResult>> DiagnoseAsync(string dataDir, int port, CancellationToken ct = default)
    {
        // diagnose exits non-zero when a check fails; the JSON report is still complete.
        var r = await RunAsync(["diagnose", "--json", "--data-dir", dataDir, "--port", port.ToString(System.Globalization.CultureInfo.InvariantCulture)], null, ct).ConfigureAwait(false);
        try
        {
            return JsonSerializer.Deserialize(r.Output, CliJson.Default.DiagnosticReport)?.Results
                ?? throw new InvalidOperationException("empty diagnostic report");
        }
        catch (JsonException e)
        {
            throw new InvalidOperationException("diagnose did not return JSON: " + r.Error, e);
        }
    }

    public Task<CliResult> InitAsync(string dataDir, string name, int port, string language, string profile,
        string adminUser, string password, CancellationToken ct = default)
    {
        ArgumentNullException.ThrowIfNull(password);
        return RunAsync(["init", "--data-dir", dataDir, "--name", name, "--port", port.ToString(System.Globalization.CultureInfo.InvariantCulture),
            "--lang", language, "--profile", profile, "--admin-user", adminUser, "--password-stdin"], password + "\n", ct);
    }

    public Task<CliResult> ServiceInstallAsync(string dataDir, CancellationToken ct = default) =>
        RunAsync(["service", "install", "--data-dir", dataDir], null, ct);

    public Task<CliResult> ServiceStartAsync(CancellationToken ct = default) => RunAsync(["service", "start"], null, ct);

    public Task<CliResult> ServiceStopAsync(CancellationToken ct = default) => RunAsync(["service", "stop"], null, ct);

    public Task<CliResult> ServiceStatusAsync(CancellationToken ct = default) => RunAsync(["service", "status"], null, ct);

    public Task<CliResult> StorageAddAsync(string dataDir, string name, string path, string kind, CancellationToken ct = default) =>
        RunAsync(["storage", "add", "--data-dir", dataDir, "--name", name, "--path", path, "--kind", kind], null, ct);

    /// <summary>Adds the LAN-only firewall rule. Call only after the user consented explicitly.</summary>
    public Task<CliResult> FirewallAddAsync(string dataDir, CancellationToken ct = default) =>
        RunAsync(["firewall", "add", "--data-dir", dataDir, "--yes"], null, ct);

    /// <summary>Returns the grouped SPKI fingerprint printed by `identity show`.</summary>
    public async Task<string?> FingerprintAsync(string dataDir, CancellationToken ct = default)
    {
        var r = await RunAsync(["identity", "show", "--data-dir", dataDir], null, ct).ConfigureAwait(false);
        const string prefix = "SPKI SHA-256:";
        return r.Ok
            ? r.Output.Split('\n').FirstOrDefault(l => l.StartsWith(prefix, StringComparison.Ordinal))?[prefix.Length..].Trim()
            : null;
    }

    public async Task<CliResult> RunAsync(IEnumerable<string> args, string? stdin, CancellationToken ct = default)
    {
        ArgumentNullException.ThrowIfNull(args);
        var psi = new ProcessStartInfo(ExecutablePath)
        {
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            UseShellExecute = false,
            CreateNoWindow = true,
        };
        foreach (var a in args)
        {
            psi.ArgumentList.Add(a);
        }
        using var p = Process.Start(psi) ?? throw new InvalidOperationException("could not start " + ExecutablePath);
        var stdout = p.StandardOutput.ReadToEndAsync(ct);
        var stderr = p.StandardError.ReadToEndAsync(ct);
        if (stdin is not null)
        {
            await p.StandardInput.WriteAsync(stdin.AsMemory(), ct).ConfigureAwait(false);
        }
        p.StandardInput.Close();
        await p.WaitForExitAsync(ct).ConfigureAwait(false);
        return new CliResult(p.ExitCode, await stdout.ConfigureAwait(false), await stderr.ConfigureAwait(false));
    }
}
