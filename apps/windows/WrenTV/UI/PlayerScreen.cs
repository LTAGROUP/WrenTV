using System.Runtime.InteropServices;
using Microsoft.UI.Input;
using Microsoft.UI.Text;
using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using Windows.System;
using Windows.UI.Core;
using WrenTV.Core;
using WrenTV.Player;

namespace WrenTV.UI;

/// What the film and the live player share: the picture filling the window,
/// with controls over it that go away when the pointer rests.
abstract class PlayerScreen : Cover
{
    protected static AppState State => App.State;
    static AppWindow Window => App.Shell!.AppWindow;

    readonly VideoSurface surface;
    /// Takes clicks on the picture.
    readonly Border clicks = new() { Background = Kit.Clear };
    /// Between the picture and the controls: waiting, errors, words, offers.
    protected readonly Grid Middle = new();
    readonly Grid status = new() { Background = Kit.Black(1), Visibility = Visibility.Collapsed };
    readonly UIElement spinner = Turning();
    readonly Grid chrome = new();
    readonly Border scrim = new()
    {
        IsHitTestVisible = false, Background = Kit.Gradient(Windows.UI.Color.FromArgb(255, 0, 0, 0), false, (0, 0.85), (0.22, 0), (0.6, 0), (1, 0.9)),
    };
    protected readonly StackPanel Bottom = new() { VerticalAlignment = VerticalAlignment.Bottom, Margin = new Thickness(28, 0, 28, 22) };
    /// Over everything, controls too.
    protected readonly Grid Front = new();
    readonly TextBlock title = Ui.Title("", 20), subtitle = Ui.Text("", 13.5, color: Kit.Cream(0.75), maxLines: 1);
    protected readonly StackPanel Top;

    readonly DispatcherTimer hide = new() { Interval = TimeSpan.FromSeconds(3) };
    readonly KeyEventHandler keys;
    UIElement? keySource;
    Windows.Foundation.Point pointer;
    bool clickPaused, awake;
    /// Takes the black off a picture of another shape than the screen, by
    /// cutting off what doesn't fit. Kept on this PC.
    protected readonly Button fill;
    /// For finding what keeps the controls whole in full screen on a real
    /// graphics card: F8 goes through these. To be taken out once it's known.
    static readonly string[] Ways = ["1: both 2 and 3", "2: everything drawn again each frame", "3: video through Windows’ own drawing", "4: one row short of the screen", "5: as it was before"];
    static int way;
    readonly Border again = new() { Background = Kit.Black(1), Opacity = 0, IsHitTestVisible = false };
    readonly TextBlock wayName = Ui.Text("", 15);
    readonly DispatcherTimer wayGone = new() { Interval = TimeSpan.FromSeconds(3) };
    bool redraws;

    static bool fills = Store.GetString("playerFill") == "yes";
    protected static bool Fills => fills;
    protected bool Ended { get; private set; }
    /// The controls are showing.
    protected bool Up { get; private set; } = true;

