using System.Text.RegularExpressions;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Windows.Media.Core;
using Windows.Media.Playback;
using WrenTV.Core;

namespace WrenTV.UI;

/// Live TV as an overview or a guide. The picked card or programme fills the
/// top with its details and a muted picture of its channel. The overview has
/// shelves of live and upcoming games with the teams' logos, followed shows,
/// favorite and recent channels, and what's on by kind; the guide has filters
/// (favorites, recent, kinds of channel, the provider's groups) and a grid of
/// what's on per channel with a now line. A search looks across channels and
/// shows. Clicking picks; clicking what's on again watches it.
sealed class LiveTvPage : Page
{
    static readonly (string Key, string Name)[] Genres =
        [("sports", "Sports"), ("news", "News"), ("movies", "Movies"), ("kids", "Kids"), ("music", "Music"), ("entertainment", "Entertainment")];

    const double ChannelColumn = 268, RowHeight = 64;
    static readonly TimeSpan Span = TimeSpan.FromHours(2), Half = TimeSpan.FromMinutes(30);

    /// "all", "favorites", "recent", "genre:<kind>" or "group:<name>".
    static string filter = Store.GetString("liveFilter") ?? "all";
    /// "overview" or "guide".
    static string view = Store.GetString("liveView") ?? "overview";
    /// With more than one provider, the one the guide shows; "" for all of them.
    static string provider = Store.GetString("liveProvider") ?? "";

    List<LiveChannel> channels = [];
    Dictionary<string, LiveChannel> byId = [];
    List<LiveProvider> providers = [];
    Dictionary<string, List<LiveProgram>> guide = [];
    DateTimeOffset guideUntil;
    HashSet<string> favorites = [];
    List<string> recents = [];
    /// Followed shows, by ShowKey.
    HashSet<string> shows = [];
    List<LiveShelf>? shelves;
    string? overviewError;
    string query = "";

    LiveTile? pickTile;
    (string Channel, long? Start)? pick;
    /// The left edge of the grid; paged half an hour at a time.
    DateTimeOffset windowStart = HalfHour(DateTimeOffset.Now);
    DateTimeOffset now = DateTimeOffset.Now;
    int ticks, searching;

    readonly LivePreview preview;
    /// The preview, in here once there's a player for it.
    readonly Grid surface = new() { Opacity = 0, IsHitTestVisible = false };
    readonly DispatcherTimer clock = new() { Interval = TimeSpan.FromSeconds(30) };

    // The top: a picture on the right, what it is on the left.
    readonly Grid stage = new();
    readonly Grid picture = new() { HorizontalAlignment = HorizontalAlignment.Right }, art = new();
    readonly StackPanel words = new() { Spacing = 8, MaxWidth = 560, HorizontalAlignment = HorizontalAlignment.Left, VerticalAlignment = VerticalAlignment.Bottom, Margin = new Thickness(Gutter, 0, Gutter, 16) };
    string staged = "";
    readonly Grid root = new();
    readonly StackPanel overview = new() { Spacing = 34, Margin = new Thickness(0, 0, 0, 40) };
    Border chipsHost = new(), gridHost = new();
    readonly Grid ruler = new() { Height = 30 };
    /// The guide's lines on show, and how each redraws.
    readonly Dictionary<Grid, LiveChannel> lines = [];
    readonly Dictionary<Grid, Action> marks = [];
    /// What changes on the overview as time passes and cards are picked.
    readonly List<Action> cards = [];
    string shelved = "";

    public override bool ReloadsOnRefresh => false;
    protected override double ClearFor => 200;

    public LiveTvPage()
    {
        preview = new LivePreview(State.Api!);
        if (preview.Player is { } player)
        {
            var screen = new MediaPlayerElement { Stretch = Stretch.UniformToFill, AreTransportControlsEnabled = false };
            screen.SetMediaPlayer(player);
            surface.Children.Add(screen);
        }
        Kit.Fades(surface, 400);
        preview.Started += () => App.OnUi(() => surface.Opacity = 1);
        // Where the words aren't, fading into the page.
        picture.Children.Add(art);
        picture.Children.Add(surface);
        picture.Children.Add(new Border { Background = Kit.Gradient(Tokens.Background, true, (0, 1), (0.22, 0.5), (0.5, 0)), IsHitTestVisible = false });
        picture.Children.Add(new Border { Background = Kit.Gradient(Tokens.Background, false, (0.5, 0), (1, 1)), IsHitTestVisible = false });
        picture.Background = Kit.Clear;
        Kit.Hand(picture);
        picture.Tapped += (_, _) => { if (OnStage is { } c) Play(c); };
        stage.Children.Add(picture);
        stage.Children.Add(words);
        SizeChanged += (_, _) => Fit();

        clock.Tick += async (_, _) =>
        {
            if (App.Shell?.Watching == true) return;
            // The now line moves, and the guide stays fresh.
            ticks++;
            now = DateTimeOffset.Now;
            if (windowStart + Span < now) windowStart = HalfHour(now);
            try { if (ticks % 10 == 0) await Fetch(); } catch { }
            if (Overview && ticks % 4 == 0) await LoadOverview();
            Again();
        };
        Loaded += (_, _) =>
        {
            clock.Start();
            State.Refreshed += Back;
            UpdatePreview();
        };
        Unloaded += (_, _) =>
        {
            clock.Stop();
            State.Refreshed -= Back;
            preview.Stop();
            surface.Opacity = 0;
        };
    }

