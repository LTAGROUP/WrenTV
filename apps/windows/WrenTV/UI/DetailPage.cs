using System.Numerics;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using WrenTV.Core;

namespace WrenTV.UI;

/// A movie, show, season or episode, filling the window.
sealed class DetailPage(string id) : Page
{
    ItemDetail? detail;
    Extras? extras;
    bool extrasAsked, risen;
    /// The file to play.
    readonly VersionPick version = new();
    /// The versions there were before the last look, so new ones say so.
    HashSet<string>? known;
    bool looking;
    string? note;
    int looks;

    // The parts that change while the page is up.
    readonly HeroArt art = new(1.12, 30);
    readonly StackPanel buttons = new() { Orientation = Orientation.Horizontal, Spacing = 10 };
    readonly TextBlock said = Ui.Secondary("", 13, 2);
    readonly Grid ratings = new();
    readonly StackPanel rest = new() { Spacing = 34 };
    Button? versions;

    // Seasons
    string? seasonId;
    List<Item>? episodes;
    List<UpcomingEpisode> upcoming = [];
    readonly StackPanel seasons = new() { Spacing = 14 };
    int seasonAsk;

    protected override double ClearFor => 200;
    Item Item => detail!.Item;
    /// Whoever may stream can have this looked for again.
    bool CanLook => State.CanStream && detail?.Streaming == true && Item.IsPlayable;

    protected override async Task<UIElement> Build()
    {
        var d = await State.Api!.Item(id);
        detail = d;
        version.Loaded(d);
        foreach (var p in new FrameworkElement[] { art, buttons, said, ratings, rest, seasons }) (p.Parent as Panel)?.Children.Remove(p);
        var col = new StackPanel { Children = { Hero_(d) } };
        var under = new StackPanel { Spacing = 34, Padding = new Thickness(0, 18, 0, 48) };
        if (Item.Kind == "show" && d.Children is { Count: > 0 } list)
        {
            under.Children.Add(seasons);
            if (seasonId == null || list.All(s => s.Id != seasonId)) seasonId = DefaultSeason(list)?.Id;
            Seasons();
            LoadSeason();
        }
        else if (Item.Kind == "season") under.Children.Add(Episodes.Strip(d.Children, d.Upcoming ?? [], d.NextEpisode?.Id, "Next up", Play));
        under.Children.Add(rest);
        if (d.Files is { Count: > 0 } files) under.Children.Add(Files(files));
        col.Children.Add(under);
        if (!extrasAsked)
        {
            extrasAsked = true;
            if (Item.Kind is "movie" or "show") rest.Children.Add(Cards.Skeleton("More like this"));
            App.OnUi(LoadExtras);
        }
        if (d.Looking == true && !looking) App.OnUi(WatchLook);
        risen = true;
        return Scroller(col);
    }

    async Task LoadExtras()
    {
        try { extras = await State.Api!.Extras(id); } catch { }
        rest.Children.Clear();
        More();
        Ratings_();
        Buttons();
    }

    // The top

    T Rise<T>(T e, int order, double above = 0) where T : FrameworkElement
    {
        if (above > 0) e.Margin = new Thickness(0, above, 0, 0);
        return risen ? e : Kit.Rise(e, order);
    }

    Grid Hero_(ItemDetail d)
    {
        var i = d.Item;
        var words = new StackPanel { MaxWidth = 700, HorizontalAlignment = HorizontalAlignment.Left, VerticalAlignment = VerticalAlignment.Bottom, Margin = new Thickness(Gutter, 130, Gutter, 24) };
        words.Children.Add(Rise(Titles(d), 0));
        words.Children.Add(Rise(Meta(d), 1, 14));
        words.Children.Add(ratings);
        Ratings_();
        if (!string.IsNullOrEmpty(i.Tagline))
        {
            var t = Ui.Secondary(i.Tagline, 16, 2);
            t.FontStyle = Windows.UI.Text.FontStyle.Italic;
            words.Children.Add(Rise(t, 2, 10));
        }
        if (!string.IsNullOrEmpty(i.Overview))
        {
            var t = Ui.Text(i.Overview, 15, color: Kit.Cream(0.9), maxLines: 4);
            t.LineHeight = 23;
            Overlay.Tip(t, () => t.IsTextTrimmed ? i.Overview : "");
            words.Children.Add(Rise(t, 3, 8));
        }
        Buttons();
        words.Children.Add(Rise(buttons, 4, 20));
        said.Margin = new Thickness(0, 10, 0, 0);
        Note();
        words.Children.Add(said);
        var g = new Grid { Background = Kit.Clear, Children = { art, words } };
        art.Margin = new Thickness(0, 0, 0, -110); // fades out under the first row
        art.Show(i.BackdropPath ?? d.Show?.BackdropPath ?? i.StillPath);
        void Fit() => g.MinHeight = Math.Clamp((App.Shell?.Bounds.Height ?? 800) * 0.78, 420, 620);
        void Sized(object s, WindowSizeChangedEventArgs e) => Fit();
        Fit();
        g.Loaded += (_, _) => { if (App.Shell != null) App.Shell.SizeChanged += Sized; };
        g.Unloaded += (_, _) => { if (App.Shell != null) App.Shell.SizeChanged -= Sized; };
        Menu.OnRightClick(g, () => Menus.For(Item, onWatchlist: detail?.OnWatchlist == true, isOpen: true));
        return g;
    }

