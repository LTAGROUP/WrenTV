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
                shelf("Movies", shown.filter { $0.kind == "movie" })
                shelf("TV Shows", shown.filter { $0.kind != "movie" })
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
    private func shelf(_ title: String, _ list: [Item]) -> some View {
        if !list.isEmpty {
            Shelf(title: title, subtitle: "\(list.count)") {
                ForEach(list) { item in
                    NavigationLink(value: item) { PosterCard(item: item) }
                        .buttonStyle(.plain).handPointer()
                        .rightClickMenu { ItemContextMenu(item: item, onWatchlist: true) }
                }
            }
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
