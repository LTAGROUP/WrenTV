import SwiftUI

/// A TMDB title: links to the library item when the server has it. Without
/// it, streaming servers open it to play; others link to TMDB.
struct TitleCard: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let title: TitleView
    var rank: Int?
    var width: CGFloat?
    var fill = false

    var body: some View {
        if let item = title.item {
            NavigationLink(value: item) { card }
                .buttonStyle(.plain)
                .contextMenu { ItemContextMenu(item: item) }
        } else if state.canStream {
            NavigationLink(value: StreamTitleRoute(tmdbId: title.tmdbId, mediaType: title.mediaType, title: title.title)) { card }
                .buttonStyle(.plain)
                .contextMenu { TitleContextMenu(title: title) }
        } else {
            Link(destination: title.tmdbURL) { card }
                .buttonStyle(.plain)
                .help("Not in your library — opens TMDB")
        }
    }

    private var card: some View {
        VStack(alignment: .leading, spacing: 6) {
            Color.clear
                .aspectRatio(2 / 3, contentMode: .fit)
                .overlay { RemoteImage(url: state.api?.imageURL(title.posterPath)) }
                .overlay {
                    if title.posterPath == nil {
                        Text(title.title).font(.headline).multilineTextAlignment(.center).padding(8)
                    }
                }
                .overlay(alignment: .topLeading) {
                    if let rank {
                        Text("\(rank)")
                            .font(.caption.bold().monospacedDigit())
                            .padding(.horizontal, 7).padding(.vertical, 3)
                            .background(.black.opacity(0.7), in: RoundedRectangle(cornerRadius: 5))
                            .padding(6)
                    }
                }
                .overlay(alignment: .topTrailing) {
                    if title.item?.isWatched == true || title.item == nil && title.watched == true {
                        WatchedTick().padding(7)
                    }
                }
                .overlay(alignment: .bottom) {
                    if title.item == nil && !state.canStream {
                        Text("Not in library")
                            .font(.caption2.weight(.semibold))
                            .padding(.vertical, 4)
                            .frame(maxWidth: .infinity)
                            .background(.black.opacity(0.7))
                    } else if let p = title.item?.progress, title.item?.inProgress == true {
                        ProgressStrip(fraction: p.fraction)
                    }
                }
                .clipShape(RoundedRectangle(cornerRadius: 10))
                .opacity(title.item == nil && !state.canStream ? 0.8 : 1)
                .hoverLift()
            Text(title.title).font(.subheadline.weight(.medium)).lineLimit(1)
            let sub = [title.role ?? "", title.year.map(String.init) ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
            if title.comingSoon == true {
                Text(comingDay(title.availableOn).map { "At home \($0)" } ?? "Coming soon").font(.footnote).foregroundStyle(Color.wrenWarn).lineLimit(1)
            } else if !sub.isEmpty {
                Text(sub).font(.footnote).foregroundStyle(Color.wrenMuted).lineLimit(1)
            }
        }
        .frame(width: fill ? nil : (width ?? m.poster))
        .frame(maxWidth: fill ? .infinity : nil, alignment: .leading)
        .contentShape(Rectangle())
    }
}

/// Rotten Tomatoes, IMDb, Metacritic and TMDB scores.
struct RatingsRow: View {
    let ratings: Ratings

    var body: some View {
        HStack(spacing: 16) {
            if let i = ratings.imdb, i > 0 { score("IMDb", String(format: "%.1f", i)) }
            if let rt = ratings.rottenTomatoes, rt > 0 { score("Rotten Tomatoes", "\(rt)%") }
            if let mc = ratings.metacritic, mc > 0 { score("Metacritic", "\(mc)") }
            if ratings.imdb ?? 0 == 0, let t = ratings.tmdb, t > 0 { score("TMDB", String(format: "%.1f", t)) }
        }
        .lineLimit(1)
        .minimumScaleFactor(0.75)
    }

    private func score(_ name: String, _ value: String) -> some View {
        HStack(spacing: 5) {
            Text(name).font(.footnote).foregroundStyle(Color.wrenMuted)
            Text(value).font(.subheadline.weight(.bold))
        }
        .accessibilityElement(children: .combine)
    }
}