    /// Something was watched, or changed elsewhere.
    async void Back()
    {
        if (channels.Count == 0 || State.Api == null) return;
        try { await Fetch(); } catch { }
        if (Overview) await LoadOverview();
        now = DateTimeOffset.Now;
        Again();
        UpdatePreview();
    }

    protected override async Task<UIElement> Build()
    {
        await Fetch();
        if (channels.Count == 0)
            return Empty(Glyph.Live, "No channels", State.IsAdmin ? "Add a channel list in the server’s web console." : "The server owner hasn’t added any channels yet.");
        now = DateTimeOffset.Now;
        pick ??= (recents.Select(Find).FirstOrDefault(c => c != null) ?? Shown().FirstOrDefault() ?? channels[0]) is { } first ? (first.Id, null) : null;
        Lay();
        if (Overview) App.OnUi(LoadOverview);
        return root;
    }

    // Data

    async Task Fetch()
    {
        var api = State.Api!;
        var lineup = api.LiveLineup();
        var schedule = api.LiveGuide(12);
        var l = await lineup;
        channels = l.Channels;
        byId = channels.GroupBy(c => c.Id).ToDictionary(g => g.Key, g => g.First());
        providers = l.Providers ?? [];
        favorites = [.. l.Favorites ?? []];
        recents = l.Recents ?? [];
        shows = [.. (l.Shows ?? []).Select(ShowKey)];
        try
        {
            guide = (await schedule).GroupBy(c => c.Id).ToDictionary(g => g.Key, g => g.First().Programs);
            guideUntil = DateTimeOffset.Now.AddHours(12);
        }
        catch { }
    }

    /// The next few hours, when the grid pages past what's loaded.
    async Task LoadMore()
    {
        var from = guideUntil;
        List<LiveGuideChannel> more;
        try { more = await State.Api!.LiveGuide(6, from.ToUnixTimeSeconds()); } catch { return; }
        if (from != guideUntil) return;
        foreach (var c in more)
        {
            var had = guide.GetValueOrDefault(c.Id) ?? [];
            var starts = had.Select(p => p.Start).ToHashSet();
            guide[c.Id] = [.. had.Concat(c.Programs.Where(p => !starts.Contains(p.Start))).OrderBy(p => p.Start)];
        }
        guideUntil = from.AddHours(6);
        Redraw();
    }

    async Task LoadOverview()
    {
        try
        {
            shelves = await State.Api!.LiveOverview();
            overviewError = null;
            // A refresh keeps the picked card when it's still there.
            if (pickTile is { } t) pickTile = shelves.SelectMany(s => s.Tiles).FirstOrDefault(x => x.Id == t.Id);
        }
        catch (Exception e)
        {
            if (shelves == null) overviewError = (e as WrenTVException)?.Status == 404 ? "Your Wren TV server needs an update for the Live TV overview." : e.Message;
        }
        if (!Overview) return;
        DrawShelves();
        Stage();
        UpdatePreview();
    }

    static DateTimeOffset HalfHour(DateTimeOffset d) => DateTimeOffset.FromUnixTimeSeconds(d.ToUnixTimeSeconds() / 1800 * 1800).ToLocalTime();

    LiveChannel? Find(string id) => byId.GetValueOrDefault(id);

    static bool Overview => view == "overview";

    LiveProvider? ChosenProvider => providers.Count > 1 ? providers.FirstOrDefault(p => p.Id == provider) : null;

    /// The chosen provider's channels, or every channel.
    IEnumerable<LiveChannel> Mine() => ChosenProvider is { } p ? channels.Where(c => c.Source == p.Id) : channels;

    List<LiveProgram> Programs(LiveChannel c) =>
        guide.TryGetValue(c.Id, out var p) ? p : new[] { c.Now, c.Next }.OfType<LiveProgram>().ToList();

    LiveProgram? OnNow(LiveChannel c) => Programs(c).FirstOrDefault(p => p.AiringAt(now));

