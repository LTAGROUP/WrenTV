import ImageIO
import SwiftUI

/// Sizes that change between iPhone (compact width) and iPad.
struct Metrics {
    var compact: Bool

    /// Space between the screen edge and content.
    var gutter: CGFloat { compact ? 16 : 28 }
    /// Posters and tiles scale with the Poster Size setting.
    var poster: CGFloat { (compact ? 112 : 150) * PosterSize.current.scale }
    var landscape: CGFloat { (compact ? 250 : 280) * PosterSize.current.scale }
    var heroHeight: CGFloat { compact ? 500 : 560 }
    var heroTitle: CGFloat { compact ? 33 : 44 }
    /// Tiles for genres and services.
    var hub: CGSize { compact ? CGSize(width: 148, height: 84) : CGSize(width: 184, height: 104) }
    var cardSpacing: CGFloat { compact ? 12 : 16 }
    /// Columns for grids of posters.
    var columns: [GridItem] {
        let k = PosterSize.current.scale
        return compact ? [GridItem(.adaptive(minimum: 100 * k, maximum: 160 * k), spacing: 12)]
                       : [GridItem(.adaptive(minimum: 150 * k, maximum: 180 * k), spacing: 22)]
    }
    var rowSpacing: CGFloat { compact ? 18 : 26 }
}

extension EnvironmentValues {
    var metrics: Metrics { Metrics(compact: horizontalSizeClass == .compact) }
}

struct RemoteImage: View {
    let url: URL?
    var contentMode: ContentMode = .fill
    @State private var loaded: (url: URL, image: CGImage)?

    var body: some View {
        if contentMode == .fill {
            // Takes exactly the space it's offered and crops; a filled image
            // left to size itself grows wider than the screen.
            Color.clear
                .overlay { image }
                .clipped()
        } else {
            image
        }
    }

    private var image: some View {
        let image = url.flatMap { u in loaded?.url == u ? loaded?.image : ArtworkCache.shared.cached(u) }
        return ZStack {
            if let image {
                Image(decorative: image, scale: 1).resizable().aspectRatio(contentMode: contentMode)
            } else {
                // A logo's box would show as a bar.
                Rectangle().fill(Color.white.opacity(contentMode == .fill ? 0.06 : 0))
            }
        }
        .task(id: url) {
            guard let url, ArtworkCache.shared.cached(url) == nil else { return }
            if let img = await ArtworkCache.shared.image(url), !Task.isCancelled {
                withAnimation(.easeOut(duration: 0.2)) { loaded = (url, img) }
            }
        }
    }
}

/// Decoded artwork by URL. AsyncImage keeps nothing, so every card scrolling
/// back into view fetched and decoded its art again; here images are fetched
/// and decoded off the main thread, once each however many cards ask.
final class ArtworkCache: @unchecked Sendable {
    static let shared = ArtworkCache()
    private let cache = NSCache<NSURL, CGImage>()
    private let lock = NSLock()
    private var loads: [URL: Task<CGImage?, Never>] = [:]
    /// The first posters loaded, for behind the sign-in pages.
    private var kept: [CGImage] = []
    var posters: [CGImage] { lock.withLock { kept } }

    init() { cache.totalCostLimit = 200 << 20 }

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
                if abs(Double(img.height) / Double(max(img.width, 1)) - 1.5) < 0.05 {
                    lock.withLock { if kept.count < 32 { kept.append(img) } }
                }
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
                Capsule().fill(.white.opacity(0.28))
                Capsule().fill(Color.wrenEmber).frame(width: max(g.size.width * min(fraction, 1), 4))
            }
        }
        .frame(height: 4)
        .padding(.horizontal, 8)
        .padding(.bottom, 8)
        .shadow(color: .black.opacity(0.4), radius: 3)
    }
}

/// "52m left" for something partly watched.
func timeLeft(_ p: WatchState) -> String? {
    let left = p.duration - p.position
    guard p.duration > 0, left > 60, !p.watched else { return nil }
    return "\(formatDuration(left)) left"
}

