namespace KbCloud.Client;

/// <summary>Persists the refresh token of a server session. Implementations must
/// protect it at rest (DPAPI on Windows, Keystore on Android); never write it
/// to logs, settings files or URLs.</summary>
public interface ITokenStore
{
    string? Load(string serverId);

    void Save(string serverId, string refreshToken);

    void Clear(string serverId);
}

/// <summary>Keeps tokens in memory only (tests, "don't remember me").</summary>
public sealed class InMemoryTokenStore : ITokenStore
{
    private readonly Dictionary<string, string> _tokens = [];
    private readonly Lock _lock = new();

    public string? Load(string serverId)
    {
        lock (_lock)
        {
            return _tokens.GetValueOrDefault(serverId);
        }
    }

    public void Save(string serverId, string refreshToken)
    {
        lock (_lock)
        {
            _tokens[serverId] = refreshToken;
        }
    }

    public void Clear(string serverId)
    {
        lock (_lock)
        {
            _tokens.Remove(serverId);
        }
    }
}
