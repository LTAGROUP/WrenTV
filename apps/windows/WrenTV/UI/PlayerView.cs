using System.Globalization;
using System.Numerics;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Windows.System;
using Windows.UI;
using WrenTV.Core;
using WrenTV.Player;
using static WrenTV.Player.PlayerModel;

namespace WrenTV.UI;

/// The player. It fills the window it was started from; Back (or Esc) returns
/// to the page underneath, just as it was left.
sealed class PlayerView : PlayerScreen
{
    static readonly Color Panel = Color.FromArgb(255, 27, 24, 32);

    readonly PlayTarget target;
    readonly WrenTVApi api;
    PlayerModel? model;

    readonly Timeline timeline = new();
    readonly TextBlock time = Ui.Text("", 13.5, FontWeights.Medium), left = Ui.Text("", 13.5, FontWeights.Medium);
    readonly VolumeControl volume;
    readonly Button play, episodes, chapters, audio, subtitles, versions, stats, full;
    /// The episodes, under the controls.
    readonly Border shelf = new() { Visibility = Visibility.Collapsed, Margin = new Thickness(0, 14, 0, 0) };
    readonly Border note, offers = new() { HorizontalAlignment = HorizontalAlignment.Right, VerticalAlignment = VerticalAlignment.Bottom };
    readonly TextBlock noteText = Ui.Text("", 13.5, FontWeights.Medium, maxLines: 1);
    readonly Border noteMark = new() { VerticalAlignment = VerticalAlignment.Center };
    readonly Grid sample = new() { IsHitTestVisible = false };
    readonly Border statsPanel;
    readonly Grid statsRows = new() { ColumnSpacing = 14, RowSpacing = 6 };
    readonly DispatcherTimer second = new() { Interval = TimeSpan.FromSeconds(1) };
    /// Counting down to the next episode once this one is over.
    int countdown;
    Action<int>? counting;

