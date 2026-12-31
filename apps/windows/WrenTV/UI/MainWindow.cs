using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Windows.System;
using WrenTV.Core;

namespace WrenTV.UI;

/// The app's one window: sign-in until there's a server, then every page under
/// the menu. Profiles, players, sheets and menus lie over all of it.
sealed class MainWindow : Window
{
    static AppState State => App.State;

    readonly Grid root = new() { Background = new SolidColorBrush(Tokens.Background) };
    /// The pages, or sign-in.
    readonly Grid body = new();
    readonly Grid pages = new();
    readonly ProfileLayer people = new();
    readonly Grid players = new();
    /// What drags the window where there's no menu to do it.
    readonly Grid strip = new() { Height = 12, VerticalAlignment = VerticalAlignment.Top, Margin = new Thickness(0, 0, 150, 0), Background = Kit.Clear };
    readonly Button back;
    readonly TopMenu menu;

    /// The page chosen in the menu, what search found, and what was opened from either.
    Page? first;
    SearchPage? results;
    readonly List<Page> over = [];
    string? section;
    string shape = "", viewer = "";

    public MainWindow()
    {
        Title = "Wren TV";
        AppWindow.SetIcon(System.IO.Path.Combine(AppContext.BaseDirectory, "Assets", "WrenTV.ico"));
        var size = Store.Get<int[]>("windowSize") is [var w, var h] && w > 600 && h > 400 ? (w, h) : (1400, 880);
        AppWindow.Resize(new Windows.Graphics.SizeInt32(size.Item1, size.Item2));
        AppWindow.Changed += (_, a) =>
        {
            if (a.DidSizeChange && AppWindow.Presenter is OverlappedPresenter { State: OverlappedPresenterState.Restored })
                Store.Set("windowSize", new[] { AppWindow.Size.Width, AppWindow.Size.Height });
        };
        // Pages run to the window's top edge; only its buttons sit over them.
        ExtendsContentIntoTitleBar = true;
        if (AppWindow.TitleBar is { } tb)
        {
            tb.PreferredHeightOption = TitleBarHeightOption.Tall;
            tb.ButtonBackgroundColor = tb.ButtonInactiveBackgroundColor = Kit.ClearColor;
            tb.ButtonForegroundColor = Theme.Cream;
        }

        menu = new TopMenu(tag => Select(tag, force: true)) { Visibility = Visibility.Collapsed };
        back = Kit.Named(Kit.Button(Glyph.Left, () => Back(), Look.Round, size: 40), "Back");
        back.Margin = new Thickness(28, 72, 0, 0);
        back.HorizontalAlignment = HorizontalAlignment.Left;
        back.VerticalAlignment = VerticalAlignment.Top;
        back.Visibility = Visibility.Collapsed;
        // The window can only be dragged by one thing: under it nothing can be clicked.
        foreach (var e in new UIElement[] { body, menu, back, people, players, Overlay.Root, strip }) root.Children.Add(e);
        root.RequestedTheme = ElementTheme.Dark;
        Content = root;
        SetTitleBar(strip);

        root.AddHandler(UIElement.PointerPressedEvent, new PointerEventHandler((_, e) =>
        {
            if (e.GetCurrentPoint(root).Properties.IsXButton1Pressed && (Overlay.Close() || Back())) e.Handled = true;
        }), true);
        // Accelerators show their names as tips, which the app does itself.
        root.KeyboardAcceleratorPlacementMode = KeyboardAcceleratorPlacementMode.Hidden;
        void Key(VirtualKey key, VirtualKeyModifiers with, Func<bool> f)
        {
            var k = new KeyboardAccelerator { Key = key, Modifiers = with };
            k.Invoked += (_, a) => a.Handled = f();
            root.KeyboardAccelerators.Add(k);
        }
        Key(VirtualKey.Left, VirtualKeyModifiers.Menu, () => !Overlay.Busy && Back());
        Key(VirtualKey.F, VirtualKeyModifiers.Control, () =>
        {
            if (menu.Visibility == Visibility.Collapsed || Covered || Overlay.Busy) return false;
            menu.Search.Focus(FocusState.Keyboard);
            menu.Search.SelectAll();
            return true;
        });
        // Escape closes what's open over the page, then goes back.
        root.PreviewKeyDown += (_, e) =>
        {
            if (e.Key != VirtualKey.Escape) return;
            if (Overlay.Close()) { e.Handled = true; return; }
            if (player != null) return;
            if (people.Open) { e.Handled = people.Escape(); return; }
            if (ReferenceEquals(FocusManager.GetFocusedElement(root.XamlRoot), menu.Search) && menu.Search.Text.Length > 0) { menu.Search.Text = ""; e.Handled = true; return; }
            e.Handled = Back();
        };

        var typing = 0;
        menu.Search.TextChanged += async (_, _) =>
        {
            // Results follow the typing, once it pauses.
            var gen = ++typing;
            if (menu.Search.Text.Length > 0) await Task.Delay(300);
            if (gen == typing) Find(menu.Search.Text.Trim());
        };

        // A new version is offered at every start, and once a day while the app stays open.
        Updates.Found += () => App.OnUi(() => OfferUpdate());
        root.Loaded += (_, _) => OfferUpdate();
        daily.Tick += (_, _) => { _ = Updates.Check(); };
        daily.Start();

        State.Said += Overlay.Say;
        State.Changed += Rebuild;
        State.ViewerLeft += () =>
        {
            player?.Close();
            Overlay.Close();
        };
        State.Profiles.Changed += () =>
        {
            people.Update();
            menu.ShowFace();
            Dragged();
        };
        State.Downloads.Changed += Downloading;
        State.Refreshed += () =>
        {
            // Players say this as they close: an update may have waited for it.
            App.OnUi(() => OfferUpdate());
            foreach (var p in Everything())
            {
                if (!p.ReloadsOnRefresh) continue;
                if (p == TopPage) p.Reload(quiet: true); else p.Stale = true;
            }
        };
        // Limits, live TV and the profiles may have changed while it was away.
        Activated += (_, a) =>
        {
            if (IsFullScreen) OnTop(ShortOfScreen && a.WindowActivationState != WindowActivationState.Deactivated);
            if (a.WindowActivationState == WindowActivationState.Deactivated || State.User == null || Environment.TickCount64 - checkedAt < 30_000) return;
            checkedAt = Environment.TickCount64;
            App.OnUi(async () => { await State.RefreshStatus(); if (State.User != null) RefreshMenu(); });
        };
        Closed += (_, _) => { daily.Stop(); player?.Close(); };
        Rebuild();
    }

