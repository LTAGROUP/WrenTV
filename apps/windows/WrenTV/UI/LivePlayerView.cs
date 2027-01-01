using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Windows.System;
using WrenTV.Core;
using WrenTV.Player;
using static WrenTV.Player.LivePlayerModel;

namespace WrenTV.UI;

/// A live channel, filling the window like the player does, with the channels
/// either side of it on both sides of play.
sealed class LivePlayerView : PlayerScreen
{
    readonly LiveChannel first;
    readonly List<LiveChannel> channels;
    readonly WrenTVApi api;
    LivePlayerModel? model;

    readonly Grid through = new() { Height = 22, ColumnSpacing = 12 };
    readonly TextBlock from = Ui.Text("", 12.5, FontWeights.Medium, Kit.Cream(0.75)), to = Ui.Text("", 12.5, FontWeights.Medium, Kit.Cream(0.75)), next = Ui.Text("", 13.5, color: Kit.Cream(0.7), maxLines: 1);
    readonly Border done = new() { Background = new SolidColorBrush(Tokens.Ember), CornerRadius = new CornerRadius(2), HorizontalAlignment = HorizontalAlignment.Left }, whole;
    readonly VolumeControl volume;
    readonly Button play, up, down, list, full;
    readonly Border shelf = new() { Visibility = Visibility.Collapsed, Margin = new Thickness(0, 14, 0, 0) };
    readonly DispatcherTimer clock = new() { Interval = TimeSpan.FromSeconds(1) };
    DateTimeOffset now = DateTimeOffset.Now;
    string drawn = "";
    bool wasPaused;

    public LivePlayerView(LiveChannel first, List<LiveChannel> channels, WrenTVApi api)
    {
        (this.first, this.channels, this.api) = (first, channels, api);
        Titles(first.Name, null);
        ShowWaiting($"Tuning to {first.Name}…");
        Top.Children.Add(LiveArt.LiveTag());

        whole = new Border { Height = 4, CornerRadius = new CornerRadius(2), Background = Kit.Cream(0.25), Child = done, VerticalAlignment = VerticalAlignment.Center };
        whole.SizeChanged += (_, _) => Progress();
        through.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        through.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        through.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        from.VerticalAlignment = to.VerticalAlignment = VerticalAlignment.Center;
        SetColumn(whole, 1);
        SetColumn(to, 2);
        foreach (var e in new UIElement[] { from, whole, to }) through.Children.Add(e);

        volume = new VolumeControl(v => model?.SetVolume(v), () => model?.ToggleMute());
        play = PlayPause(() => model?.TogglePause(), () => model?.Paused == true);
        SetPaused(play, false);
        up = Bar(Glyph.Up, "Previous channel (↑)", () => model?.Step(-1));
        down = Bar(Glyph.Down, "Next channel (↓)", () => model?.Step(1));
        up.Visibility = down.Visibility = channels.Count > 1 ? Visibility.Visible : Visibility.Collapsed;
        list = Bar(Glyph.Stack, "Channels (L)", ToggleList);
        full = Bar(Glyph.FullScreen, "Full screen (F)", ToggleFullScreen);
        next.MaxWidth = 340;
        foreach (var e in new UIElement[] { through, Controls(Ui.Row(10, volume, next), Ui.Row(14, up, play, down), Ui.Row(10, list, fill, full)), shelf }) Bottom.Children.Add(e);
        clock.Tick += (_, _) =>
        {
            full.Content = Ui.Icon(App.Shell!.IsFullScreen ? Glyph.SmallScreen : Glyph.FullScreen, 16);
            var minute = now.Minute;
            now = DateTimeOffset.Now;
            if (minute != now.Minute) Render();
        };
    }

    protected override void Begin(Mpv mpv)
    {
        model = new LivePlayerModel(api, mpv, first, channels);
        model.Changed += Render;
        clock.Start();
        model.Tune(first);
    }

    protected override void Finish()
    {
        clock.Stop();
        model?.Stop();
    }

    bool ListOpen => shelf.Visibility == Visibility.Visible;
    protected override bool Kept => model == null || model.Paused || model.Phase != PhaseKind.Playing || ListOpen;

    protected override bool Click()
    {
        if (ListOpen) { ToggleList(); return false; }
        model?.TogglePause();
        return true;
    }

    protected override bool Press(VirtualKey k)
    {
        if (model is not { } m) return false;
        switch (k)
        {
            case VirtualKey.Escape when ListOpen: ToggleList(); break;
            case VirtualKey.Space or VirtualKey.K: m.TogglePause(); break;
            case VirtualKey.Up or VirtualKey.PageUp: m.Step(-1); break;
            case VirtualKey.Down or VirtualKey.PageDown: m.Step(1); break;
            case VirtualKey.M: m.ToggleMute(); break;
            case VirtualKey.L: ToggleList(); break;
            default: return false;
        }
        return true;
    }

