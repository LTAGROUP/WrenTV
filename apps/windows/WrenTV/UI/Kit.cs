using System.Numerics;
using Microsoft.UI.Input;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Hosting;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Markup;
using Microsoft.UI.Xaml.Media;
using Windows.UI;
using Windows.UI.Text;
using WrenTV.Core;

namespace WrenTV.UI;

// The app's own controls: buttons, chips, switches and motion, shared by the
// pages and the player so they look and move the same everywhere. The Mac
// app's Kit is the reference for sizes and colors.

/// Icons: code points that Segoe Fluent Icons (Windows 11) and Segoe MDL2
/// Assets (Windows 10) both have.
static class Glyph
{
    public const string Left = "\uE76B", Right = "\uE76C", Down = "\uE70D", Up = "\uE70E", Back = "\uE72B", Check = "\uE73E", Close = "\uE711",
        Search = "\uE721", Settings = "\uE713", Add = "\uE710", Delete = "\uE74D", Edit = "\uE70F", Bookmark = "\uE8A4", Download = "\uE896",
        Web = "\uE774", Refresh = "\uE72C", Play = "\uE768", Pause = "\uE769", Shuffle = "\uE8B1", Volume = "\uE767", Mute = "\uE74F",
        Captions = "\uE7F0", Info = "\uE946", Next = "\uE893", Previous = "\uE892", More = "\uE712", Pin = "\uE718", Unpin = "\uE77A", Lock = "\uE72E",
        Warning = "\uE7BA", OpenOut = "\uE8A7", Calendar = "\uE787", Movie = "\uE8B2", Tv = "\uE7F4", Grid = "\uE8A9", List = "\uE8FD",
        Sort = "\uE8CB", Filter = "\uE71C", Eye = "\uE890", Hide = "\uED1A", Server = "\uE968", SignOut = "\uE7E8", Star = "\uE734", StarOn = "\uE735", Bell = "\uEA8F",
        Sound = "\uE8D6", Clock = "\uE823", History = "\uE81C", Link = "\uE71B", Video = "\uE714", Library = "\uE8F1", MoveUp = "\uE74A", MoveDown = "\uE74B",
        Person = "\uE77B", People = "\uE716", Folder = "\uE838", FullScreen = "\uE740", SmallScreen = "\uE73F", Undo = "\uE7A7", Speed = "\uE916",
        Text = "\uE8D2", Live = "\uE93E", Remove = "\uE738", Gauge = "\uE9D9", Grip = "\uE76F", Heart = "\uEB51", Globe = "\uE774", Dislike = "\uE8E0",
        Layout = "\uE80A", Home = "\uE80F", Phone = "\uE8EA", Color = "\uE790", Stack = "\uE8F1", Cloud = "\uE753", Bolt = "\uE945", Fill = "\uE799";
}

enum Look
{
    /// The main action: cream with dark text.
    Primary,
    /// The same, sized for rows in a card.
    PrimarySoft,
    /// Everything else beside it: a faint capsule.
    Glass,
    /// The same, sized for rows in a card.
    Soft,
    /// A choice in a page's row of controls: cream when it's on.
    Chip,
    /// Words that do something, beside the page's real buttons.
    Quiet,
    /// Words that do something, in ember.
    Link,
    /// An icon in a circle.
    Round,
    /// The same with nothing behind it until the pointer is there.
    Bare,
    /// Nothing of its own: whatever is inside is the button.
    Plain,
    /// A line of a menu.
    Row,
}

static class Kit
{
    public static Color Alpha(Color c, double a) => Color.FromArgb((byte)Math.Round(255 * a), c.R, c.G, c.B);
    public static SolidColorBrush Cream(double a) => new(Alpha(Tokens.Text, a));
    public static SolidColorBrush White(double a) => new(Alpha(Color.FromArgb(255, 255, 255, 255), a));
    public static SolidColorBrush Black(double a) => new(Alpha(Color.FromArgb(255, 0, 0, 0), a));
    public static readonly Color ClearColor = Color.FromArgb(0, 255, 255, 255);
    public static SolidColorBrush Clear => new(ClearColor);

