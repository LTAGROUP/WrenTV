import SwiftUI

private var gridColumns: [GridItem] { PosterSize.columns }

// MARK: Collections

/// Every collection, or those for one library.
struct CollectionsView: View {
    @Environment(AppState.self) private var state
    var libraryId: String?
    var embedded = false
    @State private var collections: [WrenCollection]?
    @State private var error: String?

    var body: some View {
        if embedded { grid } else { shelves }
    }

    /// The Collections page: the lists and charts in one row, so they're
    /// never far whatever's under them, then a grid of everything else.
    private var shelves: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 30) {
                PageHeader("Collections", subtitle: collections.map { "\($0.count) collection\($0.count == 1 ? "" : "s")" })
                    .padding(.horizontal, pageGutter)
                    .underMenu()
                if let collections {
                    if collections.isEmpty {
                        ContentUnavailableView("No collections yet", systemImage: "square.stack",
                                               description: Text(state.isAdmin ? "Create collections in the server’s web console." : "Collections the server owner makes show up here."))
                            .padding(.top, 60)
                    }
                    let films = collections.filter { $0.group == "Franchises" }
                    let lists = collections.filter { $0.group != "Franchises" }
                    if !lists.isEmpty {
                        heading("Lists and charts", lists.count)
                        ScrollView(.horizontal, showsIndicators: false) {
                            LazyHStack(alignment: .top, spacing: 20) {
                                ForEach(lists) { c in
                                    NavigationLink(value: c) { CollectionTile(collection: c, width: nil) }
                                        .buttonStyle(PlainPress())
                                        // Four across, wider when there's room.
                                        .containerRelativeFrame(.horizontal) { w, _ in max(280, (w - pageGutter * 2 - 60) / 4) }
                                }
                            }
                            .padding(.horizontal, pageGutter).padding(.vertical, 24)
                        }
                        .padding(.vertical, -36)
                    }
                    if !films.isEmpty {
                        heading("Franchises", films.count)
                        LazyVGrid(columns: [GridItem(.adaptive(minimum: 280), spacing: 20)], alignment: .leading, spacing: 26) {
                            ForEach(films) { c in
                                NavigationLink(value: c) { CollectionTile(collection: c, width: nil) }.buttonStyle(PlainPress())
                            }
                        }
                        .padding(.horizontal, pageGutter)
                        .padding(.top, -14)
                    }
                } else if let error {
                    ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error)).padding(.top, 60)
                } else {
                    WrenSpinner().frame(maxWidth: .infinity).padding(.top, 80)
                }
            }
            .padding(.bottom, 40)
        }
        .pageScroll()
        .background { HeaderArt(path: collections?.first { $0.backdropPath != nil }?.backdropPath) }
        .task(id: "\(libraryId ?? "")|\(state.refreshTick)") { await load() }
    }

    private func heading(_ title: String, _ n: Int) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 9) {
            Text(title).font(.heading(size: 20)).foregroundStyle(Color.wrenCream)
            Text("\(n)").font(.system(size: 13)).foregroundStyle(Color.wrenMuted)
        }
        .padding(.horizontal, pageGutter)
    }

    private func load() async {
        do { collections = try await state.api?.collections(library: libraryId) } catch { self.error = error.localizedDescription }
    }

    /// A library's collections, on its page.
    private var grid: some View {
        ScrollView {
            if let collections {
                if collections.isEmpty {
                    ContentUnavailableView("No collections yet", systemImage: "square.stack",
                                           description: Text(state.isAdmin ? "Create collections in the server's web console." : "Collections the server owner makes show up here."))
                        .padding(.top, 100)
                } else {
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 280), spacing: 20)], alignment: .leading, spacing: 26) {
                        ForEach(collections) { c in
                            NavigationLink(value: c) { CollectionTile(collection: c, width: nil) }
                                .buttonStyle(PlainPress())
                        }
                    }
                    .padding(.horizontal, pageGutter).padding(.vertical, 28)
                }
            } else if let error {
                ContentUnavailableView("Couldn't load", systemImage: "exclamationmark.triangle", description: Text(error))
                    .padding(.top, 100)
            } else {
                ProgressView().frame(maxWidth: .infinity).padding(.top, 160)
            }
        }
        .task(id: "\(libraryId ?? "")|\(state.refreshTick)") { await load() }
    }
}