    long checkedAt = Environment.TickCount64;
    readonly DispatcherTimer daily = new() { Interval = TimeSpan.FromHours(24) };
    bool offering;
    string? offered;

    /// Offers the new version, if there is one: never while something plays,
    /// and once per version unless someone asks.
    public async void OfferUpdate(bool asked = false)
    {
        if (Updates.Available is not { } u || offering || root.XamlRoot == null) return;
        if (player != null || people.Open && !asked) return;
        if (!asked && (offered == u.Version || Updates.Skipped == u.Version)) return;
        offering = true;
        try
        {
            await UpdateDialog.Show(root.XamlRoot, u);
            offered = u.Version;
        }
        // Another dialog is open: it's offered again later.
        catch (Exception e) { Log.Write("update offer: " + e.Message); }
        finally { offering = false; }
    }

    bool downloading;

    void Downloading()
    {
        var on = State.Downloads.Items.Any(x => x.Active);
        if (on == downloading) return;
        downloading = on;
        menu.ShowFace();
    }

    // The player, over the whole window

    Cover? player;
    /// Something plays over the pages.
    public bool Watching => player != null;
    bool Covered => player != null || people.Open;

    public void Play(PlayTarget t)
    {
        // Downloads play without a connection; the spot still goes to the server when there is one.
        if (State.Api == null && t.LocalFile == null) return;
        ShowPlayer(new PlayerView(t, State.Api ?? new WrenTVApi(new Uri("http://localhost:32500"))));
    }

