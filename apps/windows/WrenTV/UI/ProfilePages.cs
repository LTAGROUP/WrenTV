using System.Numerics;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Media.Animation;
using Microsoft.UI.Xaml.Shapes;
using Windows.System;
using Windows.UI;
using WrenTV.Core;

namespace WrenTV.UI;

/// The pages about profiles over whatever the app is showing, and the greeting
/// while someone's pages load.
sealed class ProfileLayer : Grid
{
    static ProfileStore Store => App.State.Profiles;
    ProfilePages? pages;
    ProfilePage? shown;
    Grid? greeting;

    public ProfileLayer() => Visibility = Visibility.Collapsed;

    public bool Open => pages != null || greeting != null;
    public bool Escape() => pages?.Escape() ?? true;

    public void Update()
    {
        if (Store.Page != shown)
        {
            shown = Store.Page;
            if (pages != null) Children.Remove(pages);
            pages = null;
            if (shown != null)
            {
                pages = Kit.FadeIn(new ProfilePages(shown));
                Children.Insert(0, pages);
            }
        }
        else pages?.Refreshed();
        if (Store.Greeting is { } p && greeting == null)
        {
            var name = Ui.Title($"Hi, {p.Name}", 34);
            var face = Faces.Face(p, 190);
            face.HorizontalAlignment = name.HorizontalAlignment = HorizontalAlignment.Center;
            var col = Ui.Column(22, face, name);
            col.VerticalAlignment = VerticalAlignment.Center;
            greeting = new Grid { Background = new SolidColorBrush(Tokens.Background), Children = { ProfilePages.Glow(Faces.Ground(p.Avatar, p.Color)), col } };
            Children.Add(greeting);
        }
        else if (Store.Greeting == null && greeting is { } g)
        {
            greeting = null;
            Kit.Fades(g, 300);
            g.Opacity = 0;
            g.IsHitTestVisible = false;
            App.OnUi(async () =>
            {
                await Task.Delay(320);
                Children.Remove(g);
                Visibility = Children.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
            });
        }
        Visibility = Children.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
    }
}

/// Everything about profiles, over the whole app: who's watching, the PIN,
/// adding and changing them, and setting up the first. The same pages as on
/// iPhone, iPad and Mac.
sealed class ProfilePages : Grid
{
    static AppState State => App.State;
    static ProfileStore Store => App.State.Profiles;

    enum At { Who, Manage, Edit, Pick, Name, Others, News, Pin, NewPin }
    enum Use { Open, Manage, Add }
    /// Who and Use are for a PIN; Main is whose new PIN it is.
    sealed record Step(At At, Profile? Who = null, Use Use = Use.Open, bool Main = false);

    readonly List<Step> steps = [];
    ProfileDraft draft = new();
    /// Setting up a new account: a few steps rather than one page.
    bool setup;
    bool busy;
    string? error;
    /// Goes back wherever Back is shown.
    Action? goBack;
    /// What Enter does.
    Action? enter;

    /// The app is still asking who's watching, so there's nothing behind this.
    static bool AtDoor => Store.Waiting != null;
    static List<Profile> List => Store.List;

    public ProfilePages(ProfilePage start)
    {
        Background = new SolidColorBrush(Tokens.Background);
        PreviewKeyDown += (_, e) => OnKey(e);
        SizeChanged += (_, e) =>
        {
            // The layout turns on how much room there is.
            if (e.PreviousSize.Width < 700 != e.NewSize.Width < 700 || e.PreviousSize.Height < 700 != e.NewSize.Height < 700) Render();
        };
        Profile? Find() => List.FirstOrDefault(p => p.Id == start.Id);
        switch (start.Ask)
        {
            case ProfileAsk.Who: steps.Add(new(At.Who)); break;
            case ProfileAsk.Manage: steps.Add(new(At.Manage)); break;
            case ProfileAsk.Add: steps.Add(new(At.Edit)); break;
            case ProfileAsk.News: steps.Add(new(At.News)); break;
            case ProfileAsk.Setup: StartSetup(); break;
            case ProfileAsk.Edit when Find() is { } p: draft = new(p); steps.Add(new(At.Edit)); break;
            case ProfileAsk.Open when Find() is { } p: steps.Add(new(At.Pin, p)); break;
            default: App.OnUi(async () => { await Task.Yield(); Close(); }); break;
        }
        Loaded += (_, _) => { if (Children.Count == 0) Render(); };
    }

    void StartSetup()
    {
        if (Store.Main is not { } main) { App.OnUi(async () => { await Task.Yield(); Close(); }); return; }
        setup = true;
        draft = new(main);
        steps.Clear();
        steps.Add(new(At.Name));
    }

    Step? Now => steps.LastOrDefault();
    Color Tint => Now switch
    {
        { At: At.Pin, Who: { } p } => Faces.Ground(p.Avatar, p.Color),
        { At: At.Edit or At.Pick or At.Name or At.NewPin } => Faces.Ground(draft.Avatar, draft.Color),
        _ => (State.Profile ?? List.FirstOrDefault()) is { } p ? Faces.Ground(p.Avatar, p.Color) : Tokens.Ember,
    };

    // Moving about

    void Go(Step s) { error = null; steps.Add(s); Render(); }

    void Back()
    {
        error = null;
        if (steps.Count > 1) { steps.RemoveAt(steps.Count - 1); Render(); }
        else if (AtDoor) { steps.Clear(); steps.Add(new(At.Who)); Render(); }
        else Close();
    }

    /// Back to the page a saved profile came from, or where it leads.
    void Saved()
    {
        error = null;
        var i = steps.FindLastIndex(s => s.At is At.Manage or At.Others);
        if (i >= 0) { steps.RemoveRange(i + 1, steps.Count - i - 1); Render(); }
        else if (AtDoor) { steps.Clear(); steps.Add(new(At.Who)); Render(); }
        else Close();
    }

