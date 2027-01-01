import SwiftUI

// What the pages, menus and heroes can all do to a title.
extension AppState {
    /// Runs something for the server, saying so if it fails. In the app's own
    /// time: the menu that asked is gone by then.
    func act(_ work: @escaping (WrenTVAPI) async throws -> Void) {
        guard let api else { return }
        Task { do { try await work(api) } catch is CancellationError {} catch { say(error.localizedDescription) } }
    }

    /// Plays a title whatever it is: a movie, a show's next episode, or one
    /// the server only has the listing of, which is added first.
    func play(title t: TitleView) async {
        if let i = t.item { return await play(any: i) }
        guard canStream else { return }
        do {
            guard let i = try await api?.addStreamTitle(tmdbId: t.tmdbId, mediaType: t.mediaType) else { return }
            await play(any: i)
        } catch {
            say(error.localizedDescription)
        }
    }

    func play(any i: Item) async {
        if i.isPlayable { return play(i) }
        do {
            guard let next = try await api?.item(i.id).nextEpisode else { return say("There’s no episode to play yet") }
            play(next, show: i.title)
        } catch {
            say(error.localizedDescription)
        }
    }

    func mark(_ i: Item, watched: Bool) {
        act { [self] api in
            try await api.setWatched(i.id, watched)
            say(watched ? "Marked as watched" : "Marked as unwatched")
            refreshTick += 1
        }
    }

    func watchlist(_ i: Item, _ on: Bool) {
        act { [self] api in
            try await api.setWatchlist(i.id, on)
            say(on ? "Added to your watchlist" : "Removed from your watchlist")
            refreshTick += 1
        }
    }

    func watchlist(_ t: TitleView) {
        act { [self] api in
            let i: Item
            if let have = t.item { i = have } else { i = try await api.addStreamTitle(tmdbId: t.tmdbId, mediaType: t.mediaType) }
            try await api.setWatchlist(i.id, true)
            say("Added to your watchlist")
            refreshTick += 1
        }
    }

    /// Asks the server to look for more versions. The title's page shows them as they come.
    func findVersions(_ i: Item) {
        act { [self] api in
            _ = try await api.findVersions(i.id)
            say("Looking for new versions of \(i.showTitle ?? i.title)…")
            refreshTick += 1
        }
    }

    func stopContinuing(_ i: Item) {
        act { [self] api in
            do {
                try await api.hideFromContinue(i.id)
                say("Removed from Continue Watching")
                refreshTick += 1
            } catch let e as WrenTVError where e.status == 404 || e.status == 405 {
                say("Your Wren TV server needs an update for this")
            }
        }
    }
}

extension Menus {
    /// What holding OK on a movie, show or episode offers, beside its card.
    func item(_ i: Item, at r: CGRect, router: Router, onWatchlist: Bool = false, continuing: Bool = false, _ place: Place = .beside) {
        show(r, place, width: 600) { ItemRows(item: i, router: router, onWatchlist: onWatchlist, continuing: continuing) }
    }

    /// The same for a title the server doesn't have yet, which streaming adds.
    func title(_ t: TitleView, at r: CGRect, router: Router) {
        show(r, .beside, width: 600) { TitleRows(title: t, router: router) }
    }
}

private struct ItemRows: View {
    @Environment(AppState.self) private var state
    let item: Item
    let router: Router
    let onWatchlist: Bool
    let continuing: Bool
    /// Whether it's on the watchlist, once the server has said.
    @State private var listed: Bool?

