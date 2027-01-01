using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using Windows.Foundation;
using Windows.UI;
using WrenTV.Core;
using ShapePath = Microsoft.UI.Xaml.Shapes.Path;

namespace WrenTV.UI;

/// Profiles' monsters in their circles, and what goes round them.
static class Faces
{
    public static Color Ground(string avatar, string? color) => Kit.Hex(color) ?? Kit.Hex(Monster.Named(avatar)?.Color) ?? Tokens.Ember;

    public static Border Face(Profile p, double size, bool blinks = false) => Face(p.Avatar, p.Color, p.Name, size, blinks);
    public static Border Face(ProfileDraft p, double size, bool blinks = false) => Face(p.Avatar, p.Color, p.Name, size, blinks);

    /// A profile's monster in its circle. Its first letter stands in for a
    /// monster this app doesn't have.
    public static Border Face(string avatar, string? color, string name, double size, bool blinks = false)
    {
        UIElement inside;
        if (Monster.Named(avatar) is { } m)
        {
            var c = new Canvas { Width = 200, Height = 200 };
            var lids = m.Eyes.Select(e => new ScaleTransform { CenterX = e.X, CenterY = e.Y }).ToList();
            foreach (var s in m.Shapes)
            {
                var p = new ShapePath { Data = Outline(s.Path) };
                if (Kit.Hex(s.Fill) is { } f) p.Fill = new SolidColorBrush(f);
                if (Kit.Hex(s.Stroke) is { } k)
                {
                    p.Stroke = new SolidColorBrush(k);
                    p.StrokeThickness = s.Width;
                    p.StrokeStartLineCap = p.StrokeEndLineCap = PenLineCap.Round;
                    p.StrokeLineJoin = PenLineJoin.Round;
                }
                if (s.Eye >= 0 && s.Eye < lids.Count) p.RenderTransform = lids[s.Eye];
                c.Children.Add(p);
            }
            inside = new Viewbox { Child = c, Width = size, Height = size, Stretch = Stretch.Uniform };
            if (blinks && Kit.Moves && lids.Count > 0) c.Loaded += (_, _) => Blink(c, lids);
        }
        else inside = Letter(name, size);
        var b = new Border { Child = inside, Width = size, Height = size, CornerRadius = new CornerRadius(size / 2), Background = new SolidColorBrush(Ground(avatar, color)) };
        AutomationProperties.SetAccessibilityView(b, Microsoft.UI.Xaml.Automation.Peers.AccessibilityView.Raw);
        return b;
    }

    static async void Blink(FrameworkElement on, List<ScaleTransform> lids)
    {
        while (true)
        {
            await Task.Delay(Random.Shared.Next(2400, 6000));
            if (!on.IsLoaded) return;
            foreach (var l in lids) l.ScaleY = 0.1;
            await Task.Delay(130);
            foreach (var l in lids) l.ScaleY = 1;
        }
    }

    static TextBlock Letter(string name, double size)
    {
        var t = Ui.Title(name.Trim() is { Length: > 0 } n ? n[..1].ToUpperInvariant() : "?", size * 0.44);
        t.Foreground = Kit.White(1);
        t.HorizontalAlignment = HorizontalAlignment.Center;
        t.VerticalAlignment = VerticalAlignment.Center;
        return t;
    }

    /// "M L C Z", as the drawings are written.
    static PathGeometry Outline(string d)
    {
        var g = new PathGeometry();
        PathFigure? fig = null;
        var i = 0;
        double Num()
        {
            while (i < d.Length && (d[i] == ' ' || d[i] == ',')) i++;
            var from = i;
            if (i < d.Length && d[i] == '-') i++;
            while (i < d.Length && (char.IsAsciiDigit(d[i]) || d[i] == '.')) i++;
            return double.Parse(d.AsSpan(from, i - from), System.Globalization.CultureInfo.InvariantCulture);
        }
        Point P() => new(Num(), Num());
        var cmd = 'M';
        while (true)
        {
            while (i < d.Length && d[i] == ' ') i++;
            if (i >= d.Length) return g;
            if (char.IsAsciiLetter(d[i])) cmd = d[i++];
            switch (cmd)
            {
                case 'M': fig = new PathFigure { StartPoint = P(), IsClosed = false }; g.Figures.Add(fig); cmd = 'L'; break;
                case 'L': fig!.Segments.Add(new LineSegment { Point = P() }); break;
                case 'C': fig!.Segments.Add(new BezierSegment { Point1 = P(), Point2 = P(), Point3 = P() }); break;
                case 'Z': fig!.IsClosed = true; break;
                default: return g;
            }
        }
    }

