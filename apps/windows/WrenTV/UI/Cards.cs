using System.Collections.ObjectModel;
using System.Numerics;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Markup;
using Microsoft.UI.Xaml.Media;
using WrenTV.Core;

namespace WrenTV.UI;

/// A card the viewer has settled on: once the pointer rests on it a moment,
/// the server readies its detail page, so opening it doesn't wait on TMDB.
/// Moving on quickly asks for nothing.
static class Warmup
{
    static readonly HashSet<string> warmed = [];
    static CancellationTokenSource? settling;

    public static void Hover(TitleView? t)
    {
        settling?.Cancel();
        if (t == null || t.Item != null || !App.State.CanStream || App.State.Api is not { } api || warmed.Contains(t.Key)) return;
        var cts = settling = new CancellationTokenSource();
        var key = t.Key;
        App.OnUi(async () =>
        {
            try { await Task.Delay(500, cts.Token); } catch { return; }
            warmed.Add(key);
            try { await api.WarmTitles([key]); } catch { warmed.Remove(key); }
        });
    }

    public static void Leave() => settling?.Cancel();
}

/// Posters, stills and tiles, and the rows and grids they're in. A width of 0
/// fills whatever the card is put in.
static class Cards
{
    static AppState State => App.State;
    static MainWindow? Main => App.Shell;

    // Artwork

    /// A remote picture that fades in once it's there.
    public static Image Picture(string? path, string size = "w342", int decode = 300, Stretch stretch = Stretch.UniformToFill)
    {
        var img = Ui.Image(State.Api?.ImageUrl(path, size), decode, stretch);
        if (path == null) return img;
        img.Opacity = 0;
        Ui.There(img, () =>
        {
            // A fade for each as it lands costs frames in the middle of a scroll.
            if (Kit.Moves && Environment.TickCount64 - Kit.Scrolled > 250) Kit.Fades(img, 200);
            img.Opacity = 1;
        });
        return img;
    }

    /// Clips artwork to a card's corners and lifts it toward the pointer.
    public static Border Lifted(UIElement inside, double width = 0, double height = 0, double radius = 10, Action<bool>? hovering = null)
    {
        var edge = new Border { CornerRadius = new CornerRadius(radius), BorderThickness = new Thickness(1), BorderBrush = Kit.White(0.08), IsHitTestVisible = false };
        var b = new Border
        {
            CornerRadius = new CornerRadius(radius), Background = new SolidColorBrush(Tokens.Raised),
            Child = new Grid { Children = { inside, edge } },
        };
        if (width > 0) b.Width = width;
        if (height > 0) b.Height = height;
        if (Kit.Moves)
        {
            b.ScaleTransition = new Vector3Transition { Duration = TimeSpan.FromMilliseconds(220) };
            b.TranslationTransition = new Vector3Transition { Duration = TimeSpan.FromMilliseconds(220) };
            b.SizeChanged += (_, e) => b.CenterPoint = new Vector3((float)e.NewSize.Width / 2, (float)e.NewSize.Height / 2, 0);
        }
        Kit.Hoverable(b, on =>
        {
            // Content moving under a still pointer isn't someone pointing.
            if (on && Environment.TickCount64 - Kit.Scrolled < 120) return;
            edge.BorderBrush = on ? Kit.Cream(0.45) : Kit.White(0.08);
            edge.BorderThickness = new Thickness(on ? 1.5 : 1);
            if (Kit.Moves)
            {
                b.Scale = on ? new Vector3(1.025f, 1.025f, 1) : Vector3.One;
                b.Translation = new Vector3(0, on ? -4 : 0, 0);
            }
            hovering?.Invoke(on);
        });
        return b;
    }

    static T At<T>(T e, HorizontalAlignment h, VerticalAlignment v, double margin = 0) where T : FrameworkElement
    {
        e.HorizontalAlignment = h;
        e.VerticalAlignment = v;
        if (margin > 0) e.Margin = new Thickness(margin);
        return e;
    }

    public static Border Tick() => Kit.Named(At(new Border
    {
        Width = 22, Height = 22, CornerRadius = new CornerRadius(11), Background = new SolidColorBrush(Tokens.Ember),
        Child = new FontIcon { Glyph = Glyph.Check, FontSize = 11, FontWeight = FontWeights.Bold, Foreground = Kit.White(1) },
    }, HorizontalAlignment.Right, VerticalAlignment.Top, 7), "Watched");

    /// A word on a card's artwork.
    public static Border Tag(string text, bool quiet = false) => At(new Border
    {
        Background = quiet ? new SolidColorBrush(Kit.Alpha(Tokens.Background, 0.8)) : new SolidColorBrush(Tokens.Ember), CornerRadius = new CornerRadius(6),
        Padding = new Thickness(7, 2, 7, 3), Child = Ui.Text(text, 11, FontWeights.Bold, Kit.White(1)),
    }, HorizontalAlignment.Left, VerticalAlignment.Top, 8);