/// A collection's wide tile. Under the pointer its art darkens and the first
/// of its titles rise from the bottom.
struct CollectionTile: View {
    @Environment(AppState.self) private var state
    @Environment(\.accessibilityReduceMotion) private var still
    let collection: WrenCollection
    /// nil fills whatever it's put in.
    var width: CGFloat? = PosterSize.width(280)
    @State private var hover = false
    @State private var posters: [CGImage] = []

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Color.wrenRaised
                .aspectRatio(16 / 9, contentMode: .fit)
                .overlay { RemoteImage(url: state.api?.imageURL(collection.backdropPath ?? collection.posterPath, size: "w780")) }
                .overlay { if !posters.isEmpty { PosterFan(posters: posters, up: hover, still: still) } }
                .overlay(alignment: .topLeading) {
                    if collection.active == false { CardTag("Out of season", quiet: true).padding(9) }
                }
                .clipped()
                .hoverLift()
            Text(collection.name.replacingOccurrences(of: " Collection", with: "", options: [.anchored, .backwards]))
                .font(.heading(size: 15)).foregroundStyle(Color.wrenCream).lineLimit(1).padding(.top, 10)
            Text("\(collection.itemCount ?? 0) title\(collection.itemCount == 1 ? "" : "s")")
                .font(.system(size: 12)).foregroundStyle(Color.wrenMuted).padding(.top, 1)
        }
        .frame(width: width)
        .contentShape(Rectangle())
        .cardHover { hover = $0 }
        // Fetched as the tile comes into view, so they're there to rise.
        .task(id: collection.posters) {
            guard let api = state.api, let paths = collection.posters, !paths.isEmpty else { return }
            await show(paths, api)
        }
        // An older server doesn't list them: ask for the collection's page.
        .task(id: hover) {
            guard hover, posters.isEmpty, collection.posters == nil, let api = state.api else { return }
            let pager = CollectionPager.of(collection.id, sort: "")
            await pager.start(api, refresh: state.refreshTick)
            await show(pager.entries.compactMap { $0.item?.posterPath ?? $0.posterPath }, api)
        }
    }

    private func show(_ paths: [String], _ api: WrenTVAPI) async {
        let loads = paths.prefix(3).compactMap { api.imageURL($0, size: "w185") }.map { u in Task { await ArtworkCache.shared.image(u) } }
        var got: [CGImage] = []
        for l in loads { if let image = await l.value { got.append(image) } }
        if !Task.isCancelled { posters = got }
    }
}

/// Posters waiting under a tile's edge that rise over its darkened art. Core
/// Animation moves them, so it stays smooth while the page is busy.
private struct PosterFan: NSViewRepresentable {
    let posters: [CGImage]
    let up: Bool
    let still: Bool

    func makeNSView(context: Context) -> Fan { Fan() }
    func updateNSView(_ v: Fan, context: Context) {
        v.show(posters)
        v.set(up: up, animated: !still)
    }

    final class Fan: NSView {
        private let shade = CAGradientLayer()
        private var cards: [CALayer] = []
        private var up = false
        private var waiting: Bool?

        override init(frame: NSRect) {
            super.init(frame: frame)
            wantsLayer = true
            layer?.masksToBounds = true
            let dark = NSColor(Color.wrenBackground)
            shade.colors = [dark.withAlphaComponent(0.8).cgColor, dark.withAlphaComponent(0.15).cgColor] // bottom, top
            shade.opacity = 0
            layer?.addSublayer(shade)
        }

        required init?(coder: NSCoder) { nil }

        override func hitTest(_ point: NSPoint) -> NSView? { nil }

