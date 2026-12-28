import ImageIO
import SwiftUI

/// Artwork, drawn from memory when it has been seen before. AsyncImage keeps
/// nothing, so every card scrolling back into view fetched and decoded its
/// art again on the way to the screen.
struct RemoteImage: View {
    let url: URL?
    var contentMode: ContentMode = .fill
    @State private var loaded: (url: URL, image: CGImage)?

    var body: some View {
        let image = url.flatMap { u in loaded?.url == u ? loaded?.image : ArtworkCache.shared.cached(u) }
        ZStack {
            if let image {
                Image(decorative: image, scale: 1).resizable().aspectRatio(contentMode: contentMode)
            } else {
                Rectangle().fill(Color.white.opacity(0.06))
            }
        }
        .task(id: url) {
            guard let url, ArtworkCache.shared.cached(url) == nil else { return }
            if let img = await ArtworkCache.shared.image(url), !Task.isCancelled {
                // A fade for each image as it lands costs frames mid-scroll.
                withAnimation(ScrollActivity.isScrolling ? nil : .easeOut(duration: 0.2)) { loaded = (url, img) }
            }
        }
    }
}

/// Decoded artwork by URL. Images are fetched and decoded off the main
/// thread, once each however many cards ask at the same time.
final class ArtworkCache: @unchecked Sendable {
    static let shared = ArtworkCache()
    private let cache = NSCache<NSURL, CGImage>()
    private let lock = NSLock()
    private var loads: [URL: Task<CGImage?, Never>] = [:]

    init() { cache.totalCostLimit = 320 << 20 }

    func cached(_ url: URL) -> CGImage? { cache.object(forKey: url as NSURL) }

    func image(_ url: URL) async -> CGImage? {
        if let img = cached(url) { return img }
        let task = lock.withLock {
            if let t = loads[url] { return t }
            let t = Task.detached(priority: .userInitiated) { [self] () -> CGImage? in
                defer { _ = lock.withLock { loads.removeValue(forKey: url) } }
                guard let (data, resp) = try? await URLSession.shared.data(from: url),
                      (resp as? HTTPURLResponse)?.statusCode ?? 200 < 400,
                      let img = Self.decode(data) else { return nil }
                cache.setObject(img, forKey: url as NSURL, cost: img.bytesPerRow * img.height)
                return img
            }
            loads[url] = t
            return t
        }
        return await task.value
    }

    /// Decodes now rather than when first drawn, which would be on the main thread.
    private static func decode(_ data: Data) -> CGImage? {
        guard let src = CGImageSourceCreateWithData(data as CFData, [kCGImageSourceShouldCache: false] as CFDictionary) else { return nil }
        return CGImageSourceCreateImageAtIndex(src, 0, [kCGImageSourceShouldCacheImmediately: true] as CFDictionary)
    }
}

/// Playback progress along the bottom of artwork.
struct ProgressStrip: View {
    let fraction: Double
    var body: some View {
        GeometryReader { g in
            ZStack(alignment: .leading) {
                Rectangle().fill(.black.opacity(0.45))
                Rectangle().fill(Color.wrenEmber).frame(width: max(g.size.width * min(fraction, 1), 4))
            }
        }
        .frame(height: 4)
    }
}

/// "52m left" for something partly watched.
func timeLeft(_ p: WatchState) -> String? {
    let left = p.duration - p.position
    guard p.duration > 0, left > 60, !p.watched else { return nil }
    return "\(formatDuration(left)) left"
}

/// An icon-only action in a card (pause, remove, reorder): a faint circle.
struct IconCircleStyle: ButtonStyle {
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.callout.weight(.medium))
            .foregroundStyle(configuration.role == .destructive ? Color.red.opacity(0.9) : Color.primary)
            .frame(width: 28, height: 28)
            .background(.white.opacity(configuration.isPressed ? 0.16 : 0.07), in: Circle())
            .opacity(enabled ? 1 : 0.35)
            .contentShape(Circle())
            .handPointer()
    }
}

extension ButtonStyle where Self == IconCircleStyle {
    static var iconCircle: IconCircleStyle { IconCircleStyle() }
}

extension View {
    /// The faint fill and hairline every card in the app sits on.
    func cardBackground(cornerRadius: CGFloat = 16) -> some View {
        background(Color(red: 0.114, green: 0.102, blue: 0.133).opacity(0.85), in: RoundedRectangle(cornerRadius: cornerRadius, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: cornerRadius, style: .continuous).strokeBorder(.white.opacity(0.07)))
    }

