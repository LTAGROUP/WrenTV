using System.Diagnostics;
using System.Reflection;
using System.Security.Cryptography;
using System.Text.Json;

namespace WrenTV.Core;

/// A newer version, and its installer as GitHub describes it.
public sealed record Update(string Version, Uri Download, long Size, string Sha256);

/// Keeps the app current from the project's GitHub releases, as the Mac app
/// does: looks at every start, offers what's new, then downloads it, checks it
/// and lets the installer replace the app and open it again.
static class Updates
{
    public const string ReleasesPage = "https://github.com/LTAGROUP/WrenTV/releases/latest";
    const string Latest = "https://api.github.com/repos/LTAGROUP/WrenTV/releases/latest";
    const string Downloads = "https://github.com/LTAGROUP/WrenTV/releases/download/";
    const string Asset = "WrenTV-Windows-Setup.exe";
    const string SkippedKey = "skippedUpdate";
    static readonly string Folder = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "Wren TV", "Updates");

    public static Version Current => Assembly.GetExecutingAssembly().GetName().Version ?? new Version(0, 0);
    public static string CurrentLabel => $"{Current.Major}.{Current.Minor}.{Math.Max(Current.Build, 0)}";

    /// The newer version, once found.
    public static Update? Available { get; private set; }
    public static event Action? Found;

    /// A version someone chose not to be asked about again.
    public static string? Skipped
    {
        get => Store.GetString(SkippedKey);
        set => Store.Set(SkippedKey, value);
    }

    /// Asks GitHub for the latest release. False when it couldn't be asked.
    public static async Task<bool> Check()
    {
        try
        {
            using var req = new HttpRequestMessage(HttpMethod.Get, Latest);
            req.Headers.UserAgent.ParseAdd("WrenTV-Windows/" + CurrentLabel);
            using var cts = new CancellationTokenSource(TimeSpan.FromSeconds(15));
            using var resp = await WrenTVApi.Http.SendAsync(req, cts.Token);
            if (!resp.IsSuccessStatusCode) return false;
            using var doc = JsonDocument.Parse(await resp.Content.ReadAsStringAsync(cts.Token));
            Available = Newer(doc.RootElement);
            if (Available != null) Found?.Invoke();
            else CleanUp();
            return true;
        }
        catch (Exception e)
        {
            Log.Write("update check: " + e.Message);
            return false;
        }
    }

    /// The release's installer, when it's newer than this app and GitHub
    /// says what the file should be. A release still being put together has none yet.
    static Update? Newer(JsonElement release)
    {
        var tag = release.GetProperty("tag_name").GetString()?.TrimStart('v');
        if (tag == null || !Version.TryParse(tag, out var latest) || latest <= Version.Parse(CurrentLabel)) return null;
        foreach (var a in release.GetProperty("assets").EnumerateArray())
        {
            if (a.GetProperty("name").GetString() != Asset) continue;
            var url = a.GetProperty("browser_download_url").GetString();
            var digest = a.TryGetProperty("digest", out var d) ? d.GetString() : null;
            if (url?.StartsWith(Downloads, StringComparison.Ordinal) != true || digest?.StartsWith("sha256:", StringComparison.Ordinal) != true) return null;
            return new Update(tag, new Uri(url), a.GetProperty("size").GetInt64(), digest["sha256:".Length..]);
        }
        return null;
    }

    /// Downloads the installer and checks it's exactly the released file.
    public static async Task<string> Fetch(Update u, IProgress<double> progress, CancellationToken ct)
    {
        var file = Path.Combine(Folder, $"WrenTV-{u.Version}-Setup.exe");
        if (File.Exists(file) && await Task.Run(() => Whole(file, u), ct)) return file;
        CleanUp();
        Directory.CreateDirectory(Folder);
        var part = file + ".part";
        // Away from the window's thread: every piece waiting its turn there made
        // this take many times as long.
        await Task.Run(async () =>
        {
            using var resp = await WrenTVApi.Http.GetAsync(u.Download, HttpCompletionOption.ResponseHeadersRead, ct);
            resp.EnsureSuccessStatusCode();
            await using var from = await resp.Content.ReadAsStreamAsync(ct);
            await using var to = File.Create(part);
            var buffer = new byte[128 * 1024];
            long got = 0, told = 0;
            int n;
            while ((n = await from.ReadAsync(buffer, ct)) > 0)
            {
                await to.WriteAsync(buffer.AsMemory(0, n), ct);
                got += n;
                if (got > u.Size) throw new IOException("The download is larger than it should be.");
                if (got - told < u.Size / 200 && got < u.Size) continue;
                told = got;
                progress.Report((double)got / u.Size);
            }
        }, ct);
        if (!await Task.Run(() => Whole(part, u), ct))
        {
            CleanUp();
            throw new IOException("The download is damaged.");
        }
        File.Move(part, file, true);
        return file;
    }

    static bool Whole(string file, Update u)
    {
        using var s = File.OpenRead(file);
        return s.Length == u.Size && Convert.ToHexString(SHA256.HashData(s)).Equals(u.Sha256, StringComparison.OrdinalIgnoreCase);
    }

    /// Starts the installer, which shows only its progress and opens the new
    /// version when it's done. The app has to close straight after.
    public static void Install(string file)
    {
        using var _ = Process.Start(new ProcessStartInfo(file, "/SP- /SILENT /SUPPRESSMSGBOXES /NORESTART /CLOSEAPPLICATIONS /REOPEN=1") { UseShellExecute = true });
    }

    static void CleanUp()
    {
        try { if (Directory.Exists(Folder)) Directory.Delete(Folder, true); } catch { }
    }
}