    LiveProgram? Airing(LiveChannel c) => new[] { c.Now, c.Next }.OfType<LiveProgram>().FirstOrDefault(p => p.AiringAt(now));

    void Progress() => done.Width = whole.ActualWidth * (model != null && Airing(model.Channel) is { } p ? p.ProgressAt(now) : 0);

    void Render()
    {
        if (model is not { } m || Ended) return;
        var c = m.Channel;
        var p = Airing(c);
        Titles(p?.Title ?? c.Name, string.Join(" · ", new[] { string.IsNullOrEmpty(c.Number) ? null : $"Channel {c.Number}", c.Name }.OfType<string>()));
        SetPaused(play, m.Paused);
        volume.Show(m.Volume, m.Muted);
        through.Visibility = p != null ? Visibility.Visible : Visibility.Collapsed;
        if (p != null) (from.Text, to.Text) = (LiveArt.Clock(p.StartDate), LiveArt.Clock(p.EndDate));
        Progress();
        next.Text = c.Next is { } n && n.StartDate > now ? $"Next: {n.Title} at {LiveArt.Clock(n.StartDate)}" : "";
        Awake(m.Phase == PhaseKind.Playing && !m.Paused);
        if (m.Phase == PhaseKind.Playing) ShowPicture(m.Buffering);
        var key = $"{m.Phase}|{m.Error}|{c.Id}";
        if (key != drawn)
        {
            drawn = key;
            if (m.Phase == PhaseKind.Loading) ShowWaiting($"Tuning to {c.Name}…");
            else if (m.Phase == PhaseKind.Error)
            {
                var actions = new List<Button> { Kit.Primary("Try again", m.Retry, Glyph.Refresh) };
                if (m.Channels.Count > 1) actions.Add(Kit.Glass("Next channel", () => m.Step(1)));
                ShowProblem($"Can’t play {c.Name}", m.Error ?? "", actions: [.. actions]);
            }
            foreach (var f in edges) f();
            Poke();
        }
        if (wasPaused != m.Paused) { wasPaused = m.Paused; Poke(); }
    }

    // The channels under the controls, for flipping without leaving the picture

    readonly List<Action> edges = [];

    void ToggleList()
    {
        var open = !ListOpen;
        if (open && model == null) return;
        edges.Clear();
        shelf.Child = null;
        if (open)
        {
            // A provider can have thousands: from a little before this one on.
            var at = Math.Max(0, model!.Channels.FindIndex(c => c.Id == model.Channel.Id));
            var skip = Math.Max(0, at - 40);
            shelf.Child = Cards.Strip(model.Channels.Skip(skip).Select(c => (Func<UIElement>)(() => Card(c))), inset: 0, at: at - skip, artHeight: 126);
        }
        shelf.Visibility = open ? Visibility.Visible : Visibility.Collapsed;
        list.SetOn(open);
        Poke();
    }

    Button Card(LiveChannel c)
    {
        var on = c.Now is { } p && p.EndDate > now ? p.Title : " ";
        var words = Ui.Column(1, Ui.Text(string.Join("  ", new[] { c.Number, c.Name }.Where(s => !string.IsNullOrEmpty(s))), 13, FontWeights.SemiBold, maxLines: 1), Ui.Secondary(on, 12));
        words.VerticalAlignment = VerticalAlignment.Bottom;
        var logo = LiveArt.Logo(c, 78, 44);
        logo.HorizontalAlignment = HorizontalAlignment.Left;
        logo.VerticalAlignment = VerticalAlignment.Top;
        var g = new Border
        {
            Width = 190, Height = 126, Padding = new Thickness(12), CornerRadius = new CornerRadius(12), Background = new SolidColorBrush(Kit.Alpha(Tokens.Raised, 0.85)),
            Child = new Grid { Children = { logo, words } },
        };
        void Edge()
        {
            var here = model?.Channel.Id == c.Id;
            g.BorderBrush = here ? new SolidColorBrush(Tokens.Ember) : Kit.White(0.09);
            g.BorderThickness = new Thickness(here ? 2 : 1);
        }
        Edge();
        edges.Add(Edge);
        return Kit.Named(Kit.Button(g, () => { if (model?.Channel.Id != c.Id) model?.Tune(c); }, Look.Plain), $"Watch {c.Name}");
    }
}