    /// How far through something is, along the bottom of its artwork.
    public static Grid Strip(double fraction)
    {
        fraction = Math.Clamp(fraction, 0.01, 1);
        var g = At(new Grid { Height = 4, Background = Kit.Black(0.45) }, HorizontalAlignment.Stretch, VerticalAlignment.Bottom);
        g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(fraction, GridUnitType.Star), MinWidth = 4 });
        g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1 - fraction, GridUnitType.Star) });
        g.Children.Add(new Border { Background = new SolidColorBrush(Tokens.Ember) });
        return g;
    }

    /// The marks on a card for what's been watched of it.
    static void Marks(Grid g, Item i)
    {
        if (i.IsWatched) g.Children.Add(Tick());
        else if (i.UnwatchedCount is > 0 and var n)
            g.Children.Add(At(new Border
            {
                MinHeight = 20, CornerRadius = new CornerRadius(10), Padding = new Thickness(7, 2, 7, 3), Background = new SolidColorBrush(Tokens.Ember),
                Child = Ui.Text(n.ToString(), 11, FontWeights.Bold, Kit.White(1)),
            }, HorizontalAlignment.Right, VerticalAlignment.Top, 7));
        if (i.InProgress && i.Progress is { } p) g.Children.Add(Strip(p.Fraction));
    }

    static TextBlock NameOver(string title)
    {
        var t = At(Ui.Text(title, 15, FontWeights.SemiBold, maxLines: 5), HorizontalAlignment.Center, VerticalAlignment.Center, 10);
        t.TextAlignment = TextAlignment.Center;
        return t;
    }

    /// How tall a card's two lines are.
    const double Words = 48;

    /// Artwork with its lines under it.
    static FrameworkElement Body(Border art, string title, string? sub, double width, string? coming = null)
    {
        var words = Ui.Column(0, Ui.Text(title, 13.5, FontWeights.Medium));
        if (coming != null) words.Children.Add(Ui.Text(coming, 12, color: new SolidColorBrush(Tokens.EmberText)));
        else if (!string.IsNullOrEmpty(sub)) words.Children.Add(Ui.Secondary(sub, 12));
        words.Margin = new Thickness(0, 9, 0, 0);
        words.Height = Words - 9;
        var g = new Grid
        {
            Background = Kit.Clear,
            RowDefinitions = { new RowDefinition { Height = width > 0 ? GridLength.Auto : new GridLength(1, GridUnitType.Star) }, new RowDefinition { Height = GridLength.Auto } },
        };
        if (width > 0) g.Width = width;
        Grid.SetRow(words, 1);
        g.Children.Add(art);
        g.Children.Add(words);
        AutomationProperties.SetName(g, string.IsNullOrEmpty(sub) ? title : $"{title}, {sub}");
        return g;
    }

    /// Makes a card something to click, in a row.
    static Button Clicks(FrameworkElement body, Action f, string name)
    {
        var b = Kit.Named(Kit.Button(body, f, Look.Plain), name);
        b.CornerRadius = new CornerRadius(10);
        b.VerticalAlignment = VerticalAlignment.Top;
        b.VerticalContentAlignment = VerticalAlignment.Top;
        return b;
    }

    // Cards

    public static double PosterWidth => PosterSize.Width(150);
    public static double WideWidth => PosterSize.Width(280);

    static string PosterSub(Item i) => i.Kind == "show" && i.ChildCount is > 0 and var n ? Say.Count(n, "episode") : i.Kind != "season" && i.Year is { } y ? y.ToString() : "";

    static FrameworkElement PosterBody(Item i, double width, bool onWatchlist = false)
    {
        var g = new Grid();
        if (i.PosterPath == null) g.Children.Add(NameOver(i.DisplayTitle)); else g.Children.Add(Picture(i.PosterPath));
        Marks(g, i);
        var body = Body(Lifted(g, width, width * 1.5, hovering: on => { if (on) Hero.Point(HeroEntry.Of(i)); }), i.DisplayTitle, PosterSub(i), width);
        Menu.OnRightClick(body, () => Menus.For(i, onWatchlist));
        return body;
    }

    /// A poster with its title underneath; opens the title.
    public static Button Poster(Item i, bool onWatchlist = false) => Clicks(PosterBody(i, PosterWidth, onWatchlist), () => Do.Open(i), i.DisplayTitle);

    static FrameworkElement WideBody(Item i, double width, bool continuing)
    {
        var g = new Grid();
        g.Children.Add(Picture(i.StillPath ?? i.BackdropPath, "w780", 560));
        if (i.Progress is { Position: > 0 } p) g.Children.Add(Strip(p.Fraction));
        var sub = string.Join(" · ", new[] { i.Kind == "episode" ? $"{i.EpisodeLabel} · {i.Title}" : i.Year?.ToString(), Format.Left(i.Progress) }.Where(s => !string.IsNullOrEmpty(s)));
        var body = Body(Lifted(g, width, width * 9 / 16, hovering: on => { if (on) Hero.Point(HeroEntry.Of(i)); }), i.ShowTitle ?? i.Title, sub, width);
        Menu.OnRightClick(body, () => Menus.For(i, continuing: continuing));
        return body;
    }

    /// A wide still or backdrop, for what's being watched. Plays.
    public static Button Wide(Item i, bool continuing = false) => Clicks(WideBody(i, WideWidth, continuing), () => Do.Play(i), $"Play {i.ShowTitle ?? i.Title}");

    static FrameworkElement TitleBody(TitleView t, double width, int? rank)
    {
        var away = t.Item == null && !State.CanStream;
        var g = new Grid();
        if (t.PosterPath == null) g.Children.Add(NameOver(t.Title)); else g.Children.Add(Picture(t.PosterPath));
        if (rank is { } r)
            g.Children.Add(At(new Border { Background = Kit.Black(0.7), CornerRadius = new CornerRadius(5), Padding = new Thickness(7, 2, 7, 3), Child = Ui.Text(r.ToString(), 12, FontWeights.Bold) },
                HorizontalAlignment.Left, VerticalAlignment.Top, 6));
        if (t.Item is { } i) Marks(g, i);
        else if (t.Watched == true) g.Children.Add(Tick());
        if (away)
        {
            var note = Ui.Text("Not in library", 11, FontWeights.SemiBold);
            note.HorizontalAlignment = HorizontalAlignment.Center;
            g.Children.Add(At(new Border { Child = note, Background = Kit.Black(0.7), Padding = new Thickness(0, 3, 0, 4) }, HorizontalAlignment.Stretch, VerticalAlignment.Bottom));
        }
        var art = Lifted(g, width, width * 1.5, hovering: on =>
        {
            if (!on) { Warmup.Leave(); return; }
            Hero.Point(HeroEntry.Of(t));
            Warmup.Hover(t);
        });
        if (away) art.Opacity = 0.8;
        // The hero's logo is ready before the card is pointed at.
        Logos.Want(t);
        var body = Body(art, t.Title, t.Caption, width, t.ComingSoon == true ? Format.ComingLine(t.AvailableOn) : null);
        if (t.Item != null || State.CanStream) Menu.OnRightClick(body, () => Menus.For(t));
        else Overlay.Tip(body, "Not in your library. Opens TMDB");
        return body;
    }

    /// A title from TMDB (trending, more like this), which may be on the server too.
    public static Button Title(TitleView t, int? rank = null) => Clicks(TitleBody(t, PosterWidth, rank), () => Do.Open(t), t.Title);

    /// The card in a row that opens the whole of it, over some of its posters.
    public static Button More(string label, Action open, string? sub = null, List<string>? posters = null)
    {
        var t = Ui.Text(label, 13.5, FontWeights.Medium, maxLines: 3);
        t.TextAlignment = TextAlignment.Center;
        var lines = Ui.Column(1, t);
        if (sub != null)
        {
            var s = Ui.Text(sub, 12, color: Kit.Cream(0.8));
            s.HorizontalAlignment = HorizontalAlignment.Center;
            lines.Children.Add(s);
        }
        var words = Ui.Column(10, Ui.Icon(Glyph.Right, 20), lines);
        words.VerticalAlignment = VerticalAlignment.Center;
        words.Margin = new Thickness(12);
        var g = new Grid { Background = Kit.Cream(0.03) };
        if (posters is { Count: > 0 }) g.Children.Add(Mosaic(posters));
        g.Children.Add(words);
        return Clicks(Lifted(g, PosterWidth, PosterWidth * 1.5), open, sub == null ? label : $"{label}, {sub}");
    }

    /// Four posters from a list, or one when there are fewer, dimmed.
    static Grid Mosaic(List<string> paths)
    {
        var two = paths.Count >= 4 ? 2 : 1;
        var g = new Grid();
        for (var i = 0; i < two; i++)
        {
            g.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star) });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        }
        for (var i = 0; i < two * two; i++)
        {
            var p = Picture(paths[i], "w185", 185);
            Grid.SetRow(p, i / two);
            Grid.SetColumn(p, i % two);
            g.Children.Add(p);
        }
        var shade = new Border { Background = Kit.Gradient(Tokens.Background, false, (0, 0.58), (1, 0.8)) };
        Grid.SetRowSpan(shade, two);
        Grid.SetColumnSpan(shade, two);
        g.Children.Add(shade);
        return g;
    }

    /// Artwork with its name over it: a genre, a hub.
    public static FrameworkElement TileBody(string title, string? sub, string? image, double width, double height, Action<bool>? hovering = null)
    {
        var img = Picture(image, "w780", 460);
        var hold = new Grid { Children = { img } };
        if (Kit.Moves) hold.ScaleTransition = new Vector3Transition { Duration = TimeSpan.FromMilliseconds(450) };
        hold.SizeChanged += (_, e) => hold.CenterPoint = new Vector3((float)e.NewSize.Width / 2, (float)e.NewSize.Height / 2, 0);
        var words = Ui.Column(2, Ui.Title(title, 16));
        ((TextBlock)words.Children[0]).TextWrapping = TextWrapping.WrapWholeWords;
        ((TextBlock)words.Children[0]).MaxLines = 2;
        if (!string.IsNullOrEmpty(sub)) words.Children.Add(Ui.Secondary(sub, 12));
        words.Margin = new Thickness(14, 0, 14, 11);
        words.VerticalAlignment = VerticalAlignment.Bottom;
        var g = new Grid { Children = { hold, new Border { Background = Kit.Gradient(Tokens.Background, false, (0, 0.1), (1, 0.82)) }, words } };
        return Lifted(g, width, height, 12, on =>
        {
            if (Kit.Moves) hold.Scale = on ? new Vector3(1.07f, 1.07f, 1) : Vector3.One;
            hovering?.Invoke(on);
        });
    }

    /// A hub's tile: its artwork with the name over it, or a service in its own color.
    public static Button Hub(HubCard h, bool logos = false)
    {
        void Pointed(bool on) { if (on) Hero.Point(HeroEntry.Of(h)); }
        var body = logos && h.LogoPath != null
            ? Lifted(new ServiceFace(h.Name, h.Color, State.Api?.ImageUrl(h.LogoPath, "w500"), 112), 200, 112, 12, Pointed)
            : TileBody(h.Name, null, h.BackdropPath, 200, 112, Pointed);
        return Clicks(body, () => Main?.Push(new HubPage(h.Id, h.Name)), h.Name);
    }

    /// A collection's wide tile. Under the pointer its art darkens and the first
    /// of its titles rise from the bottom.
    public static FrameworkElement CollectionBody(WrenCollection c, double width)
    {
        var shade = new Border { Background = Kit.Gradient(Tokens.Background, false, (0, 0.15), (1, 0.8)), Opacity = 0, IsHitTestVisible = false };
        Kit.Fades(shade, 260);
        var fan = new Grid { IsHitTestVisible = false };
        var g = new Grid { Children = { Picture(c.BackdropPath ?? c.PosterPath, "w780", 560), shade, fan } };
        if (c.Active == false) g.Children.Add(Tag("Out of season", quiet: true));
        double tall = 0;
        var up = false;
        void Place()
        {
            var h = tall * 0.78;
            var n = fan.Children.Count;
            for (var i = 0; i < n; i++)
            {
                var p = (Border)fan.Children[i];
                (p.Width, p.Height) = (h * 2 / 3, h);
                p.TranslationTransition = Kit.Moves ? new Vector3Transition { Duration = TimeSpan.FromMilliseconds(up ? 300 + i * 45 : 220) } : null;
                // Down, it's under the edge.
                p.Translation = new Vector3((float)((i - (n - 1) / 2.0) * (h * 2 / 3 + 12)), (float)(up ? tall * 0.11 : tall + 6), 0);
            }
        }
        void Fill(IEnumerable<string> paths)
        {
            if (fan.Children.Count > 0) return;
            foreach (var path in paths.Take(3))
                fan.Children.Add(new Border
                {
                    Child = Ui.Image(State.Api?.ImageUrl(path, "w185"), 185), CornerRadius = new CornerRadius(8), BorderThickness = new Thickness(1), BorderBrush = Kit.White(0.14),
                    HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Top, Background = new SolidColorBrush(Tokens.Raised),
                });
            var on = up;
            up = false;
            Place();
            // They rise once they have a place to rise from.
            if (on) App.OnUi(async () => { await Task.Delay(30); up = shade.Opacity > 0; Place(); });
        }
        var asked = false;
        var art = Lifted(g, width, width * 9 / 16, hovering: on =>
        {
            up = on;
            if (c.Posters is { Count: > 0 } all) Fill(all);
            else if (on && !asked && c.Posters == null && State.Api is { } api)
            {
                // An older server doesn't list them.
                asked = true;
                App.OnUi(async () =>
                {
                    try { Fill((await api.CollectionPage(c.Id, null, 0, 12)).Entries.Select(t => t.Item?.PosterPath ?? t.PosterPath).OfType<string>()); } catch { }
                });
            }
            shade.Opacity = on && (fan.Children.Count > 0) ? 1 : 0;
            Place();
        });
        // Sized by its width when it fills what it's in.
        art.SizeChanged += (_, e) =>
        {
            tall = e.NewSize.Height;
            g.Clip = new RectangleGeometry { Rect = new(0, 0, e.NewSize.Width, e.NewSize.Height) };
            Place();
        };
        var name = c.Name.EndsWith(" Collection") ? c.Name[..^11] : c.Name;
        return Body(art, name, Say.Count(c.ItemCount ?? 0, "title"), width);
    }

    public static Button Collection(WrenCollection c, double width = 0) => Clicks(CollectionBody(c, width > 0 ? width : WideWidth), () => Main?.Push(new CollectionPage(c)), c.Name);

    // Rows

    /// Placeholder cards while a row loads.
    public static FrameworkElement Skeleton(string title, int count = 9)
    {
        var s = Shelf(title, Enumerable.Range(0, count).Select(_ => (Func<UIElement>)(() => new Border { Width = PosterWidth, Height = PosterWidth * 1.5, CornerRadius = new CornerRadius(10), Background = Kit.White(0.05) })));
        return s;
    }

    public static FrameworkElement Shelf<T>(string title, IEnumerable<T> list, Func<T, UIElement> card, string? subtitle = null, Action? open = null) =>
        Shelf(title, list.Select(x => (Func<UIElement>)(() => card(x))), subtitle, open);

    /// A titled row of cards, which scrolls with its arrows, a sideways swipe or
    /// Shift and the wheel; a plain wheel scrolls the page, never the row. Cards
    /// are made as they're about to be seen. more brings further ones near the end.
    public static FrameworkElement Shelf(string title, IEnumerable<Func<UIElement>> cards, string? subtitle = null, Action? open = null,
        Func<Task<IEnumerable<Func<UIElement>>>>? more = null)
    {
        var words = Ui.Row(8, Ui.Title(title, 18));
        if (!string.IsNullOrEmpty(subtitle))
        {
            var s = Ui.Secondary(subtitle, 13);
            s.VerticalAlignment = VerticalAlignment.Bottom;
            s.Margin = new Thickness(0, 0, 0, 1);
            words.Children.Add(s);
        }
        FrameworkElement head = words;
        if (open != null)
        {
            var chevron = Ui.Icon(Glyph.Right, 12, Theme.SecondaryText);
            chevron.Margin = new Thickness(0, 3, 0, 0);
            words.Children.Add(chevron);
            head = Kit.Named(Kit.Button(words, open, Look.Plain), $"Open {title}");
            head.HorizontalAlignment = HorizontalAlignment.Left;
        }
        head.Margin = new Thickness(Page.Gutter, 0, Page.Gutter, 0);
        return Ui.Column(10, head, Strip(cards, more));
    }

    /// The row on its own. at is the card it opens at.
    public static Grid Strip(IEnumerable<Func<UIElement>> cards, Func<Task<IEnumerable<Func<UIElement>>>>? more = null, double inset = Page.Gutter, int at = 0, double artHeight = 0)
    {
        const double room = 16; // so lifted cards aren't cut off
        var waiting = new Queue<Func<UIElement>>(cards);
        var row = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 16, Padding = new Thickness(inset, room, inset, room - 6) };
        var scroll = new ScrollViewer
        {
            Content = row, HorizontalScrollMode = ScrollMode.Disabled, HorizontalScrollBarVisibility = ScrollBarVisibility.Hidden,
            VerticalScrollMode = ScrollMode.Disabled, VerticalScrollBarVisibility = ScrollBarVisibility.Disabled,
        };
        void Make(int n) { while (n-- > 0 && waiting.TryDequeue(out var f)) row.Children.Add(f()); }
        Make(Math.Max(12, at + 8));
        double target = -1;
        var hovering = false;
        Button left = null!, right = null!;
        var loading = false;
        async void Near()
        {
            // Two screens ahead is made; the last of them asks for more.
            if (scroll.HorizontalOffset + scroll.ViewportWidth * 2 < scroll.ExtentWidth) return;
            if (waiting.Count > 0) { Make(10); return; }
            if (more == null || loading) return;
            loading = true;
            try
            {
                var next = (await more()).ToList();
                if (next.Count == 0) more = null;
                foreach (var f in next) waiting.Enqueue(f);
                Make(10);
            }
            catch { more = null; }
            loading = false;
            Arrows();
        }
        void Arrows()
        {
            left.Opacity = hovering && scroll.HorizontalOffset > 1 ? 1 : 0;
            right.Opacity = hovering && (scroll.HorizontalOffset < scroll.ScrollableWidth - 1 || waiting.Count > 0) ? 1 : 0;
            left.IsHitTestVisible = left.Opacity > 0;
            right.IsHitTestVisible = right.Opacity > 0;
        }
        void By(double dx)
        {
            // Turning again while it's still moving goes on from where it was going.
            var from = target >= 0 ? target : scroll.HorizontalOffset;
            target = Math.Clamp(from + dx, 0, scroll.ScrollableWidth);
            Near();
            scroll.ChangeView(target, null, null);
        }
        Button Arrow(string glyph, int dir)
        {
            var b = Kit.Named(Kit.Button(glyph, () => By(dir * Math.Max(200, scroll.ViewportWidth - inset * 2 - 80)), Look.Round, size: 40), dir < 0 ? "Earlier in the row" : "Further along the row");
            b.HorizontalAlignment = dir < 0 ? HorizontalAlignment.Left : HorizontalAlignment.Right;
            b.IsTabStop = false;
            Kit.Fades(b, 150);
            b.Margin = new Thickness(8, 0, 8, artHeight > 0 ? 0 : Words - 10);
            return b;
        }
        left = Arrow(Glyph.Left, -1);
        right = Arrow(Glyph.Right, 1);
        // Readable over any artwork.
        foreach (var b in new[] { left, right })
        {
            void Dark() => b.Background = new SolidColorBrush(Kit.Alpha(Tokens.Background, 0.86));
            Dark();
            b.OnHover(h => { if (h) b.Background = new SolidColorBrush(Tokens.RaisedHigh); else Dark(); });
        }
        scroll.ViewChanged += (_, e) => { if (!e.IsIntermediate) target = -1; Near(); Arrows(); };
        scroll.SizeChanged += (_, _) => { Near(); Arrows(); };
        var g = new Grid { Children = { scroll, left, right }, Margin = new Thickness(0, -room, 0, 0), Background = Kit.Clear };
        g.PointerEntered += (_, _) => { hovering = true; Arrows(); };
        g.PointerExited += (_, _) => { hovering = false; Arrows(); };
        g.PointerWheelChanged += (_, e) =>
        {
            var p = e.GetCurrentPoint(g).Properties;
            var shift = (e.KeyModifiers & Windows.System.VirtualKeyModifiers.Shift) != 0;
            if (!p.IsHorizontalMouseWheel && !shift) return;
            By(p.IsHorizontalMouseWheel ? p.MouseWheelDelta : -p.MouseWheelDelta);
            e.Handled = true;
        };
        if (at > 0)
            scroll.Loaded += (_, _) =>
            {
                if (at >= row.Children.Count) return;
                scroll.UpdateLayout();
                var x = ((UIElement)row.Children[at]).TransformToVisual(row).TransformPoint(default).X;
                scroll.ChangeView(Math.Max(0, x - inset - 30), null, null, true);
            };
        Arrows();
        return g;
    }

    // Grids

    static DataTemplate? hostTemplate;
    static Style? hostStyle;

    /// A template that's just an empty grid; cells are built in code as they scroll in.
    static DataTemplate HostTemplate => hostTemplate ??= (DataTemplate)XamlReader.Load(
        "<DataTemplate xmlns=\"http://schemas.microsoft.com/winfx/2006/xaml/presentation\"><Grid/></DataTemplate>");

    /// Nothing of the system's own around a cell.
    static Style HostStyle => hostStyle ??= (Style)XamlReader.Load("""
        <Style xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation" xmlns:x="http://schemas.microsoft.com/winfx/2006/xaml" TargetType="GridViewItem">
          <Setter Property="Margin" Value="0" />
          <Setter Property="Padding" Value="0" />
          <Setter Property="MinWidth" Value="0" />
          <Setter Property="MinHeight" Value="0" />
          <Setter Property="UseSystemFocusVisuals" Value="True" />
          <Setter Property="HorizontalContentAlignment" Value="Stretch" />
          <Setter Property="VerticalContentAlignment" Value="Stretch" />
          <Setter Property="Template">
            <Setter.Value>
              <ControlTemplate TargetType="GridViewItem">
                <ContentPresenter Content="{TemplateBinding Content}" ContentTemplate="{TemplateBinding ContentTemplate}"
                  HorizontalContentAlignment="Stretch" VerticalContentAlignment="Stretch" />
              </ControlTemplate>
            </Setter.Value>
          </Setter>
        </Style>
        """);

    static Style? lineStyle;

    /// A long list that makes only the lines on show. drawn hears of every line
    /// made, and of each that has gone (null).
    public static ListView Lines<T>(System.Collections.IEnumerable items, Func<T, FrameworkElement> body, Action<Grid, T?> drawn) where T : class
    {
        lineStyle ??= (Style)XamlReader.Load("""
            <Style xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation" TargetType="ListViewItem">
              <Setter Property="IsTabStop" Value="False" />
              <Setter Property="MinHeight" Value="0" />
              <Setter Property="HorizontalContentAlignment" Value="Stretch" />
              <Setter Property="Template">
                <Setter.Value>
                  <ControlTemplate TargetType="ListViewItem">
                    <ContentPresenter Content="{TemplateBinding Content}" ContentTemplate="{TemplateBinding ContentTemplate}" HorizontalContentAlignment="Stretch" />
                  </ControlTemplate>
                </Setter.Value>
              </Setter>
            </Style>
            """);
        var list = new ListView
        {
            ItemsSource = items, ItemTemplate = HostTemplate, ItemContainerStyle = lineStyle, SelectionMode = ListViewSelectionMode.None, IsItemClickEnabled = false,
            Padding = new Thickness(0), ItemContainerTransitions = [],
        };
        list.ContainerContentChanging += (_, a) =>
        {
            if (a.ItemContainer.ContentTemplateRoot is not Grid host) return;
            host.Children.Clear();
            if (a.InRecycleQueue || a.Item is not T x) { drawn(host, null); return; }
            host.Children.Add(body(x));
            drawn(host, x);
            a.Handled = true;
        };
        return list;
    }

    /// A page of cards that makes only the ones on show. The header scrolls with
    /// it; more is called as the end comes near.
    public static GridView Wall<T>(System.Collections.IEnumerable items, Func<T, FrameworkElement> body, Action<T> open, UIElement? header = null, Action? more = null,
        double min = 0, double max = 0, double ratio = 1.5, double words = Words, double gap = 22, double rowGap = 26) where T : class
    {
        if (min == 0) (min, max) = (PosterWidth, PosterSize.Width(180));
        var grid = new GridView
        {
            ItemsSource = items, ItemTemplate = HostTemplate, ItemContainerStyle = HostStyle, IsItemClickEnabled = true, SelectionMode = ListViewSelectionMode.None,
            Padding = new Thickness(0), Header = header, HorizontalContentAlignment = HorizontalAlignment.Stretch,
            ItemsPanel = (ItemsPanelTemplate)XamlReader.Load(FormattableString.Invariant($"""
                <ItemsPanelTemplate xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation">
                  <ItemsWrapGrid Orientation="Horizontal" Margin="{Page.Gutter},20,{Page.Gutter - gap},40" />
                </ItemsPanelTemplate>
                """)),
        };
        void Fit()
        {
            var room = grid.ActualWidth - Page.Gutter * 2;
            if (grid.ItemsPanelRoot is not ItemsWrapGrid wrap || room < min) return;
            var across = Math.Max(1, Math.Floor((room + gap) / (min + gap)));
            var w = Math.Floor((room + gap) / across) - gap;
            if (max > 0) w = Math.Min(w, max);
            wrap.ItemWidth = w + gap;
            wrap.ItemHeight = Math.Ceiling(w * ratio) + words + rowGap;
        }
        grid.Loaded += (_, _) => Fit();
        grid.SizeChanged += (_, _) => Fit();
        grid.ContainerContentChanging += (_, a) =>
        {
            if (a.ItemContainer.ContentTemplateRoot is not Grid host) return;
            if (a.InRecycleQueue) { host.Children.Clear(); return; }
            if (a.Item is not T x) return;
            host.Children.Clear();
            var cell = body(x);
            host.Margin = new Thickness(0, 0, gap, rowGap);
            host.Children.Add(cell);
            AutomationProperties.SetName(a.ItemContainer, AutomationProperties.GetName(cell));
            if (more != null && a.ItemIndex >= grid.Items.Count - 14) App.OnUi(more);
            a.Handled = true;
        };
        grid.ItemClick += (_, a) => { if (a.ClickedItem is T x) open(x); };
        return grid;
    }

    /// Changes what a grid shows to another part of the same list, in the same
    /// order. Giving the grid a new list would take the keyboard from a field
    /// in its header.
    public static void Narrow(ObservableCollection<Item> shown, List<Item> now)
    {
        var keep = now.ToHashSet();
        for (var i = shown.Count - 1; i >= 0; i--) if (!keep.Contains(shown[i])) shown.RemoveAt(i);
        for (var i = 0; i < now.Count; i++) if (i >= shown.Count || shown[i] != now[i]) shown.Insert(i, now[i]);
    }

    public static GridView Posters(System.Collections.IEnumerable items, UIElement? header = null, bool onWatchlist = false) => Wall<Item>(items, i => PosterBody(i, 0, onWatchlist), Do.Open, header);
    public static GridView Titles(System.Collections.IEnumerable titles, UIElement? header = null, Action? more = null) => Wall<TitleView>(titles, t => TitleBody(t, 0, null), Do.Open, header, more);
    public static GridView Collections(System.Collections.IEnumerable list, UIElement? header = null) =>
        Wall<WrenCollection>(list, c => CollectionBody(c, 0), c => Main?.Push(new CollectionPage(c)), header, min: 280, max: 0, ratio: 9 / 16.0, gap: 20);
    public static GridView Genres(IEnumerable<GenreCount> list, string? library, UIElement? header = null) =>
        Wall<GenreCount>(list, g => TileBody(g.Genre, string.Join(" · ", new[] { g.Movies > 0 ? Say.Count(g.Movies, "movie") : "", g.Shows > 0 ? Say.Count(g.Shows, "show") : "" }.Where(s => s != "")),
            g.BackdropPath, 0, 0), g => Main?.Push(new GenrePage(g.Genre, library)), header, min: 230, max: 320, ratio: 0.42, words: 12, gap: 18, rowGap: 18);
}

