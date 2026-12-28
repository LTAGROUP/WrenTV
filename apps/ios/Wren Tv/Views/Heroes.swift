import SwiftUI

// The artwork at the top of a page, and what's written over it: centred on
// iPhone, to the left on iPad.

/// What a hero shows, and what its buttons act on.
struct HeroEntry: Equatable, Identifiable {
    enum Target: Equatable { case item(Item), title(TitleView) }

    var id: String
    var title: String
    var logo: String?
    var meta: String
    var overview: String?
    var backdrop: String?
    var target: Target?
    /// Set for a film that isn't out at home yet: the day, or "" when unknown.
    var coming: String?
}

extension Item {
    var heroEntry: HeroEntry {
        var parts: [String] = []
        if kind == "episode" {
            parts.append(episodeLabel + " · " + title)
        } else {
            if let y = year { parts.append(String(y)) }
            if let c = contentRating, !c.isEmpty { parts.append(c) }
            if let r = runtimeMin, r > 0 { parts.append(formatDuration(Double(r * 60))) }
            if let r = rating, r > 0 { parts.append(String(format: "★ %.1f", r)) }
        }
        return HeroEntry(id: id, title: kind == "episode" ? (showTitle ?? title) : title, logo: logoPath,
                         meta: parts.joined(separator: " · "), overview: overview, backdrop: backdropPath ?? stillPath, target: .item(self))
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
        return HeroEntry(id: id, title: title, meta: parts.joined(separator: " · "), overview: overview,
                         backdrop: backdropPath, target: .title(self), coming: coming)
    }
}

/// Artwork edge to edge, fading into the page.
struct HeroArt: View {
    @Environment(AppState.self) private var state
    let path: String?

