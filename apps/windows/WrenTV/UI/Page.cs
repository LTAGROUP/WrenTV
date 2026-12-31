using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using WrenTV.Core;

namespace WrenTV.UI;

/// A screen in the main window, from its top edge down: the menu lies over it.
/// Build loads its data and returns the layout; the page shows a spinner
/// meanwhile and an error with Try again if it fails.
abstract class Page : Grid
{
    /// Room on either side of every page.
    public const double Gutter = 40;

    /// Whether to rebuild when the server says something changed.
    public virtual bool ReloadsOnRefresh => true;

    /// Set when a refresh arrived while this page was out of sight.
    public bool Stale { get; set; }

    /// Opened from another page, so there's a Back button at the top left.
    public bool Sub { get; set; }

    /// Room at the top for the menu, and Back under it.
    public double Top => Sub ? 128 : 104;

    /// The page has scrolled under the menu, which then turns solid.
    public bool Solid { get; private set; }

    /// Pages with artwork at the top let the menu stay clear for longer.
    protected virtual double ClearFor => Hero != null ? 200 : 8;

    protected static AppState State => App.State;

    readonly Grid behind = new() { IsHitTestVisible = false };
    readonly Grid front = new();
    /// What scrolls the page, found when it's put up.
    ScrollViewer? main;
    bool loaded;
    int generation;

    protected Page()
    {
        IsTabStop = true;
        UseSystemFocusVisuals = false;
        Children.Add(behind);
        Children.Add(front);
        Loaded += (_, _) =>
        {
            if (!loaded || Stale) Reload(quiet: loaded);
        };
    }

    protected abstract Task<UIElement> Build();

    /// Rebuilds the page. A quiet reload keeps the old content up until the new
    /// one is ready, and leaves it scrolled where it was.
    public async void Reload(bool quiet = false)
    {
        loaded = true;
        Stale = false;
        var gen = ++generation;
        if (!quiet || front.Children.Count == 0) Show(Kit.Spinner(40));
        try
        {
            var content = await Build();
            if (gen == generation) Show(content, quiet);
        }
        catch (Exception e)
        {
            if (gen != generation) return;
            Log.Write($"{GetType().Name}: {e}");
            if (quiet && front.Children.Count > 0) return;
            Show(ErrorView(e.Message, () => Reload()));
        }
    }

    /// Where a page that's being built again was scrolled to.
    double restore;

    void Restore(ScrollViewer s)
    {
        if (restore <= 0) return;
        var at = restore;
        restore = 0;
        void Go() { s.UpdateLayout(); s.ChangeView(null, at, null, true); }
        if (s.IsLoaded) Go(); else s.Loaded += (_, _) => Go();
    }

    protected void Show(UIElement e, bool keep = false)
    {
        var at = keep ? main?.VerticalOffset ?? 0 : 0;
        main = null;
        front.Children.Clear();
        front.Children.Add(e);
        if (!keep) SetSolid(false);
        if (e is ScrollViewer v && main == null) Watch(v);
        restore = at;
        if (main is { } now) Restore(now);
    }

    /// Puts artwork behind the page, under whatever scrolls.
    protected void Behind(UIElement? e)
    {
        behind.Children.Clear();
        if (e != null) behind.Children.Add(e);
    }

    string? art;

    /// A page's faint artwork behind its heading, kept while it's the same.
    protected void Art(string? path)
    {
        if (path == art) return;
        art = path;
        Behind(HeaderArt(path));
    }

    /// The hero along the top, which shows what the pointer rests on.
    public Hero? Hero { get; protected set; }

    /// A page of rows under its hero. The hero stays the same one when the page
    /// is built again, so its artwork doesn't start over.
    protected ScrollViewer UnderHero(FrameworkElement hero, StackPanel rows)
    {
        (hero.Parent as Panel)?.Children.Remove(hero);
        return Scroller(new StackPanel { Children = { hero, rows } });
    }

    /// Follows what scrolls the page, so the menu can turn solid over it.
    protected void Watch(ScrollViewer s)
    {
        main = s;
        s.ViewChanged += (_, _) => { if (main == s) SetSolid(s.VerticalOffset > ClearFor); };
        s.ViewChanging += (_, _) => Kit.Scrolled = Environment.TickCount64;
    }

    /// The same for a list that scrolls itself.
    protected void Watch(ListViewBase list) => list.Loaded += (_, _) =>
    {
        if (Find<ScrollViewer>(list) is { } s && s != main) { Watch(s); Restore(s); }
    };

    /// The same for one that's only a part of the page.
    protected void WatchPart(ScrollViewer part) => part.Loaded += (_, _) =>
    {
        if (part != main) { Watch(part); Restore(part); }
    };

    public static T? Find<T>(DependencyObject e) where T : DependencyObject
    {
        for (var i = 0; i < VisualTreeHelper.GetChildrenCount(e); i++)
        {
            var c = VisualTreeHelper.GetChild(e, i);
            if (c is T t || (t = Find<T>(c)!) != null) return t;
        }
        return null;
    }

    void SetSolid(bool on)
    {
        if (Solid == on) return;
        Solid = on;
        App.Shell?.PageMoved(this);
    }

