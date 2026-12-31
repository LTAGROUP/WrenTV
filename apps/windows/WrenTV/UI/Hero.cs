using System.Numerics;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using WrenTV.Core;

namespace WrenTV.UI;

/// What a hero shows, and what its buttons act on.
sealed record HeroEntry(string Id, string Title, string Meta = "", string? Overview = null, string? Logo = null, string? Backdrop = null)
{
    public Item? Item { get; init; }
    /// A title the server doesn't have, whose logo comes from Logos.
    public TitleView? Listing { get; init; }
    public WrenCollection? Collection { get; init; }
    /// Set for a film that isn't out at home yet: the day, or "" when unknown.
    public string? Coming { get; init; }

    public static HeroEntry Of(Item i)
    {
        var meta = new List<string>();
        if (i.Kind == "episode") meta.Add($"{i.EpisodeLabel} · {i.Title}");
        if (i.Year is { } y) meta.Add(y.ToString());
        if (!string.IsNullOrEmpty(i.ContentRating)) meta.Add(i.ContentRating!);
        if (i.Genres is { Count: > 0 } g) meta.Add(g[0]);
        if (i.RuntimeMin is > 0 and var m) meta.Add(Format.Runtime(m));
        if (i.Rating is > 0 and var r) meta.Add($"★ {r:0.0}");
        return new(i.Id, i.Kind == "episode" ? i.ShowTitle ?? i.Title : i.Title, string.Join(" · ", meta), i.Overview, i.Kind == "episode" ? null : i.LogoPath, i.BackdropPath) { Item = i };
    }

    public static HeroEntry Of(TitleView t)
    {
        var coming = t.ComingSoon == true ? Format.ComingDay(t.AvailableOn) ?? "" : null;
        if (t.Item is { } i)
        {
            var e = Of(i);
            return e with { Backdrop = e.Backdrop ?? t.BackdropPath, Coming = coming };
        }
        var meta = new List<string>();
        if (t.Year is { } y) meta.Add(y.ToString());
        meta.Add(t.MediaType == "show" ? "Series" : "Movie");
        if (t.Rating is > 0 and var r) meta.Add($"★ {r:0.0}");
        return new(t.Key, t.Title, string.Join(" · ", meta), t.Overview, null, t.BackdropPath) { Listing = t, Coming = coming };
    }

    public static HeroEntry Of(HubCard h) => new("hub:" + h.Id, h.Name, h.KindLabel, h.Tagline, null, h.BackdropPath);

    public static HeroEntry Of(WrenCollection c) => new("collection:" + c.Id, c.Name, c.ItemCount is { } n ? Say.Count(n, "title") : "",
        string.IsNullOrEmpty(c.Description) ? null : c.Description, null, c.BackdropPath) { Collection = c };
}

/// Clear logos for titles the server doesn't have yet, so a hero can show one
/// as soon as its title comes up. Asks made together go in one request.
static class Logos
{
    static readonly Dictionary<string, string> known = [];
    static readonly HashSet<string> asked = [];
    static readonly List<string> pending = [];
    static bool sending;
    public static event Action? Changed;

    public static string? Of(TitleView? t) => t == null ? null : t.Item?.LogoPath ?? (known.GetValueOrDefault(t.Key) is { Length: > 0 } s ? s : null);

    public static async void Want(TitleView t)
    {
        if (t.Item != null || known.ContainsKey(t.Key) || !asked.Add(t.Key)) return;
        pending.Add(t.Key);
        if (sending) return;
        sending = true;
        // The rest of the row's cards ask before it's sent.
        await Task.Delay(60);
        while (pending.Count > 0)
        {
            var batch = pending.Take(30).ToList();
            pending.RemoveRange(0, batch.Count);
            try
            {
                var got = await App.State.Api!.TitleLogos(batch);
                foreach (var (k, v) in got) known[k] = v;
                // The server couldn't look these up just now.
                asked.ExceptWith(batch.Where(k => !got.ContainsKey(k)));
                Changed?.Invoke();
            }
            catch { asked.ExceptWith(batch); } // asked again next time it's shown
        }
        sending = false;
    }
}

