using System.Runtime.InteropServices;
using System.Text;

namespace WrenTV.Player;

/// External: added while it plays, rather than in the file.
public sealed record MpvTrack(int Id, string Type, string Title, bool Selected, string? Lang = null, string? Codec = null, bool External = false);

/// Owns an mpv handle drawing into a swapchain. Events are read on a
/// background thread and handed to the UI thread.
public sealed class Mpv
{
    const string Lib = "libmpv-2.dll";

    [DllImport(Lib)] static extern IntPtr mpv_create();
    [DllImport(Lib)] static extern int mpv_initialize(IntPtr ctx);
    [DllImport(Lib)] static extern void mpv_terminate_destroy(IntPtr ctx);
    [DllImport(Lib)] static extern void mpv_wakeup(IntPtr ctx);
    [DllImport(Lib)] static extern int mpv_set_option_string(IntPtr ctx, byte[] name, byte[] data);
    [DllImport(Lib)] static extern int mpv_set_property_string(IntPtr ctx, byte[] name, byte[] data);
    [DllImport(Lib)] static extern IntPtr mpv_get_property_string(IntPtr ctx, byte[] name);
    [DllImport(Lib)] static extern int mpv_command(IntPtr ctx, IntPtr[] args);
    [DllImport(Lib)] static extern int mpv_command_async(IntPtr ctx, ulong replyUserdata, IntPtr[] args);
    [DllImport(Lib)] static extern int mpv_observe_property(IntPtr ctx, ulong replyUserdata, byte[] name, int format);
    [DllImport(Lib)] static extern IntPtr mpv_wait_event(IntPtr ctx, double timeout);
    [DllImport(Lib)] static extern void mpv_free(IntPtr data);
    [DllImport(Lib)] static extern IntPtr mpv_error_string(int error);
    [DllImport(Lib)] static extern int mpv_request_log_messages(IntPtr ctx, byte[] level);

    const int EventShutdown = 1, EventLog = 2, EventStartFile = 6, EventEndFile = 7, EventFileLoaded = 8, EventSeek = 20, EventPlaybackRestart = 21, EventVideoReconfig = 17, EventPropertyChange = 22;
    const int FormatFlag = 3, FormatInt64 = 4, FormatDouble = 5;
    const int EndReasonError = 4;

    [StructLayout(LayoutKind.Sequential)]
    struct MpvEvent { public int EventId; public int Error; public ulong ReplyUserdata; public IntPtr Data; }

    [StructLayout(LayoutKind.Sequential)]
    struct MpvEventProperty { public IntPtr Name; public int Format; public IntPtr Data; }

    [StructLayout(LayoutKind.Sequential)]
    struct MpvEventEndFile { public int Reason; public int Error; }

    [StructLayout(LayoutKind.Sequential)]
    struct MpvEventLog { public IntPtr Prefix, Level, Text; public int LogLevel; }

    IntPtr handle;
    readonly object gate = new();
    volatile bool stopping;
    readonly Action<Action> post;

    public Action<double, double>? OnTime;
    public Action<bool>? OnPause;
    public Action? OnEnd;
    public Action<List<MpvTrack>>? OnTracks;
    public Action<bool>? OnBuffering;
    public Action<string>? OnError;
    /// The picture started, or started again after a seek.
    public Action? OnStarted;
    public Action? OnSeek;
    /// The picture's surface may be new or have changed.
    public Action? OnSurface;
    /// The file is open: subtitles can be added to it.
    public Action? OnLoaded;
    /// How far it's ready to play, in whole seconds.
    public Action<double>? OnReady;

    double position, duration, publishedPosition = -1, publishedReady = -1;
    /// Why the file failed, as far as mpv's log tells.
    string? reason;

    /// Whether libmpv-2.dll loads; see LoadError when it doesn't.
    public static bool Available => LoadError is null;

    /// Why libmpv-2.dll didn't load, or null when it did. A file that's there
    /// but built for another processor (x64 on ARM, say) fails here too.
    public static string? LoadError => loadError.Value;

    static readonly Lazy<string?> loadError = new(() =>
    {
        try
        {
            NativeLibrary.Load(Lib, typeof(Mpv).Assembly, null);
            return null;
        }
        catch (Exception e)
        {
            var path = Path.Combine(AppContext.BaseDirectory, Lib);
            var arch = RuntimeInformation.ProcessArchitecture.ToString().ToLowerInvariant();
            return File.Exists(path)
                ? $"The video player (libmpv-2.dll) couldn't load on this {arch} PC: {e.Message} Reinstall the latest Wren TV."
                : "The video player (libmpv-2.dll) is missing. Reinstall Wren TV.";
        }
    });

    /// mpv has no window: it draws into a swapchain the app shows itself (see
    /// VideoSurface), at the size the app gives it, in pixels. post runs a
    /// callback on the UI thread.
    public static Mpv ForSurface(int width, int height, Action<Action> post) => new(post,
        ("gpu-context", "d3d11"), ("d3d11-output-mode", "composition"), ("d3d11-composition-size", $"{width}x{height}"),
        // One surface from start to finish, whatever is playing.
        ("force-window", "yes"), ("input-vo-keyboard", "no"),
        // mpv can't see the display in this mode; VideoSurface turns HDR on.
        ("target-colorspace-hint", "auto"));

