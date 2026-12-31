using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Windows.UI;
using WrenTV.Core;

namespace WrenTV.UI;

/// The pictures and tags of Live TV: channels' logos, programmes' artwork,
/// and games as their two teams.
static class LiveArt
{
    static readonly Color Black = Color.FromArgb(255, 0, 0, 0);

    static T Mid<T>(T e) where T : FrameworkElement
    {
        e.HorizontalAlignment = HorizontalAlignment.Center;
        e.VerticalAlignment = VerticalAlignment.Center;
        return e;
    }

    static string Initials(string name) =>
        string.Concat(name.Split(' ', StringSplitOptions.RemoveEmptyEntries).Take(2).Select(w => w[0])).ToUpperInvariant();

    /// A picture over something that shows until it has loaded, and when it can't.
    static Grid Over(Uri? url, UIElement under, int decode, Stretch stretch, bool keep = false)
    {
        var g = new Grid { Children = { under } };
        if (url == null) return g;
        var img = Ui.Image(url, decode, stretch);
        img.ImageOpened += (_, _) => { if (!keep) under.Visibility = Visibility.Collapsed; };
        g.Children.Add(img);
        return g;
    }

    /// A channel's logo, or its initials when it has none.
    public static FrameworkElement Logo(LiveChannel c, double width, double height)
    {
        var g = Over(App.State.Api?.LiveLogoUrl(c.Logo), new Border
        {
            Background = Kit.White(0.06), CornerRadius = new CornerRadius(6), Child = Mid(Ui.Text(Initials(c.Name), 11.5, FontWeights.Bold, Theme.SecondaryText)),
        }, (int)width * 2, Stretch.Uniform);
        g.Width = width;
        g.Height = height;
        return g;
    }

    /// The programme's artwork, or the channel's logo large on a soft backdrop.
    public static Grid Program(LiveProgram? p, LiveChannel c, int decode)
    {
        var back = new LinearGradientBrush { StartPoint = new(0, 0), EndPoint = new(1, 1) };
        back.GradientStops.Add(new GradientStop { Color = Color.FromArgb(255, 51, 51, 51), Offset = 0 });
        back.GradientStops.Add(new GradientStop { Color = Color.FromArgb(255, 15, 15, 15), Offset = 0.8 });
        var g = Over(App.State.Api?.LiveLogoUrl(p?.Icon), Mid(Logo(c, 140, 80)), decode, Stretch.UniformToFill);
        g.Background = back;
        return g;
    }

    /// A tile's picture: the game, the programme's art over its channel's
    /// logo, or the logo alone.
    public static Grid Tile(LiveTile t, LiveChannel c, bool big)
    {
        var art = App.State.Api?.LiveLogoUrl(t.Art ?? t.Program?.Icon);
        var g = t.Matchup is { } m ? Matchup(m, big) : Over(art, Program(null, c, 0), big ? 1280 : 512, Stretch.UniformToFill);
        if (t.Matchup == null && art == null) return g;
        // Which channel it's on, like a network's bug.
        g.Children.Add(new Border
        {
            Child = Logo(c, big ? 64 : 44, big ? 34 : 24), Padding = new Thickness(4), Margin = new Thickness(8), CornerRadius = new CornerRadius(6), Background = Kit.Black(0.6),
            HorizontalAlignment = HorizontalAlignment.Right, VerticalAlignment = VerticalAlignment.Bottom,
        });
        return g;
    }

    /// Two teams over their colours, like a scoreboard.
    static Grid Matchup(LiveMatchup m, bool big)
    {
        var back = new LinearGradientBrush { StartPoint = new(0, 0), EndPoint = new(1, 1) };
        back.GradientStops.Add(new GradientStop { Color = Kit.Hex(m.Away.Color) ?? Color.FromArgb(255, 43, 41, 51), Offset = 0 });
        back.GradientStops.Add(new GradientStop { Color = Kit.Hex(m.Home.Color) ?? Color.FromArgb(255, 59, 54, 66), Offset = 1 });
        double size = big ? 84 : 52;
        var row = Mid(Ui.Row(big ? 40 : 14, Team(m.Away, size), Mid(Ui.Text("@", big ? 22 : 17, FontWeights.SemiBold, Kit.White(0.8))), Team(m.Home, size)));
        // Darkened, so white logos and names read on any team's colour.
        return new Grid { Background = back, Children = { new Border { Background = Kit.Black(0.32) }, row } };
    }

    static FrameworkElement Team(LiveTeam t, double size)
    {
        var initials = new Border { CornerRadius = new CornerRadius(size / 2), Background = Kit.White(0.16), Child = Mid(Ui.Text(Initials(t.Name), size / 3, FontWeights.Bold, Kit.White(1))) };
        var mark = Over(Uri.TryCreate(t.Logo, UriKind.Absolute, out var u) ? u : null, initials, (int)size * 2, Stretch.Uniform);
        mark.Width = mark.Height = size;
        var name = Mid(Ui.Text(t.Short ?? t.Name, 12, FontWeights.Bold, Kit.White(1), maxLines: 1));
        var p = Mid(Ui.Column(4, mark, name));
        p.Width = size * 1.7;
        return p;
    }

    /// A small filled tag: LIVE, NEW.
    public static Border Badge(string text, Color color, double solid = 1, bool small = false)
    {
        var t = Ui.Text(text, small ? 9 : 10, FontWeights.Bold, Kit.White(1));
        t.CharacterSpacing = 60;
        return new Border
        {
            Child = t, Background = new SolidColorBrush(Kit.Alpha(color, solid)), CornerRadius = new CornerRadius(3), Padding = new Thickness(small ? 4 : 6, 1, small ? 4 : 6, 2),
            VerticalAlignment = VerticalAlignment.Center, HorizontalAlignment = HorizontalAlignment.Left,
        };
    }

    public static Border LiveTag(bool small = false) => Badge("LIVE", Tokens.Live, small: small);
    public static Border NewTag(bool small = false) => Badge("NEW", Color.FromArgb(255, 255, 255, 255), 0.22, small);

    /// A tile's tags: its start time when it's coming up, else LIVE and NEW;
    /// and the league.
    public static IEnumerable<UIElement> Tags(LiveTile t, DateTimeOffset now)
    {
        if (t.Program is { } p)
        {
            if (p.StartDate > now) yield return Badge(StartsAt(p.StartDate), Black, 0.75);
            else
            {
                if (p.IsLive) yield return LiveTag();
                if (p.IsNew) yield return NewTag();
            }
        }
        if (t.Matchup?.League is { Length: > 0 } league) yield return Badge(league.ToUpperInvariant(), Black, 0.55);
    }

    public static string Clock(DateTimeOffset d) => d.LocalDateTime.ToShortTimeString();
    public static int MinutesLeft(LiveProgram p, DateTimeOffset now) => Math.Max(0, (int)(p.EndDate - now).TotalMinutes);

    /// "7:00 PM", "Tomorrow 7:00 PM" or "Sat 7:00 PM".
    static string StartsAt(DateTimeOffset d)
    {
        var day = d.LocalDateTime.Date;
        return day == DateTime.Today ? Clock(d) : day == DateTime.Today.AddDays(1) ? $"Tomorrow {Clock(d)}" : $"{d.LocalDateTime:ddd} {Clock(d)}";
    }

    /// When a programme is on, said for where it is in time.
    public static string Timing(LiveProgram p, DateTimeOffset now) =>
        p.StartDate > now ? $"{StartsAt(p.StartDate)} – {Clock(p.EndDate)}" : $"{p.TimeRange} · {MinutesLeft(p, now)} min left";
}
