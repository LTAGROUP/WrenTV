using System.Numerics;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using WrenTV.Core;

namespace WrenTV.UI;

/*
 * Home, Movies, TV Shows, libraries and hubs are built from the server's
 * layout rows, the same rows every Wren TV shows, under a hero.
 */

/// A page made of the server's layout rows. Servers from before layouts
/// answer 404 and get fallback instead. all opens everything behind the rows.
sealed class RowsPage(string scope, string title, Func<Page> fallback, Func<Page>? all = null) : Page
{
    /// Rows per request; the rest load as the page scrolls.
    const int PageRows = 6;
    bool IsHome => scope == "home";
    /// How many rows were showing, so a refresh keeps them and the page doesn't jump.
    int shown;
    readonly HomeHero slides = new();
    Page? old;

    protected override async Task<UIElement> Build()
    {
        if (old != null) { old.Reload(quiet: true); return Take(old); }
        var api = State.Api!;
        LayoutResponse layout;
        try { layout = await api.Layout(scope, limit: Math.Max(PageRows, shown)); }
        catch (WrenTVException e) when (e.Status == 404) { old = fallback(); return Take(old); }
        shown = layout.Rows.Count;
        var col = new StackPanel { Spacing = 34, Padding = new Thickness(0, 10, 0, 40) };
        var genres = all == null ? null : layout.Rows.FirstOrDefault(r => r.Id.StartsWith("category:genres:"));
        var rows = layout.Rows.Where(r => r != genres).ToList();
        var start = rows.FirstOrDefault()?.Id == "continue" ? 1 : 0;
        foreach (var e in LayoutRows.Make(rows.Take(start))) col.Children.Add(e);
        if (all != null) col.Children.Add(Browse(genres?.Hubs ?? [], Posters(layout.Rows)));
        foreach (var e in LayoutRows.Make(rows.Skip(start))) col.Children.Add(e);
        if (layout.Rows.Count == 0)
            col.Children.Add(Empty(Glyph.Movie, "Nothing here yet", State.IsAdmin ? "Add a library in the server’s web console." : "Ask the server owner to share a library."));

        ScrollViewer scroll;
        if (IsHome)
        {
            var picks = Slides(layout.Rows);
            slides.Set(picks);
            Hero = null;
            if (picks.Count > 0) scroll = UnderHero(slides, col);
            else { col.Padding = new Thickness(0, Top, 0, 40); scroll = Scroller(col); }
            top = picks.Count > 0;
        }
        else
        {
            Hero ??= new Hero(title);
            Hero.Set(First(layout.Rows) ?? new HeroEntry(scope, title));
            scroll = UnderHero(Hero, col);
        }

        // The next rows load as the last ones scroll into view.
        var next = layout.NextOffset;
        var have = layout.Rows.Select(r => r.Id).ToHashSet();
        var spinner = Kit.Spinner(28);
        if (next != null) col.Children.Add(spinner);
        var loading = false;
        async void More()
        {
            if (loading || next is not { } offset || scroll.VerticalOffset < scroll.ScrollableHeight - 900) return;
            loading = true;
            try
            {
                var more = await api.Layout(scope, offset, PageRows);
                var fresh = more.Rows.Where(r => have.Add(r.Id)).ToList();
                var at = col.Children.IndexOf(spinner);
                foreach (var e in LayoutRows.Make(fresh)) col.Children.Insert(at++, e);
                shown += fresh.Count;
                next = more.NextOffset;
            }
            catch { next = null; }
            if (next == null) col.Children.Remove(spinner);
            loading = false;
            scroll.UpdateLayout();
            More();
        }
        scroll.ViewChanged += (_, _) => More();
        scroll.Loaded += (_, _) => More();
        return scroll;
    }

    bool top;
    protected override double ClearFor => top || Hero != null ? 200 : 8;

    static Page Take(Page p) { (p.Parent as Panel)?.Children.Remove(p); return p; }

    /// Home opens on what's being watched, then what's trending.
    static List<HeroEntry> Slides(List<LayoutRow> rows)
    {
        var list = new List<HeroEntry>();
        if (rows.FirstOrDefault(r => r.Id == "continue")?.Items?.FirstOrDefault(i => i.BackdropPath != null) is { } c) list.Add(HeroEntry.Of(c));
        var titled = rows.FirstOrDefault(r => r.Id == "trending") ?? rows.FirstOrDefault(r => r.Titles?.Count > 2);
        var picks = (titled?.Titles ?? []).Where(t => t.BackdropPath != null).Select(HeroEntry.Of).ToList();
        if (picks.Count == 0) picks = rows.Where(r => r.Id != "continue").SelectMany(r => r.Items ?? []).Where(i => i.BackdropPath != null).Select(HeroEntry.Of).ToList();
        foreach (var e in picks) if (list.Count < 6 && list.All(x => x.Title != e.Title)) list.Add(e);
        return list;
    }

