using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Media;
using WrenTV.Core;

namespace WrenTV.UI;

/// A big backdrop with the title, overview and Play / More Info.
static class Hero
{
    public static UIElement Make(string title, string? overview, string? backdrop, string meta, IEnumerable<Button> actions)
    {
        var api = App.State.Api;
        var g = new Grid { Height = 440, Margin = new Thickness(Page.Gutter, 0, Page.Gutter, 0), CornerRadius = new CornerRadius(16) };
        g.Background = new SolidColorBrush(Theme.Surface);
        g.Children.Add(Ui.Image(api?.ImageUrl(backdrop, "w1280"), 1600));
        g.Children.Add(new Border
        {
            Background = new LinearGradientBrush
            {
                StartPoint = new Windows.Foundation.Point(0, 0.5),
                EndPoint = new Windows.Foundation.Point(1, 0.5),
                GradientStops =
                {
                    new GradientStop { Color = Windows.UI.Color.FromArgb(0xF0, 0x12, 0x10, 0x16), Offset = 0 },
                    new GradientStop { Color = Windows.UI.Color.FromArgb(0x90, 0x12, 0x10, 0x16), Offset = 0.45 },
                    new GradientStop { Color = Windows.UI.Color.FromArgb(0x00, 0x12, 0x10, 0x16), Offset = 0.8 },
                },
            },
        });
        var text = Ui.Column(12, Ui.Text(title, 40, FontWeights.Bold, maxLines: 2));
        if (meta.Length > 0) text.Children.Add(Ui.Secondary(meta, 14));
        if (!string.IsNullOrEmpty(overview)) text.Children.Add(Ui.Secondary(overview, 15, 3));
        var row = Ui.Row(10);
        foreach (var a in actions) row.Children.Add(a);
        row.Margin = new Thickness(0, 8, 0, 0);
        text.Children.Add(row);
        text.MaxWidth = 560;
        text.Margin = new Thickness(40);
        text.VerticalAlignment = VerticalAlignment.Bottom;
        text.HorizontalAlignment = HorizontalAlignment.Left;
        g.Children.Add(text);
        return g;
    }
}

/// Home. A streaming server shows the Mac app's discover layout: a rotating
/// banner of what's trending, then rows from all of TMDB. Otherwise, or on a
/// server too old for it, the libraries' own shelves.
sealed class HomePage : Page
{
    protected override bool HasAmbient => true;

    protected override async Task<UIElement> Build()
    {
        var api = App.State.Api!;
        if (App.State.CanStream)
        {
            try
            {
                return Discover(await api.DiscoverHome());
            }
            catch (WrenTVException e) when (e.Status == 404) { }
            catch (System.Text.Json.JsonException) { }
        }
        return LibraryHome(await api.Home());
    }

    UIElement Discover(DiscoverHome d)
    {
        var sections = new List<UIElement>();
        if (d.ContinueWatching.Count > 0)
            sections.Add(Cards.Shelf("Continue Watching", d.ContinueWatching.Select(i => (UIElement)Cards.Wide(i))));
        if (d.Watchlist is { Count: > 0 } wl)
            sections.Add(Cards.Shelf("My Watchlist", wl.Select(i => (UIElement)Cards.Poster(i))));
        UIElement? recent = d.RecentlyWatched.Count > 0
            ? Cards.Shelf("Recently Watched", d.RecentlyWatched.Select(i => (UIElement)Cards.Poster(i)))
            : null;
        var rows = d.Rows.Where(r => r.Items.Count > 0).ToList();
        for (var n = 0; n < rows.Count; n++)
        {
            if (n == 1 && recent != null) sections.Add(recent);
            var row = rows[n];
            sections.Add(Cards.Shelf(row.Title, row.Items.Select((t, k) => (UIElement)Cards.Title(t, rank: row.Id == "trending" && k < 10 ? k + 1 : null))));
        }
        if (rows.Count < 2 && recent != null) sections.Add(recent);
        if (!d.Enabled)
            sections.Add(Ui.Empty("\uE7C5", "Discovery needs TMDB",
                App.State.IsAdmin ? "Add a TMDB API key in the server's web console." : "The server owner hasn't set up TMDB yet."));
        else if (rows.Count == 0)
            sections.Add(Ui.Empty("\uE701", "Nothing to show", "TMDB didn't answer. Try again in a moment."));
        var first = d.Hero.FirstOrDefault();
        return Cinematic(null, first == null ? new HeroEntry("Home") : HeroEntry.Of(first), first?.BackdropPath, [], Scroll(sections.ToArray()));
    }