    protected PlayerScreen()
    {
        Background = Kit.Black(1);
        IsTabStop = true;
        surface = new VideoSurface(Window.Id, mpv => { Fit(); Begin(mpv); }, why => ShowProblem("The player couldn’t start", why));
        fill = Bar(Glyph.Fill, "", ToggleFill);
        Overlay.Tip(fill, () => fills ? "Show the whole picture (Z)" : "Fill the screen (Z)");
        title.MaxLines = 1;
        var names = Ui.Column(2, title, subtitle);
        names.VerticalAlignment = VerticalAlignment.Center;
        Top = Ui.Row(16, Bar(Glyph.Back, "Back (Esc)", Close, filled: true), names);
        Top.VerticalAlignment = VerticalAlignment.Top;
        Top.HorizontalAlignment = HorizontalAlignment.Left;
        // Clear of the window's own buttons.
        Top.Margin = new Thickness(28, 24, 170, 0);
        foreach (var e in new UIElement[] { scrim, Top, Bottom }) chrome.Children.Add(e);
        foreach (var e in new UIElement[] { surface.Panel, clicks, spinner, Middle, status, chrome, Front, again, wayName }) Children.Add(e);
        spinner.Visibility = Visibility.Collapsed;
        wayName.HorizontalAlignment = HorizontalAlignment.Center;
        wayName.VerticalAlignment = VerticalAlignment.Top;
        wayName.Margin = new Thickness(0, 36, 0, 0);
        wayName.IsHitTestVisible = false;
        wayGone.Tick += (_, _) => { wayGone.Stop(); wayName.Text = ""; };
        UseWay();

        PointerMoved += (_, e) =>
        {
            // Things appearing under a resting pointer count as moves too.
            var at = e.GetCurrentPoint(this).Position;
            if (Math.Abs(at.X - pointer.X) + Math.Abs(at.Y - pointer.Y) < 2) return;
            pointer = at;
            Poke();
        };
        clicks.Tapped += (_, _) => { clickPaused = Click(); Poke(); };
        // The first click of the two did something already.
        clicks.DoubleTapped += (_, _) => { if (clickPaused) Click(); ToggleFullScreen(); };
        hide.Tick += (_, _) => { hide.Stop(); if (!Held) Show(false); };
        keys = (_, e) =>
        {
            // A menu's keys are its own, the Esc that just closed it too: the window
            // hears it first, and marking it handled doesn't keep it from here.
            if (e.Handled || Overlay.Busy || Down(VirtualKey.Menu) || Down(VirtualKey.Control)) return;
            if (e.KeyStatus.WasKeyDown && e.Key is not (VirtualKey.Left or VirtualKey.Right or VirtualKey.Up or VirtualKey.Down or VirtualKey.J or VirtualKey.L)) { e.Handled = Key(e.Key, true); return; }
            if (!Key(e.Key, false)) return;
            e.Handled = true;
            Poke();
        };
        Loaded += (_, _) =>
        {
            if (keySource != null || Ended) return;
            keySource = XamlRoot.Content;
            keySource.PreviewKeyDown += keys;
            Overlay.Changed += Poke;
            Focus(FocusState.Programmatic);
            Poke();
        };
    }

    static bool Down(VirtualKey k) => InputKeyboardSource.GetKeyStateForCurrentThread(k).HasFlag(CoreVirtualKeyStates.Down);

    // What each player does

    /// mpv is there to play with.
    protected abstract void Begin(Mpv mpv);
    /// Something keeps the controls up for as long as it lasts.
    protected abstract bool Kept { get; }
    /// The picture was clicked. True when that paused it, or went on.
    protected abstract bool Click();
    /// A key was pressed; again is one that's held down. False leaves it to others.
    protected abstract bool Press(VirtualKey k);
    protected abstract void Finish();
    protected virtual void Shown(bool up) { }

    bool Key(VirtualKey k, bool again)
    {
        if (again) return k is VirtualKey.Space or VirtualKey.K;
        switch (k)
        {
            case VirtualKey.F or VirtualKey.F11: ToggleFullScreen(); return true;
            case VirtualKey.Z: ToggleFill(); return true;
            case VirtualKey.F8: NextWay(); return true;
            case VirtualKey.Escape:
                if (Press(k)) return true;
                if (App.Shell!.IsFullScreen) ToggleFullScreen(); else Close();
                return true;
            default: return Press(k);
        }
    }

    void NextWay()
    {
        way = (way + 1) % Ways.Length;
        UseWay();
        wayName.Text = "Drawing " + Ways[way];
        wayGone.Stop();
        wayGone.Start();
        Log.Write("drawing " + Ways[way]);
    }

    void UseWay()
    {
        App.Shell!.SetShort(way == 3);
        // Video that is even slightly see-through can't be shown by itself.
        surface.Panel.Opacity = way is 0 or 2 ? 0.996 : 1;
        Redraw(way is 0 or 1);
    }

    void Redraw(bool on)
    {
        if (on == redraws) return;
        redraws = on;
        if (on) CompositionTarget.Rendering += DrawAgain; else CompositionTarget.Rendering -= DrawAgain;
        again.Opacity = 0;
    }

