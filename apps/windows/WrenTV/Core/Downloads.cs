using System.Net;
using System.Net.Http.Headers;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace WrenTV.Core;

public enum DownloadStatus { Waiting, Preparing, Downloading, Paused, Done, Failed }

/// A movie or episode saved on this PC for watching without a connection.
public sealed class OfflineItem
{
    /// The server's item id.
    public string Id { get; set; } = "";
    public string Server { get; set; } = "";
    public string Kind { get; set; } = "";
    public string Title { get; set; } = "";
    public string? ShowId { get; set; }
    public string? ShowTitle { get; set; }
    public int SeasonNumber { get; set; }
    public int EpisodeNumber { get; set; }
    public int? Year { get; set; }
    public string? Overview { get; set; }
    public int? RuntimeMin { get; set; }
    public string? PosterPath { get; set; }
    public string? FileId { get; set; }
    public string? Label { get; set; }
    public string? FileName { get; set; }
    public long Size { get; set; }
    public long Received { get; set; }
    [JsonConverter(typeof(JsonStringEnumConverter))] public DownloadStatus Status { get; set; }
    public string? Message { get; set; }
    /// The video's name in the downloads folder once complete.
    public string? File { get; set; }
    /// The poster's name in the downloads folder.
    public string? Poster { get; set; }
    public double Position { get; set; }
    public double Duration { get; set; }
    /// The profiles that downloaded it, and where each is in it. Null for one
    /// downloaded where there are no profiles.
    public List<string>? Owners { get; set; }
    public Dictionary<string, double>? Places { get; set; }

    [JsonIgnore] public bool IsEpisode => Kind == "episode";
    [JsonIgnore] public string DisplayTitle => IsEpisode ? ShowTitle ?? Title : Title;
    [JsonIgnore] public string? Subtitle => IsEpisode ? $"S{SeasonNumber} · E{EpisodeNumber} · {Title}" : Year?.ToString();
    [JsonIgnore] public double Fraction => Size > 0 ? Math.Min(1, (double)Received / Size) : 0;
    [JsonIgnore] public bool Active => Status is DownloadStatus.Preparing or DownloadStatus.Downloading;
}

/// A short-lived link to an item's file.
public sealed class DeviceDownload
{
    public string Status { get; set; } = "";
    public string? Message { get; set; }
    public string? Url { get; set; }
    public string? FileName { get; set; }
    public string? FileId { get; set; }
    public long? Size { get; set; }
    public string? Label { get; set; }
}

/// Whose downloads are on show.
public sealed record DownloadViewer(string Id, string Main, HashSet<string> Others)
{
    public const string Key = "downloadsViewer";
    /// Has no downloads.
    public static DownloadViewer Nobody => new("", "-", []);

    public bool IsMain => Id == Main;

    /// The file is kept once, however many people downloaded it. The main
    /// profile also gets what nobody here downloaded: a deleted one's.
    public bool Has(List<string>? owners) => (owners ?? []).Contains(Id) || (IsMain && !Others.Overlaps(owners ?? []));

    public bool Same(DownloadViewer? o) => o != null && o.Id == Id && o.Main == Main && o.Others.SetEquals(Others);
}

/// Saves the original file of a movie or episode on this PC through a
/// short-lived link from the server, resuming interrupted transfers, and keeps
/// an index so downloads play without a connection. Used on the UI thread.
public sealed class DownloadManager
{
    readonly List<OfflineItem> all = [];
    readonly Dictionary<string, CancellationTokenSource> running = [];
    WrenTVApi? api;
    int most = 2;
    long lastSave, lastTold;

    public DownloadViewer? Viewer { get; private set; } = Store.Get<DownloadViewer>(DownloadViewer.Key);
    /// The list, or a download on it, changed.
    public event Action? Changed;

