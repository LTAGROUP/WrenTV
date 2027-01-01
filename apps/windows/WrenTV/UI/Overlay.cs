using System.Numerics;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Windows.Foundation;
using Windows.System;
using Windows.UI;
using WrenTV.Core;

namespace WrenTV.UI;

/// What's drawn over everything in the window: menus, sheets, button names
/// and the few words said at the bottom.
static class Overlay
{
    /// Fills the window, on top of everything. Set by the window.
    public static readonly Grid Root = new();
    static readonly Grid sheets = new(), menus = new(), words = new() { IsHitTestVisible = false };

    static Overlay()
    {
        Root.Children.Add(sheets);
        Root.Children.Add(menus);
        Root.Children.Add(words);
    }

    /// A sheet or a menu is up, so keys are theirs.
    public static bool Busy => sheets.Children.Count > 0 || menus.Children.Count > 0;
    public static event Action? Changed;

    internal static Grid Menus => menus;
    internal static void Told() => Changed?.Invoke();

    /// Closes the menu, or else the top sheet. False when neither is up.
    public static bool Close()
    {
        if (Menu.Close()) return true;
        if (sheets.Children.LastOrDefault() is not FrameworkElement { Tag: Action close }) return false;
        close();
        return true;
    }

    public static Rect Where(FrameworkElement e)
    {
        try { return e.TransformToVisual(Root).TransformBounds(new Rect(0, 0, e.ActualWidth, e.ActualHeight)); } catch { return default; }
    }

    // Button names

    static long tipped;
    static Border? tip;

    /// A button's name, over it once the pointer rests there.
    public static void Tip(FrameworkElement e, string text) => Tip(e, () => text);

    public static void Tip(FrameworkElement e, Func<string> text)
    {
        var over = 0;
        Border? mine = null;
        void Hide()
        {
            over++;
            if (mine == null) return;
            words.Children.Remove(mine);
            if (tip == mine) tip = null;
            mine = null;
            tipped = Environment.TickCount64;
        }
        AutomationProperties.SetName(e, text());
        e.PointerEntered += async (_, a) =>
        {
            if (a.Pointer.PointerDeviceType == Microsoft.UI.Input.PointerDeviceType.Touch) return;
            var id = ++over;
            // Just long enough not to flash on the way past.
            if (Environment.TickCount64 - tipped > 300) await Task.Delay(120);
            if (id != over || !e.IsLoaded || mine != null) return;
            var at = Where(e);
            var said = text();
            if (said.Length == 0 || at.Width == 0) return;
            mine = new Border
            {
                Child = Ui.Text(said, 12, FontWeights.Medium), Background = new SolidColorBrush(Tokens.RaisedHigh), CornerRadius = new CornerRadius(7),
                Padding = new Thickness(9, 4, 9, 6), HorizontalAlignment = HorizontalAlignment.Left, VerticalAlignment = VerticalAlignment.Top,
            };
            mine.Measure(new Size(double.PositiveInfinity, double.PositiveInfinity));
            double w = mine.DesiredSize.Width, x = Math.Clamp(at.X + at.Width / 2 - w / 2, 8, Math.Max(8, Root.ActualWidth - w - 8));
            var y = at.Y - mine.DesiredSize.Height - 6;
            mine.Margin = new Thickness(x, y < 4 ? at.Bottom + 6 : y, 0, 0);
            if (tip != null) words.Children.Remove(tip);
            tip = mine;
            words.Children.Add(mine);
        };
        e.PointerExited += (_, _) => Hide();
        e.PointerCanceled += (_, _) => Hide();
        e.Unloaded += (_, _) => Hide();
        e.AddHandler(UIElement.PointerPressedEvent, new PointerEventHandler((_, _) => Hide()), true);
    }

    // Said at the bottom

    static Border? toast;
    static int said;

