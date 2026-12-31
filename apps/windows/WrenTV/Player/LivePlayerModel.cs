using System.Net.Http;
using WrenTV.Core;

namespace WrenTV.Player;

/// A live channel through mpv, which reads both the HLS and the plain MPEG-TS
/// streams providers send. Changing channel loads the new stream into it.
public sealed class LivePlayerModel
{
    public enum PhaseKind { Loading, Error, Playing }

    readonly WrenTVApi api;
    readonly Mpv mpv;
    /// The channels up and down step through.
    public List<LiveChannel> Channels { get; }
    public LiveChannel Channel { get; private set; }
    public PhaseKind Phase { get; private set; } = PhaseKind.Loading;
    public string? Error { get; private set; }
    public bool Paused { get; private set; }
    public bool Buffering { get; private set; }
    public bool Muted { get; private set; }
    public double Volume { get; private set; } = 1;
    public event Action? Changed;

    string? sessionId;
    Uri? stream;
    CancellationTokenSource? tuning;
    bool stopped;

    public LivePlayerModel(WrenTVApi api, Mpv mpv, LiveChannel channel, List<LiveChannel> channels)
    {
        this.api = api;
        this.mpv = mpv;
        Channel = channel;
        Channels = channels.Count > 0 ? channels : [channel];
        mpv.Set("cache-secs", "20");
        mpv.OnPause = p => { Paused = p; Changed?.Invoke(); };
        mpv.OnBuffering = b => { Buffering = b; Changed?.Invoke(); };
        mpv.OnEnd = () => Ended("The channel stopped sending video.");
        mpv.OnError = Ended;
    }

    void Set(PhaseKind p, string? error = null)
    {
        Phase = p;
        Error = error;
        Changed?.Invoke();
    }

    public void Tune(LiveChannel ch)
    {
        tuning?.Cancel();
        var ct = (tuning = new CancellationTokenSource()).Token;
        Channel = ch;
        Buffering = false;
        stream = null;
        mpv.Command("stop");
        Set(PhaseKind.Loading);
        var old = sessionId;
        sessionId = null;
        App.OnUi(async () =>
        {
            if (old != null) _ = api.StopSession(old);
            try
            {
                var r = await api.PlayChannel(ch.Id);
                if (ct.IsCancellationRequested || stopped) { await api.StopSession(r.SessionId); return; }
                sessionId = r.SessionId;
                stream = api.Absolute(r.Url);
                mpv.Load(stream.AbsoluteUri, 0);
                Set(PhaseKind.Playing);
            }
            catch (Exception e)
            {
                if (!ct.IsCancellationRequested && !stopped) Set(PhaseKind.Error, e.Message);
            }
        });
    }

    public void Retry() => Tune(Channel);

    /// Steps through the list: +1 is the next channel.
    public void Step(int d)
    {
        var i = Channels.FindIndex(c => c.Id == Channel.Id);
        if (i < 0 || Channels.Count < 2) return;
        Tune(Channels[(i + d + Channels.Count) % Channels.Count]);
    }

    /// Shows why the channel ended: when the server owner stopped it, or gave
    /// its connection to someone else, the stream's address now answers 410
    /// with their message.
    void Ended(string fallback)
    {
        if (Phase != PhaseKind.Playing || stream is not { } url) return;
        Set(PhaseKind.Error, fallback);
        App.OnUi(async () =>
        {
            try
            {
                using var cts = new CancellationTokenSource(TimeSpan.FromSeconds(15));
                using var resp = await WrenTVApi.Http.GetAsync(url, HttpCompletionOption.ResponseHeadersRead, cts.Token);
                if ((int)resp.StatusCode != 410) return;
                var why = (await resp.Content.ReadAsStringAsync(cts.Token)).Trim();
                if (why.StartsWith("The server owner", StringComparison.Ordinal) && stream == url && Phase == PhaseKind.Error) Set(PhaseKind.Error, why);
            }
            catch { }
        });
    }

    public void TogglePause() { if (Phase == PhaseKind.Playing) mpv.TogglePause(); }

    public void ToggleMute()
    {
        Muted = !Muted;
        mpv.Set("mute", Muted ? "yes" : "no");
        Changed?.Invoke();
    }

    public void SetVolume(double v)
    {
        Volume = Math.Clamp(v, 0, 1);
        Muted = false;
        mpv.Set("volume", ((int)Math.Round(Volume * 100)).ToString());
        mpv.Set("mute", "no");
        Changed?.Invoke();
    }

    public void Stop()
    {
        if (stopped) return;
        stopped = true;
        tuning?.Cancel();
        if (sessionId is { } sid) _ = api.StopSession(sid);
        sessionId = null;
        mpv.Command("stop");
    }
}
