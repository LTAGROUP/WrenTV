import SwiftUI


// MARK: Collections

/// Every collection, or those for one library.
struct CollectionsView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    var libraryId: String?
    var embedded = false
    @State private var collections: [WrenCollection]?
    @State private var error: String?

    var body: some View {
        ScrollView {
            if let collections {
                if collections.isEmpty {
                    ContentUnavailableView("No collections yet", systemImage: "square.stack",
                                           description: Text(state.isAdmin ? "Create collections in the server’s web console: hand-picked, smart rules, or synced from TMDB." : "Collections the server owner makes show up here."))
                        .padding(.top, 100)
                } else if !embedded {
                    let films = collections.filter { $0.group == "Franchises" }, lists = collections.filter { $0.group != "Franchises" }
                    VStack(alignment: .leading, spacing: 30) {
                        tiles("Lists and charts", lists)
                        tiles("Franchises", films)
                    }
                    .padding(.vertical, 12)
                } else {
                    LazyVGrid(columns: m.columns, alignment: .leading, spacing: m.rowSpacing) {
                        ForEach(collections) { c in
                            NavigationLink(value: c) { CollectionCard(collection: c, width: m.compact ? 104 : 150) }
                                .buttonStyle(.plain)
                        }
                    }
                    .padding(m.gutter)
                }
            } else if let error {
                ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error))
                    .padding(.top, 100)
            } else {
                WrenSpinner().frame(maxWidth: .infinity).padding(.top, 160)
            }
        }
        .modifier(TitleIfStandalone(title: "Collections", standalone: !embedded))
        .task(id: "\(libraryId ?? "")|\(state.refreshTick)") {
            do { collections = try await state.api?.collections(library: libraryId) } catch { self.error = error.localizedDescription }
        }
    }

    @ViewBuilder
    private func tiles(_ title: String, _ list: [WrenCollection]) -> some View {
        if !list.isEmpty {
            VStack(alignment: .leading, spacing: 12) {
                Text(title).font(.heading(.title3))
                LazyVGrid(columns: [GridItem(.adaptive(minimum: m.compact ? 280 : 230), spacing: 16)], alignment: .leading, spacing: 20) {
                    ForEach(list) { c in NavigationLink(value: c) { CollectionTile(collection: c) }.buttonStyle(PlainPress()) }
                }
            }
            .padding(.horizontal, m.gutter)
        }
    }
}

/// A collection's artwork, with its first few posters fanned over it.
struct CollectionTile: View {
    @Environment(AppState.self) private var state
    let collection: WrenCollection

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Color.wrenRaised.aspectRatio(16 / 9, contentMode: .fit)
                .overlay { RemoteImage(url: state.api?.imageURL(collection.backdropPath ?? collection.posterPath, size: "w780")) }
                .overlay {
                    if let posters = collection.posters, posters.count > 1 {
                        LinearGradient(colors: [.wrenBackground.opacity(0.1), .wrenBackground.opacity(0.6)], startPoint: .top, endPoint: .bottom)
                        fan(Array(posters.prefix(3)))
                    }
                }
                .overlay(alignment: .topLeading) { if collection.active == false { CardTag("Out of season", quiet: true).padding(8) } }
                .clipShape(RoundedRectangle(cornerRadius: 12))
            Text(collection.name).font(.subheadline.weight(.semibold)).lineLimit(1).padding(.top, 6)
            Text("\(collection.itemCount ?? 0) title\(collection.itemCount == 1 ? "" : "s")").font(.footnote).foregroundStyle(Color.wrenMuted)
        }
        .contentShape(Rectangle())
    }

    private func fan(_ posters: [String]) -> some View {
        GeometryReader { g in
            let w = g.size.width * 0.23
            ZStack {
                ForEach(Array(posters.enumerated()), id: \.offset) { i, p in
                    // The first in the middle and in front.
                    let side: CGFloat = i == 0 ? 0 : i == 1 ? -1 : 1
                    RemoteImage(url: state.api?.imageURL(p, size: "w300"))
                        .frame(width: w, height: w * 1.5).clipShape(RoundedRectangle(cornerRadius: 6))
                        .shadow(color: .black.opacity(0.5), radius: 6, y: 3)
                        .rotationEffect(.degrees(side * 7))
                        .offset(x: side * w * 0.92, y: side == 0 ? 0 : w * 0.12)
                        .zIndex(side == 0 ? 1 : 0)
                }
            }
            .frame(width: g.size.width, height: g.size.height)
            .offset(y: g.size.height * 0.22)
        }
    }
}