        func show(_ images: [CGImage]) {
            guard images.count != cards.count || zip(images, cards).contains(where: { ($1.sublayers?.first?.contents as AnyObject?) !== $0 }) else { return }
            cards.forEach { $0.removeFromSuperlayer() }
            cards = images.map { image in
                let card = CALayer(), art = CALayer()
                card.shadowColor = NSColor.black.cgColor
                card.shadowOpacity = 0.6
                card.shadowRadius = 11
                card.shadowOffset = CGSize(width: 0, height: -8)
                art.contents = image
                art.contentsGravity = .resizeAspectFill
                art.minificationFilter = .trilinear
                art.cornerRadius = 8
                art.cornerCurve = .continuous
                art.masksToBounds = true
                art.borderWidth = 1
                art.borderColor = NSColor.white.withAlphaComponent(0.14).cgColor
                card.addSublayer(art)
                layer?.addSublayer(card)
                return card
            }
            needsLayout = true
        }

        override func layout() {
            super.layout()
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            shade.frame = bounds
            let h = bounds.height * 0.78, w = h * 2 / 3
            for (i, card) in cards.enumerated() {
                card.bounds = CGRect(x: 0, y: 0, width: w, height: h)
                // A given shape, or the shadow is worked out again every frame.
                card.shadowPath = CGPath(roundedRect: card.bounds, cornerWidth: 8, cornerHeight: 8, transform: nil)
                card.sublayers?.first?.frame = card.bounds
                card.position = spot(i, up: up)
            }
            CATransaction.commit()
            if !bounds.isEmpty, waiting != nil {
                DispatchQueue.main.async { [self] in if let animated = waiting { set(up: true, animated: animated) } }
            }
        }

        private func spot(_ i: Int, up: Bool) -> CGPoint {
            let h = bounds.height * 0.78, w = h * 2 / 3
            let left = (bounds.width - w * CGFloat(cards.count) - 12 * CGFloat(cards.count - 1)) / 2
            // Down, it's under the edge with its shadow.
            return CGPoint(x: left + w / 2 + CGFloat(i) * (w + 12), y: up ? bounds.height * 0.89 - h / 2 : -h / 2 - 24)
        }

        func set(up: Bool, animated: Bool) {
            // Made with the pointer already resting here: it has no size yet.
            if bounds.isEmpty { return waiting = up ? animated : nil }
            waiting = nil
            guard up != self.up else { return }
            self.up = up
            // Posters that come after the pointer rise too, once they have a place.
            layoutSubtreeIfNeeded()
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            func move(_ l: CALayer, _ key: String, to value: Any, after delay: Double) {
                let from = l.presentation()?.value(forKey: key) ?? l.value(forKey: key)
                l.setValue(value, forKey: key)
                guard animated, window != nil else { return l.removeAnimation(forKey: key) }
                let a = CABasicAnimation(keyPath: key)
                a.fromValue = from
                a.toValue = value
                a.duration = up ? 0.34 : 0.22
                a.beginTime = l.convertTime(CACurrentMediaTime(), from: nil) + delay
                a.fillMode = .backwards
                a.timingFunction = CAMediaTimingFunction(controlPoints: 0.2, 0.8, 0.2, 1)
                l.add(a, forKey: key)
            }
            move(shade, "opacity", to: Float(up ? 1 : 0), after: 0)
            for (i, card) in cards.enumerated() { move(card, "position", to: NSValue(point: spot(i, up: up)), after: up ? Double(i) * 0.03 : 0) }
            CATransaction.commit()
        }
    }
}

extension WrenCollection {
    var heroEntry: HeroEntry {
        HeroEntry(id: "collection:\(id)", title: name,
                  meta: [itemCount.map { "\($0) title\($0 == 1 ? "" : "s")" }, kindLabel].compactMap { $0 }.joined(separator: "  ·  "),
                  overview: description.isEmpty ? nil : description, backdrop: backdropPath, target: .collection(self))
    }
}

struct CollectionDetailView: View {
    @Environment(AppState.self) private var state
    let seed: WrenCollection
    @State private var sort = ""
    @State private var shuffled: TitleView?

    /// One shelf in the collection's order, a page at a time.
    private var pager: CollectionPager { CollectionPager.of(seed.id, sort: sort) }
    private var collection: WrenCollection { pager.collection ?? seed }