    /// Too faint to see, but it makes all of the page count as changed.
    void DrawAgain(object? sender, object e) => again.Opacity = !Up ? 0 : again.Opacity == 0.004 ? 0.008 : 0.004;

    void ToggleFill()
    {
        fills = !fills;
        Store.Set("playerFill", fills ? "yes" : null);
        Fit();
        Filled();
    }

    void Fit()
    {
        surface.Mpv?.SetSoon("panscan", fills ? "1" : "0");
        fill.SetOn(fills);
        Kit.Named(fill, fills ? "Show the whole picture" : "Fill the screen");
    }

    protected virtual void Filled() { }

    protected static void ToggleFullScreen() => App.Shell!.FullScreen(!App.Shell.IsFullScreen);

    public sealed override void Close()
    {
        if (Ended) return;
        Ended = true;
        hide.Stop();
        wayGone.Stop();
        Redraw(false);
        App.Shell!.SetShort(false);
        Overlay.Changed -= Poke;
        if (keySource != null) keySource.PreviewKeyDown -= keys;
        Menu.Close();
        Finish();
        surface.Close();
        Awake(false);
        Pointer(true);
        Buttons(true);
        Tell();
    }

    // The controls coming and going

    bool Held => Kept || Overlay.Busy;

    protected void Poke()
    {
        if (Ended) return;
        Show(true);
        hide.Stop();
        if (!Held) hide.Start();
    }

    void Show(bool up)
    {
        if (up == Up) return;
        Up = up;
        // Faded rather than taken out: a button that goes drops the keyboard's focus.
        if (Kit.Moves) Kit.Fades(chrome, up ? 200 : 300);
        chrome.Opacity = up ? 1 : 0;
        chrome.IsHitTestVisible = up;
        if (!up) Focus(FocusState.Programmatic);
        Pointer(up);
        Buttons(up);
        Shown(up);
    }

    bool pointerHidden;

    /// The pointer goes with the controls; moving it brings both back.
    void Pointer(bool show)
    {
        if (pointerHidden == !show) return;
        pointerHidden = !show;
        try
        {
            var arrow = InputSystemCursor.Create(InputSystemCursorShape.Arrow);
            Kit.Pointer(clicks, arrow);
            // A cursor that's been let go of draws nothing.
            if (!show) arrow.Dispose();
        }
        catch (Exception e) { Log.Write("pointer: " + e.Message); }
    }

    /// So do the window's own buttons, which would sit on the picture.
    static void Buttons(bool show)
    {
        try { Window.TitleBar.PreferredHeightOption = show ? TitleBarHeightOption.Tall : TitleBarHeightOption.Collapsed; }
        catch (Exception e) { Log.Write("title bar: " + e.Message); }
    }

    [DllImport("kernel32.dll")] static extern uint SetThreadExecutionState(uint flags);

    /// Keeps the screen on while something plays.
    protected void Awake(bool on)
    {
        if (on == awake) return;
        awake = on;
        SetThreadExecutionState(on ? 0x80000003u : 0x80000000u);
    }

    // What's drawn

    protected void Titles(string name, string? sub)
    {
        title.Text = name;
        subtitle.Text = sub ?? "";
        subtitle.Visibility = string.IsNullOrEmpty(sub) ? Visibility.Collapsed : Visibility.Visible;
    }

    /// The picture is up; otherwise what's said covers it.
    protected void ShowPicture(bool waiting)
    {
        status.Visibility = Visibility.Collapsed;
        scrim.Visibility = Bottom.Visibility = Middle.Visibility = Visibility.Visible;
        spinner.Visibility = waiting ? Visibility.Visible : Visibility.Collapsed;
    }

    void Cover(UIElement e)
    {
        status.Children.Clear();
        status.Children.Add(e);
        status.Visibility = Visibility.Visible;
        scrim.Visibility = Bottom.Visibility = Middle.Visibility = spinner.Visibility = Visibility.Collapsed;
    }

    protected void ShowWaiting(string text)
    {
        var words = Ui.Secondary(text, 15, 4);
        words.TextAlignment = TextAlignment.Center;
        words.MaxWidth = 480;
        Cover(Centered(18, Turning(), words));
    }

