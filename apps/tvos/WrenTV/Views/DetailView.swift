import SwiftUI

/// A movie, show, season or episode, filling the screen.
struct DetailView: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    @Environment(Menus.self) private var menus
    let route: ItemRoute
    @State private var detail: ItemDetail?
    @State private var extras: Extras?
    @State private var extrasIn = false
    @State private var error: String?
    /// The season whose episodes are showing (shows).
    @State private var seasonId: String?
    @State private var season: ItemDetail?
    @State private var scrolled: CGFloat = 0
    @State private var position = ScrollPosition(edge: .top)
    /// The file to play; nil lets the server pick the best fit.
    @State private var versionId: String?
    @State private var looking = false
    @State private var lookNote: String?
    /// The versions there were before the last look, so new ones say so.
    @State private var known: Set<String>?
    /// Flips at once; the server catches up behind it.
    @State private var listed: Bool?

    var body: some View {
        ZStack(alignment: .topLeading) {
            WrenBackground()
            if let d = detail {
                art(d)
                ScrollView {
                    VStack(alignment: .leading, spacing: 28) {
                        header(d)
                        if d.item.kind == "show" { seasons(d) }
                        if d.item.kind == "season" { EpisodeStrip(episodes: d.children ?? [], upcoming: d.upcoming ?? [], next: d.nextEpisode?.id) { play($0) } }
                        if let x = extras, d.item.kind == "movie" || d.item.kind == "show" { more(x) }
                        if let files = d.files, !files.isEmpty { FileSection(files: files) }
                    }
                    .padding(.bottom, 110)
                }
                .scrollIndicators(.hidden)
                .scrollPosition($position)
                .onScrollGeometryChange(for: CGFloat.self) { max(0, ($0.contentOffset.y / 240).rounded(.down)) } action: { _, y in scrolled = y }
            } else if let error {
                EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark").padding(.top, 200)
            } else {
                WrenSpinner().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .ignoresSafeArea()
        .task(id: "\(route.id)|\(state.refreshTick)") { await load() }
        .task(id: detail?.looking == true) { if detail?.looking == true { await follow() } }
        .onPlayPauseCommand {
            guard let d = detail, d.comingSoon != true else { return }
            if d.item.isPlayable { play(d.item) } else if let n = d.nextEpisode { play(n) }
        }
    }

    /// The artwork stays put behind everything and dims as the page scrolls.
    private func art(_ d: ItemDetail) -> some View {
        ZStack {
            RemoteImage(url: state.api?.imageURL(d.item.backdropPath ?? d.show?.backdropPath ?? d.item.stillPath, size: "w1280"), quiet: true)
            LinearGradient(stops: [.init(color: .wrenBackground.opacity(0.88), location: 0), .init(color: .wrenBackground.opacity(0.5), location: 0.35), .init(color: .clear, location: 0.66)], startPoint: .leading, endPoint: .trailing)
            LinearGradient(stops: [.init(color: .clear, location: 0.35), .init(color: .wrenBackground.opacity(0.6), location: 0.76), .init(color: .wrenBackground, location: 1)], startPoint: .top, endPoint: .bottom)
        }
        .frame(width: 1920, height: 1080)
        .opacity(scrolled == 0 ? 1 : scrolled == 1 ? 0.4 : 0.22)
        .animation(.easeOut(duration: 0.3), value: scrolled)
        .ignoresSafeArea()
        .accessibilityHidden(true)
    }

    private func play(_ i: Item, fromStart: Bool = false) {
        guard let d = detail else { return }
        state.play(i, show: d.show?.title ?? (d.item.kind == "show" ? d.item.title : nil), fromStart: fromStart, fileId: i.id == d.item.id ? versionId : nil)
    }

    // MARK: Header

    @ViewBuilder private func header(_ d: ItemDetail) -> some View {
        let item = d.item, titled = item.kind == "movie" || item.kind == "show"
        // Ratings arrive just after the page opens and grow this; it shows once they're in.
        let settled = extrasIn || !titled
        VStack(alignment: .leading, spacing: 0) {
            title(d)
            facts(d).padding(.top, 24)
            if titled, let r = extras?.ratings { RatingsRow(ratings: r).padding(.top, 18) }
            if let t = item.tagline, !t.isEmpty { Text(t).font(.ui(32).italic()).foregroundStyle(Color.wrenMuted).lineLimit(1).padding(.top, 18) }
            if let o = item.overview, !o.isEmpty {
                Text(o).font(.ui(31)).foregroundStyle(Color.wrenCream.opacity(0.9)).lineLimit(3).frame(maxWidth: 1440, alignment: .leading).padding(.top, 14)
            }
            actions(d).padding(.top, 36)
            Text(lookNote ?? (d.comingSoon == true ? "This isn’t out to watch at home yet. Add it to your watchlist to find it when it is." : " "))
                .font(.ui(28)).foregroundStyle(Color.wrenMuted).lineLimit(1).padding(.top, 62)
        }
        .padding(.horizontal, TV.gutter).padding(.top, 80)
        .frame(maxWidth: .infinity, minHeight: 900, alignment: .bottomLeading)
        // Not quite nothing, so Play can take the remote already.
        .opacity(settled ? 1 : 0.011)
        .animation(.easeOut(duration: 0.24), value: settled)
        .focusSection()
        .onFocusChange { if $0 { withAnimation(.wren(0.35)) { position.scrollTo(edge: .top) } } }
    }

    @ViewBuilder private func title(_ d: ItemDetail) -> some View {
        let item = d.item
        if item.kind == "episode" || item.kind == "season" {
            if let show = d.show {
                // The show's name leads to it.
                Press(grow: 1, name: show.title, action: { router.open(show) }) { on in
                    Group {
                        if let logo = show.logoPath { RemoteImage(url: state.api?.imageURL(logo, size: "w500"), contentMode: .fit).frame(width: 440, height: 116, alignment: .leading) }
                        else { Text(show.title).font(.heading(size: 40)).foregroundStyle(Color.wrenMuted) }
                    }
                    .padding(12)
                    .overlay(RoundedRectangle(cornerRadius: 20).strokeBorder(Color.wrenCream, lineWidth: 4).opacity(on ? 1 : 0))
                }
                .padding(.leading, -12).padding(.bottom, 12)
            }
            Text(item.kind == "episode" ? "\(item.episodeLabel) · \(item.title)" : item.displayTitle).font(.heading(size: 68)).lineLimit(2)
        } else if let logo = item.logoPath {
            RemoteImage(url: state.api?.imageURL(logo, size: "w500"), contentMode: .fit).frame(width: 800, height: 220, alignment: .bottomLeading).accessibilityLabel(item.title)
        } else {
            Text(item.title).font(.heading(size: 84)).lineLimit(2)
        }
    }

    private func facts(_ d: ItemDetail) -> some View {
        let item = d.item
        let parts = [item.year.map(String.init), item.contentRating?.isEmpty == false ? item.contentRating : nil,
                     item.runtimeMin.flatMap { $0 > 0 ? formatDuration(Double($0 * 60)) : nil }, item.rating.flatMap { $0 > 0 ? String(format: "★ %.1f", $0) : nil }].compactMap { $0 }
        let file = d.files?.first { $0.id == versionId } ?? d.files?.first
        return HStack(spacing: 18) {
            if !parts.isEmpty { Text(parts.joined(separator: " · ")).font(.ui(30)).foregroundStyle(Color.wrenCream.opacity(0.8)) }
            if item.kind == "movie" || item.kind == "show" {
                ForEach((item.genres ?? []).prefix(3), id: \.self) { g in
                    Press(grow: 1.04, name: g, action: { router.push(GenreRoute(genre: g, libraryId: nil)) }) { on in
                        Text(g).font(.ui(27)).foregroundStyle(on ? Color.wrenInk : .wrenCream).padding(.horizontal, 22).padding(.vertical, 8)
                            .background(on ? Color.wrenCream : .wrenCream.opacity(0.1), in: Capsule())
                    }
                }
            }
            ForEach(file?.badges ?? [], id: \.self) { Badge(text: $0) }
        }
        .lineLimit(1)
    }

    @ViewBuilder private func actions(_ d: ItemDetail) -> some View {
        let item = d.item, soon = d.comingSoon == true
        // Whoever may stream can have this looked for again.
        let canLook = state.canStream && d.streaming == true && item.isPlayable
        let target = item.isPlayable ? item : d.nextEpisode ?? (item.kind == "season" ? d.children?.first { !$0.isWatched } : nil)
        let on = listed ?? d.onWatchlist ?? false
        HStack(spacing: 20) {
            if soon {
                PlayButton(word: "", coming: comingDay(d.availableOn) ?? "") {}
            } else if let t = target {
                let word = t.inProgress ? "Resume" : "Play"
                PlayButton(word: item.isPlayable ? word : "\(word) \(t.episodeLabel)", progress: t.inProgress ? t.progress : nil, first: true) { play(t) }
                if t.inProgress { RoundButton(symbol: "arrow.counterclockwise", name: "Start over") { play(t, fromStart: true) } }
            }
            if let t = extras?.trailer {
                // Apple TV has no web browser; the trailer opens in the YouTube app when it's installed.
                RoundButton(symbol: "film", name: "Trailer") {
                    if let u = URL(string: "youtube://watch/\(t.youtubeKey)") { UIApplication.shared.open(u) { ok in if !ok { state.say("Trailers play in the YouTube app. Install it to watch this one.") } } }
                }
            }
            if d.onWatchlist != nil {
                // A title that isn't out has nothing to play, so the remote starts here.
                StartingHere(start: soon) {
                    RoundButton(symbol: on ? "bookmark.fill" : "bookmark", name: on ? "On your watchlist" : "Add to watchlist", on: on) {
                        listed = !on
                        Task {
                            do { try await state.api?.setWatchlist(item.id, !on); state.refreshTick += 1 } catch { listed = on; state.say(error.localizedDescription) }
                        }
                    }
                }
            }
            if !soon {
                RoundButton(symbol: item.isWatched ? "checkmark.circle.fill" : "checkmark", name: item.isWatched ? "Watched" : "Mark as watched", on: item.isWatched) { state.mark(item, watched: !item.isWatched) }
                if !item.isWatched, (item.progress?.position ?? 0) > 0 { RoundButton(symbol: "circle.dashed", name: "Mark as unwatched") { state.mark(item, watched: false) } }
            }
            if state.isAdmin, item.kind == "movie" || item.kind == "show" { RoundButton(symbol: "plus", name: "Add to collection") { state.collecting = item } }
            if soon {
                if canLook { PillButton(looking ? "Checking…" : "Check again", symbol: "arrow.clockwise") { look(d) } }
            } else if item.isPlayable, (d.files?.count ?? 0) > 1 || canLook {
                versions(d, canLook)
            }
        }
    }

    // MARK: Versions

    /// Which file plays, and asking for more of them.
    private func versions(_ d: ItemDetail, _ canLook: Bool) -> some View {
        let files = d.files ?? []
        let name = files.first { $0.id == versionId }.map(versionName) ?? "Auto"
        return MenuButton(name: "Version, \(name)", place: .above, width: 700) { _ in
            VersionRows(files: files, picked: versionId, known: known, looking: looking, look: canLook ? { look(d) } : nil) { versionId = $0 }
        } label: { on in
            HStack(spacing: 16) {
                Text("Version").foregroundStyle(on ? Color.wrenInk.opacity(0.65) : .wrenMuted)
                Text(name).fontWeight(.semibold).lineLimit(1).frame(maxWidth: 360).fixedSize(horizontal: true, vertical: false)
                if looking { WrenSpinner(size: 32) } else { Image(systemName: "chevron.down").font(.ui(24, .bold)).opacity(0.7) }
            }
            .font(.ui(31, .medium)).foregroundStyle(on ? Color.wrenInk : .wrenCream)
            .padding(.leading, 40).padding(.trailing, 32).frame(height: 88)
            .background(on ? Color.white : .wrenCream.opacity(0.12), in: Capsule())
        }
    }

    private func look(_ d: ItemDetail) {
        guard !looking else { return }
        known = Set((d.files ?? []).map(\.id))
        state.findVersions(d.item)
    }

    /// Follows a look for versions until it's over, showing what it finds as it comes.
    private func follow() async {
        guard let api = state.api, let d = detail else { return }
        if known == nil { known = Set((d.files ?? []).map(\.id)) }
        looking = true
        lookNote = "Looking for new versions…"
        var misses = 0
        while !Task.isCancelled {
            try? await Task.sleep(for: .seconds(2))
            guard let v = try? await api.versions(route.id) else {
                misses += 1
                if misses > 5 { break }
                continue
            }
            misses = 0
            if let n = v.versions?.count, n != (detail?.files ?? []).count, var fresh = try? await api.item(route.id) {
                fresh.looking = true
                detail = fresh
            }
            if v.looking != true { break }
        }
        guard !Task.isCancelled else { return }
        let new = (detail?.files ?? []).filter { known?.contains($0.id) == false }.count
        looking = false
        lookNote = new > 0 ? "Found \(new) new version\(new == 1 ? "" : "s")." : "Nothing new was found. You have the best there is right now."
        // Its own task, as the page having what it asked for ends this one.
        Task {
            if let fresh = try? await api.item(route.id) { detail = fresh }
            try? await Task.sleep(for: .seconds(8))
            if !looking { lookNote = nil }
        }
    }

    // MARK: Seasons and what's below

    @ViewBuilder private func seasons(_ d: ItemDetail) -> some View {
        let all = d.children ?? []
        if let at = all.firstIndex(where: { $0.id == seasonId }) {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 16) {
                    SeasonPicker(seasons: all, season: all[at]) { pick($0.id) }
                    if let n = season?.children?.count { Text("\(n) episode\(n == 1 ? "" : "s")").font(.ui(28)).foregroundStyle(Color.wrenMuted) }
                    Spacer()
                    if all.count > 1 {
                        // Still take the remote at either end, so stepping to the last season doesn't throw it elsewhere.
                        RoundButton(symbol: "chevron.left", name: "Previous season", size: 72, above: true) { if at > 0 { pick(all[at - 1].id) } }.opacity(at > 0 ? 1 : 0.4)
                        RoundButton(symbol: "chevron.right", name: "Next season", size: 72, above: true) { if at < all.count - 1 { pick(all[at + 1].id) } }.opacity(at < all.count - 1 ? 1 : 0.4)
                    }
                }
                .padding(.leading, TV.gutter - 18).padding(.trailing, TV.gutter)
                .focusSection()
                if let s = season {
                    EpisodeStrip(episodes: s.children ?? [], upcoming: s.upcoming ?? [], next: d.nextEpisode?.id) { play($0) }.id(s.item.id)
                } else {
                    Loading(top: 0).frame(height: 460)
                }
            }
        }
    }

    @ViewBuilder private func more(_ x: Extras) -> some View {
        if !x.cast.isEmpty { CastShelf(cast: x.cast) }
        if let f = x.franchise, !f.titles.isEmpty { Shelf(title: f.name, subtitle: "\(f.titles.count) films") { ForEach(f.titles.uniqued()) { TitleCard(title: $0) } } }
        let shown = Set((x.franchise?.titles ?? []).map(\.id))
        let like = x.moreLikeThis.uniqued().filter { !shown.contains($0.id) }
        if !like.isEmpty { Shelf(title: "More like this") { ForEach(like) { TitleCard(title: $0) } } }
        if let studios = x.studios, !studios.isEmpty {
            Shelf(title: "Production") {
                ForEach(studios) { s in ArtCard(name: s.name, width: 360, height: 180, action: { router.push(StudioRoute(id: s.id, name: s.name)) }) { StudioLogo(studio: s, width: 360) } }
            }
        }
    }

    // MARK: Loading

    private func load() async {
        guard let api = state.api else { return }
        do {
            let d = try await api.item(route.id)
            detail = d
            listed = nil
            error = nil
            if let v = versionId, d.files?.contains(where: { $0.id == v }) != true { versionId = nil }
            if d.item.kind == "show" {
                let all = d.children ?? []
                let at = all.first { $0.id == seasonId } ?? all.first { $0.id == d.nextEpisode?.parentId } ?? all.first { $0.seasonNumber > 0 } ?? all.first
                if let at { pick(at.id) }
            }
        } catch is CancellationError {
            return
        } catch {
            if detail == nil { self.error = error.localizedDescription }
        }
        if extras == nil, let d = detail, d.item.kind == "movie" || d.item.kind == "show" {
            let late = Task { try? await Task.sleep(for: .seconds(1.2)); extrasIn = true }
            extras = try? await api.extras(route.id)
            late.cancel()
        }
        extrasIn = true
    }

    private func pick(_ id: String) {
        if seasonId != id { season = nil }
        seasonId = id
        Task { if let s = try? await state.api?.item(id), seasonId == id { season = s } }
    }
}

