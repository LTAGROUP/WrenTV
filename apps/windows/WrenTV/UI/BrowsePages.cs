using System.Collections.ObjectModel;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using WrenTV.Core;

namespace WrenTV.UI;

/// Home on servers from before page layouts: what's on TMDB when the server
/// streams, otherwise what's in the libraries.
sealed class HomePage : Page
{
    readonly HomeHero slides = new();
    protected override double ClearFor => 200;

    protected override async Task<UIElement> Build()
    {
        var api = State.Api!;
        var col = new StackPanel { Spacing = 30, Padding = new Thickness(0, 10, 0, 30) };
        var rows = col.Children;
        List<HeroEntry> picks = [];
        void Watching(List<Item> list) { if (list.Count > 0) rows.Add(Cards.Shelf("Continue Watching", list, i => Cards.Wide(i, continuing: true))); }
        void Listed(List<Item>? list) { if (list is { Count: > 0 }) rows.Add(Cards.Shelf("My Watchlist", list, i => Cards.Poster(i, onWatchlist: true))); }
        void Items(string title, List<Item>? list) { if (list is { Count: > 0 }) rows.Add(Cards.Shelf(title, list, i => Cards.Poster(i))); }
        DiscoverHome? d = null;
        if (State.CanStream)
            try { d = await api.DiscoverHome(); }
            catch (Exception e) when (e is WrenTVException { Status: 404 } or System.Text.Json.JsonException) { }
        if (d != null)
        {
            picks = d.Hero.Take(6).Select(HeroEntry.Of).ToList();
            Watching(d.ContinueWatching);
            Listed(d.Watchlist);
            for (var i = 0; i < d.Rows.Count; i++)
            {
                if (i == 1) Items("Recently Watched", d.RecentlyWatched);
                var ranked = d.Rows[i].Id == "trending";
                rows.Add(Cards.Shelf(d.Rows[i].Title, d.Rows[i].Items.Select((t, n) => (Func<UIElement>)(() => Cards.Title(t, ranked && n < 10 ? n + 1 : null)))));
            }
            if (d.Rows.Count < 2) Items("Recently Watched", d.RecentlyWatched);
            if (!d.Enabled) rows.Add(Empty(Glyph.Tv, "Discovery needs TMDB", State.IsAdmin ? "Add a TMDB API key in the server’s web console." : "The server owner hasn’t set up TMDB yet."));
            else if (d.Rows.Count == 0) rows.Add(Empty(Glyph.Cloud, "Nothing to show", "TMDB didn’t answer. Try again in a moment."));
        }
        else
        {
            var h = await api.Home();
            TrendingResponse? t = null;
            try { t = await api.Trending(); } catch { }
            // A handful of well-rated and new titles with artwork, a different set each hour.
            var pool = (h.TopRated ?? []).Concat(h.RecentlyAdded.SelectMany(s => s.Items)).Where(i => i.BackdropPath != null).DistinctBy(i => i.Id).ToList();
            var start = (int)(DateTimeOffset.UtcNow.ToUnixTimeSeconds() / 3600 % Math.Max(1, pool.Count));
            picks = Enumerable.Range(0, Math.Min(6, pool.Count)).Select(n => pool[(start + n * 3) % pool.Count]).DistinctBy(i => i.Id).Select(HeroEntry.Of).ToList();
            Watching(h.ContinueWatching);
            Listed(h.Watchlist);
            if (t is { Enabled: true, Items.Count: > 0 })
                rows.Add(Cards.Shelf("Trending This Week", t.Items.Select((v, n) => (Func<UIElement>)(() => Cards.Title(v, n + 1))), $"{t.Items.Count(v => v.Item != null)} in your library"));
            foreach (var c in h.Collections ?? []) rows.Add(CollectionPage.Row(c));
            foreach (var s in h.RecentlyAdded) Items($"Recently Added in {s.Library.Name}", s.Items);
            if (h.TopRated?.Count >= 4) Items("Top Rated in Your Library", h.TopRated);
            foreach (var g in h.Genres ?? []) Items(g.Genre, g.Items);
            if (h.ContinueWatching.Count == 0 && h.RecentlyAdded.Count == 0 && h.Watchlist is not { Count: > 0 })
                rows.Add(Empty(Glyph.Movie, "Nothing here yet", State.IsAdmin ? "Add a library in the server’s web console." : "Ask the server owner to share a library."));
        }
        slides.Set(picks);
        if (picks.Count > 0) return UnderHero(slides, col);
        col.Padding = new Thickness(0, Top, 0, 30);
        return Scroller(col);
    }
}

