using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Media.Imaging;
using Windows.UI;
using Windows.UI.Text;
using WrenTV.Core;

namespace WrenTV.UI;

static class Theme
{
    public static readonly Color Ember = Tokens.Ember;
    public static readonly Color EmberLight = Color.FromArgb(255, 0xEA, 0x63, 0x45);
    public static readonly Color EmberDark = Color.FromArgb(255, 0xC2, 0x3D, 0x21);
    public static readonly Color Ink = Tokens.Ink;
    public static readonly Color Base = Tokens.Background;
    public static readonly Color Surface = Tokens.Raised;
    public static readonly Color Cream = Tokens.Text;
    public static readonly Color Bad = Tokens.Bad;

    public static SolidColorBrush Brush(Color c) => new(c);
    public static SolidColorBrush Brush(Color c, double opacity) => new(c) { Opacity = opacity };
    public static readonly SolidColorBrush EmberBrush = new(Ember);
    public static readonly SolidColorBrush SecondaryText = new(Tokens.Muted);
    public static readonly SolidColorBrush TertiaryText = new(Tokens.Faint);
    public static readonly SolidColorBrush CardBrush = new(Color.FromArgb(0x14, 0xFF, 0xFF, 0xFF));
    public static readonly SolidColorBrush CardBorder = new(Color.FromArgb(0x1A, 0xFF, 0xFF, 0xFF));

    /// The brand's accent in place of the Windows accent colour.
    public static void Apply(ResourceDictionary r)
    {
        var dark = new ResourceDictionary();
        void C(string k, Color c) { dark[k] = c; r[k] = c; }
        void B(string k, Color c) { dark[k] = new SolidColorBrush(c); r[k] = new SolidColorBrush(c); }
        C("SystemAccentColor", Ember);
        C("SystemAccentColorLight1", EmberLight);
        C("SystemAccentColorLight2", EmberLight);
        C("SystemAccentColorLight3", Cream);
        C("SystemAccentColorDark1", EmberDark);
        C("SystemAccentColorDark2", EmberDark);
        C("SystemAccentColorDark3", EmberDark);
        B("AccentFillColorDefaultBrush", Ember);
        B("AccentFillColorSecondaryBrush", EmberLight);
        B("AccentFillColorTertiaryBrush", EmberDark);
        B("AccentTextFillColorPrimaryBrush", EmberLight);
        B("AccentTextFillColorSecondaryBrush", EmberLight);
        B("AccentTextFillColorTertiaryBrush", Ember);
        B("TextOnAccentFillColorPrimaryBrush", Colors.White);
        B("NavigationViewSelectionIndicatorForeground", Ember);
        B("HyperlinkButtonForeground", EmberLight);
        B("WindowBackground", Base);
        // Lines to type in: dark, with a cream edge once they have the focus.
        B("TextControlBackground", Kit.Alpha(Base, 0.6));
        B("TextControlBackgroundPointerOver", Kit.Alpha(Base, 0.75));
        B("TextControlBackgroundFocused", Kit.Alpha(Base, 0.75));
        B("TextControlBorderBrush", Color.FromArgb(0x24, 255, 255, 255));
        B("TextControlBorderBrushPointerOver", Color.FromArgb(0x38, 255, 255, 255));
        B("TextControlBorderBrushFocused", Kit.Alpha(Cream, 0.45));
        B("TextControlForeground", Cream);
        B("TextControlForegroundPointerOver", Cream);
        B("TextControlForegroundFocused", Cream);
        B("TextControlPlaceholderForeground", Tokens.Muted);
        B("TextControlPlaceholderForegroundPointerOver", Tokens.Muted);
        B("TextControlPlaceholderForegroundFocused", Tokens.Muted);
        dark["TextControlBorderThemeThickness"] = dark["TextControlBorderThemeThicknessFocused"] = new Thickness(1);
        r["TextControlBorderThemeThickness"] = r["TextControlBorderThemeThicknessFocused"] = new Thickness(1);
        r.ThemeDictionaries["Dark"] = dark;
    }

    static class Colors
    {
        public static readonly Color White = Color.FromArgb(255, 255, 255, 255);
    }
}

