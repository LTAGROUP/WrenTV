using System.Net;
using System.Net.Http.Headers;
using System.Runtime.CompilerServices;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace WrenTV.Core;

public sealed class WrenTVException(string message, int status = 0, bool unreachable = false) : Exception(message)
{
    /// The profile in use was deleted: only listing and opening others works.
    public bool ProfileGone { get; init; }
    /// The profile opens with its PIN, or with another than the one sent.
    public bool PinRequired { get; init; }
    /// Too many tries: seconds until the next.
    public int? RetryAfter { get; init; }

    public int Status { get; } = status;
    /// The server didn't answer (restarting, say), as opposed to this PC being offline.
    public bool Unreachable { get; } = unreachable;
}

/// What became of a progress report: Stopped says why the server owner ended the
/// stream; Away means the server didn't answer.
public readonly record struct ReportOutcome(string? Stopped = null, bool Away = false);

/// Whether a session's stream can still be read.
public enum StreamState { There, Gone, Away }

static class Json
{
    public static readonly JsonSerializerOptions Options = new()
    {
        PropertyNamingPolicy = JsonNamingPolicy.CamelCase,
        PropertyNameCaseInsensitive = true,
        DefaultIgnoreCondition = JsonIgnoreCondition.WhenWritingNull,
        NumberHandling = JsonNumberHandling.AllowReadingFromString,
    };

    public static T Parse<T>(string s) => JsonSerializer.Deserialize<T>(s, Options)!;
    public static string Write<T>(T v) => JsonSerializer.Serialize(v, Options);
}

/// Thin async client for the Wren TV server API.
public sealed class WrenTVApi
{
    public Uri BaseUrl { get; }
    public TokenSource? Auth { get; }

    internal static readonly HttpClient Http = new(new SocketsHttpHandler
    {
        PooledConnectionLifetime = TimeSpan.FromMinutes(5),
        AutomaticDecompression = DecompressionMethods.All,
    })
    { Timeout = Timeout.InfiniteTimeSpan };

    public const string ClientName = "Wren TV for Windows";

    /// A random id for this install (not tied to the hardware), so the server
    /// can remember what this player couldn't play.
    static readonly Lazy<string> deviceId = new(() =>
    {
        if (Store.Get<string>("deviceId") is { Length: > 0 } id) return id;
        id = Guid.NewGuid().ToString();
        Store.Set("deviceId", id);
        return id;
    });

    /// What the server says with an error.
    sealed class Refusal
    {
        public string? Error { get; set; }
        public bool? ProfileGone { get; set; }
        public bool? PinRequired { get; set; }
        public int? RetryAfter { get; set; }
    }

    /// The server says the open profile was deleted.
    public static event Action? ProfileGone;

    public WrenTVApi(Uri baseUrl, TokenSource? auth = null)
    {
        BaseUrl = baseUrl;
        Auth = auth;
    }

    public Uri Url(string path, IEnumerable<(string, string)>? query = null)
    {
        var b = new UriBuilder(BaseUrl);
        b.Path = b.Path.TrimEnd('/') + path;
        if (query != null)
            b.Query = string.Join("&", query.Select(q => $"{Uri.EscapeDataString(q.Item1)}={Uri.EscapeDataString(q.Item2)}"));
        return b.Uri;
    }

    /// Absolute URL for a server-relative path like "/stream/…".
    public Uri Absolute(string path) => new(BaseUrl, path);

    public Uri? ImageUrl(string? path, string size = "w342")
    {
        if (string.IsNullOrEmpty(path)) return null;
        return Url($"/api/images/{size}/{path.TrimStart('/')}");
    }