/// Gives the remote to what's inside as it appears, when asked.
private struct StartingHere<Content: View>: View {
    let start: Bool
    @ViewBuilder let content: () -> Content
    @FocusState private var here: Bool

    var body: some View { content().focused($here).onAppear { if start { here = true } } }
}

func versionName(_ f: MediaFileView) -> String {
    f.label ?? [f.badges.first, f.size > 0 ? ByteCountFormatter.string(fromByteCount: f.size, countStyle: .file) : nil].compactMap { $0 }.joined(separator: " · ")
}

/// A title's versions, in a menu.
struct VersionRows: View {
    let files: [MediaFileView]
    let picked: String?
    let known: Set<String>?
    let looking: Bool
    let look: (() -> Void)?
    let pick: (String?) -> Void

    var body: some View {
        MenuRow("Auto", detail: "Picks what plays best on this TV", selected: picked == nil) { pick(nil) }
        ForEach(files) { f in
            MenuRow(versionName(f), detail: f.label == nil ? nil : f.badges.joined(separator: " · "), selected: picked == f.id, isNew: known?.contains(f.id) == false) { pick(f.id) }
        }
        if let look {
            MenuDivider()
            MenuRow(looking ? "Looking…" : "Look for new versions", detail: "If none of these is right, or won’t play", symbol: "arrow.clockwise", spinning: looking, action: look)
        }
    }
}

