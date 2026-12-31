using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using WrenTV.Core;

namespace WrenTV.UI;

/// Settings: a list of its parts down the side, and each of them as cards.
sealed class SettingsPage : Page
{
    public override bool ReloadsOnRefresh => false;
    static readonly (string Id, string Name, string Glyph)[] Parts =
        [("account", "Account", Glyph.Person), ("playback", "Playback", Glyph.Play), ("subtitles", "Subtitles", Glyph.Captions), ("watching", "Watching", Glyph.Eye),
         ("browsing", "Browsing", Glyph.Grid), ("tv", "Sign in a TV", Glyph.Tv), ("about", "About", Glyph.Info)];

    UserPrefs? prefs;
    readonly StackPanel people = new(), trackers = new() { Spacing = 34 };
    List<string>? samples;

    public SettingsPage()
    {
        Loaded += (_, _) => { State.Profiles.Changed += People; People(); };
        Unloaded += (_, _) => State.Profiles.Changed -= People;
    }

    protected override async Task<UIElement> Build()
    {
        try { prefs = await State.Api!.Prefs(); } catch (Exception e) { Log.Write("prefs: " + e.Message); }
        foreach (var p in new[] { people, trackers }) (p.Parent as Panel)?.Children.Remove(p);
        var made = new Dictionary<string, FrameworkElement>
        {
            ["account"] = Ui.Column(34, people, Account(), trackers), ["playback"] = Playback(), ["subtitles"] = Look(), ["watching"] = Watching(),
            ["browsing"] = Browsing(), ["tv"] = new LinkTv(), ["about"] = About(),
        };
        var col = new StackPanel { Spacing = 34, Padding = new Thickness(0, 0, 12, 60) };
        foreach (var p in Parts) col.Children.Add(made[p.Id]);
        People();
        App.OnUi(Trackers);

        var scroll = new ScrollViewer { Content = col, VerticalScrollBarVisibility = ScrollBarVisibility.Auto };
        var tabs = Ui.Column(2);
        var all = new Dictionary<string, Button>();
        void Now(string id)
        {
            foreach (var (k, b) in all)
            {
                b.SetOn(k == id);
                b.Background = Kit.Cream(k == id ? 0.11 : 0);
                b.FontWeight = k == id ? FontWeights.SemiBold : FontWeights.Normal;
            }
        }
        double At(FrameworkElement e) => e.TransformToVisual(col).TransformPoint(default).Y;
        long chosen = 0;
        foreach (var p in Parts)
        {
            Button b = null!;
            b = Kit.Wide(Kit.Named(Kit.Button(Tab(p.Glyph, p.Name), () =>
            {
                chosen = Environment.TickCount64;
                Now(p.Id);
                scroll.ChangeView(null, Math.Max(0, At(made[p.Id])), null);
            }, UI.Look.Plain), p.Name));
            b.CornerRadius = new CornerRadius(10);
            b.OnHover(h => { if (b.FontWeight.Weight != FontWeights.SemiBold.Weight) b.Background = Kit.Cream(h ? 0.06 : 0); });
            all[p.Id] = b;
            tabs.Children.Add(b);
        }
        Now("account");
        scroll.ViewChanged += (_, _) =>
        {
            // Scrolled by hand, the list follows.
            if (Environment.TickCount64 - chosen < 900) return;
            Now(Parts.Last(p => p.Id == "account" || At(made[p.Id]) <= scroll.VerticalOffset + 60).Id);
        };
        var body = new Grid
        {
            ColumnSpacing = 36, MaxWidth = 1040 + Gutter * 2, Padding = new Thickness(Gutter, 0, Gutter, 0), Margin = new Thickness(0, 26, 0, 0),
            ColumnDefinitions = { new ColumnDefinition { Width = new GridLength(190) }, new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) } },
            Children = { tabs, scroll },
        };
        Grid.SetColumn(scroll, 1);
        // At the left, where a stretched box with a limit would sit in the middle.
        body.HorizontalAlignment = HorizontalAlignment.Left;
        var g = new Grid { RowDefinitions = { new RowDefinition { Height = GridLength.Auto }, new RowDefinition { Height = new GridLength(1, GridUnitType.Star) } } };
        g.SizeChanged += (_, e) => body.Width = Math.Min(body.MaxWidth, e.NewSize.Width);
        var head = Header("Settings");
        head.Padding = new Thickness(0, Top, 0, 0);
        Grid.SetRow(body, 1);
        g.Children.Add(head);
        g.Children.Add(body);
        return g;
    }

    static Border Tab(string glyph, string name)
    {
        var icon = Ui.Icon(glyph, 15);
        icon.Width = 18;
        icon.VerticalAlignment = VerticalAlignment.Center;
        var t = new TextBlock { Text = name, FontSize = 14, VerticalAlignment = VerticalAlignment.Center };
        return new Border { Child = Ui.Row(11, icon, t), Height = 38, Padding = new Thickness(12, 0, 12, 0), Background = Kit.Clear };
    }

    /// A choice, saved to the account as it's made.
    void Save(Action<UserPrefs> change)
    {
        if (prefs is not { } p || State.Api is not { } api) { State.Say("Your settings haven’t loaded yet"); return; }
        change(p);
        App.OnUi(async () =>
        {
            try { await api.SetPrefs(p); }
            catch (Exception e)
            {
                State.Say($"Couldn’t save: {e.Message}");
                // Back to what the server has.
                Reload(quiet: true);
            }
        });
    }

    // Account

    void People()
    {
        people.Children.Clear();
        if (State.Profile is not { } me) return;
        var all = State.Profiles;
        var rows = new List<UIElement>();
        void Person(string name, string? detail, UIElement face, Action open)
        {
            var words = Ui.Column(2, Ui.Text(name, 14, FontWeights.Medium));
            if (!string.IsNullOrEmpty(detail)) words.Children.Add(Ui.Secondary(detail, 12.5));
            words.VerticalAlignment = VerticalAlignment.Center;
            var more = Ui.Icon(Glyph.Right, 11, Theme.SecondaryText);
            more.VerticalAlignment = VerticalAlignment.Center;
            var g = Kit.Columns(14, (face, false), (words, true), (more, false));
            g.Background = Kit.Clear;
            rows.Add(Kit.Named(Kit.Wide(Kit.Button(g, open, UI.Look.Plain)), name));
        }
        foreach (var p in all.CanManage ? all.List : [me])
            Person(p.Name, p.About(p.Id == me.Id), Faces.Face(p, 42), () => all.Page = new ProfilePage(ProfileAsk.Edit, p.Id));
        if (all.CanManage) Person("Add profile", null, Faces.Add(42), () => all.Page = new ProfilePage(ProfileAsk.Add));
        if (all.List.Count > 1 || me.HasPin)
        {
            const string off = "This PC opens on the last profile used", yes = "Every time Wren TV opens on this PC";
            Grid row = null!;
            row = Kit.Toggle("Ask who’s watching", ProfileStore.Asks ? yes : off, ProfileStore.Asks, on =>
            {
                Store.Set(ProfileStore.AskKey, on);
                if (Find<StackPanel>(row)?.Children.OfType<TextBlock>().LastOrDefault() is { } t) t.Text = on ? yes : off;
            });
            rows.Add(row);
        }
        people.Children.Add(Kit.Section("Profiles", null, all.CanManage ? "Only the main profile sees this list. Everyone else can change their own name, monster and PIN." : null, [.. rows]));
    }

    static StackPanel Account()
    {
        var words = Ui.Column(2, Ui.Title(State.ViewerName, 18), Ui.Secondary(State.AccountEmail ?? State.User?.Username ?? "", 12.5));
        words.VerticalAlignment = VerticalAlignment.Center;
        var leave = Kit.Soft("Sign out", async () =>
        {
            if (await Overlay.Confirm("Sign out?", "You’ll need to sign in again to watch.", "Sign out")) State.SignOut();
        });
        leave.VerticalAlignment = VerticalAlignment.Center;
        var acts = Ui.Row(8);
        if (State.Account != null) acts.Children.Add(Kit.Soft("Switch server", State.SwitchServer));
        if (State.IsAdmin && State.Api is { } api) acts.Children.Add(Kit.Soft("Manage server", () => Ui.Open(api.BaseUrl)));
        return Kit.Section("Account", null, null, Kit.Columns(16, (Faces.Viewer(52), false), (words, true), (leave, false)), Kit.Setting("Server", State.Server?.Name, acts));
    }

    // Trackers

    int asked;

    async Task Trackers()
    {
        var turn = ++asked;
        while (State.Api is { } api)
        {
            List<(Tracker Tracker, TrackerStatus Status)> list;
            try { list = await api.Trackers(); } catch (Exception e) { Log.Write("trackers: " + e.Message); return; }
            if (turn != asked) return;
            trackers.Children.Clear();
            foreach (var (t, s) in list) if (s.Available || s.Linked) trackers.Children.Add(Section(t, s));
            // Waiting on approval or an import.
            if (!list.Any(x => x.Status.Busy)) return;
            await Task.Delay(3000);
            if (turn != asked || !IsLoaded) return;
        }
    }

    readonly Dictionary<string, string> wrong = [];

    /// Linking a tracker: what's watched here is sent there, its history
    /// imported, and the watchlists kept alike.
    StackPanel Section(Tracker t, TrackerStatus s)
    {
        var api = State.Api!;
        void Act(Func<Task> f) => App.OnUi(async () =>
        {
            try { await f(); wrong.Remove(t.Id); } catch (Exception e) { wrong[t.Id] = e.Message; }
            await Trackers();
        });
        var rows = new List<UIElement>();
        if (s.Linked && s.Account is { } a)
        {
            var import = Kit.Soft("Import history again", () => Act(() => api.TrackerImport(t)));
            import.IsEnabled = !s.Bringing;
            rows.Add(Kit.Setting($"Linked to {(string.IsNullOrEmpty(a.Username) ? t.Name : a.Username)}", null, Ui.Row(8, import, Kit.Soft("Disconnect", () => Act(() => api.TrackerUnlink(t))))));
            rows.Add(Kit.Toggle($"Send what I watch to {t.Name}", null, a.Scrobble, on => Act(() => api.TrackerScrobble(t, on))));
            if (a.Watchlist is { } both) rows.Add(Kit.Toggle("Sync my watchlist", Tracker.WatchlistNote(t.Name), both, on => Act(() => api.TrackerWatchlist(t, on))));
        }
        else if (s.Waiting && s.Pending is { } p)
        {
            var code = Ui.Text(p.UserCode, 18, FontWeights.SemiBold);
            code.FontFamily = new FontFamily("Cascadia Mono, Consolas");
            code.IsTextSelectionEnabled = true;
            code.VerticalAlignment = VerticalAlignment.Center;
            code.Margin = new Thickness(0, 0, 8, 0);
            rows.Add(Kit.Setting("Enter this code", p.Url.Replace("https://", ""), Ui.Row(8, code, Kit.Soft("Open", () => Visit(p)), Kit.Soft("Cancel", () => Act(() => api.TrackerCancelLink(t))))));
        }
        else
            rows.Add(Kit.Setting("Not linked", null, Kit.Soft("Connect", () => Act(async () =>
            {
                await api.TrackerLink(t);
                if ((await api.Trackers()).FirstOrDefault(x => x.Tracker.Id == t.Id).Status?.Pending is { } now) Visit(now);
            }))));
        var note = wrong.GetValueOrDefault(t.Id) ?? s.Note(t.Name);
        return Kit.Section(t.Name, null, t.Id == "trakt" ? $"{note}\n{Tracker.TraktCredit}" : note, [.. rows]);
    }

    static void Visit(TrackerPending p)
    {
        if (Uri.TryCreate(p.UrlComplete ?? p.Url, UriKind.Absolute, out var u) && u.Scheme is "https" or "http") Ui.Open(u!);
    }

    // The rest

    StackPanel Playback()
    {
        var p = prefs ?? new UserPrefs { AudioLanguage = "en" };
        var list = Languages.Common.Select(l => (l.Code, l.Name)).ToList();
        var rows = new List<UIElement>
        {
            Kit.Setting("Audio language", "Movies and episodes start in it when they have it",
                Kit.PickField(list.Prepend(("", "The file’s own")), p.AudioLanguage, k => Save(x => x.AudioLanguage = k))),
            Kit.Setting("Subtitles", "Found online when a file has none that fit", Kit.PickField(list.Prepend(("", "Off")), p.SubtitleLanguage ?? "", k => Save(x => x.SubtitleLanguage = k))),
            Kit.Toggle("Forced subtitles", "Foreign-language lines and signs, even with subtitles off", p.ForcedSubtitles ?? true, on => Save(x => x.ForcedSubtitles = on)),
            Kit.Toggle("Subtitles with foreign audio", "In your audio language, when a title plays in another", p.ForeignAudioSubtitles ?? true, on => Save(x => x.ForeignAudioSubtitles = on)),
        };
        if (!Player.Mpv.Available) rows.Add(Ui.Error(Player.Mpv.LoadError ?? "The player couldn’t be loaded."));
        return Kit.Section("Playback", null, $"{(State.Profile == null ? "Saved to your account" : "Saved to your profile")}, so it applies on every device.", [.. rows]);
    }

    static StackPanel Look() => Kit.Section("Subtitle style", null,
        "Kept on this PC. Subtitles that are pictures (from Blu-rays and DVDs), and some with a design of their own, only change size and height.", new SubtitlePreview(), new SubtitleStyleRows());

    StackPanel Watching()
    {
        var after = prefs?.ContinueAfter ?? 30;
        var known = UserPrefs.ContinueAfters.Select(c => (c.Seconds.ToString(), c.Label)).ToList();
        if (known.All(k => k.Item1 != after.ToString())) known.Add((after.ToString(), $"{after} seconds"));
        return Kit.Section("Watching", null, null,
            Kit.Setting("Counts as watched at", "How far in a movie or episode is done",
                Kit.PickField(UserPrefs.WatchedPercents.Select(n => (n.ToString(), $"{n}%")), (prefs?.WatchedPercent ?? 90).ToString(), k => Save(p => p.WatchedPercent = int.Parse(k)))),
            Kit.Setting("Add to Continue Watching after", "How long you watch before it’s there", Kit.PickField(known, after.ToString(), k => Save(p => p.ContinueAfter = int.Parse(k)))));
    }

    StackPanel Browsing()
    {
        // Real posters to show the sizes with.
        var row = Ui.Row(10);
        void Show()
        {
            row.Children.Clear();
            var w = Math.Round(PosterSize.Width(150) * 0.56);
            row.Height = Math.Round(w * 1.5);
            foreach (var p in samples ?? [])
                row.Children.Add(new Border { Width = w, Height = w * 1.5, CornerRadius = new CornerRadius(8), Background = new SolidColorBrush(Tokens.Raised), Child = Cards.Picture(p, "w342", 220) });
        }
        Show();
        if (samples == null)
            App.OnUi(async () =>
            {
                samples = [];
                try
                {
                    var page = await State.Api!.Layout("home", limit: 6);
                    samples = page.Rows.SelectMany(r => (r.Titles ?? []).Select(t => t.PosterPath).Concat((r.Items ?? []).Select(i => i.PosterPath))).OfType<string>().Distinct().Take(8).ToList();
                }
                catch { }
                Show();
            });
        var clip = new ScrollViewer { Content = row, HorizontalScrollMode = ScrollMode.Disabled, HorizontalScrollBarVisibility = ScrollBarVisibility.Hidden, VerticalScrollMode = ScrollMode.Disabled, VerticalScrollBarVisibility = ScrollBarVisibility.Disabled, IsHitTestVisible = false, IsTabStop = false };
        var size = Kit.Setting("Poster size", "How big posters and tiles are", Kit.Segments(PosterSize.All, PosterSize.Now, k =>
        {
            PosterSize.Set(k);
            if (prefs != null) prefs.PosterSize = k;
            Show();
        }));
        return Kit.Section("Browsing", null, "The poster size is saved to your account, so every app you sign in to uses it.",
            Ui.Column(16, size, clip),
            Kit.Setting("Page layouts", "Choose the rows on Home, Movies and TV Shows, and their order", Kit.Soft("Edit", () => App.Shell?.Push(new LayoutsPage()))),
            Kit.Setting("My catalogs", "Lists and addon catalogs only you see", Kit.Soft("Open", () => App.Shell?.Push(new CatalogsPage()))));
    }

    static StackPanel About()
    {
        var acts = Ui.Row(8);
        var row = Kit.Setting($"Version {Updates.CurrentLabel}", " ", acts);
        var status = Find(row)!;
        void Say() => status.Text = Updates.Available is { } u ? $"Version {u.Version} is ready to install" : "Updates install from here, or when the app offers them";
        Say();
        Button check = null!;
        check = Kit.Soft(Updates.Available == null ? "Check for updates" : "Update", async () =>
        {
            if (Updates.Available == null)
            {
                check.IsEnabled = false;
                status.Text = "Checking…";
                var ok = await Updates.Check();
                check.IsEnabled = true;
                if (!ok) { status.Text = "Couldn’t check for updates. Try again later."; return; }
                if (Updates.Available == null) { status.Text = "You’re up to date."; return; }
                Say();
            }
            App.Shell?.OfferUpdate(asked: true);
        });
        acts.Children.Add(check);
        acts.Children.Add(Kit.Soft("Release notes", () => Ui.Open(new Uri(Updates.ReleasesPage))));
        return Kit.Section("Wren TV for Windows", null, null, row);
        static TextBlock? Find(Grid g) => g.Children.OfType<StackPanel>().First().Children.OfType<TextBlock>().LastOrDefault();
    }
}