    Mpv(Action<Action> post, params (string, string)[] output)
    {
        this.post = post;
        handle = mpv_create();
        if (handle == IntPtr.Zero) throw new InvalidOperationException("Couldn't start the video player.");
        var opts = new (string, string)[]
        {
            ("vo", "gpu-next"),
            ("gpu-api", "d3d11"),
            ("hwdec", "auto-safe"),
            // Scale 4K down to the window cleanly instead of with the fast
            // default, which looks soft and grainy on a 1080p or 1440p screen.
            ("scale", "spline36"),
            ("dscale", "mitchell"),
            ("cscale", "spline36"),
            ("correct-downscaling", "yes"),
            ("linear-downscaling", "yes"),
            ("sigmoid-upscaling", "yes"),
            ("deband", "yes"),
            ("keep-open", "yes"),
            ("idle", "yes"),
            ("input-default-bindings", "no"),
            ("osc", "no"),
            ("osd-level", "0"),
            ("terminal", "no"),
            ("cache", "yes"),
            ("demuxer-max-bytes", "400MiB"),
            ("demuxer-readahead-secs", "60"),
            ("user-agent", "WrenTV/0.1"),
            ("sub-font-size", "39"),
            ("audio-channels", "auto"),
            ("alang", "eng,en"),
            ("slang", "eng,en"),
        };
        foreach (var (k, v) in opts.Concat(output)) mpv_set_option_string(handle, Z(k), Z(v));
        if (mpv_initialize(handle) < 0) throw new InvalidOperationException("Couldn't start the video player.");
        mpv_request_log_messages(handle, Z("error"));
        foreach (var (name, format) in new[]
                 {
                     ("time-pos", FormatDouble), ("duration", FormatDouble), ("pause", FormatFlag),
                     ("eof-reached", FormatFlag), ("paused-for-cache", FormatFlag), ("demuxer-cache-time", FormatDouble), ("track-list/count", FormatInt64),
                 })
            mpv_observe_property(handle, 0, Z(name), format);
        new Thread(EventLoop) { IsBackground = true, Name = "mpv events" }.Start();
    }

    static byte[] Z(string s) => Encoding.UTF8.GetBytes(s + "\0");

    /// Plays an address, or a file by its path.
    public void Load(string what, double start)
    {
        (position, duration, publishedPosition, publishedReady) = (0, 0, -1, -1);
        Set("start", start > 1 ? "+" + start.ToString(System.Globalization.CultureInfo.InvariantCulture) : "none");
        Set("pause", "no");
        Command("loadfile", what);
    }

    public void Command(params string[] args)
    {
        lock (gate)
        {
            if (handle == IntPtr.Zero) return;
            var ptrs = new IntPtr[args.Length + 1];
            try
            {
                for (var i = 0; i < args.Length; i++) ptrs[i] = Marshal.StringToCoTaskMemUTF8(args[i]);
                mpv_command(handle, ptrs);
            }
            finally
            {
                foreach (var p in ptrs) if (p != IntPtr.Zero) Marshal.FreeCoTaskMem(p);
            }
        }
    }

    public void Set(string name, string value)
    {
        lock (gate)
        {
            if (handle != IntPtr.Zero) mpv_set_property_string(handle, Z(name), Z(value));
        }
    }

    /// Sets a property without waiting for mpv, for changes that come in
    /// quick succession (dragging the window's edge).
    public void SetSoon(string name, string value)
    {
        lock (gate)
        {
            if (handle == IntPtr.Zero) return;
            var ptrs = new[] { "set", name, value }.Select(Marshal.StringToCoTaskMemUTF8).Append(IntPtr.Zero).ToArray();
            try { mpv_command_async(handle, 0, ptrs); }
            finally { foreach (var p in ptrs) if (p != IntPtr.Zero) Marshal.FreeCoTaskMem(p); }
        }
    }

    public string? Get(string name)
    {
        lock (gate)
        {
            if (handle == IntPtr.Zero) return null;
            var p = mpv_get_property_string(handle, Z(name));
            if (p == IntPtr.Zero) return null;
            try { return Marshal.PtrToStringUTF8(p); } finally { mpv_free(p); }
        }
    }

    public void TogglePause() => Command("cycle", "pause");
    public void Seek(double t) => Command("seek", t.ToString(System.Globalization.CultureInfo.InvariantCulture), "absolute+exact");
    public void SelectTrack(MpvTrack t) => Set(t.Type == "audio" ? "aid" : "sid", t.Id.ToString());
    public void DisableSubtitles() => Set("sid", "no");

    /// Stops playback; the event thread destroys the handle.
    public void Destroy()
    {
        lock (gate)
        {
            if (handle == IntPtr.Zero || stopping) return;
            stopping = true;
            mpv_wakeup(handle);
        }
    }