    /// "#RRGGBB" or "#RRGGBBAA".
    public static Color? Hex(string? s)
    {
        if (s is not { Length: 7 or 9 } || !uint.TryParse(s[1..], System.Globalization.NumberStyles.HexNumber, null, out var n)) return null;
        return s.Length == 7 ? Color.FromArgb(255, (byte)(n >> 16), (byte)(n >> 8), (byte)n) : Color.FromArgb((byte)n, (byte)(n >> 24), (byte)(n >> 16), (byte)(n >> 8));
    }

    /// Whether Windows is set to show animations.
    public static readonly bool Moves = Animations();
    static bool Animations() { try { return new Windows.UI.ViewManagement.UISettings().AnimationsEnabled; } catch { return true; } }

    // Buttons

    // A button that's only its background and what's in it: Windows' own
    // template has colors and movement of its own.
    static ControlTemplate? bare;
    static ControlTemplate Bare => bare ??= (ControlTemplate)XamlReader.Load("""
        <ControlTemplate xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation" xmlns:x="http://schemas.microsoft.com/winfx/2006/xaml" TargetType="Button">
          <Border Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}" BorderThickness="{TemplateBinding BorderThickness}" CornerRadius="{TemplateBinding CornerRadius}">
            <Border.BackgroundTransition><BrushTransition Duration="0:0:0.15" /></Border.BackgroundTransition>
            <ContentPresenter Content="{TemplateBinding Content}" Foreground="{TemplateBinding Foreground}" Padding="{TemplateBinding Padding}"
              HorizontalContentAlignment="{TemplateBinding HorizontalContentAlignment}" VerticalContentAlignment="{TemplateBinding VerticalContentAlignment}" />
          </Border>
        </ControlTemplate>
        """);

    /// How a button is drawn just now. Kept in its Tag.
    sealed class Skin
    {
        public Look Look;
        public bool Hover, On, Red;
        public Action<bool>? Hovered;
    }

    public static Button Button(object content, Action click, Look look = Look.Glass, string? tip = null, bool on = false, double size = 0, bool red = false)
    {
        var skin = new Skin { Look = look, On = on, Red = red };
        var b = new Worded
        {
            Template = Bare, Content = content, Tag = skin, MinWidth = 0, MinHeight = 0, FontWeight = FontWeights.Medium, UseSystemFocusVisuals = true,
            HorizontalContentAlignment = HorizontalAlignment.Center, VerticalContentAlignment = VerticalAlignment.Center, VerticalAlignment = VerticalAlignment.Center,
            BorderThickness = new Thickness(0), Padding = new Thickness(0), FontSize = 14,
        };
        void Size(double h, double pad, double font) { b.Height = h; b.Padding = new Thickness(pad, 0, pad, 0); b.FontSize = font; b.CornerRadius = new CornerRadius(h / 2); }
        switch (look)
        {
            case Look.Primary: Size(44, 24, 15); b.FontWeight = FontWeights.SemiBold; break;
            case Look.PrimarySoft: Size(36, 16, 13); b.FontWeight = FontWeights.SemiBold; break;
            case Look.Glass: Size(44, 20, 15); b.BorderThickness = new Thickness(1); break;
            case Look.Soft: Size(36, 15, 13); b.BorderThickness = new Thickness(1); break;
            case Look.Chip: Size(32, 14, 13); break;
            case Look.Quiet: b.Padding = new Thickness(0, 4, 0, 4); b.FontSize = 13.5; break;
            case Look.Link: b.Padding = new Thickness(10, 8, 10, 8); b.FontSize = 14; break;
            case Look.Round or Look.Bare:
                var s = size > 0 ? size : 44;
                Size(s, 0, s * 0.36);
                b.Width = s;
                if (look == Look.Round) b.BorderThickness = new Thickness(1);
                if (content is string g) b.Content = Ui.Icon(g, s * 0.36);
                break;
            case Look.Row: b.CornerRadius = new CornerRadius(7); b.HorizontalAlignment = b.HorizontalContentAlignment = HorizontalAlignment.Stretch; b.FontSize = 13.5; break;
            case Look.Plain: b.HorizontalContentAlignment = HorizontalAlignment.Stretch; b.VerticalContentAlignment = VerticalAlignment.Stretch; break;
        }
        Paint(b);
        Hoverable(b, h =>
        {
            skin.Hover = h;
            Paint(b);
            skin.Hovered?.Invoke(h);
        });
        if (look != Look.Row) Presses(b, look == Look.Plain ? 0.98 : 0.96);
        b.IsEnabledChanged += (_, _) => b.Opacity = b.IsEnabled ? 1 : 0.4;
        b.Click += (_, _) => click();
        if (tip != null) Overlay.Tip(b, tip);
        return b;
    }

