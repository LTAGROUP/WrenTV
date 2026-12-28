import SwiftUI

/// A movie, show, season or episode.
struct ItemDetailView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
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
    @State private var showVersions = false
    @State private var showFiles = false
    @State private var wholeOverview = false
    /// The file to play; nil lets the server pick the best fit.
    @State private var versionId: String?
    /// The versions there were before the last look, so new ones say so.
    @State private var known: Set<String>?
    @State private var looking = false
    @State private var lookNote: String?

    private var item: Item? { detail?.item ?? seed }
    private var coming: Bool { detail?.comingSoon == true }
    /// Whoever may stream can have this looked for again.
    private var canLook: Bool { state.canStream && detail?.streaming == true && item?.isPlayable == true }
    private var hasVersions: Bool { !coming && item?.isPlayable == true && ((detail?.files?.count ?? 0) > 1 || canLook) }

    var body: some View {
        ScrollView {
            if let item {
                VStack(alignment: .leading, spacing: 0) {
                    hero(item)
                    VStack(alignment: .leading, spacing: 28) {
                        if m.compact { versionRow }
                        if item.kind == "show", let seasons = detail?.children, !seasons.isEmpty {
                            seasonSection(seasons)
                        } else if item.kind == "season" {
                            episodeList(detail?.children, upcoming: detail?.upcoming ?? [])
                        }
                        more(item)
                    }
                    .padding(.top, 14)
                    .padding(.bottom, 32)
                }
            } else if let error {
                ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error)).padding(.top, 200)
            } else {
                WrenSpinner().frame(maxWidth: .infinity).padding(.top, 300)
            }
        }
        .ignoresSafeArea(edges: .top)
        .artworkPage()
        // The name is on the page already.
        .navigationTitle("")
        .navigationBarTitleDisplayMode(.inline)
        .toolbarBackground(.hidden, for: .navigationBar)
        .task(id: "\(itemId)|\(state.refreshTick)") { await load() }
        .task(id: detail?.looking) { await watchLook() }
        .task(id: itemId) {
            extras = try? await state.api?.extras(itemId)
            withAnimation(.easeOut(duration: 0.3)) { extrasLoaded = true }
        }
        .sheet(isPresented: $showTrailer) {
            if let t = extras?.trailer { TrailerSheet(trailer: t, title: item?.title ?? "") }
        }
        .sheet(isPresented: $showVersions) {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    Text("Version").font(.heading(.title3)).padding(.horizontal, 10).padding(.top, 22).padding(.bottom, 8)
                    versionMenu
                }
                .padding(.horizontal, 14).padding(.bottom, 20)
            }
            .scrollBounceBehavior(.basedOnSize)
            .foregroundStyle(Color.wrenCream)
            .environment(\.closeMenu) { showVersions = false }
            .presentationDetents([.medium, .large])
            .presentationDragIndicator(.visible)
            .presentationBackground(menuGround)
        }
        .sheet(isPresented: $showFiles) { FileDetails(files: detail?.files ?? []) }
    }

    // MARK: Top

    private func hero(_ item: Item) -> some View {
        HeroBox(backdrop: item.backdropPath ?? detail?.show?.backdropPath ?? item.stillPath, tall: true) {
            titleBlock(item)
            Text(meta(item)).font(.subheadline).foregroundStyle(Color.wrenCream.opacity(0.88)).lineLimit(1).minimumScaleFactor(0.8).padding(.top, 12)
            if m.compact {
                mainButton(item).padding(.top, 14)
                actions(item).padding(.top, 14)
                words(item)
                ratings(item).padding(.top, 14)
                genres(item).padding(.top, 14)
            } else {
                genres(item).padding(.top, 12)
                if let tagline = item.tagline, !tagline.isEmpty {
                    Text(tagline).font(.callout).italic().foregroundStyle(Color.wrenMuted).padding(.top, 12)
                }
                words(item)
                // Beside each other where they fit: an iPad window can be narrow.
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 10) { mainButton(item); actions(item); versionButton }
                    VStack(alignment: .leading, spacing: 12) {
                        HStack(spacing: 10) { mainButton(item); actions(item) }
                        versionButton
                    }
                    VStack(alignment: .leading, spacing: 12) { mainButton(item); actions(item); versionButton }
                }
                .fixedSize(horizontal: false, vertical: true)
                .padding(.top, 18)
                ratings(item).padding(.top, 14)
            }
            if let note { Text(note).font(.footnote).foregroundStyle(Color.wrenMuted).fixedSize(horizontal: false, vertical: true).padding(.top, 12) }
        }
    }

    /// Why there's nothing to play yet, or what looking again came to.
    private var note: String? {
        if let lookNote { return lookNote }
        return coming && !looking ? "This isn’t out to watch at home yet. Add it to your watchlist to find it when it is." : nil
    }

    @ViewBuilder
    private func titleBlock(_ item: Item) -> some View {
        let logo = item.logoPath ?? detail?.show?.logoPath
        if item.kind == "episode" || item.kind == "season" {
            if let show = detail?.show {
                NavigationLink(value: show) {
                    TitleMark(title: show.title, logo: logo, small: true)
                }
                .buttonStyle(PlainPress())
                .accessibilityLabel(show.title)
                .padding(.bottom, 10)
            }
            Text(item.kind == "episode" ? "\(item.episodeLabel) · \(item.title)" : item.displayTitle)
                .font(.heading(size: m.compact ? 27 : 34)).lineLimit(3)
        } else {
            TitleMark(title: item.title, logo: logo)
        }
    }

    private func meta(_ item: Item) -> String {
        var parts: [String] = []
        if let y = item.year { parts.append(String(y)) }
        if let c = item.contentRating, !c.isEmpty { parts.append(c) }
        if item.kind == "show" {
            let n = (detail?.children ?? []).filter { $0.seasonNumber > 0 }.count
            if n > 0 { parts.append("\(n) season\(n == 1 ? "" : "s")") }
        } else if let r = item.runtimeMin, r > 0 { parts.append(formatDuration(Double(r * 60))) }
        if let r = item.rating, r > 0 { parts.append(String(format: "★ %.1f", r)) }
        return parts.joined(separator: " · ")
    }

    @ViewBuilder
    private func words(_ item: Item) -> some View {
        if let o = item.overview, !o.isEmpty {
            Text(o).font(.subheadline).lineSpacing(2).foregroundStyle(Color.wrenCream.opacity(0.88))
                .lineLimit(wholeOverview ? nil : m.compact ? 3 : 4)
                .fixedSize(horizontal: false, vertical: true)
                .contentShape(Rectangle())
                .onTapGesture { withAnimation(.wren()) { wholeOverview.toggle() } }
                .accessibilityHint(wholeOverview ? "Shows less" : "Shows it all")
                .padding(.top, 14)
        }
    }

    @ViewBuilder
    private func genres(_ item: Item) -> some View {
        let list = item.kind == "movie" || item.kind == "show" ? Array((item.genres ?? []).prefix(3)) : []
        if !list.isEmpty {
            HStack(spacing: 7) {
                ForEach(list, id: \.self) { g in
                    NavigationLink(value: GenreRoute(genre: g)) {
                        Text(g).font(.footnote.weight(.medium)).lineLimit(1).padding(.horizontal, 12).frame(minHeight: 30)
                            .background(Color.wrenCream.opacity(0.11), in: Capsule())
                    }
                    .buttonStyle(PlainPress())
                }
            }
        }
    }

    @ViewBuilder
    private func ratings(_ item: Item) -> some View {
        if let r = extras?.ratings, item.kind == "movie" || item.kind == "show" { RatingsRow(ratings: r) }
    }

    // MARK: Buttons

    @ViewBuilder
    private func mainButton(_ item: Item) -> some View {
        if coming {
            ComingPill(day: comingDay(detail?.availableOn) ?? "", wide: m.compact)
        } else if item.isPlayable {
            playButton(item, word: item.inProgress ? "Resume" : "Play")
        } else if let next = detail?.nextEpisode {
            playButton(next, word: "\(next.inProgress ? "Resume" : "Play") \(next.episodeLabel)")
        }
    }

    private func playButton(_ i: Item, word: String) -> some View {
        Button { play(i) } label: {
            HStack(spacing: 9) {
                Image(systemName: "play.fill")
                Text(word)
                if i.inProgress, let left = i.progress.flatMap(timeLeft) { TimeLeftNote(left) }
            }
        }
        .buttonStyle(PrimaryCapsuleStyle(wide: m.compact))
    }

    private func actions(_ item: Item) -> some View {
        HStack(alignment: .top, spacing: m.compact ? 0 : 10) {
            if let listed = detail?.onWatchlist { WatchlistButton(item: item, listed: listed).actionCell() }
            if !coming, detail != nil {
                ActionButton(symbol: "checkmark", name: item.isWatched ? "Mark as unwatched" : "Mark as watched", caption: "Watched", on: item.isWatched) { setWatched(!item.isWatched) }
                    .actionCell()
            }
            if extras?.trailer != nil {
                ActionButton(symbol: "play.rectangle", name: "Trailer", caption: "Trailer") { showTrailer = true }.actionCell()
            }
            if !coming, item.isPlayable, detail?.canDownload == true, !(detail?.files ?? []).isEmpty || detail?.streaming == true {
                DownloadButton(item: item, show: detail?.show, fileId: versionId).actionCell()
            }
            moreButton(item).actionCell()
        }
        .fixedSize(horizontal: !m.compact, vertical: true)
    }

    @ViewBuilder
    private func moreButton(_ item: Item) -> some View {
        // A show's Play is for its next episode.
        let from = item.isPlayable ? item : detail?.nextEpisode
        let restart = !coming && from?.inProgress == true
        let collect = state.isAdmin && (item.kind == "movie" || item.kind == "show")
        let files = !(detail?.files ?? []).isEmpty
        if restart || collect || canLook || files {
            ActionCaption("More") {
                MenuButton(width: 270, style: { RoundStyle(size: 46, on: $0) }) {
                    if restart, let from { MenuRow("Start over", symbol: "arrow.counterclockwise") { play(from, fromStart: true) } }
                    if collect { MenuRow("Add to collection…", symbol: "plus") { state.collecting = item } }
                    if canLook { MenuRow(looking ? "Looking for versions…" : "Look for new versions", symbol: "arrow.clockwise", spinning: looking) { look() } }
                    if files { MenuRow("File details", symbol: "doc") { showFiles = true } }
                } label: {
                    Image(systemName: "ellipsis")
                }
                .accessibilityLabel("More")
            }
        }
    }

    private func setWatched(_ on: Bool) {
        Task {
            do {
                try await state.api?.setWatched(itemId, on)
                state.say(on ? "Marked as watched" : "Marked as unwatched")
                state.refreshTick += 1
            } catch { state.say(error.localizedDescription) }
        }
    }

    // MARK: Versions

    private var picked: MediaFileView? { detail?.files?.first { $0.id == versionId } }

    @ViewBuilder
    private var versionRow: some View {
        if coming, canLook {
            row(symbol: "arrow.clockwise", title: looking ? "Checking…" : "Check again", detail: "See if it’s out to watch at home", chevron: false) { look() }.disabled(looking)
        } else if hasVersions {
            row(symbol: "square.stack", title: "Version", detail: picked?.shortName ?? "Auto · picks what plays best on this \(UIDevice.current.model)", chevron: true) { showVersions = true }
        }
    }

    private func row(symbol: String, title: String, detail: String, chevron: Bool, act: @escaping () -> Void) -> some View {
        Button(action: act) {
            HStack(spacing: 13) {
                if looking { ProgressView().controlSize(.small).frame(width: 24) } else { Image(systemName: symbol).font(.system(size: 17, weight: .medium)).frame(width: 24) }
                VStack(alignment: .leading, spacing: 1) {
                    Text(title).font(.subheadline.weight(.semibold))
                    Text(detail).font(.footnote).foregroundStyle(Color.wrenMuted).lineLimit(1)
                }
                Spacer(minLength: 4)
                if chevron { Image(systemName: "chevron.down").font(.footnote.weight(.bold)).foregroundStyle(Color.wrenMuted) }
            }
            .padding(.horizontal, 14).padding(.vertical, 11)
            .background(Color.wrenPanel, in: RoundedRectangle(cornerRadius: 14))
            .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(.white.opacity(0.06)))
            .contentShape(Rectangle())
        }
        .buttonStyle(PlainPress())
        .padding(.horizontal, m.gutter)
    }

    @ViewBuilder
    private var versionButton: some View {
        if coming, canLook {
            Button { look() } label: { Label(looking ? "Checking…" : "Check again", systemImage: "arrow.clockwise") }.buttonStyle(.glassCapsule).disabled(looking)
        } else if hasVersions {
            MenuButton(width: 340, style: { _ in GlassCapsuleStyle() }) { versionMenu } label: {
                HStack(spacing: 8) {
                    Text("Version")
                    Text(picked?.shortName ?? "Auto").font(.footnote).foregroundStyle(Color.wrenMuted).frame(maxWidth: 180).fixedSize()
                    if looking { ProgressView().controlSize(.mini) } else { Image(systemName: "chevron.down").font(.caption2.bold()).foregroundStyle(Color.wrenMuted) }
                }
            }
        }
    }

    @ViewBuilder
    private var versionMenu: some View {
        MenuRow("Auto", detail: "Picks what plays best on this \(UIDevice.current.model)", selected: versionId == nil) { versionId = nil }
        MenuDivider()
        ForEach(detail?.files ?? []) { f in
            MenuRow(f.shortName, detail: f.shortDetail, selected: versionId == f.id, isNew: known.map { !$0.contains(f.id) } ?? false) { versionId = f.id }
        }
        if canLook {
            MenuDivider()
            MenuRow(looking ? "Looking…" : "Look for new versions", detail: "If none of these is right, or won’t play",
                    symbol: "arrow.clockwise", spinning: looking, keepsOpen: true) { look() }
        }
    }

    /// Asks for more versions, for when none is right or something's wrong.
    private func look() {
        guard !looking else { return }
        known = Set((detail?.files ?? []).map(\.id))
        looking = true
        lookNote = coming ? "Checking…" : "Looking for new versions…"
        Task {
            do {
                _ = try await state.api?.findVersions(itemId)
                detail?.looking = true
            } catch {
                looking = false
                lookNote = (error as? WrenTVError)?.status == 404 ? "Your Wren TV server needs an update for this" : error.localizedDescription
            }
        }
    }

    /// Follows a look until it's over, showing what it finds as it comes.
    private func watchLook() async {
        guard detail?.looking == true, let api = state.api else { return }
        // The server looks by itself the first time a title is opened, which
        // nobody asked to hear about.
        let asked = known != nil
        looking = true
        if asked { lookNote = coming ? "Checking…" : "Looking for new versions…" }
        var misses = 0
        while !Task.isCancelled {
            try? await Task.sleep(for: .seconds(2))
            guard let v = try? await api.versions(itemId) else {
                misses += 1
                if misses > 5 { break }
                continue
            }
            misses = 0
            if (v.versions?.count ?? 0) != (detail?.files?.count ?? 0), var d = try? await api.item(itemId) {
                d.looking = true
                detail = d
            }
            if v.looking != true { break }
        }
        guard !Task.isCancelled else { return }
        let new = (detail?.files ?? []).filter { known?.contains($0.id) == false }.count
        looking = false
        guard asked else { return await load() }
        lookNote = new > 0 ? "Found \(new) new version\(new == 1 ? "" : "s")." : coming ? "It isn’t out to watch at home yet." : "Nothing new was found. You have the best there is right now."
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
            } else if !extrasLoaded {
                SkeletonShelf(title: "More like this")
            }
        }
    }

    // MARK: Seasons and episodes

    private func seasonSection(_ seasons: [Item]) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            SeasonBar(seasons: seasons, seasonId: $seasonId, count: episodes?.count) {
                if detail?.canDownload == true, let eps = episodes, !eps.isEmpty {
                    let missing = eps.filter { state.downloads.item($0.id) == nil }
                    RoundButton(missing.isEmpty ? "checkmark" : "arrow.down.to.line", missing.isEmpty ? "Season downloaded" : "Download season", size: 38) {
                        for e in missing { state.downloads.add(e, show: detail?.item, server: state.server?.name ?? "") }
                        state.say("Downloading \(missing.count) episode\(missing.count == 1 ? "" : "s")")
                    }
                    .disabled(missing.isEmpty)
                }
            }
            .padding(.horizontal, m.gutter)
            episodeList(episodes, upcoming: upcoming)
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

    @ViewBuilder
    private func episodeList(_ eps: [Item]?, upcoming: [UpcomingEpisode]) -> some View {
        let next = detail?.nextEpisode?.id
        if m.compact {
            VStack(alignment: .leading, spacing: 4) {
                if let eps {
                    ForEach(eps) { e in
                        EpisodeRow(episode: e, tag: e.id == next ? "Next up" : nil) { play(e) }.contextMenu { episodeMenu(e) }
                    }
                    ForEach(upcoming) { UpcomingRow(episode: $0) }
                    if eps.isEmpty, upcoming.isEmpty { Text("No episodes yet").font(.subheadline).foregroundStyle(Color.wrenMuted).padding(.vertical, 20) }
                } else {
                    ForEach(0..<4, id: \.self) { _ in
                        RoundedRectangle(cornerRadius: 10).fill(Color.wrenCream.opacity(0.06)).frame(width: EpisodeRow.art, height: EpisodeRow.art * 9 / 16).padding(.vertical, 6)
                    }
                }
            }
            .padding(.horizontal, m.gutter)
        } else {
            EpisodeStrip(episodes: eps, upcoming: upcoming, current: next, label: "Next up", inset: m.gutter) { play($0) } menu: { episodeMenu($0) }
                .id(seasonId ?? itemId)
        }
    }

    @ViewBuilder
    private func episodeMenu(_ e: Item) -> some View {
        NavigationLink(value: e) { Label("Episode details", systemImage: "info.circle") }
        ItemContextMenu(item: e, onOwnShow: true)
    }

    // MARK: Loading and playing

    private func load() async {
        do {
            let d = try await state.api?.item(itemId)
            guard !Task.isCancelled else { return }
            detail = d
            error = nil
            if let v = versionId, d?.files?.contains(where: { $0.id == v }) == false { versionId = nil }
        } catch is CancellationError {
        } catch {
            if detail == nil, !Task.isCancelled { self.error = error.localizedDescription }
        }
    }

    private func play(_ i: Item, fromStart: Bool = false) {
        state.play(i, show: detail?.show?.title ?? (item?.kind == "show" ? item?.title : nil), fromStart: fromStart, fileId: i.id == itemId ? versionId : nil)
    }
}