    public void Watch(LiveChannel c, List<LiveChannel> channels)
    {
        if (State.Api is { } api) ShowPlayer(new LivePlayerView(c, channels, api));
    }

    public void ShowPlayer(Cover p)
    {
        player?.Close();
        Overlay.Close();
        player = p;
        // The pages stay as they were, but take no keys or drawing time.
        body.Visibility = Visibility.Collapsed;
        menu.Visibility = back.Visibility = Visibility.Collapsed;
        players.Children.Add(p);
        Dragged();
        p.Closed += () =>
        {
            players.Children.Remove(p);
            if (player != p) return;
            player = null;
            FullScreen(false);
            body.Visibility = Visibility.Visible;
            Chrome();
            Rest();
            // The server hears where it stopped before the pages ask.
            App.OnUi(async () => { await Task.Delay(600); State.Bump(); });
        };
    }

    public bool IsFullScreen => AppWindow.Presenter.Kind == AppWindowPresenterKind.FullScreen;

    public void FullScreen(bool on)
    {
        if (on == IsFullScreen) return;
        if (!on) OnTop(false);
        AppWindow.SetPresenter(on ? AppWindowPresenterKind.FullScreen : AppWindowPresenterKind.Overlapped);
        if (on) App.OnUi(async () => { for (var i = 0; i < 4 && IsFullScreen; i++) { await Task.Delay(i == 0 ? 50 : 250); if (IsFullScreen) { ToHeight(); ToEdges(); } } });
    }

    /// Full screen leaves out the screen's last row, one of the ways the player
    /// tries with F8. A window that covers a screen exactly can skip Windows'
    /// own drawing and go straight to the graphics card.
    public bool ShortOfScreen { get; private set; }

    public void SetShort(bool on)
    {
        if (on == ShortOfScreen) return;
        ShortOfScreen = on;
        if (!IsFullScreen) return;
        OnTop(on);
        ToHeight();
        ToEdges();
    }

    void ToHeight()
    {
        var screen = DisplayArea.GetFromWindowId(AppWindow.Id, DisplayAreaFallback.Nearest).OuterBounds;
        var height = screen.Height - (ShortOfScreen ? 1 : 0);
        if (AppWindow.Position.X == screen.X && AppWindow.Position.Y == screen.Y && AppWindow.Size.Width == screen.Width && AppWindow.Size.Height == height) return;
        OnTop(ShortOfScreen);
        SetWindowPos(WinRT.Interop.WindowNative.GetWindowHandle(this), IntPtr.Zero, screen.X, screen.Y, screen.Width, height, 0x0014);
        Log.Write($"full screen: {AppWindow.Size.Width}x{AppWindow.Size.Height} at {AppWindow.Position.X},{AppWindow.Position.Y} on {screen.Width}x{screen.Height}");
    }

    /// The taskbar only makes way by itself for a window that covers the screen.
    void OnTop(bool on)
    {
        if (on == onTop) return;
        onTop = on;
        var window = WinRT.Interop.WindowNative.GetWindowHandle(this);
        SetWindowPos(window, on ? -1 : -2, 0, 0, 0, 0, 0x0013);
        try
        {
            var bar = (ITaskbarList2)Activator.CreateInstance(Type.GetTypeFromCLSID(new Guid("56FDF344-FD6D-11d0-958A-006097C9A090"))!)!;
            bar.HrInit();
            bar.MarkFullscreenWindow(window, on);
        }
        catch (Exception e) { Log.Write("taskbar: " + e.Message); }
    }

    bool onTop;

    [System.Runtime.InteropServices.ComImport, System.Runtime.InteropServices.Guid("602D4995-B13A-429b-A66E-1935E44F4317"), System.Runtime.InteropServices.InterfaceType(System.Runtime.InteropServices.ComInterfaceType.InterfaceIsIUnknown)]
    interface ITaskbarList2
    {
        void HrInit();
        void AddTab(IntPtr window);
        void DeleteTab(IntPtr window);
        void ActivateTab(IntPtr window);
        void SetActiveAlt(IntPtr window);
        void MarkFullscreenWindow(IntPtr window, [System.Runtime.InteropServices.MarshalAs(System.Runtime.InteropServices.UnmanagedType.Bool)] bool on);
    }

