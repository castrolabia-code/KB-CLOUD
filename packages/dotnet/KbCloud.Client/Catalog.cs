using System.Globalization;
using System.Reflection;
using System.Text.Json;

namespace KbCloud.Client;

/// <summary>The shared translation catalogs (packages/i18n/locales), embedded
/// in this assembly. Spanish is the source language and the fallback; a missing
/// key returns the key itself so gaps are visible.</summary>
public sealed class Catalog
{
    public static readonly IReadOnlyList<string> Languages = ["es", "en", "pt"];

    private readonly Dictionary<string, string> _strings;
    private readonly Dictionary<string, string> _fallback;

    private Catalog(string lang, Dictionary<string, string> strings, Dictionary<string, string> fallback)
    {
        Language = lang;
        _strings = strings;
        _fallback = fallback;
    }

    public string Language { get; }

    public static Catalog Load(string lang)
    {
        if (!Languages.Contains(lang))
        {
            lang = "es";
        }
        var es = Read("es");
        return new Catalog(lang, lang == "es" ? es : Read(lang), es);
    }

    /// <summary>Picks es/en/pt from a culture (es-AR → es, pt-BR → pt, others → es).</summary>
    public static string LanguageFor(CultureInfo culture)
    {
        ArgumentNullException.ThrowIfNull(culture);
        var two = culture.TwoLetterISOLanguageName;
        return Languages.Contains(two) ? two : "es";
    }

    public string this[string key] => T(key);

    public string T(string key, params (string Name, object Value)[] vars)
    {
        ArgumentNullException.ThrowIfNull(key);
        var s = _strings.GetValueOrDefault(key) ?? _fallback.GetValueOrDefault(key) ?? key;
        foreach (var (name, value) in vars)
        {
            s = s.Replace("{" + name + "}", Convert.ToString(value, CultureInfo.CurrentCulture), StringComparison.Ordinal);
        }
        return s;
    }

    /// <summary>Translates an API error code (errors.*).</summary>
    public string Error(string code) => T("errors." + code);

    public bool Contains(string key) => _strings.ContainsKey(key);

    internal IEnumerable<string> Keys => _strings.Keys;

    private static Dictionary<string, string> Read(string lang)
    {
        using var s = Assembly.GetExecutingAssembly().GetManifestResourceStream($"i18n.{lang}.json")
            ?? throw new InvalidOperationException($"catalog {lang} not embedded");
        using var doc = JsonDocument.Parse(s);
        var flat = new Dictionary<string, string>(StringComparer.Ordinal);
        Flatten(doc.RootElement, "", flat);
        return flat;
    }

    // Nested objects become dotted keys; error codes already contain dots
    // ("errors" → "storage.overlap") and end up as "errors.storage.overlap".
    private static void Flatten(JsonElement e, string prefix, Dictionary<string, string> into)
    {
        foreach (var p in e.EnumerateObject())
        {
            var key = prefix + p.Name;
            if (p.Value.ValueKind == JsonValueKind.Object)
            {
                Flatten(p.Value, key + ".", into);
            }
            else if (p.Value.ValueKind == JsonValueKind.String)
            {
                into[key] = p.Value.GetString()!;
            }
        }
    }
}