    List<LiveChannel> Shown()
    {
        // A search looks across every channel, whatever filter is picked.
        if (query.Length > 0)
        {
            bool Has(string? s) => s?.Contains(query, StringComparison.CurrentCultureIgnoreCase) == true;
            return channels.Where(c => Has(c.Name) || c.Number == query || Has(c.Group) || Programs(c).Any(p => p.EndDate > now && Has(p.Title))).ToList();
        }
        return (filter switch
        {
            "favorites" => Mine().Where(c => favorites.Contains(c.Id)),
            "recent" => recents.Select(Find).OfType<LiveChannel>().Where(c => ChosenProvider == null || c.Source == ChosenProvider.Id),
            _ when filter.StartsWith("genre:") => Mine().Where(c => c.Genre == filter[6..]),
            _ when filter.StartsWith("group:") => Mine().Where(c => c.Group == filter[6..]),
            _ => Mine(),
        }).ToList();
    }

    // The page

    /// Lays the page out for its view.
    void Lay()
    {
        lines.Clear();
        marks.Clear();
        staged = "";
        (stage.Parent as Panel)?.Children.Remove(stage);
        (overview.Parent as Panel)?.Children.Remove(overview);
        (ruler.Parent as Panel)?.Children.Remove(ruler);
        root.Children.Clear();
        root.RowDefinitions.Clear();
        var tabs = Kit.Segments([("overview", "Overview"), ("guide", "Guide")], view, v =>
        {
            if (v == view) return;
            view = v;
            Store.Set("liveView", v);
            query = "";
            Lay();
            if (Overview) App.OnUi(LoadOverview);
        });
        tabs.Margin = new Thickness(Gutter, 6, Gutter, Overview ? 24 : 4);
        if (Overview)
        {
            var s = Scroller(new StackPanel { Children = { stage, tabs, overview } });
            WatchPart(s);
            root.Children.Add(s);
            DrawShelves();
        }
        else
        {
            chipsHost = new Border { Margin = new Thickness(Gutter, 10, Gutter, 10) };
            gridHost = new Border();
            foreach (var e in new FrameworkElement[] { stage, tabs, Header(), ruler, gridHost })
            {
                SetRow(e, root.RowDefinitions.Count);
                root.RowDefinitions.Add(new RowDefinition { Height = e == gridHost ? new GridLength(1, GridUnitType.Star) : GridLength.Auto });
                root.Children.Add(e);
            }
            DrawChips();
            DrawGrid();
        }
        Fit();
        Stage();
        UpdatePreview();
    }

    void Fit()
    {
        var h = Overview ? Math.Clamp(ActualHeight * 0.56, 380, 480) : Math.Clamp(ActualHeight * 0.42, 300, 360);
        stage.Height = picture.Height = h;
        picture.Width = Math.Min(Math.Max(ActualWidth * 0.62, h * 16 / 9), Math.Max(ActualWidth, 1));
        stage.Clip = new RectangleGeometry { Rect = new(0, 0, Math.Max(ActualWidth, 1), h) };
        if (!Overview && Math.Abs(GridWidth - drawnWidth) > 1) Redraw();
    }

    /// Everything that depends on the time, or on what's starred and followed.
    void Again()
    {
        staged = "";
        Stage();
        if (Overview) foreach (var f in cards) f(); else Redraw();
    }

    // The top

    /// The overview's picked card, or its first.
    LiveTile? HeroTile => pickTile ?? shelves?.SelectMany(s => s.Tiles).FirstOrDefault(t => Find(t.ChannelId) != null);

    LiveChannel? OnStage => Overview ? HeroTile is { } t ? Find(t.ChannelId) : null : pick is { } p ? Find(p.Channel) : null;

    /// The channel playing muted at the top: a card coming up has no picture yet.
    void UpdatePreview()
    {
        var c = OnStage;
        if (Overview && HeroTile?.Program?.StartDate > now) c = null;
        if (App.Shell?.Watching == true || !IsLoaded) c = null;
        if (c?.Id == preview.ChannelId) return;
        surface.Opacity = 0;
        if (c == null) preview.Stop(); else preview.Show(c);
    }