/// All movies or TV shows when the server streams: TMDB's whole catalog,
/// loading more as it scrolls.
sealed class BrowsePage(string type) : Page
{
    public override bool ReloadsOnRefresh => false;
    static string sort = Store.GetString("catalogSort") ?? "popular";
    int? genre;
    List<CatalogResult.Genre> genres = [];
    readonly ObservableCollection<TitleView> titles = [];
    int page, pages = 1, gen;
    bool loading;
    string Label => type == "show" ? "TV Shows" : "Movies";

    protected override async Task<UIElement> Build()
    {
        titles.Clear();
        (page, pages, loading) = (0, 1, false);
        gen++;
        var first = await State.Api!.Catalog(type, sort, genre, 1);
        if (first.Genres.Count > 0) genres = first.Genres;
        Add(first);
        var head = Header($"All {Label}", null,
            Kit.Pick(Glyph.Filter, new[] { ("", "All genres") }.Concat(genres.Select(g => (g.Id.ToString(), g.Name))), genre?.ToString() ?? "", k => { genre = k.Length == 0 ? null : int.Parse(k); Reload(quiet: true); }, genre != null),
            Kit.Pick(Glyph.Sort, [("popular", "Popular"), ("top_rated", "Top rated"), ("new", "Newest")], sort, k => { sort = k; Store.Set("catalogSort", k); Reload(quiet: true); }));
        head.Padding = new Thickness(0, Top, 0, 0);
        Art(titles.FirstOrDefault(t => t.BackdropPath != null)?.BackdropPath);
        if (!first.Enabled) return Scroller(Ui.Column(0, head, Empty(Glyph.Tv, $"{Label} need TMDB", State.IsAdmin ? "Add a TMDB API key in the server’s web console." : "The server owner hasn’t set up TMDB yet.")));
        if (titles.Count == 0) return Scroller(Ui.Column(0, head, Empty(Glyph.Movie, "Nothing matches", "Try a different genre.")));
        var grid = Cards.Titles(titles, head, More);
        Watch(grid);
        return grid;
    }

    void Add(CatalogResult r)
    {
        var have = titles.Select(t => t.Key).ToHashSet();
        foreach (var t in r.Items) if (have.Add(t.Key)) titles.Add(t);
        (page, pages) = (r.Page, r.TotalPages);
    }

    async void More()
    {
        if (loading || page >= pages || State.Api is not { } api) return;
        loading = true;
        var mine = gen;
        try
        {
            var r = await api.Catalog(type, sort, genre, page + 1);
            if (mine == gen) Add(r);
        }
        catch { }
        if (mine == gen) loading = false;
    }
}

/// Movies and shows saved for later, newest added first.
sealed class WatchlistPage : Page
{
    bool? hideWatched;
    /// The grids under this page have the same choice.
    public bool HideWatched
    {
        get => hideWatched ?? true;
        set { hideWatched = value; Stale = true; }
    }