    /// A button that screen readers call by the words in it, unless it has a
    /// name of its own.
    sealed class Worded : Button
    {
        protected override Microsoft.UI.Xaml.Automation.Peers.AutomationPeer OnCreateAutomationPeer() => new Peer(this);

        sealed class Peer(Worded b) : Microsoft.UI.Xaml.Automation.Peers.ButtonAutomationPeer(b)
        {
            protected override string GetNameCore() => base.GetNameCore() is { Length: > 0 } n ? n : string.Join(", ", Words(b.Content));
            static IEnumerable<string> Words(object? o) => o switch
            {
                TextBlock { Text.Length: > 0 } t => [t.Text],
                Panel p => p.Children.SelectMany(Words),
                Border x => Words(x.Child),
                _ => [],
            };
        }
    }

    static void Paint(Button b)
    {
        if (b.Tag is not Skin s) return;
        var (back, fore, edge) = s.Look switch
        {
            Look.Primary or Look.PrimarySoft => (s.Hover ? White(1) : Cream(1), new SolidColorBrush(Tokens.Ink), Clear),
            Look.Glass or Look.Soft => (Cream(s.Hover ? 0.2 : 0.11), new SolidColorBrush(s.Red ? Tokens.Bad : Tokens.Text), Cream(0.1)),
            Look.Chip => (s.On ? Cream(1) : Cream(s.Hover ? 0.16 : 0.08), new SolidColorBrush(s.On ? Tokens.Ink : Tokens.Text), Clear),
            Look.Quiet => (Clear, new SolidColorBrush(s.Hover ? Tokens.Text : Tokens.Muted), Clear),
            Look.Link => (Clear, new SolidColorBrush(s.Hover ? Tokens.Text : Tokens.EmberText), Clear),
            Look.Round or Look.Bare => (s.On ? new SolidColorBrush(Alpha(Tokens.Ember, 0.22)) : Cream(s.Hover ? 0.2 : s.Look == Look.Round ? 0.11 : 0),
                new SolidColorBrush(s.Red ? Tokens.Bad : s.On ? Tokens.EmberText : Tokens.Text), Cream(s.Look == Look.Round && !s.On ? 0.1 : 0)),
            Look.Row => (White(s.Hover ? 0.1 : 0), new SolidColorBrush(s.Red ? Tokens.Bad : Tokens.Text), Clear),
            _ => (Clear, new SolidColorBrush(Tokens.Text), Clear),
        };
        b.Background = back;
        b.Foreground = fore;
        b.BorderBrush = edge;
        if (s.Look is Look.Chip or Look.Round) AutomationProperties.SetItemStatus(b, s.On ? "Selected" : "");
    }

    /// Draws a chip or round button as chosen, or not.
    public static void SetOn(this Button b, bool on)
    {
        if (b.Tag is Skin s && s.On != on) { s.On = on; Paint(b); }
    }

    public static void OnHover(this Button b, Action<bool> f) { if (b.Tag is Skin s) s.Hovered += f; }

    /// Words with an icon before them. They take the button's color.
    public static StackPanel Label(string? glyph, string text, bool chevron = false, double icon = 14)
    {
        var p = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        if (glyph != null) p.Children.Add(new FontIcon { Glyph = glyph, FontSize = icon });
        p.Children.Add(new TextBlock { Text = text, VerticalAlignment = VerticalAlignment.Center, TextTrimming = TextTrimming.CharacterEllipsis });
        if (chevron) p.Children.Add(new FontIcon { Glyph = Glyph.Down, FontSize = 9, Opacity = 0.6, FontWeight = FontWeights.Bold });
        return p;
    }