    static UIElement LibraryHome(HomeResponse home)
    {
        var sections = new List<UIElement>();
        var featured = home.ContinueWatching.FirstOrDefault() ?? home.RecentlyAdded.SelectMany(s => s.Items).FirstOrDefault(i => i.BackdropPath != null);
        if (featured != null)
        {
            var target = featured;
            var heroTitle = target.Kind == "episode" ? target.ShowTitle ?? target.Title : target.Title;
            var meta = target.Kind == "episode" ? $"{target.EpisodeLabel} · {target.Title}" : Format.Meta(target);
            if (target.InProgress && target.Progress is { } p) meta += " · " + Format.TimeLeft(p);
            sections.Add(Hero.Make(heroTitle, target.Overview, target.BackdropPath ?? target.StillPath, meta,
            [
                Ui.Button(target.InProgress ? "Resume" : "Play", () => Nav.Play(target), "\uE768", accent: true),
                Ui.Button("More Info", () => Nav.Item(target.Kind == "episode" && target.ShowId is { } sid ? sid : target.Id), "\uE946"),
            ]));
        }
        if (home.ContinueWatching.Count > 0)
            sections.Add(Cards.Shelf("Continue Watching", home.ContinueWatching.Select(i => (UIElement)Cards.Wide(i))));
        if (home.Watchlist is { Count: > 0 } wl)
            sections.Add(Cards.Shelf("My Watchlist", wl.Select(i => (UIElement)Cards.Poster(i))));
        foreach (var shelf in home.RecentlyAdded.Where(s => s.Items.Count > 0))
        {
            var lib = shelf.Library;
            sections.Add(Cards.Shelf($"Recently Added in {lib.Name}",
                shelf.Items.Select(i => (UIElement)(i.Kind == "episode" ? Cards.Wide(i) : Cards.Poster(i))),
                () => App.Shell?.OpenLibrary(lib)));
        }
        if (home.TopRated is { Count: > 0 } top)
            sections.Add(Cards.Shelf("Top Rated", top.Select(i => (UIElement)Cards.Poster(i))));
        foreach (var c in home.Collections ?? [])
        {
            if (c.Items.Count == 0) continue;
            var col = c.Collection;
            sections.Add(Cards.Shelf(col.Name, c.Items.Select(i => (UIElement)Cards.Poster(i)),
                () => App.Shell?.Push(new CollectionPage(col.Id, col.Name)),
                string.IsNullOrEmpty(col.Description) ? null : col.Description));
        }
        foreach (var g in home.Genres ?? [])
        {
            if (g.Items.Count == 0) continue;
            var genre = g.Genre;
            sections.Add(Cards.Shelf(genre, g.Items.Select(i => (UIElement)Cards.Poster(i)), () => App.Shell?.Push(new GenrePage(genre, null))));
        }
        if (sections.Count == 0)
        {
            return Ui.Empty("\uE8F1", "Nothing here yet",
                App.State.IsAdmin ? "Add a library in the server's web console." : "The server's libraries are empty. Check back once the owner adds something.");
        }
        return Scroll(sections.ToArray());
    }
}

/// Movies or TV Shows when the server streams: TMDB's whole catalog, loading
/// more as you scroll. Titles the server has open their item; the rest stream.
sealed class BrowsePage(string type) : Page
{
    static readonly (string Key, string Name)[] Sorts = [("popular", "Popular"), ("top_rated", "Top rated"), ("new", "Newest")];

    protected override bool HasAmbient => true;
    public override bool ReloadsOnRefresh => false;

    string sort = Store.GetString("catalogSort") ?? "popular";
    int? genre;
    List<CatalogResult.Genre> genres = [];
    readonly System.Collections.ObjectModel.ObservableCollection<TitleView> titles = [];
    readonly HashSet<string> seen = [];
    int page, totalPages = 1, generation;
    bool loading;

    string Label => type == "show" ? "TV Shows" : "Movies";

