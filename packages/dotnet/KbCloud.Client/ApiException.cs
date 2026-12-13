using System.Net;

namespace KbCloud.Client;

/// <summary>An API error with its stable code (packages/api-contracts ErrorCode);
/// translate it with <c>Catalog.Error(code)</c>, never show <see cref="Exception.Message"/> raw.</summary>
public sealed class ApiException : Exception
{
    public ApiException(HttpStatusCode status, string code, string message, string? requestId = null)
        : base(message)
    {
        Status = status;
        Code = code;
        RequestId = requestId;
    }

    public ApiException() : this(0, "internal_error", "internal error") { }

    public ApiException(string message) : this(0, "internal_error", message) { }

    public ApiException(string message, Exception inner) : base(message, inner) => Code = "service_unavailable";

    public HttpStatusCode Status { get; }

    public string Code { get; } = "internal_error";

    public string? RequestId { get; }
}