    public static async void Say(string text)
    {
        var id = ++said;
        if (toast != null) words.Children.Remove(toast);
        var t = Ui.Text(text, 13.5, FontWeights.Medium, maxLines: 3);
        t.TextAlignment = TextAlignment.Center;
        var b = toast = Kit.FadeIn(new Border
        {
            Child = t, Background = new SolidColorBrush(Tokens.RaisedHigh), CornerRadius = new CornerRadius(20), BorderBrush = Kit.White(0.1), BorderThickness = new Thickness(1),
            Padding = new Thickness(18, 9, 18, 11), Margin = new Thickness(60, 0, 60, 28), HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Bottom,
        });
        AutomationProperties.SetLiveSetting(t, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        words.Children.Add(b);
        await Task.Delay(3200);
        if (id != said) return;
        b.Opacity = 0;
        await Task.Delay(260);
        words.Children.Remove(b);
        if (toast == b) toast = null;
    }

    // Sheets

    /// Puts something in the middle of the window over the rest. Returns what
    /// closes it; closed is told either way.
    public static Action Sheet(FrameworkElement content, double width = 420, Action? closed = null, bool card = true)
    {
        var layer = new Grid { Background = Kit.Black(0.6), TabFocusNavigation = KeyboardNavigationMode.Cycle };
        var open = true;
        void Close()
        {
            if (!open) return;
            open = false;
            Menu.Close();
            sheets.Children.Remove(layer);
            closed?.Invoke();
            Told();
        }
        layer.Tag = (Action)Close;
        layer.PointerPressed += (_, e) => { if (ReferenceEquals(e.OriginalSource, layer)) { e.Handled = true; Close(); } };
        FrameworkElement box = card
            ? new Border
            {
                Child = content, Width = width, Padding = new Thickness(24), CornerRadius = new CornerRadius(20), Background = new SolidColorBrush(Tokens.Panel),
                BorderBrush = Kit.White(0.09), BorderThickness = new Thickness(1),
            }
            : content;
        box.HorizontalAlignment = HorizontalAlignment.Center;
        box.VerticalAlignment = VerticalAlignment.Center;
        layer.Children.Add(box);
        sheets.Children.Add(Kit.FadeIn(layer, 180));
        layer.Loaded += (_, _) =>
        {
            if (FocusManager.FindFirstFocusableElement(box) is Control c) c.Focus(FocusState.Programmatic);
        };
        Told();
        return Close;
    }

    public static Task<bool> Confirm(string title, string message, string action, bool red = true)
    {
        var done = new TaskCompletionSource<bool>();
        Action close = null!;
        var yes = false;
        var words = Ui.Secondary(message, 14, 8);
        words.TextAlignment = TextAlignment.Center;
        var head = Ui.Title(title, 22);
        head.TextAlignment = TextAlignment.Center;
        head.TextWrapping = TextWrapping.WrapWholeWords;
        var row = Ui.Row(10, Kit.Glass("Cancel", () => close()), red ? Kit.Glass(action, Go, red: true) : Kit.Primary(action, Go));
        row.HorizontalAlignment = HorizontalAlignment.Center;
        void Go() { yes = true; close(); }
        close = Sheet(Ui.Column(18, head, words, row), closed: () => done.TrySetResult(yes));
        return done.Task;
    }
}

/// A menu of the app's own, over the page or the player.
static class Menu
{
    static Border? panel;
    static FrameworkElement? anchor;
    static Func<IEnumerable<UIElement>>? make;
    static StackPanel? list;
    static ScrollViewer? scroll;
    static Point? point;
    static bool above;
    static UIElement? before;
    static Action? gone;
    /// The line that's ticked, which a long menu opens at.
    static Button? ticked;

    public static bool IsOpen => panel != null;
    public static bool Over(FrameworkElement a) => panel != null && anchor == a;

    /// Opens a button's menu, or closes it when it's the one that's open.
    public static void Toggle(FrameworkElement a, Func<IEnumerable<UIElement>> lines, bool above = false, double minWidth = 200, Action? closed = null)
    {
        if (Over(a)) { Close(); return; }
        Show(a, null, lines, above, minWidth, closed);
    }

    /// Opens a menu where the pointer is.
    public static void At(Point p, Func<IEnumerable<UIElement>> lines) => Show(null, p, lines, false, 236, null);

