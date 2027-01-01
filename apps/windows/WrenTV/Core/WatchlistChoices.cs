using System.Runtime.InteropServices;

namespace WrenTV.Core;

/// What a long watchlist is narrowed down to, and its order. The whole list is
/// here already, so nothing is asked of the server.
public sealed record WatchlistChoices(string? Genre = null, string Length = "", string Sort = "newest", bool HideWatched = true, string Find = "")
{
    /// A row on the watchlist page shows this many, and leads to the grid once
    /// there are more than a few.
    public const int RowLimit = 20;
    public static bool LeadsToGrid(int count) => count > 10;

    public static List<Item> Of(IEnumerable<Item> watchlist, bool shows) => watchlist.Where(i => i.Kind != "movie" == shows).ToList();
    public static string GridTitle(bool shows) => shows ? "Watchlist TV Shows" : "Watchlist Movies";

    public static readonly (string Key, string Name)[] Lengths = [("", "Any length"), ("under90", "Under 90 min"), ("under120", "Under 2 hours"), ("long", "2 hours or more")];
    public static IEnumerable<(string Key, string Name)> Sorts(bool shows)
    {
        (string, string)[] all = [("newest", "Newest added"), ("oldest", "Oldest added"), ("title", "Title"), ("year", "Year"), ("rating", "Rating")];
        return shows ? all : all.Append(("shortest", "Shortest"));
    }

    /// The artwork behind the card that opens the grid: from the end of the
    /// list, as the first ones are right beside it.
    public static List<string> CardPosters(IEnumerable<Item> items) => items.Select(i => i.PosterPath).OfType<string>().TakeLast(4).ToList();

    static int? Minutes(Item i) => i.RuntimeMin is > 0 and var m ? m : null;

    /// A title whose length isn't known only goes with any.
    bool Fits(Item i) => Length switch
    {
        "under90" => Minutes(i) < 90,
        "under120" => Minutes(i) < 120,
        "long" => Minutes(i) >= 120,
        _ => true,
    };

    /// Everything but the ones hidden for being watched.
    public IEnumerable<Item> Open(IEnumerable<Item> items) => items.Where(i => !HideWatched || !i.IsWatched);

    /// The titles that match, in order. They come newest added first.
    public List<Item> Shown(IEnumerable<Item> items)
    {
        var words = Find.Trim();
        var list = Open(items).Where(i => Fits(i) && (Genre == null || i.Genres?.Contains(Genre) == true)
            && (words.Length == 0 || i.Title.Contains(words, StringComparison.CurrentCultureIgnoreCase)));
        return (Sort switch
        {
            "oldest" => list.Reverse(),
            "title" => list.OrderBy(i => i.Title, ByTitle),
            "year" => list.OrderByDescending(i => i.Year ?? 0).ThenBy(i => i.Title, ByTitle),
            "rating" => list.OrderByDescending(i => i.Rating ?? 0).ThenBy(i => i.Title, ByTitle),
            "shortest" => list.OrderBy(i => Minutes(i) ?? int.MaxValue).ThenBy(i => i.Title, ByTitle),
            _ => list,
        }).ToList();
    }

    /// The genres there are, with how many titles of each the other choices
    /// leave. The chosen one stays, even with none.
    public List<(string Genre, int Count)> Genres(IEnumerable<Item> items) =>
        Open(items).Where(Fits).SelectMany(i => i.Genres ?? []).GroupBy(g => g).Select(g => (g.Key, g.Count()))
            .Concat(Genre is { } mine ? [(mine, 0)] : []).DistinctBy(g => g.Item1).OrderBy(g => g.Item1, StringComparer.CurrentCultureIgnoreCase).ToList();

    /// "12 of 296 movies".
    public string Count(int shown, IEnumerable<Item> items, bool shows)
    {
        var total = Open(items).Count();
        var words = Say.Count(total, shows ? "show" : "movie");
        return shown == total ? words : $"{shown:N0} of {words}";
    }

    /// One of them by chance, and not the one from last time.
    public static Item? Pick(List<Item> shown, string? last)
    {
        var from = shown.Where(i => i.Id != last).ToList();
        if (from.Count == 0) from = shown;
        return from.Count == 0 ? null : from[Random.Shared.Next(from.Count)];
    }

    /// The title the way it sorts: "The Bear" is under B, and 2 comes before 10.
    public static string Bare(string title)
    {
        foreach (var a in new[] { "The ", "A ", "An " }) if (title.StartsWith(a, StringComparison.OrdinalIgnoreCase)) return title[a.Length..];
        return title;
    }

    static readonly IComparer<string> ByTitle = Comparer<string>.Create((a, b) => StrCmpLogicalW(Bare(a), Bare(b)));
    [DllImport("shlwapi.dll", CharSet = CharSet.Unicode)] static extern int StrCmpLogicalW(string a, string b);
}