    var body: some View {
        let titled = item.kind == "movie" || item.kind == "show"
        VStack(alignment: .leading, spacing: 0) {
            MenuTitle(title: item.displayTitle, detail: item.kind == "episode" ? [item.showTitle, item.episodeLabel].compactMap { $0 }.joined(separator: " · ") : nil)
            if item.isPlayable {
                MenuRow(item.inProgress ? "Resume from \(formatClock(item.progress?.position ?? 0))" : "Play", symbol: "play.fill", first: true) { state.play(item) }
                if item.inProgress { MenuRow("Start over", symbol: "arrow.counterclockwise") { state.play(item, fromStart: true) } }
                MenuDivider()
            }
            MenuRow("Open details", symbol: "info.circle", first: !item.isPlayable) { router.open(item) }
            if item.kind == "episode" {
                if let id = item.showId { MenuRow("Go to show", symbol: "tv") { router.push(ItemRoute(id: id, title: item.showTitle ?? "")) } }
                if let id = item.parentId { MenuRow("Go to season", symbol: "rectangle.stack") { router.push(ItemRoute(id: id, title: item.showTitle ?? "")) } }
            }
            MenuDivider()
            if !item.isFinished { MenuRow("Mark as watched", symbol: "checkmark.circle") { state.mark(item, watched: true) } }
            // Part way through counts too: unwatching clears where it left off.
            if item.isWatched || (item.progress?.position ?? 0) > 0 { MenuRow("Mark as unwatched", symbol: "circle") { state.mark(item, watched: false) } }
            if titled {
                let on = listed ?? onWatchlist
                MenuRow(on ? "Remove from watchlist" : "Add to watchlist", symbol: on ? "bookmark.slash" : "bookmark") { state.watchlist(item, !on) }
                if state.isAdmin { MenuRow("Add to collection…", symbol: "plus", stays: true) { state.collecting = item } }
            }
            if state.canStream, item.kind != "season" {
                MenuDivider()
                MenuRow(item.kind == "show" ? "Look for new episodes and versions" : "Look for new versions", symbol: "arrow.clockwise") { state.findVersions(item) }
            }
            if continuing {
                MenuDivider()
                MenuRow("Remove from Continue Watching", symbol: "xmark.circle", danger: true) { state.stopContinuing(item) }
            }
        }
        .task {
            guard !onWatchlist, titled else { return }
            listed = try? await state.api?.item(item.id).onWatchlist
        }
    }
}

private struct TitleRows: View {
    @Environment(AppState.self) private var state
    let title: TitleView
    let router: Router

    var body: some View {
        MenuTitle(title: title.title)
        MenuRow("Open details", symbol: "info.circle", first: true) { router.open(title, state) }
        MenuRow("Add to watchlist", symbol: "bookmark") { state.watchlist(title) }
    }
}

/// Opens the collections panel for whatever a menu asked to put in one.
struct CollectHost: ViewModifier {
    @Environment(AppState.self) private var state
    @Environment(Menus.self) private var menus

    func body(content: Content) -> some View {
        content.onChange(of: state.collecting) { _, item in
            guard let item else { return }
            state.collecting = nil
            menus.panel(width: 840) { CollectPanel(item: item) }
        }
    }
}

/// Puts a movie or show in one of the hand-picked collections, or takes it out.
private struct CollectPanel: View {
    @Environment(AppState.self) private var state
    let item: Item
    @State private var collections: [WrenCollection]?
    @State private var inside: Set<String> = []
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text("Add to collection").font(.heading(size: 44))
            Text(item.title).font(.ui(28)).foregroundStyle(Color.wrenMuted).lineLimit(1).padding(.top, 6).padding(.bottom, 22)
            if let all = collections {
                if all.isEmpty {
                    Text("No hand-picked collections").font(.heading(size: 32))
                    Text("Make one in the server’s web console, then add to it here.").font(.ui(28)).foregroundStyle(Color.wrenMuted).padding(.top, 6).padding(.bottom, 24)
                    MenuRow("Done", first: true) {}
                }
                ForEach(all) { c in
                    MenuRow(c.name, detail: "\(c.itemCount ?? 0) title\(c.itemCount == 1 ? "" : "s")", selected: inside.contains(c.id), stays: true, first: c.id == all.first?.id) { toggle(c) }
                }
            } else {
                Loading(top: 40).padding(.bottom, 40)
            }
            if let error { Text(error).font(.ui(26)).foregroundStyle(Color.wrenBad).padding(.top, 16) }
        }
        .task {
            do {
                async let all = state.api?.collections()
                async let mine = state.api?.itemCollections(item.id)
                inside = Set(try await mine ?? [])
                collections = (try await all ?? []).filter { $0.kind == "manual" }
            } catch {
                self.error = error.localizedDescription
                collections = collections ?? []
            }
        }
    }

    private func toggle(_ c: WrenCollection) {
        let on = !inside.contains(c.id)
        if on { inside.insert(c.id) } else { inside.remove(c.id) }
        Task {
            do {
                if on { try await state.api?.addToCollection(c.id, items: [item.id]) } else { try await state.api?.removeFromCollection(c.id, item: item.id) }
                error = nil
                state.refreshTick += 1
            } catch {
                if on { inside.remove(c.id) } else { inside.insert(c.id) }
                self.error = error.localizedDescription
            }
        }
    }
}