    static FrameworkElement Titles(ItemDetail d)
    {
        var i = d.Item;
        var logo = i.LogoPath ?? d.Show?.LogoPath;
        if (i.Kind is not ("episode" or "season")) return (FrameworkElement?)HeroText.Logo(logo, i.Title, 420, 150) ?? HeroText.Big(i.Title, 42, 3);
        var p = Ui.Column(10);
        if (d.Show is { } show)
        {
            UIElement name = HeroText.Logo(logo, show.Title, 240, 72) ?? (UIElement)new TextBlock { Text = show.Title, FontFamily = Ui.Heading, FontWeight = FontWeights.Bold, FontSize = 20, Foreground = Theme.SecondaryText };
            var b = Kit.Named(Kit.Button(name, () => Do.Open(show), Look.Plain), show.Title);
            b.HorizontalAlignment = HorizontalAlignment.Left;
            p.Children.Add(b);
        }
        p.Children.Add(HeroText.Big(i.Kind == "episode" ? $"{i.EpisodeLabel} · {i.Title}" : i.DisplayTitle, 34, 2));
        return p;
    }

    Flow Meta(ItemDetail d)
    {
        var i = d.Item;
        var parts = new List<string>();
        if (i.Year is { } y) parts.Add(y.ToString());
        if (!string.IsNullOrEmpty(i.ContentRating)) parts.Add(i.ContentRating);
        if (i.RuntimeMin is > 0 and var m) parts.Add(Format.Runtime(m));
        if (i.Rating is > 0 and var r) parts.Add($"★ {r:0.0}");
        var row = new Flow { Gap = 10, RowGap = 8 };
        void Put(FrameworkElement e) { e.VerticalAlignment = VerticalAlignment.Center; row.Children.Add(e); }
        if (parts.Count > 0) Put(Ui.Text(string.Join(" · ", parts), 14, color: Kit.Cream(0.8)));
        if (i.Kind is "movie" or "show")
            foreach (var g in (i.Genres ?? []).Take(3))
            {
                var box = new Border { Child = Ui.Text(g, 12.5), Padding = new Thickness(10, 3, 10, 4), CornerRadius = new CornerRadius(12), Background = Kit.Cream(0.1) };
                var b = Kit.Named(Kit.Button(box, () => App.Shell?.Push(new GenrePage(g)), Look.Plain, $"More {g}"), g);
                b.OnHover(h => box.Background = Kit.Cream(h ? 0.2 : 0.1));
                Put(b);
            }
        foreach (var b in (d.Files?.FirstOrDefault(f => f.Id == version.Id) ?? d.Files?.FirstOrDefault())?.Badges ?? []) Put(Ui.Badge(b));
        return row;
    }

    /// Rotten Tomatoes, IMDb, Metacritic and TMDB scores.
    void Ratings_()
    {
        ratings.Children.Clear();
        if (extras?.Ratings is not { } r || detail == null || Item.Kind is not ("movie" or "show")) return;
        var row = Ui.Row(8);
        void Pill(string? tip, params UIElement[] parts)
        {
            var p = Ui.Row(6, parts);
            foreach (var c in parts) ((FrameworkElement)c).VerticalAlignment = VerticalAlignment.Center;
            var b = new Border { Child = p, Height = 30, Padding = new Thickness(9, 0, 9, 0), CornerRadius = new CornerRadius(7), Background = Kit.White(0.08), BorderBrush = Kit.White(0.12), BorderThickness = new Thickness(1) };
            if (tip != null) Overlay.Tip(b, tip);
            row.Children.Add(b);
        }
        static UIElement Bold(string t) => Ui.Text(t, 14, FontWeights.Bold);
        if (r.RottenTomatoes is > 0 and var rt) Pill("Rotten Tomatoes (critics)", new Ellipse { Width = 11, Height = 11, Fill = new SolidColorBrush(rt >= 60 ? Tokens.Ember : Tokens.Good) }, Bold($"{rt}%"));
        if (r.Imdb is > 0 and var imdb)
        {
            var parts = new List<UIElement>
            {
                new Border { Background = new SolidColorBrush(Kit.Hex("#F5C518")!.Value), CornerRadius = new CornerRadius(3), Padding = new Thickness(4, 0, 4, 1), Child = Ui.Text("IMDb", 11, FontWeights.ExtraBold, Kit.Black(1)) }, Bold($"{imdb:0.0}"),
            };
            if (r.ImdbVotes is > 0 and var v) parts.Add(Ui.Secondary(v >= 1_000_000 ? $"{v / 1e6:0.0}M" : v >= 1000 ? $"{v / 1000}K" : v.ToString(), 12));
            Pill(null, [.. parts]);
        }
        if (r.Metacritic is > 0 and var mc) Pill("Metacritic", Ui.Text("MC", 11, FontWeights.ExtraBold), Bold(mc.ToString()));
        if (r.Tmdb is > 0 and var t) Pill(null, Ui.Text("TMDB", 11, FontWeights.ExtraBold, new SolidColorBrush(Kit.Hex("#00D1D9")!.Value)), Bold($"{Math.Round(t * 10)}%"));
        if (row.Children.Count == 0) return;
        row.Margin = new Thickness(0, 10, 0, 0);
        ratings.Children.Add(Kit.FadeIn(row));
    }