struct CollectionCard: View {
    @Environment(AppState.self) private var state
    let collection: WrenCollection
    var width: CGFloat = 150

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ZStack {
                // Two offset cards behind the poster read as a stack.
                RoundedRectangle(cornerRadius: 8).fill(.white.opacity(0.05))
                    .frame(width: width - 16, height: width * 1.5)
                    .offset(y: -8)
                RoundedRectangle(cornerRadius: 8).fill(.white.opacity(0.08))
                    .frame(width: width - 8, height: width * 1.5)
                    .offset(y: -4)
                RemoteImage(url: state.api?.imageURL(collection.posterPath))
                    .frame(width: width, height: width * 1.5)
                    .overlay {
                        if collection.posterPath == nil {
                            VStack(spacing: 8) {
                                Image(systemName: "square.stack").font(.title)
                                Text(collection.name).font(.headline).multilineTextAlignment(.center)
                            }
                            .foregroundStyle(.secondary)
                            .padding(8)
                        }
                    }
                    .overlay(alignment: .bottom) {
                        if collection.showOnHome || collection.active == false {
                            Text(collection.active == false ? "OUT OF SEASON" : "ON HOME")
                                .font(.system(size: 9, weight: .bold)).kerning(0.6)
                                .padding(.vertical, 4)
                                .frame(maxWidth: .infinity)
                                .background(.black.opacity(0.7))
                        }
                    }
                    .clipShape(RoundedRectangle(cornerRadius: 8))
                    .hoverLift()
            }
            .padding(.top, 8)
            Text(collection.name).font(.callout).lineLimit(1)
            Text("\(collection.itemCount ?? 0) title\(collection.itemCount == 1 ? "" : "s") · \(collection.kindLabel)")
                .font(.caption).foregroundStyle(.secondary)
        }
        .frame(width: width)
        .contentShape(Rectangle())
    }
}

struct CollectionDetailView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let seed: WrenCollection
    @State private var sort = ""
    @State private var opening = false

    private static let orders: [(String, String)] = [
        ("", "Collection order"), ("title", "Title"), ("added", "Recently added"), ("year", "Year (newest)"), ("year_asc", "Year (oldest)"), ("rating", "Rating"),
    ]

    /// One shelf in the collection's order, a page at a time.
    private var pager: CollectionPager { CollectionPager.of(seed.id, sort: sort) }
    private var collection: WrenCollection { pager.collection ?? seed }

    var body: some View {
        let pager = pager
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                HeroBox(backdrop: collection.backdropPath ?? pager.entries.first { $0.backdropPath != nil }?.backdropPath, small: true) {
                    Eyebrow(collection.group ?? "Collection")
                    Text(collection.name).font(.heading(size: m.heroTitle)).lineLimit(3)
                    Text(meta).font(.subheadline).foregroundStyle(Color.wrenCream.opacity(0.8)).padding(.top, 8)
                    if !collection.description.isEmpty {
                        Text(collection.description).font(.subheadline).foregroundStyle(Color.wrenCream.opacity(0.86)).lineLimit(3)
                            .fixedSize(horizontal: false, vertical: true).padding(.top, 8)
                    }
                    if state.isAdmin, let warning = collection.syncError, !warning.isEmpty {
                        Label(warning, systemImage: "exclamationmark.triangle").font(.footnote).foregroundStyle(Color.wrenWarn).padding(.top, 8)
                    }
                    let playable = pager.entries.filter { $0.comingSoon != true && ($0.item != nil || state.canStream) }
                    if !playable.isEmpty {
                        HStack(spacing: 10) {
                            Button { play(playable.first) } label: { Label("Play first", systemImage: "play.fill") }.buttonStyle(.primaryCapsule)
                            if playable.count > 1 {
                                Button { play(playable.randomElement()) } label: { Label("Shuffle", systemImage: "shuffle") }.buttonStyle(.glassCapsule)
                            }
                        }
                        .disabled(opening)
                        .padding(.top, 16)
                    }
                }
                ChipMenu(symbol: "arrow.up.arrow.down", options: Self.orders, selection: $sort)
                    .padding(.horizontal, m.gutter).padding(.top, 14)
                if !pager.entries.isEmpty {
                    LazyVGrid(columns: m.columns, alignment: .leading, spacing: m.rowSpacing) {
                        ForEach(Array(pager.entries.enumerated()), id: \.element.entryKey) { i, t in
                            card(t).onAppear { if let api = state.api { pager.appeared(i, api) } }
                        }
                    }
                    .padding(.horizontal, m.gutter).padding(.top, 16).padding(.bottom, 24)
                    if pager.error != nil, let api = state.api {
                        Button { pager.retry(api) } label: { Label("Couldn’t load more. Try again", systemImage: "arrow.clockwise") }
                            .buttonStyle(.softCapsule).frame(maxWidth: .infinity).padding(.bottom, 24)
                    }
                } else if let error = pager.error {
                    ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error))
                } else if pager.done {
                    ContentUnavailableView("Nothing in this collection yet", systemImage: "square.stack")
                } else {
                    WrenSpinner().frame(maxWidth: .infinity).padding(.top, 60)
                }
            }
        }
        .ignoresSafeArea(edges: .top)
        .artworkPage()
        .navigationTitle("")
        .navigationBarTitleDisplayMode(.inline)
        .toolbarBackground(.hidden, for: .navigationBar)
        .task(id: "\(seed.id)|\(sort)|\(state.refreshTick)") {
            if let api = state.api { await pager.start(api, refresh: state.refreshTick) }
        }
    }

    private var meta: String {
        var parts = [pager.countLabel.isEmpty ? collection.itemCount.map { "\($0) titles" } ?? "" : pager.countLabel]
        if !collection.visibleFrom.isEmpty { parts.append("Visible \(collection.visibleFrom) – \(collection.visibleUntil)") }
        return parts.filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private func play(_ t: TitleView?) {
        guard let t else { return }
        opening = true
        Task {
            await state.play(title: t)
            opening = false
        }
    }

    @ViewBuilder
    private func card(_ t: TitleView) -> some View {
        if let item = t.item {
            NavigationLink(value: item) { PosterCard(item: item, fill: true) }
                .buttonStyle(.plain)
                .contextMenu { ItemContextMenu(item: item) }
        } else {
            TitleCard(title: t, fill: true)
        }
    }
}

