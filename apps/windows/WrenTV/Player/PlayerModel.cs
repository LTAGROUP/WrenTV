using System.Globalization;
using System.Text.RegularExpressions;
using WrenTV.Core;

namespace WrenTV.Player;

/// Plays one item (then the next episode) through mpv: asks the server for a
/// stream, reports progress, finds subtitles that fit, and offers skip recap,
/// intro and credits, and up next. One mpv lasts as long as the player.
public sealed class PlayerModel
{
    public enum PhaseKind { Loading, Pending, Error, Playing, Ended }
    public enum SkipKind { Recap, Intro, Credits }
    public sealed record Note(string Text, bool Done = false, bool Busy = true);

    readonly WrenTVApi api;
    readonly Mpv mpv;
    public string ItemId { get; private set; }
    public string Title { get; }
    public string? Subtitle { get; private set; }
    bool fromStart;
    /// Plays a downloaded file instead of asking the server.
    string? localFile;
    double localPosition;
    /// Saves the spot in a downloaded copy.
    public Action<string, double, double>? OnLocalProgress;
    public bool IsOffline => localFile != null;

    public PhaseKind Phase { get; private set; } = PhaseKind.Loading;
    public string? Message { get; private set; }
    public string MethodLabel { get; private set; } = "";

    public double Position { get; private set; }
    public double Duration { get; private set; }
    /// Where the viewer sent it, until the picture gets there. The timeline
    /// stays on this spot, and further skips count from it.
    public double? SeekTarget { get; private set; }
    /// The spot the controls show.
    public double Shown => SeekTarget ?? Position;
    public bool Paused { get; private set; }
    public bool Buffering { get; private set; }
    /// How far the video is ready to play.
    public double Ready { get; private set; }
    public double Volume { get; private set; } = 1;
    public bool Muted { get; private set; }

    public List<MediaStream> AudioStreams { get; private set; } = [];
    public int? AudioIndex { get; private set; }
    public List<MpvTrack> Tracks { get; private set; } = [];
    public List<MediaVersion> Versions { get; private set; } = [];
    public string? FileId { get; private set; }
    public List<Chapter> Chapters { get; private set; } = [];
    public Markers Markers { get; private set; } = new();
    /// What the skip button offers right now.
    public SkipKind? Skip { get; private set; }
    public Item? UpNext { get; private set; }
    /// The episode after this one, looked up when playback starts.
    public Item? NextEpisode { get; private set; }
    /// This episode, for the episode list; null for a movie.
    public Item? Episode { get; private set; }

    /// What's happening with the subtitles, said over the picture.
    public Note? SubtitleNote { get; private set; }
    /// The language the server is finding (or found) subtitles in.
    public string? AutoLanguage { get; private set; }
    /// A word about versions, said over the picture for a moment.
    public string? Notice { get; private set; }
    /// Looking for new versions right now.
    public bool Looking { get; private set; }
    /// The viewer's settings, for putting their language first.
    public UserPrefs? Prefs { get; private set; }
    /// The server can search the subtitle sites for this title.
    public bool OnlineSubtitles { get; private set; }
    /// Subtitles downloaded from the sites for this session.
    public List<SubtitleTrack> SideTracks { get; private set; } = [];
    /// The download that's on, by its track number.
    public int? SideOn { get; private set; }
    /// How many seconds later the viewer has moved the subtitles that are on.
    public double SubtitleShift { get; private set; }

    /// Anything shown changed.
    public event Action? Changed;
    /// Only the position moved.
    public event Action? Ticked;
    /// Playback is done and the player should close.
    public event Action? CloseRequested;

    /// No credits marker: the next-episode popup appears this long before the
    /// end of an episode that has a next one.
    const double UpNextLead = 30;

    PlayResponse? response;
    /// The next play request asks for a new link: the last one failed.
    bool freshLink;
    /// The version that failed, so the server tries another first.
    string? failedFile;
    /// The version mpv has open.
    string? openFile;
    /// mpv plays the file itself, and switches its audio. Otherwise the
    /// server's stream has one audio track.
    bool direct;
    string? sessionId;
    readonly RecoveryLimit recovery = new();
    /// A broken stream is being started again; further errors are the same break.
    bool recovering;
    PlaybackTiming timing = new(Now);
    /// Where this stream was started, the spot to keep if it never showed a picture.
    double resumeAt;
    double lastSpeed;
    int seekId;
    /// The viewer chose subtitles themself, so none are chosen for them.
    bool subtitlesByHand;
    /// The download on now was the server's pick for this file.
    bool sideIsAuto;
    /// The tracks that were on when a stream stopped, for the same file again.
    (string? File, int? Audio, int? Subtitle)? kept;
    (SubtitleTrack Track, bool Auto)? keptSide;
    List<Cue>? loadedCues;
    TaskCompletionSource opened = new();
    CancellationTokenSource? load, progress, versionsWatch, auto, look, noticeWait, sideRefresh, recoveryWait;
    readonly HashSet<SkipKind> dismissed = [];
    bool stopped;

    static long Now => Environment.TickCount64;
    double Spot => SeekTarget ?? (timing.FirstFrameMs == null ? resumeAt : Position);
    PlaybackHealth Health(string? error = null) => new(sessionId, timing.FirstFrameMs,
        timing.Stalls > 0 ? timing.Stalls : null, timing.Stalls > 0 ? timing.StallMs : null,
        error is { Length: > 200 } ? error[..200] : error);