struct CastShelf: View {
    @Environment(AppState.self) private var state
    let cast: [CastMember]

    var body: some View {
        Shelf(title: "Cast") {
            ForEach(Array(cast.enumerated()), id: \.offset) { _, c in
                if let id = c.id {
                    NavigationLink(value: PersonRoute(id: id, name: c.name)) { face(c) }
                        .buttonStyle(.plain)
                } else {
                    face(c)
                }
            }
        }
    }

    private func face(_ c: CastMember) -> some View {
                VStack(spacing: 6) {
                    RemoteImage(url: state.api?.imageURL(c.profilePath, size: "w185"))
                        .overlay {
                            if c.profilePath == nil {
                                Text(initials(c.name)).font(.heading(.title2)).foregroundStyle(.secondary)
                            }
                        }
                        .frame(width: 96, height: 96)
                        .clipShape(Circle())
                        .overlay(Circle().stroke(.white.opacity(0.12)))
                    Text(c.name).font(.callout.weight(.medium)).lineLimit(1)
                    if let ch = c.character, !ch.isEmpty {
                        Text(ch).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                    }
                }
                .frame(width: 112)
                .contentShape(Rectangle())
                .hoverLift()
    }

    private func initials(_ name: String) -> String {
        name.split(separator: " ").prefix(2).compactMap(\.first).map(String.init).joined()
    }
}

/// An actor or crew member: photo, details and biography over their
/// artwork, then rows of what they're in with the role under each title.
struct PersonView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let route: PersonRoute
    @State private var person: Person?
    @State private var error: String?
    @State private var bioOpen = false

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                header
                if let p = person {
                    VStack(alignment: .leading, spacing: 30) {
                        ForEach(p.rows, id: \.title) { r in
                            Shelf(title: r.title, subtitle: "\(r.credits.count)") {
                                ForEach(r.credits.uniqued()) { TitleCard(title: $0) }
                            }
                        }
                        if p.rows.isEmpty {
                            ContentUnavailableView("No movies or shows listed", systemImage: "film")
                        }
                    }
                    .padding(.vertical, 20)
                } else if let error {
                    ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error))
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
        .task(id: route.id) {
            do {
                person = try await state.api?.person(route.id)
            } catch is CancellationError {
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 0) {
            hero
            if let bio = person?.biography, !bio.isEmpty {
                VStack(alignment: .leading, spacing: 6) {
                    Text(bio).foregroundStyle(.secondary).lineLimit(bioOpen ? nil : 4).frame(maxWidth: 760, alignment: .leading)
                    Button(bioOpen ? "Less" : "More") { withAnimation { bioOpen.toggle() } }.font(.callout.weight(.semibold))
                }
                .padding(.horizontal, m.gutter)
                .padding(.top, 8)
            }
        }
    }

    private var hero: some View {
        HeroBox(backdrop: person?.backdropPath, small: true) {
            let face = RemoteImage(url: state.api?.imageURL(person?.profilePath, size: "w500"))
                .frame(width: 116, height: 116).clipShape(Circle())
                .overlay(Circle().strokeBorder(.white.opacity(0.14)))
            face.padding(.bottom, 16)
            if let k = person?.knownFor, !k.isEmpty { Eyebrow(k) }
            Text(person?.name ?? route.name).font(.heading(size: m.heroTitle)).lineLimit(2)
            let facts = (person?.facts ?? []).filter { !$0.hasPrefix("Known for") }
            if !facts.isEmpty { Text(facts.joined(separator: " · ")).font(.subheadline).foregroundStyle(Color.wrenCream.opacity(0.8)).padding(.top, 8) }
        }
    }
}

/// Placeholder shelf while a row loads.
struct SkeletonShelf: View {
    @Environment(\.metrics) private var m
    let title: String
    var count = 7
    @State private var pulse = false

    var body: some View {
        Shelf(title: title) {
            ForEach(0..<count, id: \.self) { _ in
                VStack(alignment: .leading, spacing: 6) {
                    RoundedRectangle(cornerRadius: 8).fill(.white.opacity(pulse ? 0.09 : 0.04)).frame(width: m.poster, height: m.poster * 1.5)
                    RoundedRectangle(cornerRadius: 3).fill(.white.opacity(0.06)).frame(width: m.poster * 0.7, height: 10)
                }
            }
        }
        .onAppear { withAnimation(.easeInOut(duration: 0.9).repeatForever()) { pulse = true } }
    }
}

