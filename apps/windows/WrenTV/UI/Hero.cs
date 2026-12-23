using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using WrenTV.Core;

namespace WrenTV.UI;

/// What a page's banner says about a title, hub or collection. TitleKey finds
/// the logo of a title the server doesn't have yet.
sealed record HeroEntry(string Title, string Meta = "", string? Overview = null, string? Logo = null, string? TitleKey = null)
{
    public static HeroEntry Of(Item i)
    {
        var meta = new List<string>();
        if (i.Kind == "episode") meta.Add($"{i.EpisodeLabel} · {i.Title}");
        if (i.Year is { } y) meta.Add(y.ToString());
        if (!string.IsNullOrEmpty(i.ContentRating)) meta.Add(i.ContentRating!);
        if (i.Genres is { Count: > 0 } g) meta.Add(g[0]);
        if (i.RuntimeMin is > 0 and var m) meta.Add(Format.Runtime(m));
        if (i.Rating is > 0 and var r) meta.Add($"★ {r:0.0}");
        return new(i.Kind == "episode" ? i.ShowTitle ?? i.Title : i.Title, string.Join(" · ", meta), i.Overview, i.Kind == "episode" ? null : i.LogoPath);
    }

    public static HeroEntry Of(TitleView t)
    {
        if (t.Item is { } i) return Of(i);
        var meta = new List<string>();
        if (t.Year is { } y) meta.Add(y.ToString());
        meta.Add(t.MediaType == "show" ? "Series" : "Movie");
        if (t.Rating is > 0 and var r) meta.Add($"★ {r:0.0}");
        return new(t.Title, string.Join(" · ", meta), t.Overview, TitleKey: t.Key);
    }

    public static HeroEntry Of(HubCard h) => new(h.Name, h.KindLabel, h.Tagline);

    public static HeroEntry Of(WrenCollection c) =>
        new(c.Name, c.ItemCount is { } n ? n == 1 ? "1 title" : $"{n} titles" : "", string.IsNullOrEmpty(c.Description) ? null : c.Description);
}

/// The words at the top of a page, over its artwork: the title pointed at, or
/// the page's first until something is. The same on every Wren TV app.
sealed class HeroText : StackPanel
{
    static readonly Dictionary<string, string> logos = [];
    readonly string? label;
    HeroEntry? shown;

    public HeroText(string? label, HeroEntry? first)
    {
        this.label = label;
        Spacing = 10;
        Height = 250;
        MaxWidth = 620;
        Padding = new Thickness(0, 0, 0, 10);
        Margin = new Thickness(Page.Gutter, 20, Page.Gutter, 0);
        HorizontalAlignment = HorizontalAlignment.Left;
        if (first != null) Show(first);
    }

    public void Show(HeroEntry e)
    {
        if (e == shown) return;
        shown = e;
        Render();
        if (e.Logo == null && e.TitleKey is { } key && !logos.ContainsKey(key)) _ = LoadLogo(e, key);
    }

    async Task LoadLogo(HeroEntry e, string key)
    {
        if (App.State.Api is not { } api) return;
        try { logos[key] = (await api.TitleLogos([key])).GetValueOrDefault(key) ?? ""; }
        catch { return; }
        if (shown == e && logos[key].Length > 0) Render();
    }

    void Render()
    {
        if (shown is not { } e) return;
        var text = Ui.Column(10);
        text.VerticalAlignment = VerticalAlignment.Bottom;
        if (label != null)
        {
            var kicker = Ui.Text(label.ToUpperInvariant(), 12, FontWeights.Bold, Theme.EmberBrush);
            kicker.CharacterSpacing = 80;
            text.Children.Add(kicker);
        }
        if ((e.Logo ?? (e.TitleKey is { } k ? logos.GetValueOrDefault(k) : null)) is { Length: > 0 } logo)
        {
            var img = Ui.Image(App.State.Api?.ImageUrl(logo, "w500"), 800, Stretch.Uniform);
            img.MaxWidth = 310;
            img.MaxHeight = 78;
            img.HorizontalAlignment = HorizontalAlignment.Left;
            Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(img, e.Title);
            text.Children.Add(img);
        }
        else text.Children.Add(Ui.Title(e.Title, 38));
        if (e.Meta.Length > 0) text.Children.Add(Ui.Secondary(e.Meta, 14));
        if (!string.IsNullOrEmpty(e.Overview)) text.Children.Add(Ui.Text(e.Overview, 13, maxLines: 3, wrap: true));
        // Sits on the row of chips below, however many lines there are.
        Children.Clear();
        Children.Add(new Grid { Height = 240, Children = { text } });
    }
}
