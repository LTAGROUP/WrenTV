import CoreImage.CIFilterBuiltins
import SwiftUI
import UIKit

extension Color {
    /// Cards and fields on a page.
    static let wrenSurface = wrenRaised
}

/// Sizes for the 1920×1080 point TV screen.
enum TV {
    static let gutter: CGFloat = 96
    static let gap: CGFloat = 32
    static var poster: CGFloat { 268 * PosterSize.current.scale }
    static var landscape: CGFloat { 480 * PosterSize.current.scale }
    /// Posters across a grid: six at the usual size.
    static var columns: Int { PosterSize.current == .small ? 7 : PosterSize.current == .large ? 5 : 6 }
    /// What fills the page's width with that many.
    static var gridPoster: CGFloat { (1920 - gutter * 2 - gap * CGFloat(columns - 1)) / CGFloat(columns) }
}

/// The app's page color, edge to edge.
struct WrenBackground: View {
    var body: some View { Color.wrenBackground.ignoresSafeArea() }
}

struct RemoteImage: View {
    let url: URL?
    var contentMode: ContentMode = .fill
    /// Nothing in its place while it loads, for artwork behind a page.
    var quiet = false

    var body: some View {
        if contentMode == .fill {
            Color.clear.overlay { image }.clipped()
        } else {
            image
        }
    }

    private var image: some View {
        AsyncImage(url: url, transaction: Transaction(animation: .easeOut(duration: 0.2))) { phase in
            if let image = phase.image {
                image.resizable().aspectRatio(contentMode: contentMode)
            } else if contentMode == .fill, !quiet {
                Rectangle().fill(Color.white.opacity(0.06))
            }
        }
    }
}

/// Playback progress along the bottom of artwork.
struct ProgressStrip: View {
    let fraction: Double
    var body: some View {
        GeometryReader { g in
            ZStack(alignment: .leading) {
                Color.black.opacity(0.45)
                Color.wrenEmber.frame(width: max(g.size.width * min(fraction, 1), 8))
            }
        }
        .frame(height: 8)
    }
}

/// A small rounded label like "4K" or "Dolby Vision".
struct Badge: View {
    let text: String
    var body: some View {
        Text(text.uppercased()).font(.ui(22, .semibold)).foregroundStyle(Color.wrenCream.opacity(0.92)).lineLimit(1)
            .padding(.horizontal, 14).padding(.vertical, 5)
            .background(.white.opacity(0.16), in: RoundedRectangle(cornerRadius: 8))
    }
}

/// A centered message for empty or failed pages.
struct EmptyState: View {
    let title: String
    var message: String?
    var symbol: String? = "film.stack"

    var body: some View {
        VStack(spacing: 16) {
            if let symbol { Image(systemName: symbol).font(.ui(84)).foregroundStyle(Color.wrenFaint).padding(.bottom, 12) }
            Text(title).font(.heading(size: 44))
            if let message { Text(message).font(.ui(31)).foregroundStyle(Color.wrenMuted).frame(maxWidth: 1240) }
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
        .padding(.vertical, 120).padding(.horizontal, TV.gutter)
    }
}

/// A QR code for a link, drawn crisp at any size.
struct QRCode: View {
    let text: String

    var body: some View {
        if let image = Self.image(text) {
            Image(uiImage: image)
                .interpolation(.none)
                .resizable()
                .scaledToFit()
        }
    }

    static func image(_ text: String) -> UIImage? {
        let f = CIFilter.qrCodeGenerator()
        f.message = Data(text.utf8)
        f.correctionLevel = "M"
        guard let out = f.outputImage,
              let cg = CIContext().createCGImage(out, from: out.extent) else { return nil }
        return UIImage(cgImage: cg)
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

/// "52m left" for something partly watched.
func timeLeft(_ p: WatchState) -> String? {
    let left = p.duration - p.position
    guard p.duration > 0, left > 60, !p.watched else { return nil }
    return "\(formatDuration(left)) left"
}

extension Item {
    /// What the player shows for this item.
    var playTarget: PlayTarget {
        PlayTarget(itemId: id, title: kind == "episode" ? (showTitle ?? title) : title,
                   subtitle: kind == "episode" ? "\(episodeLabel) · \(title)" : nil)
    }

    /// "2019 · PG-13 · Drama · 2h 4m · ★ 7.9"
    var metaLine: String {
        var parts: [String] = []
        if kind == "episode" { parts.append("\(episodeLabel) · \(title)") }
        if let year { parts.append(String(year)) }
        if let c = contentRating, !c.isEmpty { parts.append(c) }
        if let g = genres?.first { parts.append(g) }
        if let r = runtimeMin, r > 0 { parts.append(formatDuration(Double(r * 60))) }
        if let r = rating, r > 0 { parts.append(String(format: "★ %.1f", r)) }
        return parts.joined(separator: " · ")
    }
}

/// Opens a library item's page.
struct ItemRoute: Hashable {
    var id: String
    var title: String
}

extension Color {
    /// "#rrggbb", or nil.
    init?(hex: String?) {
        guard var s = hex?.trimmingCharacters(in: .whitespaces), !s.isEmpty else { return nil }
        if s.hasPrefix("#") { s.removeFirst() }
        guard s.count == 6, let v = Int(s, radix: 16) else { return nil }
        self.init(red: Double((v >> 16) & 0xFF) / 255, green: Double((v >> 8) & 0xFF) / 255, blue: Double(v & 0xFF) / 255)
    }
}

/// A streaming service's tile face: its icon, ringed so it stands off any
/// colour, over its name on a dark wash of its colour. The same for every
/// service, on every app.
struct ServiceFace: View {
    let name: String
    let color: String?
    let logo: URL?
    let height: CGFloat
    var font: Font = .ui(28)

    var body: some View {
        let side = height * 0.46
        let shape = RoundedRectangle(cornerRadius: side * 0.22, style: .continuous)
        ZStack {
            Color(hex: color) ?? Color(red: 0.23, green: 0.21, blue: 0.25)
            LinearGradient(colors: [Self.ink.opacity(0.45), Self.ink.opacity(0.84)], startPoint: .topLeading, endPoint: .bottomTrailing)
            RadialGradient(colors: [.white.opacity(0.08), .clear], center: .top, startRadius: 0, endRadius: height * 0.9)
            VStack(spacing: height * 0.07) {
                RemoteImage(url: logo)
                    .frame(width: side, height: side)
                    .clipShape(shape)
                    .overlay(shape.strokeBorder(.white.opacity(0.22), lineWidth: 1))
                    .shadow(color: .black.opacity(0.45), radius: side * 0.12, y: side * 0.07)
                Text(name).font(font.weight(.semibold)).foregroundStyle(.white.opacity(0.94)).lineLimit(1)
                    .shadow(color: .black.opacity(0.4), radius: 4, y: 1)
            }
            .padding(.horizontal, 10)
        }
    }

    private static let ink = Color(red: 0.047, green: 0.043, blue: 0.063)
}
