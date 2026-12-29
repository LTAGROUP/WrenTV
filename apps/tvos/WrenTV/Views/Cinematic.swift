import SwiftUI

/*
 * Home, Movies, TV Shows, libraries, hubs and collections share one
 * cinematic layout: the focused title's details in a hero at the top, over
 * its artwork, and rows of titles below. The hero stays put; the rows
 * scroll under it so the focused row always settles on the same line.
 * Home opens on a taller hero of its own, with buttons.
 */

/// What a hero shows, and what its buttons act on.
struct HeroEntry: Equatable {
    var id: String
    var title: String
    var backdrop: String?
    var logo: String?
    var meta: String
    var overview: String?
    /// With no backdrop, an image the page takes only a soft colour from.
    var wash: String?
    var item: Item?
    /// A TMDB title; one the server doesn't have gets its logo from TitleLogos.
    var tmdb: TitleView?
    /// Set for a film that isn't out at home yet: the day, or "" when unknown.
    var coming: String?
    /// A studio's own page leads with its logo.
    var studio: Studio?

    static func == (a: HeroEntry, b: HeroEntry) -> Bool {
        a.id == b.id && a.title == b.title && a.backdrop == b.backdrop && a.logo == b.logo && a.meta == b.meta && a.overview == b.overview && a.wash == b.wash
            && a.item?.progress?.position == b.item?.progress?.position
    }
}

/// The focused title and row of a cinematic page, set by its cards.
@MainActor
@Observable
final class Ambient {
    /// The title with the remote on it.
    var entry: HeroEntry?
    /// What Home's hero is showing.
    var own: HeroEntry?
    var row: String?
    /// The page's own buttons have the remote.
    var inHero = false

    func focus(_ e: HeroEntry?, row: String?) {
        if let e, entry != e { entry = e }
        if let row, self.row != row { self.row = row }
        if row != nil, inHero { inHero = false }
    }

    /// Back to the page's own hero.
    func home() {
        if entry != nil { entry = nil }
        if row != nil { row = nil }
        if !inHero { inHero = true }
    }
}

extension EnvironmentValues {
    /// The cinematic row a card sits in, so focusing it settles that row.
    @Entry var cinematicRow: String?
}

/// Card sizes on cinematic pages: smaller than a grid's, so the hero has room.
enum Cinematic {
    /// Posters and tiles scale with the Poster Size setting.
    static var poster: CGFloat { 268 * PosterSize.current.scale }
    static var landscape: CGFloat { 480 * PosterSize.current.scale }
    static let hub = CGSize(width: 400, height: 224)
    /// Short enough that a focused row of posters, captions and all, fits on screen.
    static var hero: CGFloat { min(1080 * 0.47, 1080 - 80 - poster * 1.5 - 112) }
    static let home: CGFloat = 1080 * 0.72
    /// Posters across the screen.
    static var columns: Int { max(1, Int((1920 - TV.gutter * 2 + TV.gap) / (poster + TV.gap))) }
}

/// A cinematic page. `fallback` fills the hero until something has the remote.
struct CinematicPage<Rows: View, Pills: View>: View {
    @Environment(AppState.self) private var state
    @Environment(Chrome.self) private var chrome: Chrome?
    var fallback: HeroEntry?
    var label: String?
    /// Whose page this is, over the title in focus.
    var owner: String?
    /// Home's own hero: titles that take turns.
    var slides: [HeroEntry] = []
    @ViewBuilder var pills: () -> Pills
    @ViewBuilder var rows: () -> Rows
    @State private var ambient = Ambient()
    @State private var position = ScrollPosition(edge: .top)
    @State private var scrolled = false

