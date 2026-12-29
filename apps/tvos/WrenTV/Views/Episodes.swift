import SwiftUI

/// An episode; `tag` names the one that's next or playing. `compact` goes
/// without its description, for the player.
struct EpisodeCard: View {
    @Environment(AppState.self) private var state
    let episode: Item
    var width: CGFloat = 472
    var tag: String?
    var compact = false
    var first = false
    var hold: ((CGRect) -> Void)?
    let action: () -> Void
    @State private var focused = false

    var body: some View {
        let e = episode, h = width * 9 / 16
        let shape = RoundedRectangle(cornerRadius: 20, style: .continuous)
        VStack(alignment: .leading, spacing: 16) {
            Press(name: "\(e.episodeNumber). \(e.title)", first: first, hold: hold, onFocus: { focused = $0 }, action: action) { on in
                RemoteImage(url: state.api?.imageURL(e.stillPath ?? e.backdropPath, size: "w500"))
                    .opacity(e.isWatched && tag == nil ? 0.6 : 1)
                    .overlay(alignment: .topLeading) { if let tag { CardTag(text: tag) } }
                    .overlay(alignment: .topTrailing) { if e.isWatched { WatchedTick().padding(14) } }
                    .overlay(alignment: .bottom) { if let p = e.progress, p.position > 0, !p.watched { ProgressStrip(fraction: p.fraction) } }
                    .frame(width: width, height: h).background(Color.wrenRaised).clipShape(shape)
                    .overlay(shape.strokeBorder(on ? Color.wrenCream : tag != nil ? .wrenEmber : .clear, lineWidth: on ? 6 : 4))
            }
            VStack(alignment: .leading, spacing: 2) {
                Text("\(e.episodeNumber). \(e.title)").font(.ui(28, .medium)).foregroundStyle(Color.wrenCream).lineLimit(1)
                Text(time).font(.ui(25)).foregroundStyle(Color.wrenMuted).lineLimit(1)
                if !compact, let o = e.overview, !o.isEmpty { Text(o).font(.ui(25)).foregroundStyle(Color.wrenMuted).lineLimit(2).padding(.top, 6) }
            }
            .opacity(focused ? 1 : 0.85)
            .accessibilityHidden(true)
        }
        .frame(width: width, alignment: .leading)
    }

    private var time: String {
        if episode.inProgress, let p = episode.progress, let left = timeLeft(p) { return left }
        return episode.runtimeMin.flatMap { $0 > 0 ? "\($0) min" : nil } ?? " "
    }
}

/// An episode that hasn't aired. It can be moved onto, but there's nothing to play.
struct UpcomingCard: View {
    @Environment(AppState.self) private var state
    let episode: UpcomingEpisode
    var width: CGFloat = 472

    var body: some View {
        let e = episode, shape = RoundedRectangle(cornerRadius: 20, style: .continuous)
        let title = "\(e.episodeNumber). \(e.title.isEmpty ? "Episode \(e.episodeNumber)" : e.title)"
        Press(grow: 1, name: "\(title), \(comingDay(e.airDate) ?? "coming soon")", action: {}) { on in
            VStack(alignment: .leading, spacing: 2) {
                RemoteImage(url: state.api?.imageURL(e.stillPath, size: "w500"))
                    .overlay(alignment: .topLeading) { CardTag(text: comingDay(e.airDate) ?? "Coming soon", quiet: true) }
                    .frame(width: width, height: width * 9 / 16).background(Color.wrenRaised).clipShape(shape)
                    .overlay(shape.strokeBorder(Color.wrenCream, lineWidth: 6).opacity(on ? 1 : 0))
                Text(title).font(.ui(28, .medium)).foregroundStyle(Color.wrenCream).lineLimit(1).padding(.top, 14)
                Text("Coming soon").font(.ui(25)).foregroundStyle(Color.wrenEmberText)
            }
            .frame(width: width, alignment: .leading)
            .opacity(on ? 0.95 : 0.65)
        }
    }
}

/// The name of the season showing: pressing it opens the list.
struct SeasonPicker: View {
    let seasons: [Item]
    let season: Item
    var place = Menus.Place.under
    let pick: (Item) -> Void

    var body: some View {
        if seasons.count > 1 {
            MenuButton(name: season.displayTitle, place: place, width: 520, grow: 1) { _ in
                ForEach(seasons) { s in MenuRow(s.displayTitle, selected: s.id == season.id, trailing: s.childCount.map(String.init)) { pick(s) } }
            } label: { on in
                HStack(spacing: 14) {
                    Text(season.displayTitle).font(.heading(size: 42)).lineLimit(1)
                    Image(systemName: "chevron.down").font(.ui(26, .bold)).opacity(0.6)
                }
                .foregroundStyle(on ? Color.wrenInk : .wrenCream).padding(.horizontal, 18).padding(.vertical, 6)
                .background(on ? Color.wrenCream : .clear, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
            }
        } else {
            Text(season.displayTitle).font(.heading(size: 42)).padding(.horizontal, 18).padding(.vertical, 6)
        }
    }
}