/// A hero's artwork: edge to edge, fading into the page, very slowly growing.
sealed class HeroArt : Grid
{
    readonly Grid art = new();
    readonly double to, seconds;
    string? shown;

    public HeroArt(double to = 1.06, double seconds = 14)
    {
        (this.to, this.seconds) = (to, seconds);
        IsHitTestVisible = false;
        // On a canvas the picture takes the room there is and never asks for
        // more: left to itself it makes the page as tall as it is wide.
        Children.Add(new Canvas { Children = { art } });
        Children.Add(new Border { Background = Kit.Gradient(Tokens.Background, false, (0.3, 0), (0.55, 0.35), (0.8, 0.78), (0.98, 1)) });
        Children.Add(new Border { Background = Kit.Gradient(Tokens.Background, true, (0, 0.8), (0.28, 0.5), (0.58, 0)) });
        // The art's edge would show as a line under the fade.
        Children.Add(new Border { Height = 3, VerticalAlignment = VerticalAlignment.Bottom, Background = new SolidColorBrush(Tokens.Background) });
        SizeChanged += (_, e) =>
        {
            (art.Width, art.Height) = (e.NewSize.Width, e.NewSize.Height);
            Clip = new RectangleGeometry { Rect = new(0, 0, e.NewSize.Width, e.NewSize.Height) };
        };
    }

    public async void Show(string? path)
    {
        if (path == shown) return;
        shown = path;
        var old = art.Children.ToList();
        if (App.State.Api?.ImageUrl(path, "w1280") is { } url)
        {
            var img = Ui.Image(url, 1600);
            img.VerticalAlignment = VerticalAlignment.Center;
            var hold = Kit.Fades(new Grid { Opacity = 0, Children = { img } }, 700);
            Ui.There(img, () => { hold.Opacity = 1; Kit.Drift(img, to, seconds); });
            art.Children.Add(hold);
        }
        await Task.Delay(120);
        foreach (var o in old) o.Opacity = 0;
        await Task.Delay(750);
        foreach (var o in old) art.Children.Remove(o);
    }
}

/// A title's name and details over its artwork.
sealed class HeroText : StackPanel
{
    readonly HeroEntry entry;
    readonly Grid name = new();
    readonly double wide, tall;

    public HeroText(HeroEntry entry, string? label, UIElement? actions, double wide = 330, double tall = 106, double minHeight = 0)
    {
        (this.entry, this.wide, this.tall) = (entry, wide, tall);
        MaxWidth = 540;
        HorizontalAlignment = HorizontalAlignment.Left;
        var words = new StackPanel { VerticalAlignment = VerticalAlignment.Bottom };
        if (label != null)
        {
            var l = Ui.Title(label.ToUpperInvariant(), 11);
            l.CharacterSpacing = 100;
            l.Foreground = Kit.White(0.7);
            l.Margin = new Thickness(0, 0, 0, 12);
            words.Children.Add(l);
        }
        words.Children.Add(name);
        Name();
        if (entry.Meta.Length > 0)
        {
            var m = Ui.Text(entry.Meta, 14, color: Kit.Cream(0.8));
            m.Margin = new Thickness(0, 12, 0, 0);
            words.Children.Add(m);
        }
        if (!string.IsNullOrEmpty(entry.Overview))
        {
            var o = Ui.Text(entry.Overview, 14, color: Kit.Cream(0.88), maxLines: 2);
            o.LineHeight = 21;
            o.Margin = new Thickness(0, 8, 0, 0);
            words.Children.Add(o);
        }
        Children.Add(new Grid { MinHeight = minHeight, Children = { words } });
        if (actions is FrameworkElement a) { a.Margin = new Thickness(0, 16, 0, 0); Children.Add(a); }
        if (entry.Listing is not { } t) return;
        Loaded += (_, _) => Logos.Changed += Name;
        Unloaded += (_, _) => Logos.Changed -= Name;
        Logos.Want(t);
    }