    public static Button Primary(string text, Action click, string? glyph = null) => Button(Label(glyph, text), click, Look.Primary);
    public static Button Glass(string text, Action click, string? glyph = null, bool red = false) => Button(Label(glyph, text), click, Look.Glass, red: red);
    public static Button Soft(string text, Action click, string? glyph = null, bool red = false) => Button(Label(glyph, text), click, Look.Soft, red: red);
    public static Button Chip(string text, bool on, Action click, string? glyph = null) => Button(Label(glyph, text, icon: 13), click, Look.Chip, on: on);
    public static Button Quiet(string text, Action click, string? glyph = null) => Button(Label(glyph, text), click, Look.Quiet);
    public static Button Round(string glyph, string tip, Action click, double size = 44, bool on = false, bool filled = true, bool red = false) =>
        Named(Button(glyph, click, filled ? Look.Round : Look.Bare, tip, on, size, red), tip);

    public static T Named<T>(T e, string name) where T : DependencyObject { AutomationProperties.SetName(e, name); return e; }

    /// Fills the width of what it's in.
    public static Button Wide(Button b) { b.HorizontalAlignment = HorizontalAlignment.Stretch; return b; }

    /// A chip that opens a list to pick one thing from.
    public static Button Pick(string? glyph, IEnumerable<(string Key, string Name)> options, string selected, Action<string> pick, bool on = false) =>
        Pick(Look.Chip, glyph, options, selected, pick, on);

    /// The same for a row in a settings card.
    public static Button PickField(IEnumerable<(string Key, string Name)> options, string selected, Action<string> pick) => Pick(Look.Soft, null, options, selected, pick, false);

    static Button Pick(Look look, string? glyph, IEnumerable<(string Key, string Name)> options, string selected, Action<string> pick, bool on)
    {
        var list = options.ToList();
        var now = selected;
        var label = Label(glyph, "", chevron: true, icon: 13);
        var words = label.Children.OfType<TextBlock>().First();
        words.MaxWidth = 240;
        void Say() => words.Text = list.FirstOrDefault(o => o.Key == now).Name ?? list.FirstOrDefault().Name ?? "";
        Say();
        Button b = null!;
        b = Button(label, () => Menu.Toggle(b, () => list.Select(o => (UIElement)Menu.Row(o.Name, () =>
        {
            now = o.Key;
            Say();
            pick(o.Key);
        }, selected: o.Key == now))), look, on: on);
        return b;
    }

    /// An ember switch.
    public static Button Switch(string name, bool on, Action<bool> changed)
    {
        var knob = new Microsoft.UI.Xaml.Shapes.Ellipse { Width = 20, Height = 20, Fill = Cream(1), HorizontalAlignment = HorizontalAlignment.Left, Margin = new Thickness(3, 0, 0, 0) };
        knob.TranslationTransition = new Vector3Transition { Duration = TimeSpan.FromMilliseconds(180) };
        var track = new Border { Width = 44, Height = 26, CornerRadius = new CornerRadius(13), Child = knob, BackgroundTransition = new BrushTransition { Duration = TimeSpan.FromMilliseconds(180) } };
        Button b = null!;
        void Show()
        {
            track.Background = on ? new SolidColorBrush(Tokens.Ember) : Cream(0.18);
            knob.Translation = new Vector3(on ? 18 : 0, 0, 0);
            AutomationProperties.SetItemStatus(b, on ? "On" : "Off");
        }
        b = Named(Button(track, () => { on = !on; Show(); changed(on); }, Look.Plain), name);
        b.CornerRadius = new CornerRadius(13);
        Show();
        return b;
    }

