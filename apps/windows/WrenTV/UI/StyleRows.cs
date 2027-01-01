using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using Windows.UI;
using WrenTV.Core;

namespace WrenTV.UI;

/// Choosing how subtitles look, one choice to a line: in Settings, and over
/// the film in the player.
sealed class SubtitleStyleRows : StackPanel
{
    /// Rebuilt only for what a drag of a slider doesn't change.
    readonly Border reset = new();

    public SubtitleStyleRows()
    {
        Draw();
        Loaded += (_, _) => { SubtitleStyle.Changed += Moved; Moved(); };
        Unloaded += (_, _) => SubtitleStyle.Changed -= Moved;
    }

    static SubtitleStyle Look { get => SubtitleStyle.Current; set => SubtitleStyle.Current = value; }

    /// Its room is kept while there's nothing to reset, so the rows don't move
    /// from under the pointer with the first change.
    void Moved()
    {
        var changed = Look != new SubtitleStyle();
        reset.Opacity = changed ? 1 : 0;
        if (reset.Child is Control c) c.IsEnabled = changed;
    }

    static string Key(double v) => v.ToString(System.Globalization.CultureInfo.InvariantCulture);

    void Draw()
    {
        Children.Clear();
        reset.Child = null;
        Row("Size", Kit.Segments(SubtitleStyle.Sizes.Select(s => (Key(s.Value), s.Short)), Key(Look.Size),
            k => Look = Look with { Size = double.Parse(k, System.Globalization.CultureInfo.InvariantCulture) }, [.. SubtitleStyle.Sizes.Select(s => s.Name)]));
        Row("Bold", Kit.Switch("Bold", Look.Bold, on => Look = Look with { Bold = on }));

        var tints = Ui.Row(2);
        var rings = new List<(string Id, Ellipse Ring)>();
        void Ring() { foreach (var (id, r) in rings) r.Stroke = Look.Hex == null && Look.Tint == id ? new SolidColorBrush(Tokens.Ember) : Kit.Clear; }
        TextBox hex = null!;
        Ellipse own = null!;
        void Own() => own.Fill = new SolidColorBrush(Color.FromArgb(255, Look.Rgb.R, Look.Rgb.G, Look.Rgb.B));
        foreach (var t in SubtitleStyle.Tints)
        {
            var ring = new Ellipse { Width = 30, Height = 30, StrokeThickness = 2 };
            rings.Add((t.Id, ring));
            var dot = new Ellipse { Width = 22, Height = 22, Fill = new SolidColorBrush(Color.FromArgb(255, t.R, t.G, t.B)) };
            var b = Kit.Named(Kit.Button(new Grid { Width = 36, Height = 36, Background = Kit.Clear, Children = { ring, dot } }, () =>
            {
                Look = Look with { Tint = t.Id, Hex = null };
                hex.Text = "";
                Ring();
                Own();
            }, UI.Look.Plain), t.Name);
            tints.Children.Add(b);
        }
        Row("Color", tints);

        // A whole code shows at once; a short or empty one once it's done.
        hex = Kit.Field("#FF8800", Look.Hex ?? "", 34);
        hex.Width = 110;
        hex.FontFamily = new FontFamily("Cascadia Mono, Consolas");
        Kit.Named(hex, "HEX color");
        var typing = false;
        void Take(string? h) { Look = Look with { Hex = h }; Ring(); Own(); }
        hex.TextChanged += (_, _) => { if (typing && hex.Text.Count(char.IsAsciiHexDigit) == 6 && SubtitleStyle.ParseHex(hex.Text) is { } h) Take(h); };
        void Done()
        {
            typing = false;
            if (hex.Text.Trim().Length == 0 || SubtitleStyle.ParseHex(hex.Text) != null) Take(SubtitleStyle.ParseHex(hex.Text));
            hex.Text = Look.Hex ?? "";
        }
        hex.GotFocus += (_, _) => typing = true;
        hex.LostFocus += (_, _) => Done();
        Kit.OnEnter(hex, Done);
        own = new Ellipse { Width = 24, Height = 24, Stroke = Kit.White(0.4), StrokeThickness = 1.5 };
        var pick = Kit.Named(Kit.Button(new Grid { Width = 34, Height = 34, Background = Kit.Clear, Children = { own } }, () =>
        {
            var (r, g, bl) = Look.Rgb;
            var picker = new ColorPicker { Color = Color.FromArgb(255, r, g, bl), IsAlphaEnabled = false, IsMoreButtonVisible = false, IsColorChannelTextInputVisible = false, HorizontalAlignment = HorizontalAlignment.Center };
            picker.ColorChanged += (_, e) =>
            {
                Take($"#{e.NewColor.R:X2}{e.NewColor.G:X2}{e.NewColor.B:X2}");
                hex.Text = Look.Hex ?? "";
            };
            Action close = null!;
            var done = Kit.Primary("Done", () => close());
            done.HorizontalAlignment = HorizontalAlignment.Center;
            close = Overlay.Sheet(Ui.Column(18, picker, done), 380);
        }, UI.Look.Plain), "Pick a color");
        Row("Custom color", Ui.Row(8, hex, pick));
        Ring();
        Own();

        Row("Background", Amount("Background", Look.Background, 1, v => Look = Look with { Background = v }));
        Row("Edge", Kit.Segments(SubtitleStyle.Edges, Look.Edge, k => Look = Look with { Edge = k }));
        Row("Rests on", Kit.Segments(SubtitleStyle.Places, Look.Place, k => Look = Look with { Place = k }));
        Row("Height", Amount("Height", Look.Raised, SubtitleStyle.Highest, v => Look = Look with { Raised = v }));
        var again = Kit.Soft("Reset", () => { Look = new SubtitleStyle(); Draw(); });
        again.HorizontalAlignment = HorizontalAlignment.Right;
        reset.Child = again;
        reset.Padding = new Thickness(0, 6, 0, 0);
        Children.Add(reset);
        Moved();
    }

