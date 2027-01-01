import SwiftUI

/// Opens pages over the one that's showing.
@MainActor
@Observable
final class Router {
    var path = NavigationPath()
    func push<V: Hashable>(_ v: V) { path.append(v) }
    func open(_ i: Item) { push(ItemRoute(id: i.id, title: i.title)) }
    func open(_ t: TitleView, _ state: AppState) {
        if let i = t.item { open(i) }
        else if state.canStream { push(StreamTitleRoute(tmdbId: t.tmdbId, mediaType: t.mediaType, title: t.title)) }
        else { state.say("\(t.title) isn’t on this server") }
    }
}

/// Artwork that opens something: lifted and ringed while it has the remote.
struct ArtCard<Art: View>: View {
    @Environment(Ambient.self) private var ambient: Ambient?
    @Environment(\.cinematicRow) private var row
    let name: String
    let width: CGFloat
    let height: CGFloat
    var radius: CGFloat = 20
    var entry: (() -> HeroEntry)?
    var hold: ((CGRect) -> Void)?
    var onFocus: ((Bool) -> Void)?
    let action: () -> Void
    @ViewBuilder let art: () -> Art

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: radius, style: .continuous)
        Press(name: name, hold: hold, onFocus: { on in
            if on { ambient?.focus(entry?(), row: row) }
            onFocus?(on)
        }, action: action) { on in
            art().frame(width: width, height: height).background(Color.wrenRaised).clipShape(shape)
                .overlay(shape.strokeBorder(Color.wrenCream, lineWidth: 6).opacity(on ? 1 : 0))
                .shadow(color: .black.opacity(on ? 0.5 : 0), radius: 24, y: 14)
        }
    }
}

/// The lines under a card, which brighten with it. `coming` says when it can
/// be watched, for what can't be yet.
struct Caption: View {
    let title: String
    var detail: String?
    var coming: String?
    let focused: Bool
    let width: CGFloat

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.ui(28, .medium)).foregroundStyle(Color.wrenCream).lineLimit(1)
            if let coming { Text(coming).font(.ui(25)).foregroundStyle(Color.wrenEmberText).lineLimit(1) }
            else { Text(detail?.isEmpty == false ? detail! : " ").font(.ui(25)).foregroundStyle(Color.wrenMuted).lineLimit(1) }
        }
        .frame(width: width, alignment: .leading)
        .opacity(focused ? 1 : 0.82)
        .offset(y: focused ? 8 : 0)
        .animation(.wren(0.2), value: focused)
        .accessibilityHidden(true)
    }
}

/// A titled row of cards that scrolls sideways.
struct Shelf<Content: View>: View {
    let title: String
    var subtitle: String?
    @ViewBuilder var content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ShelfTitle(title: title, subtitle: subtitle)
            ScrollView(.horizontal) {
                LazyHStack(alignment: .top, spacing: TV.gap) { content() }
                    .padding(.horizontal, TV.gutter).padding(.top, 24).padding(.bottom, 36)
            }
            .scrollClipDisabled()
            .scrollIndicators(.hidden)
        }
        .focusSection()
    }
}

/// A shelf's name, and a line about it.
struct ShelfTitle: View {
    let title: String
    var subtitle: String?

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 20) {
            Text(title).font(.heading(size: 38)).foregroundStyle(Color.wrenCream)
            if let subtitle { Text(subtitle).font(.ui(28)).foregroundStyle(Color.wrenMuted) }
        }
        .lineLimit(1)
        .padding(.horizontal, TV.gutter)
    }
}

/// What a poster shows when there's no picture.
private struct NoPoster: View {
    let title: String
    var body: some View { Text(title).font(.ui(30, .semibold)).foregroundStyle(Color.wrenMuted).multilineTextAlignment(.center).padding(24) }
}