    static void Close() => Store.Page = null;

    public bool Escape() { goBack?.Invoke(); return true; }

    /// The list was loaded again: whatever shows it is drawn again.
    public void Refreshed() { if (!busy && Now?.At is At.Who or At.Manage or At.Others && Children.Count > 0) Render(); }

    async void Run(Func<Task> f)
    {
        if (busy) return;
        busy = true;
        error = null;
        IsHitTestVisible = false;
        try { await f(); } catch (Exception e) { error = e.Message; }
        busy = false;
        IsHitTestVisible = true;
        if (IsLoaded) Render();
    }

    void Open(Profile p)
    {
        Store.Note = null;
        if (p.HasPin) { Go(new(At.Pin, p)); return; }
        Run(async () =>
        {
            try { await State.OpenProfile(p); }
            catch (WrenTVException e) when (e.PinRequired)
            {
                await State.RefreshProfiles();
                steps.Add(new(At.Pin, List.FirstOrDefault(x => x.Id == p.Id) ?? p));
            }
        });
    }

    /// Only the main profile changes the others, so it's opened first.
    void AsMain(Use use)
    {
        if (!AtDoor) { Arrived(use); return; }
        if (Store.Main is not { } main) return;
        if (main.HasPin) { Go(new(At.Pin, main, use)); return; }
        Run(async () =>
        {
            if (!Store.CanManage) await State.UnlockMainProfile(null);
            Arrived(use);
        });
    }

    void Arrived(Use use)
    {
        steps.RemoveAll(s => s.At == At.Pin);
        if (use == Use.Add) { draft = new(); Go(new(At.Edit)); } else Go(new(At.Manage));
    }

    // Pages

    double Wide => ActualWidth;
    bool Compact => ActualWidth < 700;
    bool TallEnough => ActualHeight > 700;

    void Render()
    {
        if (Now is not { } step || ActualWidth == 0) return;
        goBack = step.At is At.Who or At.Name or At.Others ? null : Back;
        enter = null;
        typed = null;
        Children.Clear();
        if (step.At == At.News) { Background = null; News(); return; }
        Background = new SolidColorBrush(Tokens.Background);
        Children.Add(Glow(Tint));
        var page = step.At switch
        {
            At.Who => Who(), At.Manage => Manage(), At.Edit => Edit(), At.Pick => Picker(), At.Name => NamePage(), At.Others => Others(),
            At.Pin => Pin(step), _ => NewPin(step.Main),
        };
        Children.Add(Kit.FadeIn(page, 200));
        page.Loaded += (_, _) =>
        {
            if (first is { IsLoaded: true } c) c.Focus(FocusState.Programmatic);
            else if (FocusManager.FindFirstFocusableElement(page) is Control x) x.Focus(FocusState.Programmatic);
            first = null;
        };
    }

    /// What has the focus when the page opens.
    Control? first;

    public static UIElement Glow(Color c) => new Border
    {
        IsHitTestVisible = false,
        Background = new RadialGradientBrush
        {
            Center = new(0.5, -0.05), GradientOrigin = new(0.5, -0.05), RadiusX = 0.7, RadiusY = 0.9,
            GradientStops = { new GradientStop { Color = Kit.Alpha(c, 0.3), Offset = 0 }, new GradientStop { Color = Kit.Alpha(c, 0), Offset = 1 } },
        },
    };

    /// The way back, the page's name and what finishes it.
    Grid Bar(bool back, string title = "", (string Name, Action Do, bool Ready)? action = null, int step = 0)
    {
        var g = new Grid { Height = 44, Margin = new Thickness(16, 48, 16, 8) };
        if (back)
        {
            var b = Kit.Round(Glyph.Left, "Back", Back);
            b.HorizontalAlignment = HorizontalAlignment.Left;
            g.Children.Add(b);
        }
        if (step > 0)
        {
            var dots = Ui.Row(7);
            for (var i = 1; i < 4; i++) dots.Children.Add(new Border { Width = 24, Height = 4, CornerRadius = new CornerRadius(2), Background = i <= step ? new SolidColorBrush(Tokens.Ember) : Kit.White(0.19) });
            dots.HorizontalAlignment = HorizontalAlignment.Center;
            dots.VerticalAlignment = VerticalAlignment.Center;
            g.Children.Add(Kit.Named(dots, $"Step {step} of 3"));
        }
        else if (title.Length > 0)
        {
            var t = Ui.Title(title, 17);
            t.HorizontalAlignment = HorizontalAlignment.Center;
            t.VerticalAlignment = VerticalAlignment.Center;
            g.Children.Add(t);
        }
        if (action is { } a)
        {
            var b = Kit.Button(a.Name, a.Do, Look.Link);
            b.FontWeight = FontWeights.SemiBold;
            b.IsEnabled = a.Ready && !busy;
            b.HorizontalAlignment = HorizontalAlignment.Right;
            g.Children.Add(b);
            enter = () => { if (b.IsEnabled) a.Do(); };
        }
        return g;
    }

    /// One of these pages: in the middle, scrolling when it has to.
    Grid Screen(Grid bar, bool top, params UIElement[] parts)
    {
        var col = new StackPanel { Padding = new Thickness(20, 6, 20, 40), VerticalAlignment = top ? VerticalAlignment.Top : VerticalAlignment.Center };
        foreach (var p in parts)
        {
            if (p is FrameworkElement { HorizontalAlignment: HorizontalAlignment.Stretch } f && p is not (Flow or StackPanel or Grid)) f.HorizontalAlignment = HorizontalAlignment.Center;
            col.Children.Add(p);
        }
        return Under(bar, new ScrollViewer { Content = col, VerticalScrollBarVisibility = ScrollBarVisibility.Auto });
    }

