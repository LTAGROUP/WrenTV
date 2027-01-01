import SwiftUI

/// Movies and shows saved for later, newest added first: the banner over
/// them, then a row of each.
struct WatchlistView: View {
    @Environment(AppState.self) private var state
    @State private var items: [Item]?
    @State private var error: String?
    @State private var hideWatched = true

    private var shown: [Item] { (items ?? []).filter { !hideWatched || !$0.isWatched } }

    var body: some View {
        let shown = shown
        CinematicPage(fallback: (shown.first { $0.backdropPath != nil } ?? shown.first)?.heroEntry ?? hero, label: "Watchlist") {
            LazyVStack(alignment: .leading, spacing: 34) {
            if items != nil {
                shelf("Movies", shown.filter { $0.kind == "movie" }, to: WatchlistRoute(shows: false))
                shelf("TV Shows", shown.filter { $0.kind != "movie" }, to: WatchlistRoute(shows: true))
                if shown.isEmpty {
                    ContentUnavailableView(items?.isEmpty ?? true ? "Your watchlist is empty" : "You've watched everything", systemImage: "bookmark",
                                           description: Text(items?.isEmpty ?? true ? "Add movies and shows from their pages to find them here." : "Turn off Hide watched to see it all."))
                        .padding(.top, 40)
                }
            } else if let error {
                ContentUnavailableView("Couldn't load", systemImage: "exclamationmark.triangle", description: Text(error))
            } else {
                WrenSpinner().frame(maxWidth: .infinity).padding(.top, 60)
            }
            }
            .padding(.top, 10).padding(.bottom, 40)
            .overlay(alignment: .topTrailing) {
                if items?.contains(where: \.isWatched) == true {
                    HStack(spacing: 10) {
                        Text("Hide watched").font(.system(size: 13)).foregroundStyle(Color.wrenMuted)
                        Toggle("Hide watched", isOn: Binding(get: { hideWatched }, set: { on in
                            withAnimation(.wren()) { hideWatched = on }
                            Task { try? await state.api?.setHideWatched(on) }
                        }))
                        .toggleStyle(EmberToggleStyle()).scaleEffect(0.82, anchor: .trailing)
                    }
                    .padding(.trailing, pageGutter)
                    .padding(.top, 8)
                }
            }
        }
        .task { if let on = try? await state.api?.prefs().hideWatched { hideWatched = on } }
        .task(id: state.refreshTick) {
            do {
                items = try await state.api?.watchlist() ?? []
                error = nil
            } catch {
                if items == nil { self.error = error.localizedDescription }
            }
        }
    }

    /// With nothing on it, the hero says what the page is for.
    private var hero: HeroEntry {
        HeroEntry(id: "watchlist", title: "Watchlist", meta: "",
                  overview: "Movies and shows you saved for later, newest first.")
    }

    @ViewBuilder
    private func shelf(_ title: String, _ list: [Item], to grid: WatchlistRoute) -> some View {
        if !list.isEmpty {
            // A row is for what was added last. The rest of a long list is in its grid.
            Shelf(title: title, subtitle: list.count.formatted(), link: grid) {
                if WatchlistChoices.leadsToGrid(list.count) { MoreCard(label: "All \(title)", sub: list.count.formatted(), posters: WatchlistChoices.cardPosters(list), value: grid) }
                ForEach(list.prefix(WatchlistChoices.rowLimit)) { item in
                    NavigationLink(value: item) { PosterCard(item: item) }
                        .buttonStyle(.plain).handPointer()
                        .rightClickMenu { ItemContextMenu(item: item, onWatchlist: true) }
                }
            }
        }
    }
}

/// The whole watchlist of one kind, to narrow down and pick from.
struct WatchlistGridView: View {
    @Environment(AppState.self) private var state
    @Environment(\.menus) private var menus
    let route: WatchlistRoute
    @State private var items: [Item]?
    @State private var error: String?
    @State private var choices = WatchlistChoices()
    @State private var lastPick: String?