    var body: some View {
        let home = !slides.isEmpty
        // Home's own hero gives way to the title with the remote on it.
        let tall = home && ambient.row == nil
        let entry = ambient.entry ?? (home ? ambient.own ?? slides.first : fallback)
        ZStack(alignment: .topLeading) {
            Backdrop(entry: entry)
            VStack(alignment: .leading, spacing: 0) {
                ZStack(alignment: .bottomLeading) {
                    if home {
                        HomeHero(slides: slides, shown: tall)
                    }
                    if !tall {
                        VStack(alignment: .leading, spacing: 22) {
                            HeroText(entry: entry, label: owner != nil && entry?.id != fallback?.id ? owner : label)
                                .transition(.opacity).id(entry?.id)
                            HStack(spacing: 20) { pills() }.onFocusChange { if $0 { ambient.home() } }
                        }
                        .animation(.easeOut(duration: 0.2), value: entry?.id)
                    }
                }
                // Clear of the menu over it.
                .padding(.horizontal, TV.gutter).padding(.top, tall ? 0 : 116).padding(.bottom, tall ? 36 : 20)
                .frame(width: 1920, height: tall ? Cinematic.home : Cinematic.hero, alignment: .bottomLeading)
                .focusSection()
                ScrollViewReader { proxy in
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 8) { rows() }
                            .padding(.top, 10).padding(.bottom, 480)
                    }
                    .scrollIndicators(.hidden)
                    .scrollPosition($position)
                    .onScrollGeometryChange(for: Bool.self) { $0.contentOffset.y > 40 } action: { _, s in scrolled = s }
                    .onAppear {
                        // Coming back to the page moves the rows for the remote's sake; the row settles on its line again.
                        guard let row = ambient.row else { return }
                        Task {
                            try? await Task.sleep(for: .milliseconds(350))
                            withAnimation(.wren(0.35)) { proxy.scrollTo(row, anchor: .top) }
                        }
                    }
                    .onChange(of: ambient.row) { _, row in
                        withAnimation(.wren(0.35)) { if let row { proxy.scrollTo(row, anchor: .top) } else { position.scrollTo(edge: .top) } }
                    }
                }
            }
            .animation(.wren(0.4), value: tall)
        }
        .frame(width: 1920, height: 1080)
        .environment(ambient)
        .ignoresSafeArea()
        .onChange(of: scrolled || (home && !tall), initial: true) { _, away in chrome?.atTop = !away }
        .onChange(of: chrome?.toTop) { ambient.home(); withAnimation(.wren(0.35)) { position.scrollTo(edge: .top) } }
        .onPlayPauseCommand {
            // Play on the remote plays the title that's showing.
            guard let e = entry, e.coming == nil else { return }
            Task { if let i = e.item { await state.play(any: i) } else if let t = e.tmdb { await state.play(title: t) } }
        }
    }
}

extension CinematicPage where Pills == EmptyView {
    init(fallback: HeroEntry? = nil, label: String? = nil, owner: String? = nil, slides: [HeroEntry] = [], @ViewBuilder rows: @escaping () -> Rows) {
        self.init(fallback: fallback, label: label, owner: owner, slides: slides, pills: { EmptyView() }, rows: rows)
    }
}

extension View {
    /// Whether anything inside has the remote.
    func onFocusChange(_ act: @escaping (Bool) -> Void) -> some View { modifier(FocusWatch(act: act)) }
}

private struct FocusWatch: ViewModifier {
    let act: (Bool) -> Void
    @FocusState private var inside: Bool
    func body(content: Content) -> some View { content.focused($inside).onChange(of: inside) { _, f in act(f) } }
}

/// A page's artwork, edge to edge, shaded where words and rows sit over it.
struct Backdrop: View {
    @Environment(AppState.self) private var state
    let entry: HeroEntry?
    /// How far down it has gone dark.
    var floor: CGFloat = 0.74

