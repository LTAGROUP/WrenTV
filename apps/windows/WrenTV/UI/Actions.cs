using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using WrenTV.Core;

namespace WrenTV.UI;

/// What the pages, menus and heroes can all do to a title.
static class Do
{
    static AppState State => App.State;
    static MainWindow? Main => App.Shell;

    /// Runs something that may fail, and says why when it does.
    public static async void Try(Func<Task> f)
    {
        try { await f(); }
        catch (Exception e)
        {
            Log.Write("action: " + e.Message);
            State.Say(e.Message);
        }
    }

    public static void Open(Item i) => Main?.Push(new DetailPage(i.Id));
    public static void Open(string id) => Main?.Push(new DetailPage(id));

    /// A title's page: its item when the server has it, else added to the
    /// streaming library first; TMDB's page when streaming is off.
    public static void Open(TitleView t)
    {
        if (t.Item is { } i) { Open(i); return; }
        if (State.Api is not { } api) return;
        if (!State.CanStream)
        {
            Ui.Open(new Uri($"https://www.themoviedb.org/{(t.MediaType == "show" ? "tv" : "movie")}/{t.TmdbId}"));
            return;
        }
        Try(async () => Open(await api.AddStreamTitle(t.TmdbId, t.MediaType)));
    }

    public static void Play(Item i, bool fromStart = false, string? fileId = null, string? show = null)
    {
        var t = Format.Target(i, fromStart, fileId);
        if (show != null && i.ShowTitle == null && i.Kind == "episode") t = t with { Title = show };
        Play(t);
    }

    public static void Play(PlayTarget t)
    {
        // The copy on this PC needs no server.
        if (t.LocalFile == null && State.Downloads.Item(t.ItemId) is { } saved && t.FileId == null && State.Downloads.LocalFile(saved) is { } file)
            t = t with { LocalFile = file, LocalPosition = State.Downloads.PlaceIn(saved) };
        Main?.Play(t);
    }

    /// Plays a title whatever it is: a movie, a show's next episode, or one
    /// the server only has the listing of, which is added first.
    public static void Play(TitleView t)
    {
        if (t.Item is { } i) { PlayAny(i); return; }
        if (!State.CanStream || State.Api is not { } api) return;
        Try(async () => PlayAny(await api.AddStreamTitle(t.TmdbId, t.MediaType)));
    }

    public static void PlayAny(Item i)
    {
        if (i.IsPlayable) { Play(i); return; }
        if (State.Api is not { } api) return;
        Try(async () =>
        {
            if ((await api.Item(i.Id)).NextEpisode is { } next) Play(next, show: i.Title);
            else State.Say("There’s no episode to play yet");
        });
    }

    public static void Download(Item i, Item? show = null, string? fileId = null)
    {
        State.Downloads.Add(i, show, fileId, State.Server?.Name ?? "");
        State.Say($"Downloading {(i.Kind == "episode" ? i.EpisodeLabel : i.Title)}");
    }

    /// Asks the server to look for more versions. The title's page shows them
    /// as they come.
    public static void FindVersions(Item i) => Try(async () =>
    {
        if (State.Api is not { } api) return;
        await api.FindVersions(i.Id);
        State.Say($"Looking for new versions of {i.ShowTitle ?? i.Title}…");
        State.Bump();
    });

    public static void StopContinuing(Item i) => Try(async () =>
    {
        if (State.Api is not { } api) return;
        try { await api.HideFromContinue(i.Id); }
        catch (WrenTVException e) when (e.Status is 404 or 405) { throw new WrenTVException("Your Wren TV server needs an update for this"); }
        State.Say("Removed from Continue Watching");
        State.Bump();
    });

    public static void Watched(Item i, bool on, Action? done = null) => Try(async () =>
    {
        if (State.Api is not { } api) return;
        await api.SetWatched(i.Id, on);
        State.Say(on ? "Marked as watched" : "Marked as unwatched");
        done?.Invoke();
        State.Bump();
    });

    public static void Watchlist(Item i, bool on) => Try(async () =>
    {
        if (State.Api is not { } api) return;
        await api.SetWatchlist(i.Id, on);
        State.Say(on ? "Added to your watchlist" : "Removed from your watchlist");
        State.Bump();
    });

    /// Puts a movie or show in one of the hand-picked collections, or takes it out.
    public static async void Collect(Item item)
    {
        if (State.Api is not { } api) return;
        Action close = null!;
        var list = new StackPanel();
        var error = Ui.Text("", 12.5, color: new Microsoft.UI.Xaml.Media.SolidColorBrush(Theme.Bad), maxLines: 3);
        error.Visibility = Visibility.Collapsed;
        void Fail(string? why) { error.Text = why ?? ""; error.Visibility = why == null ? Visibility.Collapsed : Visibility.Visible; }
        var names = Ui.Column(2, Ui.Title("Add to collection", 20), Ui.Secondary(item.Title));
        list.Children.Add(new Border { Child = Kit.Spinner(), Height = 130 });
        close = Overlay.Sheet(Ui.Column(14, Kit.Columns(12, (names, true), (Kit.Soft("Done", () => close()), false)),
            new ScrollViewer { Content = list, MaxHeight = 380 }, error), 400);
        List<WrenCollection> all = [];
        HashSet<string> inside = [];
        try
        {
            var mine = api.ItemCollections(item.Id);
            all = (await api.Collections()).Where(c => c.Kind == "manual").ToList();
            inside = [.. await mine];
        }
        catch (Exception e) { Fail(e.Message); }
        void Show()
        {
            list.Children.Clear();
            if (all.Count == 0)
            {
                var none = Page.Empty(Glyph.Stack, "No hand-picked collections", "Make one in the server’s web console, then add to it here.");
                none.Margin = new Thickness(0, 22, 0, 22);
                list.Children.Add(none);
            }
            foreach (var c in all)
                list.Children.Add(Menu.Row(c.Name, () => Toggle(c), Core.Say.Count(c.ItemCount ?? 0, "title"), selected: inside.Contains(c.Id), keepsOpen: true));
        }
        async void Toggle(WrenCollection c)
        {
            var on = inside.Add(c.Id);
            if (!on) inside.Remove(c.Id);
            Show();
            try
            {
                if (on) await api.AddToCollection(c.Id, item.Id); else await api.RemoveFromCollection(c.Id, item.Id);
                Fail(null);
                State.Bump();
            }
            catch (Exception e)
            {
                if (on) inside.Remove(c.Id); else inside.Add(c.Id);
                Show();
                Fail(e.Message);
            }
        }
        Show();
    }
}
