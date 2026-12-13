using KbCloud.Client;
using Xunit;

namespace KbCloud.Client.Tests;

public class FingerprintTests
{
    [Fact]
    public void Format_groups_by_four_like_the_server()
    {
        Assert.Equal("AB6B:50E0:361B", Fingerprint.Format("ab6b50e0361b"));
    }

    [Fact]
    public void Matches_is_case_insensitive_and_requires_full_length()
    {
        var fp = new string('a', 64);
        Assert.True(Fingerprint.Matches(fp, fp.ToUpperInvariant()));
        Assert.False(Fingerprint.Matches(fp, new string('b', 64)));
        Assert.False(Fingerprint.Matches("aa", "aa"));
    }
}

public class CatalogTests
{
    [Theory]
    [InlineData("es", "Iniciar sesión")]
    [InlineData("en", "Sign in")]
    [InlineData("pt", "Entrar")]
    public void Loads_each_language(string lang, string expected)
    {
        Assert.Equal(expected, Catalog.Load(lang)["auth.signIn"]);
    }

    [Fact]
    public void Error_codes_with_dots_resolve()
    {
        var c = Catalog.Load("en");
        Assert.Equal("Incorrect username or password.", c.Error("auth.invalid_credentials"));
        Assert.Contains("overlaps", c.Error("storage.overlap"), StringComparison.Ordinal);
    }

    [Fact]
    public void Unknown_language_falls_back_to_spanish_and_missing_keys_are_visible()
    {
        var c = Catalog.Load("fr");
        Assert.Equal("es", c.Language);
        Assert.Equal("no.such.key", c["no.such.key"]);
    }

    [Fact]
    public void All_catalogs_have_the_same_keys()
    {
        var es = Catalog.Load("es").Keys.ToHashSet();
        foreach (var lang in new[] { "en", "pt" })
        {
            Assert.Equal(es.Order(), Catalog.Load(lang).Keys.Order());
        }
    }

    [Fact]
    public void Placeholders_are_replaced()
    {
        var c = Catalog.Load("es");
        Assert.Equal("Usuario bob creado.", c.T("web.users.created", ("name", "bob")));
    }

    [Theory]
    [InlineData("es-AR", "es")]
    [InlineData("pt-BR", "pt")]
    [InlineData("en-US", "en")]
    [InlineData("de-DE", "es")]
    public void Language_from_culture(string culture, string expected)
    {
        Assert.Equal(expected, Catalog.LanguageFor(new System.Globalization.CultureInfo(culture)));
    }
}