    void Row(string title, FrameworkElement control)
    {
        var name = Ui.Text(title, 14, FontWeights.Medium);
        name.VerticalAlignment = VerticalAlignment.Center;
        control.VerticalAlignment = VerticalAlignment.Center;
        var g = Kit.Columns(12, (name, true), (control, false));
        g.MinHeight = 44;
        Children.Add(g);
    }

    static StackPanel Amount(string name, double now, double most, Action<double> set)
    {
        var said = Ui.Secondary("", 13);
        said.Width = 40;
        said.TextAlignment = TextAlignment.Right;
        said.VerticalAlignment = VerticalAlignment.Center;
        var s = Kit.Named(new Slider { Minimum = 0, Maximum = 100, StepFrequency = 1, Value = Math.Round(now / most * 100), Width = 190, IsThumbToolTipEnabled = false, VerticalAlignment = VerticalAlignment.Center }, name);
        void Say() => said.Text = $"{(int)s.Value}%";
        Say();
        s.ValueChanged += (_, e) => { Say(); set(e.NewValue / 100 * most); };
        return Ui.Row(8, s, said);
    }
}

/// The look on a made-up scene.
sealed class SubtitlePreview : Grid
{
    const string Words = "I’ll meet you by the harbor\nbefore the lights go out.";

    public SubtitlePreview()
    {
        Height = 170;
        CornerRadius = new CornerRadius(12);
        Background = new LinearGradientBrush
        {
            StartPoint = new(0, 0), EndPoint = new(0, 1),
            GradientStops =
            {
                new GradientStop { Color = Color.FromArgb(255, 41, 56, 92), Offset = 0 }, new GradientStop { Color = Color.FromArgb(255, 184, 115, 92), Offset = 0.5 },
                new GradientStop { Color = Color.FromArgb(255, 237, 199, 153), Offset = 1 },
            },
        };
        Draw();
        Loaded += (_, _) => { SubtitleStyle.Changed += Draw; Draw(); };
        Unloaded += (_, _) => SubtitleStyle.Changed -= Draw;
    }

    void Draw()
    {
        Children.Clear();
        var look = SubtitleStyle.Current;
        var line = Line(Words, 400);
        line.Margin = new Thickness(0, 0, 0, (look.Place == "screen" ? 4 : 18) + look.Raised * 180);
        Children.Add(line);
        Clip = new RectangleGeometry { Rect = new(0, 0, 4000, 170) };
    }

    /// A line of subtitles as the look has it, on a picture this tall.
    public static Border Line(string words, double height)
    {
        var look = SubtitleStyle.Current;
        var size = height * 0.053 * look.Size;
        TextBlock Text(Brush color, double x, double y) => new()
        {
            Text = words, FontSize = size, FontWeight = look.Bold ? FontWeights.Bold : FontWeights.SemiBold, Foreground = color, TextAlignment = TextAlignment.Center,
            Translation = new System.Numerics.Vector3((float)x, (float)y, 0),
        };
        var g = new Grid();
        // The outline is the same words set around them in black.
        var w = Math.Max(1, size * 0.06);
        if (look.Edge == "outline")
            foreach (var (x, y) in new[] { (-1, -1), (0, -1), (1, -1), (-1, 0), (1, 0), (-1, 1), (0, 1), (1, 1) }) g.Children.Add(Text(Kit.Black(1), x * w, y * w));
        else if (look.Edge == "shadow") g.Children.Add(Text(Kit.Black(0.8), w, w));
        g.Children.Add(Text(new SolidColorBrush(Color.FromArgb(255, look.Rgb.R, look.Rgb.G, look.Rgb.B)), 0, 0));
        return new Border
        {
            Child = g, Background = Kit.Black(look.Background), CornerRadius = new CornerRadius(size * 0.2), Padding = new Thickness(size * 0.35, size * 0.12, size * 0.35, size * 0.12),
            HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Bottom, IsHitTestVisible = false,
        };
    }
}