    protected void ShowProblem(string heading, string why, UIElement? behind = null, string? note = null, params Button[] actions)
    {
        var name = Ui.Title(heading, 26);
        var words = Ui.Secondary(why, 15, 6);
        words.MaxWidth = 480;
        name.TextAlignment = words.TextAlignment = TextAlignment.Center;
        var p = Centered(14, name, words);
        if (actions.Length > 0)
        {
            var row = Ui.Row(10, actions);
            row.HorizontalAlignment = HorizontalAlignment.Center;
            row.Margin = new Thickness(0, 8, 0, 0);
            p.Children.Add(row);
        }
        if (note != null)
        {
            var n = Ui.Secondary(note, 13, 2);
            n.HorizontalAlignment = HorizontalAlignment.Center;
            p.Children.Add(n);
        }
        var g = new Grid();
        if (behind != null) g.Children.Add(behind);
        g.Children.Add(p);
        Cover(g);
    }

    static StackPanel Centered(double spacing, params UIElement[] parts)
    {
        var p = Ui.Column(spacing, parts);
        p.HorizontalAlignment = HorizontalAlignment.Center;
        p.VerticalAlignment = VerticalAlignment.Center;
        p.Margin = new Thickness(40);
        foreach (var c in p.Children) ((FrameworkElement)c).HorizontalAlignment = HorizontalAlignment.Center;
        return p;
    }

    static UIElement Turning()
    {
        var s = Kit.Spinner(46);
        s.HorizontalAlignment = HorizontalAlignment.Center;
        s.VerticalAlignment = VerticalAlignment.Center;
        s.IsHitTestVisible = false;
        return Kit.Named(s, "Loading");
    }

    // The row of controls

    /// A round button in the row, plain until the pointer is on it. The
    /// keyboard has keys for all of them; Tab still gets there.
    protected static Button Bar(string glyph, string tip, Action click, bool filled = false) => Kit.Round(glyph, tip, click, 44, filled: filled);

    /// Play stays in the middle of the picture, whatever is on either side.
    protected static Grid Controls(StackPanel left, StackPanel middle, StackPanel right)
    {
        var g = Kit.Columns(14, (left, true), (middle, false), (right, true));
        (left.Spacing, middle.Spacing, right.Spacing) = (10, 14, 10);
        left.HorizontalAlignment = HorizontalAlignment.Left;
        right.HorizontalAlignment = HorizontalAlignment.Right;
        foreach (var p in new[] { left, middle, right })
        {
            p.VerticalAlignment = VerticalAlignment.Center;
            foreach (var c in p.Children) ((FrameworkElement)c).VerticalAlignment = VerticalAlignment.Center;
        }
        g.Margin = new Thickness(0, 6, 0, 0);
        return g;
    }

    protected static Button PlayPause(Action click, Func<bool> paused)
    {
        var b = Kit.Button(Ui.Icon(Glyph.Pause, 21, new SolidColorBrush(Tokens.Ink)), click, Look.Primary);
        b.Width = b.Height = 54;
        b.Padding = new Thickness(0);
        b.CornerRadius = new CornerRadius(27);
        Overlay.Tip(b, () => paused() ? "Play (Space)" : "Pause (Space)");
        return b;
    }

    protected static void SetPaused(Button b, bool paused)
    {
        ((FontIcon)b.Content).Glyph = paused ? Glyph.Play : Glyph.Pause;
        Kit.Named(b, paused ? "Play" : "Pause");
    }
}

/// Mute, with a slider that opens beside it under the pointer.
sealed class VolumeControl : StackPanel
{
    const double Length = 92;
    readonly Action<double> set;
    readonly Button mute;
    readonly Grid slide = new() { Width = 0, Height = 44, Opacity = 0, Background = Kit.Clear };
    readonly Border level = new() { Height = 4, CornerRadius = new CornerRadius(2), Background = Kit.Cream(1), HorizontalAlignment = HorizontalAlignment.Left };
    readonly Ellipse knob = new() { Width = 12, Height = 12, Fill = Kit.Cream(1), HorizontalAlignment = HorizontalAlignment.Left };
    bool inside, dragging, muted;