    public PlayerModel(PlayTarget target, WrenTVApi api, Mpv mpv)
    {
        this.api = api;
        this.mpv = mpv;
        ItemId = target.ItemId;
        Title = target.Title;
        Subtitle = target.Subtitle;
        fromStart = target.FromStart;
        FileId = target.FileId;
        localFile = target.LocalFile;
        localPosition = target.LocalPosition;
        mpv.OnTime = (t, d) =>
        {
            if (Phase != PhaseKind.Playing) return;
            Position = t;
            if (d > 0) Duration = d;
            UpdateSkip();
            Ticked?.Invoke();
        };
        mpv.OnReady = t => { Ready = t; Ticked?.Invoke(); };
        mpv.OnPause = p =>
        {
            Paused = p;
            if (p) timing.EndStall(Now);
            Changed?.Invoke();
        };
        mpv.OnBuffering = b =>
        {
            Buffering = b;
            if (!b) timing.EndStall(Now);
            else if (!Paused) timing.Waiting(Now);
            Changed?.Invoke();
        };
        mpv.OnLoaded = () => opened.TrySetResult();
        mpv.OnStarted = () => { timing.Playing(Now); Arrived(); };
        mpv.OnSeek = () => timing.Sought(Now);
        mpv.OnTracks = t => { Tracks = t; Changed?.Invoke(); };
        mpv.OnEnd = () =>
        {
            // A stream that breaks partway ends early instead of failing.
            if (Duration > 0 && Position < Duration - 120 && !IsOffline) Failed("The stream ended early.");
            else Finished();
        };
        mpv.OnError = Failed;
        ApplyStyle();
    }

    void Set(PhaseKind p, string? message = null)
    {
        Phase = p;
        Message = message;
        Changed?.Invoke();
    }

    static CancellationToken Renew(ref CancellationTokenSource? c)
    {
        c?.Cancel();
        c = new CancellationTokenSource();
        return c.Token;
    }

    static async Task<bool> Wait(double seconds, CancellationToken ct)
    {
        try { await Task.Delay(TimeSpan.FromSeconds(seconds), ct); return true; } catch (OperationCanceledException) { return false; }
    }

    static async Task<T?> Quiet<T>(Task<T> t) where T : class
    {
        try { return await t; } catch { return null; }
    }

    // Starting and stopping

    public void Start(double? at = null)
    {
        var ct = Renew(ref load);
        App.OnUi(() => Run(at, ct));
    }

    async Task Run(double? startAt, CancellationToken ct)
    {
        Set(PhaseKind.Loading);
        timing = new PlaybackTiming(Now);
        resumeAt = startAt ?? 0;
        if (localFile is { } file)
        {
            // mpv plays any container, so downloads never need the server.
            MethodLabel = "Downloaded";
            direct = true;
            Open(file, startAt ?? (fromStart ? 0 : localPosition), null, null);
            return;
        }
        PlayResponse resp;
        // Only the first answered ask says it's a retry.
        var restarting = freshLink;
        var failed = failedFile;
        bool? retry = freshLink ? true : null;
        freshLink = false;
        failedFile = null;
        int busy = 0, away = 0;
        while (true)
        {
            if (ct.IsCancellationRequested || stopped) return;
            var asked = Environment.TickCount64;
            try
            {
                resp = await api.Play(ItemId, new PlayRequest { FileId = FileId, AudioIndex = AudioIndex, FailedFileId = failed, Retry = retry });
                retry = null;
                failed = null;
            }
            catch (Exception e)
            {
                if (ct.IsCancellationRequested || stopped) return;
                var w = e as WrenTVException;
                // The server is full: say so and ask a few more times.
                if (w?.Status is 429 or 503 && busy < 5)
                {
                    busy++;
                    Set(PhaseKind.Pending, e.Message);
                    if (!await Wait(4, ct)) return;
                    continue;
                }
                // Starting a broken stream again while the server restarts.
                if (restarting && away < 6 && w != null && (w.Unreachable || WrenTVApi.AwayStatus(w.Status)))
                {
                    away++;
                    Set(PhaseKind.Pending, "Reconnecting to the server…");
                    if (!await Wait(5, ct)) return;
                    continue;
                }
                Set(PhaseKind.Error, e.Message);
                return;
            }
            // A streamed title is still being found: keep the viewer here and retry.
            if (resp.Status != "pending") break;
            if (ct.IsCancellationRequested || stopped) return;
            Set(PhaseKind.Pending, resp.Message ?? "Finding a stream…");
            // One the server already held for a while has the next source on its way.
            if (!await Wait(Math.Max(3 - (Environment.TickCount64 - asked) / 1000.0, 0.3), ct)) return;
        }
        if (stopped || ct.IsCancellationRequested)
        {
            if (resp.SessionId is { } unused) await api.StopSession(unused);
            return;
        }
        if (resp.Url is not { } path)
        {
            Set(PhaseKind.Error, "The server didn't return a stream.");
            return;
        }
        sessionId = resp.SessionId;
        response = resp;
        lastSpeed = 0;
        OnlineSubtitles = resp.OnlineSubtitles ?? false;
        SideTracks = (resp.Subtitles ?? []).Where(t => t.Index >= 10000 && t.Url != null).ToList();
        // Keep the same file when restarting for an audio change.
        FileId = resp.FileId ?? FileId;
        Versions = resp.Versions ?? [];
        WatchVersions();
        AudioStreams = resp.Info?.Audio ?? [];
        AudioIndex ??= resp.Decision?.AudioIndex;
        Duration = resp.Duration ?? 0;
        Chapters = resp.Chapters ?? resp.Info?.Chapters ?? [];
        Markers = resp.Markers ?? new Markers();
        MethodLabel = Describe(resp);
        direct = resp.Method == "direct";
        PlayStream(path, startAt ?? (fromStart ? 0 : resp.ResumePosition ?? 0));

        if (NextEpisode == null) App.OnUi(FindNextEpisode);
        if (Prefs == null) App.OnUi(async () => { Prefs = await Quiet(api.Prefs()); Changed?.Invoke(); });
        if (subtitlesByHand) return;
        if (resp.AutoSubtitles is { Length: > 0 } lang) StartAuto(lang);
        else if (resp.SubtitleIndex is >= 0 and var i && resp.Subtitles?.FirstOrDefault(t => t.Index == i) is { Language: { Length: > 0 } own } t)
        {
            // mpv shows pictures of text as they are; they stay until words are found to fit.
            if (IsPicture(t.Codec)) StartAuto(own, standIn: true); else StartAuto(own, i);
        }
    }

