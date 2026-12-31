namespace WrenTV.Core;

/// A watch tracker accounts can be linked to. The server says which it has.
public sealed record Tracker(string Id, string Name)
{
    /// The credit Trakt's API policy asks for in an app's About or Settings.
    public const string TraktCredit = "Wren TV uses Trakt but is not endorsed or certified by Trakt.";

    /// What servers from before the list have.
    public static readonly Tracker[] First = [new("simkl", "Simkl"), new("trakt", "Trakt")];

    /// What the watchlist switch does, in every app's words.
    public static string WatchlistNote(string name) => $"Titles you add or remove here change on {name} too, and the other way around";
}

/// The caller's link to a tracker, from /api/me/trackers or /api/me/<tracker>.
public sealed class TrackerStatus
{
    public string? Id { get; set; }
    public string? Label { get; set; }
    public bool Available { get; set; }
    public bool Linked { get; set; }
    public TrackerAccount? Account { get; set; }
    public TrackerPending? Pending { get; set; }
    public bool? Importing { get; set; }

    /// Worth checking again soon: waiting on approval or an import.
    public bool Busy => Waiting || Bringing;
    /// A code is up, for the viewer to approve.
    public bool Waiting => Pending != null && string.IsNullOrEmpty(Pending.Error);
    /// Its history is being imported.
    public bool Bringing => Importing == true || Account?.ImportStatus == "running";

    /// What a page says under a tracker's rows.
    public string Note(string name)
    {
        if (Linked && Account is { } a)
        {
            if (Bringing) return "Importing your history…";
            if (a.ImportStatus == "done")
                return $"Last import: {Say.Count(a.ImportMovies ?? 0, "movie")} and {Say.Count(a.ImportEpisodes ?? 0, "episode")} marked watched.";
            return string.IsNullOrEmpty(a.ImportStatus) ? $"What you watch here is marked watched on {name}." : $"Import failed: {a.ImportStatus}";
        }
        if (Pending?.Error is { Length: > 0 } e) return e;
        if (Waiting) return $"Waiting for you to approve it on {name}…";
        return $"Link your {name} account to import what you’ve already watched, and keep {name} and your watchlist up to date from here.";
    }
}

public sealed class TrackerAccount
{
    public string? Username { get; set; }
    public bool Scrobble { get; set; }
    /// The watchlists follow each other; null on servers that can't.
    public bool? Watchlist { get; set; }
    public string? ImportStatus { get; set; }
    public long? ImportAt { get; set; }
    public int? ImportMovies { get; set; }
    public int? ImportEpisodes { get; set; }
}

public sealed class TrackerPending
{
    public string UserCode { get; set; } = "";
    public string Url { get; set; } = "";
    public string? UrlComplete { get; set; }
    public string? Error { get; set; }
}

public static class TrackerCalls
{
    sealed class All { public List<TrackerStatus> Trackers { get; set; } = []; }

    public static async Task<List<(Tracker Tracker, TrackerStatus Status)>> Trackers(this WrenTVApi api)
    {
        try
        {
            return [.. (await api.Get<All>("/api/me/trackers")).Trackers.Where(s => s.Id != null).Select(s => (new Tracker(s.Id!, s.Label ?? s.Id!), s))];
        }
        catch (WrenTVException e) when (e.Status == 404)
        {
            var list = new List<(Tracker, TrackerStatus)>();
            foreach (var t in Tracker.First)
                try { list.Add((t, await api.Get<TrackerStatus>($"/api/me/{t.Id}"))); } catch { }
            return list;
        }
    }

    // What's watched here is sent there, its history imported, and the
    // watchlists follow each other.
    public static Task TrackerLink(this WrenTVApi api, Tracker t) => api.Send(HttpMethod.Post, $"/api/me/{t.Id}/link");
    public static Task TrackerCancelLink(this WrenTVApi api, Tracker t) => api.Send(HttpMethod.Delete, $"/api/me/{t.Id}/link");
    public static Task TrackerUnlink(this WrenTVApi api, Tracker t) => api.Send(HttpMethod.Delete, $"/api/me/{t.Id}");
    public static Task TrackerImport(this WrenTVApi api, Tracker t) => api.Send(HttpMethod.Post, $"/api/me/{t.Id}/import");
    public static Task TrackerScrobble(this WrenTVApi api, Tracker t, bool on) => api.Send(HttpMethod.Patch, $"/api/me/{t.Id}", body: new { scrobble = on });
    public static Task TrackerWatchlist(this WrenTVApi api, Tracker t, bool on) => api.Send(HttpMethod.Patch, $"/api/me/{t.Id}", body: new { watchlist = on });
}