    static Grid Under(Grid bar, FrameworkElement rest)
    {
        var g = new Grid { RowDefinitions = { new RowDefinition { Height = GridLength.Auto }, new RowDefinition { Height = new GridLength(1, GridUnitType.Star) } } };
        g.Children.Add(bar);
        SetRow(rest, 1);
        g.Children.Add(rest);
        return g;
    }

    StackPanel Big(string text, string? lead = null)
    {
        var t = Ui.Title(text, Compact ? 30 : 38);
        t.TextWrapping = TextWrapping.WrapWholeWords;
        t.TextAlignment = TextAlignment.Center;
        var p = Ui.Column(8, t);
        if (lead != null)
        {
            var l = Ui.Secondary(lead, 14.5, 4);
            l.MaxWidth = 440;
            l.TextAlignment = TextAlignment.Center;
            p.Children.Add(l);
        }
        return p;
    }

    static T Spaced<T>(T e, double above) where T : FrameworkElement { e.Margin = new Thickness(0, above, 0, 0); return e; }

    TextBlock Problem()
    {
        var t = Ui.Text(error ?? "", 13, color: new SolidColorBrush(Theme.Bad), maxLines: 4);
        t.TextAlignment = TextAlignment.Center;
        t.HorizontalAlignment = HorizontalAlignment.Center;
        t.Margin = new Thickness(0, error == null ? 0 : 10, 0, 0);
        t.Visibility = error == null ? Visibility.Collapsed : Visibility.Visible;
        return t;
    }

    Button WideButton(string text, Action f)
    {
        var b = Kit.Primary(text, f);
        b.Width = Math.Min(400, Math.Max(200, Wide - 40));
        b.Height = 50;
        b.CornerRadius = new CornerRadius(25);
        b.FontSize = 14.5;
        return b;
    }

    /// Everyone's faces, as many across as fit, and one to add someone.
    Flow Everyone(Func<Profile, string?> badge, Func<Profile, string?> detail, string addTitle, Action add, Action<Profile> open)
    {
        var many = List.Count > 6;
        double size = Compact ? many ? 92 : 116 : many ? 118 : 146;
        var flow = new Flow
        {
            Centered = true, Gap = Compact ? many ? 18 : 26 : many ? 30 : 40, RowGap = many ? 20 : 26, MaxWidth = Compact ? 340 : many ? 880 : 960,
            HorizontalAlignment = HorizontalAlignment.Stretch,
        };
        void Cell(string name, string? about, UIElement face, Action go)
        {
            var words = Ui.Column(2, Ui.Text(name, 14.5, FontWeights.SemiBold));
            if (about != null) words.Children.Add(Ui.Secondary(about, 13));
            foreach (var t in words.Children) ((FrameworkElement)t).HorizontalAlignment = HorizontalAlignment.Center;
            var b = Kit.Named(Kit.Button(Ui.Column(11, face, words), go, Look.Plain), about == null ? name : $"{name}, {about}");
            b.Width = size;
            b.VerticalAlignment = VerticalAlignment.Top;
            Grows(b);
            flow.Children.Add(b);
        }
        foreach (var p in List)
            Cell(p.Name, detail(p), Faces.Badged(Faces.Face(p, size, true), badge(p), Math.Max(28, size * 0.27), Tokens.Background), () => open(p));
        Cell(addTitle, null, Faces.Add(size), add);
        return Spaced(flow, Compact ? 28 : 46);
    }

    /// Faces grow a little under the pointer.
    static void Grows(Button b) => b.OnHover(h => b.Scale = h && Kit.Moves ? new Vector3(1.05f, 1.05f, 1) : Vector3.One);

    Grid Who()
    {
        var parts = new List<UIElement>();
        var brand = Ui.Asset("lockup.png", 28);
        brand.HorizontalAlignment = HorizontalAlignment.Center;
        brand.Margin = new Thickness(0, 0, 0, Compact ? 24 : 40);
        parts.Add(brand);
        parts.Add(Big("Who’s watching?"));
        if (Store.Note is { } note)
            parts.Add(new Border
            {
                Child = Ui.Row(8, Ui.Icon(Glyph.Info, 14), Ui.Text(note, 13, maxLines: 3)), Background = Kit.White(0.07), CornerRadius = new CornerRadius(14), Padding = new Thickness(16, 11, 16, 11),
                Margin = new Thickness(0, 20, 0, 0), HorizontalAlignment = HorizontalAlignment.Center,
            });
        parts.Add(Everyone(p => p.HasPin ? Glyph.Lock : null, p => p.Kids ? "Kids" : null, "Add profile", () => AsMain(Use.Add), Open));
        parts.Add(Spaced(Kit.Glass("Manage profiles", () => AsMain(Use.Manage), Glyph.Edit), Compact ? 28 : 44));
        parts.Add(Problem());
        var leave = Kit.Quiet("Sign out", State.SignOut);
        leave.Padding = new Thickness(10, 10, 10, 10);
        parts.Add(Spaced(leave, 6));
        return Screen(Bar(false), false, [.. parts]);
    }

    Grid Manage() => Screen(Bar(true), false, Big("Manage profiles", "Pick one to change it."),
        Everyone(_ => Glyph.Edit, p => p.Main ? "Main profile" : p.Kids ? "Kids" : null, "Add profile", () => { draft = new(); Go(new(At.Edit)); }, p => { draft = new(p); Go(new(At.Edit)); }));

    // A new account

    /// The one thing to type on a page.
    T BigField<T>(T field) where T : Control
    {
        field.Height = 58;
        field.Width = Math.Min(400, Math.Max(200, Wide - 40));
        field.FontSize = 20;
        field.CornerRadius = new CornerRadius(14);
        field.Padding = new Thickness(18, 14, 18, 0);
        return field;
    }