/// A season's episodes in a row, opened at the one that's next.
private struct EpisodeStrip: View {
    @Environment(Menus.self) private var menus
    @Environment(Router.self) private var router
    let episodes: [Item]
    let upcoming: [UpcomingEpisode]
    let next: String?
    let play: (Item) -> Void

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView(.horizontal) {
                LazyHStack(alignment: .top, spacing: TV.gap) {
                    ForEach(episodes) { e in
                        EpisodeCard(episode: e, tag: e.id == next ? "Next up" : nil, hold: { menus.item(e, at: $0, router: router) }) { play(e) }.id(e.id)
                    }
                    ForEach(upcoming) { UpcomingCard(episode: $0) }
                }
                .padding(.horizontal, TV.gutter).padding(.top, 24).padding(.bottom, 28)
            }
            .scrollClipDisabled()
            .scrollIndicators(.hidden)
            .onAppear { if let next, episodes.firstIndex(where: { $0.id == next }) ?? 0 > 1 { proxy.scrollTo(next, anchor: UnitPoint(x: 0.08, y: 0.5)) } }
        }
        .focusSection()
    }
}

private struct CastShelf: View {
    let cast: [CastMember]
    var body: some View { Shelf(title: "Cast") { ForEach(Array(cast.prefix(30).enumerated()), id: \.offset) { _, c in CastFace(person: c) } } }
}