    public VolumeControl(Action<double> set, Action toggle)
    {
        this.set = set;
        Orientation = Orientation.Horizontal;
        Spacing = 2;
        Background = Kit.Clear;
        mute = Kit.Button(Glyph.Volume, toggle, Look.Bare);
        Overlay.Tip(mute, () => muted ? "Unmute (M)" : "Mute (M)");
        slide.Children.Add(new Border { Height = 4, CornerRadius = new CornerRadius(2), Background = Kit.Cream(0.25), Width = Length, HorizontalAlignment = HorizontalAlignment.Left });
        slide.Children.Add(level);
        slide.Children.Add(knob);
        if (Kit.Moves) Kit.Fades(slide, 160);
        Kit.Hand(slide);
        Children.Add(mute);
        Children.Add(slide);
        PointerEntered += (_, _) => { inside = true; Open(); };
        PointerExited += (_, _) => { inside = false; Open(); };
        slide.PointerPressed += (_, e) => { dragging = slide.CapturePointer(e.Pointer); To(e); e.Handled = true; };
        slide.PointerMoved += (_, e) => { if (dragging) To(e); };
        slide.PointerReleased += (_, e) => slide.ReleasePointerCapture(e.Pointer);
        slide.PointerCaptureLost += (_, _) => { dragging = false; Open(); };
        PointerWheelChanged += (_, e) =>
        {
            set(now + Math.Sign(e.GetCurrentPoint(this).Properties.MouseWheelDelta) * 0.05);
            e.Handled = true;
        };
    }

    double now = 1;

    void Open()
    {
        var on = inside || dragging;
        slide.Width = on ? Length + 6 : 0;
        slide.Opacity = on ? 1 : 0;
    }

    void To(PointerRoutedEventArgs e) => set(Math.Clamp(e.GetCurrentPoint(slide).Position.X / Length, 0, 1));

    public void Show(double volume, bool muted)
    {
        this.muted = muted;
        now = volume;
        var v = muted ? 0 : volume;
        ((FontIcon)mute.Content).Glyph = v == 0 ? Glyph.Mute : v < 0.34 ? "\uE993" : v < 0.67 ? "\uE994" : "\uE995";
        Kit.Named(mute, muted ? "Unmute" : "Mute");
        level.Width = Length * v;
        knob.Margin = new Thickness((Length - 12) * v, 0, 0, 0);
    }
}

/// The film's length: where it is, its chapters, and somewhere to drag.
sealed class Timeline : Grid
{
    /// Let go of here.
    public event Action<double>? Chosen;
    /// Taken hold of, or let go.
    public event Action? Held;
    public bool Dragging => drag != null;

    readonly Canvas bars = new() { Height = 6 };
    readonly Border track;
    readonly Canvas over = new();
    readonly Rectangle ready = new() { Height = 6, Fill = Kit.Cream(0.3) }, played = new() { Height = 6, Fill = new SolidColorBrush(Tokens.Ember) };
    readonly Ellipse knob = new() { Width = 14, Height = 14, Fill = Kit.Cream(1), Opacity = 0, IsHitTestVisible = false };
    readonly Border bubble;
    readonly TextBlock clock = Ui.Text("", 13, FontWeights.SemiBold), chapter = Ui.Secondary("", 11);
    double length = 1, at, loaded, position;
    double? drag, hover;
    List<Chapter> chapters = [];
    Markers markers = new();