/// Small builders so pages read like layouts rather than property soup.
static class Ui
{
    public static TextBlock Text(string text, double size = 14, FontWeight? weight = null, Brush? color = null, int maxLines = 0, bool wrap = false) => new()
    {
        Text = text,
        FontSize = size,
        FontWeight = weight ?? FontWeights.Normal,
        Foreground = color ?? new SolidColorBrush(Theme.Cream),
        TextTrimming = TextTrimming.CharacterEllipsis,
        TextWrapping = wrap || maxLines > 1 ? TextWrapping.WrapWholeWords : TextWrapping.NoWrap,
        MaxLines = maxLines,
    };

    /// Figtree, for titles; everything else keeps the system's font.
    public static readonly FontFamily Heading = new("ms-appx:///Assets/Fonts/Figtree-Bold.ttf#Figtree, Segoe UI Variable Display, Segoe UI");

    public static TextBlock Title(string text, double size = 28)
    {
        var t = Text(text, size, FontWeights.Bold);
        t.FontFamily = Heading;
        return t;
    }
    public static TextBlock Secondary(string text, double size = 13, int maxLines = 1) => Text(text, size, color: Theme.SecondaryText, maxLines: maxLines);

    public static FontIcon Icon(string glyph, double size = 16, Brush? color = null)
    {
        var i = new FontIcon { Glyph = glyph, FontSize = size };
        if (color != null) i.Foreground = color;
        return i;
    }

    public static StackPanel Row(double spacing, params UIElement[] children)
    {
        var p = new StackPanel { Orientation = Orientation.Horizontal, Spacing = spacing };
        foreach (var c in children) p.Children.Add(c);
        return p;
    }

    public static StackPanel Column(double spacing, params UIElement[] children)
    {
        var p = new StackPanel { Spacing = spacing };
        foreach (var c in children) p.Children.Add(c);
        return p;
    }

    /// The same colours whether the button is resting, hovered or pressed.
    static void Paint(Button b, Color back, Color fore)
    {
        foreach (var state in new[] { "", "PointerOver", "Pressed" })
        {
            b.Resources["ButtonBackground" + state] = new SolidColorBrush(back) { Opacity = state == "" ? 1 : 0.88 };
            b.Resources["ButtonForeground" + state] = new SolidColorBrush(fore);
        }
    }

    /// A remote image that fills its box, decoded at about the size shown.
    public static Image Image(Uri? url, int decodeWidth = 0, Stretch stretch = Stretch.UniformToFill)
    {
        var img = new Image { Stretch = stretch };
        if (url != null)
        {
            var bmp = new BitmapImage { UriSource = url };
            if (decodeWidth > 0) bmp.DecodePixelWidth = decodeWidth;
            img.Source = bmp;
        }
        return img;
    }

    /// Runs once a picture is there to show. The control's own word for it is
    /// lost when its page is left while it loads, and the picture would never
    /// fade in; so the bitmap is listened to as well, and asked on coming back.
    public static void There(Image img, Action f)
    {
        var done = false;
        void Now() { if (done) return; done = true; f(); }
        img.ImageOpened += (_, _) => Now();
        if (img.Source is not BitmapImage bmp) return;
        bmp.ImageOpened += (_, _) => Now();
        var before = false;
        img.Loaded += (_, _) =>
        {
            if (done) return;
            if (bmp.PixelWidth > 0) Now();
            else if (before) { img.Source = null; img.Source = bmp; }
            before = true;
        };
    }

    public static Image Asset(string name, double height)
    {
        var path = Path.Combine(AppContext.BaseDirectory, "Assets", name);
        return new Image { Source = new BitmapImage(new Uri(path)), Height = height, Stretch = Stretch.Uniform, HorizontalAlignment = HorizontalAlignment.Left };
    }

    /// A rounded box clipping its content, with a dark placeholder underneath.
    public static Border Frame(UIElement content, double width, double height, double radius = 10) => new()
    {
        Width = width,
        Height = height,
        CornerRadius = new CornerRadius(radius),
        Background = new SolidColorBrush(Theme.Surface),
        Child = content,
    };