    string? logo = "";

    new void Name()
    {
        var path = entry.Logo ?? Logos.Of(entry.Listing);
        if (path == logo) return;
        logo = path;
        name.Children.Clear();
        name.Children.Add(Logo(path, entry.Title, wide, tall) ?? (UIElement)Big(entry.Title, 42, 2));
    }

    public static TextBlock Big(string text, double size, int lines)
    {
        var t = Ui.Title(text, size);
        t.TextWrapping = TextWrapping.WrapWholeWords;
        t.MaxLines = lines;
        t.LineHeight = size * 1.12;
        return t;
    }

    public static Image? Logo(string? path, string title, double wide, double tall)
    {
        if (string.IsNullOrEmpty(path)) return null;
        var img = Kit.Named(Ui.Image(App.State.Api?.ImageUrl(path, "w500"), 0, Stretch.Uniform), title);
        img.MaxWidth = wide;
        img.MaxHeight = tall;
        img.HorizontalAlignment = HorizontalAlignment.Left;
        return img;
    }
}

/// Play, or when it's out, and Details for whatever a hero shows.
static class HeroActions
{
    static AppState State => App.State;

    /// How far through something is, inside its Resume button.
    public static StackPanel PlayLabel(string word, WatchState? p)
    {
        var row = Kit.Label(Glyph.Play, word);
        if (Format.Left(p) is not { } left) return row;
        var bar = new Grid { Width = 46, Height = 4, CornerRadius = new CornerRadius(2), Background = new SolidColorBrush(Kit.Alpha(Tokens.Ink, 0.2)), VerticalAlignment = VerticalAlignment.Center };
        bar.Children.Add(new Border { Width = Math.Max(4, 46 * p!.Fraction), HorizontalAlignment = HorizontalAlignment.Left, Background = new SolidColorBrush(Tokens.Ember), CornerRadius = new CornerRadius(2) });
        row.Children.Add(bar);
        row.Children.Add(new TextBlock { Text = left, FontSize = 13, FontWeight = FontWeights.Medium, Opacity = 0.7, VerticalAlignment = VerticalAlignment.Center });
        return row;
    }

    /// In place of Play for a film that isn't out at home. day is "" when it isn't known.
    public static Border Coming(string day)
    {
        var row = Ui.Row(9, Ui.Icon(Glyph.Calendar, 15, new SolidColorBrush(Tokens.EmberText)), Ui.Text("Coming soon", 15, FontWeights.SemiBold));
        if (day.Length > 0) row.Children.Add(Ui.Text(day, 13, FontWeights.Medium, Kit.Cream(0.7)));
        foreach (var c in row.Children) ((FrameworkElement)c).VerticalAlignment = VerticalAlignment.Center;
        return new Border { Child = row, Height = 44, Padding = new Thickness(22, 0, 22, 0), CornerRadius = new CornerRadius(22), Background = Kit.Cream(0.12), BorderBrush = Kit.Cream(0.18), BorderThickness = new Thickness(1) };
    }

