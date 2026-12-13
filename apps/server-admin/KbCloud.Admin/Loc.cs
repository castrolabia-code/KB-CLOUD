using System.ComponentModel;
using KbCloud.Client;

namespace KbCloud.Admin;

/// <summary>Bindable translations: XAML binds this indexer with the i18n key
/// (Source = x:Static Loc.Instance) and code calls <see cref="T"/>.
/// Changing the language refreshes every binding.</summary>
public sealed class Loc : INotifyPropertyChanged
{
    public static Loc Instance { get; } = new();

    private Catalog _catalog = Catalog.Load("es");

    public event PropertyChangedEventHandler? PropertyChanged;

    public string Language
    {
        get => _catalog.Language;
        set
        {
            _catalog = Catalog.Load(value);
            PropertyChanged?.Invoke(this, new PropertyChangedEventArgs("Item[]"));
            PropertyChanged?.Invoke(this, new PropertyChangedEventArgs(nameof(Language)));
        }
    }

    public string this[string key] => _catalog[key];

    public static string T(string key, params (string Name, object Value)[] vars) => Instance._catalog.T(key, vars);

    public static string Error(string code) => Instance._catalog.Error(code);

    /// <summary>User-facing text for any failure; never shows raw exception text.</summary>
    public static string Error(Exception e) => e is ApiException api ? Instance._catalog.Error(api.Code) : Instance._catalog.Error("service_unavailable");
}