    /// Under the buttons: why there's nothing to play yet, or what looking
    /// again came to.
    void Note()
    {
        said.Text = note ?? (detail?.ComingSoon == true ? "This isn’t out to watch at home yet. Add it to your watchlist to find it when it is." : "");
        said.Visibility = said.Text.Length > 0 ? Visibility.Visible : Visibility.Collapsed;
    }

    void Buttons()
    {
        if (detail is not { } d) return;
        var i = d.Item;
        var held = versions != null && Menu.Over(versions);
        buttons.Children.Clear();
        void Put(UIElement e) => buttons.Children.Add(e);
        void PlayButton(Item x, string word)
        {
            var b = Kit.Button(HeroActions.PlayLabel(word, x.InProgress ? x.Progress : null), () => Play(x), Look.Primary);
            // Enter plays as soon as the page is open.
            b.Loaded += (_, _) => { if (!Overlay.Busy && App.Shell?.TopPage == this && Microsoft.UI.Xaml.Input.FocusManager.GetFocusedElement(XamlRoot) is not TextBox) b.Focus(FocusState.Programmatic); };
            Put(b);
        }
        var soon = d.ComingSoon == true;
        if (soon) Put(HeroActions.Coming(Format.ComingDay(d.AvailableOn) ?? ""));
        else if (i.IsPlayable)
        {
            PlayButton(i, i.InProgress ? "Resume" : "Play");
            if (i.InProgress) Put(Kit.Round(Glyph.Undo, "Start over", () => Play(i, true)));
        }
        else if (d.NextEpisode is { } next) PlayButton(next, $"{(next.InProgress ? "Resume" : "Play")} {next.EpisodeLabel}");
        if (extras?.Trailer is { } t) Put(Kit.Round(Glyph.Video, t.Name.Length == 0 ? "Trailer" : $"Trailer: {t.Name}", () => Trailers.Show(t, i.Title)));
        if (d.OnWatchlist is { } listed)
        {
            // Flips at once; the server catches up behind it.
            Put(Kit.Round(listed ? Glyph.Check : Glyph.Bookmark, listed ? "On your watchlist" : "Add to watchlist", async () =>
            {
                d.OnWatchlist = !listed;
                Buttons();
                try { await State.Api!.SetWatchlist(i.Id, !listed); State.Bump(); }
                catch (Exception e) { d.OnWatchlist = listed; Buttons(); State.Say(e.Message); }
            }, on: listed));
        }
        if (!soon)
        {
            Put(Kit.Round(i.IsWatched ? Glyph.Eye : Glyph.Hide, i.IsWatched ? "Watched" : "Mark as watched", () => Do.Watched(i, !i.IsWatched), on: i.IsWatched));
            if (i.IsPlayable && d.CanDownload == true && (d.Files is { Count: > 0 } || d.Streaming == true)) Put(new DownloadButton(i, d.Show, () => version.Id));
        }
        if (State.IsAdmin && i.Kind is "movie" or "show" && State.IsAdmin) Put(Kit.Round(Glyph.Add, "Add to collection", () => Do.Collect(i)));
        versions = null;
        if (soon)
        {
            if (!CanLook) return;
            var b = Kit.Glass(looking ? "Checking…" : "Check again", Look_, Glyph.Refresh);
            b.IsEnabled = !looking;
            Put(b);
        }
        else if (i.IsPlayable && (d.Files?.Count > 1 || CanLook))
        {
            versions = Versions();
            Put(versions);
            // The menu that was open goes on under the new button.
            if (held) { Menu.Close(); versions.Loaded += (s, _) => Open((Button)s); }
        }
    }

    // Versions

    static string VersionName(MediaFileView f) => !string.IsNullOrEmpty(f.Label) ? f.Label : string.Join(" · ", new[] { f.Badges.FirstOrDefault(), f.Size > 0 ? Format.Size(f.Size) : null }.Where(x => x != null));