    var body: some View {
        let pager = pager
        CinematicPage(fallback: hero, label: collection.group == "Franchises" ? "Franchise" : "Collection", fixed: true) {
            if let first = pager.entries.first(where: { $0.comingSoon != true && ($0.item != nil || state.canStream) })?.heroEntry {
                HeroActions(entry: first, word: "Play first")
                RoundButton("shuffle", "Shuffle") {
                    shuffled = pager.entries.filter { $0.comingSoon != true && ($0.item != nil || state.canStream) }.randomElement()
                }
            }
        } rows: {
            VStack(alignment: .leading, spacing: 22) {
                HStack(spacing: 8) {
                    PickChip(id: "sort", symbol: "arrow.up.arrow.down", options: [("", "Collection order")] + SortMenu.options, selection: $sort)
                    if pager.total > 0 { Text("\(pager.total) title\(pager.total == 1 ? "" : "s")").font(.system(size: 13)).foregroundStyle(Color.wrenMuted).padding(.leading, 6) }
                }
                if let e = collection.syncError, !e.isEmpty, state.isAdmin {
                    Label(e, systemImage: "exclamationmark.triangle").font(.system(size: 12.5)).foregroundStyle(Color.wrenWarn)
                }
                if !pager.entries.isEmpty {
                    LazyVGrid(columns: gridColumns, alignment: .leading, spacing: 26) {
                        ForEach(Array(pager.entries.enumerated()), id: \.element.entryKey) { i, t in
                            card(t).onAppear { if let api = state.api { pager.appeared(i, api) } }
                        }
                    }
                    if pager.error != nil, let api = state.api {
                        Button { pager.retry(api) } label: { Label("Couldn’t load more. Try again", systemImage: "arrow.clockwise") }
                            .buttonStyle(.softCapsule).frame(maxWidth: .infinity)
                    } else if !pager.done {
                        ProgressView().frame(maxWidth: .infinity)
                    }
                } else if let error = pager.error {
                    ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error))
                } else if pager.done {
                    ContentUnavailableView("Nothing in this collection yet", systemImage: "square.stack")
                } else {
                    WrenSpinner().frame(maxWidth: .infinity).padding(.top, 60)
                }
            }
            .padding(.horizontal, pageGutter).padding(.top, 8).padding(.bottom, 40)
        }
        .task(id: "\(seed.id)|\(sort)|\(state.refreshTick)") {
            if let api = state.api { await pager.start(api, refresh: state.refreshTick) }
        }
        .task(id: shuffled?.entryKey) {
            guard let t = shuffled else { return }
            shuffled = nil
            await state.play(title: t)
        }
    }

    /// Until something is hovered, the hero shows the collection itself.
    private var hero: HeroEntry {
        var meta: [String] = []
        if !pager.countLabel.isEmpty { meta.append(pager.countLabel) }
        meta.append(collection.kindLabel)
        if !collection.visibleFrom.isEmpty { meta.append("Visible \(collection.visibleFrom) – \(collection.visibleUntil)") }
        return HeroEntry(id: "collection:\(collection.id)", title: collection.name, meta: meta.joined(separator: "  ·  "),
                         overview: collection.description.isEmpty ? nil : collection.description, backdrop: collection.backdropPath)
    }

    @ViewBuilder
    private func card(_ t: TitleView) -> some View {
        if let item = t.item {
            NavigationLink(value: item) { PosterCard(item: item) }
                .buttonStyle(.plain).handPointer()
                .rightClickMenu { ItemContextMenu(item: item) }
        } else {
            TitleCard(title: t)
        }
    }
}

// MARK: Genres

struct GenresView: View {
    @Environment(AppState.self) private var state
    var libraryId: String?
    var embedded = false
    @State private var genres: [GenreCount]?