    /// WinUI puts the page a pixel down in a window whose title bar is the
    /// app's own, for the window's line, and in full screen too, where it's a
    /// black edge along the top. This puts it back over the whole window; WinUI
    /// places it again by itself when the window changes size.
    void ToEdges()
    {
        var window = WinRT.Interop.WindowNative.GetWindowHandle(this);
        var page = FindWindowEx(window, IntPtr.Zero, "Microsoft.UI.Content.DesktopChildSiteBridge", null);
        if (!IsFullScreen || page == IntPtr.Zero || !GetClientRect(window, out var all) || !GetWindowRect(page, out var now) || !GetWindowRect(window, out var outer)) return;
        if (now.Left == outer.Left && now.Top == outer.Top && now.Right - now.Left == all.Right && now.Bottom - now.Top == all.Bottom) return;
        SetWindowPos(page, IntPtr.Zero, 0, 0, all.Right, all.Bottom, 0x0014); // as it is in the order, without taking the keyboard
        Log.Write($"full screen: page moved from {now.Left - outer.Left},{now.Top - outer.Top}, {now.Right - now.Left}x{now.Bottom - now.Top} to {all.Right}x{all.Bottom}");
    }

    struct Box { public int Left, Top, Right, Bottom; }
    [System.Runtime.InteropServices.DllImport("user32.dll", CharSet = System.Runtime.InteropServices.CharSet.Unicode)] static extern IntPtr FindWindowEx(IntPtr parent, IntPtr after, string kind, string? name);
    [System.Runtime.InteropServices.DllImport("user32.dll")] static extern bool GetClientRect(IntPtr window, out Box box);
    [System.Runtime.InteropServices.DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr window, out Box box);
    [System.Runtime.InteropServices.DllImport("user32.dll")] static extern bool SetWindowPos(IntPtr window, IntPtr after, int x, int y, int width, int height, uint how);

    /// What the window is dragged by just now.
    void Dragged() => SetTitleBar(Covered || menu.Visibility == Visibility.Collapsed ? strip : menu.DragArea);

    // Pages

    /// Rebuilds the window for the sign-in state. The pages survive changes
    /// that only touch the menu (libraries, streaming, live TV).
    void Rebuild()
    {
        if (State.Restoring) { Shape("restoring", () => Kit.Spinner(40)); return; }
        if (State.Profiles.Waiting != null) { Shape("waiting", () => new Grid()); return; }
        if (State.User == null || State.Api == null || State.AccessIssue != null)
        {
            if (shape == "downloads") return;
            if (shape == "signin" && body.Children.FirstOrDefault() is SignInView v) v.Render();
            else Shape("signin", () => new SignInView());
            return;
        }
        // Everything starts over for each person.
        if (shape != "pages" || viewer != State.User.Id)
        {
            Shape("pages", () => pages, force: true);
            viewer = State.User.Id;
            Select("home", force: true);
        }
        RefreshMenu();
    }

    void Shape(string s, Func<UIElement> make, bool force = false)
    {
        if (shape == s && !force) return;
        shape = s;
        viewer = "";
        pages.Children.Clear();
        over.Clear();
        (first, results, section) = (null, null, null);
        menu.Search.Text = "";
        body.Children.Clear();
        body.Children.Add(make());
        Chrome();
    }

    /// The menu and Back, as the page on show has them.
    void Chrome()
    {
        if (player != null) return;
        menu.Visibility = shape == "pages" ? Visibility.Visible : Visibility.Collapsed;
        back.Visibility = over.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        menu.Solid = TopPage?.Solid == true;
        Dragged();
    }

    public void PageMoved(Page p) { if (p == TopPage) menu.Solid = p.Solid; }