    public async Task<(string Body, int Status)> Send(HttpMethod method, string path, IEnumerable<(string, string)>? query = null,
                                                       object? body = null, TimeSpan? timeout = null)
    {
        using var req = new HttpRequestMessage(method, Url(path, query));
        req.Headers.Add("X-WrenTV-Client", ClientName);
        req.Headers.Add("X-WrenTV-Device", deviceId.Value);
        if (Auth != null) req.Headers.Authorization = new AuthenticationHeaderValue("Bearer", await Auth.Token());
        if (body != null) req.Content = new StringContent(JsonSerializer.Serialize(body, body.GetType(), Json.Options), Encoding.UTF8, "application/json");
        using var cts = new CancellationTokenSource(timeout ?? TimeSpan.FromSeconds(30));
        HttpResponseMessage resp;
        try { resp = await Http.SendAsync(req, cts.Token); }
        catch (OperationCanceledException) { throw new WrenTVException("The server took too long to answer.", unreachable: true); }
        catch (HttpRequestException e) { throw new WrenTVException(e.Message, unreachable: e.HttpRequestError != HttpRequestError.NameResolutionError); }
        using (resp)
        {
            var text = await resp.Content.ReadAsStringAsync();
            var status = (int)resp.StatusCode;
            if (status >= 400)
            {
                Refusal? r = null;
                try { r = Json.Parse<Refusal>(text); } catch { }
                if (r?.ProfileGone == true) ProfileGone?.Invoke();
                throw new WrenTVException(r?.Error ?? resp.ReasonPhrase ?? $"Error {status}", status)
                {
                    ProfileGone = r?.ProfileGone == true, PinRequired = r?.PinRequired == true, RetryAfter = r?.RetryAfter,
                };
            }
            return (text, status);
        }
    }

    public async Task<T> Get<T>(string path, IEnumerable<(string, string)>? query = null) =>
        Json.Parse<T>((await Send(HttpMethod.Get, path, query)).Body);

    public async Task<T> Post<T>(string path, object? body = null, TimeSpan? timeout = null) =>
        Json.Parse<T>((await Send(HttpMethod.Post, path, body: body, timeout: timeout)).Body);

    // Endpoints

    public Task<ServerInfo> ServerInfo() => Get<ServerInfo>("/api/server");

    /// Signs in with a server ticket from the account service; the server
    /// answers with a token of its own.
    public Task<AuthResponse> Exchange(string ticket) =>
        Post<AuthResponse>("/api/auth/exchange", new { ticket, device = Environment.MachineName });

    public Task<AuthResponse> Login(string username, string password) =>
        Post<AuthResponse>("/api/auth/login", new { username, password, device = Environment.MachineName });

    public Task<AuthResponse> SetupOwner(string username, string password) =>
        Post<AuthResponse>("/api/setup/owner", new { username, password, displayName = username });

    public Task<PairStart> StartPair(string device) => Post<PairStart>("/api/pair", new { device });
    public Task<PairPoll> PollPair(string code, string secret) => Post<PairPoll>($"/api/pair/{code}/poll", new { secret });

    public Task<MeResponse> Me() => Get<MeResponse>("/api/me");
    public Task<HomeResponse> Home() => Get<HomeResponse>("/api/home");
    public Task<List<Library>> Libraries() => Get<List<Library>>("/api/libraries");

    public Task<ItemPage> Items(string library, string sort, string? genre = null, bool unwatched = false)
    {
        var q = new List<(string, string)> { ("sort", sort), ("limit", "5000") };
        if (genre != null) q.Add(("genre", genre));
        if (unwatched) q.Add(("unwatched", "1"));
        return Get<ItemPage>($"/api/libraries/{library}/items", q);
    }

    public Task<List<GenreCount>> Genres(string? library = null) =>
        Get<List<GenreCount>>("/api/genres", library == null ? null : [("libraryId", library)]);

    /// Collections the owner shows as rows on a library's page, in order.
    /// Older servers don't have them.
    public async Task<List<CollectionShelf>> LibraryRows(string library)
    {
        try { return await Get<List<CollectionShelf>>($"/api/libraries/{library}/rows"); }
        catch (WrenTVException e) when (e.Status == 404) { return []; }
    }

    public Task<ItemPage> GenreItems(string genre, string? library = null, string sort = "title", string? kind = null, bool unwatched = false)
    {
        var q = new List<(string, string)> { ("genre", genre), ("sort", sort) };
        if (library != null) q.Add(("libraryId", library));
        if (kind != null) q.Add(("kind", kind));
        if (unwatched) q.Add(("unwatched", "1"));
        return Get<ItemPage>("/api/genres/items", q);
    }

    public Task<List<WrenCollection>> Collections(string? library = null) =>
        Get<List<WrenCollection>>("/api/collections", library == null ? null : [("libraryId", library)]);