    public Timeline()
    {
        Height = 22;
        Background = Kit.Clear;
        track = new Border { Height = 4, CornerRadius = new CornerRadius(3), Background = Kit.Cream(0.25), Child = bars, VerticalAlignment = VerticalAlignment.Center };
        clock.HorizontalAlignment = chapter.HorizontalAlignment = HorizontalAlignment.Center;
        bubble = new Border
        {
            Background = new SolidColorBrush(Kit.Alpha(Tokens.Raised, 0.96)), CornerRadius = new CornerRadius(8), Padding = new Thickness(10, 5, 10, 5),
            Child = Ui.Column(1, clock, chapter), Visibility = Visibility.Collapsed, IsHitTestVisible = false,
        };
        if (Kit.Moves) Kit.Fades(knob, 150);
        over.Children.Add(knob);
        over.Children.Add(bubble);
        Canvas.SetTop(knob, 4);
        Children.Add(track);
        Children.Add(over);
        Kit.Hand(this);
        Kit.Named(this, "Position");
        SizeChanged += (_, _) => { Marks(); Draw(); };
        bubble.SizeChanged += (_, _) => Bubble();
        PointerMoved += (_, e) =>
        {
            hover = To(e);
            if (drag != null) drag = hover;
            Draw();
        };
        PointerExited += (_, _) => { hover = null; Draw(); };
        PointerPressed += (_, e) =>
        {
            if (!e.GetCurrentPoint(this).Properties.IsLeftButtonPressed || !CapturePointer(e.Pointer)) return;
            drag = To(e);
            e.Handled = true;
            Held?.Invoke();
            Draw();
        };
        PointerReleased += (_, e) =>
        {
            // The model holds the spot until the picture gets there.
            var t = drag;
            drag = null;
            ReleasePointerCapture(e.Pointer);
            if (t is { } to) { at = to; Chosen?.Invoke(to); }
            Held?.Invoke();
            Draw();
        };
        PointerCaptureLost += (_, _) => { if (drag == null) return; drag = null; Held?.Invoke(); Draw(); };
    }

    double To(PointerRoutedEventArgs e) => Math.Clamp(e.GetCurrentPoint(this).Position.X / Math.Max(1, ActualWidth), 0, 1) * length;
    double X(double t) => ActualWidth * Math.Clamp(t / length, 0, 1);

    public double Showing => drag ?? at;

    public void Show(double shown, double position, double ready, double duration, List<Chapter> chapters, Markers markers)
    {
        (at, this.position, loaded) = (shown, position, ready);
        var changed = Math.Abs(length - Math.Max(duration, 1)) > 0.01 || chapters != this.chapters || markers != this.markers;
        (length, this.chapters, this.markers) = (Math.Max(duration, 1), chapters, markers);
        if (changed || bars.Children.Count == 0) Marks();
        Draw();
    }

    void Marks()
    {
        bars.Children.Clear();
        bars.Children.Add(ready);
        foreach (var r in new[] { markers.Recap, markers.Intro, markers.Credits }.OfType<TimeRange>())
            Put(new Rectangle { Height = 6, Width = Math.Max(2, X(r.End) - X(r.Start)), Fill = new SolidColorBrush(Kit.Alpha(Tokens.Ember, 0.4)) }, X(r.Start));
        bars.Children.Add(played);
        foreach (var c in chapters.Where(c => c.Start > 0.5))
            Put(new Rectangle { Height = 6, Width = 2, Fill = new SolidColorBrush(Kit.Alpha(Tokens.Background, 0.7)) }, X(c.Start) - 1);
        void Put(Rectangle r, double x) { Canvas.SetLeft(r, x); bars.Children.Add(r); }
    }

    void Draw()
    {
        var live = hover != null || drag != null;
        track.Height = live ? 6 : 4;
        ready.Width = loaded > position ? X(loaded) : 0;
        played.Width = X(Showing);
        knob.Opacity = live ? 1 : 0;
        Canvas.SetLeft(knob, X(Showing) - 7);
        bubble.Visibility = live ? Visibility.Visible : Visibility.Collapsed;
        if ((drag ?? hover) is not { } t) return;
        clock.Text = Format.Duration(t);
        chapter.Text = chapters.LastOrDefault(c => c.Start <= t + 0.01)?.Title ?? "";
        chapter.Visibility = chapter.Text.Length > 0 ? Visibility.Visible : Visibility.Collapsed;
        Bubble();
    }

    void Bubble()
    {
        if ((drag ?? hover) is not { } t) return;
        var room = Math.Max(34, bubble.ActualWidth / 2);
        Canvas.SetLeft(bubble, Math.Clamp(X(t), room, Math.Max(room, ActualWidth - room)) - bubble.ActualWidth / 2);
        Canvas.SetTop(bubble, -bubble.ActualHeight - 4);
    }
}