    static void Show(FrameworkElement? a, Point? p, Func<IEnumerable<UIElement>> lines, bool over, double minWidth, Action? closed)
    {
        Close();
        (anchor, point, make, above, gone) = (a, p, lines, over, closed);
        before = Overlay.Root.XamlRoot is { } root ? FocusManager.GetFocusedElement(root) as UIElement : null;
        list = new StackPanel { MinWidth = minWidth - 12, HorizontalAlignment = HorizontalAlignment.Left };
        var size = Overlay.Root.ActualSize;
        scroll = new ScrollViewer
        {
            Content = list, VerticalScrollBarVisibility = ScrollBarVisibility.Auto, HorizontalScrollMode = ScrollMode.Disabled, HorizontalScrollBarVisibility = ScrollBarVisibility.Disabled,
            MaxHeight = above ? Math.Min(520, size.Y * 0.75) : Math.Min(560, size.Y * 0.8),
        };
        panel = new Border
        {
            Child = scroll, Padding = new Thickness(6), CornerRadius = new CornerRadius(above ? 16 : 12), Background = new SolidColorBrush(Color.FromArgb(247, 32, 29, 37)),
            BorderBrush = Kit.White(0.1), BorderThickness = new Thickness(1), Opacity = 0, TabFocusNavigation = KeyboardNavigationMode.Cycle,
        };
        // Over the picture the shadow would be drawn again with every frame.
        if (!above) (panel.Shadow, panel.Translation) = (new ThemeShadow(), new Vector3(0, 0, 40));
        var behind = new Grid { Background = Kit.Clear };
        behind.PointerPressed += (_, e) => { e.Handled = true; Close(); };
        behind.RightTapped += (_, e) => e.Handled = true;
        behind.PointerWheelChanged += (_, _) => { if (point != null) Close(); };
        Overlay.Menus.Children.Add(behind);
        // A canvas lets it be as big as it needs before it's put in place. Anything
        // else holds it to the room between where it is and the window's edge, and
        // one that grows is cut off there.
        Overlay.Menus.Children.Add(new Canvas { Children = { panel } });
        panel.SizeChanged += (_, _) => Place();
        panel.PreviewKeyDown += Keys;
        Fill();
        var mine = panel;
        panel.Loaded += (_, _) =>
        {
            if (panel != mine) return;
            Place();
            Kit.Fades(mine, 120);
            mine.Opacity = 1;
            var first = ticked ?? list?.Children.OfType<Button>().FirstOrDefault();
            // Opens where the choice made last is.
            if (ticked != null && list != null && scroll is { ScrollableHeight: > 0 } s)
                s.ChangeView(null, ticked.TransformToVisual(list).TransformPoint(default).Y - s.ViewportHeight / 2, null, true);
            first?.Focus(FocusState.Programmatic);
        };
        Overlay.Told();
    }

    static void Fill()
    {
        if (list == null || make == null) return;
        ticked = null;
        list.Children.Clear();
        foreach (var e in make()) list.Children.Add(e);
    }

    /// Draws the open menu again: something it shows has changed.
    public static void Refresh(FrameworkElement? only = null)
    {
        if (panel == null || only != null && anchor != only) return;
        var focused = list!.Children.IndexOf(FocusManager.GetFocusedElement(panel.XamlRoot) as UIElement);
        var at = scroll!.VerticalOffset;
        Fill();
        panel.UpdateLayout();
        Place();
        scroll.ChangeView(null, at, null, true);
        if (list.Children.Count == 0) return;
        var next = list.Children.Skip(Math.Max(0, focused)).OfType<Button>().FirstOrDefault() ?? list.Children.OfType<Button>().FirstOrDefault();
        next?.Focus(FocusState.Programmatic);
    }

    static void Place()
    {
        if (panel == null) return;
        double w = panel.ActualWidth, h = panel.ActualHeight, W = Overlay.Root.ActualWidth, H = Overlay.Root.ActualHeight, x, y;
        if (point is { } p) (x, y) = (p.X, Math.Min(p.Y, H - h - 12));
        else if (anchor is { IsLoaded: true })
        {
            var a = Overlay.Where(anchor);
            x = above ? a.X + a.Width / 2 - w / 2 : a.X;
            y = above ? a.Y - 10 - h : a.Bottom + 8;
            if (!above && y + h > H - 12) y = a.Y - 8 - h;
        }
        else return;
        Canvas.SetLeft(panel, Math.Round(Math.Max(12, Math.Min(x, W - w - 12))));
        Canvas.SetTop(panel, Math.Round(Math.Max(12, y)));
    }

    static void Keys(object sender, KeyRoutedEventArgs e)
    {
        if (list == null) return;
        var rows = list.Children.OfType<Button>().ToList();
        var now = rows.IndexOf((FocusManager.GetFocusedElement(panel!.XamlRoot) as Button)!);
        int? to = e.Key switch
        {
            VirtualKey.Down => now + 1, VirtualKey.Up => now < 0 ? rows.Count - 1 : now - 1, VirtualKey.Home => 0, VirtualKey.End => rows.Count - 1, _ => null,
        };
        if (e.Key == VirtualKey.Escape) { e.Handled = true; Close(); return; }
        if (to is not { } t || rows.Count == 0) return;
        e.Handled = true;
        rows[Math.Clamp(t, 0, rows.Count - 1)].Focus(FocusState.Keyboard);
    }