    /// A text field drawn like the Live TV search box rather than the
    /// system's bezel.
    func wrenField() -> some View {
        textFieldStyle(.plain)
            .padding(.horizontal, 12)
            .frame(height: 34)
            .background(Color.wrenCream.opacity(0.08), in: RoundedRectangle(cornerRadius: 9, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 9, style: .continuous).strokeBorder(.white.opacity(0.08)))
    }
}

/// A titled card.
struct Panel<Content: View>: View {
    let title: String
    @ViewBuilder var content: Content

    init(_ title: String, @ViewBuilder content: () -> Content) {
        self.title = title
        self.content = content()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(title).font(.headline)
            content
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(16)
        .cardBackground()
    }
}

/// A heading like a Home row's over a card of rows split by hairlines, with
/// an optional note under it. Settings, libraries and downloads all use it.
struct CardSection<Content: View>: View {
    let title: String?
    var subtitle: String?
    var footer: String?
    @ViewBuilder var content: Content

    init(_ title: String?, subtitle: String? = nil, footer: String? = nil, @ViewBuilder content: () -> Content) {
        self.title = title
        self.subtitle = subtitle
        self.footer = footer
        self.content = content()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if let title {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(title).font(.heading(size: 17))
                    if let subtitle { Text(subtitle).font(.callout).foregroundStyle(Color.wrenMuted) }
                }
            }
            Group(subviews: content) { rows in
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(rows) { row in
                        if row.id != rows.first?.id { Rectangle().fill(.white.opacity(0.06)).frame(height: 1) }
                        row.padding(.vertical, 12).frame(minHeight: 60)
                    }
                }
                .padding(.horizontal, 20)
                .padding(.vertical, 2)
                .frame(maxWidth: .infinity, alignment: .leading)
                .cardBackground()
            }
            if let footer {
                Text(footer).font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, 4)
            }
        }
    }
}

/// One setting: its name, and a line about it, on the left; the control on
/// the right.
struct SettingRow<Control: View>: View {
    let title: String
    var detail: String?
    @ViewBuilder var control: Control

    init(_ title: String, detail: String? = nil, @ViewBuilder control: () -> Control) {
        self.title = title
        self.detail = detail
        self.control = control()
    }

    var body: some View {
        HStack(spacing: 16) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.system(size: 14, weight: .medium))
                if let detail { Text(detail).font(.system(size: 12.5)).foregroundStyle(Color.wrenMuted) }
            }
            Spacer(minLength: 12)
            control
        }
    }
}

/// A setting that's on or off, as an ember switch.
struct SettingToggle: View {
    let title: String
    var detail: String?
    @Binding var isOn: Bool

    init(_ title: String, detail: String? = nil, isOn: Binding<Bool>) {
        self.title = title
        self.detail = detail
        self._isOn = isOn
    }

    var body: some View {
        SettingRow(title, detail: detail) {
            Toggle(title, isOn: $isOn).toggleStyle(EmberToggleStyle())
        }
    }
}

/// The body of an admin page: scrolls, padded like every other page, and
/// kept to a readable width.
struct PageScroll<Content: View>: View {
    var maxWidth: CGFloat = 820
    @ViewBuilder var content: Content

    init(maxWidth: CGFloat = 820, @ViewBuilder content: () -> Content) {
        self.maxWidth = maxWidth
        self.content = content()
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 28) { content }
                .frame(maxWidth: maxWidth, alignment: .leading)
                .padding(.horizontal, pageGutter)
                .underMenu()
                .padding(.bottom, 40)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

/// A card's lines under its artwork.
struct CardText: View {
    let title: String
    var sub: String = ""
    var coming: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(title).font(.system(size: 13.5, weight: .medium)).foregroundStyle(Color.wrenCream).lineLimit(1)
            if let coming {
                Text(coming).font(.system(size: 12)).foregroundStyle(Color.wrenEmberText).lineLimit(1)
            } else if !sub.isEmpty {
                Text(sub).font(.system(size: 12)).foregroundStyle(Color.wrenMuted).lineLimit(1)
            }
        }
        .padding(.top, 9)
    }
}