/// What a right click offers on a title.
static class Menus
{
    static AppState State => App.State;

    /// On any movie, show or episode. isOpen is for its own page, which needs
    /// no link to itself.
    public static IEnumerable<UIElement> For(Item i, bool onWatchlist = false, bool continuing = false, bool isOpen = false)
    {
        var list = new List<UIElement> { Menu.Title(i.DisplayTitle, i.Kind == "episode" ? string.Join(" · ", new[] { i.ShowTitle, i.EpisodeLabel }.Where(s => !string.IsNullOrEmpty(s))) : null) };
        void Row(string text, string glyph, Action f, bool red = false) => list.Add(Menu.Row(text, f, glyph: glyph, red: red));
        if (i.IsPlayable)
        {
            Row(i.InProgress ? $"Resume from {Format.Duration(i.Progress!.Position)}" : "Play", Glyph.Play, () => Do.Play(i));
            if (i.InProgress) Row("Start over", Glyph.Undo, () => Do.Play(i, fromStart: true));
            list.Add(Menu.Divider());
        }
        if (!isOpen) Row("Open details", Glyph.Info, () => Do.Open(i));
        if (i.Kind == "episode")
        {
            if (i.ShowId is { } show) Row("Go to show", Glyph.Tv, () => Do.Open(show));
            if (i.ParentId is { } season) Row("Go to season", Glyph.Stack, () => Do.Open(season));
        }
        if (!isOpen || i.Kind == "episode") list.Add(Menu.Divider());
        if (!i.IsFinished) Row("Mark as watched", Glyph.Check, () => Do.Watched(i, true));
        // Part way through counts too: unwatching clears where it left off.
        if (i.IsWatched || i.Progress?.Position > 0) Row("Mark as unwatched", Glyph.Close, () => Do.Watched(i, false));
        if (i.Kind is "movie" or "show")
        {
            var on = Listed(i, onWatchlist);
            Row(on ? "Remove from watchlist" : "Add to watchlist", on ? Glyph.Remove : Glyph.Bookmark, () => Do.Watchlist(i, !on));
            if (State.IsAdmin) Row("Add to collection…", Glyph.Add, () => Do.Collect(i));
        }
        if (i.IsPlayable && State.Limits?.CanDownload == true)
        {
            if (State.Downloads.Item(i.Id) is { } x) Row("Remove download", Glyph.Delete, () => State.Downloads.Remove(x.Id));
            else Row("Download", Glyph.Download, () => Do.Download(i));
        }
        if (State.CanStream && i.Kind != "season")
        {
            list.Add(Menu.Divider());
            Row(i.Kind == "show" ? "Look for new episodes and versions" : "Look for new versions", Glyph.Refresh, () => Do.FindVersions(i));
        }
        if (continuing)
        {
            list.Add(Menu.Divider());
            Row("Remove from Continue Watching", Glyph.Close, () => Do.StopContinuing(i), red: true);
        }
        return list;
    }

