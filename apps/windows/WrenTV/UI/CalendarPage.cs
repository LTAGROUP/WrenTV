using System.Globalization;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Windows.UI;
using WrenTV.Core;

namespace WrenTV.UI;

/// What's coming out: a month, a week or an agenda of episodes and movies,
/// with the next two weeks beside it.
sealed class CalendarPage : Page
{
    static string view = Store.GetString("calendarView") ?? "month";
    static string types = "all";
    static bool mine;

    /// The day the page is on: its month, its week, or where the agenda starts.
    DateTime at = DateTime.Today;

    static string Iso(DateTime d) => d.ToString("yyyy-MM-dd", CultureInfo.InvariantCulture);
    static DateTime Day(string s) => DateTime.TryParseExact(s, "yyyy-MM-dd", CultureInfo.InvariantCulture, DateTimeStyles.None, out var d) ? d : DateTime.Today;
    static string? ArtOf(CalendarEntry e) => e.Still ?? e.Backdrop ?? e.Poster;

    /// The first day of date's week, by the locale's first weekday.
    static DateTime WeekStart(DateTime date)
    {
        var first = CultureInfo.CurrentCulture.DateTimeFormat.FirstDayOfWeek;
        return date.Date.AddDays(-(((int)date.DayOfWeek - (int)first + 7) % 7));
    }

    static string DayName(DateTime d) => (d.Date - DateTime.Today).Days switch
    {
        0 => "Today",
        1 => "Tomorrow",
        -1 => "Yesterday",
        _ => d.ToString("dddd"),
    };

    static Color StateColor(CalendarEntry e) => e.State switch
    {
        "available" => Tokens.Good,
        "today" => Tokens.Ember,
        "unavailable" => Tokens.Warn,
        _ => Tokens.Info,
    };