    /// Until something is pointed at, the hero shows the page's first title.
    static HeroEntry? First(List<LayoutRow> rows)
    {
        foreach (var r in rows.Where(r => r.Id != "continue"))
        {
            if (r.Titles?.FirstOrDefault(t => t.BackdropPath != null) is { } t) return HeroEntry.Of(t);
            if (r.Items?.FirstOrDefault(i => i.BackdropPath != null) is { } i) return HeroEntry.Of(i);
        }
        return rows.FirstOrDefault()?.Items?.FirstOrDefault() is { } x ? HeroEntry.Of(x) : null;
    }

    /// A few posters from the page, for the tile that opens everything.
    static List<string> Posters(List<LayoutRow> rows) => rows.Where(r => r.Id != "continue")
        .SelectMany(r => (r.Titles ?? []).Select(t => t.PosterPath).Concat((r.Items ?? []).Select(i => i.PosterPath))).OfType<string>().Distinct().Take(5).ToList();

    /// Everything, then each genre.
    FrameworkElement Browse(List<HubCard> genres, List<string> posters)
    {
        var label = scope switch { "movies" => "All Movies", "shows" => "All TV Shows", _ => $"All of {title}" };
        UIElement All()
        {
            var fan = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6, HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center };
            for (var i = 0; i < posters.Count; i++)
                fan.Children.Add(new Border { Width = 58, Height = 87, CornerRadius = new CornerRadius(6), Child = Cards.Picture(posters[i], "w185", 120), Margin = new Thickness(0, i % 2 == 1 ? 44 : 0, 0, 0) });
            // Taller than the tile, which cuts them off.
            var hold = new Grid { Margin = new Thickness(-20, -40, -20, -40), Children = { fan }, Rotation = -8, CenterPoint = new Vector3(150, 96, 0) };
            var more = Ui.Icon(Glyph.Right, 13);
            if (Kit.Moves) more.TranslationTransition = new Vector3Transition();
            var words = Kit.Columns(6, (Ui.Title(label, 16), true), (more, false));
            words.VerticalAlignment = VerticalAlignment.Bottom;
            words.Margin = new Thickness(14, 0, 14, 11);
            var tile = Cards.Lifted(new Grid { Children = { hold, new Border { Background = Kit.Gradient(Tokens.Background, false, (0, 0.25), (1, 0.9)) }, words } }, 260, 112, 12,
                on => more.Translation = new Vector3(on ? 3 : 0, 0, 0));
            var b = Kit.Named(Kit.Button(tile, () => App.Shell?.Push(all!()), Look.Plain), label);
            b.VerticalAlignment = VerticalAlignment.Top;
            return b;
        }
        return Cards.Shelf("Browse", new Func<UIElement>[] { All }.Concat(genres.Select(h => (Func<UIElement>)(() => Cards.Hub(h)))));
    }
}

/// The server's rows, each drawn the way its kind asks.
static class LayoutRows
{
    public static IEnumerable<UIElement> Make(IEnumerable<LayoutRow> rows)
    {
        foreach (var r in rows)
        {
            var cards = new List<Func<UIElement>>();
            var items = (r.Items ?? []).DistinctBy(i => i.Id);
            switch (r.Kind)
            {
                case "landscape": cards.AddRange(items.Select(i => (Func<UIElement>)(() => Cards.Wide(i, continuing: r.Id == "continue")))); break;
                case "hubs": cards.AddRange((r.Hubs ?? []).DistinctBy(h => h.Id).Select(h => (Func<UIElement>)(() => Cards.Hub(h, r.Style == "logos")))); break;
                case "titles": cards.AddRange((r.Titles ?? []).DistinctBy(t => t.Key).Select((t, n) => (Func<UIElement>)(() => Cards.Title(t, r.Ranked && n < 10 ? n + 1 : null)))); break;
                default:
                    cards.AddRange(items.Select(i => (Func<UIElement>)(() => Cards.Poster(i, onWatchlist: r.Id == "watchlist"))));
                    cards.AddRange((r.Missing ?? []).DistinctBy(t => t.Key).Select(t => (Func<UIElement>)(() => Cards.Title(t))));
                    break;
            }
            if (cards.Count == 0) continue;
            // A collection's or hub's row leads to the rest of it.
            if (r.Collection is { } c && r.More) cards.Add(() => Cards.More("View all", () => App.Shell?.Push(new CollectionPage(c))));
            else if (r.HubId is { } hub) cards.Add(() => Cards.More($"Open {r.Title}", () => App.Shell?.Push(new HubPage(hub, r.Title))));
            yield return Cards.Shelf(r.Title, cards, r.Subtitle, r.Collection is { } open ? () => App.Shell?.Push(new CollectionPage(open)) : null);
        }
    }
}

/// A hub: a genre, a streaming service or an admin's own, as shelves.
sealed class HubPage(string id, string name) : Page
{
    protected override async Task<UIElement> Build()
    {
        var page = await State.Api!.Hub(id);
        var hub = page.Hub;
        if (hub.Name.Length == 0) hub.Name = name;
        var col = new StackPanel { Spacing = 34, Padding = new Thickness(0, 10, 0, 40) };
        foreach (var e in LayoutRows.Make(page.Rows)) col.Children.Add(e);
        if (page.Rows.Count == 0) col.Children.Add(Empty(Glyph.Movie, "Nothing here yet", "None of this hub’s shelves found any titles."));
        Hero ??= new Hero(hub.KindLabel);
        Hero.Set(HeroEntry.Of(hub));
        return UnderHero(Hero, col);
    }
}