    void Stage()
    {
        var tile = Overview ? HeroTile : null;
        if (OnStage is not { } c)
        {
            words.Children.Clear();
            art.Children.Clear();
            staged = "";
            picture.IsHitTestVisible = false;
            return;
        }
        var p = tile != null ? tile.Program : pick?.Start is { } s ? Programs(c).FirstOrDefault(x => x.Start == s) ?? OnNow(c) : OnNow(c);
        var key = $"{view}|{tile?.Id}|{c.Id}|{p?.Start}";
        if (key == staged) return;
        var same = art.Tag as string == key;
        staged = key;
        picture.IsHitTestVisible = true;
        if (!same)
        {
            art.Tag = key;
            art.Children.Clear();
            art.Children.Add(tile != null ? LiveArt.Tile(tile, c, true) : LiveArt.Program(p, c, 1280));
        }
        var upcoming = p?.StartDate > now;
        words.Children.Clear();
        var name = Ui.Text(string.Join(" · ", new[] { c.Name, c.Number is { Length: > 0 } n ? $"Channel {n}" : null }.OfType<string>()), 13.5, FontWeights.Medium, Kit.Cream(0.8), maxLines: 1);
        name.VerticalAlignment = VerticalAlignment.Center;
        var top = Ui.Row(10, LiveArt.Logo(c, 48, 30), name);
        if (tile != null) foreach (var t in LiveArt.Tags(tile, now)) top.Children.Add(t);
        else
        {
            if (!upcoming) top.Children.Add(LiveArt.LiveTag());
            if (p?.IsNew == true) top.Children.Add(LiveArt.NewTag());
        }
        words.Children.Add(top);
        var title = Ui.Title(tile?.Matchup?.Title() ?? p?.Title ?? c.Name, tile != null ? 38 : 34);
        title.TextWrapping = TextWrapping.WrapWholeWords;
        title.MaxLines = 2;
        words.Children.Add(title);
        if (p != null)
        {
            var parts = new List<string?> { LiveArt.Timing(p, now), p.Episode };
            if (tile == null) parts.AddRange((p.Categories ?? []).Take(2).Select(x => x.Length > 0 ? char.ToUpper(x[0]) + x[1..] : x));
            words.Children.Add(Ui.Text(string.Join(" · ", parts.Where(x => !string.IsNullOrEmpty(x))), 14, color: Kit.Cream(0.75), maxLines: 1));
            if (p.AiringAt(now)) words.Children.Add(Through(p));
            if (!string.IsNullOrEmpty(p.Description)) words.Children.Add(Ui.Text(p.Description, 14, color: Kit.Cream(0.85), maxLines: 2, wrap: true));
        }
        var fav = favorites.Contains(c.Id);
        var actions = Ui.Row(10, Kit.Primary(upcoming && tile != null ? $"Watch {c.Name} now" : "Watch live", () => Play(c), Glyph.Play),
            Kit.Round(fav ? Glyph.StarOn : Glyph.Star, fav ? "Remove from favorites" : "Add to favorites", () => Favorite(c), on: fav));
        if (p != null && tile?.Matchup == null)
        {
            var on = Follows(p.Title);
            actions.Children.Add(Kit.Round(Glyph.Bell, on ? "Stop following" : "Follow this show", () => Follow(p.Title), on: on));
        }
        actions.Margin = new Thickness(0, 8, 0, 0);
        words.Children.Add(actions);
    }

    FrameworkElement Through(LiveProgram p) => new Border
    {
        Width = 320, Height = 4, CornerRadius = new CornerRadius(2), Background = Kit.Cream(0.2), HorizontalAlignment = HorizontalAlignment.Left, Margin = new Thickness(0, 3, 0, 3),
        Child = new Border { Width = Math.Max(4, 320 * p.ProgressAt(now)), CornerRadius = new CornerRadius(2), Background = new SolidColorBrush(Tokens.Ember), HorizontalAlignment = HorizontalAlignment.Left },
    };

    // The guide's filters

    FrameworkElement Header()
    {
        var box = Kit.Field("Search channels and shows", query, 34);
        box.Width = 240;
        box.VerticalAlignment = VerticalAlignment.Center;
        box.TextChanged += async (_, _) =>
        {
            var gen = ++searching;
            await Task.Delay(200);
            if (gen != searching || box.Text.Trim() == query) return;
            query = box.Text.Trim();
            DrawChips();
            DrawGrid();
        };
        clear = () => box.Text = query = "";
        earlier = Kit.Round(Glyph.Left, "Earlier", () => Turn(-1), 34);
        today = Kit.Chip("Now", false, () => Turn(0));
        var later = Kit.Round(Glyph.Right, "Later", () => Turn(1), 34);
        var scroll = new ScrollViewer
        {
            Content = chipsHost, HorizontalScrollBarVisibility = ScrollBarVisibility.Hidden, HorizontalScrollMode = ScrollMode.Enabled,
            VerticalScrollBarVisibility = ScrollBarVisibility.Disabled, VerticalScrollMode = ScrollMode.Disabled,
        };
        chipsHost.Margin = new Thickness(0);
        // The filters run past the edge on a narrow window; the wheel moves them.
        scroll.PointerWheelChanged += (_, e) =>
        {
            scroll.ChangeView(scroll.HorizontalOffset - e.GetCurrentPoint(scroll).Properties.MouseWheelDelta, null, null);
            e.Handled = true;
        };
        var g = Kit.Columns(10, (scroll, true), (box, false), (earlier, false), (today, false), (later, false));
        g.Margin = new Thickness(Gutter, 10, Gutter, 10);
        return g;
    }