    Grid NamePage()
    {
        var face = Faces.Face(draft, Compact ? 148 : 170, true);
        face.Margin = new Thickness(0, 0, 0, 22);
        var field = BigField(Kit.Field("Your name", draft.Name));
        field.MaxLength = 24;
        field.TextAlignment = TextAlignment.Center;
        var next = Spaced(WideButton("Continue", () => Go(new(At.Pick))), 14);
        next.IsEnabled = draft.Named;
        field.TextChanged += (_, _) => { draft.Name = field.Text; next.IsEnabled = draft.Named; };
        enter = () => { if (draft.Named) Go(new(At.Pick)); };
        first = field;
        return Screen(Bar(false, step: 1), false, face, Big("What should we call you?", "This is your profile. You can change it any time."), Spaced(field, 28), next);
    }

    void SaveSetup() => Run(async () =>
    {
        await State.SaveProfile(draft.Id, draft.Change(false));
        steps.Add(new(At.Others));
    });

    Grid Others() => Screen(Bar(false, step: 3), false, Big("Does anyone else watch here?", "Give them a profile, so their shows and history stay out of yours."),
        Everyone(_ => null, p => p.Kids ? "Kids" : null, "Add someone", () => { draft = new(); Go(new(At.Edit)); }, p => { draft = new(p); Go(new(At.Edit)); }),
        Spaced(WideButton(List.Count > 1 ? "Start watching" : "Just me for now", () => Run(State.EnterWaitingProfile)), 40), Problem());

    void News()
    {
        Border Behind(Border face, double pad) => new() { Child = face, CornerRadius = new CornerRadius(100), Background = new SolidColorBrush(Tokens.Panel), Padding = new Thickness(pad), VerticalAlignment = VerticalAlignment.Center };
        var middle = Behind(Faces.Face("chomp", null, "", 98, true), 5);
        middle.Margin = new Thickness(-18, 0, -18, 16);
        Canvas.SetZIndex(middle, 1);
        var faces = Ui.Row(0, Behind(Faces.Face("oogle", null, "", 86, true), 0), middle, Behind(Faces.Face("derp", null, "", 86, true), 0));
        faces.HorizontalAlignment = HorizontalAlignment.Center;
        Action close = null!;
        var started = false;
        var row = Ui.Row(10, Kit.Glass("Not now", () => close()), Kit.Primary("Set up profiles", () => { started = true; close(); }));
        row.HorizontalAlignment = HorizontalAlignment.Center;
        close = Overlay.Sheet(Card("Everyone gets a profile", faces, Note("Give each person their own history, watchlist and Simkl. Yours stays exactly as it is."), row), closed: () =>
        {
            if (started) { StartSetup(); Render(); } else Close();
        });
    }

    static StackPanel Card(string title, params UIElement[] parts)
    {
        var t = Ui.Title(title, 22);
        t.TextAlignment = TextAlignment.Center;
        t.TextWrapping = TextWrapping.WrapWholeWords;
        var p = Ui.Column(18, t);
        foreach (var x in parts) p.Children.Add(x);
        return p;
    }

    static TextBlock Note(string text)
    {
        var t = Ui.Secondary(text, 14.5, 8);
        t.TextAlignment = TextAlignment.Center;
        return t;
    }

    // Changing one

    static Border Box(params UIElement[] rows)
    {
        var p = new StackPanel();
        foreach (var r in rows)
        {
            if (p.Children.Count > 0) p.Children.Add(Kit.Line());
            p.Children.Add(r);
        }
        return new Border { Child = p, Padding = new Thickness(16, 0, 16, 0), CornerRadius = new CornerRadius(16), Background = new SolidColorBrush(Tokens.Panel), BorderBrush = Kit.White(0.06), BorderThickness = new Thickness(1) };
    }

    static Microsoft.UI.Xaml.Controls.Grid Line(string title, string? detail, UIElement control)
    {
        var g = Kit.Setting(title, detail, control);
        g.MinHeight = 56;
        g.Padding = new Thickness(0, 10, 0, 10);
        return g;
    }