    var body: some View {
        ZStack {
            Color.wrenBackground
            if let path = entry?.backdrop {
                RemoteImage(url: state.api?.imageURL(path, size: "w1280"), quiet: true).id(path).transition(.opacity)
            } else if let wash = entry?.wash {
                // Blurred to nothing but its colours, and kept faint.
                RemoteImage(url: state.api?.imageURL(wash, size: "w185"), quiet: true).blur(radius: 140).opacity(0.32).id(wash).transition(.opacity)
            }
            // Only as wide as the text needs, so the art stays the focus.
            LinearGradient(stops: [.init(color: .wrenBackground.opacity(0.82), location: 0), .init(color: .wrenBackground.opacity(0.4), location: 0.32),
                                   .init(color: .clear, location: 0.6)], startPoint: .leading, endPoint: .trailing)
            LinearGradient(stops: [.init(color: .clear, location: 0), .init(color: .wrenBackground.opacity(0.12), location: 0.25), .init(color: .wrenBackground.opacity(0.75), location: floor * 0.68),
                                   .init(color: .wrenBackground, location: floor)], startPoint: .top, endPoint: .bottom)
        }
        .frame(width: 1920, height: 1080)
        .animation(.easeOut(duration: 0.45), value: entry?.backdrop ?? entry?.wash)
        .ignoresSafeArea()
        .accessibilityHidden(true)
    }
}

/// A title's name and details over its art.
struct HeroText: View {
    @Environment(AppState.self) private var state
    let entry: HeroEntry?
    var label: String?
    var big = false

    /// Large posters and filters leave it less room, so it says less.
    var body: some View {
        if let e = entry {
            if big { words(e, short: false, label: label) } else {
                ViewThatFits(in: .vertical) {
                    words(e, short: false, label: label)
                    words(e, short: true, label: label)
                    words(e, short: true, label: nil)
                }
            }
        }
    }

    private func words(_ e: HeroEntry, short: Bool, label: String?) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            if let s = e.studio { StudioLogo(studio: s, width: 300).clipShape(RoundedRectangle(cornerRadius: 24)).padding(.bottom, 24) }
            if let label { Text(label.uppercased()).font(.heading(size: 23)).foregroundStyle(.white.opacity(0.7)).padding(.bottom, big ? 20 : 14) }
            if let logo = e.logo ?? e.tmdb.flatMap({ state.logos[$0] }) {
                RemoteImage(url: state.api?.imageURL(logo, size: "w500"), contentMode: .fit)
                    .frame(width: big ? 640 : 528, height: big ? 196 : short ? 92 : 132, alignment: .bottomLeading)
                    .accessibilityLabel(e.title)
            } else {
                Text(e.title).font(.heading(size: big ? 84 : 64)).foregroundStyle(Color.wrenCream).lineLimit(big ? 2 : 1).minimumScaleFactor(0.7)
            }
            if !e.meta.isEmpty { Text(e.meta).font(.ui(29)).foregroundStyle(Color.wrenCream.opacity(0.8)).lineLimit(1).padding(.top, big ? 20 : 16) }
            if let o = e.overview, !o.isEmpty { Text(o).font(.ui(29)).foregroundStyle(Color.wrenCream.opacity(0.88)).lineLimit(short ? 1 : 2).padding(.top, 14) }
        }
        .shadow(color: .black.opacity(0.35), radius: 14)
        .frame(width: 1080, alignment: .leading)
    }
}

/// A row of a cinematic page: focusing anything in it settles it under the hero.
struct CinematicRow<Content: View>: View {
    let id: String
    @ViewBuilder var content: () -> Content

    var body: some View { content().environment(\.cinematicRow, id).id(id) }
}

/// Lines of posters, each a row of the page, for more titles than one row can hold.
struct PosterLines<T: Identifiable, Card: View>: View {
    let id: String
    let title: String
    var subtitle: String?
    let entries: [T]
    /// Called with the place of the last title of a line as it appears.
    var appeared: ((Int) -> Void)?
    @ViewBuilder var card: (T) -> Card