    protected override async Task<UIElement> Build()
    {
        var api = State.Api!;
        var prefs = api.Prefs();
        var items = await api.Watchlist();
        if (hideWatched == null) try { hideWatched = (await prefs).HideWatched ?? true; } catch { hideWatched = true; }
        var hide = hideWatched.Value;
        var shown = items.Where(i => !hide || !i.IsWatched).ToList();
        var col = new StackPanel { Spacing = 34, Padding = new Thickness(0, 10, 0, 40) };
        void Shelf(string title, bool shows)
        {
            var list = WatchlistChoices.Of(shown, shows);
            if (list.Count == 0) return;
            // A long row starts with the way to all of it.
            Action? all = WatchlistChoices.LeadsToGrid(list.Count) ? () => App.Shell?.Push(new WatchlistGridPage(this, shows)) : null;
            var cards = (all == null ? list : list.Take(WatchlistChoices.RowLimit)).Select(i => (Func<UIElement>)(() => Cards.Poster(i, onWatchlist: true)));
            if (all != null) cards = cards.Prepend(() => Cards.More($"All {title}", all, $"{list.Count:N0}", WatchlistChoices.CardPosters(list)));
            col.Children.Add(Cards.Shelf(title, cards, $"{list.Count:N0}", all));
        }
        Shelf("Movies", shows: false);
        Shelf("TV Shows", shows: true);
        if (shown.Count == 0)
        {
            var none = items.Count == 0 ? Empty(Glyph.Bookmark, "Your watchlist is empty", "Add movies and shows from their pages to find them here.") : Empty(Glyph.Bookmark, "You’ve watched everything", "Turn off Hide watched to see it all.");
            none.Margin = new Thickness(40, 40, 40, 40);
            col.Children.Add(none);
        }
        Hero ??= new Hero("Watchlist");
        var first = shown.FirstOrDefault(i => i.BackdropPath != null) ?? shown.FirstOrDefault();
        Hero.Set(first != null ? HeroEntry.Of(first) : new HeroEntry("watchlist", "Watchlist", "", "Movies and shows you saved for later, newest first."));
        if (!items.Any(i => i.IsWatched)) return UnderHero(Hero, col);
        var words = Ui.Secondary("Hide watched", 13);
        words.VerticalAlignment = VerticalAlignment.Center;
        var toggle = Ui.Row(10, words, Kit.Switch("Hide watched", hide, on =>
        {
            hideWatched = on;
            Reload(quiet: true);
            Do.Try(() => api.SetHideWatched(on));
        }));
        toggle.HorizontalAlignment = HorizontalAlignment.Right;
        toggle.VerticalAlignment = VerticalAlignment.Top;
        toggle.Margin = new Thickness(0, 8, Gutter, 0);
        return UnderHero(Hero, new StackPanel { Children = { new Grid { Children = { col, toggle } } } });
    }
}

/// The whole watchlist of movies or shows as a grid, for lists too long for a row.
sealed class WatchlistGridPage(WatchlistPage from, bool shows) : Page
{
    WatchlistChoices choices = new();
    List<Item> all = [];
    Task<List<Item>>? asked;
    bool same;
    string? picked;

    /// Another choice, from the list that's here already.
    void Choose(WatchlistChoices now)
    {
        choices = now;
        same = true;
        Reload(quiet: true);
    }