private struct CastFace: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    let person: CastMember
    @State private var focused = false

    var body: some View {
        let c = person
        VStack(spacing: 2) {
            // Opens their page; without a TMDB id it still takes the remote, so the row scrolls.
            ArtCard(name: [c.name, c.character].compactMap { $0 }.joined(separator: ", "), width: 192, height: 192, radius: 96, onFocus: { focused = $0 }, action: { if let id = c.id { router.push(PersonRoute(id: id, name: c.name)) } }) {
                if c.profilePath != nil { RemoteImage(url: state.api?.imageURL(c.profilePath, size: "w185")) }
                else { Text(c.name.split(separator: " ").prefix(2).compactMap(\.first).map(String.init).joined()).font(.heading(size: 48)).foregroundStyle(Color.wrenMuted) }
            }
            Text(c.name).font(.ui(27, .medium)).foregroundStyle(focused ? Color.wrenEmberText : .wrenCream).padding(.top, 14)
            if let ch = c.character, !ch.isEmpty { Text(ch).font(.ui(25)).foregroundStyle(Color.wrenMuted) }
        }
        .lineLimit(1).frame(width: 224)
    }
}

/// Rotten Tomatoes, IMDb, Metacritic and TMDB scores.
private struct RatingsRow: View {
    let ratings: Ratings

