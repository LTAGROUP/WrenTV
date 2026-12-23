using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Media;
using WrenTV.Core;

namespace WrenTV.UI;

/// A library's titles in a grid, with sort, genre and unwatched filters, plus
/// its collections and genres.
sealed class LibraryPage(Library library) : Page
{
    static readonly (string Key, string Name)[] Sorts =
    [
        ("title", "Title"), ("added", "Recently added"), ("year", "Year (newest)"), ("year_asc", "Year (oldest)"), ("rating", "Rating"),
    ];

    string tab = "titles";
    string sort = Store.GetString("librarySort") ?? "title";
    string? genre;
    bool unwatched;
    List<GenreCount>? genres;
    string filter = "";
    List<Item> all = [];
    GridView? grid;

    List<Item> Filtered => filter.Length == 0 ? all : all.Where(i => i.Title.Contains(filter, StringComparison.OrdinalIgnoreCase)).ToList();

    protected override async Task<UIElement> Build()
    {
        var api = App.State.Api!;
        genres ??= await api.Genres(library.Id).ContinueWith(t => t.IsCompletedSuccessfully ? t.Result : []);
        var g = new Grid { RowSpacing = 16, Padding = new Thickness(0, 24, 0, 0) };
        g.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        g.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        g.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star) });

        UIElement content;
        string subtitle;
        switch (tab)
        {
            case "collections":
            {
                var cols = await api.Collections(library.Id);
                subtitle = cols.Count == 1 ? "1 collection" : $"{cols.Count} collections";
                content = cols.Count == 0
                    ? Ui.Empty("", "No collections", "Collections from TMDB and ones you make show up here.")
                    : Cards.Tiles(cols.Select(c => Cards.Tile(c.Name, c.ItemCount is { } n ? $"{n} titles" : "", c.BackdropPath ?? c.PosterPath,
                        () => App.Shell?.Push(new CollectionPage(c.Id, c.Name)))));
                break;
            }
            case "genres":
                subtitle = genres.Count == 1 ? "1 genre" : $"{genres.Count} genres";
                content = genres.Count == 0
                    ? Ui.Empty("", "No genres", "Genres appear once titles are matched.")
                    : Cards.Tiles(genres.Select(x => Cards.Tile(x.Genre, $"{x.Count} titles", x.BackdropPath,
                        () => App.Shell?.Push(new GenrePage(x.Genre, library.Id)))));
                break;
            default:
            {
                var page = await api.Items(library.Id, sort, genre, unwatched);
                all = page.Items;
                subtitle = $"{page.Total} {(library.Type == "shows" ? "shows" : "movies")}";
                grid = all.Count == 0 ? null : Cards.PosterGrid(Filtered);
                content = grid ?? Ui.Empty(library.Glyph, genre != null || unwatched ? "Nothing matches" : "This library is empty",
                    genre != null || unwatched ? "Try a different filter." : "Titles appear here after the server scans the library's folders.");
                break;
            }
        }

        var names = Ui.Row(12, Ui.Title(library.Name, 30), Ui.Secondary(subtitle, 14));
        ((FrameworkElement)names.Children[1]).VerticalAlignment = VerticalAlignment.Center;
        g.Children.Add(Padded(names));
        var bar = Toolbar();
        Grid.SetRow(bar, 1);
        g.Children.Add(bar);
        Grid.SetRow((FrameworkElement)content, 2);
        g.Children.Add(content);
        return g;
    }

    FrameworkElement Toolbar()
    {
        var row = Ui.Row(8);
        row.Margin = new Thickness(Gutter, 0, Gutter, 0);
        foreach (var (key, name) in new[] { ("titles", library.Type == "shows" ? "TV Shows" : "Movies"), ("collections", "Collections"), ("genres", "Genres") })
            row.Children.Add(Ui.Chip(name, tab == key, () => { tab = key; Reload(); }));
        if (tab != "titles") return row;
        row.Children.Add(new AppBarSeparator());
        row.Children.Add(Ui.ChipMenu("\uE8EC", new[] { ("", "All genres") }.Concat((genres ?? []).Select(x => (x.Genre, $"{x.Genre}  ({x.Count})"))), genre ?? "",
            k => { genre = k.Length == 0 ? null : k; Reload(quiet: true); }));
        row.Children.Add(Ui.Chip("Hide watched", unwatched, () => { unwatched = !unwatched; Reload(quiet: true); }));
        row.Children.Add(Ui.ChipMenu("\uE8CB", Sorts, sort, k => { sort = k; Store.Set("librarySort", k); Reload(quiet: true); }));

        var find = new TextBox { PlaceholderText = "Filter", Width = 180, CornerRadius = new CornerRadius(16), Text = filter };
        var typing = 0;
        find.TextChanged += async (_, _) =>
        {
            var n = ++typing;
            await Task.Delay(300);
            if (n != typing) return;
            filter = find.Text.Trim();
            if (grid != null) grid.ItemsSource = Filtered;
        };
        row.Children.Add(find);

        return row;
    }
}