    /// Plays the session's stream with the tracks the server chose from the
    /// viewer's language settings (mpv counts from 1), or those that were on
    /// in the same file before.
    void PlayStream(string path, double start)
    {
        int? audio = null, subtitle = null;
        if (direct)
        {
            audio = (AudioIndex ?? response?.Decision?.AudioIndex) is { } a ? a + 1 : null;
            subtitle = response?.SubtitleIndex is >= 0 and var s ? s + 1 : null;
            if (kept is { } k && k.File == FileId)
            {
                audio = k.Audio ?? audio;
                if (subtitlesByHand) subtitle = k.Subtitle;
            }
        }
        var side = keptSide;
        (kept, keptSide) = (null, null);
        Open(api.Absolute(path).AbsoluteUri, start, audio, subtitle);
        // A download that was on goes on again, if the server still has it.
        if (side is { } was && SideTracks.FirstOrDefault(t => t.Index == was.Track.Index || t.Title == was.Track.Title && t.Language == was.Track.Language) is { } again)
            App.OnUi(async () => { await TurnOnSide(again); sideIsAuto = was.Auto; });
    }

    void Open(string what, double start, int? audio, int? subtitle)
    {
        opened = new TaskCompletionSource();
        openFile = FileId;
        SideOn = null;
        sideIsAuto = false;
        SeekTarget = null;
        Ready = 0;
        Buffering = false;
        mpv.Set("aid", audio?.ToString() ?? "auto");
        mpv.Set("sid", subtitle?.ToString() ?? "no");
        mpv.Load(what, start);
        Position = resumeAt = start;
        Set(PhaseKind.Playing);
        StartProgressLoop();
    }

    /// Lets go of what's playing, remembering what was on in it.
    void Halt()
    {
        auto?.Cancel();
        SubtitleNote = null;
        sideRefresh?.Cancel();
        progress?.Cancel();
        DropRecovery();
        if (Tracks.Count > 0)
        {
            kept = (openFile, Tracks.FirstOrDefault(t => t.Type == "audio" && t.Selected)?.Id, Tracks.FirstOrDefault(t => t.Type == "sub" && t.Selected && !t.External)?.Id);
            keptSide = SideTracks.FirstOrDefault(t => t.Index == SideOn) is { } s && !sideIsAuto ? (s, false) : null;
        }
        SeekTarget = null;
        SideOn = null;
        sideIsAuto = false;
        Tracks = [];
        mpv.Command("stop");
    }

    public void Stop()
    {
        if (stopped) return;
        stopped = true;
        var (pos, dur, sid, item) = (Shown, Duration, sessionId, ItemId);
        var health = Health();
        if (IsOffline) OnLocalProgress?.Invoke(item, pos, dur);
        foreach (var c in new[] { load, versionsWatch, look, noticeWait }) c?.Cancel();
        _ = Task.Run(async () =>
        {
            if (pos > 5) await api.ReportProgress(item, pos, dur, health: health);
            if (sid != null) await api.StopSession(sid);
        });
        Halt();
    }

    void EndSession()
    {
        var old = sessionId;
        sessionId = null;
        if (old != null) _ = api.StopSession(old);
    }

    void RestartStream(double pos)
    {
        Halt();
        EndSession();
        Start(pos);
    }

    // Controls

    /// Pauses or goes on. Once it's over, starts it again.
    public void TogglePause()
    {
        if (Phase == PhaseKind.Ended) SeekTo(0);
        else if (Phase == PhaseKind.Playing) mpv.TogglePause();
    }

    public void SeekBy(double d) => SeekTo(Math.Clamp(Shown + d, 0, Math.Max(Duration, 0)));

    public void SeekTo(double t)
    {
        if (Phase == PhaseKind.Ended)
        {
            // Back into something that's over: mpv waits paused at its end.
            UpNext = null;
            Phase = PhaseKind.Playing;
            mpv.Set("pause", "no");
            StartProgressLoop();
        }
        if (Phase != PhaseKind.Playing) return;
        var id = ++seekId;
        SeekTarget = t;
        mpv.Seek(t); // OnStarted says it's there
        Changed?.Invoke();
        // Whatever happens, the timeline doesn't stay on a spot that never comes.
        Settle(id, 30);
    }

    async void Settle(int id, double seconds)
    {
        await Task.Delay(TimeSpan.FromSeconds(seconds));
        if (id != seekId || SeekTarget == null) return;
        SeekTarget = null;
        Changed?.Invoke();
    }