    var body: some View {
        ZStack {
            if let path {
                RemoteImage(url: state.api?.imageURL(path, size: "w1280")).id(path).transition(.opacity)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .animation(.easeInOut(duration: 0.8), value: path)
        .modifier(HeroFade())
    }
}

/// Fades whatever is at the top of a page into it.
struct HeroFade: ViewModifier {
    @Environment(\.metrics) private var m

    func body(content: Content) -> some View {
        content
            .mask(LinearGradient(stops: [.init(color: .black, location: 0.36), .init(color: .black.opacity(0.6), location: 0.62),
                                         .init(color: .black.opacity(0.2), location: 0.84), .init(color: .clear, location: 0.98)], startPoint: .top, endPoint: .bottom))
            .overlay {
                if !m.compact {
                    LinearGradient(stops: [.init(color: .wrenBackground.opacity(0.78), location: 0), .init(color: .wrenBackground.opacity(0.42), location: 0.36),
                                           .init(color: .wrenBackground.opacity(0), location: 0.64)], startPoint: .leading, endPoint: .trailing)
                }
            }
            .ignoresSafeArea(edges: .horizontal)
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }
}

/// A page's top: its artwork, with the words at the bottom of it. Grows when
/// the words need more room.
struct HeroBox<Words: View>: View {
    @Environment(\.metrics) private var m
    var backdrop: String?
    /// In place of a backdrop.
    var art: AnyView?
    var small = false
    /// More of the artwork shows before the words start.
    var tall = false
    @ViewBuilder var words: Words

    var body: some View {
        VStack(alignment: m.compact ? .center : .leading, spacing: 0) { words }
            .multilineTextAlignment(m.compact ? .center : .leading)
            .frame(maxWidth: m.compact ? 480 : 540, alignment: m.compact ? .center : .leading)
            .shadow(color: .black.opacity(0.4), radius: 9)
            .padding(.horizontal, m.gutter)
            .padding(.top, tall && m.compact ? 250 : 140)
            .padding(.bottom, 14)
            .frame(maxWidth: .infinity, alignment: m.compact ? .center : .leading)
            .modifier(HeroHeight(small: small))
            .background { if let art { art.modifier(HeroFade()) } else { HeroArt(path: backdrop) } }
    }
}

private struct HeroHeight: ViewModifier {
    @Environment(\.metrics) private var m
    let small: Bool
    @State private var page: CGFloat = 780

    func body(content: Content) -> some View {
        let most: CGFloat = small ? 470 : m.compact ? 610 : 600
        content
            .frame(minHeight: max(320, min(most, page * (small ? 0.56 : m.compact ? 0.74 : 0.72))), alignment: .bottom)
            .background {
                Color.clear.containerRelativeFrame(.vertical).onGeometryChange(for: CGFloat.self, of: \.size.height) { page = $0 }.hidden()
            }
    }
}

/// A small line over a hero's title.
struct Eyebrow: View {
    let text: String
    init(_ text: String) { self.text = text }

    var body: some View {
        Text(text.uppercased()).font(.heading(size: 11.5)).kerning(1.1).foregroundStyle(.white.opacity(0.77)).padding(.bottom, 12)
    }
}

/// A title's logo, or its name where it has none.
struct TitleMark: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let title: String
    let logo: String?
    /// Over an episode's own name.
    var small = false
    /// The logo that wouldn't load, so the name shows instead.
    @State private var broken: String?

    var body: some View {
        if let logo, logo != broken {
            RemoteImage(url: state.api?.imageURL(logo, size: "w500"), contentMode: .fit)
                .frame(maxWidth: small ? 200 : m.compact ? 270 : 340, maxHeight: small ? 64 : m.compact ? 96 : 124, alignment: m.compact ? .bottom : .bottomLeading)
                .fixedSize(horizontal: false, vertical: true)
                .frame(minHeight: small ? 0 : 44, alignment: .bottom)
                .accessibilityLabel(title)
                .accessibilityAddTraits(.isHeader)
                .task(id: logo) {
                    guard let url = state.api?.imageURL(logo, size: "w500") else { return }
                    if await ArtworkCache.shared.image(url) == nil, !Task.isCancelled { broken = logo }
                }
        } else {
            Text(title).font(.heading(size: small ? 20 : m.heroTitle)).foregroundStyle(small ? Color.wrenMuted : Color.wrenCream).lineLimit(3).accessibilityAddTraits(.isHeader)
        }
    }
}

/// A hero's words for a title.
struct HeroText: View {
    @Environment(AppState.self) private var state
    let entry: HeroEntry
    let label: String?

    var body: some View {
        if let label { Eyebrow(label) }
        TitleMark(title: entry.title, logo: logo)
        if !entry.meta.isEmpty {
            Text(entry.meta).font(.subheadline).foregroundStyle(Color.wrenCream.opacity(0.8)).lineLimit(1).padding(.top, 12)
        }
        if let o = entry.overview, !o.isEmpty {
            Text(o).font(.subheadline).foregroundStyle(Color.wrenCream.opacity(0.86)).lineLimit(2)
                .fixedSize(horizontal: false, vertical: true).padding(.top, 8)
        }
    }

