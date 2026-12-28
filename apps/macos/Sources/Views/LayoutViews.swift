import SwiftUI

/*
 * Home, Movies, TV Shows, libraries and hubs are built from the server's
 * layout rows, the same rows every Wren TV shows, under a hero.
 */

/// What a hero shows, and what its buttons act on.
struct HeroEntry: Equatable {
    enum Target: Equatable { case item(Item), title(TitleView), collection(WrenCollection) }

    var id: String
    var title: String
    var logo: String?
    var meta: String
    var overview: String?
    /// A TMDB title the server doesn't have, whose logo comes from TitleLogos.
    var tmdb: String?
    var backdrop: String?
    var target: Target?
    /// Set for a film that isn't out at home yet: the day, or "" when unknown.
    var coming: String?
}

/// Opens Movies' or TV Shows' whole catalog.
struct CatalogRoute: Hashable {
    var type: String
}

/// Everything behind a page's rows.
enum BrowseAll: Hashable {
    case catalog(String), library(Library)

    var label: String {
        switch self {
        case .catalog(let type): type == "show" ? "All TV Shows" : "All Movies"
        case .library(let l): "All of \(l.name)"
        }
    }
}

/// A page made of the server's layout rows. Servers from before layouts answer 404, and get fallback.
struct LayoutPageView<Fallback: View>: View {
    @Environment(AppState.self) private var state
    let scope: String
    let title: String
    /// What the first tile of the Browse row opens, if the page has one.
    var browse: BrowseAll?
    @ViewBuilder var fallback: () -> Fallback
    @State private var page: LayoutPage?
    @State private var slides: [HeroEntry] = []
    @State private var error: String?
    @State private var unsupported = false
    /// Rows per request; the rest load as the page scrolls.
    private let pageRows = 6

    private var isHome: Bool { scope == "home" }

    var body: some View {
        if unsupported {
            fallback()
        } else {
            Group {
                if isHome {
                    ScrollView {
                        VStack(alignment: .leading, spacing: 0) {
                            if !slides.isEmpty { HomeHero(slides: slides) } else { Color.clear.frame(height: page == nil ? 0 : TopMenu.height + 40) }
                            rows
                        }
                    }
                    .pageScroll(artwork: !slides.isEmpty)
                } else {
                    CinematicPage(fallback: first, label: title) { rows }
                }
            }
            .task(id: "\(scope)|\(state.refreshTick)") { await load() }
        }
    }

    private var rows: some View {
        LazyVStack(alignment: .leading, spacing: 34) {
            if let p = page {
                let genres = browse == nil ? nil : p.rows.first { $0.id.hasPrefix("category:genres:") }
                let shown = p.rows.filter { $0.id != genres?.id }
                let start = shown.first?.id == "continue" ? 1 : 0
                LayoutRows(rows: Array(shown.prefix(start)))
                if let browse { BrowseRow(browse: browse, genres: genres?.hubs ?? [], posters: posters(p)) }
                LayoutRows(rows: Array(shown.dropFirst(start)))
                if p.nextOffset != nil {
                    ProgressView().frame(maxWidth: .infinity).padding(.vertical, 20)
                        .task(id: p.nextOffset) { await loadMore() }
                }
                if p.rows.isEmpty {
                    ContentUnavailableView("Nothing here yet", systemImage: "film.stack",
                                           description: Text(state.isAdmin ? "Add a library in the server’s web console." : "Ask the server owner to share a library."))
                        .padding(.top, 60)
                }
            } else if let error {
                ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error)).padding(.top, 160)
            } else {
                WrenSpinner().frame(maxWidth: .infinity).padding(.top, isHome ? 280 : 60)
            }
        }
        .padding(.top, 10)
        .padding(.bottom, 40)
    }

    /// A few posters from the page, for the tile that opens everything.
    private func posters(_ p: LayoutPage) -> [String] {
        var seen = Set<String>()
        return p.rows.filter { $0.id != "continue" }
            .flatMap { ($0.titles ?? []).compactMap(\.posterPath) + ($0.items ?? []).compactMap(\.posterPath) }
            .filter { seen.insert($0).inserted }.prefix(5).map { $0 }
    }

    /// Until something is hovered, the hero shows the first title.
    private var first: HeroEntry? {
        page?.rows.lazy.filter { $0.id != "continue" }.compactMap { r in
            r.titles?.first { $0.backdropPath != nil }?.heroEntry ?? r.items?.first { $0.backdropPath != nil }?.heroEntry
        }.first ?? page?.rows.first?.items?.first?.heroEntry
    }

    /// Home opens on what's being watched, then what's trending.
    private func heroSlides(_ p: LayoutPage) -> [HeroEntry] {
        var out: [HeroEntry] = []
        if let c = p.rows.first(where: { $0.id == "continue" })?.items?.first(where: { $0.backdropPath != nil }) { out.append(c.heroEntry) }
        let titled = p.rows.first { $0.id == "trending" } ?? p.rows.first { ($0.titles?.count ?? 0) > 2 }
        var picks = (titled?.titles ?? []).filter { $0.backdropPath != nil }.map(\.heroEntry)
        if picks.isEmpty {
            picks = p.rows.filter { $0.id != "continue" }.flatMap { $0.items ?? [] }.filter { $0.backdropPath != nil }.map(\.heroEntry)
        }
        for e in picks where !out.contains(where: { $0.title == e.title }) && out.count < 6 { out.append(e) }
        return out
    }

    private func load() async {
        guard let api = state.api else { return }
        do {
            // A refresh keeps as many rows as were showing, so the page doesn't jump.
            let p = try await api.layout(scope, limit: max(pageRows, page?.rows.count ?? 0))
            page = p
            if isHome { slides = heroSlides(p) }
            error = nil
        } catch let e as WrenTVError where e.status == 404 {
            unsupported = true
        } catch is CancellationError {
        } catch {
            if page == nil { self.error = error.localizedDescription }
        }
    }

    /// The next rows, once the last ones scroll into view.
    private func loadMore() async {
        guard let api = state.api, let next = page?.nextOffset else { return }
        guard let more = try? await api.layout(scope, offset: next, limit: pageRows), var cur = page, cur.nextOffset == next else { return }
        let have = Set(cur.rows.map(\.id))
        cur.rows += more.rows.filter { !have.contains($0.id) }
        cur.nextOffset = more.nextOffset
        page = cur
    }
}