// MARK: Parts

/// A round button with its name under it on iPhone.
struct ActionButton: View {
    let symbol: String
    let name: String
    let caption: String
    var on = false
    let action: () -> Void

    var body: some View {
        ActionCaption(caption) { RoundButton(symbol, name, size: 46, on: on, action: action) }
    }
}

struct ActionCaption<Content: View>: View {
    @Environment(\.metrics) private var m
    let caption: String
    @ViewBuilder let content: Content

    init(_ caption: String, @ViewBuilder content: () -> Content) {
        self.caption = caption
        self.content = content()
    }

    var body: some View {
        VStack(spacing: 6) {
            content
            if m.compact { Text(caption).font(.caption2).foregroundStyle(Color.wrenMuted).lineLimit(1).accessibilityHidden(true) }
        }
    }
}

private struct ActionCell: ViewModifier {
    @Environment(\.metrics) private var m
    func body(content: Content) -> some View { content.frame(maxWidth: m.compact ? .infinity : nil) }
}

extension View {
    /// An even share of the row on iPhone.
    func actionCell() -> some View { modifier(ActionCell()) }
}

/// An episode across a phone's page.
struct EpisodeRow: View {
    @Environment(AppState.self) private var state
    let episode: Item
    var tag: String?
    let play: () -> Void
    static let art: CGFloat = 138