    Button Versions()
    {
        var picked = detail!.Files?.FirstOrDefault(f => f.Id == version.Id);
        var word = Ui.Text("Version", 15, FontWeights.Medium, Theme.SecondaryText);
        var name = Ui.Text(picked == null ? "Auto" : VersionName(picked), 15, FontWeights.Medium);
        name.MaxWidth = 200;
        FrameworkElement end = looking ? Kit.Spinner(14) : Ui.Icon(Glyph.Down, 10);
        var row = Ui.Row(8, word, name, end);
        foreach (var c in row.Children) ((FrameworkElement)c).VerticalAlignment = VerticalAlignment.Center;
        Button b = null!;
        b = Kit.Named(Kit.Button(row, () => Open(b), Look.Glass), $"Version, {name.Text}");
        return b;
    }

    void Open(Button b) => Menu.Toggle(b, () =>
    {
        var list = new List<UIElement> { Menu.Row("Auto", () => Pick(null), "Picks what plays best on this PC", selected: version.Id == null) };
        foreach (var f in detail?.Files ?? [])
            list.Add(Menu.Row(VersionName(f), () => Pick(f.Id), string.IsNullOrEmpty(f.Label) ? null : string.Join(" · ", f.Badges), selected: version.Id == f.Id, isNew: known?.Contains(f.Id) == false));
        if (CanLook)
        {
            list.Add(Menu.Divider());
            list.Add(Menu.Row(looking ? "Looking…" : "Look for new versions", Look_, "If none of these is right, or won’t play", Glyph.Refresh, spinning: looking, keepsOpen: true));
        }
        return list;
    }, minWidth: 300);

    void Pick(string? file) { version.Id = file; Reload(quiet: true); }

    /// Asks for more versions, for when none is right or something's wrong.
    async void Look_()
    {
        if (looking || detail == null) return;
        known = (detail.Files ?? []).Select(f => f.Id).ToHashSet();
        looking = true;
        note = "Looking for new versions…";
        Note();
        Buttons();
        try
        {
            await State.Api!.FindVersions(id);
            await WatchLook();
        }
        catch (Exception e)
        {
            looking = false;
            note = e.Message;
            Note();
            Buttons();
        }
    }

    /// Follows a look until it's over, showing what it finds as it comes.
    async Task WatchLook()
    {
        if (State.Api is not { } api) return;
        var mine = ++looks;
        known ??= (detail?.Files ?? []).Select(f => f.Id).ToHashSet();
        looking = true;
        note = "Looking for new versions…";
        Note();
        Buttons();
        for (var misses = 0; misses <= 5;)
        {
            await Task.Delay(2000);
            // Left the page: it's picked up again on coming back.
            if (!IsLoaded || mine != looks) { if (mine == looks) (looking, note) = (false, null); return; }
            VersionsResponse v;
            try { v = await api.Versions(id); misses = 0; } catch { misses++; continue; }
            if ((v.Versions?.Count ?? 0) != (detail?.Files?.Count ?? 0))
                try { detail = await api.Item(id); version.Loaded(detail); Buttons(); } catch { }
            if (v.Looking != true) break;
        }
        try { detail = await api.Item(id); version.Loaded(detail); } catch { }
        var fresh = (detail?.Files ?? []).Count(f => !known.Contains(f.Id));
        looking = false;
        note = fresh > 0 ? $"Found {Say.Count(fresh, "new version")}." : "Nothing new was found. You have the best there is right now.";
        Reload(quiet: true);
        await Task.Delay(8000);
        if (mine != looks) return;
        note = null;
        Note();
    }

    void Play(Item i) => Play(i, false);
    void Play(Item i, bool fromStart) =>
        Do.Play(i, fromStart, i.Id == id && detail != null ? version.ToPlay(detail) : null, detail?.Show?.Title ?? (Item.Kind == "show" ? Item.Title : null));

    // Seasons

    /// The season of the next episode to watch, else the first regular one.
    Item? DefaultSeason(List<Item> list) =>
        (detail?.NextEpisode is { } n ? list.FirstOrDefault(s => s.Id == n.ParentId) : null) ?? list.FirstOrDefault(s => s.SeasonNumber > 0) ?? list.FirstOrDefault();

    void Seasons()
    {
        var list = detail!.Children!;
        seasons.Children.Clear();
        UIElement? extra = null;
        if (detail.CanDownload == true && episodes is { Count: > 0 } eps)
        {
            var missing = eps.Where(e => State.Downloads.Item(e.Id) == null).ToList();
            var b = Kit.Round(missing.Count == 0 ? Glyph.Check : Glyph.Download, missing.Count == 0 ? "Season downloaded" : "Download season", () =>
            {
                foreach (var e in missing) State.Downloads.Add(e, Item, null, State.Server?.Name ?? "");
                State.Say($"Downloading {Say.Count(missing.Count, "episode")}");
                Seasons();
            }, 34);
            b.IsEnabled = missing.Count > 0;
            extra = b;
        }
        seasons.Children.Add(Padded(Episodes.Bar(list, seasonId, episodes?.Count, s => { seasonId = s; episodes = null; upcoming = []; Seasons(); LoadSeason(); }, extra)));
        seasons.Children.Add(Episodes.Strip(episodes, upcoming, detail.NextEpisode?.Id, "Next up", Play));
    }