/// A hub: a genre, a streaming service or an admin's own, as shelves.
struct HubView: View {
    @Environment(AppState.self) private var state
    let route: HubRoute
    @State private var page: HubPage?
    @State private var error: String?

    var body: some View {
        let hub = page?.hub ?? HubCard(id: route.id, name: route.name, kind: "custom")
        CinematicPage(fallback: hub.heroEntry, label: hub.kindLabel) {
            LazyVStack(alignment: .leading, spacing: 34) {
                if let p = page {
                    LayoutRows(rows: p.rows)
                    if p.rows.isEmpty {
                        ContentUnavailableView("Nothing here yet", systemImage: "film.stack",
                                               description: Text("None of this hub’s shelves found any titles.")).padding(.top, 60)
                    }
                } else if let error {
                    ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error)).padding(.top, 60)
                } else {
                    WrenSpinner().frame(maxWidth: .infinity).padding(.top, 60)
                }
            }
            .padding(.top, 10).padding(.bottom, 40)
        }
        .task(id: "\(route.id)|\(state.refreshTick)") {
            do {
                page = try await state.api?.hub(route.id)
                error = nil
            } catch is CancellationError {
            } catch {
                if page == nil { self.error = error.localizedDescription }
            }
        }
    }
}

// MARK: Heroes

/// A page under a hero, which changes to whatever title the pointer rests on.
struct CinematicPage<Controls: View, Rows: View>: View {
    var fallback: HeroEntry?
    var label: String?
    /// Stays on its own entry whatever is hovered.
    var fixed = false
    /// The hero's buttons, in place of Play and Details.
    var controls: (() -> Controls)?
    @ViewBuilder var rows: () -> Rows
    @State private var ambient = AmbientState()
    @State private var shown: HeroEntry?

    init(fallback: HeroEntry?, label: String?, fixed: Bool = false, @ViewBuilder controls: @escaping () -> Controls, @ViewBuilder rows: @escaping () -> Rows) {
        self.fallback = fallback
        self.label = label
        self.fixed = fixed
        self.controls = controls
        self.rows = rows
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                let entry = shown ?? fallback
                ZStack(alignment: .bottomLeading) {
                    HeroArt(path: entry?.backdrop, drift: 1.06, over: 20)
                    if let entry {
                        HeroText(entry: entry, label: label, logo: CGSize(width: 300, height: 92), minHeight: 132) {
                            if let controls { controls() } else { HeroActions(entry: entry) }
                        }
                        .id(entry.id)
                        .transition(.opacity)
                        .padding(.horizontal, pageGutter).padding(.bottom, 18)
                    }
                }
                .containerRelativeFrame(.vertical) { h, _ in max(380, min(500, h * 0.6)) }
                .animation(.easeOut(duration: 0.35), value: entry?.id)
                rows()
            }
        }
        .environment(\.ambient, ambient)
        .pageScroll(artwork: true)
        .task(id: ambient.entry?.id) {
            // Skimming along a row shouldn't flash every title past.
            guard !fixed, let e = ambient.entry, e.id != shown?.id else { return }
            try? await Task.sleep(for: .milliseconds(220))
            if !Task.isCancelled { shown = e }
        }
    }
}

extension CinematicPage where Controls == EmptyView {
    init(fallback: HeroEntry?, label: String?, fixed: Bool = false, @ViewBuilder rows: @escaping () -> Rows) {
        self.fallback = fallback
        self.label = label
        self.fixed = fixed
        self.controls = nil
        self.rows = rows
    }
}

/// A hero's artwork: edge to edge, fading into the page, very slowly growing.
struct HeroArt: View {
    @Environment(AppState.self) private var state
    let path: String?
    var drift: CGFloat = 1.06
    var over: Double = 14