    protected override async Task<UIElement> Build()
    {
        choices = choices with { HideWatched = from.HideWatched };
        var list = same && asked is { IsFaulted: false } ? asked : State.Api!.Watchlist();
        asked = list;
        same = false;
        all = WatchlistChoices.Of(await list, shows);
        var shown = choices.Shown(all);

        var pick = Kit.Chip("Pick for me", false, () =>
        {
            if (WatchlistChoices.Pick(shown, picked) is not { } i) return;
            picked = i.Id;
            Do.Open(i);
        }, Glyph.Shuffle);
        var controls = new List<UIElement>
        {
            pick, new Border { Width = 1, Height = 18, Background = Kit.White(0.14), Margin = new Thickness(4, 7, 4, 7) },
            Kit.Pick(Glyph.Filter, new[] { ("", "All genres") }.Concat(choices.Genres(all).Select(g => (g.Genre, $"{g.Genre}  ({g.Count})"))), choices.Genre ?? "", k => Choose(choices with { Genre = k.Length == 0 ? null : k }), choices.Genre != null),
        };
        if (!shows) controls.Add(Kit.Pick(Glyph.Clock, WatchlistChoices.Lengths, choices.Length, k => Choose(choices with { Length = k }), choices.Length.Length > 0));
        if (all.Any(i => i.IsWatched)) controls.Add(Kit.Chip("Hide watched", choices.HideWatched, () =>
        {
            var on = !choices.HideWatched;
            from.HideWatched = on;
            Choose(choices);
            if (State.Api is { } api) Do.Try(() => api.SetHideWatched(on));
        }));
        controls.Add(Kit.Pick(Glyph.Sort, WatchlistChoices.Sorts(shows), choices.Sort, k => Choose(choices with { Sort = k })));
        var find = Kit.Field("Filter", choices.Find, 32);
        find.Width = 160;
        controls.Add(find);

        var head = Header(WatchlistChoices.GridTitle(shows), " ", [.. controls]);
        var count = ((StackPanel)head.Children[0]).Children.OfType<TextBlock>().Last();
        var none = new Grid();
        var top = new StackPanel { Padding = new Thickness(0, Top, 0, 0), Children = { head, none } };
        var tiles = new ObservableCollection<Item>(shown);
        var grid = Cards.Posters(tiles, top, onWatchlist: true);
        var letters = Letters.Of(grid, () => shown);

        // Typing changes what's shown without building the page again, which would take the keyboard from the field.
        void Fill()
        {
            shown = choices.Shown(all);
            Cards.Narrow(tiles, shown);
            count.Text = choices.Count(shown.Count, all, shows);
            pick.IsEnabled = shown.Count > 0;
            letters.Visibility = choices.Sort == "title" && shown.Count > 30 ? Visibility.Visible : Visibility.Collapsed;
            none.Children.Clear();
            if (shown.Count > 0) return;
            none.Children.Add(all.Count == 0 ? Empty(Glyph.Bookmark, $"No {(shows ? "shows" : "movies")} on your watchlist", "Add them from their pages to find them here.")
                : !choices.Open(all).Any() ? Empty(Glyph.Bookmark, "You’ve watched everything", "Turn off Hide watched to see it all.")
                : Empty(Glyph.Filter, "Nothing matches", "Try fewer filters."));
        }
        var typing = 0;
        find.TextChanged += async (_, _) =>
        {
            var n = ++typing;
            choices = choices with { Find = find.Text };
            await Task.Delay(200);
            if (n == typing) Fill();
        };
        Fill();
        Art(shown.FirstOrDefault(i => i.BackdropPath != null)?.BackdropPath);
        Watch(grid);
        return new Grid { Children = { grid, letters } };
    }
}

/// Results for the search field at the top of every page.
sealed class SearchPage(string query) : Page
{
    string q = query;

    /// Looks for something else, on the same page.
    public void Search(string now)
    {
        if (now == q) return;
        q = now;
        Reload(quiet: true);
    }

    protected override async Task<UIElement> Build()
    {
        var api = State.Api!;
        var asked = q;
        if (asked.Length < 2) return Scroll($"Results for “{asked}”");
        async Task<T?> Safe<T>(Task<T> t) where T : class { try { return await t; } catch (Exception e) { Log.Write("search: " + e.Message); return null; } }
        var lib = api.Search(asked);
        var tmdb = Safe(api.DiscoverSearch(asked));
        var colls = Safe(api.SearchCollections(asked));
        var found = await Safe(lib) ?? [];
        var titles = (await tmdb)?.Items ?? [];
        var collections = await colls ?? [];
        // What only the library has (episodes, files of one's own) stays first.
        var ids = found.Select(i => i.Id).ToHashSet();
        var results = found.Concat(titles.Select(t => t.Item).OfType<Item>().Where(i => !ids.Contains(i.Id))).DistinctBy(i => i.Id).ToList();
        var more = titles.Where(t => t.Item == null).DistinctBy(t => t.Key).ToList();
        Art(results.FirstOrDefault(i => i.BackdropPath != null)?.BackdropPath ?? more.FirstOrDefault(t => t.BackdropPath != null)?.BackdropPath);

        var none = results.Count == 0 && more.Count == 0 && collections.Count == 0;
        var col = new StackPanel { Spacing = 22, Padding = new Thickness(0, Top, 0, 40) };
        col.Children.Add(Header(none ? $"Nothing found for “{asked}”" : $"Results for “{asked}”"));
        if (collections.Count > 0) col.Children.Add(Cards.Shelf("Collections", collections, c => Cards.Collection(c)));
        void Group(string? title, IEnumerable<UIElement> cards)
        {
            var flow = new Flow { Gap = 22, RowGap = 26 };
            foreach (var c in cards) flow.Children.Add(c);
            if (flow.Children.Count == 0) return;
            if (title != null) col.Children.Add(Padded(Ui.Title(title, 18)));
            col.Children.Add(Padded(flow));
        }
        // Where everything plays it's one list.
        var one = State.CanStream;
        var heading = collections.Count > 0 ? "Titles" : null;
        var mine = results.Select(i => (UIElement)(i.Kind == "episode" ? Cards.Wide(i) : Cards.Poster(i)));
        if (one) Group(heading, mine.Concat(more.Select(t => (UIElement)Cards.Title(t))));
        else
        {
            Group(more.Count > 0 ? "On this server" : heading, mine);
            Group("Not on this server", more.Select(t => (UIElement)Cards.Title(t)));
        }
        return Scroller(col);
    }
}