    /// from and to are YYYY-MM-DD; a week at a time.
    /// types is all, tv or movies.
    public Task<CalendarResponse> Calendar(string from, string to, string types) =>
        Get<CalendarResponse>("/api/calendar", [("from", from), ("to", to), ("types", types), ("movies", "library"),
            ("tz", ((int)TimeZoneInfo.Local.GetUtcOffset(DateTimeOffset.Now).TotalSeconds).ToString())]);

    public Task<Person> Person(int id) => Get<Person>($"/api/people/{id}");

    /// Collections whose names match, a franchise's among them.
    public Task<List<WrenCollection>> SearchCollections(string q) => Get<List<WrenCollection>>("/api/collections", [("q", q)]);

    /// sort is null for the collection's own order (and a big one's rows).
    public Task<CollectionDetail> Collection(string id, string? sort = null) =>
        Get<CollectionDetail>($"/api/collections/{id}", sort == null ? null : [("sort", sort)]);

    /// A page of the collection in order (or by sort), limit titles from offset.
    public Task<CollectionPageData> CollectionPage(string id, string? sort, int offset, int limit = 40)
    {
        var q = new List<(string, string)> { ("limit", limit.ToString()), ("offset", offset.ToString()) };
        if (sort != null) q.Add(("sort", sort));
        return Get<CollectionPageData>($"/api/collections/{id}", q.ToArray());
    }

    public Task AddToCollection(string id, string item) => Send(HttpMethod.Post, $"/api/collections/{id}/items", body: new { itemIds = new[] { item } });
    public Task RemoveFromCollection(string id, string item) => Send(HttpMethod.Delete, $"/api/collections/{id}/items/{item}");
    /// The collections an item is in.
    public Task<List<string>> ItemCollections(string id) => Get<List<string>>($"/api/items/{id}/collections");

    public Task<UserPrefs> Prefs() => Get<UserPrefs>("/api/me/prefs");
    public async Task<UserPrefs> SetPrefs(UserPrefs p) => Json.Parse<UserPrefs>((await Send(HttpMethod.Patch, "/api/me/prefs", body: p)).Body);
    /// Changes only whether the watchlist leaves out what's been watched.
    public async Task SetHideWatched(bool on) => await Send(HttpMethod.Patch, "/api/me/prefs", body: new HideWatchedPref { HideWatched = on });
    /// Just the poster size, so changing it doesn't resend the rest.
    public async Task SetPosterSize(string size) => await Send(HttpMethod.Patch, "/api/me/prefs", body: new PosterPref { PosterSize = size });
    public async Task<string?> PosterSize() => (await Get<PosterPref>("/api/me/prefs")).PosterSize;

    /// A TV waiting to be signed in with a code, and signing it in as the caller.
    public Task<PairInfo> PairInfo(string code) => Get<PairInfo>($"/api/pair/{code}");
    public Task ApprovePair(string code) => Send(HttpMethod.Post, $"/api/pair/{code}/approve");

    public Task<ItemDetail> Item(string id) => Get<ItemDetail>($"/api/items/{id}");
    public Task<Extras> Extras(string id) => Get<Extras>($"/api/items/{id}/extras");
    public Task<DiscoverHome> DiscoverHome() => Get<DiscoverHome>("/api/discover/home");
    public Task<TrendingResponse> Trending() => Get<TrendingResponse>("/api/discover/trending");
    /// Logo paths by title id ("movie:<tmdbId>"), "" for a title without one.
    public Task<Dictionary<string, string>> TitleLogos(IEnumerable<string> ids) =>
        Get<Dictionary<string, string>>("/api/discover/logos", [("ids", string.Join(",", ids))]);

    /// TMDB's whole catalog of movies or shows ("movie" | "show"), a page at a time.
    public Task<CatalogResult> Catalog(string type, string sort, int? genre, int page, int? company = null) =>
        Get<CatalogResult>("/api/discover/browse", [("type", type), ("sort", sort), ("genre", genre?.ToString() ?? ""), ("page", page.ToString()), ("company", company?.ToString() ?? "")]);
    public Task<Company> Company(int id) => Get<Company>($"/api/companies/{id}");
    public Task<List<Item>> Search(string q) => Get<List<Item>>("/api/search", [("q", q)]);