    var body: some View {
        ZStack {
            Color.wrenBackground
            if let path {
                DriftingArt(url: state.api?.imageURL(path, size: "w1280"), to: drift, over: over)
                    .id(path)
                    .transition(.opacity)
            }
        }
        .animation(.easeInOut(duration: 0.8), value: path)
        .overlay(LinearGradient(stops: [.init(color: .wrenBackground.opacity(0), location: 0.3), .init(color: .wrenBackground.opacity(0.35), location: 0.55),
                                        .init(color: .wrenBackground.opacity(0.78), location: 0.8), .init(color: .wrenBackground, location: 0.98)],
                                startPoint: .top, endPoint: .bottom))
        .overlay(LinearGradient(stops: [.init(color: .wrenBackground.opacity(0.8), location: 0), .init(color: .wrenBackground.opacity(0.5), location: 0.28),
                                        .init(color: .wrenBackground.opacity(0), location: 0.58)], startPoint: .leading, endPoint: .trailing))
        // The art's edge would show as a line under the fade.
        .overlay(alignment: .bottom) { Color.wrenBackground.frame(height: 3) }
        .clipped()
        .allowsHitTesting(false)
    }
}

/// A title's name and details over its art.
struct HeroText<Actions: View>: View {
    @Environment(AppState.self) private var state
    let entry: HeroEntry
    let label: String?
    var logo = CGSize(width: 330, height: 106)
    var minHeight: CGFloat = 0
    @ViewBuilder var actions: Actions

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 0) {
                if let label {
                    Text(label.uppercased()).font(.heading(size: 11)).kerning(1.1).foregroundStyle(.white.opacity(0.7)).padding(.bottom, 12)
                }
                if let path = entry.logo ?? entry.tmdb.flatMap({ state.logos[$0] }) {
                    RemoteImage(url: state.api?.imageURL(path, size: "w500"), contentMode: .fit)
                        .frame(maxWidth: logo.width, maxHeight: logo.height, alignment: .bottomLeading)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityLabel(entry.title)
                } else {
                    Text(entry.title).font(.heading(size: 42)).lineLimit(2)
                }
                if !entry.meta.isEmpty {
                    Text(entry.meta).font(.system(size: 14)).foregroundStyle(Color.wrenCream.opacity(0.8)).lineLimit(1).padding(.top, 12)
                }
                if let o = entry.overview, !o.isEmpty {
                    Text(o).font(.system(size: 14)).lineSpacing(3).foregroundStyle(Color.wrenCream.opacity(0.88)).lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true).padding(.top, 8)
                }
            }
            .frame(minHeight: minHeight, alignment: .bottomLeading)
            HStack(spacing: 10) { actions }.padding(.top, 16)
        }
        .frame(maxWidth: 540, alignment: .leading)
        .shadow(color: .black.opacity(0.45), radius: 10)
        .task(id: entry.id) { if case .title(let t) = entry.target { state.logos.want(t) } }
    }
}

/// Play, or when it's out, and Details for whatever a hero shows.
struct HeroActions: View {
    @Environment(AppState.self) private var state
    let entry: HeroEntry
    /// In place of "Play", with nothing beside it.
    var word: String?
    /// A show's next episode, once known.
    @State private var next: Item?
    @State private var opening = false

    var body: some View {
        Group {
            if let day = entry.coming {
                ComingPill(day: day)
            } else {
                switch entry.target {
                case .item(let i): playButton { await play(i) }
                case .title(let t) where state.canStream: playButton { await add(t) }
                default: EmptyView()
                }
            }
            switch word == nil ? entry.target : nil {
            case .item(let i): NavigationLink(value: i) { Label("Details", systemImage: "info.circle") }.buttonStyle(.glassCapsule)
            case .title(let t):
                if state.canStream {
                    NavigationLink(value: StreamTitleRoute(tmdbId: t.tmdbId, mediaType: t.mediaType, title: t.title)) { Label("Details", systemImage: "info.circle") }
                        .buttonStyle(.glassCapsule)
                } else {
                    Link(destination: t.tmdbURL) { Label("Details", systemImage: "info.circle") }.buttonStyle(.glassCapsule)
                }
            case .collection(let c):
                NavigationLink(value: c) { Label("Open collection", systemImage: "square.stack") }.buttonStyle(.primaryCapsule)
            case nil: EmptyView()
            }
        }
        .task(id: entry.id) {
            guard case .item(let i) = entry.target, i.kind == "show" else { return }
            try? await Task.sleep(for: .milliseconds(300))
            guard !Task.isCancelled else { return }
            next = try? await state.api?.item(i.id).nextEpisode
        }
    }