    var body: some View {
        let r = ratings
        HStack(spacing: 16) {
            if let v = r.rottenTomatoes, v > 0 { pill { Circle().fill(v >= 60 ? Color.wrenEmber : .wrenGood).frame(width: 22, height: 22); Text("\(v)%") } }
            if let v = r.imdb, v > 0 {
                pill {
                    Text("IMDb").font(.ui(21, .black)).foregroundStyle(.black).padding(.horizontal, 8).background(Color(red: 0.96, green: 0.77, blue: 0.09), in: RoundedRectangle(cornerRadius: 6))
                    Text(String(format: "%.1f", v))
                    if let n = r.imdbVotes, n > 0 { Text(n >= 1_000_000 ? String(format: "%.1fM", Double(n) / 1e6) : n >= 1000 ? "\(n / 1000)K" : "\(n)").font(.ui(25)).foregroundStyle(Color.wrenMuted) }
                }
            }
            if let v = r.metacritic, v > 0 { pill { Text("MC").font(.ui(21, .black)); Text("\(v)") } }
            if let v = r.tmdb, v > 0 { pill { Text("TMDB").font(.ui(21, .black)).foregroundStyle(Color(red: 0, green: 0.82, blue: 0.85)); Text("\(Int(v * 10))%") } }
        }
    }