    var body: some View {
        let e = episode
        let offline = state.downloads.item(e.id)
        Button(action: play) {
            HStack(alignment: .top, spacing: 13) {
                EpisodeArt(episode: e, tag: tag, width: Self.art)
                VStack(alignment: .leading, spacing: 2) {
                    Text("\(e.episodeNumber). \(e.title)").font(.subheadline.weight(.semibold)).lineLimit(2)
                    HStack(spacing: 5) {
                        if e.inProgress, let left = e.progress.flatMap(timeLeft) { Text(left) } else if let m = e.runtimeMin, m > 0 { Text("\(m) min") }
                        if let offline { Image(systemName: offline.status == .done ? "arrow.down.circle.fill" : "arrow.down.circle") }
                    }
                    .font(.footnote).foregroundStyle(Color.wrenMuted)
                    if let o = e.overview, !o.isEmpty { Text(o).font(.footnote).foregroundStyle(Color.wrenMuted).lineLimit(2).padding(.top, 2) }
                }
                .multilineTextAlignment(.leading)
                Spacer(minLength: 0)
            }
            .padding(.vertical, 7)
            .contentShape(Rectangle())
        }
        .buttonStyle(PlainPress())
    }
}

private struct UpcomingRow: View {
    @Environment(AppState.self) private var state
    let episode: UpcomingEpisode