    /// A few choices side by side, one of them on.
    public static Border Segments(IEnumerable<(string Key, string Name)> options, string selected, Action<string> pick, string[]? names = null)
    {
        var row = new StackPanel { Orientation = Orientation.Horizontal };
        var all = new List<(string Key, Button B)>();
        void Show(string key)
        {
            foreach (var (k, b) in all)
            {
                b.Background = Cream(k == key ? 0.17 : 0);
                b.Foreground = new SolidColorBrush(k == key ? Tokens.Text : Tokens.Muted);
                b.FontWeight = k == key ? FontWeights.SemiBold : FontWeights.Normal;
                AutomationProperties.SetItemStatus(b, k == key ? "Selected" : "");
            }
        }
        var i = 0;
        foreach (var (key, name) in options)
        {
            var b = new Button
            {
                Template = Bare, Content = new TextBlock { Text = name }, Padding = new Thickness(14, 6, 14, 7), CornerRadius = new CornerRadius(8), FontSize = 13,
                BorderThickness = new Thickness(0), MinWidth = 0, UseSystemFocusVisuals = true,
            };
            Named(b, names?[i++] ?? name);
            b.Click += (_, _) => { Show(key); pick(key); };
            all.Add((key, b));
            row.Children.Add(b);
        }
        Show(selected);
        return new Border { Child = row, Padding = new Thickness(3), CornerRadius = new CornerRadius(10), Background = Cream(0.08), VerticalAlignment = VerticalAlignment.Center, HorizontalAlignment = HorizontalAlignment.Left };
    }

    /// A line to type in.
    public static TextBox Field(string prompt, string text = "", double height = 46) => Dress(new TextBox { PlaceholderText = prompt, Text = text }, height, prompt);
    public static PasswordBox Secret(string prompt, double height = 46) => Dress(new PasswordBox { PlaceholderText = prompt }, height, prompt);

    static T Dress<T>(T c, double height, string name) where T : Control
    {
        c.Height = height;
        c.MinWidth = 0;
        c.FontSize = height > 40 ? 15 : 13;
        c.CornerRadius = new CornerRadius(height > 40 ? 12 : 9);
        c.Padding = new Thickness(height > 40 ? 16 : 12, (height - (height > 40 ? 23 : 20)) / 2, 8, 0);
        return Named(c, name);
    }

    public static void OnEnter(Control c, Action f) =>
        c.KeyDown += (_, e) => { if (e.Key == Windows.System.VirtualKey.Enter) { e.Handled = true; f(); } };

    // The pointer

    /// When a page last moved. Content moving under a still pointer reports a
    /// hover for every card it passes, which none of them should act on.
    public static long Scrolled;
    static readonly System.Reflection.PropertyInfo? cursor =
        typeof(UIElement).GetProperty("ProtectedCursor", System.Reflection.BindingFlags.Instance | System.Reflection.BindingFlags.NonPublic);
    static InputCursor? hand;

    /// The pointing hand over something that can be clicked.
    public static void Hand(UIElement e)
    {
        try { cursor?.SetValue(e, hand ??= InputSystemCursor.Create(InputSystemCursorShape.Hand)); } catch { }
    }

    /// Any other pointer over something.
    public static void Pointer(UIElement e, InputCursor c) => cursor?.SetValue(e, c);

    public static void Hoverable(FrameworkElement e, Action<bool> f, bool pointer = true)
    {
        var inside = false;
        void Set(bool on) { if (inside != on) { inside = on; f(on); } }
        e.PointerEntered += (_, a) => { if (a.Pointer.PointerDeviceType != PointerDeviceType.Touch) Set(true); };
        e.PointerExited += (_, _) => Set(false);
        e.PointerCanceled += (_, _) => Set(false);
        e.Unloaded += (_, _) => Set(false);
        if (pointer) Hand(e);
    }

    static void Presses(FrameworkElement e, double to)
    {
        if (!Moves) return;
        e.ScaleTransition = new Vector3Transition { Duration = TimeSpan.FromMilliseconds(130) };
        e.SizeChanged += (_, a) => e.CenterPoint = new Vector3((float)a.NewSize.Width / 2, (float)a.NewSize.Height / 2, 0);
        void Set(double s) => e.Scale = new Vector3((float)s, (float)s, 1);
        e.AddHandler(UIElement.PointerPressedEvent, new PointerEventHandler((_, _) => Set(to)), true);
        foreach (var up in new[] { UIElement.PointerReleasedEvent, UIElement.PointerExitedEvent, UIElement.PointerCanceledEvent, UIElement.PointerCaptureLostEvent })
            e.AddHandler(up, new PointerEventHandler((_, _) => Set(1)), true);
    }

    // Motion