/// Every collection: the lists and charts in one row, so they're never far
/// whatever's under them, then a grid of everything else.
sealed class CollectionsPage : Page
{
    protected override async Task<UIElement> Build()
    {
        var all = await State.Api!.Collections();
        Art(all.FirstOrDefault(c => c.BackdropPath != null)?.BackdropPath);
        var head = new StackPanel { Spacing = 26, Padding = new Thickness(0, Top, 0, 0) };
        head.Children.Add(Header("Collections", Say.Count(all.Count, "collection")));
        if (all.Count == 0)
        {
            head.Children.Add(None());
            return Scroller(head);
        }
        var films = all.Where(c => c.Group == "Franchises").ToList();
        var lists = all.Where(c => c.Group != "Franchises").ToList();
        // Four across, wider when there's room.
        var wide = Math.Max(280, ((ActualWidth > 0 ? ActualWidth : 1300) - Gutter * 2 - 48) / 4);
        if (lists.Count > 0) head.Children.Add(Cards.Shelf("Lists and charts", lists, c => Cards.Collection(c, wide), lists.Count.ToString()));
        if (films.Count == 0) { head.Padding = new Thickness(0, Top, 0, 48); return Scroller(head); }
        var name = Ui.Row(9, Ui.Title("Franchises", 18), Ui.Secondary(films.Count.ToString(), 13));
        ((FrameworkElement)name.Children[1]).VerticalAlignment = VerticalAlignment.Bottom;
        head.Children.Add(Padded(name));
        var grid = Cards.Collections(films, head);
        Watch(grid);
        return grid;
    }

    public static StackPanel None() => Empty(Glyph.Stack, "No collections yet", State.IsAdmin ? "Create collections in the server’s web console." : "Collections the server owner makes show up here.");
}

/// A collection: its hero, then a grid in its order that loads more as it scrolls.
sealed class CollectionPage(WrenCollection seed) : Page
{
    const int PageSize = 40;
    public static readonly (string Key, string Name)[] Sorts =
        [("title", "Title"), ("added", "Recently added"), ("year", "Year (newest)"), ("year_asc", "Year (oldest)"), ("rating", "Rating")];

    // Kept across rebuilds, so coming back doesn't start over.
    string sort = "";
    readonly ObservableCollection<TitleView> entries = [];
    int total, gen;
    bool loading;
    readonly StackPanel foot = new() { Margin = new Thickness(0, 0, 0, 40) };

    static bool Plays(TitleView t) => t.ComingSoon != true && (t.Item != null || State.CanStream);

