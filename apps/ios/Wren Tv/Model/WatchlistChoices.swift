import Foundation

/// The whole watchlist of one kind, as a grid.
struct WatchlistRoute: Hashable {
    var shows: Bool
    /// What its page is called.
    var title: String { shows ? "Watchlist TV Shows" : "Watchlist Movies" }
}

/// What a long watchlist is narrowed down to, and its order. The whole list is
/// here already, so nothing is asked of the server.
struct WatchlistChoices: Equatable {
    enum Sort: String, CaseIterable, Identifiable {
        case newest, oldest, title, year, rating, shortest
        var id: String { rawValue }
        var label: String {
            switch self {
            case .newest: "Newest added"
            case .oldest: "Oldest added"
            case .title: "Title"
            case .year: "Year"
            case .rating: "Rating"
            case .shortest: "Shortest"
            }
        }
    }

    enum Length: String, CaseIterable, Identifiable {
        case any, under90, under120, long
        var id: String { rawValue }
        var label: String {
            switch self {
            case .any: "Any length"
            case .under90: "Under 90 min"
            case .under120: "Under 2 hours"
            case .long: "2 hours or more"
            }
        }
        /// A title whose length isn't known only goes with any.
        func fits(_ minutes: Int?) -> Bool {
            guard self != .any else { return true }
            guard let m = minutes, m > 0 else { return false }
            switch self {
            case .any: return true
            case .under90: return m < 90
            case .under120: return m < 120
            case .long: return m >= 120
            }
        }
    }

    /// A row on the watchlist page shows this many, and leads to the grid once
    /// there are more than a few.
    static let rowLimit = 20
    static func leadsToGrid(_ count: Int) -> Bool { count > 10 }

    /// The artwork behind the card that opens the grid: from the end of the
    /// list, as the first ones are right beside it.
    static func cardPosters(_ items: [Item]) -> [String] { Array(items.compactMap(\.posterPath).suffix(4)) }

    var genre: String?
    var length = Length.any
    var sort = Sort.newest
    var hideWatched = true
    var find = ""

    /// Everything but the ones hidden for being watched.
    func open(_ items: [Item]) -> [Item] { hideWatched ? items.filter { !$0.isWatched } : items }

    /// The titles that match, in order. items come newest added first.
    func shown(_ items: [Item]) -> [Item] {
        let words = find.trimmingCharacters(in: .whitespaces)
        let list = open(items).filter { it in
            length.fits(it.runtimeMin) && (genre == nil || it.genres?.contains(genre!) == true)
                && (words.isEmpty || it.title.localizedCaseInsensitiveContains(words))
        }
        switch sort {
        case .newest: return list
        case .oldest: return list.reversed()
        case .title: return list.sorted(by: Self.byTitle)
        case .year: return list.sorted { Self.more($0.year ?? 0, $1.year ?? 0, $0, $1) }
        case .rating: return list.sorted { Self.more($0.rating ?? 0, $1.rating ?? 0, $0, $1) }
        case .shortest: return list.sorted { Self.more(-Self.minutes($0), -Self.minutes($1), $0, $1) }
        }
    }

    /// The genres there are, with how many titles of each the other choices leave.
    func genres(_ items: [Item]) -> [(name: String, count: Int)] {
        var counts: [String: Int] = genre.map { [$0: 0] } ?? [:]
        for it in open(items) where length.fits(it.runtimeMin) {
            for g in it.genres ?? [] { counts[g, default: 0] += 1 }
        }
        return counts.sorted { $0.key.localizedCompare($1.key) == .orderedAscending }.map { (name: $0.key, count: $0.value) }
    }

    /// One of them by chance, and not the one from last time.
    static func pick(from items: [Item], after last: String?) -> Item? {
        items.count > 1 ? items.filter { $0.id != last }.randomElement() : items.first
    }

    private static func minutes(_ it: Item) -> Int {
        guard let m = it.runtimeMin, m > 0 else { return .max }
        return m
    }

    private static func more<T: Comparable>(_ x: T, _ y: T, _ a: Item, _ b: Item) -> Bool { x == y ? byTitle(a, b) : x > y }

    private static func byTitle(_ a: Item, _ b: Item) -> Bool {
        bare(a.title).localizedStandardCompare(bare(b.title)) == .orderedAscending
    }

    /// The title the way it sorts: "The Bear" is under B.
    private static func bare(_ title: String) -> String {
        for a in ["the ", "a ", "an "] where title.lowercased().hasPrefix(a) { return String(title.dropFirst(a.count)) }
        return title
    }
}