/// The pages whose rows can be chosen, laid out like the other settings.
sealed class LayoutsPage : Page
{
    protected override Task<UIElement> Build()
    {
        UIElement Row(string title, string glyph, string scope)
        {
            var g = Kit.Columns(12, (Ui.Icon(glyph, 17, new SolidColorBrush(Tokens.Ember)), false), (Ui.Text(title, 14, FontWeights.Medium), true), (Ui.Icon(Glyph.Right, 11, Theme.SecondaryText), false));
            foreach (var c in g.Children) ((FrameworkElement)c).VerticalAlignment = VerticalAlignment.Center;
            g.MinHeight = 34;
            g.Background = Kit.Clear;
            return Kit.Named(Kit.Wide(Kit.Button(g, () => App.Shell?.Push(new LayoutEditorPage(scope, title)), Look.Plain)), title);
        }
        var pages = new List<UIElement> { Row("Home", Glyph.Home, "home") };
        if (State.CanStream) { pages.Add(Row("Movies", Glyph.Movie, "movies")); pages.Add(Row("TV Shows", Glyph.Tv, "shows")); }
        var col = Narrow(780, Kit.Section("Pages", null, "Choose the rows each page shows, and their order. Saved to your account, so it applies on every device.", [.. pages]));
        if (State.Libraries.Count > 0)
            col.Children.Add(Kit.Section("Libraries", null, null, [.. State.Libraries.Select(l => Row(l.Name, l.Type == "shows" ? Glyph.Tv : Glyph.Movie, "library:" + l.Id))]));
        return Task.FromResult<UIElement>(Scroll("Page layouts", col));
    }
}

/// One page's rows: reorder, hide, remove, add more. The default for everyone
/// is set in the server's web console.
sealed class LayoutEditorPage(string scope, string title) : Page
{
    public override bool ReloadsOnRefresh => false;
    LayoutConfig? config;

    protected override async Task<UIElement> Build()
    {
        var api = State.Api!;
        var c = config ??= await api.LayoutConfig(scope, false);
        var controls = new List<UIElement>();
        var have = c.Entries.Select(e => e.Key).ToHashSet();
        var options = c.Options.Where(o => !have.Contains(o.Key)).ToList();
        if (options.Count > 0)
        {
            Button add = null!;
            add = Kit.Chip("Add a row", false, () => Menu.Toggle(add, () => options.Select(o => (UIElement)Menu.Row(string.IsNullOrEmpty(o.Title) ? o.Ref : o.Title, () => { c.Entries.Add(o); Save(); }, o.Detail)), minWidth: 260), Glyph.Add);
            controls.Add(add);
        }
        if (c.Custom)
            controls.Add(Kit.Chip("Use the default", false, () => Do.Try(async () =>
            {
                await api.ResetLayout(scope, false);
                config = null;
                State.Bump();
                Reload(quiet: true);
            }), Glyph.Undo));
        var footer = c.Custom ? "Your own layout, on every device."
            : c.HasDefault ? "Showing the server’s default. Changing anything makes it your own." : "Showing Wren TV’s built-in layout. Changing anything makes it your own.";
        var rows = c.Entries.Select(Row).ToArray();
        return Scroll((string?)null, Header($"{title} layout", null, [.. controls]),
            Narrow(780, Kit.Section("Rows", c.Entries.Count.ToString(), footer, rows.Length > 0 ? rows : [Ui.Secondary("No rows. Add one to fill the page.")])));
    }

    UIElement Row(LayoutEntry e, int i)
    {
        var c = config!;
        void Move(int to) { c.Entries.RemoveAt(i); c.Entries.Insert(to, e); Save(); }
        var up = Kit.Round(Glyph.MoveUp, "Move up", () => Move(i - 1), 30);
        var down = Kit.Round(Glyph.MoveDown, "Move down", () => Move(i + 1), 30);
        up.IsEnabled = i > 0;
        down.IsEnabled = i < c.Entries.Count - 1;
        var row = Kit.Setting(string.IsNullOrEmpty(e.Title) ? e.Ref : e.Title, e.Detail, Ui.Row(6, up, down,
            Kit.Round(e.Hidden ? Glyph.Hide : Glyph.Eye, e.Hidden ? "Show" : "Hide", () => { e.Hidden = !e.Hidden; Save(); }, 30),
            Kit.Round(Glyph.Remove, "Remove", () => { c.Entries.RemoveAt(i); Save(); }, 30)));
        row.Opacity = e.Hidden ? 0.55 : 1;
        return row;
    }

    /// Shown at once; the server catches up behind it.
    void Save()
    {
        if (config is not { } c || State.Api is not { } api) return;
        c.Custom = true;
        Reload(quiet: true);
        Do.Try(async () =>
        {
            try { await api.SetLayout(scope, false, c.Entries); State.Bump(); }
            catch { config = null; Reload(quiet: true); throw; }
        });
    }
}