    void RefreshMenu()
    {
        var items = new List<(string, string)> { ("home", "Home") };
        // The same pages in the same order as every Wren TV app. Where
        // everything plays there are no libraries to pick from: just movies
        // and shows.
        if (State.CanStream) { items.Add(("movies", "Movies")); items.Add(("shows", "TV Shows")); }
        else foreach (var l in State.Libraries) items.Add(("lib:" + l.Id, l.Name));
        if (State.HasLiveTv) items.Add(("live", "Live TV"));
        items.Add(("collections", "Collections"));
        if (State.CanStream || State.Libraries.Any(l => l.Type == "shows")) items.Add(("calendar", "Calendar"));
        items.Add(("watchlist", "Watchlist"));
        menu.Update(items, section, results != null);
        // The page shown went away (live TV was turned off, say).
        if (section is { } s && s is not ("downloads" or "settings") && items.All(i => i.Item1 != s)) Select("home", force: true);
    }

    /// Opens a page of the menu.
    public void Select(string tag, bool force = false)
    {
        if (tag == section && !force) return;
        if (tag == section && over.Count == 0 && results == null) { first?.ToTop(); return; }
        Page? page = tag switch
        {
            "home" => new RowsPage("home", "Home", () => new HomePage()),
            "watchlist" => new WatchlistPage(),
            "movies" => new RowsPage("movies", "Movies", () => new BrowsePage("movie"), () => new BrowsePage("movie")),
            "shows" => new RowsPage("shows", "TV Shows", () => new BrowsePage("show"), () => new BrowsePage("show")),
            "collections" => new CollectionsPage(),
            "calendar" => new CalendarPage(),
            "live" => new LiveTvPage(),
            "settings" => new SettingsPage(),
            "downloads" => new DownloadsPage(),
            _ when tag.StartsWith("lib:") && State.Libraries.FirstOrDefault(l => "lib:" + l.Id == tag) is { } lib =>
                new RowsPage("library:" + lib.Id, lib.Name, () => new LibraryPage(lib), () => new LibraryPage(lib)),
            _ => null,
        };
        if (page == null) return;
        section = tag;
        first = page;
        results = null;
        over.Clear();
        menu.Search.Text = "";
        ShowTop();
        RefreshMenu();
        Rest();
    }

    /// The keyboard stays with the page. When what was clicked goes away, it
    /// would otherwise jump to the first thing there is, the search box.
    void Rest()
    {
        if (TopPage is not { } p) return;
        if (p.IsLoaded) { p.Focus(FocusState.Programmatic); return; }
        void Once(object sender, RoutedEventArgs e)
        {
            p.Loaded -= Once;
            if (p == TopPage && !Covered && !Overlay.Busy) p.Focus(FocusState.Programmatic);
        }
        p.Loaded += Once;
    }

    /// What matches, in place of the page: clearing the box returns to it.
    void Find(string q)
    {
        if (shape != "pages") return;
        if (q.Length == 0)
        {
            if (results == null) return;
            results = null;
            over.Clear();
        }
        else
        {
            if (results is { } r) r.Search(q); else results = new SearchPage(q);
            over.Clear();
        }
        ShowTop();
        RefreshMenu();
    }

    public Page? TopPage => over.LastOrDefault() ?? results ?? first;
    IEnumerable<Page> Everything() => new[] { first, results }.OfType<Page>().Concat(over);

    public void Push(Page page)
    {
        page.Sub = true;
        over.Add(page);
        ShowTop();
        Rest();
    }

    public bool Back()
    {
        if (player != null) { player.Close(); return true; }
        if (over.Count == 0) return false;
        over.RemoveAt(over.Count - 1);
        if (over.Count == 0 && shape == "downloads") { shape = ""; Rebuild(); return true; }
        ShowTop();
        Rest();
        return true;
    }

    void ShowTop()
    {
        Overlay.Close();
        if (pages.Children.FirstOrDefault() != TopPage)
        {
            pages.Children.Clear();
            if (TopPage is { } p) pages.Children.Add(p);
        }
        Chrome();
    }

    /// Downloads play without a server, so they're reachable before signing in.
    public void ShowDownloads()
    {
        Shape("downloads", () => pages, force: true);
        Push(new DownloadsPage());
    }
}