    /// Eases a page's parts in one after another.
    public static T Rise<T>(T e, int order) where T : UIElement
    {
        if (!Moves) return e;
        e.Opacity = 0;
        e.Translation = new Vector3(0, 18, 0);
        App.OnUi(async () =>
        {
            await Task.Delay(80 + order * 60);
            e.OpacityTransition = new ScalarTransition { Duration = TimeSpan.FromMilliseconds(450) };
            e.TranslationTransition = new Vector3Transition { Duration = TimeSpan.FromMilliseconds(450) };
            e.Opacity = 1;
            e.Translation = Vector3.Zero;
        });
        return e;
    }

    public static T Fades<T>(T e, int ms = 200) where T : UIElement
    {
        e.OpacityTransition = new ScalarTransition { Duration = TimeSpan.FromMilliseconds(ms) };
        return e;
    }

    /// Fades in once it's on show.
    public static T FadeIn<T>(T e, int ms = 250) where T : FrameworkElement
    {
        if (!Moves) return e;
        e.Opacity = 0;
        e.Loaded += (_, _) => { Fades(e, ms); e.Opacity = 1; };
        return e;
    }

    /// Artwork that very slowly grows, drawn by the compositor so the page isn't.
    public static void Drift(FrameworkElement art, double to = 1.12, double seconds = 30)
    {
        if (!Moves) return;
        var v = ElementCompositionPreview.GetElementVisual(art);
        var middle = v.Compositor.CreateExpressionAnimation("Vector3(this.Target.Size.X / 2, this.Target.Size.Y / 2, 0)");
        v.StartAnimation("CenterPoint", middle);
        var grow = v.Compositor.CreateVector3KeyFrameAnimation();
        grow.InsertKeyFrame(0, Vector3.One);
        grow.InsertKeyFrame(1, new Vector3((float)to, (float)to, 1), v.Compositor.CreateCubicBezierEasingFunction(new Vector2(0, 0), new Vector2(0.58f, 1)));
        grow.Duration = TimeSpan.FromSeconds(seconds);
        v.StartAnimation("Scale", grow);
    }

    /// A bar that fills up over time, drawn the same way.
    public static void Fill(FrameworkElement bar, double seconds)
    {
        var v = ElementCompositionPreview.GetElementVisual(bar);
        var grow = v.Compositor.CreateScalarKeyFrameAnimation();
        grow.InsertKeyFrame(0, 0);
        grow.InsertKeyFrame(1, 1, v.Compositor.CreateLinearEasingFunction());
        grow.Duration = TimeSpan.FromSeconds(seconds);
        v.StartAnimation("Scale.X", grow);
    }

    // Boxes

    public static Border Line(double a = 0.07) => new() { Height = 1, Background = White(a) };
    public static Border Gap(double height) => new() { Height = height };

    /// The faint fill and hairline every card in the app sits on.
    public static Border Card(UIElement content, double padding = 20, double radius = 16) => new()
    {
        Child = content, Padding = new Thickness(padding), CornerRadius = new CornerRadius(radius), Background = new SolidColorBrush(Color.FromArgb(217, 29, 26, 34)),
        BorderBrush = White(0.07), BorderThickness = new Thickness(1),
    };

    /// A gradient along one direction: offsets with how solid the color is there.
    public static LinearGradientBrush Gradient(Color c, bool across, params (double At, double A)[] stops)
    {
        var g = new LinearGradientBrush { StartPoint = new(0, 0), EndPoint = across ? new(1, 0) : new(0, 1) };
        foreach (var (at, a) in stops) g.GradientStops.Add(new GradientStop { Offset = at, Color = Alpha(c, a) });
        return g;
    }