/// A movie, show or season poster that opens its page.
struct PosterCard: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    @Environment(Menus.self) private var menus
    let item: Item
    var width: CGFloat = TV.poster
    var onWatchlist = false
    var opened: (() -> Void)?
    @State private var focused = false

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            ArtCard(name: item.displayTitle, width: width, height: width * 1.5, entry: { item.heroEntry }, hold: { r in
                menus.item(item, at: r, router: router, onWatchlist: onWatchlist)
            }, onFocus: { focused = $0 }, action: { opened?(); router.open(item) }) {
                ZStack {
                    if let p = item.posterPath ?? item.stillPath { RemoteImage(url: state.api?.imageURL(p, size: "w500")) } else { NoPoster(title: item.displayTitle) }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .overlay(alignment: .bottom) { if item.inProgress, let p = item.progress { ProgressStrip(fraction: p.fraction) } }
                .overlay(alignment: .topTrailing) { WatchedMark(item: item) }
            }
            Caption(title: item.displayTitle, detail: detail, focused: focused, width: width)
        }
        .frame(width: width)
    }

    private var detail: String? {
        if item.kind == "show", let n = item.childCount, n > 0 { return "\(n) episode\(n == 1 ? "" : "s")" }
        return item.kind == "season" ? nil : item.year.map(String.init)
    }
}

/// A watched tick, or how many episodes are left.
struct WatchedMark: View {
    let item: Item
    var body: some View {
        if item.isWatched { WatchedTick().padding(14) }
        else if let n = item.unwatchedCount, n > 0, item.kind != "movie" {
            Text("\(n)").font(.ui(24, .bold)).foregroundStyle(.white)
                .padding(.horizontal, 15).padding(.vertical, 4).background(Color.wrenEmber, in: Capsule()).padding(14)
        }
    }
}

struct WatchedTick: View {
    var body: some View {
        Image(systemName: "checkmark").font(.ui(21, .bold)).foregroundStyle(.white)
            .frame(width: 44, height: 44).background(Color.wrenEmber, in: Circle())
            .shadow(color: .black.opacity(0.35), radius: 6)
            .accessibilityLabel("Watched")
    }
}

/// A wide card that plays straight away: Continue Watching.
struct LandscapeCard: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    @Environment(Menus.self) private var menus
    let item: Item
    var width: CGFloat = TV.landscape
    var continuing = false
    /// Set where pressing opens its page instead, as in search.
    var opens = false
    var opened: (() -> Void)?
    @State private var focused = false

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            ArtCard(name: "\(item.showTitle ?? item.title), \(detail)", width: width, height: width * 9 / 16, entry: { item.heroEntry }, hold: { r in
                menus.item(item, at: r, router: router, continuing: continuing)
            }, onFocus: { focused = $0 }, action: {
                opened?()
                if opens { router.open(item) } else { state.play(item) }
            }) {
                RemoteImage(url: state.api?.imageURL(item.stillPath ?? item.backdropPath ?? item.posterPath, size: "w780"))
                    .overlay(alignment: .bottom) { if let p = item.progress, p.position > 0 { ProgressStrip(fraction: p.fraction) } }
            }
            Caption(title: item.showTitle ?? item.title, detail: detail, focused: focused, width: width)
        }
        .frame(width: width)
    }

    private var detail: String {
        let what = item.kind == "episode" ? "\(item.episodeLabel) · \(item.title)" : item.year.map(String.init)
        return [what, item.progress.flatMap(timeLeft)].compactMap { $0 }.joined(separator: " · ")
    }
}