    protected override async Task<UIElement> Build()
    {
        var gen = ++generation;
        titles.Clear();
        seen.Clear();
        page = 0;
        totalPages = 1;
        loading = false;
        var first = await App.State.Api!.Catalog(type, sort, genre, 1);
        if (gen != generation) return new Grid();
        Add(first);

        var g = new Grid { RowSpacing = 16, Padding = new Thickness(0, 24, 0, 0) };
        g.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        g.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star) });
        var tools = Ui.Row(8,
            Ui.ChipMenu("\uE8EC", new[] { ("", "All genres") }.Concat(genres.Select(x => (x.Id.ToString(), x.Name))), genre?.ToString() ?? "",
                k => { genre = int.TryParse(k, out var n) ? n : null; Reload(quiet: true); }),
            Ui.ChipMenu("\uE8CB", Sorts, sort, k => { sort = k; Store.Set("catalogSort", k); Reload(quiet: true); }));
        g.Children.Add(Padded(Ui.Column(14, Ui.Title(Label, 30), tools)));

        UIElement content;
        if (!first.Enabled)
            content = Ui.Empty("\uE7C5", $"{Label} need TMDB",
                App.State.IsAdmin ? "Add a TMDB API key in the server's web console." : "The server owner hasn't set up TMDB yet.");
        else if (titles.Count == 0)
            content = Ui.Empty("\uE8B2", "Nothing matches", "Try a different genre.");
        else
            content = Cards.TitleGrid(titles, () => _ = LoadMore(gen));
        Grid.SetRow((FrameworkElement)content, 1);
        g.Children.Add(content);
        return g;
    }

    void Add(CatalogResult r)
    {
        if (r.Genres.Count > 0) genres = r.Genres;
        foreach (var t in r.Items)
            if (seen.Add($"{t.MediaType}:{t.TmdbId}")) titles.Add(t);
        page = r.Page;
        totalPages = r.TotalPages;
    }

    async Task LoadMore(int gen)
    {
        if (loading || page >= totalPages || App.State.Api is not { } api) return;
        loading = true;
        try
        {
            var r = await api.Catalog(type, sort, genre, page + 1);
            if (gen == generation) Add(r);
        }
        catch (Exception e) { if (gen == generation) App.Shell?.ShowError(e.Message); }
        finally { if (gen == generation) loading = false; }
    }
}

/// Movies and shows saved for later, newest added first: the banner over
/// them, then a row of each.
sealed class WatchlistPage : Page
{
    bool? hideWatched;
    string kind = "";

    protected override bool HasAmbient => true;

    protected override async Task<UIElement> Build()
    {
        var api = App.State.Api!;
        var items = await api.Watchlist();
        if (hideWatched == null)
        {
            try { hideWatched = (await api.Prefs()).HideWatched; } catch { }
            hideWatched ??= true;
        }
        var shown = items.Where(i => (hideWatched == false || !i.IsWatched) && (kind == "" || (i.Kind == "show") == (kind == "show"))).ToList();
        var movies = shown.Where(i => i.Kind != "show").ToList();
        var shows = shown.Where(i => i.Kind == "show").ToList();

        var sections = new List<UIElement>();
        if (shown.Count == 0)
            sections.Add(items.Count == 0
                ? Ui.Empty("\uE728", "Your watchlist is empty", "Add movies and shows from their pages to find them here.")
                : Ui.Empty("\uE73E", "You've watched everything", "Turn off Hide watched to see it all."));
        if (movies.Count > 0) sections.Add(Cards.Shelf("Movies", movies.Select(i => (UIElement)Cards.Poster(i))));
        if (shows.Count > 0) sections.Add(Cards.Shelf("TV Shows", shows.Select(i => (UIElement)Cards.Poster(i))));

        Button Kind(string id, string name) => Ui.Chip(name, kind == id, () => { kind = id; Reload(quiet: true); });
        var hide = Ui.Chip("Hide watched", hideWatched == true, async () =>
        {
            hideWatched = hideWatched != true;
            Reload(quiet: true);
            try { await api.SetHideWatched(hideWatched == true); } catch { }
        });
        return Cinematic("Watchlist",
            new HeroEntry("Watchlist", shown.Count == 1 ? "1 title" : $"{shown.Count} titles", "Movies and shows you saved for later, newest first."),
            shown.FirstOrDefault(i => i.BackdropPath != null)?.BackdropPath,
            [Kind("", "All"), Kind("movie", "Movies"), Kind("show", "TV Shows"), hide], Scroll(sections.ToArray()));
    }
}

