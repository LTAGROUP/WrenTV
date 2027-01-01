using System.Globalization;
using System.Text.Json;

namespace WrenTV.Core;

/// How subtitles look, on this PC: the file's own and those found online.
/// Pictures of text (Blu-ray, DVD), and subtitles with a design of their own
/// (ASS), only change size and height.
public sealed record SubtitleStyle
{
    public static readonly (string Id, string Name, byte R, byte G, byte B)[] Tints =
        [("white", "White", 255, 255, 255), ("yellow", "Yellow", 255, 230, 77), ("grey", "Grey", 194, 194, 194), ("cyan", "Cyan", 128, 237, 255), ("green", "Green", 140, 245, 148)];
    public static readonly (string Id, string Name)[] Edges = [("outline", "Outline"), ("shadow", "Shadow"), ("none", "None")];
    /// Where the lines rest: near the foot of the picture, or on the very
    /// bottom edge of the screen, in the black under a wide picture.
    public static readonly (string Id, string Name)[] Places = [("picture", "Picture"), ("screen", "Screen edge")];
    public static readonly (double Value, string Name, string Short)[] Sizes =
        [(0.4, "Tiny", "XXS"), (0.55, "Extra small", "XS"), (0.75, "Small", "S"), (1, "Medium", "M"), (1.3, "Large", "L"), (1.65, "Extra large", "XL")];
    public const double Highest = 0.3;

    public double Size { get; init; } = 1;
    public string Tint { get; init; } = "white";
    /// A color of the viewer's own in place of the tint, as "#FF8800".
    public string? Hex { get; init; }
    /// How solid the black behind the words is.
    public double Background { get; init; }
    public string Edge { get; init; } = "outline";
    public string Place { get; init; } = "picture";
    /// How far up from where they rest, as a part of the picture's height.
    public double Raised { get; init; }
    /// Heavier letters.
    public bool Bold { get; init; }

    /// What someone typed as a color: "f80", "#FF8800". Null when it isn't one.
    public static string? ParseHex(string? typed)
    {
        var t = (typed ?? "").Trim().ToUpperInvariant().TrimStart('#');
        if (t.Length == 3) t = string.Concat(t.Select(c => $"{c}{c}"));
        return t.Length == 6 && t.All(char.IsAsciiHexDigit) ? "#" + t : null;
    }

    public (byte R, byte G, byte B) Rgb
    {
        get
        {
            if (Hex is { Length: 7 } h && int.TryParse(h[1..], NumberStyles.HexNumber, null, out var n)) return ((byte)(n >> 16), (byte)(n >> 8), (byte)n);
            var t = Tints.FirstOrDefault(x => x.Id == Tint);
            return t.Id == null ? ((byte)255, (byte)255, (byte)255) : (t.R, t.G, t.B);
        }
    }

    /// The same look in mpv's words. clear is the room the controls need under
    /// a line, as a part of the window's height. filling: the picture runs past
    /// the window's edges, and its own foot may be out of sight.
    public IEnumerable<(string, string)> Mpv(double clear = 0, bool filling = false)
    {
        var (r, g, b) = Rgb;
        bool boxed = Background > 0.005, onEdge = Place == "screen";
        double margin = onEdge ? 6 : 34, up = Math.Max(0, clear - margin / 720);
        var box = ((int)Math.Round(Math.Clamp(Background, 0, 1) * 255)).ToString("X2");
        return
        [
            ("sub-bold", Bold ? "yes" : "no"),
            ("sub-scale", Size.ToString(CultureInfo.InvariantCulture)),
            ("sub-color", $"#FF{r:X2}{g:X2}{b:X2}"),
            ("sub-outline-size", Edge == "outline" ? "2.2" : "0"),
            ("sub-border-style", boxed ? "background-box" : "outline-and-shadow"),
            // The box's colour, or the shadow's where there's no box.
            ("sub-back-color", "#" + (boxed ? box : Edge == "shadow" ? "D0" : "00") + "000000"),
            // The box's margin, or the shadow's distance.
            ("sub-shadow-offset", boxed ? "5" : Edge == "shadow" ? "2" : "0"),
            // In 720ths of the window's height; 34 is mpv's own.
            ("sub-margin-y", ((int)margin).ToString()),
            // Styled ones go into the black under a wide picture too.
            ("sub-ass-force-margins", onEdge || filling ? "yes" : "no"),
            ("sub-pos", Math.Max(0, (int)Math.Round(100 - (Raised + up) * 100)).ToString()),
        ];
    }

    // The look in use, kept on this PC.

    const string Key = "subtitleStyle";
    static SubtitleStyle? current;
    public static event Action? Changed;

    public static SubtitleStyle Current
    {
        get => current ??= Load();
        set
        {
            if (value == current) return;
            current = value;
            Store.Set(Key, value);
            Changed?.Invoke();
        }
    }