    private func playButton(_ act: @escaping () async -> Void) -> some View {
        Button { Task { await act() } } label: {
            if opening {
                HStack(spacing: 8) { ProgressView().controlSize(.small).environment(\.colorScheme, .light); Text("Opening…") }
            } else {
                HStack(spacing: 9) {
                    Image(systemName: "play.fill")
                    Text(verb)
                    if let p = progress, let left = timeLeft(p) { ResumeBar(fraction: p.fraction, left: left) }
                }
            }
        }
        .buttonStyle(.primaryCapsule)
        .disabled(opening)
    }

    private var progress: WatchState? {
        if case .item(let i) = entry.target, i.kind != "show" { return i.inProgress ? i.progress : nil }
        return next?.inProgress == true ? next?.progress : nil
    }

    private var verb: String {
        if let word { return word }
        if let next { return "\(next.inProgress ? "Resume" : "Play") \(next.episodeLabel)" }
        return progress != nil ? "Resume" : "Play"
    }

    private func play(_ i: Item) async {
        if let next { return state.play(next, show: i.title) }
        opening = !i.isPlayable
        await state.play(any: i)
        opening = false
    }

    private func add(_ t: TitleView) async {
        opening = true
        await state.play(title: t)
        opening = false
    }
}

/// How far through something is, inside its Resume button.
struct ResumeBar: View {
    let fraction: Double
    let left: String

    var body: some View {
        HStack(spacing: 8) {
            Capsule().fill(Color.wrenInk.opacity(0.2)).frame(width: 46, height: 4)
                .overlay(alignment: .leading) { Capsule().fill(Color.wrenEmber).frame(width: max(4, 46 * min(fraction, 1)), height: 4) }
            Text(left).font(.system(size: 13, weight: .medium)).opacity(0.7)
        }
    }
}

/// In place of Play for a film that isn't out at home.
struct ComingPill: View {
    /// "" when the day isn't known.
    let day: String

    var body: some View {
        HStack(spacing: 9) {
            Image(systemName: "calendar").foregroundStyle(Color.wrenEmberText)
            Text("Coming soon")
            if !day.isEmpty { Text(day).font(.system(size: 13, weight: .medium)).opacity(0.7) }
        }
        .font(.system(size: 15, weight: .semibold))
        .foregroundStyle(Color.wrenCream)
        .padding(.horizontal, 22).frame(height: 44)
        .background(Color.wrenCream.opacity(0.12), in: Capsule())
        .overlay(Capsule().strokeBorder(Color.wrenCream.opacity(0.18)))
    }
}

/// The top of Home: a few titles taking turns.
struct HomeHero: View {
    @Environment(AppState.self) private var state
    @Environment(\.accessibilityReduceMotion) private var still
    let slides: [HeroEntry]
    @State private var index = 0
    @State private var hovering = false

    private var entry: HeroEntry { slides[min(index, slides.count - 1)] }
    private var covered: Bool { state.playing != nil || state.live != nil }

    var body: some View {
        ZStack(alignment: .bottomLeading) {
            HeroArt(path: entry.backdrop)
            VStack(alignment: .leading, spacing: 20) {
                HeroText(entry: entry, label: isContinue ? "Continue watching" : "Trending this week") { HeroActions(entry: entry) }
                    .id(entry.id)
                    .transition(.asymmetric(insertion: .opacity.combined(with: .offset(y: 14)), removal: .opacity))
                    .onHover { hovering = $0 }
                if slides.count > 1 { dots }
            }
            .animation(.wren(0.55), value: index)
            .padding(.horizontal, pageGutter).padding(.bottom, 22)
        }
        .containerRelativeFrame(.vertical) { h, _ in max(440, min(600, h * 0.74)) }
        .task(id: slides.map(\.id)) {
            // Each title's logo, ready before its turn.
            for s in slides { if case .title(let t) = s.target { state.logos.want(t) } }
            if index >= slides.count { index = 0 }
        }
        .task(id: "\(index)|\(hovering)|\(covered)|\(slides.count)") {
            guard slides.count > 1 else { return }
            guard !hovering, !covered else { return }
            try? await Task.sleep(for: .seconds(8))
            if !Task.isCancelled { index = (index + 1) % slides.count }
        }
    }

    private var isContinue: Bool {
        if case .item(let i) = entry.target { return i.inProgress || i.kind == "episode" }
        return false
    }

    private var dots: some View {
        HStack(spacing: 7) {
            ForEach(slides.indices, id: \.self) { i in
                Button { index = i } label: {
                    Capsule().fill(Color.wrenCream.opacity(0.3)).frame(width: 30, height: 2)
                        .overlay(alignment: .leading) {
                            if i == index { FillingBar(color: .wrenCream, over: still || hovering || covered ? nil : 8).frame(width: 30, height: 2) }
                        }
                        .frame(height: 16)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain).handPointer()
                .accessibilityLabel("Show \(slides[i].title)")
            }
        }
    }
}

// MARK: Rows

/// The server's rows, each drawn the way its kind asks.
struct LayoutRows: View {
    @Environment(AppState.self) private var state
    let rows: [LayoutRow]