/// Every collection on the server, a shelf per kind: the server's own,
/// franchises, lists, charts and smart collections.
sealed class CollectionsPage : Page
{
    protected override bool HasAmbient => true;

    protected override async Task<UIElement> Build()
    {
        var cols = await App.State.Api!.Collections();
        if (cols.Count == 0) return Titled("Collections", "", Ui.Empty("\uE8F1", "No collections", "Collections from TMDB and ones you make show up here."));
        // The server's order already puts the groups in theirs.
        var shelves = cols.GroupBy(c => c.Group ?? "Collections").Select(g => Cards.Shelf(g.Key, g.Select(Tile),
            subtitle: g.Count() == 1 ? "1 collection" : $"{g.Count()} collections"));
        var first = cols[0];
        return Cinematic("Collections", HeroEntry.Of(first), first.BackdropPath, [], Scroll(shelves.ToArray()));
    }

    /// A collection's wide tile: its artwork with the name over it.
    internal static UIElement Tile(WrenCollection c) =>
        Cards.Tile(c.Name, c.ItemCount is { } n ? $"{n} titles" : "", c.BackdropPath ?? c.PosterPath,
            () => App.Shell?.Push(new CollectionPage(c.Id, c.Name)), margin: 0, hero: () => HeroEntry.Of(c));

    internal static UIElement Titled(string title, string subtitle, UIElement content)
    {
        var g = new Grid { RowSpacing = 20, Padding = new Thickness(0, 24, 0, 0) };
        g.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        g.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star) });
        g.Children.Add(PageTitle(title, subtitle));
        Grid.SetRow((FrameworkElement)content, 1);
        g.Children.Add(content);
        return g;
    }
}

/// Every genre across the libraries.
sealed class GenresPage : Page
{
    protected override bool HasAmbient => true;

    protected override async Task<UIElement> Build()
    {
        var genres = await App.State.Api!.Genres();
        return CollectionsPage.Titled("Genres", genres.Count == 1 ? "1 genre" : $"{genres.Count} genres", genres.Count == 0
            ? Ui.Empty("\uE8EC", "No genres", "Genres appear once titles are matched.")
            : Cards.Tiles(genres.Select(x => Cards.Tile(x.Genre, $"{x.Count} titles", x.BackdropPath,
                () => App.Shell?.Push(new GenrePage(x.Genre, null))))));
    }
}

/// What matches the search box, kept up with as it's typed.
sealed class SearchPage(string query) : Page
{
    string query = query;

    public void Search(string q)
    {
        if (q == query) return;
        query = q;
        Reload(quiet: true);
    }

    public override bool ReloadsOnRefresh => false;

    protected override async Task<UIElement> Build()
    {
        var api = App.State.Api!;
        var local = api.Search(query);
        Task<DiscoverSearch>? remote = App.State.CanStream ? api.DiscoverSearch(query) : null;
        var colls = api.SearchCollections(query);
        var items = await local;
        var sections = new List<UIElement>();
        // Collections whose names match, a franchise's among them.
        try
        {
            var cs = await colls;
            if (cs.Count > 0) sections.Add(Cards.Shelf("Collections", cs.Select(CollectionsPage.Tile)));
        }
        catch { }
        var movies = items.Where(i => i.Kind == "movie").ToList();
        var shows = items.Where(i => i.Kind == "show").ToList();
        var episodes = items.Where(i => i.Kind == "episode").ToList();
        if (movies.Count > 0) sections.Add(Cards.Shelf("Movies", movies.Select(i => (UIElement)Cards.Poster(i))));
        if (shows.Count > 0) sections.Add(Cards.Shelf("TV Shows", shows.Select(i => (UIElement)Cards.Poster(i))));
        if (episodes.Count > 0) sections.Add(Cards.Shelf("Episodes", episodes.Select(i => (UIElement)Cards.Wide(i))));
        if (remote != null)
        {
            try
            {
                var r = await remote;
                var have = items.Where(i => i.TmdbId != null).Select(i => i.TmdbId).ToHashSet();
                var more = r.Items.Where(t => t.Item == null || !have.Contains(t.TmdbId)).ToList();
                if (more.Count > 0) sections.Add(Cards.Shelf("More titles", more.Select(t => (UIElement)Cards.Title(t))));
            }
            catch { }
        }
        if (sections.Count == 0) return Ui.Empty("", "No results", $"Nothing matched “{query}”.");
        return Scroll($"Results for “{query}”", sections.ToArray());
    }
}

