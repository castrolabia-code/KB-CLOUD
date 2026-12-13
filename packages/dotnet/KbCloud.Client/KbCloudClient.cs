using System.Net;
using System.Net.Http.Json;
using System.Net.Security;
using System.Security.Authentication;
using System.Security.Cryptography.X509Certificates;
using System.Text.Json;
using System.Text.Json.Serialization.Metadata;

namespace KbCloud.Client;

/// <summary>Result of contacting a server before trusting it.</summary>
public sealed record ProbeResult(Uri BaseUri, string ObservedSpkiSha256, ServerInfo Info);

/// <summary>A server the user has decided to trust: its key fingerprint is pinned.</summary>
public sealed record ServerEndpoint(Uri BaseUri, string SpkiSha256, string ServerId);

/// <summary>
/// HTTPS client for one KB-CLOUD server. TLS is validated by pinning the
/// server's SPKI SHA-256 (ADR-0004): only a connection presenting exactly the
/// pinned key is accepted; certificate chain and host name are not used,
/// because servers use self-signed certificates. Validation is never disabled.
/// </summary>
public sealed partial class KbCloudClient : IDisposable
{
    private const string ApiPrefix = "api/v1/";
    private readonly HttpClient _http;
    private readonly ITokenStore _store;
    private readonly SemaphoreSlim _refreshLock = new(1, 1);
    private string? _accessToken;

    /// <summary>Deadline of an ordinary API request.</summary>
    internal static readonly TimeSpan RequestTimeout = TimeSpan.FromSeconds(30);

    public KbCloudClient(ServerEndpoint endpoint, ITokenStore store, HttpMessageHandler? handler = null)
    {
        ArgumentNullException.ThrowIfNull(endpoint);
        Endpoint = endpoint;
        _store = store ?? throw new ArgumentNullException(nameof(store));
        _http = new HttpClient(handler ?? CreatePinnedHandler(endpoint.SpkiSha256), disposeHandler: true)
        {
            BaseAddress = NormalizeBase(endpoint.BaseUri),
            // Per-request deadlines instead (RequestTimeout); transfers set their own.
            Timeout = Timeout.InfiniteTimeSpan,
        };
        _http.DefaultRequestHeaders.UserAgent.ParseAdd("KbCloud-Admin/0.3");
    }

    public ServerEndpoint Endpoint { get; }

    public User? CurrentUser { get; private set; }

    public bool HasStoredSession => _store.Load(Endpoint.ServerId) is not null;

    /// <summary>Raised when the session can no longer be refreshed (sign in again).</summary>
    public event EventHandler? SessionLost;

