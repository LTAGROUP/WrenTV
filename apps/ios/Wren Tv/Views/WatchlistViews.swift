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
                        shelf("Movies", shown.filter { $0.kind == "movie" })
                        shelf("TV Shows", shown.filter { $0.kind != "movie" })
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
    private func shelf(_ title: String, _ list: [Item]) -> some View {
        if !list.isEmpty {
            Shelf(title: title, subtitle: "\(list.count)") {
                ForEach(list) { item in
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