/// A collection: a banner over its titles, then one shelf in the
/// collection's order that loads more as it scrolls toward the end.
sealed class CollectionPage(string id, string name) : Page
{
    const int PageSize = 40, Ahead = 15;
    static readonly (string Key, string Name)[] Sorts =
        [("", "Collection order"), ("title", "Title"), ("added", "Recently added"), ("year", "Year (newest)"), ("year_asc", "Year (oldest)"), ("rating", "Rating")];

    protected override bool HasAmbient => true;

    // Kept across rebuilds, so coming back doesn't start over.
    string? sort;
    CollectionPageData? first;
    readonly List<TitleView> entries = [];
    int total;
    bool loading, failed;
    StackPanel? row;
    ScrollViewer? rowScroll;

    protected override async Task<UIElement> Build()
    {
        var api = App.State.Api!;
        if (first == null)
        {
            first = await api.CollectionPage(id, sort, 0, PageSize);
            entries.Clear();
            Append(first);
        }
        var c = first.Collection;
        if (c.BackdropPath != null) Backdrop?.Show(c.BackdropPath);
        var title = c.Name.Length > 0 ? c.Name : name;

        var sections = new List<UIElement>();
        if (entries.Count == 0)
            sections.Add(Ui.Empty("\uE8F1", "Nothing here yet", "This collection doesn't have any titles."));
        else
            sections.Add(Cards.Shelf(title, entries.Select(Card), attach: (r, sv) =>
            {
                row = r;
                rowScroll = sv;
                sv.ViewChanged += (_, _) => Near();
                sv.SizeChanged += (_, _) => Near();
            }));
        var order = Ui.ChipMenu("\uE8CB", Sorts, sort ?? "", k =>
        {
            sort = k.Length == 0 ? null : k;
            first = null;
            Reload(quiet: true);
        });
        var meta = first.CountLabel.Length > 0 ? first.CountLabel : total == 1 ? "1 title" : $"{total} titles";
        return Cinematic("Collection", new HeroEntry(title, meta, string.IsNullOrEmpty(c.Description) ? null : c.Description),
            c.BackdropPath ?? entries.FirstOrDefault(t => t.BackdropPath != null)?.BackdropPath, [order], Scroll(sections.ToArray()));
    }

    static UIElement Card(TitleView t) => Cards.Title(t);

    void Append(CollectionPageData p)
    {
        total = p.Total;
        entries.AddRange(p.Entries);
    }

    bool Done => entries.Count >= total;

    /// Loads the next page once the row is scrolled within a few cards of its end.
    async void Near()
    {
        if (loading || failed || Done || row == null || rowScroll == null || first == null) return;
        var per = row.Children.Count == 0 ? 1 : (rowScroll.ExtentWidth / row.Children.Count);
        var lastVisible = (rowScroll.HorizontalOffset + rowScroll.ViewportWidth) / Math.Max(1, per);
        if (lastVisible < entries.Count - Ahead) return;
        loading = true;
        var target = row;
        var want = sort;
        try
        {
            var p = await App.State.Api!.CollectionPage(id, sort, entries.Count, PageSize);
            if (target != row || want != sort) return;
            var from = entries.Count;
            Append(p);
            foreach (var t in entries.Skip(from)) target.Children.Add(Card(t));
            if (p.Entries.Count == 0) total = entries.Count;
        }
        catch (Exception)
        {
            if (target != row) return;
            failed = true;
            Button? retry = null;
            retry = Ui.Button("Retry", () =>
            {
                target.Children.Remove(retry);
                failed = false;
                Near();
            }, "\uE72C");
            retry.VerticalAlignment = VerticalAlignment.Center;
            target.Children.Add(retry);
        }
        finally { loading = false; }
        Near();
    }
}

sealed class GenrePage(string genre, string? library) : Page
{
    protected override async Task<UIElement> Build()
    {
        var page = await App.State.Api!.GenreItems(genre, library);
        var g = new Grid { RowSpacing = 20, Padding = new Thickness(0, 24, 0, 0) };
        g.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        g.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star) });
        g.Children.Add(PageTitle(genre, page.Total == 1 ? "1 title" : $"{page.Total} titles"));
        var grid = Cards.PosterGrid(page.Items);
        Grid.SetRow(grid, 1);
        g.Children.Add(grid);
        return g;
    }
}
