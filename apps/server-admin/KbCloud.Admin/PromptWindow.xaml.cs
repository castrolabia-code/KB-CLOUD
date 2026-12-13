using System.Windows;
using System.Windows.Controls;

namespace KbCloud.Admin;

/// <summary>Small modal question: a message, optional text input or check box,
/// and buttons with real labels (MessageBox only offers Yes/No).</summary>
public partial class PromptWindow : Window
{
    private PromptWindow()
    {
        InitializeComponent();
    }

    /// <summary>Index of the button pressed, or null if the window was closed.</summary>
    public int? Choice { get; private set; }

    public static (int? Choice, bool Checked) Ask(Window? owner, string title, string message, string? checkLabel, params string[] buttons)
    {
        var w = Build(owner, title, message, buttons);
        if (checkLabel is not null)
        {
            w.Check.Content = checkLabel;
            w.Check.Visibility = Visibility.Visible;
        }
        w.ShowDialog();
        return (w.Choice, w.Check.IsChecked == true);
    }

    /// <summary>Asks for a name; null when cancelled or left empty.</summary>
    public static string? AskText(Window? owner, string title, string message, string initial = "")
    {
        var w = Build(owner, title, message, [Loc.T("common.ok"), Loc.T("common.cancel")]);
        w.Input.Text = initial;
        w.Input.Visibility = Visibility.Visible;
        w.Input.MaxLength = 255;
        w.Loaded += (_, _) =>
        {
            w.Input.Focus();
            var dot = initial.LastIndexOf('.');
            w.Input.Select(0, dot > 0 ? dot : initial.Length);
        };
        w.ShowDialog();
        var text = w.Input.Text.Trim();
        return w.Choice == 0 && text.Length > 0 ? text : null;
    }

    private static PromptWindow Build(Window? owner, string title, string message, string[] buttons)
    {
        var w = new PromptWindow { Title = title, Owner = owner };
        w.Message.Text = message;
        for (var i = 0; i < buttons.Length; i++)
        {
            var index = i;
            var b = new Button { Content = buttons[i], IsDefault = i == 0, IsCancel = i == buttons.Length - 1 };
            if (i == 0)
            {
                b.Style = (Style)Application.Current.FindResource("PrimaryButton");
            }
            b.Click += (_, _) =>
            {
                w.Choice = index;
                w.Close();
            };
            w.Buttons.Children.Add(b);
        }
        return w;
    }
}