    async void LoadSeason()
    {
        if (seasonId is not { } s || State.Api is not { } api) return;
        var mine = ++seasonAsk;
        try
        {
            var d = await api.Item(s);
            if (mine != seasonAsk) return;
            episodes = d.Children ?? [];
            upcoming = d.Upcoming ?? [];
            Seasons();
        }
        catch (Exception e) { if (mine == seasonAsk && episodes == null) { episodes = []; Seasons(); State.Say(e.Message); } }
    }

    // Cast and more like this

    void More()
    {
        if (extras is not { } x || detail == null || Item.Kind is not ("movie" or "show")) return;
        var row = rest.Children;
        if (x.Cast.Count > 0) row.Add(Cards.Shelf("Cast", x.Cast, Face));
        if (x.Franchise is { Titles.Count: > 0 } f) row.Add(Cards.Shelf(f.Name, f.Titles.DistinctBy(t => t.Key), t => Cards.Title(t), $"{f.Titles.Count} films"));
        var shown = (x.Franchise?.Titles ?? []).Select(t => t.Key).ToHashSet();
        var like = x.MoreLikeThis.DistinctBy(t => t.Key).Where(t => !shown.Contains(t.Key)).ToList();
        if (like.Count > 0) row.Add(Cards.Shelf("More like this", like, t => Cards.Title(t)));
        if (x.Studios is { Count: > 0 }) row.Add(Cards.Shelf("Production", x.Studios, s => People.StudioTile(s)));
        if (!x.Omdb && State.IsAdmin) row.Add(Padded(Ui.Secondary("Add an OMDb key in the server’s web console to show Rotten Tomatoes and IMDb ratings.", 12.5)));
    }

    /// A round photo over the name and part, which comes forward under the pointer.
    static UIElement Face(CastMember c)
    {
        var inside = new Grid();
        if (c.ProfilePath != null) inside.Children.Add(Cards.Picture(c.ProfilePath, "w185", 200));
        else
        {
            var t = Ui.Title(People.Initials(c.Name), 24);
            t.Foreground = Theme.SecondaryText;
            t.HorizontalAlignment = HorizontalAlignment.Center;
            t.VerticalAlignment = VerticalAlignment.Center;
            inside.Children.Add(t);
        }
        var name = Ui.Text(c.Name, 14, FontWeights.Medium);
        var words = Ui.Column(1, name);
        if (!string.IsNullOrEmpty(c.Character)) words.Children.Add(Ui.Secondary(c.Character, 12));
        foreach (var t in words.Children) ((FrameworkElement)t).HorizontalAlignment = HorizontalAlignment.Center;
        var circle = Cards.Lifted(inside, 92, 92, 46, on => name.Foreground = new SolidColorBrush(on && c.Id != null ? Tokens.EmberText : Tokens.Text));
        circle.HorizontalAlignment = HorizontalAlignment.Center;
        var body = Ui.Column(8, circle, words);
        body.Width = 112;
        if (c.Id is not { } person) return body;
        var b = Kit.Named(Kit.Button(body, () => App.Shell?.Push(new PersonPage(person, c.Name)), Look.Plain), string.IsNullOrEmpty(c.Character) ? c.Name : $"{c.Name}, {c.Character}");
        b.VerticalAlignment = VerticalAlignment.Top;
        return b;
    }

    // Files

    static StackPanel Files(List<MediaFileView> files)
    {
        var head = Ui.Row(9, Ui.Title("Media", 18));
        if (files[0].Info?.Chapters?.Count is > 0 and var n)
        {
            var c = Ui.Secondary(Say.Count(n, "chapter"), 13);
            c.VerticalAlignment = VerticalAlignment.Bottom;
            head.Children.Add(c);
        }
        var p = Ui.Column(12, head);
        foreach (var f in files)
        {
            var name = Ui.Text(f.FileName, 13);
            name.FontFamily = new FontFamily("Cascadia Mono, Consolas");
            name.IsTextSelectionEnabled = true;
            var facts = new Flow { Gap = 14, RowGap = 4 };
            void Fact(string glyph, string text)
            {
                var r = Ui.Row(6, Ui.Icon(glyph, 12, Theme.SecondaryText), Ui.Secondary(text, 12));
                foreach (var c in r.Children) ((FrameworkElement)c).VerticalAlignment = VerticalAlignment.Center;
                facts.Children.Add(r);
            }
            if (f.Info?.Video?.FirstOrDefault() is { } v)
                Fact(Glyph.Movie, $"{v.Codec.ToUpperInvariant()} {v.Width}×{v.Height}{(v.Hdr is { Length: > 0 } h ? " " + h : "")}{(v.DvProfile is { } dv ? $" P{dv}" : "")}");
            if ((f.Info?.Audio?.FirstOrDefault(a => a.Default) ?? f.Info?.Audio?.FirstOrDefault()) is { } audio) Fact(Glyph.Volume, audio.CodecLabel);
            if (f.Size > 0) Fact(Glyph.Server, Format.Size(f.Size));
            if (f.StreamId != null && State.IsAdmin) Fact(Glyph.Cloud, f.Release is { Length: > 0 } rel ? $"Stream · {rel}" : "Stream");
            p.Children.Add(Ui.Column(4, name, facts));
        }
        return Padded(p);
    }
}

