using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using WrenTV.Core;

namespace WrenTV.UI;

/// The app's menu, along the top of every page and part of it.
sealed class TopMenu : Grid
{
    static AppState State => App.State;
    public const double Tall = 64;

    readonly Action<string> open;
    readonly Border fade, solid;
    readonly StackPanel tabs = new() { Orientation = Orientation.Horizontal, VerticalAlignment = VerticalAlignment.Center };
    readonly Grid row = new() { Height = Tall, VerticalAlignment = VerticalAlignment.Top };
    readonly Button account;
    List<(string Tag, string Title)> items = [];
    readonly Dictionary<string, double> widths = [];
    string? tab;
    bool searching;
    int fits = -1;

    /// Between the pages and search: what the window is dragged by.
    public Grid DragArea { get; } = new() { Background = Kit.Clear };
    public TextBox Search { get; } = new() { PlaceholderText = "Search", Width = 220, Height = 32, MinHeight = 32, FontSize = 13, CornerRadius = new CornerRadius(16), Padding = new Thickness(34, 6, 8, 0), VerticalAlignment = VerticalAlignment.Center };

    public TopMenu(Action<string> open)
    {
        this.open = open;
        Height = Tall + 34;
        VerticalAlignment = VerticalAlignment.Top;
        fade = Kit.Fades(new Border { Background = Kit.Gradient(Tokens.Background, false, (0, 0.85), (0.55, 0.5), (1, 0)), IsHitTestVisible = false });
        solid = Kit.Fades(new Border
        {
            Background = new SolidColorBrush(Tokens.Background), BorderBrush = Kit.White(0.07), BorderThickness = new Thickness(0, 0, 0, 1), Height = Tall, VerticalAlignment = VerticalAlignment.Top, Opacity = 0,
            IsHitTestVisible = false,
        });
        Children.Add(fade);
        Children.Add(solid);
        Children.Add(row);
        foreach (var w in new[] { GridLength.Auto, GridLength.Auto, new GridLength(1, GridUnitType.Star), GridLength.Auto, GridLength.Auto })
            row.ColumnDefinitions.Add(new ColumnDefinition { Width = w });
        // The window's buttons are at the end.
        row.Padding = new Thickness(Page.Gutter, 0, 158, 0);
        void Put(FrameworkElement e, int col) { SetColumn(e, col); row.Children.Add(e); }
        var brand = Kit.Named(Kit.Button(Ui.Asset("lockup.png", 27), () => open("home"), Look.Plain), "Wren TV, Home");
        brand.Margin = new Thickness(0, 0, 18, 0);
        Put(brand, 0);
        Put(tabs, 1);
        Put(DragArea, 2);
        var glass = Ui.Icon(Glyph.Search, 12, Theme.SecondaryText);
        glass.HorizontalAlignment = HorizontalAlignment.Left;
        glass.Margin = new Thickness(13, 0, 0, 0);
        glass.IsHitTestVisible = false;
        AutomationProperties.SetName(Search, "Search");
        Put(new Grid { Children = { Search, glass } }, 3);
        account = Kit.Named(Kit.Button(new Grid(), () => { }, Look.Plain), "Account");
        account.Width = account.Height = 42;
        account.Margin = new Thickness(8, 0, 0, 0);
        account.CornerRadius = new CornerRadius(21);
        account.Click += (_, _) => OpenAccount();
        Put(account, 4);
        SizeChanged += (_, _) => Fit();
        ShowFace();
    }

    public bool Solid { set { solid.Opacity = value ? 1 : 0; fade.Opacity = value ? 0 : 1; } }

    public void Update(List<(string, string)> items, string? tab, bool searching)
    {
        (this.items, this.tab, this.searching) = (items, tab, searching);
        fits = -1;
        Fit();
        ShowFace();
    }

    /// As many pages as fit, the rest under More.
    void Fit()
    {
        if (items.Count == 0 || ActualWidth == 0) return;
        var room = ActualWidth - Page.Gutter - 158 - 148 - 220 - 50 - 40;
        double Wide(string t)
        {
            if (widths.TryGetValue(t, out var w)) return w;
            var x = Ui.Text(t, 14, FontWeights.SemiBold);
            x.Measure(new(double.PositiveInfinity, double.PositiveInfinity));
            return widths[t] = x.DesiredSize.Width + 24;
        }
        var n = items.Count;
        if (items.Sum(i => Wide(i.Title)) > room)
        {
            var left = room - Wide("More") - 16;
            n = 0;
            while (n < items.Count - 1 && (left -= Wide(items[n].Title)) >= 0) n++;
            n = Math.Max(n, 2);
        }
        if (n == fits) return;
        fits = n;
        tabs.Children.Clear();
        foreach (var (tag, title) in items.Take(n)) tabs.Children.Add(Tab(title, !searching && tag == tab, () => open(tag)));
        if (n >= items.Count) return;
        var rest = items.Skip(n).ToList();
        Button more = null!;
        more = Tab("More", !searching && rest.Any(i => i.Tag == tab), () => Menu.Toggle(more, () => rest.Select(i => (UIElement)Menu.Row(i.Title, () => open(i.Tag), selected: i.Tag == tab))), true);
        tabs.Children.Add(more);
    }

