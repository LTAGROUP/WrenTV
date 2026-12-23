import SwiftUI

/// Movies and shows saved for later, newest added first: a banner over
/// them, then a row of each.
struct WatchlistView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    @State private var items: [Item]?
    @State private var error: String?
    @State private var kind = ""
    /// Saved to the account; what this device last knew shows until the server answers.
    @AppStorage("watchlistHideWatched") private var hideWatched = true

    private var shown: [Item] {
        (items ?? []).filter { (!hideWatched || !$0.isWatched) && (kind.isEmpty || ($0.kind == "movie") == (kind == "movie")) }
    }

    var body: some View {
        let shown = shown
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                let withArt = Array(shown.filter { $0.backdropPath != nil }.prefix(10))
                if withArt.isEmpty {
                    PageBanner(label: "WATCHLIST", title: "Watchlist", overview: "Movies and shows you saved for later.")
                } else {
                    FeatureHero(items: withArt) { item in
                        state.play(PlayTarget(itemId: item.id, title: item.title, subtitle: nil))
                    }
                }
                choices
                if items != nil {
                    VStack(alignment: .leading, spacing: 30) {
                        shelf("Movies", shown.filter { $0.kind == "movie" })
                        shelf("TV Shows", shown.filter { $0.kind != "movie" })
                    }
                    .padding(.vertical, 20)
                    if shown.isEmpty {
                        empty
                            .padding(.top, 20)
                    }
                } else if let error {
                    ContentUnavailableView("Couldn't load", systemImage: "exclamationmark.triangle", description: Text(error))
                        .padding(.top, 40)
                } else {
                    ProgressView().frame(maxWidth: .infinity).padding(.top, 60)
                }
            }
        }
        .ignoresSafeArea(edges: .top)
        .navigationTitle("Watchlist")
        .navigationBarTitleDisplayMode(.inline)
        .toolbarBackground(.hidden, for: .navigationBar)
        .refreshable { await load() }
        .task(id: state.refreshTick) { await load() }
        .task(id: state.user?.id) {
            if let hide = try? await state.api?.prefs().hideWatched { hideWatched = hide }
        }
    }

    private var choices: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach([("", "All"), ("movie", "Movies"), ("show", "TV Shows")], id: \.0) { k, name in
                    Chip(name, selected: kind == k) { kind = k }
                }
                Chip("Hide watched", selected: hideWatched) {
                    hideWatched.toggle()
                    let on = hideWatched
                    Task { try? await state.api?.setHideWatched(on) }
                }
            }
            .padding(.horizontal, m.gutter)
        }
        .padding(.top, 14)
    }

    @ViewBuilder
    private var empty: some View {
        if items?.isEmpty ?? true {
            ContentUnavailableView("Your watchlist is empty", systemImage: "bookmark", description: Text("Add movies and shows from their pages to find them here."))
        } else if hideWatched {
            ContentUnavailableView("You've watched everything", systemImage: "bookmark", description: Text("Turn off Hide watched to see it all."))
        } else {
            ContentUnavailableView("Nothing here yet", systemImage: "bookmark", description: Text("Show All to see the rest of your watchlist."))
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
        Button {
            let next = !isOn
            on = next
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            Task {
                do {
                    try await state.api?.setWatchlist(item.id, next)
                    state.refreshTick += 1
                } catch {
                    on = !next
                    notice = error.localizedDescription
                }
            }
        } label: {
            Label(isOn ? "On Watchlist" : "Watchlist", systemImage: isOn ? "bookmark.fill" : "bookmark")
        }
        .buttonStyle(.glassCapsule)
        .onChange(of: listed) { on = nil }
        .alert(notice ?? "", isPresented: Binding(get: { notice != nil }, set: { if !$0 { notice = nil } })) { Button("OK") {} }
    }
}
