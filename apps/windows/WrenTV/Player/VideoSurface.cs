using System.Runtime.InteropServices;
using Microsoft.Graphics.Display;
using Microsoft.UI;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;

namespace WrenTV.Player;

/// Shows mpv's picture inside the app's own layout, so XAML can draw over it.
/// mpv makes a swapchain and no window; this puts it in a SwapChainPanel and
/// keeps its size, scale and HDR in step with the display.
sealed class VideoSurface
{
    public SwapChainPanel Panel { get; } = new();
    /// The player, once the panel has a size to give it.
    public Mpv? Mpv { get; private set; }
    public string Hdr { get; private set; } = "off";
    public (int Width, int Height) Pixels { get; private set; }

    readonly WindowId window;
    readonly Action<Mpv> ready;
    readonly Action<string> failed;
    readonly DispatcherTimer look = new() { Interval = TimeSpan.FromMilliseconds(250) };
    DisplayInformation? display;
    IntPtr shown;
    float shownScaleX, shownScaleY;
    bool closed;

    public VideoSurface(WindowId window, Action<Mpv> ready, Action<string> failed)
    {
        this.window = window;
        this.ready = ready;
        this.failed = failed;
        Panel.SizeChanged += (_, _) => Fit();
        Panel.CompositionScaleChanged += (_, _) => Fit();
        look.Tick += (_, _) => Attach();
    }

    void Fit()
    {
        if (closed || Panel.ActualWidth < 2 || Panel.ActualHeight < 2) return;
        var size = ((int)Math.Round(Panel.ActualWidth * Panel.CompositionScaleX), (int)Math.Round(Panel.ActualHeight * Panel.CompositionScaleY));
        if (Mpv == null) { Pixels = size; Start(); return; }
        if (size != Pixels)
        {
            Pixels = size;
            Mpv.SetSoon("d3d11-composition-size", $"{size.Item1}x{size.Item2}");
        }
        Attach();
    }

    void Start()
    {
        try
        {
            if (Mpv.LoadError is { } error) throw new InvalidOperationException(error);
            Mpv = Player.Mpv.ForSurface(Pixels.Width, Pixels.Height, a => App.OnUi(a));
        }
        catch (Exception e)
        {
            closed = true;
            Log.Write("mpv: " + e);
            failed(e.Message);
            return;
        }
        Mpv.OnSurface = Attach;
        WatchDisplay();
        look.Start();
        ready(Mpv);
    }

    /// Puts mpv's current swapchain in the panel, scaled back to XAML's units.
    void Attach()
    {
        if (closed || Mpv == null) return;
        try
        {
            var chain = long.TryParse(Mpv.Get("display-swapchain"), out var p) ? (IntPtr)p : IntPtr.Zero;
            if (chain == IntPtr.Zero) return;
            if (chain != shown)
            {
                Native.SetSwapChain(Panel, chain);
                shown = chain;
                shownScaleX = 0;
                Log.Write($"video surface: {Pixels.Width}x{Pixels.Height} at {Panel.CompositionScaleX:0.##}, HDR {Hdr}, {Environment.OSVersion.Version}, WinUI {typeof(SwapChainPanel).Assembly.GetName().Version}");
            }
            if (shownScaleX == Panel.CompositionScaleX && shownScaleY == Panel.CompositionScaleY) return;
            Native.SetScale(chain, 1 / Panel.CompositionScaleX, 1 / Panel.CompositionScaleY);
            (shownScaleX, shownScaleY) = (Panel.CompositionScaleX, Panel.CompositionScaleY);
        }
        catch (Exception e)
        {
            Log.Write("video surface: " + e);
            look.Stop();
        }
    }

    // HDR: mpv asks its window about the display, and here it has none.

    void WatchDisplay()
    {
        try
        {
            display = DisplayInformation.CreateForWindowId(window);
            display.AdvancedColorInfoChanged += (_, _) => App.OnUi(SetColor);
        }
        catch (Exception e) { Log.Write("display: " + e.Message); }
        SetColor();
    }

    void SetColor()
    {
        if (closed || Mpv == null) return;
        try
        {
            var info = display?.GetAdvancedColorInfo();
            var on = info?.CurrentAdvancedColorKind == DisplayAdvancedColorKind.HighDynamicRange;
            var peak = on ? (int)Math.Round(info!.MaxLuminanceInNits) : 0;
            // "auto" does nothing without a known display, so SDR screens get
            // HDR films tone-mapped as usual.
            Mpv.Set("target-peak", peak > 0 ? Math.Clamp(peak, 10, 10000).ToString() : "auto");
            Mpv.Set("target-colorspace-hint", on ? "yes" : "auto");
            Hdr = on ? $"on, {peak} nits" : "off";
        }
        catch (Exception e)
        {
            Hdr = "unknown";
            Log.Write("display: " + e.Message);
        }
    }

    /// Lets go of the picture before mpv frees it.
    public void Close()
    {
        if (closed) return;
        closed = true;
        look.Stop();
        display?.Dispose();
        try { if (shown != IntPtr.Zero) Native.SetSwapChain(Panel, IntPtr.Zero); }
        catch (Exception e) { Log.Write("video surface: " + e); }
        shown = IntPtr.Zero;
        Mpv?.Destroy();
    }

    /// Calls on COM objects .NET has no types for, by their place in the
    /// interface (microsoft.ui.xaml.media.dxinterop.h, dxgi1_3.h).
    static unsafe class Native
    {
        static readonly Guid PanelNative = new("63aad0b8-7c24-40ff-85a8-640d944cc325");
        static readonly Guid SwapChain2 = new("a8be2ac4-199f-4946-b331-79599fb98de7");

        [StructLayout(LayoutKind.Sequential)]
        struct Matrix { public float M11, M12, M21, M22, M31, M32; }

        public static void SetSwapChain(SwapChainPanel panel, IntPtr chain) =>
            With(((WinRT.IWinRTObject)panel).NativeObject.ThisPtr, PanelNative, p =>
                ((delegate* unmanaged[Stdcall]<IntPtr, IntPtr, int>)(*(void***)p)[3])(p, chain));

        public static void SetScale(IntPtr chain, float x, float y) =>
            With(chain, SwapChain2, p =>
            {
                var m = new Matrix { M11 = x, M22 = y };
                return ((delegate* unmanaged[Stdcall]<IntPtr, Matrix*, int>)(*(void***)p)[34])(p, &m);
            });

        static void With(IntPtr obj, Guid id, Func<IntPtr, int> call)
        {
            Marshal.ThrowExceptionForHR(Marshal.QueryInterface(obj, ref id, out var p));
            try { Marshal.ThrowExceptionForHR(call(p)); }
            finally { Marshal.Release(p); }
        }
    }
}