    Action clear = () => { };
    Button? earlier, today;

    void Set(string f)
    {
        filter = f;
        Store.Set("liveFilter", f);
        query = "";
        clear();
        DrawChips();
        DrawGrid();
    }

    void DrawChips()
    {
        var row = Ui.Row(8);
        if (providers.Count > 1)
            row.Children.Add(Kit.Pick(Glyph.Server, new[] { ("", "All providers") }.Concat(providers.Select(p => (p.Id, p.Name))), ChosenProvider?.Id ?? "", id =>
            {
                provider = id;
                Store.Set("liveProvider", id);
                // A group belongs to one provider's playlist.
                Set(filter.StartsWith("group:") ? "all" : filter);
            }));
        void Chip(string key, string name) => row.Children.Add(Kit.Chip(name, filter == key && query.Length == 0, () => Set(key)));
        Chip("all", "All channels");
        Chip("favorites", "Favorites");
        if (recents.Count > 0) Chip("recent", "Recent");
        var have = Mine().Select(c => c.Genre).OfType<string>().ToHashSet();
        foreach (var (k, n) in Genres) if (have.Contains(k)) Chip("genre:" + k, n);
        var groups = Mine().Select(c => c.Group).OfType<string>().Where(g => g.Length > 0).Distinct().ToList();
        if (groups.Count > 1)
            row.Children.Add(Kit.Pick(Glyph.Folder, new[] { ("", "Groups") }.Concat(groups.Select(g => ("group:" + g, g))), filter.StartsWith("group:") ? filter : "",
                k => Set(k.Length == 0 ? "all" : k), on: filter.StartsWith("group:") && query.Length == 0));
        chipsHost.Child = row;
    }

    /// Half an hour on or back; 0 is now.
    void Turn(int by)
    {
        now = DateTimeOffset.Now;
        var first = HalfHour(now);
        var to = by == 0 ? first : windowStart + Half * by;
        windowStart = to < first ? first : to;
        Redraw();
        if (windowStart + Span > guideUntil) App.OnUi(LoadMore);
    }

    // The guide's grid

    double GridWidth => Math.Max(200, ActualWidth - ChannelColumn - 14);
    double drawnWidth;
    double X(DateTimeOffset d) => (d - windowStart) / Span * drawnWidth;

    void DrawGrid()
    {
        lines.Clear();
        marks.Clear();
        drawnWidth = GridWidth;
        DrawRuler();
        var shown = Shown();
        ruler.Visibility = shown.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        if (shown.Count == 0)
        {
            var none = query.Length > 0 ? Empty(Glyph.Search, $"No results for “{query}”", "Try a channel’s name or number, or a show.")
                : filter == "favorites" ? Empty(Glyph.Star, "No favorites yet", "Star a channel in the guide to keep it here.") : Empty(Glyph.Tv, "No channels here", "Pick another filter.");
            none.Margin = new Thickness(40, 30, 40, 30);
            gridHost.Child = none;
            return;
        }
        gridHost.Child = Cards.Lines<LiveChannel>(shown, c => new Grid { Height = RowHeight + 1 }, (host, c) =>
        {
            marks.Remove(host);
            if (c == null) { lines.Remove(host); return; }
            lines[host] = c;
            Fill(host, c);
        });
    }

    /// The lines on show again: the time, the stars or the hours have changed.
    void Redraw()
    {
        if (Overview) return;
        drawnWidth = GridWidth;
        DrawRuler();
        foreach (var (host, c) in lines.ToList()) Fill(host, c);
    }

    void DrawRuler()
    {
        ruler.Children.Clear();
        var day = windowStart.LocalDateTime;
        var name = Ui.Text(day.Date == DateTime.Today ? "Today" : day.ToString("dddd, MMMM d"), 12, FontWeights.Bold, Theme.SecondaryText);
        name.Margin = new Thickness(Gutter, 0, 0, 0);
        name.VerticalAlignment = VerticalAlignment.Center;
        ruler.Children.Add(name);
        for (var i = 0; i < 4; i++)
        {
            var at = windowStart + Half * i;
            var t = Ui.Secondary(LiveArt.Clock(at), 12);
            t.HorizontalAlignment = HorizontalAlignment.Left;
            t.VerticalAlignment = VerticalAlignment.Center;
            t.Margin = new Thickness(ChannelColumn + X(at) + 8, 0, 0, 0);
            ruler.Children.Add(t);
        }
        var first = windowStart <= HalfHour(now);
        if (earlier != null) earlier.IsEnabled = !first;
        if (today != null) today.IsEnabled = !first;
    }