    var body: some View {
        ForEach(rows) { row in
            // A collection's title opens it, so the shelf needs no "View All" when it shows everything.
            Shelf(title: row.title, subtitle: row.subtitle, link: row.collection) {
                switch row.kind {
                case "landscape":
                    ForEach((row.items ?? []).uniqued()) { item in
                        Button { state.play(item) } label: { LandscapeCard(item: item) }
                            .buttonStyle(PlainPress())
                            .rightClickMenu { ItemContextMenu(item: item, continuing: row.id == "continue") }
                    }
                case "hubs":
                    ForEach((row.hubs ?? []).uniqued()) { HubTile(hub: $0, logos: row.style == "logos") }
                case "titles":
                    ForEach(Array((row.titles ?? []).uniqued().enumerated()), id: \.element.id) { i, t in
                        TitleCard(title: t, rank: row.ranked == true && i < 10 ? i + 1 : nil)
                    }
                default:
                    ForEach((row.items ?? []).uniqued()) { item in
                        NavigationLink(value: item) { PosterCard(item: item) }
                            .buttonStyle(PlainPress())
                            .rightClickMenu { ItemContextMenu(item: item, onWatchlist: row.id == "watchlist") }
                    }
                    ForEach((row.missing ?? []).uniqued()) { TitleCard(title: $0) }
                }
                // A collection's or hub's row leads to the rest of it.
                if let c = row.collection, row.more == true {
                    MoreCard(label: "View all", value: c)
                } else if let hub = row.hubId {
                    MoreCard(label: "Open \(row.title)", value: HubRoute(id: hub, name: row.title))
                }
            }
        }
    }
}

/// Everything, then each genre.
private struct BrowseRow: View {
    @Environment(AppState.self) private var state
    let browse: BrowseAll
    let genres: [HubCard]
    let posters: [String]
    @State private var hover = false

    var body: some View {
        Shelf(title: "Browse") {
            Group {
                switch browse {
                case .catalog(let type): NavigationLink(value: CatalogRoute(type: type)) { all }
                case .library(let l): NavigationLink(value: l) { all }
                }
            }
            .buttonStyle(PlainPress())
            ForEach(genres) { HubTile(hub: $0) }
        }
    }

    private var all: some View {
        let w: CGFloat = 260, h: CGFloat = 112
        return ZStack(alignment: .bottomLeading) {
            Color.wrenRaised
            HStack(spacing: 6) {
                ForEach(Array(posters.enumerated()), id: \.offset) { i, p in
                    RemoteImage(url: state.api?.imageURL(p))
                        .frame(width: 58, height: 190)
                        .clipShape(RoundedRectangle(cornerRadius: 6))
                        .offset(y: i % 2 == 1 ? 22 : 0)
                }
            }
            .rotationEffect(.degrees(-8))
            .scaleEffect(hover ? 1.06 : 1)
            .frame(width: w, height: h)
            LinearGradient(colors: [.wrenBackground.opacity(0.25), .wrenBackground.opacity(0.9)], startPoint: .top, endPoint: .bottom)
            HStack {
                Text(browse.label).font(.heading(size: 16)).lineLimit(1)
                Spacer(minLength: 6)
                Image(systemName: "chevron.right").font(.system(size: 13, weight: .bold)).offset(x: hover ? 3 : 0)
            }
            .padding(.horizontal, 14).padding(.bottom, 11)
        }
        .foregroundStyle(Color.wrenCream)
        .frame(width: w, height: h)
        .hoverLift(cornerRadius: 12)
        .cardHover { hover = $0 }
        .animation(.wren(0.5), value: hover)
    }
}

/// A hub's tile: its artwork with the name over it, or a service in its own colour.
struct HubTile: View {
    @Environment(AppState.self) private var state
    let hub: HubCard
    var logos = false
    @State private var hover = false

    var body: some View {
        NavigationLink(value: HubRoute(id: hub.id, name: hub.name)) {
            Group {
                if logos, let logo = hub.logoPath {
                    ServiceFace(name: hub.name, color: hub.color, logo: state.api?.imageURL(logo, size: "w500"))
                } else {
                    ZStack(alignment: .bottomLeading) {
                        Color.wrenRaised
                        Color.clear
                            .overlay { RemoteImage(url: state.api?.imageURL(hub.backdropPath, size: "w500")).scaleEffect(hover ? 1.07 : 1) }
                            .clipped()
                        LinearGradient(colors: [.wrenBackground.opacity(0.1), .wrenBackground.opacity(0.82)], startPoint: .top, endPoint: .bottom)
                        Text(hub.name).font(.heading(size: 16)).foregroundStyle(Color.wrenCream).lineLimit(2).padding(.horizontal, 14).padding(.bottom, 11)
                    }
                }
            }
            .frame(width: 200, height: 112)
            .hoverLift(cornerRadius: 12)
            .cardHover { hover = $0 }
            .animation(.wren(0.5), value: hover)
        }
        .buttonStyle(PlainPress())
        .accessibilityLabel(hub.name)
    }
}

/// The card at the end of a row that opens the whole of it.
struct MoreCard<V: Hashable>: View {
    let label: String
    let value: V