    var body: some View {
        let n = Cinematic.columns
        ForEach(Array(stride(from: 0, to: entries.count, by: n)), id: \.self) { start in
            CinematicRow(id: "\(id):\(start)") {
                VStack(alignment: .leading, spacing: 0) {
                    if start == 0 { ShelfTitle(title: title, subtitle: subtitle) }
                    HStack(alignment: .top, spacing: TV.gap) { ForEach(entries[start..<min(start + n, entries.count)]) { card($0) } }
                        .padding(.horizontal, TV.gutter).padding(.top, start == 0 ? 24 : 12).padding(.bottom, 28)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .focusSection()
                .onAppear { appeared?(start + n) }
            }
        }
    }
}

// MARK: Home's hero

/// The top of Home: a few titles taking turns, with Play and Details.
private struct HomeHero: View {
    @Environment(AppState.self) private var state
    @Environment(Ambient.self) private var ambient
    let slides: [HeroEntry]
    /// Not while a row has the remote. Its buttons stay, unseen, for the remote to come back up to.
    let shown: Bool
    @State private var index = 0
    @State private var fill: CGFloat = 0

    var body: some View {
        let at = min(index, slides.count - 1), entry = slides[at]
        VStack(alignment: .leading, spacing: 0) {
            ZStack(alignment: .bottomLeading) {
                HeroText(entry: entry, label: entry.item.map { $0.inProgress || $0.kind == "episode" } == true && entry.tmdb == nil ? "Continue watching" : "Trending this week", big: true)
                    .id(entry.id)
                    .transition(.asymmetric(insertion: .opacity.combined(with: .offset(y: 28)).animation(.wren(0.55)), removal: .opacity.animation(.easeOut(duration: 0.2))))
            }
            .opacity(shown ? 1 : 0)
            HeroActions(entry: entry).opacity(shown ? 1 : 0.011).padding(.top, 30)
            if slides.count > 1 {
                HStack(spacing: 14) {
                    ForEach(slides.indices, id: \.self) { i in
                        Capsule().fill(Color.wrenCream.opacity(0.3)).frame(width: 60, height: 4)
                            .overlay(alignment: .leading) { if i == at { Capsule().fill(Color.wrenCream).frame(width: 60 * fill, height: 4) } }
                    }
                }
                .padding(.top, 34)
                .opacity(shown ? 1 : 0)
                .accessibilityHidden(true)
            }
        }
        .onAppear {
            ambient.own = entry
            // Each title's logo, ready before its turn.
            for e in slides where e.logo == nil { if let t = e.tmdb { state.logos.want(t) } }
        }
        .onChange(of: entry) { _, e in ambient.own = e }
        // Rows below take the page's artwork over, so the turns stop until the remote is back up here.
        .task(id: "\(at)|\(ambient.inHero)|\(slides.count)") {
            fill = 0
            guard slides.count > 1, ambient.inHero else { return }
            withAnimation(.linear(duration: 8)) { fill = 1 }
            try? await Task.sleep(for: .seconds(8))
            if !Task.isCancelled { withAnimation { index = (at + 1) % slides.count } }
        }
    }
}

/// Play, or when it's out, and Details for whatever a hero shows.
private struct HeroActions: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    @Environment(Ambient.self) private var ambient
    @Environment(Chrome.self) private var chrome: Chrome?
    let entry: HeroEntry
    @State private var next: (String, Item)?
    @State private var opening = false

    var body: some View {
        let n = next?.0 == entry.id ? next?.1 : nil
        let watching = n ?? (entry.item?.kind == "show" ? nil : entry.item)
        let resumes = watching?.inProgress == true
        HStack(spacing: 20) {
            // The same button whatever it says, so the remote isn't thrown off it as the titles change.
            PlayButton(word: n.map { "\(resumes ? "Resume" : "Play") \($0.episodeLabel)" } ?? (resumes ? "Resume" : "Play"),
                       progress: resumes ? watching?.progress : nil, opening: opening, coming: entry.coming, first: chrome?.landing == true) {
                guard !opening else { return }
                if entry.coming != nil { return open() }
                opening = true
                Task {
                    if let n { state.play(n, show: entry.item?.title) } else if let i = entry.item { await state.play(any: i) } else if let t = entry.tmdb { await state.play(title: t) }
                    opening = false
                }
            }
            PillButton("Details", symbol: "info.circle") { open() }
        }
        .onFocusChange { if $0 { ambient.home() } else { ambient.inHero = false } }
        .task(id: entry.id) {
            guard let i = entry.item, i.kind == "show" else { return }
            try? await Task.sleep(for: .milliseconds(300))
            guard !Task.isCancelled, let e = try? await state.api?.item(i.id).nextEpisode else { return }
            next = (entry.id, e)
        }
    }

