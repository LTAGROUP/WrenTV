using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using WrenTV.Core;

namespace WrenTV.UI;

/// Movies and episodes saved on this PC. Plays without a connection.
sealed class DownloadsPage : Page
{
    static DownloadManager Downloads => State.Downloads;
    /// The rows on show, each drawn again as its download moves on.
    readonly Dictionary<string, Action> rows = [];
    string shape = "";

    public DownloadsPage()
    {
        Loaded += (_, _) => Downloads.Changed += Moved;
        Unloaded += (_, _) => Downloads.Changed -= Moved;
    }

    /// Shows a saved copy where it is.
    public static void Reveal(OfflineItem x)
    {
        if (Downloads.LocalFile(x) is not { } f) return;
        try { System.Diagnostics.Process.Start("explorer.exe", $"/select,\"{f}\""); } catch (Exception e) { Log.Write("reveal: " + e.Message); }
    }

    static string Shape() => string.Join("|", Downloads.Items.Select(x => x.Id + (x.Status == DownloadStatus.Done)));

    void Moved()
    {
        if (Shape() != shape) Reload(quiet: true);
        else foreach (var r in rows.Values) r();
    }

    protected override Task<UIElement> Build()
    {
        rows.Clear();
        shape = Shape();
        var items = Downloads.Items;
        var used = Downloads.UsedBytes;
        var col = new StackPanel { Spacing = 28, Padding = new Thickness(0, Top, 0, 48) };
        col.Children.Add(Header("Downloads", used > 0 ? Format.Size(used) + " on this PC" : null, Kit.Chip("Show in File Explorer", false, () =>
        {
            Directory.CreateDirectory(DownloadManager.Folder);
            _ = Windows.System.Launcher.LaunchFolderPathAsync(DownloadManager.Folder);
        }, Glyph.Folder)));
        if (items.Count == 0) col.Children.Add(Empty(Glyph.Download, "No downloads", "Use Download on a movie, episode or season to watch it without a connection."));
        void Section(string title, string count, IEnumerable<OfflineItem> list)
        {
            col.Children.Add(Narrow(900, Kit.Section(title, count, null, [.. list.Select(Row)])));
        }
        var movies = items.Where(x => !x.IsEpisode).OrderBy(x => x.Title).ToList();
        if (movies.Count > 0) Section("Movies", Core.Say.Count(movies.Count, "movie"), movies);
        foreach (var show in items.Where(x => x.IsEpisode).GroupBy(x => x.ShowTitle ?? "").OrderBy(g => g.Key))
            Section(show.Key, Core.Say.Count(show.Count(), "episode"), show.OrderBy(x => x.SeasonNumber).ThenBy(x => x.EpisodeNumber));
        return Task.FromResult<UIElement>(Scroller(col));
    }

    UIElement Row(OfflineItem x)
    {
        var art = Ui.Frame(Downloads.PosterFile(x) is { } p ? Ui.Image(p, 320) : Ui.Icon(x.IsEpisode ? Glyph.Tv : Glyph.Movie, 18, Theme.SecondaryText), 150, 84, 9);
        var status = new Grid();
        var words = Ui.Column(3, Ui.Text(x.IsEpisode ? $"S{x.SeasonNumber} · E{x.EpisodeNumber} · {x.Title}" : x.Title, 14.5, FontWeights.SemiBold), status);
        words.VerticalAlignment = VerticalAlignment.Center;
        var buttons = Ui.Row(8);
        void Play() => Do.Play(new PlayTarget(x.Id, x.DisplayTitle, x.Subtitle));
        async void Remove()
        {
            if (await Overlay.Confirm($"Remove {x.DisplayTitle}?", "The copy on this PC is deleted. It stays on the server.", "Remove Download")) Downloads.Remove(x.Id);
        }
        void Show()
        {
            status.Children.Clear();
            buttons.Children.Clear();
            void Said(string t, bool bad = false) => status.Children.Add(Ui.Text(t, 12.5, color: bad ? new SolidColorBrush(Theme.Bad) : Theme.SecondaryText, maxLines: 2));
            switch (x.Status)
            {
                case DownloadStatus.Done:
                    var place = Downloads.PlaceIn(x);
                    Said(string.Join(" · ", new[] { x.Label, Format.Size(x.Size), place > 30 && x.Duration > 0 ? $"{(int)(place / x.Duration * 100)}% watched" : null }.Where(t => !string.IsNullOrEmpty(t))));
                    buttons.Children.Add(Kit.Button(Kit.Label(Glyph.Play, "Play"), Play, Look.PrimarySoft));
                    break;
                case DownloadStatus.Waiting: Said(State.Api == null ? "Waiting for the server" : "Queued"); break;
                case DownloadStatus.Preparing: Said(x.Message ?? "Preparing…"); break;
                case DownloadStatus.Downloading:
                    var bar = Ui.Progress(x.Fraction);
                    bar.MaxWidth = 360;
                    bar.HorizontalAlignment = HorizontalAlignment.Stretch;
                    status.Children.Add(Ui.Column(4, bar, Ui.Secondary(x.Size > 0 ? $"{Format.Size(x.Received)} of {Format.Size(x.Size)} · {(int)(x.Fraction * 100)}%" : "Starting…", 12.5)));
                    break;
                case DownloadStatus.Paused: Said(x.Message ?? (x.Size > 0 ? $"Paused at {(int)(x.Fraction * 100)}%" : "Paused")); break;
                case DownloadStatus.Failed: Said(x.Message ?? "Download failed", true); break;
            }
            if (x.Active || x.Status == DownloadStatus.Waiting) buttons.Children.Add(Kit.Round(Glyph.Pause, "Pause", () => Downloads.Pause(x.Id), 36));
            if (x.Status is DownloadStatus.Paused or DownloadStatus.Failed) buttons.Children.Add(Kit.Round(x.Status == DownloadStatus.Failed ? Glyph.Refresh : Glyph.Download, x.Status == DownloadStatus.Failed ? "Try again" : "Resume", () => Downloads.Resume(x.Id), 36));
            buttons.Children.Add(Kit.Round(Glyph.Delete, "Remove download", Remove, 36));
        }
        Show();
        var last = (x.Status, x.Message, x.Received);
        rows[x.Id] = () =>
        {
            var now = (x.Status, x.Message, x.Received);
            if (now == last) return;
            last = now;
            Show();
        };
        buttons.VerticalAlignment = VerticalAlignment.Center;
        var g = Kit.Columns(16, (art, false), (words, true), (buttons, false));
        g.Background = Kit.Clear;
        g.DoubleTapped += (_, _) => { if (x.Status == DownloadStatus.Done) Play(); };
        Menu.OnRightClick(g, () =>
        {
            var list = new List<UIElement> { Menu.Title(x.Title, x.IsEpisode ? x.DisplayTitle : null) };
            if (x.Status == DownloadStatus.Done)
            {
                list.Add(Menu.Row("Play", Play, glyph: Glyph.Play));
                list.Add(Menu.Row("Start over", () => Do.Play(new PlayTarget(x.Id, x.DisplayTitle, x.Subtitle, true)), glyph: Glyph.Undo));
                list.Add(Menu.Row("Show in File Explorer", () => Reveal(x), glyph: Glyph.Folder));
                list.Add(Menu.Divider());
            }
            list.Add(Menu.Row("Remove download", Remove, glyph: Glyph.Delete, red: true));
            return list;
        });
        return g;
    }
}