    var body: some View {
        let w = PosterSize.width(150)
        NavigationLink(value: value) {
            VStack(spacing: 10) {
                Image(systemName: "arrow.right").font(.title2)
                Text(label).font(.system(size: 13.5, weight: .medium)).multilineTextAlignment(.center).lineLimit(3)
            }
            .foregroundStyle(Color.wrenCream)
            .padding(12)
            .frame(width: w, height: w * 1.5)
            .background(Color.wrenCream.opacity(0.07))
            .hoverLift()
        }
        .buttonStyle(PlainPress())
    }
}

// MARK: Hero entries

extension Item {
    var heroEntry: HeroEntry {
        var parts: [String] = []
        if kind == "episode" { parts.append(episodeLabel + " · " + title) }
        if let y = year { parts.append(String(y)) }
        if let c = contentRating, !c.isEmpty { parts.append(c) }
        if let g = genres?.first { parts.append(g) }
        if let r = runtimeMin, r > 0 { parts.append(formatDuration(Double(r * 60))) }
        if let r = rating, r > 0 { parts.append(String(format: "★ %.1f", r)) }
        return HeroEntry(id: id, title: kind == "episode" ? (showTitle ?? title) : title,
                         logo: kind == "episode" ? nil : logoPath, meta: parts.joined(separator: " · "), overview: overview,
                         backdrop: backdropPath, target: .item(self))
    }
}

extension TitleView {
    var heroEntry: HeroEntry {
        let coming = comingSoon == true ? (comingDay(availableOn) ?? "") : nil
        if let item {
            var e = item.heroEntry
            if e.backdrop == nil { e.backdrop = backdropPath }
            e.coming = coming
            return e
        }
        var parts: [String] = []
        if let year { parts.append(String(year)) }
        parts.append(mediaType == "show" ? "Series" : "Movie")
        if let r = rating, r > 0 { parts.append(String(format: "★ %.1f", r)) }
        return HeroEntry(id: id, title: title, meta: parts.joined(separator: " · "), overview: overview, tmdb: id,
                         backdrop: backdropPath, target: .title(self), coming: coming)
    }
}

extension HubCard {
    var heroEntry: HeroEntry { HeroEntry(id: "hub:\(id)", title: name, meta: kindLabel, overview: tagline, backdrop: backdropPath) }
}

extension Color {
    /// "#rrggbb", or nil.
    init?(hex: String?) {
        guard var s = hex?.trimmingCharacters(in: .whitespaces), !s.isEmpty else { return nil }
        if s.hasPrefix("#") { s.removeFirst() }
        guard s.count == 6, let v = Int(s, radix: 16) else { return nil }
        self.init(red: Double((v >> 16) & 0xFF) / 255, green: Double((v >> 8) & 0xFF) / 255, blue: Double(v & 0xFF) / 255)
    }
}

// MARK: Layout editor

/// The pages whose rows can be chosen, laid out like the other settings.
struct LayoutsView: View {
    @Environment(AppState.self) private var state

    var body: some View {
        PageScroll(maxWidth: 780) {
            PageHeader("Page layouts")
            CardSection("Pages", footer: "Choose the rows each page shows, and their order. Saved to your account, so it applies on every device.") {
                page("Home", "house", "home")
                if state.canStream {
                    page("Movies", "film", "movies")
                    page("TV Shows", "tv", "shows")
                }
            }
            if !state.libraries.isEmpty {
                CardSection("Libraries") {
                    ForEach(state.libraries) { lib in page(lib.name, lib.symbol, "library:\(lib.id)") }
                }
            }
        }
    }

    private func page(_ title: String, _ symbol: String, _ scope: String) -> some View {
        NavigationLink(value: LayoutEditorRoute(scope: scope, title: title)) {
            HStack(spacing: 12) {
                Image(systemName: symbol).foregroundStyle(Color.wrenEmber).frame(width: 22)
                Text(title)
                Spacer(minLength: 12)
                Image(systemName: "chevron.right").font(.caption.bold()).foregroundStyle(.tertiary)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).handPointer()
    }
}

/// One page's rows: reorder, hide, remove, add more. Admins also choose
/// whether they're editing their own layout or everyone's default.
struct LayoutEditorView: View {
    @Environment(AppState.self) private var state
    let route: LayoutEditorRoute
    @State private var everyone = false
    @State private var config: LayoutConfig?
    @State private var error: String?