    Grid Edit()
    {
        var main = Store.Main;
        var manages = Store.CanManage;
        var pick = Ui.Text(draft.Avatar == Monster.Egg ? "Pick a monster" : "Change monster", 14.5, FontWeights.Medium, new SolidColorBrush(Tokens.EmberText));
        pick.HorizontalAlignment = HorizontalAlignment.Center;
        var face = Kit.Button(Ui.Column(12, Faces.Badged(Faces.Face(draft, 128, true), Glyph.Edit, 36, Tokens.Background), pick), () => Go(new(At.Pick)), Look.Plain);
        face.HorizontalAlignment = HorizontalAlignment.Center;
        Grows(face);
        var col = Ui.Column(14, face, Problem());
        col.MaxWidth = 620;
        col.HorizontalAlignment = HorizontalAlignment.Stretch;

        var bar = Bar(true, draft.IsNew ? "New profile" : "Edit profile", (draft.IsNew ? "Create" : "Save", Save, draft.Named));
        var name = Kit.Field("Their name", draft.Name, 34);
        name.Width = 230;
        name.MaxLength = 24;
        name.TextAlignment = TextAlignment.Right;
        name.TextChanged += (_, _) =>
        {
            draft.Name = name.Text;
            if (bar.Children.OfType<Button>().LastOrDefault() is { } b) b.IsEnabled = draft.Named;
        };
        var rows = new List<UIElement> { Line("Name", null, name) };
        if (manages && !draft.Main)
        {
            rows.Add(Line("Kids’ profile", "Hides titles above a rating, unrated titles, Live TV and Settings", Kit.Switch("Kids’ profile", draft.Kids, on => { draft.Kids = on; Render(); })));
            if (draft.Kids)
            {
                rows.Add(Line("Highest rating", null, Kit.PickField(ProfileDraft.Ratings(draft.Rating), draft.Rating, r => draft.Rating = r)));
                // A child could open the main profile.
                if (main is { HasPin: false })
                {
                    var warn = new SolidColorBrush(Tokens.Warn);
                    var words = Ui.Text($"{main.Name}’s profile has no PIN, so {(draft.Named ? draft.Trimmed : "they")} could open it.", 13, color: warn, maxLines: 3);
                    words.VerticalAlignment = VerticalAlignment.Center;
                    var g = Kit.Columns(13, (Ui.Icon(Glyph.Warning, 15, warn), false), (words, true), (Kit.Button("Add PIN", () => Go(new(At.NewPin, Main: true)), Look.Link), false));
                    g.Padding = new Thickness(0, 8, 0, 8);
                    rows.Add(g);
                }
            }
        }
        col.Children.Add(Box([.. rows]));
        var pin = new List<UIElement>
        {
            Line("PIN", draft.HasPin ? "Asked for each time this profile opens" : "Anyone on this account can open this profile", Kit.Switch("PIN", draft.HasPin, on =>
            {
                if (on) Go(new(At.NewPin)); else { draft.RemovePin(); Render(); }
            })),
        };
        if (draft.HasPin)
        {
            var b = Kit.Named(Kit.Button(Line("Change PIN", null, Ui.Icon(Glyph.Right, 12, Theme.SecondaryText)), () => Go(new(At.NewPin)), Look.Plain), "Change PIN");
            b.HorizontalAlignment = HorizontalAlignment.Stretch;
            pin.Add(b);
        }
        col.Children.Add(Box([.. pin]));
        TextBlock Said(string t) { var x = Ui.Secondary(t, 13, 4); x.Margin = new Thickness(6, 0, 6, 0); return x; }
        if (draft.Main) col.Children.Add(Said("This is the main profile. It adds and removes the others, and it’s the only one that can manage the server."));
        else if (draft.IsNew) col.Children.Add(Said("Starts with an empty history, watchlist and settings."));
        else if (manages)
        {
            var red = new SolidColorBrush(Theme.Bad);
            var l = Ui.Row(10, Ui.Icon(Glyph.Delete, 15, red), Ui.Text("Delete profile", 14.5, FontWeights.SemiBold, red));
            l.Height = 52;
            foreach (var c in l.Children) ((FrameworkElement)c).VerticalAlignment = VerticalAlignment.Center;
            var b = Kit.Named(Kit.Button(l, Delete, Look.Plain), "Delete profile");
            b.HorizontalAlignment = HorizontalAlignment.Stretch;
            col.Children.Add(Box(b));
        }
        if (draft.IsNew && !draft.Named) first = name;
        return Screen(bar, true, col);
    }

    void Save()
    {
        if (!draft.Named) return;
        Run(async () =>
        {
            var isNew = draft.IsNew;
            await State.SaveProfile(draft.Id, draft.Change(Store.CanManage && !draft.Main));
            if (!AtDoor) State.Say(isNew ? $"{draft.Trimmed} is ready" : "Saved");
            Saved();
        });
    }

    async void Delete()
    {
        if (draft.Id is not { } id) return;
        if (!await Overlay.Confirm($"Delete {draft.Trimmed}?", $"{draft.Trimmed}’s history, watchlist, settings and Simkl link are deleted. This can’t be undone.", "Delete")) return;
        Run(async () =>
        {
            await State.DeleteProfile(id);
            if (!AtDoor) State.Say($"{draft.Trimmed} was deleted");
            Saved();
        });
    }

    // The PIN

    /// What a number typed on the keyboard does; null to take one back.
    Action<int?>? typed;

    void OnKey(KeyRoutedEventArgs e)
    {
        if (e.Key == VirtualKey.Enter && enter != null && FocusManager.GetFocusedElement(XamlRoot) is TextBox) { e.Handled = true; enter(); return; }
        if (typed == null) return;
        if (e.Key is >= VirtualKey.Number0 and <= VirtualKey.Number9) { e.Handled = true; typed(e.Key - VirtualKey.Number0); }
        else if (e.Key is >= VirtualKey.NumberPad0 and <= VirtualKey.NumberPad9) { e.Handled = true; typed(e.Key - VirtualKey.NumberPad0); }
        else if (e.Key == VirtualKey.Back) { e.Handled = true; typed(null); }
    }

