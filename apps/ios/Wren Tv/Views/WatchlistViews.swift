import SwiftUI

/// Movies and shows saved for later: a row of each, in the order picked.
struct WatchlistView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    @State private var items: [Item]?
    @State private var error: String?
    @AppStorage("watchlistSort") private var sort = "added"
    /// Saved to the account; what this device last knew shows until the server answers.
    @AppStorage("watchlistHideWatched") private var hideWatched = true

    private var shown: [Item] {
        let kept = (items ?? []).filter { !hideWatched || !$0.isWatched }
        return switch sort {
        case "title": kept.sorted { $0.title.localizedStandardCompare($1.title) == .orderedAscending }
        case "year": kept.sorted { ($0.year ?? 0) > ($1.year ?? 0) }
        default: kept
        }
    }

    var body: some View {
        let shown = shown
        ScrollView {
            VStack(alignment: .leading, spacing: 20) {
                choices
                if items != nil {
                    VStack(alignment: .leading, spacing: 28) {
                        shelf("Movies", shown.filter { $0.kind == "movie" }, to: WatchlistRoute(shows: false))
                        shelf("TV Shows", shown.filter { $0.kind != "movie" }, to: WatchlistRoute(shows: true))
                    }
                    if shown.isEmpty { empty.padding(.top, 40) }
                } else if let error {
                    ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error)).padding(.top, 40)
                } else {
                    WrenSpinner().frame(maxWidth: .infinity).padding(.top, 80)
                }
            }
            .padding(.top, 6).padding(.bottom, 32)
        }
        .navigationTitle("Watchlist")
        .navigationSubtitleIfAvailable(shown.isEmpty ? "" : "\(shown.count) title\(shown.count == 1 ? "" : "s")")
        .refreshable { await load() }
        .task(id: state.refreshTick) { await load() }
        .task(id: state.user?.id) {
            if let hide = try? await state.api?.prefs().hideWatched { hideWatched = hide }
        }
    }

    private var choices: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                Chip("Hide watched", selected: hideWatched) {
                    hideWatched.toggle()
                    let on = hideWatched
                    Task { try? await state.api?.setHideWatched(on) }
                }
                ChipMenu(symbol: "arrow.up.arrow.down", options: [("added", "Recently added"), ("title", "Title"), ("year", "Year")], selection: $sort)
            }
            .padding(.horizontal, m.gutter)
        }
    }

    @ViewBuilder
    private var empty: some View {
        if items?.isEmpty ?? true {
            ContentUnavailableView("Your watchlist is empty", systemImage: "bookmark", description: Text("Add movies and shows from their pages to find them here."))
        } else {
            ContentUnavailableView("You’ve watched everything", systemImage: "bookmark", description: Text("Turn off Hide watched to see it all."))
        }
    }

    @ViewBuilder
    private func shelf(_ title: String, _ list: [Item], to grid: WatchlistRoute) -> some View {
        if !list.isEmpty {
            // A row is for the first of them. The rest of a long list is in its grid.
            Shelf(title: title, subtitle: list.count.formatted(), link: grid) {
                if WatchlistChoices.leadsToGrid(list.count) {
                    MoreCard(label: "All \(title)", sub: list.count.formatted(), posters: WatchlistChoices.cardPosters(list), value: grid)
                }
                ForEach(list.prefix(WatchlistChoices.rowLimit)) { item in
                    NavigationLink(value: item) { PosterCard(item: item) }
                        .buttonStyle(.plain)
                        .contextMenu { ItemContextMenu(item: item, onWatchlist: true) }
                }
            }
        }
    }

    private func load() async {
        do {
            items = try await state.api?.watchlist() ?? []
            error = nil
        } catch {
            if items == nil { self.error = error.localizedDescription }
        }
    }
}