/// A TMDB title: its library page when the server has it, else the streaming page.
struct TitleCard: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    @Environment(Menus.self) private var menus
    let title: TitleView
    var rank: Int?
    var width: CGFloat = TV.poster
    var opened: (() -> Void)?
    @State private var focused = false

    var body: some View {
        let missing = title.item == nil && !state.canStream
        VStack(alignment: .leading, spacing: 18) {
            ArtCard(name: title.title, width: width, height: width * 1.5, entry: { title.heroEntry }, hold: missing ? nil : { r in
                if let i = title.item { menus.item(i, at: r, router: router) } else { menus.title(title, at: r, router: router) }
            }, onFocus: { on in
                focused = on
                guard state.canStream else { return }
                if on { state.logos.focused(title) } else { state.logos.unfocused() }
            }, action: { opened?(); router.open(title, state) }) {
                ZStack {
                    if let p = title.posterPath { RemoteImage(url: state.api?.imageURL(p, size: "w500")).opacity(missing ? 0.8 : 1) } else { NoPoster(title: title.title) }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .overlay(alignment: .topLeading) {
                    if let rank {
                        Text("\(rank)").font(.ui(24, .bold)).foregroundStyle(.white).padding(.horizontal, 14).padding(.vertical, 4)
                            .background(.black.opacity(0.7), in: RoundedRectangle(cornerRadius: 10)).padding(12)
                    }
                }
                .overlay(alignment: .bottom) {
                    if missing {
                        Text("Not in library").font(.ui(24, .semibold)).foregroundStyle(.white)
                            .frame(maxWidth: .infinity).padding(.vertical, 8).background(.black.opacity(0.7))
                    } else if let i = title.item, i.inProgress, let p = i.progress { ProgressStrip(fraction: p.fraction) }
                }
                .overlay(alignment: .topTrailing) {
                    if title.item?.isWatched == true || title.item == nil && title.watched == true { WatchedTick().padding(14) }
                }
            }
            // Ready the hero's logo before the card has the remote.
            .task(id: title.id) { state.logos.want(title) }
            Caption(title: title.title, detail: [title.role, title.year.map(String.init)].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · "),
                    coming: title.comingSoon == true ? comingDay(title.availableOn).map { "At home \($0)" } ?? "Coming soon" : nil, focused: focused, width: width)
        }
        .frame(width: width)
    }
}

/// A date that hasn't come yet: "Tomorrow", "Dec 31", "Mar 5, 2027".
func comingDay(_ day: String?) -> String? {
    guard let day, let d = try? Date(day, strategy: .iso8601.year().month().day()) else { return nil }
    var c = Calendar(identifier: .gregorian)
    c.timeZone = .gmt
    let parts = c.dateComponents([.year, .month, .day], from: d)
    let cal = Calendar.current
    guard let local = cal.date(from: parts), local >= cal.startOfDay(for: .now) else { return nil }
    if cal.isDateInToday(local) { return "Today" }
    if cal.isDateInTomorrow(local) { return "Tomorrow" }
    let sameYear = cal.component(.year, from: local) == cal.component(.year, from: .now)
    return local.formatted(sameYear ? .dateTime.month(.abbreviated).day() : .dateTime.month(.abbreviated).day().year())
}

/// The last card of a row that opens the rest of it.
struct MoreCard: View {
    let label: String
    /// Under the words, such as how many there are.
    var sub: String?
    /// Artwork behind the words, from what it opens.
    var posters: [String] = []
    var width: CGFloat = TV.poster
    let action: () -> Void

    // As tall as a poster with its lines: a row takes its height from its
    // first card, and the next row would cover the lines after a shorter one.
    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            card
            Caption(title: " ", focused: false, width: width)
        }
        .frame(width: width)
    }

    private var card: some View {
        ArtCard(name: label, width: width, height: width * 1.5, action: action) {
            VStack(spacing: 20) {
                Image(systemName: "arrow.right").font(.ui(46, .medium))
                VStack(spacing: 4) {
                    Text(label).font(.ui(28, .medium)).multilineTextAlignment(.center).lineLimit(3)
                    if let sub { Text(sub).font(.ui(25)).opacity(0.8) }
                }
            }
            .foregroundStyle(Color.wrenCream).padding(24)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background { PosterMosaic(posters: posters) }
            .background(Color.wrenCream.opacity(0.05))
        }
    }
}

/// A small tag over artwork.
struct CardTag: View {
    let text: String
    var quiet = false

    var body: some View {
        Text(text).font(.ui(23, .semibold)).foregroundStyle(.white).lineLimit(1)
            .padding(.horizontal, 16).padding(.vertical, 6)
            .background(quiet ? Color.black.opacity(0.7) : .wrenEmber, in: Capsule())
            .padding(14)
    }
}