    protected override async Task<UIElement> Build()
    {
        var api = State.Api!;
        gen++;
        loading = false;
        // As many as were showing, so a refresh doesn't jump.
        var first = await api.CollectionPage(seed.Id, sort.Length == 0 ? null : sort, 0, Math.Clamp(entries.Count, PageSize, 200));
        var c = first.Collection;
        if (c.Name.Length == 0) c = seed;
        entries.Clear();
        foreach (var t in first.Entries) entries.Add(t);
        total = first.Total;

        Hero ??= new Hero(c.Group == "Franchises" ? "Franchise" : "Collection", still: true);
        Hero.Controls = () =>
        {
            if (entries.FirstOrDefault(Plays) is not { } play) return new Grid();
            var row = HeroActions.Of(HeroEntry.Of(play), "Play first");
            row.Children.Add(Kit.Round(Glyph.Shuffle, "Shuffle", () =>
            {
                var from = entries.Where(Plays).ToList();
                if (from.Count > 0) Do.Play(from[Random.Shared.Next(from.Count)]);
            }));
            return row;
        };
        var meta = new List<string>();
        if (first.CountLabel.Length > 0) meta.Add(first.CountLabel); else meta.Add(Say.Count(total, "title"));
        meta.Add(c.Kind switch { "smart" => "Smart collection", "manual" => "Hand-picked", "franchise" => "Franchise", _ => "" });
        if (!string.IsNullOrEmpty(c.VisibleFrom)) meta.Add($"Visible {c.VisibleFrom} – {c.VisibleUntil}");
        Hero.Set(new HeroEntry("collection:" + c.Id, c.Name, string.Join("  ·  ", meta.Where(m => m.Length > 0)), string.IsNullOrEmpty(c.Description) ? null : c.Description, null, c.BackdropPath ?? seed.BackdropPath));

        var count = Ui.Secondary(Say.Count(total, "title"), 13);
        count.VerticalAlignment = VerticalAlignment.Center;
        count.Margin = new Thickness(6, 0, 0, 0);
        var bar = Ui.Column(12, Ui.Row(8, Kit.Pick(Glyph.Sort, new[] { ("", "Collection order") }.Concat(Sorts), sort, k => { sort = k; entries.Clear(); Reload(quiet: true); }), count));
        if (!string.IsNullOrEmpty(c.SyncError) && State.IsAdmin)
        {
            var warn = new SolidColorBrush(Tokens.Warn);
            bar.Children.Add(Ui.Row(8, Ui.Icon(Glyph.Warning, 13, warn), Ui.Text(c.SyncError, 12.5, color: warn)));
        }
        bar.Margin = new Thickness(Gutter, 8, Gutter, 0);
        if (entries.Count == 0) return UnderHero(Hero, Ui.Column(0, bar, Empty(Glyph.Stack, "Nothing in this collection yet", "Titles show up here as they’re added.")));
        (Hero.Parent as Panel)?.Children.Remove(Hero);
        var grid = Cards.Titles(entries, new StackPanel { Children = { Hero, bar } }, More);
        (foot.Parent as Panel)?.Children.Remove(foot);
        foot.Children.Clear();
        grid.Footer = new StackPanel { Children = { foot } };
        Watch(grid);
        return grid;
    }

    async void More()
    {
        if (loading || entries.Count >= total || State.Api is not { } api) return;
        loading = true;
        var mine = gen;
        foot.Children.Clear();
        foot.Children.Add(Kit.Spinner(26));
        try
        {
            var p = await api.CollectionPage(seed.Id, sort.Length == 0 ? null : sort, entries.Count, PageSize);
            if (mine != gen) return;
            foreach (var t in p.Entries) entries.Add(t);
            total = p.Entries.Count == 0 ? entries.Count : p.Total;
            foot.Children.Clear();
            loading = false;
        }
        catch
        {
            if (mine != gen) return;
            // Stays "loading" until it's asked for again.
            foot.Children.Clear();
            var again = Kit.Soft("Couldn’t load more. Try again", () => { loading = false; More(); }, Glyph.Refresh);
            again.HorizontalAlignment = HorizontalAlignment.Center;
            foot.Children.Add(again);
        }
    }

    /// A collection as a page's row.
    public static FrameworkElement Row(CollectionShelf s)
    {
        void Open() => App.Shell?.Push(new CollectionPage(s.Collection));
        var cards = s.Items.Select(i => (Func<UIElement>)(() => Cards.Poster(i)))
            .Concat((s.Missing ?? []).Select(t => (Func<UIElement>)(() => Cards.Title(t)))).Append(() => Cards.More("View all", Open));
        return Cards.Shelf(s.Collection.Name, cards, string.IsNullOrEmpty(s.Collection.Description) ? null : s.Collection.Description, Open);
    }
}