    /// word is in place of "Play", with no Details beside it.
    public static StackPanel Of(HeroEntry e, string? word = null)
    {
        var row = Ui.Row(10);
        if (e.Coming is { } day) row.Children.Add(Coming(day));
        else if (e.Item is { } i)
        {
            Item? next = null;
            Button b = null!;
            void Show()
            {
                var on = i.Kind == "show" ? next : i;
                var p = on is { InProgress: true } ? on.Progress : null;
                b.Content = PlayLabel(word ?? (next != null ? $"{(next.InProgress ? "Resume" : "Play")} {next.EpisodeLabel}" : p != null ? "Resume" : "Play"), p);
            }
            b = Kit.Button("", () => { if (next != null) Do.Play(next, show: i.Title); else Do.PlayAny(i); }, Look.Primary);
            Show();
            row.Children.Add(b);
            // A show's next episode, once it has stayed a moment.
            if (i.Kind == "show")
                b.Loaded += async (_, _) =>
                {
                    await Task.Delay(300);
                    if (!b.IsLoaded || next != null || State.Api is not { } api) return;
                    try { next = (await api.Item(i.Id)).NextEpisode; if (next != null) Show(); } catch { }
                };
        }
        else if (e.Listing is { } t && State.CanStream) row.Children.Add(Kit.Primary(word ?? "Play", () => Do.Play(t), Glyph.Play));
        if (word != null) return row;
        if (e.Item is { } item) row.Children.Add(Kit.Glass("Details", () => Do.Open(item), Glyph.Info));
        else if (e.Listing is { } l) row.Children.Add(Kit.Glass("Details", () => Do.Open(l), Glyph.Info));
        else if (e.Collection is { } c) row.Children.Add(Kit.Primary("Open collection", () => App.Shell?.Push(new CollectionPage(c)), Glyph.Stack));
        return row;
    }
}

/// The top of a page: artwork, and the title it's of. On most pages it changes
/// to whatever the pointer rests on.
sealed class Hero : Grid
{
    readonly HeroArt art;
    readonly Grid words = new() { VerticalAlignment = VerticalAlignment.Bottom, Margin = new Thickness(Page.Gutter, 0, Page.Gutter, 18) };
    readonly double least, most, share;
    readonly string? label;
    /// Stays on its own entry whatever is pointed at.
    readonly bool still;
    HeroEntry? shown;
    int pointed;

    /// The hero's buttons, in place of Play and Details.
    public Func<UIElement?>? Controls;

    public Hero(string? label, bool still = false, double least = 380, double most = 500, double share = 0.6)
    {
        (this.label, this.still, this.least, this.most, this.share) = (label, still, least, most, share);
        art = new HeroArt(1.06, 20);
        Children.Add(art);
        Children.Add(words);
        Height = Tall();
        Loaded += (_, _) => { Height = Tall(); if (App.Shell != null) App.Shell.SizeChanged += Fit; };
        Unloaded += (_, _) => { if (App.Shell != null) App.Shell.SizeChanged -= Fit; };
    }

    void Fit(object sender, WindowSizeChangedEventArgs e) => Height = Tall();
    double Tall() => Math.Clamp((App.Shell?.Bounds.Height ?? 800) * share, least, most);

    /// The page's own entry. When it's shown already only its words change.
    public void Set(HeroEntry e)
    {
        if (shown != null && !still && shown.Id != e.Id && pointed > 0) return;
        Show(e);
    }

    /// Draws the same entry again.
    public void Again() { if (shown is { } e) { shown = null; Show(e); } }

    void Show(HeroEntry e)
    {
        if (shown == e) return;
        shown = e;
        art.Show(e.Backdrop);
        Swap(words, new HeroText(e, label, Controls?.Invoke() ?? HeroActions.Of(e), 300, 92, 132));
    }

    /// Fades one thing into another in the same place.
    public static async void Swap(Grid g, FrameworkElement to, double rise = 0)
    {
        var old = g.Children.ToList();
        to.VerticalAlignment = VerticalAlignment.Bottom;
        g.Children.Add(to);
        if (old.Count == 0 || !Kit.Moves) { foreach (var o in old) g.Children.Remove(o); return; }
        to.Opacity = 0;
        to.Translation = new Vector3(0, (float)rise, 0);
        foreach (var o in old) { o.IsHitTestVisible = false; Kit.Fades(o, 180); o.Opacity = 0; }
        await Task.Delay(30);
        Kit.Fades(to, 350);
        to.TranslationTransition = new Vector3Transition { Duration = TimeSpan.FromMilliseconds(450) };
        to.Opacity = 1;
        to.Translation = Vector3.Zero;
        await Task.Delay(220);
        foreach (var o in old) g.Children.Remove(o);
    }