    /// A small quality or rating tag ("4K", "DOLBY VISION").
    public static Border Badge(string text)
    {
        var t = Text(text.ToUpperInvariant(), 10, FontWeights.Bold, Kit.White(0.9));
        t.CharacterSpacing = 40;
        return new() { Background = Kit.White(0.16), CornerRadius = new CornerRadius(4), Padding = new Thickness(6, 2, 6, 3), VerticalAlignment = VerticalAlignment.Center, Child = t };
    }

    public static ProgressBar Progress(double fraction) => new()
    {
        Minimum = 0,
        Maximum = 1,
        Value = fraction,
        Height = 4,
        MinHeight = 4,
        CornerRadius = new CornerRadius(2),
        Foreground = Theme.EmberBrush,
        Background = new SolidColorBrush(Color.FromArgb(0x50, 0, 0, 0)),
    };

    public static InfoBar Error(string message) => new()
    {
        Severity = InfoBarSeverity.Error,
        Message = message,
        IsOpen = true,
        IsClosable = true,
    };

    public static void Open(Uri url) => _ = Windows.System.Launcher.LaunchUriAsync(url);
}

static class Format
{
    public static string Duration(double seconds)
    {
        if (!double.IsFinite(seconds) || seconds < 0) seconds = 0;
        var t = TimeSpan.FromSeconds(seconds);
        return t.TotalHours >= 1 ? $"{(int)t.TotalHours}:{t.Minutes:00}:{t.Seconds:00}" : $"{t.Minutes}:{t.Seconds:00}";
    }

    public static string Runtime(int minutes) => minutes >= 60 ? $"{minutes / 60}h {minutes % 60}m" : $"{minutes}m";

    public static string TimeLeft(WatchState p)
    {
        var left = (int)Math.Max(0, (p.Duration - p.Position) / 60);
        return left >= 60 ? $"{left / 60}h {left % 60}m left" : $"{left}m left";
    }

    /// The same, or null with next to nothing left or nothing known.
    public static string? Left(WatchState? p) => p is { Duration: > 0 } && p.Duration - p.Position > 60 ? TimeLeft(p) : null;

    /// A day that hasn't come yet: "Tomorrow", "Dec 31", "Mar 5, 2027". Null for the rest.
    public static string? ComingDay(string? day)
    {
        if (!DateTime.TryParseExact(day, "yyyy-MM-dd", System.Globalization.CultureInfo.InvariantCulture, System.Globalization.DateTimeStyles.None, out var d) || d < DateTime.Today) return null;
        if (d == DateTime.Today) return "Today";
        if (d == DateTime.Today.AddDays(1)) return "Tomorrow";
        return d.ToString(d.Year == DateTime.Today.Year ? "MMM d" : "MMM d, yyyy");
    }

    /// When a film that isn't out at home yet will be.
    public static string ComingLine(string? day) => ComingDay(day) is { } d ? $"At home {d}" : "Coming soon";

    public static string Size(long bytes)
    {
        string[] u = ["B", "KB", "MB", "GB", "TB"];
        double v = bytes;
        var i = 0;
        while (v >= 1024 && i < u.Length - 1) { v /= 1024; i++; }
        return $"{v:0.#} {u[i]}";
    }

    /// "2019 · 2h 10m · PG-13" style line.
    public static string Meta(Item i)
    {
        var parts = new List<string>();
        if (i.Kind == "episode") parts.Add(i.EpisodeLabel);
        if (i.Year is { } y) parts.Add(y.ToString());
        if (i.RuntimeMin is > 0 and var m) parts.Add(Runtime(m));
        if (!string.IsNullOrEmpty(i.ContentRating)) parts.Add(i.ContentRating!);
        if (i.Kind == "show" && i.ChildCount is > 0 and var n) parts.Add(n == 1 ? "1 season" : $"{n} seasons");
        return string.Join(" · ", parts);
    }

    public static PlayTarget Target(Item i, bool fromStart = false, string? fileId = null) =>
        i.Kind == "episode"
            ? new PlayTarget(i.Id, i.ShowTitle ?? i.Title, $"{i.EpisodeLabel} · {i.Title}", fromStart, fileId)
            : new PlayTarget(i.Id, i.Title, i.Year?.ToString(), fromStart, fileId);
}