/// The parts of a season, shared by a title's page and the player.
static class Episodes
{
    /// Which season is showing: its name opens the list, with how many
    /// episodes it has and the ones either side.
    public static Grid Bar(List<Item> seasons, string? now, int? count, Action<string> pick, UIElement? extra = null, bool above = false)
    {
        var i = Math.Max(0, seasons.FindIndex(s => s.Id == now));
        var name = Ui.Title(seasons.Count > 0 ? seasons[i].DisplayTitle : "Episodes", 20);
        var left = Ui.Row(12);
        if (seasons.Count > 1)
        {
            var down = Ui.Icon(Glyph.Down, 12, Theme.SecondaryText);
            down.Margin = new Thickness(0, 5, 0, 0);
            Button b = null!;
            b = Kit.Named(Kit.Button(Ui.Row(7, name, down), () => Menu.Toggle(b, () => seasons.Select(s =>
                (UIElement)Menu.Row(s.DisplayTitle, () => { if (s.Id != now) pick(s.Id); }, selected: s.Id == now, trailing: s.ChildCount?.ToString())), above), Look.Plain), $"Season, {name.Text}");
            left.Children.Add(b);
        }
        else left.Children.Add(name);
        if (count is { } n)
        {
            var c = Ui.Secondary(Say.Count(n, "episode"), 13);
            c.VerticalAlignment = VerticalAlignment.Center;
            c.Margin = new Thickness(0, 4, 0, 0);
            left.Children.Add(c);
        }
        var right = Ui.Row(12);
        if (seasons.Count > 1)
        {
            var back = Kit.Round(Glyph.Left, "Previous season", () => pick(seasons[i - 1].Id), 34);
            var next = Kit.Round(Glyph.Right, "Next season", () => pick(seasons[i + 1].Id), 34);
            back.IsEnabled = i > 0;
            next.IsEnabled = i < seasons.Count - 1;
            right.Children.Add(back);
            right.Children.Add(next);
        }
        if (extra != null) right.Children.Add(extra);
        return Kit.Columns(12, (left, true), (right, false));
    }

    /// A season's episodes in a row, opened at the one that's next or playing.
    /// compact leaves out descriptions, for the player.
    public static Grid Strip(List<Item>? episodes, List<UpcomingEpisode> upcoming, string? current, string label, Action<Item> play, double width = 250, bool compact = false, double inset = Page.Gutter)
    {
        IEnumerable<Func<UIElement>> cards = episodes == null
            ? Enumerable.Range(0, 6).Select(_ => (Func<UIElement>)(() => new Border { Width = width, Height = width * 9 / 16, CornerRadius = new CornerRadius(10), Background = Kit.Cream(0.06), VerticalAlignment = VerticalAlignment.Top }))
            : episodes.Select(e => (Func<UIElement>)(() => Card(e, e.Id == current ? label : null, width, compact, play))).Concat(upcoming.Select(u => (Func<UIElement>)(() => Coming(u, width))));
        var s = Cards.Strip(cards, inset: inset, at: Math.Max(0, episodes?.FindIndex(e => e.Id == current) ?? 0));
        // One height whatever it holds, so the page under it stays put.
        s.MinHeight = width * 9 / 16 + (compact ? 48 : 92) + 26;
        return s;
    }