    /// mpv shows a picture again. After quick skips it can be the one of an
    /// earlier skip, so the timeline waits for its own.
    void Arrived()
    {
        if (SeekTarget is not { } t) return;
        if (double.TryParse(mpv.Get("time-pos"), CultureInfo.InvariantCulture, out var at) && Math.Abs(at - t) < 2)
        {
            Position = at;
            SeekTarget = null;
            UpdateSkip();
            Changed?.Invoke();
        }
        else Settle(seekId, 1.5);
    }

    public void SetVolume(double v)
    {
        Volume = Math.Clamp(v, 0, 1);
        Muted = false;
        mpv.Set("volume", ((int)Math.Round(Volume * 100)).ToString());
        mpv.Set("mute", "no");
        Changed?.Invoke();
    }

    public void ToggleMute()
    {
        Muted = !Muted;
        mpv.Set("mute", Muted ? "yes" : "no");
        Changed?.Invoke();
    }

    /// Switching audio in the server's stream needs a new one.
    public bool SwitchesAudioInPlayer => direct;

    public void SelectAudio(int typeIndex)
    {
        if (typeIndex == AudioIndex) return;
        AudioIndex = typeIndex;
        RestartStream(Spot);
    }

    public void SelectAudio(MpvTrack t)
    {
        SelectTrack(t, "audio");
        AudioIndex = t.Id - 1;
    }

    void SelectTrack(MpvTrack? t, string type)
    {
        if (t != null) mpv.SelectTrack(t); else mpv.DisableSubtitles();
        Tracks = Tracks.Select(x => x.Type == type ? x with { Selected = x.Id == t?.Id } : x).ToList();
        Changed?.Invoke();
    }

    // Versions

    /// A streamed title's lookup goes on after play starts: pick up the versions it finds.
    void WatchVersions()
    {
        var ct = Renew(ref versionsWatch);
        var id = ItemId;
        App.OnUi(async () =>
        {
            if (!await Wait(5, ct)) return;
            for (var i = 0; i < 15; i++)
            {
                if (await Quiet(api.Versions(id)) is not { } r || ct.IsCancellationRequested) return;
                if (r.Versions is { Count: > 0 } v) { Versions = v; Changed?.Invoke(); }
                if (FileId is { } f && r.Markers?.GetValueOrDefault(f) is { } m) { Markers = m; Changed?.Invoke(); }
                if (r.Looking != true || !await Wait(20, ct)) return;
            }
        });
    }

    /// Plays another version of the item from the same spot.
    public void SelectVersion(string id)
    {
        if (id == FileId) return;
        FileId = id;
        ForgetFile();
        RestartStream(Spot);
    }

    /// Another file: its tracks are its own, and a download that fitted the
    /// last one may not fit this.
    void ForgetFile()
    {
        AudioIndex = null; // track numbers differ between files
        SetShift(0);
        if (sideIsAuto) DropSide();
    }

    /// This version doesn't work right: the server picks another, from the same spot.
    public void TryAnotherVersion()
    {
        failedFile = FileId;
        freshLink = true;
        FileId = null;
        if (Phase == PhaseKind.Playing) ForgetFile(); else AudioIndex = null;
        RestartStream(Spot);
    }

    /// Looks for new versions while this one keeps playing.
    public void LookForVersions()
    {
        if (Looking || IsOffline) return;
        Looking = true;
        var id = ItemId;
        var had = Versions.Select(v => v.Id).ToHashSet();
        Say("Looking for new versions…", 0);
        var ct = Renew(ref look);
        App.OnUi(async () =>
        {
            try
            {
                var r = await api.FindVersions(id);
                for (var misses = 0; r.Looking == true && misses < 4;)
                {
                    if (!await Wait(3, ct)) return;
                    if (await Quiet(api.Versions(id)) is { } next) r = next; else misses++;
                }
                if (ct.IsCancellationRequested) return;
                if (r.Versions is { Count: > 0 } v) Versions = v;
                var n = Versions.Count(x => !had.Contains(x.Id));
                Looking = false;
                Say(n == 0 ? "Nothing new was found." : $"Found {n} new version{(n == 1 ? "" : "s")}.");
            }
            catch (Exception e)
            {
                if (ct.IsCancellationRequested) return;
                Looking = false;
                Say(e.Message, 5);
            }
        });
    }

    /// Says something over the picture for a moment, or until the next word.
    async void Say(string text, double seconds = 3)
    {
        Notice = text;
        var ct = Renew(ref noticeWait);
        Changed?.Invoke();
        if (seconds <= 0 || !await Wait(seconds, ct)) return;
        Notice = null;
        Changed?.Invoke();
    }

    // Subtitles

    /// Pictures of text (Blu-ray, DVD, broadcast): they can't be restyled.
    public static bool IsPicture(string? codec) => codec is "hdmv_pgs_subtitle" or "dvd_subtitle" or "dvb_subtitle" or "xsub";

    /// The subtitles on now are pictures.
    public bool PicturesOn => Tracks.Any(t => t.Type == "sub" && t.Selected && IsPicture(t.Codec));
    public bool SubtitlesOn => Tracks.Any(t => t.Type == "sub" && t.Selected);
    /// The subtitles on now can be swapped for another match.
    public bool CanSwapSubtitles => OnlineSubtitles && sessionId != null && (SideOn != null || SubtitlesOn);

    double covered;

    /// What the controls cover at the foot of the window, as a part of its height.
    public void Cover(double part)
    {
        if (Math.Abs(covered - part) < 0.001) return;
        covered = part;
        ApplyStyle();
    }

    /// The picture fills the window, its edges cut off.
    public bool Filling { get; set; }