struct PosterCard: View {
    @Environment(AppState.self) private var state
    let item: Item
    var width: CGFloat = PosterSize.width(150)

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            RemoteImage(url: state.api?.imageURL(item.posterPath))
                .frame(width: width, height: width * 1.5)
                .overlay {
                    if item.posterPath == nil {
                        Text(item.title).font(.headline).multilineTextAlignment(.center).padding(8)
                    }
                }
                .overlay(alignment: .bottom) {
                    if item.inProgress, let p = item.progress { ProgressStrip(fraction: p.fraction) }
                }
                .overlay(alignment: .topTrailing) {
                    if item.isWatched {
                        WatchedTick().padding(7)
                    } else if let n = item.unwatchedCount, n > 0 {
                        Text("\(n)").font(.system(size: 11, weight: .bold)).foregroundStyle(.white)
                            .padding(.horizontal, 7).frame(minHeight: 20)
                            .background(Color.wrenEmber, in: Capsule())
                            .padding(7)
                    }
                }
                .hoverLift()
                .ambient(item.backdropPath) { item.heroEntry }
            CardText(title: item.displayTitle, sub: sub)
        }
        .frame(width: width, alignment: .leading)
        .contentShape(Rectangle())
    }

    private var sub: String {
        if item.kind == "show", let n = item.childCount, n > 0 { return "\(n) episode\(n == 1 ? "" : "s")" }
        if let y = item.year, item.kind != "season" { return String(y) }
        return ""
    }
}

struct LandscapeCard: View {
    @Environment(AppState.self) private var state
    let item: Item
    var width: CGFloat = PosterSize.width(280)

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            RemoteImage(url: state.api?.imageURL(item.stillPath ?? item.backdropPath, size: "w780"))
                .frame(width: width, height: width * 9 / 16)
                .overlay(alignment: .bottom) {
                    if let p = item.progress, p.position > 0, !p.watched { ProgressStrip(fraction: p.fraction) }
                }
                .hoverLift()
                .ambient(item.backdropPath) { item.heroEntry }
            let left = item.progress.flatMap(timeLeft)
            CardText(title: item.showTitle ?? item.title,
                     sub: [item.kind == "episode" ? item.episodeLabel + " · " + item.title : item.year.map { String($0) }, left]
                        .compactMap { $0 }.joined(separator: " · "))
        }
        .frame(width: width, alignment: .leading)
        .contentShape(Rectangle())
    }
}

/// A small quality or rating tag ("4K", "DOLBY VISION", "PG-13").
struct Badge: View {
    let text: String
    var body: some View {
        Text(text.uppercased())
            .font(.system(size: 10, weight: .bold))
            .kerning(0.4)
            .foregroundStyle(.white.opacity(0.9))
            .padding(.horizontal, 6).padding(.vertical, 3)
            .background(.white.opacity(0.16), in: RoundedRectangle(cornerRadius: 4))
    }
}

struct Shelf<Content: View>: View {
    let title: String
    var subtitle: String?
    /// Where the title leads, if anywhere.
    var link: (any Hashable)?
    @ViewBuilder let content: Content

    init(title: String, subtitle: String? = nil, link: (any Hashable)? = nil, @ViewBuilder content: () -> Content) {
        self.title = title
        self.subtitle = subtitle
        self.link = link
        self.content = content()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Group {
                if let link {
                    NavigationLink(value: link) {
                        HStack(alignment: .firstTextBaseline, spacing: 8) {
                            heading
                            Image(systemName: "chevron.right").font(.system(size: 12, weight: .bold)).foregroundStyle(Color.wrenMuted)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain).handPointer()
                } else {
                    HStack(alignment: .firstTextBaseline, spacing: 8) { heading }
                }
            }
            .padding(.horizontal, pageGutter)
            // Vertical room inside the scroll view so hover rings and lifted
            // cards aren't clipped by its bounds; pulled back out so rows keep
            // their spacing.
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(alignment: .top, spacing: 16) { content }
                    .padding(.horizontal, pageGutter)
                    .padding(.vertical, 24)
            }
            .padding(.vertical, -24)
        }
    }

    @ViewBuilder
    private var heading: some View {
        Text(title).font(.heading(size: 18)).foregroundStyle(Color.wrenCream)
        if let subtitle { Text(subtitle).font(.system(size: 13)).foregroundStyle(Color.wrenMuted) }
    }
}

func formatDuration(_ seconds: Double) -> String {
    let s = Int(seconds.rounded())
    let h = s / 3600, m = (s % 3600) / 60
    return h > 0 ? "\(h)h \(m)m" : "\(m)m"
}

func formatClock(_ seconds: Double) -> String {
    guard seconds.isFinite, seconds >= 0 else { return "0:00" }
    let s = Int(seconds)
    let h = s / 3600, m = (s % 3600) / 60, sec = s % 60
    return h > 0 ? String(format: "%d:%02d:%02d", h, m, sec) : String(format: "%d:%02d", m, sec)
}
