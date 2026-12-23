namespace WrenTV.Core;

/// When a stream that broke is started again by itself: up to 6 times in 10
/// minutes, at least 5 s apart. The server decides what plays next; this only
/// stops a loop. Times are Environment.TickCount64 milliseconds.
public sealed class RecoveryLimit
{
    readonly List<long> times = [];

    public bool Allow(long now)
    {
        times.RemoveAll(t => now - t >= 600_000);
        if (times.Count >= 6 || (times.Count > 0 && now - times[^1] < 5_000)) return false;
        times.Add(now);
        return true;
    }
}

/// How one play went, for the server's owner: the wait for the first picture
/// and the rebuffers after it.
public sealed class PlaybackTiming(long pressed)
{
    public long? FirstFrameMs { get; private set; }
    public int Stalls { get; private set; }
    public long StallMs { get; private set; }
    long? stalledAt, soughtAt;

    public void Playing(long now)
    {
        FirstFrameMs ??= now - pressed;
        EndStall(now);
    }

    /// The picture stopped to buffer. Waiting for the first picture or just
    /// after a seek is expected, so it isn't counted.
    public void Waiting(long now)
    {
        if (FirstFrameMs == null || stalledAt != null || now - soughtAt < 5_000) return;
        stalledAt = now;
        Stalls++;
    }

    public void EndStall(long now)
    {
        if (stalledAt is { } at) StallMs += now - at;
        stalledAt = null;
    }

    public void Sought(long now) => soughtAt = now;
}

/// The optional part of a progress report; older servers ignore it. Error is
/// set only when playback failed.
public sealed record PlaybackHealth(string? SessionId = null, long? FirstFrameMs = null, int? Stalls = null, long? StallMs = null, string? Error = null);