/// Signs in a TV showing a code: to this account, or to this server as you.
/// A TV that doesn't know a server yet shows an account code; one connected
/// by address to a server with its own usernames shows that server's.
sealed class LinkTv : StackPanel
{
    static AppState State => App.State;
    string code = "";

    public LinkTv() => Draw();

    static string You => State.ViewerName.Length > 0 ? State.ViewerName : "you";

    void Draw(string? error = null, string? linked = null)
    {
        Children.Clear();
        if (linked != null)
        {
            Children.Add(Kit.Section("Sign in a TV", null, null, Kit.Setting($"{linked} is signed in as {You}", null, Kit.Soft("Sign in another", () => { code = ""; Draw(); }))));
            return;
        }
        var box = Kit.Field("ABCD-EFGH", code, 44);
        Kit.Named(box, "Code");
        box.Width = 200;
        box.FontSize = 17;
        box.CharacterCasing = CharacterCasing.Upper;
        box.FontFamily = new FontFamily("Cascadia Mono, Consolas");
        Button go = null!;
        var busy = false;
        void Ready() => go.IsEnabled = !busy && Normalize(box.Text).Length == 8 && State.Api != null;
        async void Look()
        {
            if (busy || Normalize(box.Text) is not { Length: 8 } c || State.Api is not { } api) return;
            busy = true;
            Ready();
            try
            {
                // The account's own token, for the account service only.
                var token = api.Auth?.AccountSession != null ? await api.Auth.AccountToken() : null;
                var client = new AccountClient(SupabaseInfo.WrenTV);
                string? device = null;
                Exception? first = null;
                var account = false;
                if (token != null)
                    try { device = await client.LinkDevice(c, true, token); account = true; } catch (Exception e) { first = e; }
                if (!account)
                {
                    // Not an account code: one from this server's own sign-in.
                    try
                    {
                        var info = await api.PairInfo(c);
                        if (info.Approved) { Draw("This code was already used. Get a new one on the TV."); return; }
                        device = info.Device;
                    }
                    catch (Exception e) { Draw((first ?? e).Message); return; }
                }
                var name = string.IsNullOrEmpty(device) ? "TV" : device;
                var ok = await Overlay.Confirm("Sign in this TV?", account
                    ? $"{name} will be signed in to your Wren TV account ({State.AccountEmail ?? "this account"}) and open your servers."
                    : $"{name} will be signed in to {State.Server?.Name ?? "this server"} as {You}.", "Sign In", red: false);
                if (!ok) return;
                if (account) await client.LinkDevice(c, false, token!); else await api.ApprovePair(c);
                Draw(linked: name);
            }
            catch (Exception e) { Draw(e.Message); }
            finally { busy = false; Ready(); }
        }
        go = Kit.Primary("Continue", Look);
        box.TextChanged += (_, _) => { code = box.Text; Ready(); };
        Kit.OnEnter(box, Look);
        Ready();
        Children.Add(Kit.Section("Sign in a TV", null, error, Ui.Column(14,
            Ui.Column(2, Ui.Text("Type the code on your TV", 14, FontWeights.Medium), Ui.Secondary("On the TV, choose Sign in with your phone", 12.5)), Ui.Row(10, box, go))));
    }

    /// Codes are 8 characters; the TV shows them as ABCD-EFGH. A pasted link's
    /// code is used, never its address.
    static string Normalize(string s)
    {
        var i = s.IndexOf("code=", StringComparison.OrdinalIgnoreCase);
        if (i >= 0) s = s[(i + 5)..].Split('&')[0];
        const string alpha = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789";
        return new string(s.ToUpperInvariant().Where(alpha.Contains).ToArray());
    }
}