    private func open() { if let i = entry.item { router.open(i) } else if let t = entry.tmdb { router.open(t, state) } }
}

/// The cream Play button, with how far through something is inside it. For a
/// film that isn't out it says when instead, and never plays.
struct PlayButton: View {
    let word: String
    var progress: WatchState?
    var opening = false
    var coming: String?
    var first = false
    let action: () -> Void

    var body: some View {
        let soon = coming != nil
        Press(name: soon ? "Coming soon" : word, first: first, action: action) { on in
            let ink = soon && !on ? Color.wrenCream : .wrenInk
            HStack(spacing: 18) {
                if opening {
                    WrenSpinner(size: 32)
                    Text("Opening…").font(.ui(32, .semibold))
                } else if soon {
                    Image(systemName: "calendar").font(.ui(32, .semibold)).foregroundStyle(on ? Color.wrenInk : .wrenEmberText)
                    Text("Coming soon").font(.ui(32, .semibold))
                    if let c = coming, !c.isEmpty { Text(c).font(.ui(28, .medium)).opacity(0.7) }
                } else {
                    Image(systemName: "play.fill").font(.ui(32, .semibold))
                    Text(word).font(.ui(32, .semibold)).lineLimit(1)
                    if let p = progress, let left = timeLeft(p) {
                        Capsule().fill(Color.wrenInk.opacity(0.2)).frame(width: 92, height: 8)
                            .overlay(alignment: .leading) { Capsule().fill(Color.wrenEmber).frame(width: 92 * min(max(p.fraction, 0.08), 1), height: 8) }
                        Text(left).font(.ui(28, .medium)).opacity(0.7).lineLimit(1)
                    }
                }
            }
            .foregroundStyle(ink)
            .padding(.horizontal, 44).frame(height: 88)
            .background(on ? Color.white : soon ? .wrenCream.opacity(0.12) : .wrenCream.opacity(0.86), in: Capsule())
            .overlay { if soon, !on { Capsule().strokeBorder(Color.wrenCream.opacity(0.18), lineWidth: 2) } }
        }
    }
}

// MARK: Hero entries

extension Item {
    var heroEntry: HeroEntry {
        HeroEntry(id: id, title: kind == "episode" ? (showTitle ?? title) : title, backdrop: backdropPath ?? stillPath,
                  logo: kind == "episode" ? nil : logoPath, meta: metaLine, overview: overview, item: self)
    }
}

extension TitleView {
    var heroEntry: HeroEntry {
        let soon = comingSoon == true ? comingDay(availableOn) ?? "" : nil
        if let item {
            var e = item.heroEntry
            e.backdrop = e.backdrop ?? backdropPath
            e.tmdb = self
            e.coming = soon
            return e
        }
        var parts: [String] = []
        if let year { parts.append(String(year)) }
        parts.append(mediaType == "show" ? "Series" : "Movie")
        if let r = rating, r > 0 { parts.append(String(format: "★ %.1f", r)) }
        return HeroEntry(id: id, title: title, backdrop: backdropPath, meta: parts.joined(separator: " · "), overview: overview, tmdb: self, coming: soon)
    }
}

extension HubCard {
    var heroEntry: HeroEntry { HeroEntry(id: "hub:\(id)", title: name, backdrop: backdropPath, meta: kindLabel, overview: tagline) }
}

extension WrenCollection {
    func heroEntry(count: String?) -> HeroEntry {
        HeroEntry(id: "collection:\(id)", title: name, backdrop: backdropPath, meta: count ?? "", overview: description.isEmpty ? nil : description)
    }
}