    public PlayerView(PlayTarget target, WrenTVApi api)
    {
        this.target = target;
        this.api = api;
        Titles(target.Title, target.Subtitle);
        ShowWaiting("Preparing…");

        volume = new VolumeControl(v => model?.SetVolume(v), () => model?.ToggleMute());
        play = PlayPause(() => model?.TogglePause(), () => model?.Paused == true);
        SetPaused(play, false);
        episodes = Bar(Glyph.Grid, "Episodes (E)", ToggleShelf);
        chapters = Opens(Glyph.List, "Chapters", ChapterLines, 264);
        audio = Opens(Glyph.Sound, "Audio", AudioLines, 230);
        subtitles = Opens(Glyph.Captions, "Subtitles", SubtitleLines, 264, () => page = SubtitlePage.List);
        versions = Opens(Glyph.Stack, "Version", VersionLines, 264);
        stats = Bar(Glyph.Info, "Stats (I)", ToggleStats);
        full = Bar(Glyph.FullScreen, "Full screen (F)", ToggleFullScreen);
        left.Opacity = 0.6;
        var row = Controls(Ui.Row(10, Ui.Row(6, time, left), volume),
            Ui.Row(14, Ten(-10), play, Ten(10)), Ui.Row(10, episodes, chapters, audio, subtitles, versions, stats, fill, full));
        foreach (var e in new UIElement[] { timeline, row, shelf }) Bottom.Children.Add(e);
        shelf.TranslationTransition = Kit.Moves ? new Vector3Transition { Duration = TimeSpan.FromMilliseconds(300) } : null;

        note = new Border
        {
            Child = Ui.Row(9, noteMark, noteText), Padding = new Thickness(16, 0, 16, 0), MinHeight = 38, CornerRadius = new CornerRadius(19), Background = new SolidColorBrush(Kit.Alpha(Tokens.Raised, 0.94)),
            BorderBrush = Kit.White(0.1), BorderThickness = new Thickness(1), HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Bottom,
            IsHitTestVisible = false, Visibility = Visibility.Collapsed,
        };
        noteText.VerticalAlignment = VerticalAlignment.Center;
        ((StackPanel)note.Child).VerticalAlignment = VerticalAlignment.Center;
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetLiveSetting(noteText, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        Middle.Children.Add(sample);
        Middle.Children.Add(note);
        // Over the controls' shade, so it's as bright as the rest of them.
        Front.Children.Add(offers);

        statsRows.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        statsRows.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        statsPanel = new Border
        {
            Width = 360, Padding = new Thickness(16), CornerRadius = new CornerRadius(16), Background = new SolidColorBrush(Kit.Alpha(Panel, 0.95)), BorderBrush = Kit.White(0.09), BorderThickness = new Thickness(1),
            HorizontalAlignment = HorizontalAlignment.Right, VerticalAlignment = VerticalAlignment.Top, Margin = new Thickness(0, 88, 28, 0), Visibility = Visibility.Collapsed,
            Child = Ui.Column(10, Kit.Columns(8, (Ui.Title("Stats", 15), true), (Kit.Round(Glyph.Close, "Close", ToggleStats, 28, filled: false), false)), statsRows),
        };
        Front.Children.Add(statsPanel);

        timeline.Chosen += t => { model?.SeekTo(t); Poke(); };
        timeline.Held += () => { Tick(); Poke(); };
        second.Tick += (_, _) => Second();
        SizeChanged += (_, _) => Room();
        SubtitleStyle.Changed += Restyle;
    }

    protected override void Begin(Mpv mpv)
    {
        model = new PlayerModel(target, api, mpv) { Filling = Fills };
        var who = State.Downloads.Viewer;
        // One that's been seen to the end starts over next time.
        model.OnLocalProgress = (id, at, length) => State.Downloads.SavePlace(id, length > 0 && at > length * 0.97 ? 0 : at, length, who);
        model.Changed += Render;
        model.Ticked += Tick;
        model.CloseRequested += Close;
        second.Start();
        Render();
        model.Start();
    }

    protected override void Finish()
    {
        second.Stop();
        SubtitleStyle.Changed -= Restyle;
        model?.Stop();
    }

    bool ShelfOpen => shelf.Visibility == Visibility.Visible;
    bool StatsOpen => statsPanel.Visibility == Visibility.Visible;
    bool Playing => model?.Phase is PhaseKind.Playing or PhaseKind.Ended;
    protected override bool Kept => model == null || model.Paused || model.Phase != PhaseKind.Playing || ShelfOpen || timeline.Dragging;

    protected override bool Click()
    {
        if (ShelfOpen) { ToggleShelf(); return false; }
        model?.TogglePause();
        return true;
    }

    protected override bool Press(VirtualKey k)
    {
        if (model is not { } m) return false;
        switch (k)
        {
            case VirtualKey.Escape:
                if (StatsOpen) ToggleStats(); else if (ShelfOpen) ToggleShelf(); else return false;
                break;
            case VirtualKey.Space or VirtualKey.K: m.TogglePause(); break;
            case VirtualKey.Left or VirtualKey.J: m.SeekBy(-10); break;
            case VirtualKey.Right or VirtualKey.L: m.SeekBy(10); break;
            case VirtualKey.Up: m.SetVolume(m.Volume + 0.1); break;
            case VirtualKey.Down: m.SetVolume(m.Volume - 0.1); break;
            case VirtualKey.M: m.ToggleMute(); break;
            case VirtualKey.I: ToggleStats(); break;
            case VirtualKey.E when m.Episode != null: ToggleShelf(); break;
            case VirtualKey.S when m.Skip != null: m.SkipNow(); break;
            case VirtualKey.N: return m.Advance();
            default: return false;
        }
        return true;
    }

    protected override void Shown(bool up) => Room();

    protected override void Filled()
    {
        if (model == null) return;
        model.Filling = Fills;
        model.ApplyStyle();
    }

    // The row

    /// Ten seconds back or on, with the number in it.
    Button Ten(int by)
    {
        var words = Ui.Text("10", 11.5, FontWeights.Bold);
        var arrow = new FontIcon { Glyph = by < 0 ? "\uE7A7" : "\uE7A6", FontSize = 15 };
        words.VerticalAlignment = VerticalAlignment.Center;
        var b = Kit.Button(by < 0 ? Ui.Row(2, arrow, words) : Ui.Row(2, words, arrow), () => model?.SeekBy(by), Look.Bare, by < 0 ? "Back 10 seconds (←)" : "Forward 10 seconds (→)", size: 48);
        return Kit.Named(b, by < 0 ? "Back 10 seconds" : "Forward 10 seconds");
    }

    /// A button with a menu over it.
    Button Opens(string glyph, string tip, Func<IEnumerable<UIElement>> lines, double width, Action? before = null)
    {
        Button b = null!;
        b = Bar(glyph, tip, () =>
        {
            before?.Invoke();
            Menu.Toggle(b, lines, above: true, minWidth: width, closed: () => { b.SetOn(false); before?.Invoke(); Restyle(); Focus(FocusState.Programmatic); });
            b.SetOn(Menu.Over(b));
            menus = MenuKey();
        });
        return b;
    }

    void Tick()
    {
        if (model is not { } m || Ended) return;
        timeline.Show(m.Shown, m.Position, m.Ready, m.Duration, m.Chapters, m.Markers);
        var at = timeline.Showing;
        time.Text = Format.Duration(at);
        left.Text = "−" + Format.Duration(Math.Max(0, m.Duration - at));
    }

    string drawn = "", offered = "", menus = "";

    void Render()
    {
        if (model is not { } m || Ended) return;
        Titles(m.Title, m.Subtitle);
        SetPaused(play, m.Paused || m.Phase == PhaseKind.Ended);
        volume.Show(m.Volume, m.Muted);
        static void On(UIElement e, bool on) => e.Visibility = on ? Visibility.Visible : Visibility.Collapsed;
        On(episodes, m.Episode != null);
        On(chapters, m.Chapters.Count > 0);
        On(audio, m.SwitchesAudioInPlayer ? m.Tracks.Any(t => t.Type == "audio") : m.AudioStreams.Count > 0);
        On(versions, !m.IsOffline);
        Tick();
        Awake(m.Phase == PhaseKind.Playing && !m.Paused);

        if (Playing)
        {
            if (drawn != "playing") { drawn = "playing"; Poke(); }
            ShowPicture(m.Phase == PhaseKind.Playing && (m.Buffering || m.SeekTarget != null && !m.Paused));
        }
        else
        {
            if (ShelfOpen) ToggleShelf();
            if (StatsOpen) ToggleStats();
            var key = $"{m.Phase}|{m.Message}|{m.Looking}|{m.Notice}|{m.Episode?.Id}";
            if (drawn != key)
            {
                drawn = key;
                if (m.Phase == PhaseKind.Error) Problem(m); else ShowWaiting(m.Phase == PhaseKind.Pending ? m.Message ?? "" : "Preparing…");
                Poke();
            }
        }
        if (wasPaused != m.Paused) { wasPaused = m.Paused; Poke(); }

        var words = m.SubtitleNote?.Text ?? m.Notice;
        On(note, words != null);
        if (words != null && (noteText.Text != words || noteMark.Tag as string != Mark(m)))
        {
            noteText.Text = words;
            noteMark.Tag = Mark(m);
            noteMark.Child = Mark(m) switch { "done" => Ui.Icon(Glyph.Check, 12, new SolidColorBrush(Tokens.Good)), "busy" => Kit.Spinner(16), _ => null };
        }
        Offer(m);
        Room();
        // What an open menu shows may have changed. The style page only shows what's set on it.
        if (Menu.IsOpen && page != SubtitlePage.Style && MenuKey() is var k && k != menus)
        {
            menus = k;
            foreach (var b in new[] { chapters, audio, subtitles, versions }) if (Menu.Over(b)) Menu.Refresh(b);
        }
    }

    bool wasPaused;
    static string Mark(PlayerModel m) => m.SubtitleNote is { } n ? n.Done ? "done" : n.Busy ? "busy" : "" : m.Looking ? "busy" : "";

    string MenuKey() => model is not { } m ? "" : string.Join("|", string.Join(",", m.Tracks), string.Join(",", m.Versions.Select(v => v.Id + v.Label)), m.FileId, m.AudioIndex, m.CurrentChapter?.Start,
        m.Looking, m.SideOn, m.SideTracks.Count, m.SubtitleShift, m.SubtitleNote?.Busy, m.AutoLanguage, m.Prefs?.SubtitleLanguage, m.CanSwapSubtitles);

    void Problem(PlayerModel m)
    {
        UIElement? art = null;
        if (State.Api?.ImageUrl(m.Episode?.BackdropPath ?? m.Episode?.StillPath, "w300") is { } url)
        {
            // A few pixels stretched wide are as good as a blur.
            art = Ui.Image(url, 18);
            art.Opacity = 0.25;
        }
        var actions = new List<Button> { Kit.Primary("Try again", m.Retry, Glyph.Refresh) };
        if (!m.IsOffline)
        {
            actions.Add(Kit.Glass("Try another version", m.TryAnotherVersion));
            var look = Kit.Glass(m.Looking ? "Looking…" : "Look for new versions", m.LookForVersions);
            look.IsEnabled = !m.Looking;
            actions.Add(look);
        }
        ShowProblem("Can’t play this right now", m.Message ?? "", art, m.Notice ?? " ", [.. actions]);
    }

    // Room for a line of subtitles, and what sits over the picture

    bool NextCard => model is { } m && (m.Phase == PhaseKind.Ended ? m.UpNext != null : m.Skip == SkipKind.Credits && m.NextEpisode != null && !ShelfOpen);

    void Room()
    {
        if (model == null) return;
        var low = ShelfOpen ? 372 : Up ? 138 : 56;
        var room = ShelfOpen ? 372 : NextCard ? 296 : low;
        model.Cover(room == 56 ? 0 : room / Math.Max(ActualHeight, 1));
        note.Margin = new Thickness(0, 0, 0, low);
        offers.Margin = new Thickness(0, 0, 28, Up ? 136 : 44);
        // The style is being chosen, so there should be a line to see it on.
        sample.Children.Clear();
        if (!Menu.Over(subtitles) || page != SubtitlePage.Style || model.SubtitlesOn) return;
        var line = SubtitlePreview.Line("This is how subtitles will look", Math.Max(300, ActualHeight));
        line.Margin = new Thickness(0, 0, 0, Math.Max(room, SubtitleStyle.Current.Place == "screen" ? 6 : 34) + SubtitleStyle.Current.Raised * ActualHeight);
        sample.Children.Add(line);
    }

    void Restyle()
    {
        model?.ApplyStyle();
        Room();
    }

    /// Skip, and the next episode.
    void Offer(PlayerModel m)
    {
        var next = m.Phase == PhaseKind.Ended ? m.UpNext : m.Phase == PhaseKind.Playing && !ShelfOpen && m.Skip == SkipKind.Credits ? m.NextEpisode : null;
        var skip = m.Phase == PhaseKind.Playing && !ShelfOpen && next == null ? m.Skip : null;
        var key = $"{m.Phase == PhaseKind.Ended}|{next?.Id}|{skip}";
        if (key == offered) return;
        offered = key;
        counting = null;
        offers.Child = next != null ? Next(next, m.Phase == PhaseKind.Ended)
            : skip is { } k ? Kit.FadeIn(Kit.Primary(k switch { SkipKind.Recap => "Skip recap", SkipKind.Intro => "Skip intro", _ => "Skip credits" }, m.SkipNow)) : null;
    }

    /// Up next: during the credits it waits; once the episode is over it
    /// counts down and plays.
    FrameworkElement Next(Item next, bool counts)
    {
        var m = model!;
        var still = Ui.Frame(Cards.Picture(next.StillPath ?? next.BackdropPath, "w500", 500), 196, 110, 11);
        var words = new TextBlock { Text = counts ? "Play in 10" : "Play", VerticalAlignment = VerticalAlignment.Center };
        var go = Kit.Button(Ui.Row(8, new FontIcon { Glyph = Glyph.Play, FontSize = 12 }, words), counts ? m.PlayNext : m.SkipCredits, Look.PrimarySoft);
        Kit.Named(go, "Play the next episode");
        var actions = Ui.Row(8, go, Kit.Soft(counts ? "Not now" : "Watch credits", counts ? Close : m.DismissCredits));
        actions.Margin = new Thickness(0, 6, 0, 0);
        var name = Ui.Title(next.Title, 17);
        name.TextWrapping = TextWrapping.WrapWholeWords;
        name.MaxLines = 2;
        var text = Ui.Column(5, Ui.Text("Up next", 12.5, FontWeights.SemiBold, new SolidColorBrush(Tokens.EmberText)), name, Ui.Secondary(next.EpisodeLabel, 12.5), actions);
        text.VerticalAlignment = VerticalAlignment.Center;
        if (counts)
        {
            countdown = 10;
            counting = n => { words.Text = $"Play in {n}"; if (n <= 0) { counting = null; m.PlayNext(); } };
        }
        return Kit.FadeIn(new Border
        {
            Width = 520, Padding = new Thickness(16), CornerRadius = new CornerRadius(18), Background = new SolidColorBrush(Kit.Alpha(Panel, 0.96)), BorderBrush = Kit.White(0.09), BorderThickness = new Thickness(1),
            Child = Kit.Columns(16, (still, false), (text, true)),
        });
    }

    void Second()
    {
        if (StatsOpen) DrawStats();
        counting?.Invoke(--countdown);
        full.Content = Ui.Icon(App.Shell!.IsFullScreen ? Glyph.SmallScreen : Glyph.FullScreen, 16);
    }

    // Episodes

    void ToggleShelf()
    {
        var open = !ShelfOpen;
        if (open && model?.Episode is not { } ep) return;
        shelf.Child = open ? new PlayerShelf(model!, ToggleShelf) : null;
        shelf.Visibility = open ? Visibility.Visible : Visibility.Collapsed;
        shelf.Translation = new Vector3(0, open ? 0 : 40, 0);
        episodes.SetOn(open);
        if (model != null) Offer(model);
        Room();
        Poke();
    }

    /// The show's episodes, under the controls.
    sealed class PlayerShelf : StackPanel
    {
        readonly PlayerModel model;
        readonly Action close;
        List<Item> seasons = [];
        string? season;

        public PlayerShelf(PlayerModel model, Action close)
        {
            (this.model, this.close) = (model, close);
            Spacing = 10;
            season = model.Episode?.ParentId;
            Draw(null);
            App.OnUi(async () =>
            {
                if (model.Episode?.ShowId is { } show) seasons = [.. (await model.Children(show)).OrderBy(s => s.SeasonNumber)];
                await Load();
            });
        }

        async Task Load()
        {
            var id = season;
            Draw(null);
            if (id == null) return;
            var got = (await model.Children(id)).OrderBy(e => e.EpisodeNumber).ToList();
            if (id == season) Draw(got);
        }

        void Draw(List<Item>? list)
        {
            Children.Clear();
            Children.Add(Episodes.Bar(seasons, season, list?.Count, id => { season = id; App.OnUi(Load); }, above: true));
            Children.Add(Episodes.Strip(list, [], model.ItemId, "Playing", e =>
            {
                if (e.Id == model.ItemId) return;
                close();
                model.PlayEpisode(e);
            }, width: 212, compact: true, inset: 0));
        }
    }

    // Stats

    void ToggleStats()
    {
        if (!StatsOpen && !Playing) return;
        statsPanel.Visibility = StatsOpen ? Visibility.Collapsed : Visibility.Visible;
        stats.SetOn(StatsOpen);
        if (StatsOpen) DrawStats();
    }

    string rows = "";

    void DrawStats()
    {
        var all = model!.Stats();
        var key = string.Join("\n", all);
        if (key == rows) return;
        rows = key;
        statsRows.Children.Clear();
        statsRows.RowDefinitions.Clear();
        foreach (var (name, value) in all)
        {
            var n = statsRows.RowDefinitions.Count;
            statsRows.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
            var a = Ui.Secondary(name, 12.5);
            var b = Ui.Text(value, 12.5, wrap: true);
            SetRow(a, n);
            SetRow(b, n);
            SetColumn(b, 1);
            statsRows.Children.Add(a);
            statsRows.Children.Add(b);
        }
    }

    // Its menus

    IEnumerable<UIElement> ChapterLines()
    {
        var m = model!;
        return m.Chapters.Select((c, i) => (UIElement)Menu.Row(c.Title.Length == 0 ? $"Chapter {i + 1}" : c.Title, () => m.SeekTo(c.Start), selected: m.CurrentChapter == c, trailing: Format.Duration(c.Start)));
    }

    IEnumerable<UIElement> VersionLines()
    {
        var m = model!;
        yield return Menu.Heading("Version");
        foreach (var v in m.Versions) yield return Menu.Row(v.Label, () => m.SelectVersion(v.Id), selected: m.FileId == v.Id);
        if (m.Versions.Count == 0) yield return Menu.Row("The best one for this PC", () => { }, selected: true);
        yield return Menu.Divider();
        yield return Menu.Heading("Trouble playing?");
        yield return Menu.Row("Try another version", m.TryAnotherVersion, "Keeps your place", Glyph.Stack);
        yield return Menu.Row(m.Looking ? "Looking for new versions…" : "Look for new versions", m.LookForVersions, "Searches while this keeps playing", Glyph.Refresh, spinning: m.Looking);
    }

    IEnumerable<UIElement> AudioLines()
    {
        var m = model!;
        yield return Menu.Heading("Audio");
        if (m.SwitchesAudioInPlayer)
            foreach (var t in m.Tracks.Where(t => t.Type == "audio")) yield return Menu.Row(Plain(t.Title), () => m.SelectAudio(t), t.Codec?.ToUpperInvariant(), selected: t.Selected);
        else
            foreach (var a in m.AudioStreams) yield return Menu.Row(Plain(a.Label), () => m.SelectAudio(a.TypeIndex), selected: m.AudioStreams.Count == 1 || m.AudioIndex == a.TypeIndex);
    }

    /// A track's name without what it says twice: files often name a track for
    /// its language, which gives "English · English (SDH)".
    static string Plain(string name)
    {
        var parts = name.Split(" · ");
        return string.Join(" · ", parts.Where((p, i) => !parts[(i + 1)..].Any(q => q.Equals(p, StringComparison.CurrentCultureIgnoreCase) || q.StartsWith(p + " ", StringComparison.CurrentCultureIgnoreCase))));
    }

    enum SubtitlePage { List, Style, Timing, Languages }
    SubtitlePage page;

    void Turn(SubtitlePage p)
    {
        page = p;
        Menu.Refresh(subtitles);
        Room();
    }

    /// online: found online, rather than in the file. Forced: only the lines
    /// in another language.
    sealed record Sub(string Title, string Detail, string? Language, bool On, bool Online, bool Forced, Action Pick);

    List<Sub> Subs(PlayerModel m)
    {
        var all = new List<Sub>();
        foreach (var t in m.Tracks.Where(t => t.Type == "sub"))
            all.Add(new Sub(t.Title, t.External ? "Found online" : IsPicture(t.Codec) ? "In this file, as pictures" : "In this file", t.Lang, t.Selected, t.External,
                t.Title.Contains("forced", StringComparison.OrdinalIgnoreCase), () => m.ChooseSubtitle(t)));
        // Only one download is loaded at a time; the others wait here.
        foreach (var t in m.SideTracks.Where(t => t.Index != m.SideOn && !m.Tracks.Any(x => x.External && x.Title.Contains(t.Title ?? "—"))))
            all.Add(new Sub(string.IsNullOrEmpty(t.Language) ? "Subtitles" : Languages.Name(t.Language), string.Join(" · ", new[] { "Found online", t.Title?.Replace(" (online)", "") }.Where(s => !string.IsNullOrEmpty(s))),
                t.Language, false, true, false, () => m.ChooseSide(t)));
        // The file's own come first and switch to one from online by themselves
        // when they don't work, so those are only listed for a language the
        // file doesn't have in full, or while one is on.
        var own = all.Where(s => !s.Online && !s.Forced).ToList();
        return all.Where(s => !s.Online || s.On || !own.Any(o => Languages.Same(o.Language, s.Language))).ToList();
    }

    static UIElement Line(Sub s) => Menu.Row(Plain(s.Title), s.Pick, s.Detail, selected: s.On);

    /// Subtitles in the viewer's language first, then the rest.
    IEnumerable<UIElement> SubtitleLines()
    {
        var m = model!;
        var all = Subs(m);
        var mine = m.Prefs?.SubtitleLanguage is { Length: > 0 } p ? p : m.AutoLanguage ?? CultureInfo.CurrentUICulture.TwoLetterISOLanguageName;
        var others = all.Where(s => !Languages.Same(s.Language, mine)).ToList();
        if (page != SubtitlePage.List)
        {
            yield return Menu.Row(page switch { SubtitlePage.Style => "Subtitle style", SubtitlePage.Timing => "Subtitle timing", _ => "More languages" }, () => Turn(SubtitlePage.List), glyph: Glyph.Left, keepsOpen: true);
            yield return Menu.Divider();
        }
        switch (page)
        {
            case SubtitlePage.Style:
                var style = new StackPanel { Width = 380, Spacing = 6, Padding = new Thickness(10, 4, 10, 4) };
                if (m.PicturesOn) style.Children.Add(Ui.Secondary("The subtitles on now are pictures, so only size and height change them.", 12, 3));
                style.Children.Add(new SubtitleStyleRows());
                yield return style;
                yield break;
            case SubtitlePage.Timing:
                var name = Ui.Text(SubtitleShift.Name(m.SubtitleShift), 14, FontWeights.SemiBold);
                name.HorizontalAlignment = HorizontalAlignment.Center;
                var steps = Ui.Row(6, new[] { -1, -0.1, 0.1, 1 }.Select(d => (UIElement)Kit.Named(
                    Kit.Soft($"{(d < 0 ? "−" : "+")}{Math.Abs(d)} s", () => m.MoveSubtitles(d)), $"{Math.Abs(d)} seconds {(d < 0 ? "earlier" : "later")}")).ToArray());
                steps.HorizontalAlignment = HorizontalAlignment.Center;
                var timing = Ui.Column(8, name, steps);
                timing.Width = 330;
                timing.Padding = new Thickness(0, 8, 0, 8);
                yield return timing;
                if (m.SubtitleShift != 0) yield return Menu.Row("Reset", () => m.MoveSubtitles(-m.SubtitleShift), glyph: Glyph.Undo, keepsOpen: true);
                yield break;
            case SubtitlePage.Languages:
                foreach (var s in others) yield return Line(s);
                yield break;
        }
        // Why these come first.
        yield return Menu.Heading("Subtitles", "Default: " + Languages.Name(mine));
        var first = all.Where(s => Languages.Same(s.Language, mine)).ToList();
        foreach (var s in first) yield return Line(s);
        if (first.All(s => s.Forced) && m.OnlineSubtitles)
        {
            var finding = m.AutoLanguage != null && m.SubtitleNote?.Busy == true;
            yield return Menu.Row(Languages.Name(mine), () => m.FindSubtitles(mine), finding ? "Finding the best match…" : "Finds the best match online", selected: false, spinning: finding);
        }
        // One in another language is here too while it's on.
        foreach (var s in others.Where(s => s.On)) yield return Line(s);
        yield return Menu.Row("Off", () => m.ChooseSubtitle(null), selected: !all.Any(s => s.On));
        yield return Menu.Divider();
        if (m.CanSwapSubtitles) yield return Menu.Row("Wrong subtitles? Try another", m.WrongSubtitles, glyph: Glyph.Refresh);
        if (m.SubtitlesOn) yield return Menu.Row("Subtitle timing", () => Turn(SubtitlePage.Timing), glyph: Glyph.Clock, trailing: m.SubtitleShift == 0 ? "›" : "Moved  ›", keepsOpen: true);
        yield return Menu.Row("Subtitle style", () => Turn(SubtitlePage.Style), glyph: Glyph.Text, trailing: "›", keepsOpen: true);
        if (others.Count > 0) yield return Menu.Row("More languages", () => Turn(SubtitlePage.Languages), glyph: Glyph.Globe, trailing: $"{others.Count}  ›", keepsOpen: true);
    }
}
