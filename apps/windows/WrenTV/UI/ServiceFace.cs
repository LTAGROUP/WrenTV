using System.Runtime.InteropServices.WindowsRuntime;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Media.Imaging;
using Windows.Graphics.Imaging;
using Windows.UI;
using WrenTV.Core;

namespace WrenTV.UI;

/// A streaming service's tile: its own artwork on one solid field of its
/// color, edge to edge. The logos are app icons: a mark on white is lifted off
/// to sit on the brand's color, a few others are lifted off their own
/// background, and the rest have their edges carried out to the tile's.
sealed class ServiceFace : Grid
{
    sealed record Art(byte[] Pixels, Color? Solid, Color[]? Left, Color[]? Right);

    const int N = 300;
    static readonly HttpClient http = new() { Timeout = TimeSpan.FromSeconds(15) };
    static readonly Dictionary<Uri, Art> made = [];

    /// Icons whose own background wouldn't carry to the tile's edges: the
    /// tile's color, how the mark is told from its background, and whether it
    /// keeps its colors.
    static readonly Dictionary<string, (Color Field, double Floor, double Gain, bool Keep)> lifted = new()
    {
        ["Hulu"] = (Of(0.071, 0.604, 0.341), 175, 3.4, false),
        ["Disney+"] = (Of(0.027, 0.353, 0.439), 120, 2, false),
        ["Apple TV+"] = (Of(0.086, 0.086, 0.086), 75, 2.4, true),
        ["Apple TV"] = (Of(0.086, 0.086, 0.086), 75, 2.4, true),
        ["Peacock"] = (Of(0.122, 0.11, 0.114), 75, 2.4, true),
        ["Peacock Premium"] = (Of(0.122, 0.11, 0.114), 75, 2.4, true),
    };

    static Color Of(double r, double g, double b) => Color.FromArgb(255, (byte)(r * 255), (byte)(g * 255), (byte)(b * 255));

    public ServiceFace(string name, string? color, Uri? logo, double height)
    {
        var k = height / 112;
        var field = Kit.Hex(color) ?? Of(0.23, 0.21, 0.25);
        Background = new SolidColorBrush(field);
        var words = Ui.Title(name, 16 * k);
        words.TextWrapping = TextWrapping.WrapWholeWords;
        words.TextAlignment = TextAlignment.Center;
        words.HorizontalAlignment = HorizontalAlignment.Center;
        words.VerticalAlignment = VerticalAlignment.Center;
        words.Margin = new Thickness(12 * k);
        Children.Add(words);
        if (logo == null) return;
        if (made.TryGetValue(logo, out var had)) Put(had, k);
        else App.OnUi(async () =>
        {
            try
            {
                var bytes = await http.GetByteArrayAsync(logo);
                var art = await Task.Run(() => Make(bytes, name));
                made[logo] = art;
                Put(art, k);
            }
            catch (Exception e) { Log.Write("service logo: " + e.Message); }
        });
    }

    void Put(Art a, double k)
    {
        Children.Clear();
        if (a.Solid is { } c) Background = new SolidColorBrush(c);
        if (a.Left is { } left && a.Right is { } right)
        {
            static Border Side(Color[] c) => new()
            {
                Background = new LinearGradientBrush
                {
                    StartPoint = new(0, 0), EndPoint = new(0, 1),
                    GradientStops = { new GradientStop { Color = c[0], Offset = 0 }, new GradientStop { Color = c[1], Offset = 0.5 }, new GradientStop { Color = c[2], Offset = 1 } },
                },
            };
            Children.Add(Kit.Columns(0, (Side(left), true), (Side(right), true)));
        }
        var bmp = new WriteableBitmap(N, N);
        a.Pixels.CopyTo(bmp.PixelBuffer);
        bmp.Invalidate();
        var size = (a.Left == null ? 136 : 128) * k;
        // Taller than the tile, which cuts it off top and bottom.
        Children.Add(new Image { Source = bmp, Width = size, Height = size, Stretch = Stretch.Uniform, Margin = new Thickness(0, (112 * k - size) / 2, 0, (112 * k - size) / 2), HorizontalAlignment = HorizontalAlignment.Center });
    }

    static async Task<Art> Make(byte[] bytes, string name)
    {
        using var stream = new MemoryStream(bytes).AsRandomAccessStream();
        var decoder = await BitmapDecoder.CreateAsync(stream);
        var data = await decoder.GetPixelDataAsync(BitmapPixelFormat.Bgra8, BitmapAlphaMode.Straight,
            new BitmapTransform { ScaledWidth = N, ScaledHeight = N, InterpolationMode = BitmapInterpolationMode.Fant }, ExifOrientationMode.IgnoreExifOrientation, ColorManagementMode.DoNotColorManage);
        var px = data.DetachPixelData();
        // On white, as the icons are drawn.
        for (var i = 0; i < px.Length; i += 4)
        {
            var a = px[i + 3] / 255.0;
            for (var c = 0; c < 3; c++) px[i + c] = (byte)(px[i + c] * a + 255 * (1 - a));
            px[i + 3] = 255;
        }
        Color At(double x, double y)
        {
            var i = ((int)(y * (N - 1)) * N + (int)(x * (N - 1))) * 4;
            return Color.FromArgb(255, px[i + 2], px[i + 1], px[i]);
        }
        double[] ys = [0.1, 0.5, 0.88];
        var left = ys.Select(y => At(0.08, y)).ToArray();
        var right = ys.Select(y => At(0.92, y)).ToArray();
        byte[] Lift(Func<double, double, double, double, double, double> alpha, bool keep)
        {
            var o = new byte[px.Length];
            for (var y = 0; y < N; y++)
                for (var x = 0; x < N; x++)
                {
                    var i = (y * N + x) * 4;
                    var a = Math.Clamp(alpha((double)x / N, (double)y / N, px[i + 2], px[i + 1], px[i]), 0, 255) / 255;
                    for (var c = 0; c < 3; c++) o[i + c] = (byte)((keep ? px[i + c] : 255) * a);
                    o[i + 3] = (byte)(a * 255);
                }
            return o;
        }
        static double Low(Color c) => Math.Min(c.R, Math.Min(c.G, c.B));
        if (Low(left[1]) >= 240 && Low(right[1]) >= 240)
            return new(Lift((_, _, r, g, b) => (248 - Math.Min(r, Math.Min(g, b))) * 1.7, false), null, null, null);
        if (lifted.TryGetValue(name, out var l))
            return new(Lift((u, v, r, g, b) =>
                // Past the icon's rounded corners is white, not the mark.
                u is < 0.07 or > 0.95 || v is < 0.1 or > 0.9 || Math.Abs(2 * u - 1) * Math.Abs(2 * v - 1) >= 0.55 ? 0
                    : ((l.Keep ? Math.Max(r, Math.Max(g, b)) : Math.Min(r, Math.Min(g, b))) - l.Floor) * l.Gain, l.Keep), l.Field, null, null);
        // Its sides fade into the field.
        for (var x = 0; x < N; x++)
        {
            var u = (double)x / N;
            var a = Math.Clamp(Math.Min((u - 0.03) / 0.11, (0.97 - u) / 0.11), 0, 1);
            for (var y = 0; y < N; y++)
                for (var c = 0; c < 4; c++) { var i = (y * N + x) * 4 + c; px[i] = (byte)(px[i] * a); }
        }
        return new(px, null, left, right);
    }
}