    public void ApplyStyle()
    {
        foreach (var (k, v) in SubtitleStyle.Current.Mpv(covered, Filling)) mpv.SetSoon(k, v);
    }

    /// The viewer turned on one of mpv's tracks, or subtitles off.
    public void ChooseSubtitle(MpvTrack? t)
    {
        ByHand();
        SetShift(0);
        sideRefresh?.Cancel(); // it would load the last one again over this
        SideOn = null;
        SelectTrack(t, "sub");
    }

    /// Turns on a subtitle-site download the viewer picked.
    public void ChooseSide(SubtitleTrack t)
    {
        ByHand();
        App.OnUi(() => TurnOnSide(t));
    }

    void ByHand()
    {
        subtitlesByHand = true;
        sideIsAuto = false;
        auto?.Cancel();
        AutoLanguage = null;
        SubtitleNote = null;
        Changed?.Invoke();
    }

    /// The viewer asked for a language the file doesn't have.
    public void FindSubtitles(string lang)
    {
        ByHand();
        subtitlesByHand = false;
        StartAuto(lang);
    }

    /// The viewer says the subtitles showing are wrong.
    public void WrongSubtitles()
    {
        var lang = AutoLanguage ?? SideTracks.FirstOrDefault(t => t.Index == SideOn)?.Language
            ?? (Prefs?.SubtitleLanguage is { Length: > 0 } p ? p : "en");
        subtitlesByHand = false;
        if (SideOn != null) DropSide(); else SelectTrack(null, "sub");
        StartAuto(lang, wrong: true);
    }

    void SetNote(Note? n)
    {
        if (n == SubtitleNote) return;
        SubtitleNote = n;
        Changed?.Invoke();
    }

    /// Has the server find subtitles that fit, and shows what it's doing. The
    /// video never waits for it.
    /// standIn: the file's own is showing and right, but as pictures, so words
    /// take over only once they're known to fit, and nothing is said.
    void StartAuto(string lang, int? track = null, bool wrong = false, bool standIn = false)
    {
        if (!OnlineSubtitles || sessionId is not { } sid) return;
        var ct = Renew(ref auto);
        AutoLanguage = lang;
        var id = ItemId;
        var name = Languages.Name(lang);
        if (wrong) SetNote(new Note("Finding a better match…"));
        App.OnUi(async () =>
        {
            var tried = wrong;
            var checks = 0;
            var got = await Quiet(api.StartAutoSubtitles(id, sid, lang, track, wrong));
            if (ct.IsCancellationRequested) return;
            if (got == null)
            {
                // A server from before this: whatever the player shows stays.
                SetNote(wrong ? new Note("Another match couldn’t be looked for.", Busy: false) : null);
                if (await Wait(4, ct)) SetNote(null);
                return;
            }
            for (var misses = 0; misses <= 10;)
            {
                if (ct.IsCancellationRequested || sid != sessionId) return;
                switch (got.State)
                {
                    case not "on" when standIn: break;
                    case "loading": SetNote(new Note($"Loading {name} subtitles…")); break;
                    case "searching":
                        if (!tried) SetNote(new Note(track == null ? $"Finding {name} subtitles…" : "Those didn’t load. Finding the best match online…"));
                        break;
                    case "checking":
                        await ShowAuto(got.Track, ct);
                        if (!ct.IsCancellationRequested) {
                            // They're showing, and a check can take minutes, so it isn't mentioned.
                            checks++;
                            SetNote(checks <= 2 ? new Note($"{name} subtitles are on", Done: true, Busy: false) : null);
                        }
                        break;
                    case "retrying":
                        DropSide();
                        if (!wrong) SetNote(new Note("Those don’t line up. Trying another…"));
                        tried = true;
                        checks = 0;
                        break;
                    case "on":
                        await ShowAuto(got.Track, ct);
                        if (!ct.IsCancellationRequested) SetNote(checks > 2 ? null : new Note($"{name} subtitles are on", Done: true, Busy: false));
                        break;
                    case "none":
                        DropSide();
                        SetNote(new Note(got.Message ?? "No subtitles were found.", Busy: false));
                        break;
                    default: SetNote(null); break;
                }
                if (ct.IsCancellationRequested) return;
                if (got.Done)
                {
                    if (await Wait(got.State == "none" ? 5 : 2.2, ct)) SetNote(null);
                    return;
                }
                if (!await Wait(1, ct)) return;
                if (await Quiet(api.AutoSubtitles(id, sid, lang)) is { } next) { got = next; misses = 0; } else misses++;
            }
            if (!ct.IsCancellationRequested) SetNote(null);
        });
    }

    async Task ShowAuto(SubtitleTrack? t, CancellationToken ct)
    {
        if (t == null || sideIsAuto && SideOn == t.Index) return;
        DropSide();
        if (SideTracks.All(x => x.Index != t.Index)) SideTracks = [.. SideTracks, t];
        await TurnOnSide(t, ct);
        if (!ct.IsCancellationRequested) sideIsAuto = true;
    }

    /// Takes a downloaded subtitle off the picture.
    void DropSide()
    {
        sideRefresh?.Cancel();
        if (SideOn is { } on)
        {
            mpv.Command("sub-remove"); // the one showing, when it's a download
            Tracks = Tracks.Where(t => !(t.External && t.Selected)).ToList();
            SideTracks = SideTracks.Where(t => t.Index != on).ToList();
        }
        SideOn = null;
        sideIsAuto = false;
        SetShift(0);
        Changed?.Invoke();
    }