    static Button Tab(string title, bool on, Action click, bool chevron = false)
    {
        // Sized as if chosen, so choosing doesn't nudge the others.
        var sizer = Ui.Text(title, 14, FontWeights.SemiBold);
        sizer.Opacity = 0;
        var words = Ui.Text(title, 14, on ? FontWeights.SemiBold : FontWeights.Medium);
        words.HorizontalAlignment = HorizontalAlignment.Center;
        var name = new Grid { Children = { sizer, words }, VerticalAlignment = VerticalAlignment.Center };
        var inside = Ui.Row(5, name);
        if (chevron) inside.Children.Add(Ui.Icon(Glyph.Down, 9));
        inside.Opacity = on ? 1 : 0.72;
        Kit.Fades(inside, 150);
        var g = new Grid { Height = 38 };
        g.Children.Add(inside);
        g.Children.Add(new Border { Height = 2, CornerRadius = new CornerRadius(1), Background = new SolidColorBrush(Tokens.Ember), VerticalAlignment = VerticalAlignment.Bottom, Opacity = on ? 1 : 0 });
        var b = Kit.Named(Kit.Button(g, click, Look.Plain), title);
        b.Padding = new Thickness(12, 0, 12, 0);
        AutomationProperties.SetItemStatus(b, on ? "Selected" : "");
        b.OnHover(h => inside.Opacity = on || h ? 1 : 0.72);
        return b;
    }

    // The account

    public void ShowFace()
    {
        var g = new Grid { Width = 42, Height = 42 };
        var face = Faces.Viewer(34);
        face.HorizontalAlignment = HorizontalAlignment.Center;
        face.VerticalAlignment = VerticalAlignment.Center;
        g.Children.Add(face);
        if (Menu.Over(account)) g.Children.Add(new Ellipse { Stroke = Kit.Cream(1), StrokeThickness = 2 });
        // Something is downloading.
        if (State.Downloads.Items.Any(x => x.Active))
            g.Children.Add(new Ellipse { Width = 11, Height = 11, Fill = Kit.Cream(1), Stroke = new SolidColorBrush(Tokens.Background), StrokeThickness = 2, HorizontalAlignment = HorizontalAlignment.Right, VerticalAlignment = VerticalAlignment.Top, Margin = new Thickness(0, 3, 3, 0) });
        account.Content = g;
    }

    string part = "";
    UserPrefs? prefs;

    void OpenAccount()
    {
        part = "";
        prefs = null;
        Menu.Toggle(account, Lines, minWidth: 286, closed: ShowFace);
        ShowFace();
        App.OnUi(async () =>
        {
            if (State.Api is not { } api) return;
            var had = State.Profiles.List.Count;
            try { prefs = await api.Prefs(); } catch { }
            await State.RefreshProfiles();
            Menu.Refresh(account);
        });
    }

