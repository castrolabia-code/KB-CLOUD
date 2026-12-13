using System.Globalization;
using System.Windows.Data;

namespace KbCloud.Admin;

public static class Format
{
    private static readonly string[] Units = ["B", "KB", "MB", "GB", "TB", "PB"];

    public static string Bytes(long? n)
    {
        if (n is not long v)
        {
            return Loc.T("common.unavailable");
        }
        double d = v;
        var i = 0;
        while (d >= 1024 && i < Units.Length - 1)
        {
            d /= 1024;
            i++;
        }
        return d.ToString(d < 10 && i > 0 ? "0.#" : "0", CultureInfo.CurrentCulture) + " " + Units[i];
    }

    public static string Date(DateTimeOffset? d) =>
        d is DateTimeOffset v ? v.ToLocalTime().ToString("g", CultureInfo.CurrentCulture) : Loc.T("common.unavailable");

    public static string Duration(long? s)
    {
        if (s is not long v)
        {
            return Loc.T("common.unavailable");
        }
        var t = TimeSpan.FromSeconds(v);
        return t.TotalDays >= 1 ? $"{(int)t.TotalDays} d {t.Hours} h" : t.TotalHours >= 1 ? $"{t.Hours} h {t.Minutes} min" : $"{t.Minutes} min";
    }
}

/// <summary>Translates an enum-like API value: ConverterParameter is the key prefix (e.g. "storage.status.").</summary>
public sealed class KeyConverter : IValueConverter
{
    public object Convert(object value, Type targetType, object parameter, CultureInfo culture) =>
        Loc.T((parameter as string ?? "") + value);

    public object ConvertBack(object value, Type targetType, object parameter, CultureInfo culture) => throw new NotSupportedException();
}

public sealed class BytesConverter : IValueConverter
{
    public object Convert(object value, Type targetType, object parameter, CultureInfo culture) => Format.Bytes(value as long?);

    public object ConvertBack(object value, Type targetType, object parameter, CultureInfo culture) => throw new NotSupportedException();
}

public sealed class DateConverter : IValueConverter
{
    public object Convert(object value, Type targetType, object parameter, CultureInfo culture) => Format.Date(value as DateTimeOffset?);

    public object ConvertBack(object value, Type targetType, object parameter, CultureInfo culture) => throw new NotSupportedException();
}