private struct HoverLift: ViewModifier {
    var cornerRadius: CGFloat
    @State private var hover = false

    func body(content: Content) -> some View {
        content
            .overlay(RoundedRectangle(cornerRadius: cornerRadius).stroke(.white.opacity(hover ? 0.35 : 0), lineWidth: 1))
            .brightness(hover ? 0.04 : 0)
            .scaleEffect(hover ? 1.04 : 1)
            .shadow(color: .black.opacity(hover ? 0.55 : 0.25), radius: hover ? 16 : 4, y: hover ? 10 : 2)
            .animation(.spring(response: 0.3, dampingFraction: 0.75), value: hover)
            .onHover { hover = $0 }
    }
}

extension View {
    /// Lifts a card toward the pointer on hover, like the TV app.
    func hoverLift(cornerRadius: CGFloat = 10) -> some View { modifier(HoverLift(cornerRadius: cornerRadius)) }
}

/// The studios behind a title, as logo tiles that open each studio's page.
struct StudioTiles: View {
    @Environment(AppState.self) private var state
    let studios: [Studio]

    var body: some View {
        Shelf(title: "Studios") {
            ForEach(studios) { s in
                NavigationLink(value: StudioRoute(id: s.id, name: s.name)) { StudioLogo(studio: s, width: 160) }
                    .buttonStyle(.plain)
            }
        }
    }
}

/// A studio's logo on a light tile, or its name where there's no logo.
struct StudioLogo: View {
    @Environment(AppState.self) private var state
    let studio: Studio
    var width: CGFloat

    var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: 10).fill(Color(white: 0.95))
            if let url = state.api?.imageURL(studio.logoPath, size: "w300") {
                AsyncImage(url: url) { $0.resizable().scaledToFit() } placeholder: { Color.clear }
                    .padding(width * 0.14)
            } else {
                Text(studio.name).font(.headline).foregroundStyle(.black).multilineTextAlignment(.center).padding(10)
            }
        }
        .frame(width: width, height: width / 2)
    }
}

/// A studio's movies and shows over its artwork, each shelf loading more near its end.
struct StudioView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let route: StudioRoute
    @State private var company: Company?
    @State private var shelves: [StudioShelf] = []
    @State private var error: String?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                hero
                if let about = company?.description, !about.isEmpty {
                    Text(about).foregroundStyle(.secondary).frame(maxWidth: 760, alignment: .leading)
                        .padding(.horizontal, m.gutter).padding(.top, 8)
                }
                if company != nil {
                    VStack(alignment: .leading, spacing: 30) {
                        ForEach(shelves) { s in
                            Shelf(title: s.row.title) {
                                ForEach(s.items) { t in TitleCard(title: t).onAppear { s.appeared(t, api: state.api) } }
                            }
                        }
                        if shelves.isEmpty {
                            ContentUnavailableView("No movies or shows listed", systemImage: "film")
                        }
                    }
                    .padding(.vertical, 20)
                } else if let error {
                    ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error))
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
        .task(id: route.id) {
            guard company == nil else { return }
            do {
                guard let c = try await state.api?.company(route.id) else { return }
                shelves = c.rows.map { StudioShelf(row: $0, studio: c.id) }
                company = c
            } catch is CancellationError {
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    private var hero: some View {
        HeroBox(backdrop: company?.backdropPath, small: true) {
            StudioLogo(studio: Studio(id: route.id, name: company?.name ?? route.name, logoPath: company?.logoPath), width: 170).padding(.bottom, 16)
            Eyebrow("Studio")
            Text(company?.name ?? route.name).font(.heading(size: m.heroTitle)).lineLimit(2)
            let facts = [company?.headquarters, company?.originCountry].compactMap { $0 }.filter { !$0.isEmpty }
            if !facts.isEmpty { Text(facts.joined(separator: " · ")).font(.subheadline).foregroundStyle(Color.wrenCream.opacity(0.8)).padding(.top, 8) }
        }
    }
}