    var body: some View {
        PageScroll(maxWidth: 780) {
            PageHeader("\(route.title) layout") {
                if let options = available, !options.isEmpty {
                    MenuButton(id: "addRow", minWidth: 260, style: { _ in ChipStyle() }) {
                        VStack(alignment: .leading, spacing: 0) {
                            ForEach(options) { o in MenuRow(o.title ?? o.ref, detail: o.detail) { add(o) } }
                        }
                    } label: { Label("Add a row", systemImage: "plus") }
                }
                if config?.custom == true {
                    Button { reset() } label: { Label("Use the default", systemImage: "arrow.uturn.backward") }.buttonStyle(ChipStyle())
                }
            }
            if let c = config {
                CardSection("Rows", subtitle: "\(c.entries.count)", footer: footer(c)) {
                    if c.entries.isEmpty {
                        Text("No rows. Add one to fill the page.").foregroundStyle(.secondary)
                    }
                    ForEach(Array(c.entries.enumerated()), id: \.element.id) { i, e in
                        row(i, e, last: i == c.entries.count - 1)
                    }
                }
                if let error { Text(error).font(.caption).foregroundStyle(.red) }
            } else if let error {
                ContentUnavailableView("Couldn't load", systemImage: "exclamationmark.triangle", description: Text(error))
            } else {
                ProgressView().frame(maxWidth: .infinity).padding(.top, 120)
            }
        }
        .task(id: "\(route.scope)|\(everyone)") { await load() }
    }

    private func footer(_ c: LayoutConfig) -> String {
        if c.custom == true { return everyone ? "The default for everyone without their own layout." : "Your own layout, on every device." }
        return !everyone && c.hasDefault == true ? "Showing the server's default. Changing anything makes it your own."
                                                 : "Showing Wren TV's built-in layout. Changing anything makes it your own."
    }

    private func row(_ i: Int, _ e: LayoutEntry, last: Bool) -> some View {
        SettingRow(e.title ?? e.ref, detail: e.detail) {
            HStack(spacing: 6) {
                Button { move(i, to: i - 1) } label: { Image(systemName: "chevron.up") }
                    .disabled(i == 0).help("Move Up")
                Button { move(i, to: i + 1) } label: { Image(systemName: "chevron.down") }
                    .disabled(last).help("Move Down")
                Button { toggle(i) } label: { Image(systemName: e.isHidden ? "eye.slash" : "eye") }
                    .help(e.isHidden ? "Show" : "Hide")
                Button { remove(i) } label: { Image(systemName: "minus.circle") }
                    .help("Remove")
            }
            .buttonStyle(.iconCircle)
        }
        .opacity(e.isHidden ? 0.55 : 1)
    }

    /// Options not already on the page.
    private var available: [LayoutEntry]? {
        guard let c = config else { return nil }
        let have = Set(c.entries.map(\.id))
        return c.options?.filter { !have.contains($0.id) }
    }