    var body: some View {
        let all = items ?? [], shown = choices.shown(all)
        VStack(alignment: .leading, spacing: 0) {
            PageHeader(route.title, subtitle: items == nil ? nil : count(shown.count, of: choices.open(all).count)) {
                Button {
                    guard let it = WatchlistChoices.pick(from: shown, after: lastPick) else { return }
                    lastPick = it.id
                    menus?.go(it)
                } label: { Label("Pick for me", systemImage: "dice") }
                    .buttonStyle(ChipStyle())
                    .disabled(shown.isEmpty)
                    .opacity(shown.isEmpty ? 0.45 : 1)
                    .help("Open one of these by chance")
                Divider().frame(height: 18).padding(.horizontal, 4)
                PickChip(id: "genre", symbol: "tag", options: [(String?.none, "All genres")] + choices.genres(all).map { (Optional($0.name), "\($0.name)  (\($0.count))") },
                         selection: $choices.genre, on: choices.genre != nil)
                if !route.shows {
                    PickChip(id: "length", symbol: "clock", options: WatchlistChoices.Length.allCases.map { ($0, $0.label) }, selection: $choices.length, on: choices.length != .any)
                }
                if all.contains(where: \.isWatched) {
                    // Saved to the account, so every app hides the same titles.
                    Chip("Hide watched", selected: choices.hideWatched) {
                        choices.hideWatched.toggle()
                        let on = choices.hideWatched
                        Task { try? await state.api?.setHideWatched(on) }
                    }
                }
                PickChip(id: "sort", symbol: "arrow.up.arrow.down", options: WatchlistChoices.Sort.allCases.filter { !route.shows || $0 != .shortest }.map { ($0, $0.label) },
                         selection: $choices.sort)
                TextField("Filter", text: $choices.find).wrenField().frame(width: 160)
            }
            .padding(.horizontal, pageGutter)
            .underMenu()
            .padding(.bottom, 8)
            grid(all, shown)
        }
        .background { HeaderArt(path: shown.first { $0.backdropPath != nil }?.backdropPath) }
        .task { if let on = try? await state.api?.prefs().hideWatched { choices.hideWatched = on } }
        .task(id: state.refreshTick) {
            do {
                items = (try await state.api?.watchlist() ?? []).filter { ($0.kind != "movie") == route.shows }
                error = nil
            } catch {
                if items == nil { self.error = error.localizedDescription }
            }
        }
    }

    private func grid(_ all: [Item], _ shown: [Item]) -> some View {
        ScrollViewReader { proxy in
            let letters = choices.sort == .title && shown.count > 30
            ScrollView {
                LazyVGrid(columns: PosterSize.columns, alignment: .leading, spacing: 26) {
                    ForEach(shown) { item in
                        NavigationLink(value: item) { PosterCard(item: item) }
                            .buttonStyle(.plain).handPointer()
                            .rightClickMenu { ItemContextMenu(item: item, onWatchlist: true) }
                            .id(item.id)
                    }
                }
                .padding(.horizontal, pageGutter).padding(.vertical, 28)
                .padding(.trailing, letters ? 14 : 0)
                .id("top")
                if let error {
                    ContentUnavailableView("Couldn't load", systemImage: "exclamationmark.triangle", description: Text(error))
                } else if items == nil {
                    WrenSpinner().frame(maxWidth: .infinity).padding(.top, 60)
                } else if all.isEmpty {
                    ContentUnavailableView("No \(noun)s on your watchlist", systemImage: "bookmark", description: Text("Add them from their pages to find them here."))
                } else if choices.open(all).isEmpty {
                    ContentUnavailableView("You've watched everything", systemImage: "checkmark.circle", description: Text("Turn off Hide watched to see it all."))
                } else if shown.isEmpty {
                    ContentUnavailableView("Nothing matches", systemImage: "line.3.horizontal.decrease.circle", description: Text("Try fewer filters."))
                }
            }
            // Other titles are read from their start.
            .onChange(of: choices) { proxy.scrollTo("top", anchor: .top) }
            .overlay(alignment: .trailing) {
                if letters {
                    LetterBar(items: shown) { id in
                        withAnimation(.easeInOut(duration: 0.25)) { proxy.scrollTo(id, anchor: .top) }
                    }
                    .padding(.trailing, 6)
                }
            }
        }
    }

    private var noun: String { route.shows ? "show" : "movie" }

    private func count(_ n: Int, of total: Int) -> String {
        let words = "\(total.formatted()) \(noun)\(total == 1 ? "" : "s")"
        return n == total ? words : "\(n.formatted()) of \(words)"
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
                        .buttonStyle(.plain).handPointer()
                        .rightClickMenu { ItemContextMenu(item: item, onWatchlist: true) }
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

    var body: some View {
        let isOn = on ?? listed
        RoundButton(isOn ? "bookmark.fill" : "bookmark", isOn ? "On your watchlist" : "Add to watchlist", on: isOn) {
            let next = !isOn
            on = next
            Task {
                do {
                    try await state.api?.setWatchlist(item.id, next)
                    state.refreshTick += 1
                } catch {
                    on = !next
                    state.say(error.localizedDescription)
                }
            }
        }
        .onChange(of: listed) { on = nil }
    }
}