    static Button Card(Item e, string? tag, double width, bool compact, Action<Item> play)
    {
        var tall = width * 9 / 16;
        var picture = Cards.Picture(e.StillPath ?? e.BackdropPath, "w500", 500);
        var hold = new Grid { Children = { picture }, Opacity = e.IsWatched && tag == null ? 0.6 : 1 };
        var disc = new Border
        {
            Width = 46, Height = 46, CornerRadius = new CornerRadius(23), Background = Kit.Cream(1), Child = Ui.Icon(Glyph.Play, 17, new SolidColorBrush(Tokens.Ink)),
            HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center, CenterPoint = new Vector3(23, 23, 0), Opacity = 0, Scale = new Vector3(0.8f, 0.8f, 1),
        };
        if (Kit.Moves) disc.ScaleTransition = new Vector3Transition { Duration = TimeSpan.FromMilliseconds(180) };
        Kit.Fades(disc, 180);
        var edge = new Border { CornerRadius = new CornerRadius(10), IsHitTestVisible = false };
        void Edge(bool h)
        {
            edge.BorderBrush = tag != null ? new SolidColorBrush(Tokens.Ember) : Kit.White(h ? 0.4 : 0.08);
            edge.BorderThickness = new Thickness(tag != null ? 2 : 1);
        }
        Edge(false);
        var g = new Grid { Children = { hold, disc } };
        if (tag != null) g.Children.Add(Cards.Tag(tag));
        if (e.IsWatched) g.Children.Add(Cards.Tick());
        if (e.Progress is { Position: > 0 } p) g.Children.Add(Cards.Strip(p.Fraction));
        g.Children.Add(edge);
        var art = new Border { Width = width, Height = tall, CornerRadius = new CornerRadius(10), Background = new SolidColorBrush(Tokens.Raised), Child = g };
        var line = Ui.Row(6);
        var length = e.InProgress && Format.Left(e.Progress) is { } left ? left : e.RuntimeMin is > 0 and var m ? $"{m} min" : "";
        if (length.Length > 0) line.Children.Add(Ui.Secondary(length, 12));
        if (App.State.Downloads.Item(e.Id) is { } saved)
        {
            var done = saved.Status == DownloadStatus.Done;
            var icon = Ui.Icon(Glyph.Download, 11, done ? new SolidColorBrush(Tokens.EmberText) : Theme.SecondaryText);
            icon.VerticalAlignment = VerticalAlignment.Center;
            Overlay.Tip(icon, done ? "Downloaded to this PC" : "Downloading");
            line.Children.Add(icon);
        }
        var name = $"{e.EpisodeNumber}. {e.Title}";
        var words = Ui.Column(1, Ui.Text(name, 13.5, FontWeights.Medium), line);
        words.Margin = new Thickness(0, 8, 0, 0);
        if (!compact && !string.IsNullOrEmpty(e.Overview))
        {
            var o = Ui.Secondary(e.Overview, 12, 2);
            o.Margin = new Thickness(0, 5, 0, 0);
            words.Children.Add(o);
        }
        var body = new StackPanel { Width = width, Background = Kit.Clear, Children = { art, words } };
        var b = Kit.Named(Kit.Button(body, () => play(e), Look.Plain), tag == null ? $"Play {name}" : $"{tag}: {name}");
        b.VerticalAlignment = VerticalAlignment.Top;
        b.OnHover(h =>
        {
            Edge(h);
            disc.Opacity = h ? 1 : 0;
            disc.Scale = h ? Vector3.One : new Vector3(0.8f, 0.8f, 1);
        });
        if (!compact) Menu.OnRightClick(b, () => Menus.For(e));
        return b;
    }

    /// An episode that hasn't aired.
    static UIElement Coming(UpcomingEpisode u, double width)
    {
        var g = new Grid { Children = { Cards.Picture(u.StillPath, "w500", 500), Cards.Tag(Format.ComingDay(u.AirDate) ?? "Coming soon", quiet: true) } };
        var art = new Border { Width = width, Height = width * 9 / 16, CornerRadius = new CornerRadius(10), Background = new SolidColorBrush(Tokens.Raised), Child = g };
        var words = Ui.Column(1, Ui.Text($"{u.EpisodeNumber}. {(u.Title.Length == 0 ? $"Episode {u.EpisodeNumber}" : u.Title)}", 13.5, FontWeights.Medium), Ui.Text("Coming soon", 12, color: new SolidColorBrush(Tokens.EmberText)));
        words.Margin = new Thickness(0, 8, 0, 0);
        return new StackPanel { Width = width, Opacity = 0.65, Children = { art, words } };
    }
}

/// Saving a movie or episode to this PC, on its page.
sealed class DownloadButton : Grid
{
    static DownloadManager Downloads => App.State.Downloads;
    readonly Item item;
    readonly Item? show;
    readonly Func<string?> file;
    (DownloadStatus?, int) drawn = (null, -1);

    public DownloadButton(Item item, Item? show, Func<string?> file)
    {
        (this.item, this.show, this.file) = (item, show, file);
        Draw();
        Loaded += (_, _) => { Downloads.Changed += Draw; Draw(); };
        Unloaded += (_, _) => Downloads.Changed -= Draw;
    }