    /// To the top, as choosing the page again does.
    public void ToTop() => main?.ChangeView(null, 0, null);

    public static UIElement ErrorView(string message, Action retry)
    {
        var p = Ui.Column(14, Ui.Icon(Glyph.Warning, 34, Theme.TertiaryText), Ui.Title("Something went wrong", 20), Ui.Secondary(message, 14, 4), Kit.Primary("Try again", retry));
        return Middle(p);
    }

    /// Nothing to show here, and why.
    public static StackPanel Empty(string glyph, string title, string message, UIElement? action = null)
    {
        var p = Ui.Column(8, Ui.Icon(glyph, 32, Theme.SecondaryText), Ui.Title(title, 19), Ui.Secondary(message, 14, 5));
        p.Children[0].Opacity = 0.9;
        if (action != null) p.Children.Add(action);
        return Middle(p);
    }

    static StackPanel Middle(StackPanel p)
    {
        p.HorizontalAlignment = HorizontalAlignment.Center;
        p.VerticalAlignment = VerticalAlignment.Center;
        p.MaxWidth = 460;
        p.Margin = new Thickness(40, 110, 40, 60);
        foreach (var c in p.Children) ((FrameworkElement)c).HorizontalAlignment = HorizontalAlignment.Center;
        foreach (var t in p.Children.OfType<TextBlock>()) t.TextAlignment = TextAlignment.Center;
        return p;
    }

    /// A page's column of parts, scrolling under the menu.
    protected ScrollViewer Scroller(StackPanel col)
    {
        var s = new ScrollViewer
        {
            Content = col, VerticalScrollBarVisibility = ScrollBarVisibility.Auto, HorizontalScrollMode = ScrollMode.Disabled, HorizontalScrollBarVisibility = ScrollBarVisibility.Disabled,
        };
        return s;
    }

    /// A page with its name at the top and parts under it.
    protected ScrollViewer Scroll(string? title, params UIElement[] sections)
    {
        var col = new StackPanel { Spacing = 32, Padding = new Thickness(0, Top, 0, 48) };
        if (title != null) col.Children.Add(Header(title));
        foreach (var s in sections) col.Children.Add(s);
        return Scroller(col);
    }

    /// The name at the top of a page that has no hero, with its controls
    /// under it.
    public static StackPanel Header(string title, string? subtitle = null, params UIElement[] controls)
    {
        var name = Ui.Title(title, 34);
        name.TextWrapping = TextWrapping.WrapWholeWords;
        name.MaxLines = 2;
        var p = Ui.Column(16);
        if (string.IsNullOrEmpty(subtitle)) p.Children.Add(name);
        else
        {
            var sub = Ui.Secondary(subtitle, 14);
            sub.VerticalAlignment = VerticalAlignment.Bottom;
            sub.Margin = new Thickness(0, 0, 0, 7);
            p.Children.Add(Ui.Row(12, name, sub));
        }
        if (controls.Length > 0)
        {
            var row = new Flow { Gap = 8, RowGap = 8 };
            foreach (var c in controls) row.Children.Add(c);
            p.Children.Add(row);
        }
        p.Margin = new Thickness(Gutter, 0, Gutter, 0);
        return p;
    }

    /// Settings and lists kept to a readable width.
    public static StackPanel Narrow(double width, params UIElement[] parts)
    {
        var p = Ui.Column(28, parts);
        p.MaxWidth = width + Gutter * 2;
        p.Padding = new Thickness(Gutter, 0, Gutter, 0);
        // At the left, yet as wide as it can be: a stretched box with a limit would sit in the middle.
        p.HorizontalAlignment = HorizontalAlignment.Left;
        void Fit() { if (p.Parent is FrameworkElement f && f.ActualWidth > 0) p.Width = Math.Min(p.MaxWidth, f.ActualWidth); }
        p.Loaded += (_, _) => { if (p.Parent is FrameworkElement f) f.SizeChanged += (_, _) => Fit(); Fit(); };
        return p;
    }

    /// Content padded to the page gutter.
    public static T Padded<T>(T e) where T : FrameworkElement
    {
        e.Margin = new Thickness(Gutter, 0, Gutter, 0);
        return e;
    }

    /// A page's faint artwork, behind its heading: a few pixels of the
    /// picture stretched wide, which is as good as blurring it.
    public static UIElement HeaderArt(string? path)
    {
        var g = new Grid { Height = 420, VerticalAlignment = VerticalAlignment.Top };
        if (State.Api?.ImageUrl(path, "w300") is not { } url) return g;
        var img = Ui.Image(url, 18);
        img.Opacity = 0;
        img.ImageOpened += (_, _) => { Kit.Fades(img, 400); img.Opacity = 0.3; };
        g.Children.Add(img);
        g.Children.Add(new Border { Background = Kit.Gradient(Tokens.Background, false, (0, 0), (0.4, 0.35), (1, 1)) });
        return g;
    }
}

/// Something that covers the whole window: a player.
abstract class Cover : Grid
{
    public event Action? Closed;
    /// Closes it. Closed is told once.
    public abstract void Close();
    protected void Tell() => Closed?.Invoke();
}