    public Task<PlayResponse> Play(string id, PlayRequest req) =>
        Post<PlayResponse>($"/api/items/{id}/play", req, TimeSpan.FromSeconds(90));

    public Task<VersionsResponse> Versions(string id) => Get<VersionsResponse>($"/api/items/{id}/versions");

    /// Looks for new versions of a streamed movie or episode (a show means
    /// its next episode). Versions says when it's over.
    public Task<VersionsResponse> FindVersions(string id) => Post<VersionsResponse>($"/api/items/{id}/find-versions");

    /// Has the server find subtitles in a language that fit what's playing.
    /// track is the file's own one to try first; wrong asks for another.
    public Task<AutoSubtitles> StartAutoSubtitles(string id, string sessionId, string language, int? track, bool wrong) =>
        Post<AutoSubtitles>($"/api/items/{id}/subtitles/auto", new { sessionId, language, track, wrong = wrong ? true : (bool?)null });

    public Task<AutoSubtitles> AutoSubtitles(string id, string sessionId, string language) =>
        Get<AutoSubtitles>($"/api/items/{id}/subtitles/auto", [("sid", sessionId), ("lang", language)]);

    /// Searches the subtitle sites for the item.
    public async Task<OnlineSubtitleSearch> SearchOnlineSubtitles(string id) =>
        Json.Parse<OnlineSubtitleSearch>((await Send(HttpMethod.Get, $"/api/items/{id}/subtitles/online", timeout: TimeSpan.FromSeconds(40))).Body);

    /// Downloads a search result to the server; it comes back as a track of the session.
    public Task<SubtitleTrack> FetchOnlineSubtitle(string id, OnlineSubtitle sub, string? sessionId) =>
        Post<SubtitleTrack>($"/api/items/{id}/subtitles/online",
            new { provider = sub.Provider, id = sub.Id, language = sub.Language, name = sub.Name, sessionId }, TimeSpan.FromSeconds(60));

    /// A subtitle as the server has it now, and whether its timing is final.
    public async Task<(string Text, bool Complete)> SubtitleText(string path, CancellationToken ct)
    {
        using var req = new HttpRequestMessage(HttpMethod.Get, Absolute(path));
        req.Headers.Add("X-WrenTV-Client", ClientName);
        req.Headers.Add("X-WrenTV-Device", deviceId.Value);
        if (Auth != null) req.Headers.Authorization = new AuthenticationHeaderValue("Bearer", await Auth.Token());
        using var resp = await Http.SendAsync(req, ct);
        resp.EnsureSuccessStatusCode();
        var final = !resp.Headers.TryGetValues("X-Subtitle-Complete", out var v) || v.FirstOrDefault() != "false";
        return (await resp.Content.ReadAsStringAsync(ct), final);
    }

    /// Null, or why the server owner stopped this stream.
    public async Task<string?> ReportProgress(string id, double position, double duration, bool? paused = null, PlaybackHealth? health = null) =>
        (await Report(id, position, duration, paused, health)).Stopped;

    /// An answer that means a proxy couldn't reach the server, or that it is stopping.
    public static bool AwayStatus(int status) => status is >= 502 and <= 504 or >= 520 and <= 599;

    /// ReportProgress, also telling whether the server answered at all.
    public async Task<ReportOutcome> Report(string id, double position, double duration, bool? paused = null, PlaybackHealth? health = null)
    {
        var h = health ?? new PlaybackHealth();
        try
        {
            await Send(HttpMethod.Post, $"/api/items/{id}/progress", body: new
            {
                position, duration, state = paused switch { true => "paused", false => "playing", null => null },
                sessionId = h.SessionId, firstFrameMs = h.FirstFrameMs, stalls = h.Stalls, stallMs = h.StallMs, error = h.Error,
            });
        }
        catch (WrenTVException e) when (e.Status == 410) { return new(Stopped: e.Message); }
        catch (WrenTVException e) { return new(Away: e.Status == 0 || AwayStatus(e.Status)); }
        catch { }
        return new();
    }