    /// Turns on a download, in place of the stream's subtitles. mpv reads the
    /// file itself and lists it with its own tracks.
    async Task TurnOnSide(SubtitleTrack track, CancellationToken ct = default)
    {
        if (track.Url is not { } url) return;
        // Nothing can be added to a file that isn't open yet.
        var file = opened;
        await file.Task;
        if (file != opened || stopped || ct.IsCancellationRequested) return;
        if (SideOn != track.Index) SetShift(0);
        var name = track.Title ?? track.Language ?? "Online";
        if (Tracks.FirstOrDefault(t => t.Type == "sub" && t.External && t.Title.Contains(name)) is { } had) SelectTrack(had, "sub");
        else mpv.Command("sub-add", api.Absolute(url).AbsoluteUri, "select", name);
        SideOn = track.Index;
        loadedCues = null;
        RefreshSide(url);
        Changed?.Invoke();
    }

    /// The server answers at once with a download timed as far as it can tell
    /// yet, so it's asked again, and mpv reads it again, until that's done.
    async void RefreshSide(string url)
    {
        var ct = Renew(ref sideRefresh);
        string? last = null;
        for (var misses = 0; misses < 5;)
        {
            if (!await Wait(4, ct)) return;
            try
            {
                var (text, complete) = await api.SubtitleText(url, ct);
                if (ct.IsCancellationRequested || stopped) return;
                if (text != last)
                {
                    last = text;
                    var cues = Cue.Parse(text);
                    // Better timing where the viewer is takes the place of their own.
                    if (loadedCues is { } old && !Cue.Agree(old, cues, Position - SubtitleShift)) SetShift(0);
                    loadedCues = cues;
                    mpv.Command("sub-reload");
                }
                if (complete) return;
            }
            catch { misses++; }
        }
    }

    public void MoveSubtitles(double by)
    {
        if (!SubtitlesOn) return;
        SetShift(Core.SubtitleShift.Moved(SubtitleShift, by));
        Changed?.Invoke();
    }

    void SetShift(double s)
    {
        SubtitleShift = s;
        mpv.Set("sub-delay", s.ToString(CultureInfo.InvariantCulture));
    }

    // Failures

    /// Starts over after a failure. The failed stream is closed on the server
    /// first, or it keeps reading the source.
    public void Retry()
    {
        freshLink = !IsOffline;
        var at = Spot;
        Halt();
        EndSession();
        Start(at > 0 ? at : null);
    }

    /// A stream that fails partway is started again from the same spot, a few
    /// times at most: the server resolves a fresh link or plays another version.
    /// A server that stopped answering is waited for instead, since the file
    /// did nothing wrong.
    void Failed(string message)
    {
        if (Phase != PhaseKind.Playing || recovering) return;
        if (IsOffline)
        {
            Set(PhaseKind.Error, message);
            return;
        }
        var (id, sid, pos, dur) = (ItemId, sessionId, Spot, Duration);
        recovering = true;
        var ct = Renew(ref recoveryWait);
        var health = Health();
        App.OnUi(async () =>
        {
            // The server owner may have stopped it: say so rather than starting again.
            var outcome = await api.Report(id, pos, dur, true, health);
            if (ct.IsCancellationRequested || stopped || id != ItemId || sid != sessionId) return;
            if (outcome.Stopped is { } why)
            {
                StoppedByServer(why);
                return;
            }
            // A server that is stopping still answers, but not for streams.
            var away = outcome.Away || (response?.Url is { } url && await api.StreamStateOf(url, ct) == StreamState.Away);
            if (ct.IsCancellationRequested) return;
            recovering = false;
            if (stopped || id != ItemId || sid != sessionId || Phase != PhaseKind.Playing) return;
            if (away)
            {
                WaitForServer(pos);
                return;
            }
            // Reported with the next play, whether it's this retry or Try again.
            failedFile = FileId;
            if (recovery.Allow(Now))
            {
                Retry();
                return;
            }
            progress?.Cancel();
            if (sid != null) _ = api.ReportProgress(id, pos, dur, health: Health(message));
            Set(PhaseKind.Error, message);
        });
    }

    /// Waits out a server that is restarting or unreachable, then carries on in
    /// the same session. Only one the server no longer has is asked for again.
    void WaitForServer(double pos)
    {
        if (response?.Url is not { } path)
        {
            Retry();
            return;
        }
        // Everything goes on as it was, whoever chose it.
        var side = SideTracks.FirstOrDefault(t => t.Index == SideOn) is { } s ? (s, sideIsAuto) : ((SubtitleTrack, bool)?)null;
        var wasByHand = subtitlesByHand;
        Halt();
        keptSide = side;
        resumeAt = pos;
        var (id, sid, dur) = (ItemId, sessionId, Duration);
        var ct = Renew(ref recoveryWait);
        recovering = true;
        Set(PhaseKind.Pending, "Waiting for the server…");
        App.OnUi(async () =>
        {
            var state = await api.WaitForStream(path, ct);
            if (ct.IsCancellationRequested || stopped || id != ItemId || sid != sessionId) return;
            recovering = false;
            if (state == StreamState.There)
            {
                subtitlesByHand = kept != null;
                PlayStream(path, pos);
                subtitlesByHand = wasByHand;
            }
            else if (state == StreamState.Gone)
            {
                // It may be gone because the server owner stopped it.
                var outcome = await api.Report(id, pos, dur, health: Health());
                if (ct.IsCancellationRequested || stopped || id != ItemId || sid != sessionId) return;
                if (outcome.Stopped is { } why)
                {
                    sessionId = null;
                    Set(PhaseKind.Error, why);
                }
                else
                {
                    timing = new PlaybackTiming(Now); // so the spot is where it was
                    resumeAt = pos;
                    Retry();
                }
            }
            else Set(PhaseKind.Error, "Couldn't reach the server.");
        });
    }