    public static readonly string Folder = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "Wren TV", "Downloads");
    static string Index => Path.Combine(Folder, "downloads.json");
    static string Part(string id) => Path.Combine(Folder, id + ".part");

    public DownloadManager()
    {
        try
        {
            if (!System.IO.File.Exists(Index)) return;
            all = JsonSerializer.Deserialize<List<OfflineItem>>(System.IO.File.ReadAllText(Index)) ?? [];
            // Transfers don't survive a quit; they go on once signed in.
            foreach (var x in all.Where(x => x.Active)) { x.Status = DownloadStatus.Waiting; x.Message = null; }
        }
        catch (Exception e) { Log.Write("downloads: " + e.Message); }
    }

    /// The viewer's downloads.
    public List<OfflineItem> Items => all.Where(x => Viewer?.Has(x.Owners) != false).ToList();
    public OfflineItem? Item(string id) => all.FirstOrDefault(x => x.Id == id && Viewer?.Has(x.Owners) != false);
    public long UsedBytes => Items.Where(x => x.Status == DownloadStatus.Done).Sum(x => x.Size);

    /// Where the viewer left it.
    public double PlaceIn(OfflineItem x) => Viewer is { } v && x.Owners != null ? x.Places?.GetValueOrDefault(v.Id) ?? 0 : x.Position;

    // Connection

    public void Connect(WrenTVApi api, UserLimitsInfo? limits)
    {
        this.api = api;
        most = (limits?.MaxDownloads ?? 2) is > 0 and var m ? Math.Min(m, 4) : 3;
        Pump();
    }

    public void Show(string id, string main, IEnumerable<string> others)
    {
        var v = new DownloadViewer(id, main, others.Where(o => o != id).ToHashSet());
        if (v.Same(Viewer)) return;
        Viewer = v;
        Store.Set(DownloadViewer.Key, v);
        Changed?.Invoke();
    }

    /// Nobody is signed in, so everything that plays offline is listed. Not
    /// where someone has a PIN or a kids' profile, which signing out would
    /// otherwise be a way around: those wait for someone to sign in.
    public void SignedOut(bool hide)
    {
        Disconnect();
        Viewer = hide ? DownloadViewer.Nobody : null;
        Store.Set(DownloadViewer.Key, Viewer);
        Changed?.Invoke();
    }

    public void Disconnect() => api = null;

    // Changes

    public string? LocalFile(OfflineItem x)
    {
        if (x.Status != DownloadStatus.Done || x.File == null) return null;
        var p = Path.Combine(Folder, x.File);
        return System.IO.File.Exists(p) ? p : null;
    }

    public Uri? PosterFile(OfflineItem x) => x.Poster is { } p && System.IO.File.Exists(Path.Combine(Folder, p)) ? new Uri(Path.Combine(Folder, p)) : null;

    /// Queues a movie or episode. show names the show for episodes.
    public void Add(Item it, Item? show, string? fileId, string server)
    {
        if (!it.IsPlayable) return;
        if (all.FirstOrDefault(x => x.Id == it.Id) is { } had)
        {
            if (Viewer is { } v && !v.Has(had.Owners)) Claim(had, v);
            if (had.Status is DownloadStatus.Failed or DownloadStatus.Paused) Resume(it.Id);
            Save();
            Changed?.Invoke();
            return;
        }
        var ep = it.Kind == "episode";
        all.Add(new OfflineItem
        {
            Id = it.Id, Server = server, Kind = it.Kind, Title = it.Title, ShowId = it.ShowId ?? show?.Id, ShowTitle = show?.Title ?? it.ShowTitle,
            SeasonNumber = it.SeasonNumber, EpisodeNumber = it.EpisodeNumber, Year = it.Year ?? show?.Year, Overview = it.Overview, RuntimeMin = it.RuntimeMin,
            PosterPath = ep ? it.StillPath ?? show?.PosterPath : it.BackdropPath ?? it.PosterPath, FileId = fileId,
            Owners = Viewer is { } w ? [w.Id] : null,
        });
        Save();
        Changed?.Invoke();
        Pump();
    }

    static void Claim(OfflineItem x, DownloadViewer v)
    {
        x.Places ??= x.Owners == null ? new() { [v.Main] = x.Position } : [];
        x.Owners = [.. (x.Owners ?? [v.Main]).Where(o => o != v.Id), v.Id];
    }

    public void Pause(string id) => Put(id, DownloadStatus.Paused);

    public void Resume(string id)
    {
        if (all.FirstOrDefault(x => x.Id == id) is not { } x || x.Active) return;
        x.Status = DownloadStatus.Waiting;
        x.Message = null;
        Changed?.Invoke();
        Pump();
    }

    void Put(string id, DownloadStatus s, string? message = null)
    {
        if (running.Remove(id, out var c)) c.Cancel();
        if (all.FirstOrDefault(x => x.Id == id) is not { } x) return;
        x.Status = s;
        x.Message = message;
        Save();
        Changed?.Invoke();
        Pump();
    }

    public async void Remove(string id)
    {
        if (all.FirstOrDefault(x => x.Id == id) is not { } x) return;
        // Someone else's too: it only leaves this list.
        if (Viewer is { } v && v.Others.Overlaps(x.Owners ?? []))
        {
            x.Owners?.Remove(v.Id);
            x.Places?.Remove(v.Id);
            Save();
            Changed?.Invoke();
            return;
        }
        var going = running.Remove(id, out var c);
        c?.Cancel();
        all.Remove(x);
        Save();
        Changed?.Invoke();
        Pump();
        // Windows won't delete a file that's still being written.
        if (going) await Task.Delay(1000);
        foreach (var f in new[] { x.File, x.Poster }.OfType<string>().Select(f => Path.Combine(Folder, f)).Append(Part(id)))
            try { System.IO.File.Delete(f); } catch (Exception e) { Log.Write("download remove: " + e.Message); }
    }

    /// who was watching, as the player may finish after someone else came in.
    public void SavePlace(string id, double position, double duration, DownloadViewer? who)
    {
        if (all.FirstOrDefault(x => x.Id == id) is not { } x) return;
        if (who != null)
        {
            if (x.Owners == null && who.IsMain) Claim(x, who);
            (x.Places ??= [])[who.Id] = position;
        }
        else x.Position = position;
        if (duration > 0) x.Duration = duration;
        Save();
    }

    // Transfers

    void Pump()
    {
        if (api is not { } a) return;
        foreach (var x in all.Where(x => x.Status == DownloadStatus.Waiting).ToList())
        {
            if (running.Count >= most) return;
            var cts = running[x.Id] = new CancellationTokenSource();
            x.Status = DownloadStatus.Preparing;
            Changed?.Invoke();
            App.OnUi(() => Fetch(x, a, cts.Token));
        }
    }

    async Task Fetch(OfflineItem x, WrenTVApi api, CancellationToken ct)
    {
        try
        {
            Directory.CreateDirectory(Folder);
            DeviceDownload link;
            for (var tries = 0; ; tries++)
            {
                link = await api.Post<DeviceDownload>($"/api/items/{x.Id}/download", new { fileId = x.FileId ?? "" });
                if (ct.IsCancellationRequested) return;
                if (link.Status != "pending") break;
                if (tries > 40) throw new WrenTVException("No stream found yet. Try again later.");
                x.Message = link.Message ?? "Finding a stream…";
                Changed?.Invoke();
                await Task.Delay(3000, ct);
            }
            if (link.Url is not { } path) throw new WrenTVException(link.Message ?? "The server didn’t give a file to download.");
            // Another version than the part already here.
            if (link.FileId is { } f && x.FileId is { Length: > 0 } was && was != f) try { System.IO.File.Delete(Part(x.Id)); } catch { }
            x.FileName = link.FileName;
            x.FileId = link.FileId ?? x.FileId;
            x.Label = link.Label;
            if (link.Size is > 0 and var s) x.Size = s;
            x.Status = DownloadStatus.Downloading;
            x.Message = null;
            Save();
            Changed?.Invoke();
            _ = FetchPoster(x, api);

            await Task.Run(() => Copy(x, api.Absolute(path), ct), ct);
            if (ct.IsCancellationRequested) return;

            var ext = Path.GetExtension(x.FileName ?? "");
            // Only a plain ending: the name comes from the server.
            if (ext.Length is < 2 or > 6 || !ext[1..].All(char.IsAsciiLetterOrDigit)) ext = ".mkv";
            var name = x.Id + ext;
            System.IO.File.Move(Part(x.Id), Path.Combine(Folder, name), true);
            x.File = name;
            x.Size = x.Received = new FileInfo(Path.Combine(Folder, name)).Length;
            running.Remove(x.Id);
            Put(x.Id, DownloadStatus.Done);
        }
        catch (OperationCanceledException) when (ct.IsCancellationRequested) { }
        catch (WrenTVException e) when (e.Status == 429)
        {
            if (ct.IsCancellationRequested) return;
            // Over this user's download limit; wait for another to finish.
            Put(x.Id, DownloadStatus.Paused, e.Message);
            await Task.Delay(30_000);
            if (x.Status == DownloadStatus.Paused && x.Message == e.Message) Resume(x.Id);
        }
        catch (Exception e)
        {
            if (!ct.IsCancellationRequested) Put(x.Id, DownloadStatus.Failed, e.Message);
        }
    }

    /// Adds to what's already here, if the server can go on from there.
    async Task Copy(OfflineItem x, Uri url, CancellationToken ct)
    {
        await using var file = new FileStream(Part(x.Id), FileMode.OpenOrCreate, FileAccess.Write, FileShare.Read, 1 << 20);
        for (var tries = 0; ; tries++)
        {
            var had = file.Length;
            try
            {
                using var req = new HttpRequestMessage(HttpMethod.Get, url);
                req.Headers.Add("X-WrenTV-Client", WrenTVApi.ClientName);
                if (had > 0) req.Headers.Range = new RangeHeaderValue(had, null);
                using var resp = await WrenTVApi.Http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
                if (resp.StatusCode == HttpStatusCode.RequestedRangeNotSatisfiable && had > 0)
                {
                    if (resp.Content.Headers.ContentRange?.Length == had) return;
                    file.SetLength(0);
                    continue;
                }
                if (!resp.IsSuccessStatusCode)
                {
                    var text = await resp.Content.ReadAsStringAsync(ct);
                    string? why = null;
                    try { why = JsonDocument.Parse(text).RootElement.GetProperty("error").GetString(); } catch { }
                    throw new WrenTVException(why ?? resp.ReasonPhrase ?? "The download failed.", (int)resp.StatusCode);
                }
                if (resp.StatusCode != HttpStatusCode.PartialContent || resp.Content.Headers.ContentRange?.From != had) { had = 0; file.SetLength(0); }
                file.Position = had;
                var total = resp.Content.Headers.ContentRange?.Length ?? (resp.Content.Headers.ContentLength is { } n ? n + had : 0);
                await using var from = await resp.Content.ReadAsStreamAsync(ct);
                var buf = new byte[1 << 18];
                var at = had;
                while (true)
                {
                    using var slow = CancellationTokenSource.CreateLinkedTokenSource(ct);
                    slow.CancelAfter(TimeSpan.FromSeconds(60));
                    var read = await from.ReadAsync(buf, slow.Token);
                    if (read == 0) break;
                    await file.WriteAsync(buf.AsMemory(0, read), ct);
                    at += read;
                    tries = 0;
                    var now = Environment.TickCount64;
                    if (now - Interlocked.Read(ref lastTold) < 400) continue;
                    Interlocked.Exchange(ref lastTold, now);
                    var got = at;
                    App.OnUi(() =>
                    {
                        x.Received = got;
                        if (total > 0) x.Size = total;
                        if (Environment.TickCount64 - lastSave > 5000) Save();
                        Changed?.Invoke();
                    });
                }
                await file.FlushAsync(ct);
                if (total > 0 && at < total) throw new IOException("The download stopped partway.");
                return;
            }
            catch (Exception e) when (!ct.IsCancellationRequested && tries < 5 && e is HttpRequestException or IOException or OperationCanceledException)
            {
                // A dropped connection goes on from where it was.
                if (e is IOException && Full(e)) throw new WrenTVException("There isn’t enough free space on this PC.");
                await file.FlushAsync(ct);
                await Task.Delay(2000 * (tries + 1), ct);
            }
        }
    }

    static bool Full(Exception e) => (e.HResult & 0xFFFF) is 0x27 or 0x70;

    async Task FetchPoster(OfflineItem x, WrenTVApi api)
    {
        if (x.Poster != null || api.ImageUrl(x.PosterPath, x.IsEpisode ? "w300" : "w780") is not { } url) return;
        try
        {
            var data = await WrenTVApi.Http.GetByteArrayAsync(url);
            var name = x.Id + ".jpg";
            await System.IO.File.WriteAllBytesAsync(Path.Combine(Folder, name), data);
            x.Poster = name;
            Save();
            Changed?.Invoke();
        }
        catch { }
    }

    void Save()
    {
        lastSave = Environment.TickCount64;
        try
        {
            Directory.CreateDirectory(Folder);
            System.IO.File.WriteAllText(Index + ".new", JsonSerializer.Serialize(all));
            System.IO.File.Move(Index + ".new", Index, true);
        }
        catch (Exception e) { Log.Write("downloads: " + e.Message); }
    }
}
