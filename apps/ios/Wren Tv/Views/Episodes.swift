import SwiftUI

/// Which season is showing: its name opens the list, with how many episodes
/// it has and the ones either side.
struct SeasonBar<Extra: View>: View {
    let seasons: [Item]
    @Binding var seasonId: String?
    let count: Int?
    @ViewBuilder var extra: Extra

    init(seasons: [Item], seasonId: Binding<String?>, count: Int?, @ViewBuilder extra: () -> Extra = { EmptyView() }) {
        self.seasons = seasons
        self._seasonId = seasonId
        self.count = count
        self.extra = extra()
    }

    var body: some View {
        let i = seasons.firstIndex { $0.id == seasonId } ?? 0
        HStack(spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                if seasons.count > 1 {
                    MenuButton(width: 260, style: { _ in PlainPress() }) {
                        ForEach(seasons) { s in
                            MenuRow(s.displayTitle, selected: s.id == seasonId, trailing: s.childCount.map(String.init)) { seasonId = s.id }
                        }
                    } label: {
                        HStack(spacing: 7) {
                            Text(seasons.indices.contains(i) ? seasons[i].displayTitle : "Season").font(.heading(.title3)).lineLimit(1)
                            Image(systemName: "chevron.down").font(.system(size: 13, weight: .bold)).foregroundStyle(Color.wrenMuted)
                        }
                        .frame(minHeight: 40)
                        .contentShape(Rectangle())
                    }
                } else {
                    Text(seasons.first?.displayTitle ?? "Episodes").font(.heading(.title3)).lineLimit(1)
                }
                if let count {
                    ViewThatFits(in: .horizontal) {
                        Text("\(count) episode\(count == 1 ? "" : "s")").lineLimit(1).fixedSize()
                        Color.clear.frame(width: 0, height: 0)
                    }
                    .font(.footnote).foregroundStyle(Color.wrenMuted)
                }
            }
            Spacer(minLength: 0)
            if seasons.count > 1 {
                RoundButton("chevron.left", "Previous season", size: 38) { seasonId = seasons[i - 1].id }.disabled(i == 0)
                RoundButton("chevron.right", "Next season", size: 38) { seasonId = seasons[i + 1].id }.disabled(i >= seasons.count - 1)
            }
            extra
        }
        .foregroundStyle(Color.wrenCream)
    }
}

/// A season's episodes in a row, opened at the one that's next or playing.
struct EpisodeStrip<Menu: View>: View {
    let episodes: [Item]?
    var upcoming: [UpcomingEpisode] = []
    /// The episode that's next or playing, and what to call it.
    let current: String?
    let label: String
    var width: CGFloat = 250
    /// Without descriptions, for the player.
    var compact = false
    var inset: CGFloat = 0
    let play: (Item) -> Void
    @ViewBuilder var menu: (Item) -> Menu

    init(episodes: [Item]?, upcoming: [UpcomingEpisode] = [], current: String?, label: String, width: CGFloat = 250, compact: Bool = false,
         inset: CGFloat = 0, play: @escaping (Item) -> Void, @ViewBuilder menu: @escaping (Item) -> Menu = { _ in EmptyView() }) {
        self.episodes = episodes
        self.upcoming = upcoming
        self.current = current
        self.label = label
        self.width = width
        self.compact = compact
        self.inset = inset
        self.play = play
        self.menu = menu
    }

    /// The row's own height: left to itself, a row that loads as it scrolls
    /// takes all the room there is.
    private var height: CGFloat { width * 9 / 16 + (compact ? 28 : 104) }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(alignment: .top, spacing: compact ? 12 : 16) {
                    if let episodes {
                        ForEach(episodes) { e in
                            EpisodeCard(episode: e, tag: e.id == current ? label : nil, width: width, compact: compact) { play(e) }
                                .modifier(HoldMenu { menu(e) })
                                .id(e.id)
                        }
                        ForEach(upcoming) { UpcomingCard(episode: $0, width: width) }
                    } else {
                        ForEach(0..<6, id: \.self) { _ in
                            RoundedRectangle(cornerRadius: 10).fill(Color.wrenCream.opacity(0.06)).frame(width: width, height: width * 9 / 16)
                        }
                    }
                }
                .padding(.horizontal, inset)
                .padding(.vertical, 8)
            }
            .frame(height: height + 16)
            .padding(.vertical, -8)
            .task(id: episodes?.map(\.id)) {
                guard let current, let eps = episodes, let i = eps.firstIndex(where: { $0.id == current }), i > 0 else { return }
                proxy.scrollTo(current, anchor: UnitPoint(x: 0.06, y: 0))
            }
        }
    }
}