    protected override async Task<UIElement> Build()
    {
        var api = State.Api!;
        var (start, count) = view switch
        {
            "month" => (WeekStart(new DateTime(at.Year, at.Month, 1)), 42),
            "week" => (WeekStart(at), 7),
            _ => (at.Date, 35),
        };
        var days = Enumerable.Range(0, count).Select(i => start.AddDays(i)).ToList();
        var span = api.Calendar(Iso(days[0]), Iso(days[^1]), types);
        var soon = api.Calendar(Iso(DateTime.Today), Iso(DateTime.Today.AddDays(14)), types);
        var by = Kept(await span).GroupBy(e => e.Date).ToDictionary(g => g.Key, g => g.ToList());
        List<CalendarEntry> next = [];
        try { next = Kept(await soon); } catch { }
        Art(next.Select(ArtOf).FirstOrDefault(a => a != null));

        var chips = new Flow { Gap = 8, RowGap = 8 };
        void View(string id, string name) => chips.Children.Add(Kit.Chip(name, view == id, () =>
        {
            view = id;
            Store.Set("calendarView", id);
            Reload(quiet: true);
        }));
        void Line() => chips.Children.Add(new Border { Width = 1, Height = 20, Background = Kit.White(0.14), Margin = new Thickness(4, 6, 4, 6) });
        View("month", "Month");
        View("week", "Week");
        View("agenda", "Agenda");
        Line();
        chips.Children.Add(Kit.Chip("Everything", !mine, () => { mine = false; Reload(quiet: true); }));
        chips.Children.Add(Kit.Chip("My shows", mine, () => { mine = true; Reload(quiet: true); }));
        chips.Children.Add(Kit.Pick(Glyph.Filter, [("all", "TV and movies"), ("tv", "TV"), ("movies", "Movies")], types, k => { types = k; Reload(quiet: true); }));

        var name = Ui.Title(view == "month" ? at.ToString("MMMM yyyy") : $"{days[0]:MMM d} – {days[^1]:MMM d}", 20);
        name.VerticalAlignment = VerticalAlignment.Center;
        var arrows = Ui.Row(6);
        if (at.Date != DateTime.Today) arrows.Children.Add(Kit.Chip("Today", false, () => { at = DateTime.Today; Reload(quiet: true); }));
        arrows.Children.Add(Kit.Round(Glyph.Left, "Earlier", () => Move(-1), 34));
        arrows.Children.Add(Kit.Round(Glyph.Right, "Later", () => Move(1), 34));

        var body = view switch { "month" => Month(days, by), "week" => Week(days, by), _ => Agenda(days, by) };
        var main = new StackPanel { Spacing = 16, Padding = new Thickness(Gutter, Top, Gutter, 32) };
        foreach (var e in new UIElement[] { Ui.Title("Calendar", 34), chips, Kit.Columns(12, (name, true), (arrows, false)), body }) main.Children.Add(e);

        var side = UpNext(next.Where(e => !e.Watched).Take(14).ToList());
        var g = new Grid { ColumnDefinitions = { new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) }, new ColumnDefinition { Width = new GridLength(320) } } };
        Grid.SetColumn(side, 1);
        var scroll = Scroller(main);
        WatchPart(scroll);
        g.Children.Add(scroll);
        g.Children.Add(side);
        return g;
    }

    static List<CalendarEntry> Kept(CalendarResponse c) => c.All.Where(e => !mine || e.IsMine).ToList();

    void Move(int n)
    {
        at = view switch { "month" => new DateTime(at.Year, at.Month, 1).AddMonths(n), "week" => at.AddDays(7 * n), _ => at.AddDays(14 * n) };
        Reload(quiet: true);
    }

    static void Open(CalendarEntry e)
    {
        if ((e.ItemId ?? e.Show?.Id) is { } id) Do.Open(id);
        else if (e.TmdbId > 0)
            Do.Open(new TitleView { TmdbId = e.TmdbId, MediaType = e.IsMovie ? "movie" : "show", Title = e.Name, Overview = e.Overview, PosterPath = e.Poster, BackdropPath = e.Backdrop });
    }

    /// Opens what the entry is about.
    static Button Link(FrameworkElement content, CalendarEntry e, double radius = 0)
    {
        if (radius > 0) content = new Border { Child = content, Background = new SolidColorBrush(Tokens.Panel), CornerRadius = new CornerRadius(radius) };
        var b = Kit.Named(Kit.Wide(Kit.Button(content, () => { Overlay.Close(); Open(e); }, Look.Plain, $"{e.Name}\n{e.Detail}\n{e.StateLabel}")), $"{e.Name}, {e.Detail}, {e.StateLabel}");
        if (e.Watched) b.Opacity = 0.55;
        return b;
    }

    static Border Dot(CalendarEntry e, double size = 8) => new()
    {
        Width = size, Height = size, CornerRadius = new CornerRadius(size / 2), Background = new SolidColorBrush(StateColor(e)), VerticalAlignment = VerticalAlignment.Center,
    };

    static StackPanel Standing(CalendarEntry e, double size = 12) => Ui.Row(6, Dot(e, size > 11 ? 8 : 6), Ui.Secondary(e.StateLabel, size));

    static StackPanel DayHead(DateTime d)
    {
        var name = Ui.Title(DayName(d), 20);
        if (d == DateTime.Today) name.Foreground = Theme.EmberBrush;
        var date = Ui.Secondary(d.ToString("MMMM d"), 14);
        date.VerticalAlignment = VerticalAlignment.Bottom;
        date.Margin = new Thickness(0, 0, 0, 1);
        return Ui.Row(8, name, date);
    }

    // Month

    FrameworkElement Month(List<DateTime> days, Dictionary<string, List<CalendarEntry>> by)
    {
        var g = new Grid { ColumnSpacing = 6, RowSpacing = 6 };
        g.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        for (var c = 0; c < 7; c++)
        {
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            var name = Ui.Secondary(days[c].ToString("ddd"), 12);
            Grid.SetColumn(name, c);
            g.Children.Add(name);
        }
        for (var r = 0; r < 6; r++) g.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto, MinHeight = 112 });
        for (var i = 0; i < days.Count; i++)
        {
            var cell = Cell(days[i], by.GetValueOrDefault(Iso(days[i])) ?? []);
            Grid.SetColumn(cell, i % 7);
            Grid.SetRow(cell, i / 7 + 1);
            g.Children.Add(cell);
        }
        return g;
    }

    /// The first release's art, with everything out that day over it.
    Border Cell(DateTime d, List<CalendarEntry> list)
    {
        var today = d == DateTime.Today;
        var number = Ui.Text(d.Day == 1 ? d.ToString("MMM d") : d.Day.ToString(), 14, FontWeights.SemiBold, today ? Theme.EmberBrush : null);
        var lines = Ui.Column(3);
        lines.VerticalAlignment = VerticalAlignment.Bottom;
        lines.Margin = new Thickness(0, 42, 0, 0);
        var show = list.Count > 3 ? 2 : list.Count;
        foreach (var e in list.Take(show))
        {
            var line = Kit.Columns(6, (Dot(e, 7), false), (Ui.Text(e.Name, 12), true));
            line.Background = Kit.Clear;
            lines.Children.Add(Link(line, e));
        }
        if (list.Count > show)
        {
            var more = Ui.Secondary($"+{list.Count - show} more", 11);
            more.Margin = new Thickness(13, 0, 0, 0);
            var b = Kit.Button(more, () => Everything(d, list), Look.Plain);
            b.HorizontalAlignment = HorizontalAlignment.Left;
            lines.Children.Add(b);
        }
        var g = new Grid();
        if (list.Select(ArtOf).FirstOrDefault(a => a != null) is { } art)
        {
            // It fills the day without making it any taller.
            var hold = new Canvas { Opacity = 0.55 };
            var img = Cards.Picture(art, "w300", 300);
            hold.Children.Add(img);
            hold.SizeChanged += (_, e) => (img.Width, img.Height) = (e.NewSize.Width, e.NewSize.Height);
            g.Children.Add(hold);
            g.Children.Add(new Border { Background = Kit.Gradient(Tokens.Background, false, (0, 0.25), (0.75, 0.95)) });
        }
        g.Children.Add(new Grid { Padding = new Thickness(8), Children = { number, lines } });
        g.Children.Add(new Border { CornerRadius = new CornerRadius(10), BorderThickness = new Thickness(1), BorderBrush = today ? Theme.EmberBrush : Kit.Clear, IsHitTestVisible = false });
        return new Border { Child = g, CornerRadius = new CornerRadius(10), Background = Kit.Cream(0.04), Opacity = d.Month != at.Month ? 0.45 : 1 };
    }

    static void Everything(DateTime d, List<CalendarEntry> list)
    {
        var col = Ui.Column(8, DayHead(d));
        foreach (var e in list) col.Children.Add(EntryRow(e));
        Overlay.Sheet(new ScrollViewer { Content = col, MaxHeight = 460 }, 460);
    }

    // Week

    static FrameworkElement Week(List<DateTime> days, Dictionary<string, List<CalendarEntry>> by)
    {
        var g = new Grid { ColumnSpacing = 10 };
        for (var i = 0; i < 7; i++)
        {
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            var d = days[i];
            var number = Ui.Title(d.Day.ToString(), 24);
            if (d == DateTime.Today) number.Foreground = Theme.EmberBrush;
            var col = Ui.Column(10, Ui.Column(0, Ui.Secondary(d.ToString("ddd"), 12), number));
            var list = by.GetValueOrDefault(Iso(d)) ?? [];
            foreach (var e in list)
            {
                var art = new Border { CornerRadius = new CornerRadius(7), Background = new SolidColorBrush(Tokens.Raised), Child = Cards.Picture(ArtOf(e), "w300", 300), Height = 80 };
                art.SizeChanged += (_, a) => { var h = Math.Round(a.NewSize.Width * 9 / 16); if (Math.Abs(art.Height - h) > 1) art.Height = h; };
                var tile = Ui.Column(4, art, Ui.Text(e.Name, 12, FontWeights.SemiBold, maxLines: 2), Ui.Secondary(e.Detail, 11), Standing(e, 11));
                tile.Padding = new Thickness(6);
                col.Children.Add(Link(tile, e, 10));
            }
            if (list.Count == 0) col.Children.Add(Ui.Text("Nothing out", 12, color: Theme.TertiaryText));
            Grid.SetColumn(col, i);
            g.Children.Add(col);
        }
        return g;
    }

    // Agenda

    static FrameworkElement Agenda(List<DateTime> days, Dictionary<string, List<CalendarEntry>> by)
    {
        var col = Ui.Column(24);
        foreach (var d in days)
        {
            var list = by.GetValueOrDefault(Iso(d)) ?? [];
            if (list.Count == 0) continue;
            var day = Ui.Column(8, DayHead(d));
            foreach (var e in list) day.Children.Add(EntryRow(e));
            col.Children.Add(day);
        }
        return col.Children.Count > 0 ? col : Empty(Glyph.Calendar, "Nothing coming up here", "Try a later date, or show more kinds of release.");
    }

    static Button EntryRow(CalendarEntry e)
    {
        var line = Standing(e);
        foreach (var b in e.BadgeLabels) line.Children.Add(Ui.Badge(b));
        var text = Ui.Column(3, Ui.Text(e.Name, 14.5, FontWeights.SemiBold), Ui.Secondary(e.Detail, 12), line);
        text.VerticalAlignment = VerticalAlignment.Center;
        var g = Kit.Columns(12, (Ui.Frame(Cards.Picture(ArtOf(e), "w300", 300), 124, 70, 7), false), (text, true));
        g.Padding = new Thickness(8);
        return Link(g, e, 10);
    }

    // Up next

    ScrollViewer UpNext(List<CalendarEntry> list)
    {
        var col = Ui.Column(10, Ui.Title("Up next", 20));
        col.Padding = new Thickness(0, Top, 24, 32);
        foreach (var e in list)
        {
            var d = Day(e.Date);
            var when = (d - DateTime.Today).Days is >= 0 and < 2 ? DayName(d) : d.ToString("ddd, MMM d");
            var text = Ui.Column(2, Ui.Text(when, 12, FontWeights.SemiBold, d == DateTime.Today ? Theme.EmberBrush : Theme.SecondaryText), Ui.Text(e.Name, 14, FontWeights.SemiBold), Ui.Secondary(e.Detail, 12));
            text.VerticalAlignment = VerticalAlignment.Center;
            var g = Kit.Columns(12, (Ui.Frame(Cards.Picture(e.Poster, "w154", 154), 46, 69, 6), false), (text, true));
            g.Padding = new Thickness(8);
            col.Children.Add(Link(g, e, 10));
        }
        if (list.Count == 0) col.Children.Add(Ui.Secondary("Nothing in the next two weeks.", 13));
        return new ScrollViewer { Content = col };
    }
}