    /// Whoever is watching: their monster, or their initial on a server that
    /// has no profiles.
    public static Border Viewer(double size) => App.State.Profile is { } p ? Face(p, size) : new Border
    {
        Child = Letter(App.State.ViewerName, size), Width = size, Height = size, CornerRadius = new CornerRadius(size / 2), Background = new SolidColorBrush(Tokens.Ember),
    };

    /// A face with something small on its corner: a lock, or a pencil.
    public static Grid Badged(UIElement face, string? glyph, double size, Color ground)
    {
        var g = new Grid();
        g.Children.Add(face);
        if (glyph != null)
            g.Children.Add(new Border
            {
                Child = Ui.Icon(glyph, size * 0.44), Width = size + 5, Height = size + 5, CornerRadius = new CornerRadius(size), Background = new SolidColorBrush(Tokens.RaisedHigh),
                BorderBrush = new SolidColorBrush(ground), BorderThickness = new Thickness(size * 0.12), HorizontalAlignment = HorizontalAlignment.Right, VerticalAlignment = VerticalAlignment.Bottom,
            });
        return g;
    }

    /// The dashed circle that adds someone.
    public static Grid Add(double size)
    {
        var g = new Grid { Width = size, Height = size };
        var line = size > 80 ? 2.5 : 2;
        g.Children.Add(new Ellipse
        {
            Fill = Kit.White(0.04), Stroke = Kit.White(0.24), StrokeThickness = line, StrokeDashArray = [size * 0.07 / line, size * 0.055 / line],
        });
        g.Children.Add(Ui.Icon(Glyph.Add, size * 0.26, Theme.SecondaryText));
        return g;
    }

    /// Everyone else on the account, in the profile menu.
    public static UIElement SwitchRow()
    {
        var state = App.State;
        var row = new StackPanel { Orientation = Orientation.Horizontal, Margin = new Thickness(0, 6, 0, 6) };
        void Cell(string name, string label, UIElement face, Action go)
        {
            var t = Ui.Text(name, 12.5, FontWeights.Medium);
            t.HorizontalAlignment = HorizontalAlignment.Center;
            t.MaxWidth = 68;
            ((FrameworkElement)face).HorizontalAlignment = HorizontalAlignment.Center;
            var b = Kit.Named(Kit.Button(Ui.Column(7, face, t), () => { Menu.Close(); go(); }, Look.Plain), label);
            b.Width = 74;
            b.Padding = new Thickness(0, 4, 0, 4);
            b.VerticalAlignment = VerticalAlignment.Top;
            row.Children.Add(b);
        }
        foreach (var p in state.Profiles.List.Where(p => p.Id != state.Profile?.Id))
            Cell(p.Name, $"Switch to {p.Name}" + (p.HasPin ? ", has a PIN" : ""), Badged(Face(p, 50), p.HasPin ? Glyph.Lock : null, 19, Tokens.Raised), () => state.SwitchTo(p));
        if (state.Profiles.CanManage) Cell("Add", "Add profile", Add(50), () => state.Profiles.Page = new(ProfileAsk.Add));
        return new ScrollViewer
        {
            Content = row, HorizontalScrollBarVisibility = ScrollBarVisibility.Auto, HorizontalScrollMode = ScrollMode.Enabled, VerticalScrollMode = ScrollMode.Disabled,
            VerticalScrollBarVisibility = ScrollBarVisibility.Disabled, MaxWidth = 274,
        };
    }
}