    /// A look kept before some of these existed keeps the rest of itself.
    static SubtitleStyle Load()
    {
        var e = Store.Get<JsonElement>(Key);
        // Before there was a whole look to choose, there was only this.
        if (e.ValueKind != JsonValueKind.Object) return new SubtitleStyle { Bold = Store.Get<bool>("subtitleBold") };
        var usual = new SubtitleStyle();
        double Num(string k, double or) => e.TryGetProperty(k, out var v) && v.ValueKind == JsonValueKind.Number ? v.GetDouble() : or;
        string Str(string k, string or, IEnumerable<string> known) =>
            e.TryGetProperty(k, out var v) && v.ValueKind == JsonValueKind.String && known.Contains(v.GetString()) ? v.GetString()! : or;
        return new SubtitleStyle
        {
            Size = Num("Size", usual.Size), Background = Num("Background", 0), Raised = Num("Raised", 0),
            Tint = Str("Tint", "white", Tints.Select(t => t.Id)), Edge = Str("Edge", "outline", Edges.Select(t => t.Id)), Place = Str("Place", "picture", Places.Select(t => t.Id)),
            Hex = e.TryGetProperty("Hex", out var h) && h.ValueKind == JsonValueKind.String ? ParseHex(h.GetString()) : null,
            Bold = e.TryGetProperty("Bold", out var b) && b.ValueKind == JsonValueKind.True,
        };
    }
}

/// How far the viewer has moved the subtitles that are on, in seconds: later,
/// or earlier below zero. It lasts until others are turned on.
public static class SubtitleShift
{
    public static double Moved(double shift, double by) => Math.Clamp(Math.Round((shift + by) * 10) / 10, -300, 300);
    public static string Name(double s) => s == 0 ? "As they are" : $"{Math.Abs(s):0.0} s {(s < 0 ? "earlier" : "later")}";
}

/// What the playback panel shows: how the title is playing right now. The
/// rows, their names and their order are the same in every app.
public sealed class PlaybackRows
{
    public string Method = "";
    public bool Offline;
    public PlayResponse? Response;
    public string? Version;
    public int? AudioIndex;
    /// The picture as it's shown, "1920×1080".
    public string? Showing, Decoder;
    public double StreamBitrate;
    /// Seconds ready past the spot that's playing.
    public double? Ahead;
    public string? Dropped;
    /// How fast the video has been coming in, in bits a second.
    public double Connection;
    public int Stalls;
    /// The subtitles that are on; null when none are.
    public string? Subtitles, Markers;

    public List<(string, string)> All()
    {
        var d = Response?.Decision;
        var info = Response?.Info;
        string? video = null, audio = null;
        if (info?.Video?.FirstOrDefault() is { } v)
            video = Join(v.Codec, v.Width is { } w ? $"{w}×{v.Height ?? 0}" : null, v.Hdr) +
                    (d == null ? "" : d.Method == "direct" || d.VideoCopy == true ? " → original" : " → transcoded");
        var want = AudioIndex ?? d?.AudioIndex;
        if ((info?.Audio?.FirstOrDefault(a => a.TypeIndex == want) ?? info?.Audio?.FirstOrDefault()) is { } au)
            audio = au.CodecLabel + (d == null ? "" : " → " + (d.Method == "direct" || d.AudioCopy == true ? "original"
                : string.IsNullOrEmpty(d.AudioCodec) ? "transcoded" : d.AudioCodec.ToUpperInvariant()));
        var play = Join(Method, Response?.Engine);
        (string, string?)[] rows =
        [
            ("Playback", play.Length > 0 ? play : Offline ? "Downloaded" : "—"),
            ("Version", Version), ("Container", info?.Container), ("Video", video), ("Audio", audio),
            ("Source bitrate", Mbps(info?.Bitrate ?? 0)), ("Showing", Showing), ("Decoder", Decoder), ("Stream bitrate", Mbps(StreamBitrate)),
            ("Buffer ahead", Ahead is { } s ? $"{s:0.0} s" : null), ("Dropped frames", Dropped), ("Connection", Mbps(Connection)),
            ("Stalls", Stalls > 0 ? Stalls.ToString() : null), ("Subtitles", string.IsNullOrEmpty(Subtitles) ? "Off" : Subtitles),
            ("Skip markers", string.IsNullOrEmpty(Markers) ? "none" : Markers), ("Why", d?.Reasons is { } why ? string.Join("; ", why) : null),
        ];
        return rows.Where(r => !string.IsNullOrEmpty(r.Item2)).Select(r => (r.Item1, r.Item2!)).ToList();
    }

    static string? Mbps(double bps) => bps > 0 ? $"{bps / 1_000_000:0.0} Mbps" : null;
    static string Join(params string?[] parts) => string.Join(" · ", parts.Where(p => !string.IsNullOrEmpty(p)));
}