    public static bool Close()
    {
        if (panel == null) return false;
        var tell = gone;
        panel = null;
        list = null;
        scroll = null;
        make = null;
        anchor = null;
        point = null;
        gone = null;
        ticked = null;
        Overlay.Menus.Children.Clear();
        if (before is Control { IsLoaded: true } c) c.Focus(FocusState.Programmatic);
        before = null;
        tell?.Invoke();
        Overlay.Told();
        return true;
    }

    /// One line. selected is null where nothing in the menu is ticked.
    public static Button Row(string title, Action action, string? detail = null, string? glyph = null, bool? selected = null, string? trailing = null,
        bool isNew = false, bool spinning = false, bool keepsOpen = false, bool red = false)
    {
        FrameworkElement lead = spinning ? Kit.Spinner(14)
            : glyph != null ? new FontIcon { Glyph = glyph, FontSize = 14, Foreground = new SolidColorBrush(red ? Tokens.Bad : Tokens.Muted) }
            : selected == true ? new FontIcon { Glyph = Glyph.Check, FontSize = 12, FontWeight = FontWeights.Bold, Foreground = new SolidColorBrush(Tokens.Ember) }
            : new Border();
        lead.Width = 17;
        var words = new StackPanel { VerticalAlignment = VerticalAlignment.Center, Spacing = 1, MaxWidth = 380 };
        words.Children.Add(new TextBlock { Text = title, FontSize = 13.5, FontWeight = selected == true ? FontWeights.SemiBold : FontWeights.Medium, TextTrimming = TextTrimming.CharacterEllipsis });
        if (!string.IsNullOrEmpty(detail)) words.Children.Add(Ui.Secondary(detail, 12));
        var end = Ui.Row(8);
        end.Margin = new Thickness(5, 0, 0, 0);
        end.VerticalAlignment = VerticalAlignment.Center;
        if (isNew)
            end.Children.Add(new Border { Child = Ui.Text("New", 10.5, FontWeights.Bold, Kit.White(1)), Background = new SolidColorBrush(Tokens.Ember), CornerRadius = new CornerRadius(8), Padding = new Thickness(6, 1, 6, 2) });
        if (trailing != null) end.Children.Add(Ui.Secondary(trailing, 12));
        var g = Kit.Columns(9, (lead, false), (words, true), (end, false));
        Button b = null!;
        b = Kit.Button(g, () =>
        {
            if (!keepsOpen) Close();
            action();
        }, Look.Row, red: red);
        b.Padding = new Thickness(10, 7, 10, 7);
        Kit.Named(b, string.IsNullOrEmpty(detail) ? title : $"{title}, {detail}");
        if (selected == true) { ticked = b; AutomationProperties.SetItemStatus(b, "Selected"); }
        return b;
    }

    public static UIElement Divider() => new Border { Height = 1, Background = Kit.White(0.09), Margin = new Thickness(8, 5, 8, 5) };

    public static UIElement Heading(string text, string? note = null)
    {
        var a = Ui.Text(text, 12, FontWeights.SemiBold, Theme.SecondaryText);
        var g = note == null ? Kit.Columns(0, (a, true)) : Kit.Columns(14, (a, true), (Ui.Secondary(note, 12), false));
        g.Margin = new Thickness(10, 6, 10, 3);
        return g;
    }

    /// What a right-click menu is for, along its top.
    public static UIElement Title(string title, string? detail = null)
    {
        var p = Ui.Column(2, Ui.Text(title, 13.5, FontWeights.SemiBold, maxLines: 2));
        if (!string.IsNullOrEmpty(detail)) p.Children.Add(Ui.Secondary(detail, 12.5));
        p.Margin = new Thickness(10, 6, 10, 8);
        p.MaxWidth = 270;
        p.HorizontalAlignment = HorizontalAlignment.Left;
        return Ui.Column(0, p, new Border { Height = 1, Background = Kit.White(0.09), Margin = new Thickness(8, 0, 8, 5) });
    }

    /// Words with nothing to click.
    public static UIElement Note(string text)
    {
        var t = Ui.Secondary(text, 12.5, 4);
        t.MaxWidth = 300;
        t.Margin = new Thickness(10, 6, 10, 8);
        t.HorizontalAlignment = HorizontalAlignment.Left;
        return t;
    }

    /// The app's own menu on a right click, a long press or the menu key.
    public static void OnRightClick(UIElement e, Func<IEnumerable<UIElement>> lines)
    {
        e.ContextRequested += (_, a) =>
        {
            a.Handled = true;
            if (a.TryGetPosition(Overlay.Root, out var p)) At(p, lines);
            else if (e is FrameworkElement f && Overlay.Where(f) is var r) At(new Point(r.X + r.Width / 2, r.Y + r.Height / 2), lines);
        };
    }
}