    /// A card is pointed at: the hero of the page in front shows its title.
    public static async void Point(HeroEntry e)
    {
        if (App.Shell?.TopPage?.Hero is not { still: false } h) return;
        var n = ++h.pointed;
        // Skimming along a row shouldn't flash every title past.
        await Task.Delay(220);
        if (n == h.pointed && h.IsLoaded) h.Show(e);
    }
}

/// The top of Home: a few titles taking turns.
sealed class HomeHero : Grid
{
    const int Turn = 8;
    readonly HeroArt art = new();
    readonly Grid words = new();
    readonly StackPanel dots = Ui.Row(7);
    readonly DispatcherTimer timer = new() { Interval = TimeSpan.FromSeconds(Turn) };
    List<HeroEntry> slides = [];
    int index;
    bool hovering;

    public HomeHero()
    {
        dots.Margin = new Thickness(0, 20, 0, 0);
        var col = new StackPanel { VerticalAlignment = VerticalAlignment.Bottom, Margin = new Thickness(Page.Gutter, 0, Page.Gutter, 22), Children = { words, dots } };
        Children.Add(art);
        Children.Add(col);
        Height = Tall();
        // Its turn waits while the pointer is on its words.
        Kit.Hoverable(words, on => { hovering = on; Next(); }, pointer: false);
        words.Background = Kit.Clear;
        words.HorizontalAlignment = HorizontalAlignment.Left;
        timer.Tick += (_, _) => { if (slides.Count > 1) Go((index + 1) % slides.Count); };
        Loaded += (_, _) => { Height = Tall(); if (App.Shell != null) App.Shell.SizeChanged += Fit; Next(); };
        Unloaded += (_, _) => { if (App.Shell != null) App.Shell.SizeChanged -= Fit; timer.Stop(); };
    }

    void Fit(object sender, WindowSizeChangedEventArgs e) => Height = Tall();
    static double Tall() => Math.Clamp((App.Shell?.Bounds.Height ?? 800) * 0.74, 440, 600);

    public void Set(List<HeroEntry> now)
    {
        var showing = index < slides.Count ? slides[index].Id : null;
        slides = now;
        // Each title's logo, ready before its turn.
        foreach (var s in slides) if (s.Listing is { } t) Logos.Want(t);
        Go(Math.Max(0, slides.FindIndex(s => s.Id == showing)));
    }

    HeroEntry? shown;

    void Go(int i)
    {
        index = i;
        if (slides.Count == 0) return;
        var e = slides[i];
        if (shown != e)
        {
            var again = shown?.Id == e.Id;
            shown = e;
            art.Show(e.Backdrop);
            var watching = e.Item is { } x && (x.InProgress || x.Kind == "episode");
            Hero.Swap(words, new HeroText(e, watching ? "Continue watching" : "Trending this week", HeroActions.Of(e)), again ? 0 : 14);
        }
        Next();
    }

    /// Starts the turn of the title on show, unless something holds it.
    void Next()
    {
        timer.Stop();
        dots.Children.Clear();
        if (slides.Count < 2) return;
        var runs = !hovering && IsLoaded;
        for (var i = 0; i < slides.Count; i++)
        {
            var n = i;
            var line = new Grid { Width = 30, Height = 2, CornerRadius = new CornerRadius(1), Background = Kit.Cream(0.3) };
            if (i == index)
            {
                var fill = new Border { Background = Kit.Cream(1) };
                line.Children.Add(fill);
                if (runs && Kit.Moves) Kit.Fill(fill, Turn);
            }
            var b = Kit.Named(Kit.Button(new Grid { Height = 16, Background = Kit.Clear, Children = { line } }, () => Go(n), Look.Plain), $"Show {slides[i].Title}");
            line.VerticalAlignment = VerticalAlignment.Center;
            dots.Children.Add(b);
        }
        if (runs) timer.Start();
    }
}