    /// Four numbers, by touch, pointer or keyboard. done does what the PIN is
    /// for, or says what's wrong with it.
    Grid Pad(ProfileDraft who, string title, string hint, string? problem, Action? forgot, Func<string, Task<string?>> done)
    {
        var pin = "";
        var working = false;
        var wait = 0;
        double key = Compact && TallEnough ? 76 : 64;
        var face = Faces.Face(who, TallEnough ? 104 : 84, true);
        face.Margin = new Thickness(0, 0, 0, 18);
        var dots = Ui.Row(20);
        for (var i = 0; i < 4; i++) dots.Children.Add(new Ellipse { Width = 16, Height = 16, StrokeThickness = 2 });
        dots.HorizontalAlignment = HorizontalAlignment.Center;
        dots.Margin = new Thickness(0, 24, 0, 10);
        var shake = new TranslateTransform();
        dots.RenderTransform = shake;
        var said = Ui.Text(problem ?? hint, 13);
        said.MinHeight = 24;
        said.TextAlignment = TextAlignment.Center;
        AutomationProperties.SetLiveSetting(said, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        void Tell(string t, bool bad) { said.Text = t; said.Foreground = new SolidColorBrush(bad ? Theme.Bad : Tokens.Muted); }
        Tell(problem ?? hint, problem != null);
        void Dots()
        {
            for (var i = 0; i < 4; i++)
            {
                var d = (Ellipse)dots.Children[i];
                d.Fill = i < pin.Length ? Kit.Cream(1) : Kit.Clear;
                d.Stroke = Kit.Cream(i < pin.Length ? 1 : 0.45);
            }
            AutomationProperties.SetName(dots, $"{pin.Length} of 4 numbers typed");
        }
        Dots();
        async void Fail(string why, int seconds)
        {
            pin = "";
            Dots();
            Tell(why, true);
            if (Kit.Moves)
            {
                var a = new DoubleAnimationUsingKeyFrames { Duration = TimeSpan.FromMilliseconds(400), EnableDependentAnimation = true };
                for (var i = 0; i <= 8; i++) a.KeyFrames.Add(new LinearDoubleKeyFrame { KeyTime = TimeSpan.FromMilliseconds(i * 50), Value = i == 8 ? 0 : i % 2 == 0 ? 0 : i % 4 == 1 ? 11 : -11 });
                Storyboard.SetTarget(a, shake);
                Storyboard.SetTargetProperty(a, "X");
                new Storyboard { Children = { a } }.Begin();
            }
            for (wait = seconds; wait > 0; wait--)
            {
                Tell($"Too many tries. Wait {Core.Say.Count(wait, "second")}.", true);
                await Task.Delay(1000);
            }
            if (seconds > 0) Tell(hint, false);
        }
        async void Press(int? n)
        {
            if (working || wait > 0) return;
            if (n is not { } d) { if (pin.Length > 0) pin = pin[..^1]; Dots(); return; }
            if (pin.Length >= 4) return;
            if (pin.Length == 0) Tell(hint, false);
            pin += d;
            Dots();
            if (pin.Length < 4) return;
            working = true;
            try { if (await done(pin) is { } why) Fail(why, 0); }
            catch (WrenTVException e) when (e.PinRequired) { Fail("That’s not it. Try again.", e.RetryAfter ?? 0); }
            catch (Exception e) { Fail(e.Message, 0); }
            working = false;
        }
        typed = Press;
        var keys = new Microsoft.UI.Xaml.Controls.Grid { ColumnSpacing = 22, RowSpacing = 12, HorizontalAlignment = HorizontalAlignment.Center, Margin = new Thickness(0, 14, 0, 0) };
        for (var i = 0; i < 3; i++) keys.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        for (var i = 0; i < 4; i++) keys.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        void Put(Button b, int at) { SetColumn(b, at % 3); SetRow(b, at / 3); keys.Children.Add(b); }
        Button Number(int n)
        {
            var b = Kit.Named(Kit.Button(new TextBlock { Text = n.ToString(), FontSize = key * 0.38, FontFamily = Ui.Heading, FontWeight = FontWeights.SemiBold }, () => Press(n), Look.Round, size: key), n.ToString());
            return b;
        }
        Button Word(string t, Action f)
        {
            var b = Kit.Button(new TextBlock { Text = t, FontSize = 14.5, FontWeight = FontWeights.SemiBold }, f, Look.Bare, size: key);
            return b;
        }
        for (var n = 1; n < 10; n++) Put(Number(n), n - 1);
        Put(Word("Cancel", () => goBack?.Invoke()), 9);
        Put(Number(0), 10);
        Put(Word("Delete", () => Press(null)), 11);
        first = (Control)keys.Children[0];
        var parts = new List<UIElement> { face, Big(title), dots, said, keys };
        if (forgot != null) parts.Add(Spaced(Kit.Button("Forgot PIN?", forgot, Look.Link), 10));
        return Screen(Bar(true), false, [.. parts]);
    }

    Grid Pin(Step s)
    {
        var p = s.Who!;
        return Pad(new ProfileDraft(p), $"Hi, {p.Name}", "Type your PIN", null, () => Forgot(p), async pin =>
        {
            if (s.Use == Use.Open) await State.OpenProfile(p, pin);
            else
            {
                await State.UnlockMainProfile(pin);
                Arrived(s.Use);
            }
            return null;
        });
    }

    /// Asked for twice, so a slip doesn't lock anyone out.
    Grid NewPin(bool main)
    {
        var whose = main && Store.Main is { } m ? new ProfileDraft(m) : draft;
        string? once = pinOnce;
        var problem = pinMismatch ? "Those didn’t match. Start again." : null;
        goBack = () =>
        {
            pinMismatch = false;
            if (once == null) Back(); else { pinOnce = null; Render(); }
        };
        return Pad(whose, once == null ? "Choose a PIN" : "Type it again", once == null ? "4 numbers. You’ll need it to open this profile." : "So we know it’s right", problem, null, async pin =>
        {
            pinMismatch = false;
            if (once == null) { pinOnce = pin; Render(); return null; }
            pinOnce = null;
            if (pin != once) { pinMismatch = true; Render(); return null; }
            if (main && Store.Main?.Id is { } id) await State.SaveProfile(id, new ProfileChange { Pin = pin }); else draft.Pin = pin;
            Back();
            return null;
        });
    }

    string? pinOnce;
    bool pinMismatch;

    void Forgot(Profile p)
    {
        Action close = null!;
        if (!p.Main)
        {
            var main = Store.Main?.Name ?? "The main profile";
            var ok = Kit.Primary("OK", () => close());
            ok.HorizontalAlignment = HorizontalAlignment.Center;
            close = Overlay.Sheet(Card("Forgot the PIN?", Note($"{main} can remove it: open {main}’s profile, then Manage profiles, then {p.Name}."), ok));
            return;
        }
        // The main profile's PIN is anyone's to remove who can sign in again.
        var field = Kit.Secret("Password");
        var bad = Ui.Text("", 13, color: new SolidColorBrush(Theme.Bad), maxLines: 4);
        bad.TextAlignment = TextAlignment.Center;
        bad.Visibility = Visibility.Collapsed;
        Button remove = null!;
        var going = false;
        async void Go()
        {
            if (field.Password.Length == 0 || going) return;
            going = true;
            remove.IsEnabled = false;
            bad.Visibility = Visibility.Collapsed;
            try { await State.ResetMainPin(field.Password); close(); }
            catch (Exception e) { bad.Text = e.Message; bad.Visibility = Visibility.Visible; }
            going = false;
            remove.IsEnabled = true;
        }
        remove = Kit.Primary("Remove PIN", Go);
        remove.IsEnabled = false;
        field.PasswordChanged += (_, _) => remove.IsEnabled = field.Password.Length > 0 && !going;
        Kit.OnEnter(field, Go);
        var row = Ui.Row(10, Kit.Glass("Cancel", () => close()), remove);
        row.HorizontalAlignment = HorizontalAlignment.Center;
        close = Overlay.Sheet(Card("Forgot the PIN?", Note($"Type the {(State.Account != null ? "Wren TV account’s" : "account’s")} password to remove it."), field, bad, row));
    }

    // Picking a monster

    static readonly (string Hue, string Name)[] hues =
        [("#E04A2A", "orange"), ("#FFC145", "yellow"), ("#35A862", "green"), ("#12AFA2", "teal"), ("#3B79F7", "blue"), ("#6B4BD8", "purple"), ("#DB2F8D", "pink"), ("#33204F", "plum")];
    bool hatching;

    Grid Picker()
    {
        var first = setup && draft.Main;
        var stage = new Microsoft.UI.Xaml.Controls.Grid();
        var name = Ui.Title("", Compact ? 24 : 30);
        var line = Ui.Secondary("", 14.5);
        var colors = Ui.Row(1);
        double big = Compact ? 148 : TallEnough ? 236 : 180;
        var scale = new ScaleTransform { CenterX = big / 2, CenterY = big / 2 };
        var tilt = new RotateTransform { CenterX = big / 2, CenterY = big };
        stage.Width = stage.Height = big;
        stage.RenderTransform = new TransformGroup { Children = { tilt, scale } };
        var doneText = new TextBlock { VerticalAlignment = VerticalAlignment.Center };
        void Finish() { if (first) SaveSetup(); else Back(); }
        var done = WideButton("", Finish);
        done.Content = doneText;
        enter = Finish;
        var rings = new Dictionary<string, Ellipse>();

        void Show(bool asEgg = false)
        {
            stage.Children.Clear();
            stage.Children.Add(Faces.Face(asEgg ? Monster.Egg : draft.Avatar, asEgg ? null : draft.Color, draft.Name, big, true));
            var m = Monster.Named(draft.Avatar);
            var egg = draft.Avatar == Monster.Egg;
            name.Text = egg ? "An egg" : m?.Name ?? "";
            line.Text = m?.Line ?? " ";
            doneText.Text = egg ? first ? "Stay an egg" : "Keep the egg" : first ? "Continue" : $"Use {m?.Name ?? "it"}";
            foreach (var (id, r) in rings) r.Opacity = id == draft.Avatar ? 1 : 0;
            colors.Children.Clear();
            void Swatch(string? value, string? shown, string said)
            {
                var on = draft.Color == value;
                var g = new Microsoft.UI.Xaml.Controls.Grid { Width = 38, Height = 40 };
                g.Children.Add(new Ellipse { Width = 28, Height = 28, Fill = new SolidColorBrush(Kit.Hex(shown) ?? Tokens.Ember), Stroke = Kit.White(0.18), StrokeThickness = 1 });
                if (on) g.Children.Add(new Ellipse { Width = 38, Height = 38, Stroke = Kit.Cream(1), StrokeThickness = 2.5 });
                var b = Kit.Named(Kit.Button(g, () => { draft.Color = value; Show(); }, Look.Plain), said);
                AutomationProperties.SetItemStatus(b, on ? "Selected" : "");
                Grows(b);
                colors.Children.Add(b);
            }
            Swatch(null, m?.Color, "Its own color");
            foreach (var (h, n) in hues.Where(h => h.Hue != m?.Color).Take(6)) Swatch(h, h, $"Color {n}");
        }

        void Animate(DependencyObject on, string what, int ms, params (int At, double To)[] frames)
        {
            var a = new DoubleAnimationUsingKeyFrames { EnableDependentAnimation = true, Duration = TimeSpan.FromMilliseconds(ms) };
            foreach (var (at, to) in frames) a.KeyFrames.Add(new EasingDoubleKeyFrame { KeyTime = TimeSpan.FromMilliseconds(at), Value = to, EasingFunction = new CubicEase { EasingMode = EasingMode.EaseOut } });
            Storyboard.SetTarget(a, on);
            Storyboard.SetTargetProperty(a, what);
            new Storyboard { Children = { a } }.Begin();
        }
        void Pop(double from)
        {
            foreach (var axis in new[] { "ScaleX", "ScaleY" }) Animate(scale, axis, 450, (0, from), (180, 1.07), (320, 0.98), (450, 1));
        }

        // The first one hatches out of the egg.
        async void Choose(string id)
        {
            if (hatching || id == draft.Avatar) return;
            var egg = draft.Avatar == Monster.Egg;
            draft.Avatar = id;
            draft.Color = null;
            if (!Kit.Moves) { Show(); return; }
            if (!egg) { Show(); Pop(0.86); return; }
            hatching = true;
            Show(asEgg: true);
            Animate(tilt, "Angle", 675, (0, 0), (135, -9), (270, 9), (405, -9), (540, 9), (675, 0));
            await Task.Delay(690);
            hatching = false;
            Show();
            Pop(0.55);
            var shells = new Microsoft.UI.Xaml.Controls.Grid { IsHitTestVisible = false, Width = big, Height = big };
            var bits = new List<(Polygon P, double A, int I)>();
            for (var i = 0; i < 12; i++)
            {
                var p = new Polygon
                {
                    Fill = new SolidColorBrush(Kit.Hex("#FFF1D8")!.Value), Points = [new(2, 0), new(20, 5.6), new(14, 20), new(0, 14)], Width = 20, Height = 20, CenterPoint = new Vector3(10, 10, 0),
                    HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center,
                    TranslationTransition = new Vector3Transition { Duration = TimeSpan.FromMilliseconds(800) }, RotationTransition = new ScalarTransition { Duration = TimeSpan.FromMilliseconds(800) },
                    OpacityTransition = new ScalarTransition { Duration = TimeSpan.FromMilliseconds(800) },
                };
                bits.Add((p, i * Math.PI / 6, i));
                shells.Children.Add(p);
            }
            stage.Children.Add(shells);
            await Task.Delay(30);
            foreach (var (p, a, i) in bits)
            {
                p.Translation = new Vector3((float)(Math.Cos(a) * big * 0.95), (float)(Math.Sin(a) * big * 0.95), 0);
                p.Rotation = i * 70;
                p.Opacity = 0;
            }
            await Task.Delay(850);
            stage.Children.Remove(shells);
        }

        void Surprise()
        {
            var taken = List.Select(p => p.Avatar).Append(Monster.Egg).Append(draft.Avatar).ToHashSet();
            var free = Monster.All.Where(m => !taken.Contains(m.Id)).ToList();
            if (free.Count == 0) free = Monster.All;
            if (free.Count > 0) Choose(free[Random.Shared.Next(free.Count)].Id);
        }

        var used = List.Where(p => p.Id != draft.Id && p.Avatar != Monster.Egg).GroupBy(p => p.Avatar).ToDictionary(g => g.Key, g => g.First().Name);
        var across = Compact ? 4 : Wide > 960 ? 6 : 4;
        double gap = Compact ? 14 : 20, room = Compact ? Wide - 40 : Math.Min(1080, Wide - 96) - 300 - 46 - 24;
        var each = Math.Floor((room - gap * (across - 1)) / across) - 1;
        var faces = new Flow { Gap = gap, RowGap = gap };
        foreach (var m in Monster.All)
        {
            var ring = new Ellipse { Stroke = Kit.Cream(1), StrokeThickness = 3, Margin = new Thickness(-6), Opacity = 0 };
            rings[m.Id] = ring;
            var g = new Microsoft.UI.Xaml.Controls.Grid { Width = each, Height = each, Children = { Faces.Face(m.Id, null, "", each), ring } };
            if (used.TryGetValue(m.Id, out var who))
            {
                var t = Ui.Text(who.Split(' ')[0], 11, FontWeights.SemiBold, Theme.SecondaryText);
                g.Children.Add(new Border { Child = t, Background = new SolidColorBrush(Tokens.RaisedHigh), CornerRadius = new CornerRadius(9), Padding = new Thickness(8, 1, 8, 2), HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Bottom, Margin = new Thickness(0, 0, 0, -4) });
            }
            var b = Kit.Named(Kit.Button(g, () => Choose(m.Id), Look.Plain), (m.Id == Monster.Egg ? "Egg" : m.Name) + (who == null ? "" : $", {who} has it"));
            b.CornerRadius = new CornerRadius(each / 2);
            Grows(b);
            faces.Children.Add(b);
        }
        Show();
        foreach (var e in new FrameworkElement[] { stage, name, line, colors, done }) e.HorizontalAlignment = HorizontalAlignment.Center;
        this.first = done;
        var words = Ui.Column(4, stage, Spaced(name, 12), line, Spaced(colors, 8), Problem());
        var bar = Bar(true, Compact && !first ? "Pick a monster" : "", step: first ? 2 : 0);
        if (Compact)
        {
            faces.Margin = new Thickness(20, 15, 20, 24);
            var foot = Kit.Columns(10, (Kit.Round(Glyph.Shuffle, "Surprise me", Surprise, 50), false), (done, true));
            foot.Margin = new Thickness(20, 12, 20, 12);
            var g = new Microsoft.UI.Xaml.Controls.Grid { RowDefinitions = { new RowDefinition { Height = GridLength.Auto }, new RowDefinition { Height = new GridLength(1, GridUnitType.Star) }, new RowDefinition { Height = GridLength.Auto } } };
            var list = new ScrollViewer { Content = faces };
            SetRow(list, 1);
            SetRow(foot, 2);
            g.Children.Add(words);
            g.Children.Add(list);
            g.Children.Add(foot);
            return Under(bar, g);
        }
        var title = Ui.Title(first ? $"Pick a monster, {draft.Trimmed}" : "Pick a monster", 38);
        title.HorizontalAlignment = HorizontalAlignment.Center;
        title.Margin = new Thickness(0, 0, 0, 22);
        done.Width = 300;
        var luck = Kit.Glass("Surprise me", Surprise, Glyph.Shuffle);
        luck.HorizontalAlignment = HorizontalAlignment.Center;
        var left = Ui.Column(10, words, Spaced(done, 14), luck);
        left.Width = 300;
        left.VerticalAlignment = VerticalAlignment.Top;
        faces.Margin = new Thickness(12, 12, 12, 40);
        var both = Kit.Columns(46, (left, false), (new ScrollViewer { Content = faces, VerticalScrollBarVisibility = ScrollBarVisibility.Auto }, true));
        both.MaxWidth = 1080;
        both.Margin = new Thickness(48, 0, 48, 0);
        return Under(bar, Under(new Microsoft.UI.Xaml.Controls.Grid { Children = { title } }, both));
    }
}