/// The whole watchlist of one kind, to narrow down and pick from.
struct WatchlistGridView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let route: WatchlistRoute
    @State private var items: [Item]?
    @State private var error: String?
    @State private var choices = WatchlistChoices()
    /// Shared with the watchlist page.
    @AppStorage("watchlistHideWatched") private var hideWatched = true
    /// What Pick for me opens, chosen ahead as links here lead to a value.
    @State private var pick: Item?

    var body: some View {
        let all = items ?? [], shown = choices.shown(all)
        let letters = choices.sort == .title && shown.count > 30
        ScrollViewReader { proxy in
            ScrollView {
                VStack(spacing: 0) {
                    FindField("Find in \(route.title)", text: $choices.find)
                        .frame(maxWidth: m.compact ? .infinity : 420).frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, m.gutter).padding(.top, 8)
                    chips(all, shown).padding(.top, 8)
                    LazyVGrid(columns: m.columns, alignment: .leading, spacing: m.rowSpacing) {
                        ForEach(shown) { item in
                            NavigationLink(value: item) { PosterCard(item: item, fill: true) }
                                .buttonStyle(.plain)
                                .contextMenu { ItemContextMenu(item: item, onWatchlist: true) }
                                .id(item.id)
                        }
                    }
                    .padding(m.gutter)
                    .padding(.trailing, letters ? 14 : 0)
                    message(all, shown)
                }
            }
            .overlay(alignment: .trailing) {
                if letters {
                    LetterBar(items: shown) { id in
                        withAnimation(.easeInOut(duration: 0.25)) { proxy.scrollTo(id, anchor: .top) }
                    }
                    .padding(.trailing, 6)
                }
            }
        }
        .scrollDismissesKeyboard(.immediately)
        .navigationTitle(route.title)
        .navigationSubtitleIfAvailable(items == nil ? "" : count(shown.count, of: choices.open(all).count))
        .refreshable { await load() }
        .onAppear { pick = WatchlistChoices.pick(from: shown, after: pick?.id) }
        .onChange(of: shown.map(\.id)) { pick = WatchlistChoices.pick(from: shown, after: pick?.id) }
        .onChange(of: hideWatched, initial: true) { choices.hideWatched = hideWatched }
        .task(id: state.refreshTick) { await load() }
        .task(id: state.user?.id) { if let hide = try? await state.api?.prefs().hideWatched { hideWatched = hide } }
    }

    private func chips(_ all: [Item], _ shown: [Item]) -> some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                NavigationLink(value: pick) {
                    Label("Pick for me", systemImage: "dice")
                        .font(.subheadline.weight(.medium)).chipPadding()
                        .background(.white.opacity(0.08), in: Capsule()).contentShape(Capsule())
                }
                .buttonStyle(.plain).fixedSize()
                .disabled(shown.isEmpty).opacity(shown.isEmpty ? 0.45 : 1)
                ChipMenu(symbol: "tag", options: [(String?.none, "All genres")] + choices.genres(all).map { (Optional($0.name), "\($0.name) (\($0.count))") }, selection: $choices.genre)
                if !route.shows {
                    ChipMenu(symbol: "clock", options: WatchlistChoices.Length.allCases.map { ($0, $0.label) }, selection: $choices.length)
                }
                ChipMenu(symbol: "arrow.up.arrow.down", options: WatchlistChoices.Sort.allCases.filter { !route.shows || $0 != .shortest }.map { ($0, $0.label) }, selection: $choices.sort)
                if all.contains(where: \.isWatched) {
                    Chip("Hide watched", selected: hideWatched) {
                        hideWatched.toggle()
                        let on = hideWatched
                        Task { try? await state.api?.setHideWatched(on) }
                    }
                }
            }
            .padding(.horizontal, m.gutter)
        }
    }

    @ViewBuilder
    private func message(_ all: [Item], _ shown: [Item]) -> some View {
        if items == nil {
            if let error {
                ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error))
            } else {
                WrenSpinner().frame(maxWidth: .infinity).padding(.top, 60)
            }
        } else if all.isEmpty {
            ContentUnavailableView("No \(noun)s on your watchlist", systemImage: "bookmark", description: Text("Add them from their pages to find them here."))
        } else if choices.open(all).isEmpty {
            ContentUnavailableView("You’ve watched everything", systemImage: "checkmark.circle", description: Text("Turn off Hide watched to see it all."))
        } else if shown.isEmpty {
            ContentUnavailableView("Nothing matches", systemImage: "line.3.horizontal.decrease.circle", description: Text("Try fewer filters."))
        }
    }

    private var noun: String { route.shows ? "show" : "movie" }

    private func count(_ n: Int, of total: Int) -> String {
        let words = "\(total.formatted()) \(noun)\(total == 1 ? "" : "s")"
        return n == total ? words : "\(n.formatted()) of \(words)"
    }

    private func load() async {
        do {
            items = (try await state.api?.watchlist() ?? []).filter { ($0.kind != "movie") == route.shows }
            error = nil
        } catch {
            if items == nil { self.error = error.localizedDescription }
        }
    }
}

/// The home page row of the watchlist.
struct WatchlistShelf: View {
    let items: [Item]?

    var body: some View {
        if let items, !items.isEmpty {
            Shelf(title: "My Watchlist") {
                ForEach(items) { item in
                    NavigationLink(value: item) { PosterCard(item: item) }
                        .buttonStyle(.plain)
                        .contextMenu { ItemContextMenu(item: item, onWatchlist: true) }
                }
            }
        }
    }
}

/// Adds a movie or show to the watchlist, or takes it off. Flips at once;
/// the server catches up behind it.
struct WatchlistButton: View {
    @Environment(AppState.self) private var state
    let item: Item
    let listed: Bool
    @State private var on: Bool?
    @State private var notice: String?

    var body: some View {
        let isOn = on ?? listed
        ActionButton(symbol: isOn ? "bookmark.fill" : "bookmark", name: isOn ? "Remove from watchlist" : "Add to watchlist", caption: "Watchlist", on: isOn) {
            let next = !isOn
            on = next
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            Task {
                do {
                    try await state.api?.setWatchlist(item.id, next)
                    state.say(next ? "Added to your watchlist" : "Removed from your watchlist")
                    state.refreshTick += 1
                } catch {
                    on = !next
                    notice = error.localizedDescription
                }
            }
        }
        .onChange(of: listed) { on = nil }
        .alert(notice ?? "", isPresented: Binding(get: { notice != nil }, set: { if !$0 { notice = nil } })) { Button("OK") {} }
    }
}