    public static Grid Columns(double spacing, params (UIElement E, bool Star)[] parts)
    {
        var g = new Grid { ColumnSpacing = spacing };
        for (var i = 0; i < parts.Length; i++)
        {
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = parts[i].Star ? new GridLength(1, GridUnitType.Star) : GridLength.Auto });
            Grid.SetColumn((FrameworkElement)parts[i].E, i);
            g.Children.Add(parts[i].E);
        }
        return g;
    }

    /// A page's section: a heading over a card of rows split by hairlines,
    /// with an optional note under it.
    public static StackPanel Section(string? title, string? subtitle, string? footer, params UIElement[] rows)
    {
        var p = new StackPanel { Spacing = 10 };
        if (title != null)
        {
            var head = Ui.Row(8, Ui.Title(title, 17));
            if (subtitle != null) head.Children.Add(Bottom(Ui.Secondary(subtitle, 13)));
            p.Children.Add(head);
        }
        var list = new StackPanel();
        foreach (var r in rows)
        {
            if (list.Children.Count > 0) list.Children.Add(Line(0.06));
            var box = new Border { Child = r, Padding = new Thickness(0, 12, 0, 12), MinHeight = 60 };
            if (r is FrameworkElement f) f.VerticalAlignment = VerticalAlignment.Center;
            list.Children.Add(box);
        }
        var card = Card(list, 0);
        card.Padding = new Thickness(20, 2, 20, 2);
        p.Children.Add(card);
        if (footer != null)
        {
            var f = Ui.Secondary(footer, 12, 6);
            f.Margin = new Thickness(4, 0, 4, 0);
            p.Children.Add(f);
        }
        return p;
    }

    static T Bottom<T>(T e) where T : FrameworkElement { e.VerticalAlignment = VerticalAlignment.Bottom; e.Margin = new Thickness(0, 0, 0, 1); return e; }

    /// One setting: its name, and a line about it, on the left; the control on
    /// the right.
    public static Grid Setting(string title, string? detail, UIElement? control)
    {
        var words = Ui.Column(2, Ui.Text(title, 14, FontWeights.Medium));
        if (!string.IsNullOrEmpty(detail)) words.Children.Add(Ui.Secondary(detail, 12.5, 4));
        words.VerticalAlignment = VerticalAlignment.Center;
        if (control is FrameworkElement f) f.VerticalAlignment = VerticalAlignment.Center;
        return control == null ? Columns(0, (words, true)) : Columns(16, (words, true), (control, false));
    }

    public static Grid Toggle(string title, string? detail, bool on, Action<bool> changed) => Setting(title, detail, Switch(title, on, changed));

    /// Quick, faint notice that something is under way.
    public static ProgressRing Spinner(double size = 32) => new()
    {
        IsActive = true, Width = size, Height = size, MinWidth = 0, MinHeight = 0, Foreground = new SolidColorBrush(Tokens.Ember), HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center,
    };
}

/// Rows of whatever fits, each row in the middle or from the left.
sealed class Flow : Panel
{
    public double Gap { get; init; } = 8;
    public double RowGap { get; init; } = 8;
    public bool Centered { get; init; }

    List<List<UIElement>> Rows(double width)
    {
        var rows = new List<List<UIElement>> { new() };
        double x = 0;
        foreach (var c in Children)
        {
            if (c.Visibility == Visibility.Collapsed) continue;
            if (x > 0 && x + c.DesiredSize.Width > width + 0.5) { rows.Add([]); x = 0; }
            rows[^1].Add(c);
            x += c.DesiredSize.Width + Gap;
        }
        return rows;
    }

    double Length(List<UIElement> row) => row.Sum(c => c.DesiredSize.Width) + Gap * Math.Max(0, row.Count - 1);
    static double Tallest(List<UIElement> row) => row.Count == 0 ? 0 : row.Max(c => c.DesiredSize.Height);

    protected override Windows.Foundation.Size MeasureOverride(Windows.Foundation.Size room)
    {
        foreach (var c in Children) c.Measure(new(room.Width, double.PositiveInfinity));
        var rows = Rows(room.Width);
        return new(double.IsInfinity(room.Width) ? rows.Max(Length) : Math.Min(room.Width, rows.Max(Length)), rows.Sum(Tallest) + RowGap * (rows.Count - 1));
    }

    protected override Windows.Foundation.Size ArrangeOverride(Windows.Foundation.Size size)
    {
        double y = 0;
        foreach (var row in Rows(size.Width))
        {
            var x = Centered ? Math.Max(0, (size.Width - Length(row)) / 2) : 0;
            var tall = Tallest(row);
            foreach (var c in row)
            {
                c.Arrange(new(x, y, c.DesiredSize.Width, tall));
                x += c.DesiredSize.Width + Gap;
            }
            y += tall + RowGap;
        }
        return size;
    }
}