struct PosterCard: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let item: Item
    var width: CGFloat?
    /// Fills its grid column instead of a fixed width.
    var fill = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ZStack(alignment: .topTrailing) {
                Color.clear
                    .aspectRatio(2 / 3, contentMode: .fit)
                    .overlay { RemoteImage(url: state.api?.imageURL(item.posterPath)) }
                    .overlay {
                        if item.posterPath == nil {
                            Text(item.title).font(.headline).multilineTextAlignment(.center).padding(8)
                        }
                    }
                    .overlay(alignment: .bottom) {
                        if item.inProgress, let p = item.progress { ProgressStrip(fraction: p.fraction) }
                    }
                    .clipShape(RoundedRectangle(cornerRadius: 10))
                    .hoverLift(cornerRadius: 10)
                if item.isWatched {
                    WatchedTick().padding(7)
                } else if let n = item.unwatchedCount, n > 0 {
                    Text("\(n)")
                        .font(.caption.bold()).foregroundStyle(.white)
                        .padding(.horizontal, 7).padding(.vertical, 3)
                        .background(Color.wrenEmber, in: Capsule())
                        .padding(6)
                }
            }
            Text(item.displayTitle).font(.subheadline.weight(.medium)).lineLimit(1)
            if item.kind == "show", let n = item.childCount, n > 0 {
                Text("\(n) episode\(n == 1 ? "" : "s")").font(.footnote).foregroundStyle(Color.wrenMuted)
            } else if let y = item.year, item.kind != "season" {
                Text(String(y)).font(.footnote).foregroundStyle(Color.wrenMuted)
            }
        }
        .frame(width: fill ? nil : (width ?? m.poster))
        .frame(maxWidth: fill ? .infinity : nil, alignment: .leading)
        .contentShape(Rectangle())
    }
}

struct LandscapeCard: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let item: Item
    var width: CGFloat?
    var fill = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Color.clear
                .aspectRatio(16 / 9, contentMode: .fit)
                .overlay { RemoteImage(url: state.api?.imageURL(item.stillPath ?? item.backdropPath, size: "w500")) }
                .overlay(alignment: .bottom) {
                    if let p = item.progress, p.position > 0, !p.watched { ProgressStrip(fraction: p.fraction) }
                }
                .clipShape(RoundedRectangle(cornerRadius: 10))
                .hoverLift(cornerRadius: 10)
            let left = item.progress.flatMap(timeLeft)
            if item.kind == "episode" {
                Text(item.showTitle ?? item.title).font(.subheadline.weight(.medium)).lineLimit(1)
                Text([item.episodeLabel + " · " + item.title, left].compactMap { $0 }.joined(separator: " · "))
                    .font(.footnote).foregroundStyle(Color.wrenMuted).lineLimit(1)
            } else {
                Text(item.title).font(.subheadline.weight(.medium)).lineLimit(1)
                Text([item.year.map { String($0) }, left].compactMap { $0 }.joined(separator: " · "))
                    .font(.footnote).foregroundStyle(Color.wrenMuted)
            }
        }
        .frame(width: fill ? nil : (width ?? m.landscape))
        .frame(maxWidth: fill ? .infinity : nil, alignment: .leading)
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
    @Environment(\.metrics) private var m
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
                            Image(systemName: "chevron.right").font(.callout.bold()).foregroundStyle(.secondary)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                } else {
                    HStack(alignment: .firstTextBaseline, spacing: 8) { heading }
                }
            }
            .padding(.horizontal, m.gutter)
            // Vertical room inside the scroll view so hover rings and lifted
            // cards aren't clipped by its bounds; pulled back out so rows keep
            // their spacing.
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(alignment: .top, spacing: m.cardSpacing) { content }
                    .padding(.horizontal, m.gutter)
                    .padding(.vertical, 14)
            }
            .padding(.vertical, -14)
        }
    }

    @ViewBuilder
    private var heading: some View {
        Text(title).font(.heading(.title3))
        if let subtitle { Text(subtitle).font(.footnote).foregroundStyle(Color.wrenMuted) }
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


/// Modifiers that only exist on newer iOS versions. Older versions skip them.
extension View {
    /// The subtitle under a large navigation title (iOS 26+).
    @ViewBuilder func navigationSubtitleIfAvailable(_ subtitle: String) -> some View {
        if #available(iOS 26, *) { navigationSubtitle(subtitle) } else { self }
    }

    /// Shrinks the tab bar while scrolling down (iOS 26+).
    @ViewBuilder func minimizesTabBarOnScroll() -> some View {
        if #available(iOS 26, *) { tabBarMinimizeBehavior(.onScrollDown) } else { self }
    }
}