    void DropRecovery()
    {
        recoveryWait?.Cancel();
        recovering = false;
    }

    /// The server owner ended this stream from the dashboard: stop and say why.
    void StoppedByServer(string message)
    {
        if (Phase != PhaseKind.Playing) return;
        sessionId = null;
        // Stopped on purpose: the file didn't fail.
        failedFile = null;
        resumeAt = Spot;
        Halt();
        Set(PhaseKind.Error, message);
    }

    // Chapters & skipping

    public Chapter? CurrentChapter => Chapters.LastOrDefault(c => c.Start <= Position + 0.01);

    void UpdateSkip()
    {
        var t = Position;
        // Seeking back before a marker offers it again.
        if (Markers.Recap is { } r && t < r.Start) dismissed.Remove(SkipKind.Recap);
        if (Markers.Intro is { } i && t < i.Start) dismissed.Remove(SkipKind.Intro);
        // No credits marker: offer the next episode over the last seconds of an
        // episode that has one. It only moves on when the viewer picks it.
        var credits = Markers.Credits ?? (NextEpisode != null && Duration >= 300
            ? new TimeRange { Start = Duration - UpNextLead, End = Duration + 1 } : null);
        if (credits is { } c0 && t < c0.Start - 1) dismissed.Remove(SkipKind.Credits);

        bool In(TimeRange? m, SkipKind k) => m is { } x && t >= x.Start && t < x.End - 1 && !dismissed.Contains(k);
        SkipKind? next = In(Markers.Recap, SkipKind.Recap) ? SkipKind.Recap : In(Markers.Intro, SkipKind.Intro) ? SkipKind.Intro : In(credits, SkipKind.Credits) ? SkipKind.Credits : null;
        if (Skip == next) return;
        Skip = next;
        Changed?.Invoke();
    }

    public void SkipNow()
    {
        switch (Skip)
        {
            case SkipKind.Recap when Markers.Recap is { } r: Leap(SkipKind.Recap, r.End); break;
            case SkipKind.Intro when Markers.Intro is { } i: Leap(SkipKind.Intro, i.End); break;
            case SkipKind.Credits: SkipCredits(); break;
        }
    }

    void Leap(SkipKind k, double to)
    {
        dismissed.Add(k);
        Skip = null;
        SeekTo(to);
    }

    /// Skips the credits: the next episode when there is one, else the end.
    public void SkipCredits()
    {
        dismissed.Add(SkipKind.Credits);
        Skip = null;
        if (NextEpisode != null)
        {
            UpNext = NextEpisode;
            PlayNext();
        }
        else
        {
            Finished();
            CloseRequested?.Invoke();
        }
    }

    /// Keeps watching the credits.
    public void DismissCredits()
    {
        dismissed.Add(SkipKind.Credits);
        Skip = null;
        Changed?.Invoke();
    }

    // Episodes

    /// A season's episodes, or a show's seasons.
    public async Task<List<Item>> Children(string id) => (await Quiet(api.Item(id)))?.Children ?? [];

    /// The episode after this one: the next in its season, else the first of the next season.
    async Task FindNextEpisode()
    {
        var id = ItemId;
        if (await Quiet(api.Item(id)) is not { Item: { Kind: "episode" } ep } || id != ItemId) return;
        Episode = ep;
        Changed?.Invoke();
        Item? next = null;
        if (ep.ParentId is { } season) next = (await Children(season)).Where(x => x.EpisodeNumber > ep.EpisodeNumber).MinBy(x => x.EpisodeNumber);
        if (next == null && ep.ShowId is { } show && (await Children(show)).Where(x => x.SeasonNumber > ep.SeasonNumber).MinBy(x => x.SeasonNumber) is { } later)
            next = (await Children(later.Id)).MinBy(x => x.EpisodeNumber);
        if (id != ItemId) return;
        NextEpisode = next;
        Changed?.Invoke();
    }

    void Finished()
    {
        if (Phase != PhaseKind.Playing) return;
        progress?.Cancel();
        var (id, dur) = (ItemId, Duration);
        var health = Health();
        if (NextEpisode != null) UpNext = NextEpisode;
        Set(PhaseKind.Ended);
        App.OnUi(async () =>
        {
            await api.ReportProgress(id, dur, dur, health: health);
            if (UpNext != null) return;
            if (await Quiet(api.Item(id)) is not { Item: { Kind: "episode", ShowId: { } showId } }) return;
            if (await Quiet(api.Item(showId)) is not { NextEpisode: { } next } || next.Id == id || id != ItemId || stopped) return;
            UpNext = next;
            Changed?.Invoke();
        });
    }

    public void PlayNext()
    {
        if (UpNext is not { } next) return;
        // Moving on counts as finishing this one.
        var (id, dur) = (ItemId, Duration);
        if (Phase == PhaseKind.Playing) _ = api.ReportProgress(id, dur, dur, health: Health());
        SwitchTo(next);
    }

    /// Goes on to the next episode, when there is one.
    public bool Advance()
    {
        if (UpNext == null && NextEpisode == null) return false;
        UpNext ??= NextEpisode;
        PlayNext();
        return true;
    }