/// Everything in one genre.
sealed class GenrePage(string genre, string? library = null) : Page
{
    static string sort = Store.GetString("genreSort") ?? "title";
    string kind = "";
    bool unwatched;

    protected override async Task<UIElement> Build()
    {
        var page = await State.Api!.GenreItems(genre, library, sort, kind.Length == 0 ? null : kind, unwatched);
        Art(page.Items.FirstOrDefault(i => i.BackdropPath != null)?.BackdropPath);
        Button Kind(string k, string name) => Kit.Chip(name, kind == k, () => { kind = k; Reload(quiet: true); });
        var head = Header(genre, Say.Count(page.Items.Count, "title"), Kind("", "All"), Kind("movie", "Movies"), Kind("show", "TV Shows"),
            Kit.Chip("Hide watched", unwatched, () => { unwatched = !unwatched; Reload(quiet: true); }),
            Kit.Pick(Glyph.Sort, CollectionPage.Sorts, sort, k => { sort = k; Store.Set("genreSort", k); Reload(quiet: true); }));
        head.Padding = new Thickness(0, Top, 0, 0);
        if (page.Items.Count == 0) return Scroller(Ui.Column(0, head, Empty(Glyph.Filter, "Nothing matches", "Try showing watched titles too.")));
        var grid = Cards.Posters(page.Items, head);
        Watch(grid);
        return grid;
    }
}

/// A library's titles in a grid, with sort, genre and unwatched filters, plus
/// its collections and genres.
sealed class LibraryPage(Library library) : Page
{
    static string sort = Store.GetString("librarySort") ?? "title";
    string tab = "titles", filter = "";
    string? genre;
    bool unwatched;
    List<GenreCount>? genres;
    List<Item> all = [];
    GridView? grid;
    bool Shows => library.Type == "shows";
    List<Item> Kept => filter.Length == 0 ? all : all.Where(i => i.Title.Contains(filter, StringComparison.CurrentCultureIgnoreCase)).ToList();

    protected override async Task<UIElement> Build()
    {
        var api = State.Api!;
        if (genres == null) try { genres = await api.Genres(library.Id); } catch { genres = []; }
        grid = null;
        Button Tab(string id, string name) => Kit.Chip(name, tab == id, () => { tab = id; Reload(quiet: true); });
        var controls = new List<UIElement> { Tab("titles", Shows ? "TV Shows" : "Movies"), Tab("collections", "Collections"), Tab("genres", "Genres") };
        if (tab == "collections")
        {
            var list = await api.Collections(library.Id);
            var top = Head(null, controls);
            if (list.Count == 0) return Scroller(Ui.Column(0, top, CollectionsPage.None()));
            return Watched(Cards.Collections(list, top));
        }
        if (tab == "genres")
        {
            var top = Head(null, controls);
            if (genres.Count == 0) return Scroller(Ui.Column(0, top, Empty(Glyph.Filter, "No genres yet", "Genres come from TMDB once titles are matched.")));
            return Watched(Cards.Genres(genres, library.Id, top));
        }
        var rows = api.LibraryRows(library.Id);
        all = (await api.Items(library.Id, sort, genre, unwatched)).Items;
        Art(all.FirstOrDefault(i => i.BackdropPath != null)?.BackdropPath);
        controls.Add(new Border { Width = 1, Height = 18, Background = Kit.White(0.14), Margin = new Thickness(4, 7, 4, 7) });
        controls.Add(Kit.Pick(Glyph.Filter, new[] { ("", "All genres") }.Concat(genres.Select(g => (g.Genre, $"{g.Genre}  ({g.Count})"))), genre ?? "", k => { genre = k.Length == 0 ? null : k; Reload(quiet: true); }, genre != null));
        controls.Add(Kit.Chip("Hide watched", unwatched, () => { unwatched = !unwatched; Reload(quiet: true); }));
        controls.Add(Kit.Pick(Glyph.Sort, CollectionPage.Sorts, sort, k => { sort = k; Store.Set("librarySort", k); Reload(quiet: true); }));
        var tiles = new ObservableCollection<Item>(Kept);
        var find = Kit.Field("Filter", filter, 32);
        find.Width = 160;
        var typing = 0;
        find.TextChanged += async (_, _) =>
        {
            var n = ++typing;
            await Task.Delay(250);
            if (n != typing || grid == null) return;
            filter = find.Text.Trim();
            Cards.Narrow(tiles, Kept);
        };
        controls.Add(find);
        var head = Head(Say.Count(all.Count, Shows ? "show" : "movie"), controls);
        if (all.Count == 0)
            return Scroller(Ui.Column(0, head, genre != null || unwatched ? Empty(Glyph.Filter, "Nothing matches", "Try a different genre or show watched titles too.")
                : Empty(Shows ? Glyph.Tv : Glyph.Movie, "Empty library", "New files appear here automatically.")));
        // The owner's collection rows, above everything, when nothing is filtered.
        if (genre == null && !unwatched && filter.Length == 0 && sort == "title")
        {
            List<CollectionShelf> own = [];
            try { own = await rows; } catch { }
            if (own.Count > 0)
            {
                var stack = Ui.Column(30, head);
                foreach (var r in own) stack.Children.Add(CollectionPage.Row(r));
                stack.Children.Add(Padded(Ui.Title($"All {(Shows ? "Shows" : "Movies")}", 20)));
                grid = Cards.Posters(tiles, stack);
            }
        }
        grid ??= Cards.Posters(tiles, head);
        Watched(grid);
        if (sort != "title" || all.Count <= 30) return grid;
        return new Grid { Children = { grid, Letters.Of(grid, () => Kept) } };
    }