    void EventLoop()
    {
        while (!stopping)
        {
            var p = mpv_wait_event(handle, -1);
            if (stopping) break;
            var ev = Marshal.PtrToStructure<MpvEvent>(p);
            switch (ev.EventId)
            {
                case EventShutdown:
                    stopping = true;
                    break;
                case EventPropertyChange:
                    HandleProperty(Marshal.PtrToStructure<MpvEventProperty>(ev.Data));
                    break;
                case EventSeek:
                    post(() => OnSeek?.Invoke());
                    break;
                case EventVideoReconfig:
                    post(() => OnSurface?.Invoke());
                    break;
                case EventPlaybackRestart:
                    post(() => OnStarted?.Invoke());
                    break;
                case EventStartFile:
                    reason = null;
                    break;
                case EventLog:
                    reason ??= Reason(Marshal.PtrToStringUTF8(Marshal.PtrToStructure<MpvEventLog>(ev.Data).Text) ?? "");
                    break;
                case EventFileLoaded:
                    PublishTracks();
                    post(() => OnLoaded?.Invoke());
                    break;
                case EventEndFile:
                    var end = Marshal.PtrToStructure<MpvEventEndFile>(ev.Data);
                    if (end.Reason == EndReasonError)
                    {
                        var msg = reason ?? $"The video couldn't be opened ({Marshal.PtrToStringUTF8(mpv_error_string(end.Error))}).";
                        post(() => OnError?.Invoke(msg));
                    }
                    break;
            }
        }
        lock (gate)
        {
            var h = handle;
            handle = IntPtr.Zero;
            if (h != IntPtr.Zero) mpv_terminate_destroy(h);
        }
    }

    /// What a line of mpv's log means to a viewer. The line itself isn't
    /// shown: it can hold the stream's private address.
    static string? Reason(string line)
    {
        var l = line.ToLowerInvariant();
        if (l.Contains("certificate verify failed")) return "The server's security certificate couldn't be verified.";
        if (System.Text.RegularExpressions.Regex.Match(l, @"http error (\d{3})") is { Success: true } m) return $"The server answered with error {m.Groups[1].Value}.";
        if (l.Contains("connection refused")) return "The server refused the connection.";
        if (l.Contains("timed out")) return "The server took too long to answer.";
        if (l.Contains("failed to resolve")) return "The server's address couldn't be found.";
        return null;
    }

    void HandleProperty(MpvEventProperty p)
    {
        if (p.Data == IntPtr.Zero) return;
        var name = Marshal.PtrToStringUTF8(p.Name);
        switch (name)
        {
            case "time-pos" when p.Format == FormatDouble:
                position = Marshal.PtrToStructure<double>(p.Data);
                if (Math.Abs(position - publishedPosition) < 0.25) return;
                publishedPosition = position;
                var (t, d) = (position, duration);
                post(() => OnTime?.Invoke(t, d));
                break;
            case "duration" when p.Format == FormatDouble:
                duration = Marshal.PtrToStructure<double>(p.Data);
                break;
            case "demuxer-cache-time" when p.Format == FormatDouble:
                var to = Math.Floor(Marshal.PtrToStructure<double>(p.Data));
                if (to == publishedReady) return;
                publishedReady = to;
                post(() => OnReady?.Invoke(to));
                break;
            case "pause" when p.Format == FormatFlag:
                var paused = Marshal.ReadInt32(p.Data) != 0;
                post(() => OnPause?.Invoke(paused));
                break;
            case "paused-for-cache" when p.Format == FormatFlag:
                var waiting = Marshal.ReadInt32(p.Data) != 0;
                post(() => OnBuffering?.Invoke(waiting));
                break;
            case "eof-reached" when p.Format == FormatFlag:
                if (Marshal.ReadInt32(p.Data) != 0) post(() => OnEnd?.Invoke());
                break;
            case "track-list/count":
                PublishTracks();
                break;
        }
    }

    void PublishTracks()
    {
        var n = int.TryParse(Get("track-list/count"), out var c) ? c : 0;
        var tracks = new List<MpvTrack>();
        for (var i = 0; i < n; i++)
        {
            var p = $"track-list/{i}/";
            var type = Get(p + "type");
            if (type is null or "video" || !int.TryParse(Get(p + "id"), out var id)) continue;
            var parts = new List<string>();
            if (Get(p + "lang") is { Length: > 0 } lang) parts.Add(Core.Languages.Name(lang));
            if (Get(p + "title") is { Length: > 0 } title) parts.Add(title);
            if (Get(p + "forced") == "yes") parts.Add("Forced");
            tracks.Add(new MpvTrack(id, type, parts.Count > 0 ? string.Join(" · ", parts) : $"Track {id}", Get(p + "selected") == "yes",
                Get(p + "lang"), Get(p + "codec"), Get(p + "external") == "yes"));
        }
        post(() => OnTracks?.Invoke(tracks));
    }
}