    void Fill(Grid host, LiveChannel c)
    {
        host.Children.Clear();
        var line = new Grid { Height = RowHeight + 1, BorderBrush = Kit.White(0.05), BorderThickness = new Thickness(0, 0, 0, 1), HorizontalAlignment = HorizontalAlignment.Stretch };
        line.Children.Add(ChannelCell(c));
        var hours = new Canvas { Width = drawnWidth, Height = RowHeight, Margin = new Thickness(ChannelColumn, 0, 0, 0), HorizontalAlignment = HorizontalAlignment.Left };
        hours.Clip = new RectangleGeometry { Rect = new(0, 0, drawnWidth, RowHeight) };
        var edges = new List<(Border Edge, LiveProgram? P, bool Airing)>();
        var end = windowStart + Span;
        var on = Programs(c).Where(p => p.EndDate > windowStart && p.StartDate < end).ToList();
        if (on.Count == 0) Block(null, 0, drawnWidth);
        foreach (var p in on)
        {
            var x = Math.Max(0, X(p.StartDate));
            Block(p, x, Math.Max(1, Math.Min(drawnWidth, X(p.EndDate)) - x));
        }
        void Block(LiveProgram? p, double x, double w)
        {
            var airing = p?.AiringAt(now) ?? true;
            var edge = new Border { CornerRadius = new CornerRadius(7), BorderBrush = new SolidColorBrush(Tokens.Ember), IsHitTestVisible = false };
            edges.Add((edge, p, airing));
            var b = ProgramBlock(c, p, airing, Math.Max(0, w - 4), edge);
            Canvas.SetLeft(b, x + 2);
            Canvas.SetTop(b, 5);
            hours.Children.Add(b);
        }
        line.Children.Add(hours);
        if (X(now) is >= 0 and var at && at <= drawnWidth)
            line.Children.Add(new Border { Width = 2, Background = new SolidColorBrush(Tokens.Ember), HorizontalAlignment = HorizontalAlignment.Left, Margin = new Thickness(ChannelColumn + at, 0, 0, 0), IsHitTestVisible = false });
        void Mark()
        {
            line.Background = pick?.Channel == c.Id ? Kit.White(0.04) : Kit.Clear;
            foreach (var (edge, p, airing) in edges) edge.BorderThickness = new Thickness(Picked(c, p, airing) ? 1.5 : 0);
        }
        Mark();
        marks[host] = Mark;
        Menu.OnRightClick(line, () => MenuFor(c, OnNow(c)?.Title, OnNow(c)?.Title, null));
        host.Children.Add(line);
    }

    bool Picked(LiveChannel c, LiveProgram? p, bool airing) => pick is { } k && k.Channel == c.Id && (p == null || k.Start == p.Start || k.Start == null && airing);

    FrameworkElement ChannelCell(LiveChannel c)
    {
        var fav = favorites.Contains(c.Id);
        var names = Ui.Column(2, Ui.Text(c.Name, 14, FontWeights.SemiBold, maxLines: 1));
        if (!string.IsNullOrEmpty(c.Number)) names.Children.Add(Ui.Secondary(c.Number, 12));
        names.VerticalAlignment = VerticalAlignment.Center;
        var inside = Kit.Columns(10, (LiveArt.Logo(c, 56, 36), false), (names, true));
        inside.Background = Kit.Clear;
        var watch = Kit.Named(Kit.Button(inside, () => Play(c), Look.Plain, $"Watch {c.Name}"), $"Watch {c.Name}");
        watch.HorizontalAlignment = HorizontalAlignment.Stretch;
        watch.VerticalAlignment = VerticalAlignment.Stretch;
        var star = Kit.Round(fav ? Glyph.StarOn : Glyph.Star, fav ? "Remove from favorites" : "Add to favorites", () => Favorite(c), 32, filled: false);
        star.Content = Ui.Icon(fav ? Glyph.StarOn : Glyph.Star, 14, fav ? new SolidColorBrush(Tokens.Star) : Kit.Cream(0.35));
        var g = Kit.Columns(4, (watch, true), (star, false));
        g.Width = ChannelColumn;
        g.Height = RowHeight;
        g.HorizontalAlignment = HorizontalAlignment.Left;
        g.Padding = new Thickness(Gutter, 0, 8, 0);
        return g;
    }