    GridView Watched(GridView g) { Watch(g); return g; }

    StackPanel Head(string? count, List<UIElement> controls)
    {
        var h = Header(library.Name, count, [.. controls]);
        h.Padding = new Thickness(0, Top, 0, 0);
        return h;
    }
}

/// A to Z down the edge of a grid that's in order of title; a letter jumps to
/// its first one.
static class Letters
{
    /// The letter a title sorts under: "The Bear" is under B.
    static char Letter(string title)
    {
        var t = title.ToUpperInvariant();
        foreach (var a in new[] { "THE ", "A ", "AN " }) if (t.StartsWith(a)) { t = t[a.Length..]; break; }
        return t.Length > 0 && t[0] is >= 'A' and <= 'Z' ? t[0] : '#';
    }

    public static Border Of(GridView grid, Func<List<Item>> shown)
    {
        var there = shown().Select(i => Letter(i.Title)).ToHashSet();
        var col = Ui.Column(1);
        foreach (var l in "#ABCDEFGHIJKLMNOPQRSTUVWXYZ")
        {
            var has = there.Contains(l);
            var t = Ui.Text(l.ToString(), 10, FontWeights.SemiBold, has ? Theme.SecondaryText : Kit.Cream(0.2));
            t.HorizontalAlignment = HorizontalAlignment.Center;
            var box = new Border { Width = 20, Height = 16, CornerRadius = new CornerRadius(4), Child = t, Background = Kit.Clear };
            var b = Kit.Named(Kit.Button(box, async () =>
            {
                if (shown().FirstOrDefault(i => Letter(i.Title) == l) is not { } item) return;
                grid.ScrollIntoView(item, ScrollIntoViewAlignment.Leading);
                await Task.Delay(60);
                // Clear of the menu.
                if (Page.Find<ScrollViewer>(grid) is { } s) s.ChangeView(null, Math.Max(0, s.VerticalOffset - TopMenu.Tall - 14), null, true);
            }, Look.Plain), $"Go to {l}");
            b.IsEnabled = has;
            b.IsTabStop = false;
            b.OnHover(h => { box.Background = Kit.White(h ? 0.15 : 0); t.Foreground = h ? Kit.White(1) : Theme.SecondaryText; });
            col.Children.Add(b);
        }
        return new Border
        {
            Child = col, Padding = new Thickness(0, 6, 0, 6), CornerRadius = new CornerRadius(10), Background = new SolidColorBrush(Kit.Alpha(Tokens.Raised, 0.7)),
            HorizontalAlignment = HorizontalAlignment.Right, VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(0, TopMenu.Tall, 16, 0),
        };
    }
}