    static (string Id, long At, bool? On) asked;

    /// Whether it's on the watchlist: asked for as the menu opens, which is
    /// drawn again once the server has said.
    static bool Listed(Item i, bool known)
    {
        if (known) return true;
        if (asked.Id == i.Id && Environment.TickCount64 - asked.At < 4000) return asked.On ?? false;
        asked = (i.Id, Environment.TickCount64, null);
        if (State.Api is { } api)
            App.OnUi(async () =>
            {
                try
                {
                    var on = (await api.Item(i.Id)).OnWatchlist;
                    if (asked.Id != i.Id) return;
                    asked = (i.Id, Environment.TickCount64, on);
                    if (on == true) Menu.Refresh();
                }
                catch { }
            });
        return false;
    }

    /// On a title the server may not have yet, which streaming adds.
    public static IEnumerable<UIElement> For(TitleView t)
    {
        if (t.Item is { } i) return For(i);
        return
        [
            Menu.Title(t.Title),
            Menu.Row("Open details", () => Do.Open(t), glyph: Glyph.Info),
            Menu.Row("Add to watchlist", () => Do.Try(async () =>
            {
                if (State.Api is not { } api) return;
                try
                {
                    var item = await api.AddStreamTitle(t.TmdbId, t.MediaType);
                    await api.SetWatchlist(item.Id, true);
                }
                catch (Exception e) { throw new WrenTVException("Couldn’t add it: " + e.Message); }
                State.Say("Added to your watchlist");
                State.Bump();
            }), glyph: Glyph.Bookmark),
        ];
    }
}