/// A menu on press and hold, unless there's nothing in it.
private struct HoldMenu<M: View>: ViewModifier {
    @ViewBuilder let menu: () -> M

    func body(content: Content) -> some View {
        if M.self == EmptyView.self { content } else { content.contextMenu(menuItems: menu) }
    }
}

struct EpisodeArt: View {
    @Environment(AppState.self) private var state
    let episode: Item
    var tag: String?
    let width: CGFloat

    var body: some View {
        let e = episode
        let art = RoundedRectangle(cornerRadius: 10, style: .continuous)
        RemoteImage(url: state.api?.imageURL(e.stillPath ?? e.backdropPath, size: "w500"))
            .frame(width: width, height: width * 9 / 16)
            .opacity(e.isWatched && tag == nil ? 0.6 : 1)
            .overlay(alignment: .topLeading) { if let tag { CardTag(tag).padding(7) } }
            .overlay(alignment: .topTrailing) { if e.isWatched { WatchedTick().padding(7) } }
            .overlay(alignment: .bottom) {
                if let p = e.progress, p.position > 0, !p.watched { ProgressStrip(fraction: p.fraction) }
            }
            .clipShape(art)
            .overlay(art.strokeBorder(tag != nil ? Color.wrenEmber : .white.opacity(0.08), lineWidth: tag != nil ? 2 : 1))
    }
}

struct EpisodeCard: View {
    @Environment(AppState.self) private var state
    let episode: Item
    var tag: String?
    let width: CGFloat
    let compact: Bool
    let play: () -> Void

    var body: some View {
        let e = episode
        let offline = state.downloads.item(e.id)
        Button(action: play) {
            VStack(alignment: .leading, spacing: 0) {
                EpisodeArt(episode: e, tag: tag, width: width)
                Text("\(e.episodeNumber). \(e.title)").font(.subheadline.weight(.medium)).lineLimit(1).padding(.top, 7)
                if !compact {
                    HStack(spacing: 5) {
                        if let left = e.progress.flatMap(timeLeft), e.inProgress { Text(left) } else if let m = e.runtimeMin, m > 0 { Text("\(m) min") }
                        if let offline { Image(systemName: offline.status == .done ? "arrow.down.circle.fill" : "arrow.down.circle") }
                    }
                    .font(.footnote).foregroundStyle(Color.wrenMuted).padding(.top, 1)
                    if let o = e.overview, !o.isEmpty {
                        Text(o).font(.footnote).foregroundStyle(Color.wrenMuted).lineLimit(2).multilineTextAlignment(.leading).padding(.top, 5)
                    }
                }
            }
            .frame(width: width, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(PlainPress())
    }
}

/// An episode that hasn't aired.
struct UpcomingCard: View {
    @Environment(AppState.self) private var state
    let episode: UpcomingEpisode
    let width: CGFloat

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            RemoteImage(url: state.api?.imageURL(episode.stillPath, size: "w500"))
                .frame(width: width, height: width * 9 / 16)
                .overlay(alignment: .topLeading) { CardTag(comingDay(episode.airDate) ?? "Coming soon", quiet: true).padding(7) }
                .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
            Text(episode.name).font(.subheadline.weight(.medium)).lineLimit(1).padding(.top, 7)
            Text("Coming soon").font(.footnote).foregroundStyle(Color.wrenEmberText).padding(.top, 1)
        }
        .frame(width: width, alignment: .leading)
        .opacity(0.65)
        .accessibilityElement(children: .combine)
    }
}

extension UpcomingEpisode {
    var name: String { "\(episodeNumber). \(title.isEmpty ? "Episode \(episodeNumber)" : title)" }
}