    /// <summary>Handler that accepts only the pinned key. Exposed for tests.</summary>
    public static SocketsHttpHandler CreatePinnedHandler(string spkiSha256)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(spkiSha256);
        return new SocketsHttpHandler
        {
            PooledConnectionLifetime = TimeSpan.FromMinutes(5),
            ConnectTimeout = TimeSpan.FromSeconds(10),
            SslOptions = new SslClientAuthenticationOptions
            {
                EnabledSslProtocols = SslProtocols.Tls12 | SslProtocols.Tls13,
                RemoteCertificateValidationCallback = (_, cert, _, _) =>
                    cert is not null && Fingerprint.Matches(spkiSha256, Fingerprint.Compute(cert)),
            },
        };
    }

    /// <summary>
    /// First contact (trust on first use): fetches the public /server/info and
    /// reports the key the server actually presented. Only this public, read-only
    /// request is made before the user confirms the fingerprint; no credentials
    /// are sent. The caller must show <see cref="ProbeResult.ObservedSpkiSha256"/>
    /// and let the user compare it with <c>kbcloud-server identity show</c>.
    /// </summary>
    public static async Task<ProbeResult> ProbeAsync(Uri baseUri, CancellationToken ct = default)
    {
        ArgumentNullException.ThrowIfNull(baseUri);
        if (baseUri.Scheme != Uri.UriSchemeHttps)
        {
            throw new ApiException(0, "bad_request", "only https:// servers are supported");
        }
        string? observed = null;
        using var handler = new SocketsHttpHandler
        {
            ConnectTimeout = TimeSpan.FromSeconds(10),
            SslOptions = new SslClientAuthenticationOptions
            {
                EnabledSslProtocols = SslProtocols.Tls12 | SslProtocols.Tls13,
                RemoteCertificateValidationCallback = (_, cert, _, _) =>
                {
                    if (cert is null)
                    {
                        return false;
                    }
                    observed = Fingerprint.Compute(cert);
                    return true;
                },
            },
        };
        using var http = new HttpClient(handler, disposeHandler: false) { BaseAddress = NormalizeBase(baseUri), Timeout = TimeSpan.FromSeconds(15) };
        ServerInfo info;
        try
        {
            using var res = await http.GetAsync(new Uri(ApiPrefix + "server/info", UriKind.Relative), ct).ConfigureAwait(false);
            await EnsureSuccess(res, ct).ConfigureAwait(false);
            info = (await res.Content.ReadFromJsonAsync(ApiJson.Default.ServerInfo, ct).ConfigureAwait(false))!;
        }
        catch (HttpRequestException e)
        {
            throw new ApiException("server unreachable", e);
        }
        if (observed is null || !Fingerprint.Matches(info.SpkiSha256, observed))
        {
            // The key presented on the wire must be the one the server says it has.
            throw new ApiException(0, "service_unavailable", "presented key does not match the server identity");
        }
        return new ProbeResult(NormalizeBase(baseUri), observed, info);
    }

    public async Task<User> LoginAsync(string username, string password, string deviceName,
        string? totpCode = null, string? recoveryCode = null, bool remember = true, CancellationToken ct = default)
    {
        var req = new LoginRequest(username, password, deviceName, "windows",
            string.IsNullOrWhiteSpace(totpCode) ? null : totpCode.Trim(),
            string.IsNullOrWhiteSpace(recoveryCode) ? null : recoveryCode.Trim());
        var tokens = await SendAsync(HttpMethod.Post, "auth/login", JsonContent.Create(req, ApiJson.Default.LoginRequest),
            ApiJson.Default.Tokens, authenticated: false, ct).ConfigureAwait(false);
        Accept(tokens!, remember);
        return tokens!.User;
    }

    /// <summary>Resumes a remembered session using the stored refresh token.</summary>
    public async Task<bool> ResumeAsync(CancellationToken ct = default)
    {
        if (!await RefreshAsync(ct).ConfigureAwait(false))
        {
            return false;
        }
        var me = await SendAsync(HttpMethod.Get, "auth/me", null, ApiJson.Default.MeResponse, true, ct).ConfigureAwait(false);
        CurrentUser = me!.User;
        return true;
    }

    public async Task LogoutAsync(CancellationToken ct = default)
    {
        try
        {
            if (_accessToken is not null)
            {
                await SendAsync<object>(HttpMethod.Post, "auth/logout", Json("{}"), null, true, ct).ConfigureAwait(false);
            }
        }
        finally
        {
            _accessToken = null;
            CurrentUser = null;
            _store.Clear(Endpoint.ServerId);
        }
    }

    public Task<ServerInfo?> GetServerInfoAsync(CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, "server/info", null, ApiJson.Default.ServerInfo, false, ct);

    public Task<SystemMetrics?> GetMetricsAsync(CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, "admin/system/metrics", null, ApiJson.Default.SystemMetrics, true, ct);

    /// <param name="refresh">Re-query Windows instead of the server's 30 s cache.</param>
    public Task<LanAccess?> GetLanAccessAsync(bool refresh = false, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Get, refresh ? "admin/system/access?refresh=1" : "admin/system/access", null, ApiJson.Default.LanAccess, true, ct);

    public async Task<IReadOnlyList<StorageArea>> GetAreasAsync(CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "admin/storage/areas", null, ApiJson.Default.ItemListStorageArea, true, ct).ConfigureAwait(false))!.Items;

    public Task CheckAreasAsync(CancellationToken ct = default) =>
        SendAsync<object>(HttpMethod.Post, "admin/storage/check", Json("{}"), null, true, ct);

    public async Task<IReadOnlyList<User>> GetUsersAsync(CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "admin/users", null, ApiJson.Default.ItemListUser, true, ct).ConfigureAwait(false))!.Items;

    public Task<User?> SetUserStatusAsync(string userId, bool active, CancellationToken ct = default) =>
        SendAsync(HttpMethod.Patch, "admin/users/" + Uri.EscapeDataString(userId),
            JsonContent.Create(new Dictionary<string, string> { ["status"] = active ? "active" : "disabled" }, ApiJson.Default.DictionaryStringString),
            ApiJson.Default.User, true, ct);

    public async Task<IReadOnlyList<Session>> GetAllSessionsAsync(CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "admin/sessions", null, ApiJson.Default.ItemListSession, true, ct).ConfigureAwait(false))!.Items;

    public Task RevokeSessionAsync(string sessionId, CancellationToken ct = default) =>
        SendAsync<object>(HttpMethod.Delete, "admin/sessions/" + Uri.EscapeDataString(sessionId), null, null, true, ct);

    public async Task<IReadOnlyList<ActivityEntry>> GetActivityAsync(int limit = 100, long? before = null, CancellationToken ct = default)
    {
        var q = $"admin/activity?limit={Math.Clamp(limit, 1, 500)}" + (before is long b ? $"&before={b}" : "");
        return (await SendAsync(HttpMethod.Get, q, null, ApiJson.Default.ItemListActivityEntry, true, ct).ConfigureAwait(false))!.Items;
    }

    public void Dispose()
    {
        _http.Dispose();
        _refreshLock.Dispose();
    }

    private void Accept(Tokens t, bool remember)
    {
        _accessToken = t.AccessToken;
        CurrentUser = t.User;
        if (remember)
        {
            _store.Save(Endpoint.ServerId, t.RefreshToken);
        }
        else
        {
            _store.Clear(Endpoint.ServerId);
            _rememberless = t.RefreshToken;
        }
    }

    // Refresh token of a session the user chose not to remember: memory only.
    private string? _rememberless;

    private async Task<bool> RefreshAsync(CancellationToken ct)
    {
        await _refreshLock.WaitAsync(ct).ConfigureAwait(false);
        try
        {
            var stored = _store.Load(Endpoint.ServerId);
            var refresh = stored ?? _rememberless;
            if (refresh is null)
            {
                return false;
            }
            try
            {
                var t = await SendAsync(HttpMethod.Post, "auth/refresh",
                    JsonContent.Create(new RefreshRequest(refresh), ApiJson.Default.RefreshRequest),
                    ApiJson.Default.Tokens, false, ct).ConfigureAwait(false);
                Accept(t!, remember: stored is not null);
                return true;
            }
            catch (ApiException e) when (e.Status is HttpStatusCode.Unauthorized or HttpStatusCode.BadRequest)
            {
                _store.Clear(Endpoint.ServerId);
                _rememberless = null;
                _accessToken = null;
                return false;
            }
        }
        finally
        {
            _refreshLock.Release();
        }
    }

    private async Task<T?> SendAsync<T>(HttpMethod method, string path, HttpContent? body,
        JsonTypeInfo<T>? type, bool authenticated, CancellationToken ct)
    {
        for (var attempt = 0; ; attempt++)
        {
            using var req = new HttpRequestMessage(method, new Uri(ApiPrefix + path, UriKind.Relative));
            if (body is not null)
            {
                req.Content = attempt == 0 ? body : await CloneAsync(body, ct).ConfigureAwait(false);
            }
            if (authenticated && _accessToken is not null)
            {
                req.Headers.Authorization = new System.Net.Http.Headers.AuthenticationHeaderValue("Bearer", _accessToken);
            }
            HttpResponseMessage res;
            using var deadline = CancellationTokenSource.CreateLinkedTokenSource(ct);
            deadline.CancelAfter(RequestTimeout);
            try
            {
                res = await _http.SendAsync(req, HttpCompletionOption.ResponseContentRead, deadline.Token).ConfigureAwait(false);
            }
            catch (HttpRequestException e)
            {
                // Includes a pin mismatch (AuthenticationException inside).
                throw new ApiException(e.InnerException is AuthenticationException ? "server identity changed" : "server unreachable", e);
            }
            catch (OperationCanceledException e) when (!ct.IsCancellationRequested)
            {
                throw new ApiException("server unreachable", new TimeoutException("request timed out", e));
            }
            using (res)
            {
                if (authenticated && res.StatusCode == HttpStatusCode.Unauthorized && attempt == 0)
                {
                    if (await RefreshAsync(ct).ConfigureAwait(false))
                    {
                        continue;
                    }
                    SessionLost?.Invoke(this, EventArgs.Empty);
                }
                await EnsureSuccess(res, ct).ConfigureAwait(false);
                if (type is null || res.StatusCode == HttpStatusCode.NoContent)
                {
                    return default;
                }
                return await res.Content.ReadFromJsonAsync(type, ct).ConfigureAwait(false);
            }
        }
    }

    private static async Task<HttpContent> CloneAsync(HttpContent c, CancellationToken ct)
    {
        var bytes = await c.ReadAsByteArrayAsync(ct).ConfigureAwait(false);
        var copy = new ByteArrayContent(bytes);
        foreach (var h in c.Headers)
        {
            copy.Headers.TryAddWithoutValidation(h.Key, h.Value);
        }
        return copy;
    }

    private static StringContent Json(string s) => new(s, System.Text.Encoding.UTF8, "application/json");

    private static async Task EnsureSuccess(HttpResponseMessage res, CancellationToken ct)
    {
        if (res.IsSuccessStatusCode)
        {
            return;
        }
        ErrorBody? err = null;
        try
        {
            err = (await res.Content.ReadFromJsonAsync(ApiJson.Default.ErrorEnvelope, ct).ConfigureAwait(false))?.Error;
        }
        catch (JsonException)
        {
            // Not an API error envelope.
        }
        catch (NotSupportedException)
        {
            // Unexpected content type.
        }
        throw new ApiException(res.StatusCode, err?.Code ?? ((int)res.StatusCode >= 500 ? "internal_error" : "bad_request"),
            err?.Message ?? res.ReasonPhrase ?? "error", err?.RequestId);
    }

    private static Uri NormalizeBase(Uri u) =>
        new(u.GetLeftPart(UriPartial.Authority) + "/", UriKind.Absolute);
}