    /// Plays another episode picked from the episode list.
    public void PlayEpisode(Item ep)
    {
        if (ep.Id == ItemId) return;
        var (id, pos, dur) = (ItemId, Position, Duration);
        if (Phase == PhaseKind.Playing && pos > 5) _ = api.ReportProgress(id, pos, dur, health: Health());
        SwitchTo(ep);
    }

    void SwitchTo(Item next)
    {
        if (IsOffline) OnLocalProgress?.Invoke(ItemId, Phase == PhaseKind.Ended ? 0 : Position, Duration);
        Halt();
        EndSession();
        look?.Cancel();
        noticeWait?.Cancel();
        (kept, keptSide) = (null, null);
        (freshLink, failedFile, subtitlesByHand, Looking, fromStart) = (false, null, false, false, false);
        (AutoLanguage, Notice, UpNext, NextEpisode, Episode, Skip) = (null, null, null, null, null, null);
        SideTracks = [];
        SetShift(0);
        localFile = null; // the next episode streams from the server
        ItemId = next.Id;
        Subtitle = $"{next.EpisodeLabel} · {next.Title}";
        dismissed.Clear();
        Chapters = [];
        Markers = new Markers();
        FileId = null;
        Versions = [];
        AudioIndex = null;
        (Position, Duration) = (0, 0);
        Start();
    }

    // Progress

    void StartProgressLoop()
    {
        var ct = Renew(ref progress);
        App.OnUi(async () =>
        {
            while (await Wait(10, ct))
            {
                if (Position <= 5) continue;
                if (IsOffline)
                {
                    if (!Paused) OnLocalProgress?.Invoke(ItemId, Position, Duration);
                    continue;
                }
                // Reported while paused too, so the dashboard shows it paused.
                var reason = await api.ReportProgress(ItemId, Position, Duration, Paused, Health());
                if (reason == null) continue;
                if (!ct.IsCancellationRequested) StoppedByServer(reason);
                return;
            }
        });
    }

    // Stats

    /// What the stats panel shows: how the title is playing right now.
    public List<(string, string)> Stats()
    {
        double? Number(string name) => double.TryParse(mpv.Get(name), CultureInfo.InvariantCulture, out var v) ? v : null;
        // Nothing comes in while it's full; the last figure stands.
        if (Number("cache-speed") is > 0 and var speed) lastSpeed = speed * 8;
        return new PlaybackRows
        {
            Method = MethodLabel, Offline = IsOffline, Response = IsOffline ? null : response, Version = Versions.FirstOrDefault(v => v.Id == FileId)?.Label, AudioIndex = AudioIndex,
            Subtitles = SideTracks.FirstOrDefault(t => t.Index == SideOn) is { } side ? $"{side.Label} · Found online" : Tracks.FirstOrDefault(t => t.Type == "sub" && t.Selected)?.Title,
            Markers = Markers.Source, Showing = mpv.Get("width") is { } w && mpv.Get("height") is { } h ? $"{w}×{h}" : null,
            Decoder = mpv.Get("hwdec-current") is { Length: > 0 } hw ? hw == "no" ? "Software" : $"Hardware ({hw})" : null,
            StreamBitrate = Number("video-bitrate") ?? 0, Ahead = Number("demuxer-cache-duration"), Dropped = mpv.Get("frame-drop-count"), Connection = lastSpeed, Stalls = timing.Stalls,
        }.All();
    }

    static string Describe(PlayResponse r)
    {
        var parts = new List<string>();
        switch (r.Method)
        {
            case "direct": parts.Add("Direct Play (mpv)"); break;
            case "remux": parts.Add("Direct Stream"); break;
            case "transcode": parts.Add("Transcode"); break;
        }
        if (r.Info?.Video?.FirstOrDefault() is { Hdr: { Length: > 0 } h } v) parts.Add(v.DvProfile is { } p ? $"{h} P{p}" : h);
        if (r.Info?.Audio?.FirstOrDefault(a => a.TypeIndex == r.Decision?.AudioIndex) is { } au) parts.Add(au.CodecLabel);
        return string.Join(" · ", parts);
    }

    /// A line of a downloaded subtitle, to tell whether a newer copy moved it.
    sealed record Cue(double Start, string Text)
    {
        /// Reads WebVTT, which is what the server hands out.
        public static List<Cue> Parse(string vtt)
        {
            var cues = new List<Cue>();
            foreach (var block in vtt.Replace("\r\n", "\n").Split("\n\n"))
            {
                var lines = block.Split('\n');
                var i = Array.FindIndex(lines, l => l.Contains("-->"));
                if (i < 0 || Clock(lines[i].Split("-->")[0]) is not { } at) continue;
                var text = Regex.Replace(string.Join("\n", lines[(i + 1)..]), "<[^>]+>", "").Trim();
                if (text.Length > 0) cues.Add(new Cue(at, text));
            }
            return [.. cues.OrderBy(c => c.Start)];
        }

        static double? Clock(string s)
        {
            double total = 0;
            foreach (var part in s.Trim().Replace(',', '.').Split(':'))
            {
                if (!double.TryParse(part, CultureInfo.InvariantCulture, out var v)) return null;
                total = total * 60 + v;
            }
            return total;
        }

        /// Whether a newer copy has the line at t where the old one does.
        public static bool Agree(List<Cue> old, List<Cue> now, double t)
        {
            if (now.Count != old.Count || old.Count == 0) return false;
            var i = Math.Max(0, old.FindLastIndex(c => c.Start <= t));
            return Math.Abs(old[i].Start - now[i].Start) < 0.2;
        }
    }
}