    Button ProgramBlock(LiveChannel c, LiveProgram? p, bool airing, double w, Border edge)
    {
        var g = new Grid { Width = w, Height = RowHeight - 10, CornerRadius = new CornerRadius(7), Background = Kit.White(airing ? 0.11 : 0.05) };
        if (p != null && airing) g.Children.Add(new Border { Width = w * p.ProgressAt(now), Background = Kit.White(0.06), HorizontalAlignment = HorizontalAlignment.Left });
        var line = Ui.Row(5);
        if (p?.IsLive == true) line.Children.Add(LiveArt.LiveTag(small: true));
        if (p?.IsNew == true) line.Children.Add(LiveArt.NewTag(small: true));
        line.Children.Add(Ui.Secondary(p == null ? "No guide" : airing ? $"{LiveArt.MinutesLeft(p, now)} min left" : string.IsNullOrEmpty(p.Episode) ? p.TimeRange : $"{p.Episode} · {p.TimeRange}", 12));
        var words = Ui.Column(2, Ui.Text(p?.Title ?? c.Name, 14, airing ? FontWeights.SemiBold : FontWeights.Normal, maxLines: 1), line);
        words.VerticalAlignment = VerticalAlignment.Center;
        words.Margin = new Thickness(10, 0, 6, 0);
        g.Children.Add(words);
        g.Children.Add(edge);
        var tip = !string.IsNullOrEmpty(p?.Description) ? p.Description : p?.Title ?? c.Name;
        if (tip.Length > 220) tip = tip[..220].TrimEnd() + "…";
        return Kit.Named(Kit.Button(g, () =>
        {
            if (Picked(c, p, airing) && airing) { Play(c); return; }
            pick = (c.Id, airing ? null : p?.Start);
            foreach (var f in marks.Values) f();
            Stage();
            UpdatePreview();
        }, Look.Plain, tip), $"{p?.Title ?? c.Name}, {c.Name}, {(p == null ? "" : airing ? "on now" : p.TimeRange)}");
    }

    // The overview

    void DrawShelves()
    {
        var key = shelves == null ? "?" + overviewError : string.Join("|", shelves.Select(s => s.Title + ":" + string.Join(",", s.Tiles.Select(t => t.Id))));
        if (key == shelved && overview.Children.Count > 0) { foreach (var f in cards) f(); return; }
        shelved = key;
        cards.Clear();
        overview.Children.Clear();
        if (shelves == null)
        {
            if (overviewError != null) { overview.Children.Add(Empty(Glyph.Warning, "No overview", overviewError)); return; }
            var wait = Kit.Spinner(40);
            wait.Margin = new Thickness(0, 60, 0, 60);
            wait.HorizontalAlignment = HorizontalAlignment.Center;
            overview.Children.Add(wait);
            return;
        }
        if (shelves.Count == 0) overview.Children.Add(Empty(Glyph.Tv, "Nothing to show yet", "Once the guide has loaded, games, your shows and what’s on gather here."));
        foreach (var s in shelves)
        {
            var tiles = s.Tiles.Select(t => (Tile: t, Channel: Find(t.ChannelId)!)).Where(t => t.Channel != null).ToList();
            // Channel up and down step through the shelf.
            var row = tiles.Select(t => t.Channel).DistinctBy(c => c.Id).ToList();
            if (tiles.Count > 0) overview.Children.Add(Cards.Shelf(s.Title, tiles, t => Card(t.Tile, t.Channel, row)));
        }
    }

    /// A card on a shelf: clicking picks it into the top, clicking it again
    /// watches it once it's on.
    Button Card(LiveTile t, LiveChannel c, List<LiveChannel> shelf)
    {
        const double w = 256, h = 144;
        var p = t.Program;
        bool Airing() => p?.AiringAt(now) == true;
        var over = new Grid();
        var edge = new Border { CornerRadius = new CornerRadius(10), BorderBrush = new SolidColorBrush(Tokens.Ember), IsHitTestVisible = false };
        var sub = Ui.Secondary("", 12);
        void Update()
        {
            over.Children.Clear();
            var tags = Ui.Row(5, LiveArt.Tags(t, now).ToArray());
            tags.Margin = new Thickness(8);
            tags.HorizontalAlignment = HorizontalAlignment.Left;
            tags.VerticalAlignment = VerticalAlignment.Top;
            over.Children.Add(tags);
            if (Airing()) over.Children.Add(Cards.Strip(p!.ProgressAt(now)));
            edge.BorderThickness = new Thickness(HeroTile?.Id == t.Id ? 2 : 0);
            sub.Text = Airing() ? $"{c.Name} · {LiveArt.MinutesLeft(p!, now)} min left" : p != null ? c.Name : c.Group ?? "";
        }
        Update();
        cards.Add(Update);
        var name = t.Matchup?.Title(true) ?? p?.Title ?? c.Name;
        var art = Cards.Lifted(new Grid { Children = { LiveArt.Tile(t, c, false), over, edge } }, w, h);
        var words = Ui.Column(1, Ui.Text(name, 14, FontWeights.SemiBold, maxLines: 1), sub);
        words.Margin = new Thickness(0, 8, 0, 0);
        var b = Kit.Button(new StackPanel { Width = w, Background = Kit.Clear, Children = { art, words } }, () =>
        {
            if (HeroTile?.Id == t.Id && Airing()) { Play(c, shelf); return; }
            pickTile = t;
            foreach (var f in cards) f();
            Stage();
            UpdatePreview();
        }, Look.Plain);
        b.VerticalAlignment = VerticalAlignment.Top;
        Menu.OnRightClick(b, () => MenuFor(c, c.Name, t.Matchup == null ? p?.Title : null, shelf, name, Airing()));
        return Kit.Named(b, $"{name}, {c.Name}");
    }

