import SwiftUI

/// Which season is showing: its name opens the list, with how many episodes
/// it has and the ones either side.
struct SeasonBar<Extra: View>: View {
    let seasons: [Item]
    @Binding var seasonId: String?
    let count: Int?
    var above = false
    @ViewBuilder var extra: Extra

    init(seasons: [Item], seasonId: Binding<String?>, count: Int?, above: Bool = false, @ViewBuilder extra: () -> Extra = { EmptyView() }) {
        self.seasons = seasons
        self._seasonId = seasonId
        self.count = count
        self.above = above
        self.extra = extra()
    }

    var body: some View {
        let i = seasons.firstIndex { $0.id == seasonId } ?? 0
        HStack(spacing: 12) {
            if seasons.count > 1 {
                MenuButton(id: "season", above: above, minWidth: 200, style: { _ in PlainPress() }) {
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(seasons) { s in
                            MenuRow(s.displayTitle, selected: s.id == seasonId, trailing: s.childCount.map(String.init)) { seasonId = s.id }
                        }
                    }
                } label: {
                    HStack(spacing: 7) {
                        Text(seasons.indices.contains(i) ? seasons[i].displayTitle : "Season").font(.heading(size: 20))
                        Image(systemName: "chevron.down").font(.system(size: 12, weight: .bold)).foregroundStyle(Color.wrenMuted)
                    }
                    .contentShape(Rectangle())
                }
            } else {
                Text(seasons.first?.displayTitle ?? "Episodes").font(.heading(size: 20))
            }
            if let count { Text("\(count) episode\(count == 1 ? "" : "s")").font(.system(size: 13)).foregroundStyle(Color.wrenMuted) }
            Spacer(minLength: 0)
            if seasons.count > 1 {
                RoundButton("chevron.left", "Previous season", size: 34) { seasonId = seasons[i - 1].id }.disabled(i == 0)
                RoundButton("chevron.right", "Next season", size: 34) { seasonId = seasons[i + 1].id }.disabled(i >= seasons.count - 1)
            }
            extra
        }
        .foregroundStyle(Color.wrenCream)
    }
}

