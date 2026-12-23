using System.Globalization;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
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

    DateTime at = DateTime.Today;

    static string Iso(DateTime d) => d.ToString("yyyy-MM-dd", CultureInfo.InvariantCulture);
    static DateTime Day(string s) => DateTime.TryParseExact(s, "yyyy-MM-dd", CultureInfo.InvariantCulture, DateTimeStyles.None, out var d) ? d : DateTime.Today;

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
        var api = App.State.Api!;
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
        try { next = Kept(await soon).Where(e => !e.Watched).Take(14).ToList(); } catch { }

        var main = new Grid { RowSpacing = 16, Padding = new Thickness(Gutter, 24, Gutter, 24) };
        main.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        main.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        main.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star) });
        main.Children.Add(Ui.Title("Calendar", 30));

        var bar = Ui.Row(8);
        void View(string id, string name) => bar.Children.Add(Ui.Chip(name, view == id, () =>
        {
            view = id;
            Store.Set("calendarView", id);
            Reload(quiet: true);
        }));
        View("month", "Month");
        View("week", "Week");
        View("agenda", "Agenda");
        bar.Children.Add(new AppBarSeparator());
        bar.Children.Add(Ui.Chip("Everything", !mine, () => { mine = false; Reload(quiet: true); }));
        bar.Children.Add(Ui.Chip("My shows", mine, () => { mine = true; Reload(quiet: true); }));
        (string, string)[] kinds = [("all", "TV and movies"), ("tv", "TV"), ("movies", "Movies")];
        bar.Children.Add(Ui.ChipMenu("\uE71C", kinds, types, k => { types = k; Reload(quiet: true); }));
        bar.Children.Add(new AppBarSeparator());
        bar.Children.Add(Ui.IconButton("\uE76B", "Earlier", () => Move(-1), 14));
        bar.Children.Add(Ui.Chip("Today", false, () => { at = DateTime.Today; Reload(quiet: true); }));
        bar.Children.Add(Ui.IconButton("\uE76C", "Later", () => Move(1), 14));
        var range = Ui.Text(view == "month" ? at.ToString("MMMM yyyy") : $"{days[0]:MMM d} – {days[^1]:MMM d}", 16, FontWeights.SemiBold);
        range.VerticalAlignment = VerticalAlignment.Center;
        range.Margin = new Thickness(6, 0, 0, 0);
        bar.Children.Add(range);
        var barScroll = new ScrollViewer
        {
            Content = bar, HorizontalScrollBarVisibility = ScrollBarVisibility.Hidden, HorizontalScrollMode = ScrollMode.Enabled,
            VerticalScrollBarVisibility = ScrollBarVisibility.Disabled, VerticalScrollMode = ScrollMode.Disabled,
        };
        Grid.SetRow(barScroll, 1);
        main.Children.Add(barScroll);

        var body = view switch { "month" => Month(days, by), "week" => Week(days, by), _ => Agenda(days, by) };
        Grid.SetRow(body, 2);
        main.Children.Add(body);

        var g = new Grid();
        g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(320) });
        g.Children.Add(main);
        var side = UpNext(next);
        Grid.SetColumn(side, 1);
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
        if ((e.ItemId ?? e.Show?.Id) is { } id) Nav.Item(id);
        else if (e.TmdbId > 0)
            Nav.Title(new TitleView { TmdbId = e.TmdbId, MediaType = e.IsMovie ? "movie" : "show", Title = e.Name, Overview = e.Overview, PosterPath = e.Poster, BackdropPath = e.Backdrop });
    }

    static Button Row(UIElement content, CalendarEntry e, double radius = 8)
    {
        var b = new Button
        {
            Content = content, Padding = new Thickness(0), BorderThickness = new Thickness(0), CornerRadius = new CornerRadius(radius),
            HorizontalAlignment = HorizontalAlignment.Stretch, HorizontalContentAlignment = HorizontalAlignment.Stretch,
            VerticalContentAlignment = VerticalAlignment.Top, Background = Theme.CardBrush, Opacity = e.Watched ? 0.55 : 1,
        };
        AutomationProperties.SetName(b, $"{e.Name}, {e.Detail}, {e.StateLabel}");
        ToolTipService.SetToolTip(b, $"{e.Name}\n{e.Detail}\n{e.StateLabel}");
        b.Click += (_, _) => Open(e);
        return b;
    }

    static Border Dot(CalendarEntry e) => new()
    {
        Width = 7, Height = 7, CornerRadius = new CornerRadius(4), Background = new SolidColorBrush(StateColor(e)), VerticalAlignment = VerticalAlignment.Center,
    };

    static UIElement State(CalendarEntry e) => Ui.Row(6, Dot(e), Ui.Secondary(e.StateLabel, 12));

    // ---------- month ----------

    FrameworkElement Month(List<DateTime> days, Dictionary<string, List<CalendarEntry>> by)
    {
        var g = new Grid { ColumnSpacing = 6, RowSpacing = 6 };
        g.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        for (var c = 0; c < 7; c++)
        {
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            var name = Ui.Secondary(days[c].ToString("ddd"), 12);
            name.Margin = new Thickness(8, 0, 0, 0);
            Grid.SetColumn(name, c);
            g.Children.Add(name);
        }
        for (var r = 0; r < 6; r++) g.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star), MinHeight = 96 });
        for (var i = 0; i < days.Count; i++)
        {
            var cell = Cell(days[i], by.GetValueOrDefault(Iso(days[i])) ?? []);
            Grid.SetColumn(cell, i % 7);
            Grid.SetRow(cell, i / 7 + 1);
            g.Children.Add(cell);
        }
        return g;
    }

    FrameworkElement Cell(DateTime d, List<CalendarEntry> list)
    {
        var today = d == DateTime.Today;
        var number = Ui.Text(d.Day == 1 ? d.ToString("MMM d") : d.Day.ToString(), 13, FontWeights.SemiBold, today ? Theme.EmberBrush : null);
        var chips = Ui.Column(3);
        var inner = new Grid { Padding = new Thickness(6), RowSpacing = 4 };
        inner.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        inner.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star) });
        inner.Children.Add(number);
        Grid.SetRow(chips, 1);
        inner.Children.Add(chips);
        var box = new Border
        {
            Child = inner, CornerRadius = new CornerRadius(Tokens.CardRadius), Background = Theme.CardBrush,
            BorderBrush = today ? Theme.EmberBrush : Theme.CardBorder, BorderThickness = new Thickness(1),
            Opacity = d.Month != at.Month ? 0.45 : 1,
        };
        var fits = -1;
        void Fill()
        {
            // As many as the box has room for, the last line saying how many more.
            var room = Math.Max(1, (int)((box.ActualHeight - 38) / 25));
            if (room == fits) return;
            fits = room;
            chips.Children.Clear();
            var show = list.Count > room ? room - 1 : list.Count;
            foreach (var e in list.Take(show))
            {
                var line = Ui.Row(6, Dot(e), Ui.Text(e.Name, 12));
                line.Padding = new Thickness(6, 2, 6, 3);
                chips.Children.Add(Row(line, e, 6));
            }
            if (list.Count <= show) return;
            var more = new Button { Background = new SolidColorBrush(Microsoft.UI.Colors.Transparent), BorderThickness = new Thickness(0), Content = show == 0 ? $"{list.Count} releases" : $"+{list.Count - show} more", Padding = new Thickness(6, 0, 6, 0), FontSize = 12 };
            more.Flyout = new Flyout { Content = new ScrollViewer { MaxHeight = 460, Width = 420, Content = List(list) } };
            chips.Children.Add(more);
        }
        box.SizeChanged += (_, _) => Fill();
        return box;
    }

    // ---------- week ----------

    static FrameworkElement Week(List<DateTime> days, Dictionary<string, List<CalendarEntry>> by)
    {
        var g = new Grid { ColumnSpacing = 12 };
        for (var i = 0; i < 7; i++)
        {
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            var d = days[i];
            var today = d == DateTime.Today;
            var col = Ui.Column(12, Ui.Column(0,
                Ui.Secondary(d.ToString("ddd"), 13),
                Ui.Text(d.Day.ToString(), 24, FontWeights.Bold, today ? Theme.EmberBrush : null)));
            var list = by.GetValueOrDefault(Iso(d)) ?? [];
            foreach (var e in list)
            {
                var art = new Border
                {
                    CornerRadius = new CornerRadius(8), Background = new SolidColorBrush(Theme.Surface),
                    Child = Ui.Image(App.State.Api?.ImageUrl(e.Still ?? e.Backdrop ?? e.Poster, "w300"), 300),
                };
                art.SizeChanged += (_, a) => art.Height = a.NewSize.Width * 9 / 16;
                var tile = Ui.Column(4, art, Ui.Text(e.Name, 13, FontWeights.SemiBold, maxLines: 2), Ui.Secondary(e.Detail, 12), State(e));
                tile.Padding = new Thickness(6, 6, 6, 8);
                col.Children.Add(Row(tile, e, Tokens.CardRadius));
            }
            if (list.Count == 0) col.Children.Add(Ui.Text("Nothing out", 12, color: Theme.TertiaryText));
            Grid.SetColumn(col, i);
            g.Children.Add(col);
        }
        return new ScrollViewer { Content = g };
    }

    // ---------- agenda ----------

    static FrameworkElement Agenda(List<DateTime> days, Dictionary<string, List<CalendarEntry>> by)
    {
        var col = Ui.Column(28);
        foreach (var d in days)
        {
            var list = by.GetValueOrDefault(Iso(d)) ?? [];
            if (list.Count == 0) continue;
            var head = Ui.Row(10, Ui.Title(DayName(d), 20), Ui.Secondary(d.ToString("MMMM d"), 14));
            ((FrameworkElement)head.Children[1]).VerticalAlignment = VerticalAlignment.Center;
            col.Children.Add(Ui.Column(10, head, List(list)));
        }
        if (col.Children.Count == 0)
            return (FrameworkElement)Ui.Empty("\uE787", "Nothing coming up here", "Try a later date, or show more kinds of release.");
        return new ScrollViewer { Content = col };
    }

    static StackPanel List(List<CalendarEntry> list)
    {
        var col = Ui.Column(8);
        foreach (var e in list)
        {
            var g = new Grid { ColumnSpacing = 16, Padding = new Thickness(10) };
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            g.Children.Add(Ui.Frame(Ui.Image(App.State.Api?.ImageUrl(e.Still ?? e.Backdrop, "w300"), 300), 160, 90, 8));
            var name = Ui.Row(8, Ui.Text(e.Name, 15, FontWeights.SemiBold));
            foreach (var b in e.BadgeLabels) name.Children.Add(Ui.Badge(b));
            var text = Ui.Column(4, name, Ui.Secondary(e.Detail, 13), State(e));
            if (!string.IsNullOrEmpty(e.Overview)) text.Children.Insert(2, Ui.Secondary(e.Overview!, 13, 2));
            text.VerticalAlignment = VerticalAlignment.Center;
            Grid.SetColumn(text, 1);
            g.Children.Add(text);
            col.Children.Add(Row(g, e, Tokens.CardRadius));
        }
        return col;
    }

    // ---------- up next ----------

    static FrameworkElement UpNext(List<CalendarEntry> list)
    {
        var col = Ui.Column(10, Ui.Title("Up next", 20));
        // Clear of the window's own buttons and the search box.
        col.Padding = new Thickness(0, 68, Gutter, 32);
        foreach (var e in list)
        {
            var g = new Grid { ColumnSpacing = 12, Padding = new Thickness(8) };
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            g.Children.Add(Ui.Frame(Ui.Image(App.State.Api?.ImageUrl(e.Poster, "w154"), 154), 46, 69, 6));
            var d = Day(e.Date);
            var when = (d - DateTime.Today).Days is >= 0 and < 2 ? DayName(d) : d.ToString("ddd, MMM d");
            var text = Ui.Column(2,
                Ui.Text(when, 12, FontWeights.SemiBold, d == DateTime.Today ? Theme.EmberBrush : Theme.SecondaryText),
                Ui.Text(e.Name, 14, FontWeights.SemiBold),
                Ui.Secondary(e.Detail, 12));
            text.VerticalAlignment = VerticalAlignment.Center;
            Grid.SetColumn(text, 1);
            g.Children.Add(text);
            col.Children.Add(Row(g, e, Tokens.CardRadius));
        }
        if (list.Count == 0) col.Children.Add(Ui.Secondary("Nothing in the next two weeks.", 13));
        return new ScrollViewer { Content = col };
    }
}