    private func pill(@ViewBuilder _ content: () -> some View) -> some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        return HStack(spacing: 12) { content() }.font(.ui(28, .bold)).foregroundStyle(Color.wrenCream)
            .padding(.horizontal, 18).padding(.vertical, 7)
            .background(.white.opacity(0.08), in: shape).overlay(shape.strokeBorder(.white.opacity(0.12), lineWidth: 2))
    }
}

/// What the title's files are. Nothing to press, but the remote has to be
/// able to get here to read it.
private struct FileSection: View {
    @Environment(AppState.self) private var state
    let files: [MediaFileView]
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            HStack(alignment: .firstTextBaseline, spacing: 18) {
                Text("Media").font(.heading(size: 38))
                if let n = files.first?.info?.chapters?.count, n > 0 { Text("\(n) chapters").font(.ui(28)).foregroundStyle(Color.wrenMuted) }
            }
            ForEach(files) { f in
                VStack(alignment: .leading, spacing: 2) {
                    Text(f.fileName.isEmpty ? f.label ?? "Stream" : f.fileName).font(.ui(28, .medium)).lineLimit(1)
                    Text(line(f)).font(.ui(25)).foregroundStyle(Color.wrenMuted).lineLimit(1)
                }
            }
        }
        .foregroundStyle(Color.wrenCream).opacity(focused ? 1 : 0.85)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(28)
        .background(Color.wrenCream.opacity(focused ? 0.08 : 0), in: RoundedRectangle(cornerRadius: 24, style: .continuous))
        .padding(.horizontal, TV.gutter - 28)
        .focusable().focused($focused)
    }

    private func line(_ f: MediaFileView) -> String {
        var parts: [String] = []
        if let v = f.info?.video?.first { parts.append(["\(v.codec.uppercased()) \(v.width ?? 0)×\(v.height ?? 0)", v.hdr].compactMap { $0 }.joined(separator: " ")) }
        if let a = f.info?.audio?.first(where: { $0.default == true }) ?? f.info?.audio?.first { parts.append(a.codecLabel) }
        if f.size > 0 { parts.append(ByteCountFormatter.string(fromByteCount: f.size, countStyle: .file)) }
        if f.streamId != nil, state.isAdmin { parts.append(f.release.map { "Stream · \($0)" } ?? "Stream") }
        return parts.joined(separator: "   ")
    }
}
