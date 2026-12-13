using System.Windows;

namespace KbCloud.Wpf;

public static class Snapshots
{
    /// <summary>
    /// Renders a window's client area (window background + content) to PNG without showing it,
    /// so no Loaded handler runs and nothing touches the network. Used by the CI to look at the UI.
    /// </summary>
    public static void Save(Window w, string dir, string name)
    {
        var content = (FrameworkElement)w.Content;
        var width = double.IsNaN(w.Width) ? 800 : w.Width - 16;
        var height = double.IsNaN(w.Height) ? double.PositiveInfinity : w.Height - 39;
        content.Measure(new Size(width, height));
        var h = Math.Ceiling(double.IsInfinity(height) ? content.DesiredSize.Height : height);
        content.Arrange(new Rect(0, 0, width, h));
        content.UpdateLayout();
        var bmp = new System.Windows.Media.Imaging.RenderTargetBitmap((int)width, (int)h, 96, 96, System.Windows.Media.PixelFormats.Pbgra32);
        var bg = new System.Windows.Media.DrawingVisual();
        using (var dc = bg.RenderOpen())
        {
            // What Windows paints behind the content: the window's own background.
            dc.DrawRectangle(w.Background ?? System.Windows.SystemColors.WindowBrush, null, new Rect(0, 0, width, h));
        }
        bmp.Render(bg);
        bmp.Render(content);
        var png = new System.Windows.Media.Imaging.PngBitmapEncoder();
        png.Frames.Add(System.Windows.Media.Imaging.BitmapFrame.Create(bmp));
        System.IO.Directory.CreateDirectory(dir);
        using var f = System.IO.File.Create(System.IO.Path.Combine(dir, name + ".png"));
        png.Save(f);
    }
}