// MARK: Genres

struct GenresView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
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
                LazyVGrid(columns: [GridItem(.adaptive(minimum: m.compact ? 150 : 230, maximum: 320), spacing: m.compact ? 12 : 18)], alignment: .leading, spacing: 18) {
                    ForEach(genres) { g in
                        NavigationLink(value: GenreRoute(genre: g.genre, libraryId: libraryId)) { GenreTile(genre: g) }
                            .buttonStyle(.plain)
                    }
                }
                .padding(m.gutter)
            } else {
                WrenSpinner().frame(maxWidth: .infinity).padding(.top, 160)
            }
        }
        .modifier(TitleIfStandalone(title: "Genres", standalone: !embedded))
        .task(id: "\(libraryId ?? "")|\(state.refreshTick)") {
            genres = (try? await state.api?.genres(library: libraryId)) ?? []
        }
    }
}

private struct GenreTile: View {
    @Environment(AppState.self) private var state
    let genre: GenreCount
    @State private var hover = false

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
        .clipShape(RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).stroke(hover ? Color.wrenEmber : .white.opacity(0.08), lineWidth: hover ? 2 : 1))
        .onHover { hover = $0 }
        .animation(.easeOut(duration: 0.15), value: hover)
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
    @Environment(\.metrics) private var m
    let route: GenreRoute
    @AppStorage("genreSort") private var sort = "title"
    @State private var kind = ""
    @State private var unwatched = false
    @State private var items: [Item]?

    var body: some View {
        ScrollView {
            if let items {
                LazyVGrid(columns: m.columns, alignment: .leading, spacing: m.rowSpacing) {
                    ForEach(items) { item in
                        NavigationLink(value: item) { PosterCard(item: item, fill: true) }
                            .buttonStyle(.plain)
                            .contextMenu { ItemContextMenu(item: item) }
                    }
                }
                .padding(m.gutter)
                if items.isEmpty {
                    ContentUnavailableView("Nothing matches", systemImage: "line.3.horizontal.decrease.circle")
                }
            } else {
                WrenSpinner().frame(maxWidth: .infinity).padding(.top, 160)
            }
        }
        .navigationTitle(route.genre)
        .navigationSubtitleIfAvailable(items.map { "\($0.count) title\($0.count == 1 ? "" : "s")" } ?? "")
        .toolbar {
            Picker("Show", selection: $kind) {
                Text("All").tag("")
                Text("Movies").tag("movie")
                Text("Shows").tag("show")
            }
            .pickerStyle(.segmented)
            .help("Movies or shows")
            Toggle(isOn: $unwatched) { Label("Unwatched", systemImage: "eye.slash") }
                .help("Only unwatched")
            SortMenu(sort: $sort)
        }
        .task(id: "\(route.genre)|\(route.libraryId ?? "")|\(kind)|\(sort)|\(unwatched)|\(state.refreshTick)") {
            items = (try? await state.api?.genreItems(route.genre, library: route.libraryId, kind: kind.isEmpty ? nil : kind,
                                                      sort: sort, unwatched: unwatched))?.items ?? []
        }
    }
}

/// A toolbar menu for ordering titles.
struct SortMenu: View {
    @Binding var sort: String

    static let options: [(String, String)] = [
        ("title", "Title"), ("added", "Recently added"), ("year", "Year (newest)"), ("year_asc", "Year (oldest)"), ("rating", "Rating"),
    ]

    var body: some View {
        Menu {
            Picker("Sort", selection: $sort) {
                ForEach(Self.options, id: \.0) { Text($0.1).tag($0.0) }
            }
            .pickerStyle(.inline)
        } label: {
            Label("Sort: \(Self.options.first { $0.0 == sort }?.1 ?? "Title")", systemImage: "arrow.up.arrow.down")
                .labelStyle(.titleAndIcon)
        }
        .help("Sort")
    }
}

/// Sets the navigation title only when the view isn't a tab inside another page.
private struct TitleIfStandalone: ViewModifier {
    let title: String
    let standalone: Bool

    func body(content: Content) -> some View {
        if standalone { content.navigationTitle(title) } else { content }
    }
}