    IEnumerable<UIElement> Lines()
    {
        void Go(string p) { part = p; Menu.Refresh(account); }
        if (part == "size")
        {
            yield return Menu.Row("Poster size", () => Go(""), glyph: Glyph.Left, keepsOpen: true);
            yield return Menu.Divider();
            var now = PosterSize.Now;
            foreach (var (id, name) in PosterSize.All)
                yield return Menu.Row(name, () => PosterSize.Set(id), selected: now == id);
            yield break;
        }
        if (part == "subs")
        {
            yield return Menu.Row("Subtitles", () => Go(""), glyph: Glyph.Left, keepsOpen: true);
            yield return Menu.Divider();
            foreach (var (code, name) in Languages.Sorted.Prepend(("", "Off")))
                yield return Menu.Row(name, () => Save(p => p.SubtitleLanguage = code), selected: (prefs?.SubtitleLanguage ?? "") == code);
            yield break;
        }
        var who = Ui.Column(1, Ui.Title(State.ViewerName, 17), Ui.Secondary(Role(), 12.5));
        who.VerticalAlignment = VerticalAlignment.Center;
        var head = Kit.Columns(12, (Faces.Viewer(50), false), (who, true));
        head.Margin = new Thickness(8, 8, 8, 6);
        head.MaxWidth = 274;
        yield return head;
        yield return Menu.Divider();
        if (State.Profiles.List.Count > 0)
        {
            if (State.Profiles.List.Count > 1 || State.Profiles.CanManage)
            {
                yield return Faces.SwitchRow();
                yield return Menu.Divider();
            }
            if (State.Profile is { Kids: false } me)
            {
                yield return Menu.Row(me.Main ? "Manage profiles" : "Edit my profile", () => State.Profiles.Page = me.Main ? new(ProfileAsk.Manage) : new(ProfileAsk.Edit, me.Id), glyph: Glyph.Edit);
                yield return Menu.Divider();
            }
        }
        yield return Menu.Row("Watchlist", () => open("watchlist"), glyph: Glyph.Bookmark);
        if (State.Downloads.Items.Count > 0 || State.Limits?.CanDownload == true)
        {
            var n = State.Downloads.Items.Count(x => x.Active);
            yield return Menu.Row("Downloads", () => open("downloads"), glyph: Glyph.Download, trailing: n > 0 ? $"{n} now" : null);
        }
        // What a kids' profile goes without.
        if (State.IsKids) yield break;
        yield return Menu.Row("Settings", () => open("settings"), glyph: Glyph.Settings);
        yield return Menu.Divider();
        yield return Menu.Row("Poster size", () => Go("size"), glyph: Glyph.Grid, trailing: PosterSize.All.First(x => x.Id == PosterSize.Now).Name + "  ›", keepsOpen: true);
        yield return Menu.Row("Subtitles", () => Go("subs"), glyph: Glyph.Captions,
            trailing: prefs == null ? "›" : (string.IsNullOrEmpty(prefs.SubtitleLanguage) ? "Off" : Languages.Name(prefs.SubtitleLanguage)) + "  ›", keepsOpen: true);
        yield return Menu.Divider();
        yield return Menu.Heading("Server");
        var server = Kit.Columns(8, (Ui.Column(1, Ui.Text(State.Server?.Name ?? "", 13.5, FontWeights.Medium), Ui.Secondary("Connected", 12)), true),
            (Ui.Icon(Glyph.Check, 12, Theme.EmberBrush), false));
        server.Margin = new Thickness(10, 6, 10, 6);
        server.MaxWidth = 274;
        yield return server;
        if (State.Account != null) yield return Menu.Row("Switch server", State.SwitchServer, glyph: Glyph.Server);
        if (State.IsAdmin && State.Api is { } api) yield return Menu.Row("Manage server", () => Ui.Open(api.BaseUrl), glyph: Glyph.OpenOut);
        yield return Menu.Divider();
        yield return Menu.Row("Sign out", State.SignOut, glyph: Glyph.SignOut);
        var app = Ui.Text("Wren TV for Windows", 11.5, color: Theme.TertiaryText);
        app.Margin = new Thickness(10, 8, 10, 5);
        yield return app;
    }

    static string Role()
    {
        if (State.User is not { } u) return "";
        var role = u.Role == "owner" ? "Owner" : State.IsAdmin ? "Admin" : null;
        if (State.Profile is not { } p) return role ?? "Member";
        if (p.Kids) return "Kids’ profile";
        return (p.Main ? "Main profile" : "Profile") + (role == null ? "" : " · " + role);
    }

    void Save(Action<UserPrefs> change)
    {
        if (prefs is not { } p || State.Api is not { } api) return;
        change(p);
        Do.Try(async () => await api.SetPrefs(p));
    }
}

/// How big posters and tiles are: the same on every device of the account.
static class PosterSize
{
    public const string Key = "posterSize";
    public static readonly (string Id, string Name)[] All = [("small", "Small"), ("medium", "Medium"), ("large", "Large")];
    public static string Now => Store.GetString(Key) switch { "small" => "small", "large" => "large", _ => "medium" };
    public static double Scale => Now switch { "small" => 0.85, "large" => 1.25, _ => 1 };
    public static double Width(double w) => Math.Round(w * Scale);

    public static void Set(string id)
    {
        if (id == Now) return;
        Store.Set(Key, id == "medium" ? null : id);
        App.State.Bump();
        if (App.State.Api is { } api) Do.Try(() => api.SetPosterSize(id));
    }
}
