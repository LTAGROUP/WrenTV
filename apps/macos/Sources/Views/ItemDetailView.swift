import SwiftUI

/// A movie, show, season or episode, filling the window.
struct ItemDetailView: View {
    @Environment(AppState.self) private var state
    let itemId: String
    var seed: Item?

    @State private var detail: ItemDetail?
    @State private var seasonId: String?
    @State private var episodes: [Item]?
    @State private var upcoming: [UpcomingEpisode] = []
    @State private var error: String?
    @State private var extras: Extras?
    @State private var extrasLoaded = false
    @State private var showTrailer = false
    /// The file to play; nil lets the server pick the best fit.
    @State private var versionId: String?
    /// The versions there were before the last look, so new ones say so.
    @State private var known: Set<String>?
    @State private var looking = false
    @State private var lookNote: String?
    @State private var height: CGFloat = 800

    private var item: Item? { detail?.item ?? seed }
    /// Whoever may stream can have this looked for again.
    private var canLook: Bool { state.canStream && detail?.streaming == true && item?.isPlayable == true }

    var body: some View {
        ScrollView {
            if let item {
                VStack(alignment: .leading, spacing: 0) {
                    hero(item)
                    VStack(alignment: .leading, spacing: 34) {
                        if item.kind == "show", let seasons = detail?.children, !seasons.isEmpty {
                            seasonSection(seasons).rise(6)
                        } else if item.kind == "season" {
                            strip(detail?.children, upcoming: detail?.upcoming ?? [])
                        }
                        more(item)
                        if let files = detail?.files, !files.isEmpty { fileSection(files).padding(.horizontal, pageGutter) }
                    }
                    .padding(.top, 18)
                    .padding(.bottom, 48)
                }
            } else if let error {
                ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error)).padding(.top, 200)
            }
        }
        .pageScroll(artwork: true)
        .onGeometryChange(for: CGFloat.self, of: \.size.height) { height = $0 }
        .task(id: "\(itemId)|\(state.refreshTick)") { await load() }
        .task(id: detail?.looking) { await watchLook() }
        .sheet(isPresented: $showTrailer) {
            if let t = extras?.trailer { TrailerSheet(trailer: t, title: item?.title ?? "") }
        }
        .task(id: itemId) {
            extras = try? await state.api?.extras(itemId)
            extrasLoaded = true
        }
    }

    // MARK: Hero

    private func hero(_ item: Item) -> some View {
        let art = item.backdropPath ?? detail?.show?.backdropPath ?? item.stillPath
        return VStack(alignment: .leading, spacing: 0) {
            titleBlock(item).rise(0)
            meta(item).padding(.top, 14).rise(1)
            if let r = extras?.ratings, item.kind == "movie" || item.kind == "show" { RatingsRow(ratings: r).padding(.top, 10).transition(.opacity) }
            if let tagline = item.tagline, !tagline.isEmpty {
                Text(tagline).font(.system(size: 16)).italic().foregroundStyle(Color.wrenMuted).padding(.top, 10).rise(2)
            }
            if let overview = item.overview, !overview.isEmpty {
                Text(overview).font(.system(size: 15)).lineSpacing(4).lineLimit(4).foregroundStyle(Color.wrenCream.opacity(0.9))
                    .fixedSize(horizontal: false, vertical: true)
                    .help(overview)
                    .padding(.top, 8).rise(3)
            }
            actions(item).padding(.top, 20).rise(4)
            if let note { Text(note).font(.system(size: 13)).foregroundStyle(Color.wrenMuted).padding(.top, 10).rise(5) }
        }
        .frame(maxWidth: 700, alignment: .leading)
        .shadow(color: .black.opacity(0.35), radius: 10)
        .padding(.horizontal, pageGutter)
        .padding(.top, 130)
        .padding(.bottom, 24)
        .frame(maxWidth: .infinity, minHeight: max(420, min(620, height * 0.78)), alignment: .bottomLeading)
        .contentShape(Rectangle())
        .rightClickMenu { ItemContextMenu(item: item, onWatchlist: detail?.onWatchlist == true, isOpen: true) }
        .background {
            DriftingArt(url: state.api?.imageURL(art, size: "w1280"))
                .id(art)
                .overlay {
                    LinearGradient(stops: [.init(color: .wrenBackground.opacity(0.9), location: 0), .init(color: .wrenBackground.opacity(0.55), location: 0.38),
                                           .init(color: .wrenBackground.opacity(0), location: 0.72)], startPoint: .leading, endPoint: .trailing)
                }
                // Fades out under the first row rather than stopping above it.
                .mask {
                    LinearGradient(stops: [.init(color: .black, location: 0.38), .init(color: .black.opacity(0.72), location: 0.58),
                                           .init(color: .black.opacity(0.28), location: 0.8), .init(color: .clear, location: 1)], startPoint: .top, endPoint: .bottom)
                }
                .padding(.bottom, -130)
                .allowsHitTesting(false)
        }
        .zIndex(1)
        .animation(.easeOut(duration: 0.3), value: extrasLoaded)
    }

    /// A line under the buttons: why there's nothing to play yet, or what
    /// looking again came to.
    private var note: String? {
        if let lookNote { return lookNote }
        if detail?.comingSoon == true {
            return "This isn’t out to watch at home yet. Add it to your watchlist to find it when it is."
        }
        return nil
    }

    @ViewBuilder
    private func titleBlock(_ item: Item) -> some View {
        let logo = item.logoPath ?? detail?.show?.logoPath
        if item.kind == "episode" || item.kind == "season" {
            VStack(alignment: .leading, spacing: 10) {
                if let show = detail?.show {
                    NavigationLink(value: show) {
                        if let logo {
                            RemoteImage(url: state.api?.imageURL(logo, size: "w500"), contentMode: .fit)
                                .frame(maxWidth: 240, maxHeight: 72, alignment: .bottomLeading).fixedSize(horizontal: false, vertical: true)
                        } else {
                            Text(show.title).font(.heading(size: 20)).foregroundStyle(Color.wrenMuted)
                        }
                    }
                    .buttonStyle(PlainPress())
                    .accessibilityLabel(show.title)
                }
                Text(item.kind == "episode" ? "\(item.episodeLabel) · \(item.title)" : item.displayTitle).font(.heading(size: 34)).lineLimit(2)
            }
        } else if let logo {
            RemoteImage(url: state.api?.imageURL(logo, size: "w500"), contentMode: .fit)
                .frame(maxWidth: 420, maxHeight: 150, alignment: .bottomLeading)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityLabel(item.title)
        } else {
            Text(item.title).font(.heading(size: 42)).lineLimit(3)
        }
    }

    private func meta(_ item: Item) -> some View {
        var parts: [String] = []
        if let y = item.year { parts.append(String(y)) }
        if let c = item.contentRating, !c.isEmpty { parts.append(c) }
        if let r = item.runtimeMin, r > 0 { parts.append(formatDuration(Double(r * 60))) }
        if let r = item.rating, r > 0 { parts.append(String(format: "★ %.1f", r)) }
        let genres = item.kind == "movie" || item.kind == "show" ? Array((item.genres ?? []).prefix(3)) : []
        let file = detail?.files?.first { $0.id == versionId } ?? detail?.files?.first
        return HStack(spacing: 10) {
            if !parts.isEmpty { Text(parts.joined(separator: " · ")).font(.system(size: 14)).foregroundStyle(Color.wrenCream.opacity(0.8)) }
            ForEach(genres, id: \.self) { g in
                NavigationLink(value: GenreRoute(genre: g)) {
                    Text(g).font(.system(size: 12.5)).padding(.horizontal, 10).padding(.vertical, 4)
                        .background(Color.wrenCream.opacity(0.1), in: Capsule())
                }
                .buttonStyle(PlainPress())
                .help("More \(g)")
            }
            ForEach(file?.badges ?? [], id: \.self) { Badge(text: $0) }
        }
        .lineLimit(1)
        .fixedSize()
    }

    private func actions(_ item: Item) -> some View {
        HStack(spacing: 10) {
            if detail?.comingSoon == true {
                ComingPill(day: comingDay(detail?.availableOn) ?? "")
            } else if item.isPlayable {
                playButton(item, word: item.inProgress ? "Resume" : "Play")
                if item.inProgress { RoundButton("arrow.counterclockwise", "Start over") { play(item, fromStart: true) } }
            } else if let next = detail?.nextEpisode {
                playButton(next, word: "\(next.inProgress ? "Resume" : "Play") \(next.episodeLabel)")
            }
            if let t = extras?.trailer { RoundButton("film", t.name.isEmpty ? "Trailer" : "Trailer: \(t.name)") { showTrailer = true } }
            if let listed = detail?.onWatchlist { WatchlistButton(item: item, listed: listed) }
            if detail?.comingSoon != true {
                RoundButton(item.isWatched ? "checkmark.circle.fill" : "checkmark", item.isWatched ? "Watched" : "Mark as watched", on: item.isWatched) {
                    Task {
                        try? await state.api?.setWatched(item.id, !item.isWatched)
                        await load()
                        state.refreshTick += 1
                    }
                }
                if item.isPlayable, detail?.canDownload == true, !(detail?.files ?? []).isEmpty || detail?.streaming == true {
                    DownloadButton(item: item, show: detail?.show, fileId: versionId)
                }
            }
            if state.isAdmin, item.kind == "movie" || item.kind == "show" { RoundButton("plus", "Add to collection") { state.collecting = item } }
            if detail?.comingSoon == true {
                if canLook {
                    Button { look() } label: { Label(looking ? "Checking…" : "Check again", systemImage: "arrow.clockwise") }
                        .buttonStyle(.glassCapsule).disabled(looking)
                }
            } else if item.isPlayable, (detail?.files?.count ?? 0) > 1 || canLook {
                versions
            }
        }
        .fixedSize()
    }

    private func playButton(_ i: Item, word: String) -> some View {
        Button { play(i) } label: {
            HStack(spacing: 9) {
                Image(systemName: "play.fill")
                Text(word)
                if i.inProgress, let p = i.progress, let left = timeLeft(p) { ResumeBar(fraction: p.fraction, left: left) }
            }
        }
        .buttonStyle(.primaryCapsule)
        .keyboardShortcut(.defaultAction)
    }

    // MARK: Versions

    private var versions: some View {
        let files = detail?.files ?? []
        let picked = files.first { $0.id == versionId }
        return MenuButton(id: "version", minWidth: 300, style: { _ in GlassCapsuleStyle() }) {
            // Drawn from the page's own state, so it fills in while it's open.
            VersionMenu(files: Binding(get: { detail?.files ?? [] }, set: { _ in }), picked: $versionId, looking: $looking,
                        known: known, name: versionName, look: canLook ? look : nil)
        } label: {
            HStack(spacing: 8) {
                Text("Version").foregroundStyle(Color.wrenMuted)
                Text(picked.map(versionName) ?? "Auto").lineLimit(1).frame(maxWidth: 200).fixedSize()
                if looking { ProgressView().controlSize(.mini) } else { Image(systemName: "chevron.down").font(.system(size: 10, weight: .bold)).opacity(0.6) }
            }
        }
    }

    private func versionName(_ f: MediaFileView) -> String {
        f.label ?? [f.badges.first, f.size > 0 ? ByteCountFormatter.string(fromByteCount: f.size, countStyle: .file) : nil].compactMap { $0 }.joined(separator: " · ")
    }

    /// Asks for more versions, for when none is right or something's wrong.
    private func look() {
        guard !looking else { return }
        known = Set((detail?.files ?? []).map(\.id))
        looking = true
        lookNote = "Looking for new versions…"
        Task {
            do {
                _ = try await state.api?.findVersions(itemId)
                detail?.looking = true
            } catch {
                looking = false
                lookNote = error.localizedDescription
            }
        }
    }

    /// Follows a look until it's over, showing what it finds as it comes.
    private func watchLook() async {
        guard detail?.looking == true, let api = state.api else { return }
        if known == nil { known = Set((detail?.files ?? []).map(\.id)) }
        looking = true
        lookNote = "Looking for new versions…"
        var misses = 0
        while !Task.isCancelled {
            try? await Task.sleep(for: .seconds(2))
            guard let v = try? await api.versions(itemId) else {
                misses += 1
                if misses > 5 { break }
                continue
            }
            misses = 0
            if (v.versions?.count ?? 0) != (detail?.files?.count ?? 0), let d = try? await api.item(itemId) {
                var d = d
                d.looking = true
                detail = d
            }
            if v.looking != true { break }
        }
        guard !Task.isCancelled else { return }
        let new = (detail?.files ?? []).filter { known?.contains($0.id) == false }.count
        looking = false
        lookNote = new > 0 ? "Found \(new) new version\(new == 1 ? "" : "s")." : "Nothing new was found. You have the best there is right now."
        await load()
        try? await Task.sleep(for: .seconds(8))
        lookNote = nil
    }

    // MARK: Cast and more like this

    @ViewBuilder
    private func more(_ item: Item) -> some View {
        if item.kind == "movie" || item.kind == "show" {
            if let ex = extras {
                if !ex.cast.isEmpty { CastShelf(cast: ex.cast) }
                if let f = ex.franchise, !f.titles.isEmpty {
                    Shelf(title: f.name, subtitle: "\(f.titles.count) films") { ForEach(f.titles.uniqued()) { TitleCard(title: $0) } }
                }
                let shown = Set((ex.franchise?.titles ?? []).map(\.id))
                let like = ex.moreLikeThis.uniqued().filter { !shown.contains($0.id) }
                if !like.isEmpty { Shelf(title: "More like this") { ForEach(like) { TitleCard(title: $0) } } }
                if let studios = ex.studios, !studios.isEmpty { StudioTiles(studios: studios) }
                if !ex.omdb && state.isAdmin {
                    Text("Add an OMDb key in the server’s web console to show Rotten Tomatoes and IMDb ratings.")
                        .font(.system(size: 12.5)).foregroundStyle(Color.wrenMuted).padding(.horizontal, pageGutter)
                }
            } else if !extrasLoaded {
                SkeletonShelf(title: "More like this")
            }
        }
    }

    // MARK: Seasons and episodes

    private func seasonSection(_ seasons: [Item]) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            SeasonBar(seasons: seasons, seasonId: $seasonId, count: episodes?.count) {
                if detail?.canDownload == true, let eps = episodes, !eps.isEmpty {
                    let missing = eps.filter { state.downloads.item($0.id) == nil }
                    RoundButton(missing.isEmpty ? "checkmark" : "arrow.down.to.line", missing.isEmpty ? "Season downloaded" : "Download season", size: 34) {
                        for e in missing { state.downloads.add(e, show: detail?.item, server: state.server?.name ?? "") }
                        state.say("Downloading \(missing.count) episode\(missing.count == 1 ? "" : "s")")
                    }
                    .disabled(missing.isEmpty)
                }
            }
            .padding(.horizontal, pageGutter)
            strip(episodes, upcoming: upcoming)
        }
        .task(id: "\(seasonId ?? "")|\(state.refreshTick)") {
            guard let target = seasons.first(where: { $0.id == seasonId }) ?? defaultSeason(seasons) else { return }
            if seasonId == nil { seasonId = target.id; return }
            if episodes?.first?.parentId != target.id { episodes = nil; upcoming = [] }
            if let d = try? await state.api?.item(target.id), !Task.isCancelled {
                episodes = d.children ?? []
                upcoming = d.upcoming ?? []
            }
        }
    }

    /// The season of the next episode to watch, else the first regular one.
    private func defaultSeason(_ seasons: [Item]) -> Item? {
        if let next = detail?.nextEpisode, let s = seasons.first(where: { $0.id == next.parentId }) { return s }
        return seasons.first { $0.seasonNumber > 0 } ?? seasons.first
    }

    private func strip(_ eps: [Item]?, upcoming: [UpcomingEpisode]) -> some View {
        EpisodeStrip(episodes: eps, upcoming: upcoming, current: detail?.nextEpisode?.id, label: "Next up") { play($0) } menu: { ItemContextMenu(item: $0) }
            .id(seasonId ?? itemId)
    }

    // MARK: Files

    private func fileSection(_ files: [MediaFileView]) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .firstTextBaseline, spacing: 9) {
                Text("Media").font(.heading(size: 18))
                if let n = files.first?.info?.chapters?.count, n > 0 { Text("\(n) chapters").font(.system(size: 13)).foregroundStyle(Color.wrenMuted) }
            }
            ForEach(files) { f in
                VStack(alignment: .leading, spacing: 4) {
                    Text(f.fileName).font(.system(size: 13, design: .monospaced)).lineLimit(1).truncationMode(.middle).textSelection(.enabled)
                    HStack(spacing: 14) {
                        if let v = f.info?.video?.first {
                            Label("\(v.codec.uppercased()) \(v.width ?? 0)×\(v.height ?? 0)\(v.hdr.map { " \($0)" } ?? "")\(v.dvProfile.map { " P\($0)" } ?? "")", systemImage: "film")
                        }
                        if let a = f.info?.audio?.first(where: { $0.default }) ?? f.info?.audio?.first { Label(a.codecLabel, systemImage: "speaker.wave.3") }
                        if f.size > 0 { Label(ByteCountFormatter.string(fromByteCount: f.size, countStyle: .file), systemImage: "internaldrive") }
                        if f.streamId != nil, state.isAdmin {
                            Label(f.release.map { "Stream · \($0)" } ?? "Stream", systemImage: "dot.radiowaves.left.and.right").lineLimit(1)
                        }
                    }
                    .font(.system(size: 12)).foregroundStyle(Color.wrenMuted)
                }
            }
        }
    }

    // MARK: Actions

    private func load() async {
        do {
            let d = try await state.api?.item(itemId)
            guard !Task.isCancelled else { return }
            detail = d
            error = nil
            if let v = versionId, d?.files?.contains(where: { $0.id == v }) == false { versionId = nil }
        } catch is CancellationError {
        } catch {
            if detail == nil { self.error = error.localizedDescription }
        }
    }

    private func play(_ i: Item, fromStart: Bool = false) {
        state.play(i, show: detail?.show?.title ?? (item?.kind == "show" ? item?.title : nil), fromStart: fromStart, fileId: i.id == itemId ? versionId : nil)
    }
}

private struct VersionMenu: View {
    @Binding var files: [MediaFileView]
    @Binding var picked: String?
    @Binding var looking: Bool
    let known: Set<String>?
    let name: (MediaFileView) -> String
    let look: (() -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            MenuRow("Auto", detail: "Picks what plays best on this Mac", selected: picked == nil) { picked = nil }
            ForEach(files) { f in
                MenuRow(name(f), detail: f.label == nil ? nil : f.badges.joined(separator: " · "), selected: picked == f.id,
                        isNew: known.map { !$0.contains(f.id) } ?? false) { picked = f.id }
            }
            if let look {
                MenuDivider()
                MenuRow(looking ? "Looking…" : "Look for new versions", detail: "If none of these is right, or won’t play",
                        symbol: "arrow.clockwise", spinning: looking, keepsOpen: true) { look() }
            }
        }
    }
}