    // What can be done

    IEnumerable<UIElement> MenuFor(LiveChannel c, string? detail, string? show, List<LiveChannel>? shelf, string? title = null, bool airing = true)
    {
        yield return Menu.Title(title ?? c.Name, detail);
        yield return Menu.Row(airing ? "Watch" : $"Watch {c.Name} now", () => Play(c, shelf), glyph: Glyph.Play);
        var fav = favorites.Contains(c.Id);
        yield return Menu.Row(fav ? "Remove channel from favorites" : "Add channel to favorites", () => Favorite(c), glyph: fav ? Glyph.StarOn : Glyph.Star);
        if (string.IsNullOrEmpty(show)) yield break;
        var on = Follows(show);
        yield return Menu.Row(on ? $"Stop following “{show}”" : $"Follow “{show}”", () => Follow(show), glyph: Glyph.Bell);
    }

    /// A show's title as the server keys followed shows: lower case, words only.
    static string ShowKey(string title) => string.Join(' ', Regex.Split(title.ToLowerInvariant(), @"[^\p{L}\p{N}]+").Where(w => w.Length > 0));

    bool Follows(string title) => shows.Contains(ShowKey(title));

    void Favorite(LiveChannel c) => Change(favorites, c.Id, on => State.Api!.SetLiveFavorite(c.Id, on));
    void Follow(string title) => Change(shows, ShowKey(title), on => State.Api!.SetLiveShow(title, on));

    /// Shown at once, and put back if the server says no.
    async void Change(HashSet<string> set, string key, Func<bool, Task> tell)
    {
        var on = set.Add(key);
        if (!on) set.Remove(key);
        Again();
        try
        {
            await tell(on);
            if (Overview) await LoadOverview(); else if (filter == "favorites" && set == favorites) DrawGrid();
        }
        catch (Exception e)
        {
            if (on) set.Remove(key); else set.Add(key);
            Again();
            State.Say(e.Message);
        }
    }

    void Play(LiveChannel c, List<LiveChannel>? shelf = null)
    {
        preview.Stop();
        surface.Opacity = 0;
        recents = [c.Id, .. recents.Where(id => id != c.Id)];
        // Channel up and down follow the guide as it's filtered.
        var list = shelf ?? (query.Length > 0 || Overview ? channels : Shown());
        App.Shell?.Watch(c, list.Any(x => x.Id == c.Id) ? list : channels);
    }
}

/// The guide's muted live picture of the picked channel, in Windows' own
/// player (the full player is mpv). It starts a moment after the pick settles,
/// so clicking down the guide doesn't open a stream per channel, and the
/// server doesn't count it as watching.
sealed class LivePreview(WrenTVApi api)
{
    /// None where Windows comes without its media features: then there's just
    /// the artwork.
    public readonly MediaPlayer? Player = MakePlayer();
    /// The picture started moving; raised off the UI thread.
    public event Action? Started;
    string? channelId;
    string? sessionId;
    /// The channel showing or about to.
    public string? ChannelId => channelId;
    int gen;

    static MediaPlayer? MakePlayer()
    {
        try { return new() { IsMuted = true, AutoPlay = true }; }
        catch (Exception e) { Log.Write("live preview: " + e.Message); return null; }
    }

    bool hooked;

    public async void Show(LiveChannel c, int delayMs = 900)
    {
        if (Player == null) return;
        if (!hooked)
        {
            hooked = true;
            Player.PlaybackSession.PlaybackStateChanged += (s, _) =>
            {
                if (s.PlaybackState == MediaPlaybackState.Playing) Started?.Invoke();
            };
        }
        if (c.Id == channelId) return;
        Stop();
        channelId = c.Id;
        var my = gen;
        await Task.Delay(delayMs);
        if (my != gen) return;
        LivePlayResponse r;
        try { r = await api.PreviewChannel(c.Id); }
        catch { return; }
        if (my != gen || r.Type != "hls")
        {
            _ = api.StopSession(r.SessionId);
            return;
        }
        sessionId = r.SessionId;
        Player.Source = MediaSource.CreateFromUri(api.Absolute(r.Url));
        Player.Play();
    }

    public void Stop()
    {
        gen++;
        channelId = null;
        if (Player != null) Player.Source = null;
        if (sessionId is { } sid) _ = api.StopSession(sid);
        sessionId = null;
    }
}