    void Draw()
    {
        var x = Downloads.Item(item.Id);
        var now = (x?.Status, x == null ? 0 : (int)(x.Fraction * 100));
        if (now == drawn) return;
        drawn = now;
        Children.Clear();
        if (x == null || x.Status is DownloadStatus.Paused or DownloadStatus.Failed)
        {
            var tip = x?.Status == DownloadStatus.Failed ? "Try the download again" : x != null ? "Resume download" : "Download";
            Children.Add(Kit.Round(Glyph.Download, tip, () => { if (x != null) Downloads.Resume(x.Id); else Do.Download(item, show, file()); }));
        }
        else if (x.Status == DownloadStatus.Done)
        {
            Button b = null!;
            b = Kit.Round(Glyph.Download, "Downloaded", () => Menu.Toggle(b, () =>
            [
                Menu.Row("Play the downloaded copy", () => Do.Play(new PlayTarget(x.Id, x.DisplayTitle, x.Subtitle)), glyph: Glyph.Play),
                Menu.Row("Show in File Explorer", () => DownloadsPage.Reveal(x), glyph: Glyph.Folder),
                Menu.Divider(),
                Menu.Row("Remove download", () => Downloads.Remove(x.Id), glyph: Glyph.Delete),
            ], minWidth: 220), on: true);
            Children.Add(b);
        }
        else
        {
            Children.Add(Kit.Round(Glyph.Pause, x.Status == DownloadStatus.Downloading ? $"{(int)(x.Fraction * 100)}% downloaded. Click to pause" : x.Message ?? "Preparing…", () => Downloads.Pause(x.Id)));
            Children.Add(new ProgressRing
            {
                IsIndeterminate = x.Status != DownloadStatus.Downloading, Minimum = 0, Maximum = 1, Value = Math.Max(0.02, x.Fraction), Width = 44, Height = 44, IsHitTestVisible = false,
                Foreground = new SolidColorBrush(Tokens.Ember),
            });
        }
    }
}

/// Plays a trailer over the page.
static class Trailers
{
    public static void Show(Trailer t, string title)
    {
        var web = new WebView2 { DefaultBackgroundColor = Windows.UI.Color.FromArgb(255, 0, 0, 0) };
        Action close = null!;
        var names = Ui.Column(2, Ui.Title(title, 18));
        if (t.Name.Length > 0) names.Children.Add(Ui.Secondary(t.Name, 12.5));
        var head = Kit.Columns(12, (names, true), (Kit.Soft("Open on YouTube", () => { Ui.Open(t.Url); close(); }, Glyph.OpenOut), false), (Kit.Button(Kit.Label(null, "Done"), () => close(), Look.PrimarySoft), false));
        head.Margin = new Thickness(20, 14, 20, 14);
        var room = App.Shell?.Bounds ?? new Windows.Foundation.Rect(0, 0, 1200, 800);
        var wide = Math.Min(960, Math.Min(room.Width - 80, (room.Height - 160) * 16 / 9));
        close = Overlay.Sheet(new StackPanel { Children = { head, new Border { Width = wide, Height = wide * 9 / 16, Background = Kit.Black(1), Child = web } } }, wide, closed: () =>
        {
            // Stops the sound at once.
            try { web.Close(); } catch { }
        }, card: false);
        App.OnUi(async () =>
        {
            try
            {
                // YouTube refuses pages that don't say where they are, so the
                // player sits in a small page with an address of its own.
                var folder = System.IO.Path.Combine(Store.Folder, "trailer");
                Directory.CreateDirectory(folder);
                var key = new string(t.YoutubeKey.Where(c => char.IsAsciiLetterOrDigit(c) || c is '-' or '_').ToArray());
                const string host = "trailers.wrentv.example";
                File.WriteAllText(System.IO.Path.Combine(folder, "index.html"), $$"""
                    <!doctype html><html><head><meta charset="utf-8"><meta name="referrer" content="strict-origin-when-cross-origin">
                    <style>html,body{margin:0;height:100%;background:#000;overflow:hidden}iframe{position:fixed;inset:0;width:100%;height:100%;border:0}</style>
                    </head><body><iframe src="https://www.youtube.com/embed/{{key}}?autoplay=1&playsinline=1&rel=0&modestbranding=1&origin=https://{{host}}" referrerpolicy="strict-origin-when-cross-origin"
                    allow="autoplay; encrypted-media; picture-in-picture; fullscreen" allowfullscreen></iframe></body></html>
                    """);
                Environment.SetEnvironmentVariable("WEBVIEW2_USER_DATA_FOLDER", System.IO.Path.Combine(Store.Folder, "web"));
                Environment.SetEnvironmentVariable("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--autoplay-policy=no-user-gesture-required");
                await web.EnsureCoreWebView2Async();
                web.CoreWebView2.SetVirtualHostNameToFolderMapping(host, folder, Microsoft.Web.WebView2.Core.CoreWebView2HostResourceAccessKind.Allow);
                web.CoreWebView2.NewWindowRequested += (_, a) => { a.Handled = true; if (Uri.TryCreate(a.Uri, UriKind.Absolute, out var u)) Ui.Open(u); };
                web.CoreWebView2.Navigate($"https://{host}/index.html");
            }
            catch (Exception e)
            {
                Log.Write("trailer: " + e.Message);
                Ui.Open(t.Url);
                close();
            }
        });
    }
}