    var body: some View {
        ScrollView {
            if let genres {
                if genres.isEmpty {
                    ContentUnavailableView("No genres yet", systemImage: "tag", description: Text("Genres come from TMDB once titles are matched."))
                        .padding(.top, 100)
                }
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 230, maximum: 320), spacing: 18)], alignment: .leading, spacing: 18) {
                    ForEach(genres) { g in
                        NavigationLink(value: GenreRoute(genre: g.genre, libraryId: libraryId)) { GenreTile(genre: g) }
                            .buttonStyle(.plain).handPointer()
                    }
                }
                .padding(.horizontal, pageGutter).padding(.vertical, 28)
            } else {
                ProgressView().frame(maxWidth: .infinity).padding(.top, 160)
            }
        }
        .task(id: "\(libraryId ?? "")|\(state.refreshTick)") {
            genres = (try? await state.api?.genres(library: libraryId)) ?? []
        }
    }
}

private struct GenreTile: View {
    @Environment(AppState.self) private var state
    let genre: GenreCount

    var body: some View {
        ZStack(alignment: .bottomLeading) {
            RemoteImage(url: state.api?.imageURL(genre.backdropPath, size: "w780"))
                .frame(height: 130)
                .frame(maxWidth: .infinity)
                .clipped()
                .overlay(LinearGradient(colors: [.black.opacity(0.1), .black.opacity(0.8)], startPoint: .top, endPoint: .bottom))
            VStack(alignment: .leading, spacing: 2) {
                Text(genre.genre).font(.heading(.title3))
                Text(countLabel).font(.caption).foregroundStyle(.secondary)
            }
            .padding(14)
        }
        .hoverLift(cornerRadius: 12)
    }

    private var countLabel: String {
        var parts: [String] = []
        if genre.movies > 0 { parts.append("\(genre.movies) movie\(genre.movies == 1 ? "" : "s")") }
        if genre.shows > 0 { parts.append("\(genre.shows) show\(genre.shows == 1 ? "" : "s")") }
        return parts.joined(separator: " · ")
    }
}

struct GenreItemsView: View {
    @Environment(AppState.self) private var state
    let route: GenreRoute
    @AppStorage("genreSort") private var sort = "title"
    @State private var kind = ""
    @State private var unwatched = false
    @State private var items: [Item]?

    var body: some View {
        ScrollView {
            PageHeader(route.genre, subtitle: items.map { "\($0.count) title\($0.count == 1 ? "" : "s")" }) {
                Chip("All", selected: kind == "") { kind = "" }
                Chip("Movies", selected: kind == "movie") { kind = "movie" }
                Chip("TV Shows", selected: kind == "show") { kind = "show" }
                Chip("Hide watched", selected: unwatched) { unwatched.toggle() }
                SortMenu(sort: $sort)
            }
            .padding(.horizontal, pageGutter)
            .underMenu()
            if let items {
                LazyVGrid(columns: gridColumns, alignment: .leading, spacing: 26) {
                    ForEach(items) { item in
                        NavigationLink(value: item) { PosterCard(item: item) }
                            .buttonStyle(.plain).handPointer()
                            .rightClickMenu { ItemContextMenu(item: item) }
                    }
                }
                .padding(.horizontal, pageGutter).padding(.vertical, 28)
                if items.isEmpty {
                    ContentUnavailableView("Nothing matches", systemImage: "line.3.horizontal.decrease.circle")
                }
            } else {
                ProgressView().frame(maxWidth: .infinity).padding(.top, 160)
            }
        }
        .pageScroll()
        .background { HeaderArt(path: items?.first { $0.backdropPath != nil }?.backdropPath) }
        .task(id: "\(route.genre)|\(route.libraryId ?? "")|\(kind)|\(sort)|\(unwatched)|\(state.refreshTick)") {
            items = (try? await state.api?.genreItems(route.genre, library: route.libraryId, kind: kind.isEmpty ? nil : kind,
                                                      sort: sort, unwatched: unwatched))?.items ?? []
        }
    }
}

struct SortMenu: View {
    @Binding var sort: String
    var options = SortMenu.options

    static let options: [(String, String)] = [
        ("title", "Title"), ("added", "Recently added"), ("year", "Year (newest)"), ("year_asc", "Year (oldest)"), ("rating", "Rating"),
    ]

    var body: some View { PickChip(id: "sort", symbol: "arrow.up.arrow.down", options: options, selection: $sort) }
}