    /// Asks for a session's stream without reading it. The server brings back a
    /// session saved before a restart here, which can take a while.
    public async Task<StreamState> StreamStateOf(string path, CancellationToken ct = default)
    {
        using var req = new HttpRequestMessage(HttpMethod.Get, Absolute(path));
        req.Headers.Add("X-WrenTV-Client", ClientName);
        req.Headers.Add("X-WrenTV-Device", deviceId.Value);
        req.Headers.Range = new RangeHeaderValue(0, 0);
        using var cts = CancellationTokenSource.CreateLinkedTokenSource(ct);
        cts.CancelAfter(TimeSpan.FromSeconds(70));
        try
        {
            using var resp = await Http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, cts.Token);
            return (int)resp.StatusCode switch { 404 or 410 => StreamState.Gone, 503 => StreamState.Away, _ => StreamState.There };
        }
        catch (Exception e) when (e is HttpRequestException or OperationCanceledException) { return StreamState.Away; }
    }

    /// Waits up to 5 minutes for a server that stopped answering, then says
    /// whether the session is still there. Null when it never came back, or the
    /// wait was cancelled.
    public async Task<StreamState?> WaitForStream(string path, CancellationToken ct)
    {
        var until = Environment.TickCount64 + 300_000;
        while (Environment.TickCount64 < until)
        {
            try { await Task.Delay(2000, ct); } catch (OperationCanceledException) { return null; }
            try { await Send(HttpMethod.Get, "/api/server", timeout: TimeSpan.FromSeconds(8)); }
            catch { continue; }
            var state = await StreamStateOf(path, ct);
            if (ct.IsCancellationRequested) return null;
            if (state != StreamState.Away) return state;
        }
        return null;
    }

    public Task SetWatched(string id, bool watched) => Send(HttpMethod.Post, $"/api/items/{id}/watched", body: new { watched });

    /// Takes a movie, or an episode's show, off Continue Watching until it's
    /// watched again. Where it was left is kept.
    public Task HideFromContinue(string id) => Send(HttpMethod.Delete, $"/api/items/{id}/continue");

    public Task<List<Item>> Watchlist() => Get<List<Item>>("/api/watchlist");
    public Task SetWatchlist(string id, bool on) => Send(on ? HttpMethod.Put : HttpMethod.Delete, $"/api/items/{id}/watchlist");

    // Live TV
    public async Task<List<LiveChannel>> LiveChannels() => (await LiveLineup()).Channels;
    /// The channels with the viewer's favorites and recently watched.
    public Task<LiveChannelsResponse> LiveLineup() => Get<LiveChannelsResponse>("/api/livetv/channels");
    /// Every channel's programmes for a few hours, from a Unix time or now.
    public async Task<List<LiveGuideChannel>> LiveGuide(int hours, long? from = null)
    {
        var q = new List<(string, string)> { ("hours", hours.ToString()) };
        if (from is { } f) q.Add(("from", f.ToString()));
        return (await Get<LiveGuideResponse>("/api/livetv/guide", q)).Channels;
    }
    public Task<LiveSearchResult> LiveSearch(string q) => Get<LiveSearchResult>("/api/livetv/search", [("q", q), ("limit", "40")]);
    public Task SetLiveFavorite(string id, bool on) => Send(on ? HttpMethod.Put : HttpMethod.Delete, $"/api/livetv/favorites/{Uri.EscapeDataString(id)}");
    /// Follows a show, by title, so its airings gather under Your shows; or stops.
    public Task SetLiveShow(string title, bool on) => Send(HttpMethod.Post, "/api/livetv/shows", body: new { title, on });
    public async Task<List<LiveShelf>> LiveOverview() =>
        (await Get<LiveOverviewResponse>("/api/livetv/overview")).Shelves.Where(s => s.Tiles.Count > 0).ToList();
    public Task<LivePlayResponse> PlayChannel(string id) => Post<LivePlayResponse>($"/api/livetv/channels/{id}/play", new { hls = false });
    /// The guide's muted picture: HLS for Windows' own player, not counted as watching.
    public Task<LivePlayResponse> PreviewChannel(string id) => Post<LivePlayResponse>($"/api/livetv/channels/{id}/play", new { hls = true, preview = true });

    public Uri? LiveLogoUrl(string? logo)
    {
        if (string.IsNullOrEmpty(logo)) return null;
        if (logo.StartsWith("http://") || logo.StartsWith("https://")) return Uri.TryCreate(logo, UriKind.Absolute, out var u) ? u : null;
        return Absolute(logo);
    }

    public async Task StopSession(string sid)
    {
        try { await Send(HttpMethod.Delete, $"/api/sessions/{sid}"); } catch { }
    }

    // Streaming
    public Task<DiscoverSearch> DiscoverSearch(string q) => Get<DiscoverSearch>("/api/discover/search", [("q", q)]);
    /// Adds a TMDB title to the server's streaming catalog. A slow TMDB answer
    /// can fail the first try, so it goes again once, except when the server said no.
    public async Task<Item> AddStreamTitle(int tmdbId, string mediaType)
    {
        try { return await Post<Item>("/api/streaming/titles", new { tmdbId, mediaType }); }
        catch (WrenTVException e) when (e.Status is < 400 or > 499)
        {
            return await Post<Item>("/api/streaming/titles", new { tmdbId, mediaType });
        }
    }

    /// Readies titles' detail pages on the server, for a card the viewer has settled on.
    public Task WarmTitles(IEnumerable<string> ids) =>
        Send(HttpMethod.Post, "/api/discover/warm", [("ids", string.Join(",", ids))]);

    // Layouts. Servers from before layouts answer 404.
    public Task<LayoutResponse> Layout(string scope, int offset = 0, int? limit = null)
    {
        var q = new List<(string, string)>();
        if (offset > 0) q.Add(("offset", offset.ToString()));
        if (limit != null) q.Add(("limit", limit.Value.ToString()));
        return Get<LayoutResponse>($"/api/layouts/{scope}", q);
    }
    public Task<HubResponse> Hub(string id) => Get<HubResponse>($"/api/hubs/{Uri.EscapeDataString(id)}");

    /// everyone edits the server's default (admins); otherwise the user's own layout.
    public Task<LayoutConfig> LayoutConfig(string scope, bool everyone) =>
        Get<LayoutConfig>($"/api/layouts/{scope}/config", [("target", everyone ? "default" : "me")]);

    public Task SetLayout(string scope, bool everyone, IEnumerable<LayoutEntry> entries) =>
        Send(HttpMethod.Put, $"/api/layouts/{scope}", [("target", everyone ? "default" : "me")],
            new { entries = entries.Select(e => new { type = e.Type, @ref = e.Ref, hidden = e.Hidden }).ToList() });

    public Task ResetLayout(string scope, bool everyone) =>
        Send(HttpMethod.Delete, $"/api/layouts/{scope}", [("target", everyone ? "default" : "me")]);

    // Admin
    /// Saves a streamed title on the server; answers how many files that is.
    public async Task<int> ServerDownload(string id) =>
        (await Post<Dictionary<string, int>>($"/api/items/{id}/server-download")).GetValueOrDefault("queued");
    public Task<List<ServerDownload>> ServerDownloads() => Get<List<ServerDownload>>("/api/admin/downloads");
    public Task CancelServerDownload(string id) => Send(HttpMethod.Delete, $"/api/admin/downloads/{id}");
    public Task RetryServerDownload(string id) => Send(HttpMethod.Post, $"/api/admin/downloads/{id}/retry");
    public Task<List<ServerUser>> Users() => Get<List<ServerUser>>("/api/users");
    public Task SetUserLimits(string id, UserLimitsPatch l) => Send(HttpMethod.Patch, $"/api/users/{id}", body: new { limits = l });
    public Task ScanLibrary(string id) => Send(HttpMethod.Post, $"/api/libraries/{id}/scan");

    /// Server-sent events: library changes and scans.
    public async IAsyncEnumerable<ServerEvent> Events([EnumeratorCancellation] CancellationToken ct)
    {
        using var req = new HttpRequestMessage(HttpMethod.Get, Url("/api/events"));
        if (Auth != null) req.Headers.Authorization = new AuthenticationHeaderValue("Bearer", await Auth.Token());
        using var resp = await Http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
        resp.EnsureSuccessStatusCode();
        using var reader = new StreamReader(await resp.Content.ReadAsStreamAsync(ct));
        while (!ct.IsCancellationRequested)
        {
            var line = await reader.ReadLineAsync(ct);
            if (line == null) yield break;
            if (!line.StartsWith("data:")) continue;
            ServerEvent? ev = null;
            try { ev = Json.Parse<ServerEvent>(line[5..].Trim()); } catch { }
            if (ev != null) yield return ev;
        }
    }
}