    private var logo: String? {
        if case .title(let t) = entry.target { return state.logos[t] }
        return entry.logo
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
                case .item(let i): playButton { if let next { state.play(next, show: i.title) } else { await state.play(any: i) } }
                case .title(let t) where state.canStream: playButton { await state.play(title: t) }
                default: EmptyView()
                }
            }
            switch word == nil ? entry.target : nil {
            case .item(let i): NavigationLink(value: i.kind == "episode" && i.showId != nil ? AnyRoute.show(i.showId!) : .item(i)) { details }.buttonStyle(.glassCapsule)
            case .title(let t):
                if state.canStream {
                    NavigationLink(value: StreamTitleRoute(tmdbId: t.tmdbId, mediaType: t.mediaType, title: t.title)) { details }.buttonStyle(.glassCapsule)
                } else {
                    Link(destination: t.tmdbURL) { details }.buttonStyle(.glassCapsule)
                }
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

    private var details: some View { Label("Details", systemImage: "info.circle") }

    private func playButton(_ act: @escaping () async -> Void) -> some View {
        Button {
            opening = true
            Task { await act(); opening = false }
        } label: {
            HStack(spacing: 9) {
                if opening { ProgressView().controlSize(.small).environment(\.colorScheme, .light) } else { Image(systemName: "play.fill") }
                Text(verb)
                if let left = progress.flatMap(timeLeft) { TimeLeftNote(left) }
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
}

/// A title's page, or its show's when it's an episode.
enum AnyRoute: Hashable { case item(Item), show(String) }

/// "33m left", beside Resume.
struct TimeLeftNote: View {
    let text: String
    init(_ text: String) { self.text = text }
    var body: some View { Text(text).font(.footnote.weight(.medium)).opacity(0.62) }
}

/// In place of Play for a film that isn't out at home.
struct ComingPill: View {
    /// "" when the day isn't known.
    let day: String
    var wide = false

    var body: some View {
        HStack(spacing: 9) {
            Image(systemName: "calendar")
            Text("Coming soon")
            if !day.isEmpty { Text(day).font(.footnote.weight(.medium)).opacity(0.8) }
        }
        .font(.body.weight(.semibold))
        .lineLimit(1)
        .foregroundStyle(Color.wrenWarn)
        .padding(.horizontal, 22)
        .frame(maxWidth: wide ? .infinity : nil, minHeight: 46)
        .background(Color.wrenWarn.opacity(0.16), in: Capsule())
        .background(Color.wrenBackground.opacity(0.62), in: Capsule())
        .overlay(Capsule().strokeBorder(Color.wrenWarn.opacity(0.4)))
        .accessibilityElement(children: .combine)
    }
}

/// The top of Home, Movies and TV Shows: a few titles taking turns.
struct RotatingHero: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    @Environment(\.accessibilityReduceMotion) private var still
    let slides: [HeroEntry]
    let label: String
    @State private var index = 0

    private var entry: HeroEntry { slides[min(index, slides.count - 1)] }
    private var covered: Bool { state.playing != nil || state.playingLive != nil }

    var body: some View {
        HeroBox(backdrop: entry.backdrop) {
            VStack(alignment: m.compact ? .center : .leading, spacing: 0) {
                HeroText(entry: entry, label: watching ? "Continue watching" : label)
                HStack(spacing: 10) { HeroActions(entry: entry) }.padding(.top, 16)
            }
            .id(entry.id)
            .transition(.opacity)
            if slides.count > 1 { dots.padding(.top, 10).padding(.bottom, m.compact ? -16 : 0) }
        }
        .animation(still ? nil : .wren(0.55), value: index)
        .contentShape(Rectangle())
        .simultaneousGesture(DragGesture(minimumDistance: 24).onEnded { g in
            guard slides.count > 1, abs(g.translation.width) > 50, abs(g.translation.width) > abs(g.translation.height) * 1.5 else { return }
            index = (index + (g.translation.width < 0 ? 1 : slides.count - 1)) % slides.count
        })
        .task(id: slides.map(\.id)) {
            // Each title's logo, ready before its turn.
            for s in slides { if case .title(let t) = s.target { state.logos.want(t) } }
            if index >= slides.count { index = 0 }
        }
        .task(id: "\(index)|\(covered)|\(slides.count)|\(still)") {
            guard slides.count > 1, !covered, !still else { return }
            try? await Task.sleep(for: .seconds(8))
            if !Task.isCancelled { index = (index + 1) % slides.count }
        }
    }

    private var watching: Bool {
        if case .item(let i) = entry.target { return i.inProgress || i.kind == "episode" }
        return false
    }

    private var dots: some View {
        HStack(spacing: 6) {
            ForEach(slides.indices, id: \.self) { i in
                Button { index = i } label: {
                    Capsule().fill(Color.wrenCream.opacity(i == index ? 0.95 : 0.28)).frame(width: 24, height: 2.5)
                        .frame(height: 30)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Show \(slides[i].title)")
                .accessibilityAddTraits(i == index ? .isSelected : [])
            }
        }
    }
}
