using System.Net;
using System.Net.Http.Json;
using System.Net.Security;
using System.Security.Authentication;
using System.Security.Cryptography.X509Certificates;
using System.Text.Json;
using System.Text.Json.Serialization.Metadata;

namespace KbCloud.Client;

/// <summary>Result of contacting a server before trusting it.</summary>
/// <remarks><see cref="ObservedSpkiSha256"/> is the server's own key: seen on the connection or, behind a
/// public domain (<see cref="ViaProxy"/>), proven by the server's signature over a fresh nonce.</remarks>
public sealed record ProbeResult(Uri BaseUri, string ObservedSpkiSha256, ServerInfo Info, bool ViaProxy = false);

/// <summary>A server the user has decided to trust: its key fingerprint is pinned.
/// <paramref name="AltUris"/> are other addresses of the same server (home network, Tailscale, a
/// public domain); every one must prove the same key.</summary>
public sealed record ServerEndpoint(Uri BaseUri, string SpkiSha256, string ServerId, IReadOnlyList<Uri>? AltUris = null);

/// <summary>
/// HTTPS client for one KB-CLOUD server. TLS is validated by pinning the
/// server's SPKI SHA-256 (ADR-0004): only a connection presenting exactly the
/// pinned key is accepted; certificate chain and host name are not used,
/// because servers use self-signed certificates. Validation is never disabled.
/// A public domain in front of the server (ADR-0021) is validated by the system
/// CAs and host name instead, and the server must also sign a fresh nonce with
/// the pinned key before anything else is sent there.
/// </summary>
public sealed partial class KbCloudClient : IDisposable
{
    private const string ApiPrefix = "api/v1/";
    private readonly HttpClient _http;
    private readonly Lazy<HttpClient> _public;
    private readonly List<Uri> _bases;
    private volatile Uri _base;
    private readonly System.Collections.Concurrent.ConcurrentDictionary<Uri, bool> _verified = new();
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
            // Per-request deadlines instead (RequestTimeout); transfers set their own.
            Timeout = Timeout.InfiniteTimeSpan,
        };
        _http.DefaultRequestHeaders.UserAgent.ParseAdd("KbCloud-Admin/0.3");
        _public = new Lazy<HttpClient>(() =>
        {
            var c = new HttpClient(CreatePublicHandler(endpoint.SpkiSha256), disposeHandler: true) { Timeout = Timeout.InfiniteTimeSpan };
            c.DefaultRequestHeaders.UserAgent.ParseAdd("KbCloud-Admin/0.3");
            return c;
        });
        _bases = new[] { endpoint.BaseUri }.Concat(endpoint.AltUris ?? []).Select(NormalizeBase).Distinct().ToList();
        _base = _bases[0];
    }

    public ServerEndpoint Endpoint { get; }

    /// <summary>The address in use; changes when another address of the server answers better.</summary>
    public Uri BaseUri => _base;

    /// <summary>How the address in use reaches the server.</summary>
    public Route Route => Routes.Classify(_base);

    /// <summary>Raised after switching to another address of the server.</summary>
    public event EventHandler<Uri>? BaseChanged;

    /// <summary>
    /// Checks every known address in parallel and switches to the preferred one that answers with the
    /// server's identity: home network, then VPN, then public domain. Returns the address in use, or
    /// null when none answered (offline). Only public endpoints are contacted.
    /// </summary>
    public async Task<Uri?> SelectBestAsync(TimeSpan? timeout = null, CancellationToken ct = default)
    {
        var limit = timeout ?? TimeSpan.FromSeconds(5);
        var checks = _bases.ToDictionary(b => b, b => IdentityWithin(b, limit, ct));
        foreach (var b in Routes.Ordered(_bases))
        {
            if (await checks[b].ConfigureAwait(false))
            {
                _verified[b] = true;
                if (b != _base)
                {
                    _base = b;
                    BaseChanged?.Invoke(this, b);
                }
                return b;
            }
        }
        return null;
    }

    private async Task<bool> IdentityWithin(Uri b, TimeSpan limit, CancellationToken ct)
    {
        using var cts = CancellationTokenSource.CreateLinkedTokenSource(ct);
        cts.CancelAfter(limit);
        try
        {
            return await IdentityAtAsync(Http(b), b, Endpoint.SpkiSha256, Endpoint.ServerId, cts.Token).ConfigureAwait(false);
        }
        catch (Exception e) when (e is HttpRequestException or OperationCanceledException or IOException or ApiException)
        {
            return false;
        }
    }

    /// <summary>The address in use stopped answering (e.g. the laptop left home): re-check the others.</summary>
    private async Task<bool> FailoverAsync(CancellationToken ct)
    {
        if (_bases.Count < 2)
        {
            return false;
        }
        var before = _base;
        var now = await SelectBestAsync(TimeSpan.FromSeconds(5), ct).ConfigureAwait(false);
        return now is not null && now != before;
    }

    /// <summary>Failures before any byte of the request left the PC: safe to try another address.</summary>
    internal static bool ConnectFailure(HttpRequestException e) =>
        e.HttpRequestError is HttpRequestError.ConnectionError or HttpRequestError.NameResolutionError;

    private HttpClient Http(Uri b) => Routes.Classify(b) == Route.Public ? _public.Value : _http;

    private Uri Url(string relative) => new(_base, ApiPrefix + relative);

    /// <summary>Public domains must prove the pinned key (signed nonce) once before anything else is
    /// sent there; other addresses are covered by the pinned TLS key itself.</summary>
    private async Task EnsureVerifiedAsync(Uri b, CancellationToken ct)
    {
        if (Routes.Classify(b) != Route.Public || _verified.ContainsKey(b))
        {
            return;
        }
        using var deadline = CancellationTokenSource.CreateLinkedTokenSource(ct);
        deadline.CancelAfter(RequestTimeout);
        if (!await IdentityAtAsync(_public.Value, b, Endpoint.SpkiSha256, Endpoint.ServerId, deadline.Token).ConfigureAwait(false))
        {
            throw new ApiException(0, "service_unavailable", $"the server at {b.Host} could not prove it is {Endpoint.ServerId}");
        }
        _verified[b] = true;
    }

    /// <summary>
    /// True when the server at <paramref name="b"/> is the one with key <paramref name="pin"/>. Over the
    /// pinned client any answer proves it (the TLS handshake only accepts that key); over the public
    /// client the server must sign a fresh nonce with that key.
    /// </summary>
    internal static async Task<bool> IdentityAtAsync(HttpClient client, Uri b, string pin, string serverId, CancellationToken ct)
    {
        var nonce = Proof.NewNonce();
        using var res = await client.GetAsync(new Uri(b, ApiPrefix + "server/proof?nonce=" + nonce), ct).ConfigureAwait(false);
        if (Routes.Classify(b) != Route.Public)
        {
            return true; // the handshake accepted only the pinned key
        }
        if (!res.IsSuccessStatusCode)
        {
            return false;
        }
        try
        {
            var p = await res.Content.ReadFromJsonAsync(ApiJson.Default.ServerProof, ct).ConfigureAwait(false);
            return p is not null && Proof.Verify(p, pin, serverId, nonce);
        }
        catch (JsonException)
        {
            return false;
        }
    }

    /// <summary>
    /// For public addresses: the system CAs and host name, as any browser (a tunnel in front of the server),
    /// or the server's own pinned key (a direct connection forwarded by the router, ADR-0039). Either way the
    /// server must also sign a fresh nonce with the pinned key before anything is sent (EnsureVerifiedAsync).
    /// </summary>
    private static SocketsHttpHandler CreatePublicHandler(string? pin = null) => new()
    {
        PooledConnectionLifetime = TimeSpan.FromMinutes(5),
        ConnectTimeout = TimeSpan.FromSeconds(10),
        SslOptions = new SslClientAuthenticationOptions
        {
            EnabledSslProtocols = SslProtocols.Tls12 | SslProtocols.Tls13,
            RemoteCertificateValidationCallback = (_, cert, _, errors) =>
                errors == SslPolicyErrors.None || (pin is not null && cert is not null && Fingerprint.Matches(pin, Fingerprint.Compute(cert))),
        },
    };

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
        if (observed is not null && Fingerprint.Matches(info.SpkiSha256, observed))
        {
            return new ProbeResult(NormalizeBase(baseUri), observed, info);
        }
        // Another key on the wire: only acceptable for a public domain in front of the server, with a
        // certificate the system trusts for that name, and if the server proves it holds the key it claims.
        if (Routes.Classify(baseUri) == Route.Public)
        {
            using var pub = new HttpClient(CreatePublicHandler(), disposeHandler: true) { Timeout = TimeSpan.FromSeconds(15) };
            try
            {
                if (await IdentityAtAsync(pub, NormalizeBase(baseUri), info.SpkiSha256, info.ServerId, ct).ConfigureAwait(false))
                {
                    return new ProbeResult(NormalizeBase(baseUri), info.SpkiSha256, info, ViaProxy: true);
                }
            }
            catch (HttpRequestException e)
            {
                throw new ApiException("presented key does not match the server identity", e);
            }
        }
        throw new ApiException(0, "service_unavailable", "presented key does not match the server identity");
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
        if (_public.IsValueCreated)
        {
            _public.Value.Dispose();
        }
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
        var failedOver = false;
        for (var attempt = 0; ; attempt++)
        {
            using var req = new HttpRequestMessage(method, Url(path));
            if (body is not null)
            {
                // Always a copy: sending disposes the request's content, and a retry (refresh, other address) resends it.
                req.Content = await CloneAsync(body, ct).ConfigureAwait(false);
            }
            if (authenticated && _accessToken is not null)
            {
                req.Headers.Authorization = new System.Net.Http.Headers.AuthenticationHeaderValue("Bearer", _accessToken);
            }
            HttpResponseMessage res;
            HttpRequestException? connectError = null;
            using var deadline = CancellationTokenSource.CreateLinkedTokenSource(ct);
            deadline.CancelAfter(RequestTimeout);
            try
            {
                await EnsureVerifiedAsync(_base, ct).ConfigureAwait(false);
                res = await Http(_base).SendAsync(req, HttpCompletionOption.ResponseContentRead, deadline.Token).ConfigureAwait(false);
            }
            catch (HttpRequestException e) when (ConnectFailure(e) && !failedOver)
            {
                connectError = e;
                res = null!;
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
            if (connectError is not null)
            {
                failedOver = true; // nothing was sent: try the server's other addresses once
                if (await FailoverAsync(ct).ConfigureAwait(false))
                {
                    attempt--;
                    continue;
                }
                throw new ApiException("server unreachable", connectError);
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