    var body: some View {
        HStack(alignment: .top, spacing: 13) {
            RemoteImage(url: state.api?.imageURL(episode.stillPath, size: "w300"))
                .frame(width: EpisodeRow.art, height: EpisodeRow.art * 9 / 16)
                .clipShape(RoundedRectangle(cornerRadius: 10))
            VStack(alignment: .leading, spacing: 2) {
                Text(episode.name).font(.subheadline.weight(.semibold)).lineLimit(2)
                Text(comingDay(episode.airDate) ?? "Coming soon").font(.footnote).foregroundStyle(Color.wrenWarn)
            }
            Spacer(minLength: 0)
        }
        .padding(.vertical, 7)
        .opacity(0.7)
        .accessibilityElement(children: .combine)
    }
}

/// What a title's files are made of.
private struct FileDetails: View {
    @Environment(AppState.self) private var state
    @Environment(\.dismiss) private var dismiss
    let files: [MediaFileView]

    var body: some View {
        NavigationStack {
            List {
                ForEach(files) { f in
                    Section {
                        Text(f.fileName).font(.footnote.monospaced()).textSelection(.enabled)
                        if let v = f.info?.video?.first {
                            LabeledContent("Video", value: "\(v.codec.uppercased()) \(v.width ?? 0)×\(v.height ?? 0)\(v.hdr.map { " \($0)" } ?? "")\(v.dvProfile.map { " P\($0)" } ?? "")")
                        }
                        if let a = f.info?.audio?.first(where: { $0.default }) ?? f.info?.audio?.first { LabeledContent("Audio", value: a.codecLabel) }
                        if f.size > 0 { LabeledContent("Size", value: ByteCountFormatter.string(fromByteCount: f.size, countStyle: .file)) }
                        if let n = f.info?.chapters?.count, n > 0 { LabeledContent("Chapters", value: "\(n)") }
                        if f.streamId != nil, state.isAdmin, let r = f.release { LabeledContent("Stream", value: r) }
                    }
                    .listRowBackground(Color.wrenRaised)
                }
            }
            .scrollContentBackground(.hidden)
            .background(Color.wrenPanel)
            .navigationTitle("File details")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
        }
        .presentationDetents([.medium, .large])
    }
}

extension MediaFileView {
    private var parts: [String] {
        guard let label else { return badges + (size > 0 ? [ByteCountFormatter.string(fromByteCount: size, countStyle: .file)] : []) }
        // What the label leaves out: Dolby Vision, Atmos.
        return label.components(separatedBy: " · ") + badges.filter { !label.localizedCaseInsensitiveContains($0) }
    }

    /// "4K · HEVC", with the rest as its detail.
    var shortName: String { parts.prefix(2).joined(separator: " · ") }
    var shortDetail: String { parts.dropFirst(2).joined(separator: " · ") }
}
