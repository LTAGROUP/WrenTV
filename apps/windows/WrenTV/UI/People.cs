using System.Collections.ObjectModel;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using WrenTV.Core;

namespace WrenTV.UI;

/// What a person's page and a studio's have in common.
static class People
{
    public static string Initials(string name) => string.Concat(name.Split(' ', StringSplitOptions.RemoveEmptyEntries).Take(2).Select(w => w[0]));

    /// A studio's logo on a light tile, or its name where there's no logo.
    public static Border StudioLogo(Studio s, double width)
    {
        var g = new Grid { Width = width, Height = width / 2, Background = new SolidColorBrush(Kit.Hex("#F2F2F2")!.Value) };
        if (s.LogoPath != null)
        {
            var img = Cards.Picture(s.LogoPath, "w300", 0, Stretch.Uniform);
            img.Margin = new Thickness(width * 0.14);
            g.Children.Add(img);
        }
        else
        {
            var t = Ui.Text(s.Name, 14, FontWeights.SemiBold, Kit.Black(1), 3);
            t.TextAlignment = TextAlignment.Center;
            t.HorizontalAlignment = HorizontalAlignment.Center;
            t.VerticalAlignment = VerticalAlignment.Center;
            t.Margin = new Thickness(10);
            g.Children.Add(t);
        }
        return new Border { Child = g, CornerRadius = new CornerRadius(10) };
    }

    public static UIElement StudioTile(Studio s) =>
        Kit.Named(Kit.Button(Cards.Lifted(StudioLogo(s, 180), 180, 90), () => App.Shell?.Push(new StudioPage(s.Id, s.Name)), Look.Plain), s.Name);

    /// The picture, name, facts and words at the top.
    public static Grid Header(FrameworkElement picture, string? kicker, string name, IEnumerable<string> facts, string? about, UIElement? links, double top)
    {
        var words = Ui.Column(10);
        if (!string.IsNullOrEmpty(kicker))
        {
            var k = Ui.Text(kicker.ToUpperInvariant(), 12, FontWeights.Bold, new SolidColorBrush(Tokens.EmberText));
            k.CharacterSpacing = 80;
            words.Children.Add(k);
        }
        words.Children.Add(HeroText.Big(name, 40, 2));
        var line = string.Join("  ·  ", facts.Where(f => !string.IsNullOrWhiteSpace(f)));
        if (line.Length > 0) words.Children.Add(Ui.Secondary(line, 14, 2));
        if (!string.IsNullOrEmpty(about))
        {
            var t = Ui.Text(about, 14, color: Kit.White(0.85), maxLines: 6);
            t.LineHeight = 21;
            t.MaxWidth = 720;
            t.HorizontalAlignment = HorizontalAlignment.Left;
            t.IsTextSelectionEnabled = true;
            words.Children.Add(t);
            var open = false;
            Button more = null!;
            more = Kit.Quiet("More", () =>
            {
                open = !open;
                t.MaxLines = open ? 0 : 6;
                ((TextBlock)((StackPanel)more.Content).Children[0]).Text = open ? "Less" : "More";
            });
            more.HorizontalAlignment = HorizontalAlignment.Left;
            more.Visibility = Visibility.Collapsed;
            t.IsTextTrimmedChanged += (_, _) => { if (t.IsTextTrimmed) more.Visibility = Visibility.Visible; };
            words.Children.Add(more);
        }
        if (links != null) words.Children.Add(links);
        picture.VerticalAlignment = VerticalAlignment.Top;
        var g = Kit.Columns(24, (picture, false), (words, true));
        g.Margin = new Thickness(Page.Gutter, top, Page.Gutter, 0);
        return g;
    }
}

/// An actor or crew member over their best-known title's artwork: photo,
/// details and biography, then rows of what they're in with the role under
/// each title.
sealed class PersonPage(int id, string name) : Page
{
    readonly Ambient ambient = new();

    protected override async Task<UIElement> Build()
    {
        Behind(ambient);
        var p = await State.Api!.Person(id);
        ambient.Show(p.BackdropPath);
        UIElement inside = Ui.Title(People.Initials(name), 40);
        if (p.ProfilePath != null) inside = Cards.Picture(p.ProfilePath, "w500", 400);
        else { ((TextBlock)inside).HorizontalAlignment = HorizontalAlignment.Center; ((TextBlock)inside).VerticalAlignment = VerticalAlignment.Center; }
        var photo = Ui.Frame(inside, 180, 270, 12);
        var links = Ui.Row(14);
        if (!string.IsNullOrEmpty(p.ImdbId)) links.Children.Add(Kit.Quiet("IMDb ↗", () => Ui.Open(new Uri($"https://www.imdb.com/name/{p.ImdbId}/"))));
        links.Children.Add(Kit.Quiet("TMDB ↗", () => Ui.Open(new Uri($"https://www.themoviedb.org/person/{id}"))));
        var parts = new List<UIElement> { People.Header(photo, p.KnownFor, p.Name.Length > 0 ? p.Name : name, p.Facts.Where(f => !f.StartsWith("Known for")), p.Biography, links, 0) };
        foreach (var r in p.Rows) parts.Add(Cards.Shelf(r.Title, r.Credits.DistinctBy(t => t.Key), t => Cards.Title(t), r.Credits.Count.ToString()));
        if (p.Rows.Count == 0) parts.Add(Empty(Glyph.Movie, "No movies or shows listed", "TMDB doesn’t list anything for them."));
        return Scroll(null, [.. parts]);
    }
}

/// A studio's movies and shows over its artwork, each row loading more near
/// its end.
sealed class StudioPage(int id, string name) : Page
{
    readonly Ambient ambient = new();

    protected override async Task<UIElement> Build()
    {
        Behind(ambient);
        var api = State.Api!;
        var c = await api.Company(id);
        ambient.Show(c.BackdropPath);
        var title = c.Name.Length > 0 ? c.Name : name;
        var parts = new List<UIElement> { People.Header(People.StudioLogo(new Studio { Id = id, Name = title, LogoPath = c.LogoPath }, 240), "Studio", title, new[] { c.Headquarters, c.OriginCountry }.OfType<string>(), c.Description, null, 0) };
        foreach (var r in c.Rows.Where(r => r.Items.Count > 0))
        {
            var have = r.Items.Select(t => t.Key).ToHashSet();
            var page = 1;
            var pages = r.TotalPages;
            async Task<IEnumerable<Func<UIElement>>> More()
            {
                while (page < pages)
                {
                    var next = await api.Catalog(r.MediaType, r.Sort, null, page + 1, id);
                    (page, pages) = (next.Page, next.TotalPages);
                    var fresh = next.Items.Where(t => have.Add(t.Key)).ToList();
                    if (fresh.Count > 0) return fresh.Select(t => (Func<UIElement>)(() => Cards.Title(t)));
                }
                return [];
            }
            parts.Add(Cards.Shelf(r.Title, r.Items.DistinctBy(t => t.Key).Select(t => (Func<UIElement>)(() => Cards.Title(t))), more: More));
        }
        if (parts.Count == 1) parts.Add(Empty(Glyph.Movie, "No movies or shows listed", "TMDB doesn’t list anything from this studio."));
        return Scroll(null, [.. parts]);
    }
}