/// A press that only sinks a little.
struct PlainPress: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.scaleEffect(configuration.isPressed ? 0.97 : 1).animation(.wren(0.15), value: configuration.isPressed).handPointer()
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
    var inset: CGFloat = pageGutter
    let play: (Item) -> Void
    @ViewBuilder var menu: (Item) -> Menu

    init(episodes: [Item]?, upcoming: [UpcomingEpisode] = [], current: String?, label: String, width: CGFloat = 250, compact: Bool = false,
         inset: CGFloat = pageGutter, play: @escaping (Item) -> Void, @ViewBuilder menu: @escaping (Item) -> Menu = { _ in EmptyView() }) {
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
    private var height: CGFloat { width * 9 / 16 + (compact ? 48 : 92) }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(alignment: .top, spacing: 16) {
                    if let episodes {
                        ForEach(episodes) { e in
                            EpisodeCard(episode: e, tag: e.id == current ? label : nil, width: width, compact: compact) { play(e) }
                                .rightClickMenu { menu(e) }
                                .id(e.id)
                        }
                        ForEach(upcoming) { UpcomingCard(episode: $0, width: width, compact: compact) }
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

struct EpisodeCard: View {
    @Environment(AppState.self) private var state
    let episode: Item
    var tag: String?
    let width: CGFloat
    let compact: Bool
    let play: () -> Void
    @State private var hover = false

    var body: some View {
        let e = episode
        let art = RoundedRectangle(cornerRadius: 10, style: .continuous)
        let offline = state.downloads.item(e.id)
        Button(action: play) {
            VStack(alignment: .leading, spacing: 0) {
                RemoteImage(url: state.api?.imageURL(e.stillPath ?? e.backdropPath, size: "w500"))
                    .frame(width: width, height: width * 9 / 16)
                    .opacity(e.isWatched && tag == nil ? 0.6 : 1)
                    .overlay {
                        Image(systemName: "play.fill").font(.system(size: 17)).foregroundStyle(Color.wrenInk)
                            .frame(width: 46, height: 46).background(Color.wrenCream, in: Circle())
                            .shadow(color: .black.opacity(0.4), radius: 8)
                            .scaleEffect(hover ? 1 : 0.8).opacity(hover ? 1 : 0)
                    }
                    .overlay(alignment: .topLeading) { if let tag { CardTag(tag).padding(8) } }
                    .overlay(alignment: .topTrailing) {
                        if e.isWatched { WatchedTick().padding(8) }
                    }
                    .overlay(alignment: .bottom) {
                        if let p = e.progress, p.position > 0, !p.watched { ProgressStrip(fraction: p.fraction) }
                    }
                    .clipShape(art)
                    .overlay(art.strokeBorder(tag != nil ? Color.wrenEmber : .white.opacity(hover ? 0.4 : 0.08), lineWidth: tag != nil ? 2 : 1))
                Text("\(e.episodeNumber). \(e.title)").font(.system(size: 13.5, weight: .medium)).lineLimit(1).padding(.top, 8)
                HStack(spacing: 5) {
                    if let left = e.progress.flatMap(timeLeft), e.inProgress { Text(left) } else if let m = e.runtimeMin, m > 0 { Text("\(m) min") }
                    if let offline {
                        Image(systemName: offline.status == .done ? "arrow.down.circle.fill" : "arrow.down.circle")
                            .help(offline.status == .done ? "Downloaded to this Mac" : "Downloading")
                    }
                }
                .font(.system(size: 12)).foregroundStyle(Color.wrenMuted).padding(.top, 1)
                if !compact, let o = e.overview, !o.isEmpty {
                    Text(o).font(.system(size: 12)).foregroundStyle(Color.wrenMuted).lineLimit(2).multilineTextAlignment(.leading).padding(.top, 5)
                }
            }
            .frame(width: width, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(PlainPress())
        .cardHover { hover = $0 }
        .animation(.wren(0.2), value: hover)
    }
}

/// An episode that hasn't aired.
struct UpcomingCard: View {
    @Environment(AppState.self) private var state
    let episode: UpcomingEpisode
    let width: CGFloat
    let compact: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            RemoteImage(url: state.api?.imageURL(episode.stillPath, size: "w500"))
                .frame(width: width, height: width * 9 / 16)
                .overlay(alignment: .topLeading) { CardTag(comingDay(episode.airDate) ?? "Coming soon", quiet: true).padding(8) }
                .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
            Text("\(episode.episodeNumber). \(episode.title.isEmpty ? "Episode \(episode.episodeNumber)" : episode.title)")
                .font(.system(size: 13.5, weight: .medium)).lineLimit(1).padding(.top, 8)
            Text("Coming soon").font(.system(size: 12)).foregroundStyle(Color.wrenEmberText).padding(.top, 1)
        }
        .frame(width: width, alignment: .leading)
        .opacity(0.65)
    }
}

/// A word on a card's artwork.
struct CardTag: View {
    let text: String
    var quiet = false
    init(_ text: String, quiet: Bool = false) { self.text = text; self.quiet = quiet }

    var body: some View {
        Text(text).font(.system(size: 11, weight: .bold)).foregroundStyle(.white)
            .padding(.horizontal, 7).padding(.vertical, 3)
            .background(quiet ? Color.wrenBackground.opacity(0.8) : Color.wrenEmber, in: RoundedRectangle(cornerRadius: 6))
    }
}

struct WatchedTick: View {
    var body: some View {
        Image(systemName: "checkmark").font(.system(size: 10.5, weight: .bold)).foregroundStyle(.white)
            .frame(width: 22, height: 22).background(Color.wrenEmber, in: Circle())
            .shadow(color: .black.opacity(0.35), radius: 3)
            .accessibilityLabel("Watched")
    }
}

/// A date that hasn't come yet: "Tomorrow", "Dec 31", "Mar 5, 2027".
func comingDay(_ day: String?) -> String? {
    guard let day, let d = try? Date(day, strategy: .iso8601.year().month().day()) else { return nil }
    var c = Calendar(identifier: .gregorian)
    c.timeZone = .gmt
    let parts = c.dateComponents([.year, .month, .day], from: d)
    let cal = Calendar.current
    guard let local = cal.date(from: parts) else { return nil }
    guard local >= cal.startOfDay(for: .now) else { return nil }
    if cal.isDateInToday(local) { return "Today" }
    if cal.isDateInTomorrow(local) { return "Tomorrow" }
    let sameYear = cal.component(.year, from: local) == cal.component(.year, from: .now)
    return local.formatted(sameYear ? .dateTime.month(.abbreviated).day() : .dateTime.month(.abbreviated).day().year())
}