    private func load() async {
        do {
            config = try await state.api?.layoutConfig(route.scope, everyone: everyone)
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func move(_ i: Int, to j: Int) {
        guard var e = config?.entries else { return }
        e.insert(e.remove(at: i), at: j)
        save(e)
    }

    private func toggle(_ i: Int) {
        guard var e = config?.entries else { return }
        e[i].hidden = !e[i].isHidden
        save(e)
    }

    private func remove(_ i: Int) {
        guard var e = config?.entries else { return }
        e.remove(at: i)
        save(e)
    }

    private func add(_ o: LayoutEntry) {
        guard var e = config?.entries else { return }
        e.append(o)
        save(e)
    }

    private func save(_ entries: [LayoutEntry]) {
        config?.entries = entries
        config?.custom = true
        Task {
            do {
                try await state.api?.setLayout(route.scope, everyone: everyone, entries: entries)
                state.refreshTick += 1
            } catch {
                self.error = error.localizedDescription
                await load()
            }
        }
    }

    private func reset() {
        Task {
            do {
                try await state.api?.resetLayout(route.scope, everyone: everyone)
                state.refreshTick += 1
                await load()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

/// A streaming service's tile: its own artwork on one solid field of its
/// colour, edge to edge.
struct ServiceFace: View {
    let name: String
    let color: String?
    let logo: URL?
    @State private var art: ServiceArt?

    var body: some View {
        let art = art ?? logo.flatMap(ServiceArt.cached)
        let base = Color(hex: color) ?? Color(red: 0.23, green: 0.21, blue: 0.25)
        ZStack {
            switch art?.field {
            case .solid(let c): c
            case .edges(let left, let right):
                HStack(spacing: 0) {
                    LinearGradient(colors: left, startPoint: .top, endPoint: .bottom)
                    LinearGradient(colors: right, startPoint: .top, endPoint: .bottom)
                }
            case .brand, nil: base
            }
            if let art {
                let lifted = !art.field.isEdges
                Image(decorative: art.image, scale: 1).resizable().scaledToFit()
                    .frame(width: lifted ? 136 : 128, height: lifted ? 136 : 128)
                    .mask {
                        LinearGradient(stops: lifted ? [.init(color: .black, location: 0)]
                                       : [.init(color: .clear, location: 0.03), .init(color: .black, location: 0.14),
                                          .init(color: .black, location: 0.86), .init(color: .clear, location: 0.97)],
                                       startPoint: .leading, endPoint: .trailing)
                    }
            } else {
                Text(name).font(.heading(size: 16)).foregroundStyle(.white.opacity(0.9)).lineLimit(2).multilineTextAlignment(.center).padding(12)
            }
        }
        .task(id: logo) { if let logo { self.art = await ServiceArt.load(logo, name: name) } }
    }
}

/// A service's logo made ready for its tile. The images are app icons: a
/// mark on white is lifted off to sit on the brand's colour, a few others are
/// lifted off their own background, and the rest have their edges carried out
/// to the tile's.
struct ServiceArt: @unchecked Sendable {
    enum Field: Sendable {
        case brand, solid(Color), edges([Color], [Color])
        var isEdges: Bool { if case .edges = self { true } else { false } }
    }

    let image: CGImage
    let field: Field

    private static let lock = NSLock()
    nonisolated(unsafe) private static var made: [URL: ServiceArt] = [:]

    static func cached(_ url: URL) -> ServiceArt? { lock.withLock { made[url] } }

    static func load(_ url: URL, name: String) async -> ServiceArt? {
        if let a = cached(url) { return a }
        guard let image = await ArtworkCache.shared.image(url) else { return nil }
        let art = await Task.detached(priority: .userInitiated) { make(image, name: name) }.value
        if let art { lock.withLock { made[url] = art } }
        return art
    }

    /// Icons whose own background wouldn't carry to the tile's edges: the
    /// tile's colour, how the mark is told from its background, and whether
    /// it keeps its colours.
    private static let lifted: [String: (field: (Double, Double, Double), floor: Double, gain: Double, keep: Bool)] = [
        "Hulu": ((0.071, 0.604, 0.341), 175, 3.4, false),
        "Disney+": ((0.027, 0.353, 0.439), 120, 2, false),
        "Apple TV+": ((0.086, 0.086, 0.086), 75, 2.4, true),
        "Apple TV": ((0.086, 0.086, 0.086), 75, 2.4, true),
        "Peacock": ((0.122, 0.11, 0.114), 75, 2.4, true),
        "Peacock Premium": ((0.122, 0.11, 0.114), 75, 2.4, true),
    ]

    private static func make(_ image: CGImage, name: String) -> ServiceArt? {
        let n = 300
        var px = [UInt8](repeating: 0, count: n * n * 4)
        let space = CGColorSpaceCreateDeviceRGB(), info = CGImageAlphaInfo.premultipliedLast.rawValue
        guard let ctx = CGContext(data: &px, width: n, height: n, bitsPerComponent: 8, bytesPerRow: n * 4, space: space, bitmapInfo: info) else { return nil }
        ctx.interpolationQuality = .high
        ctx.setFillColor(gray: 1, alpha: 1)
        ctx.fill(CGRect(x: 0, y: 0, width: n, height: n))
        ctx.draw(image, in: CGRect(x: 0, y: 0, width: n, height: n))
        func at(_ x: Double, _ y: Double) -> (Double, Double, Double) {
            let i = (Int(y * Double(n - 1)) * n + Int(x * Double(n - 1))) * 4
            return (Double(px[i]), Double(px[i + 1]), Double(px[i + 2]))
        }
        let ys = [0.1, 0.5, 0.88]
        let left = ys.map { at(0.08, $0) }, right = ys.map { at(0.92, $0) }
        func lift(_ alpha: (Int, Int, Double, Double, Double) -> Double, keep: Bool) -> CGImage? {
            var out = px
            for y in 0..<n {
                for x in 0..<n {
                    let i = (y * n + x) * 4
                    let a = min(max(alpha(x, y, Double(px[i]), Double(px[i + 1]), Double(px[i + 2])), 0), 255) / 255
                    for c in 0..<3 { out[i + c] = UInt8((keep ? Double(px[i + c]) : 255) * a) }
                    out[i + 3] = UInt8(a * 255)
                }
            }
            return out.withUnsafeMutableBytes { b in
                CGContext(data: b.baseAddress, width: n, height: n, bitsPerComponent: 8, bytesPerRow: n * 4, space: space, bitmapInfo: info)?.makeImage()
            }
        }
        let white = [left[1], right[1]].allSatisfy { min($0.0, $0.1, $0.2) >= 240 }
        if white {
            return lift({ _, _, r, g, b in (248 - min(r, g, b)) * 1.7 }, keep: false).map { ServiceArt(image: $0, field: .brand) }
        }
        if let l = lifted[name] {
            let inside = 0.07...0.95
            return lift({ x, y, r, g, b in
                let u = Double(x) / Double(n), v = Double(y) / Double(n)
                // Past the icon's rounded corners is white, not the mark.
                guard inside.contains(u), v >= 0.1, v <= 0.9, abs(2 * u - 1) * abs(2 * v - 1) < 0.55 else { return 0 }
                return ((l.keep ? max(r, g, b) : min(r, g, b)) - l.floor) * l.gain
            }, keep: l.keep).map { ServiceArt(image: $0, field: .solid(Color(red: l.field.0, green: l.field.1, blue: l.field.2))) }
        }
        func colors(_ s: [(Double, Double, Double)]) -> [Color] { s.map { Color(red: $0.0 / 255, green: $0.1 / 255, blue: $0.2 / 255) } }
        return ServiceArt(image: image, field: .edges(colors(left), colors(right)))
    }
}
