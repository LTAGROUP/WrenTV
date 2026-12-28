import SwiftUI

/// A streaming service's tile: its own artwork on one solid field of its
/// colour, edge to edge.
struct ServiceFace: View {
    let name: String
    let color: String?
    let logo: URL?
    /// The tile's, which the artwork is sized from.
    let height: CGFloat
    @State private var art: ServiceArt?

    var body: some View {
        let k = height / 112
        let art = art ?? logo.flatMap(ServiceArt.cached)
        let base = Color(hex: color) ?? Color(red: 0.23, green: 0.21, blue: 0.25)
        ZStack {
            switch art?.field {
            case .solid(let c): c
            case .edges(let left, let right):
                HStack(spacing: 0) {
                    LinearGradient(colors: left, startPoint: .top, endPoint: .bottom)
                    LinearGradient(colors: right, startPoint: .top, endPoint: .bottom)
                }
            case .brand, nil: base
            }
            if let art {
                let lifted = !art.field.isEdges
                Image(decorative: art.image, scale: 1).resizable().scaledToFit()
                    .frame(width: (lifted ? 136 : 128) * k, height: (lifted ? 136 : 128) * k)
                    .mask {
                        LinearGradient(stops: lifted ? [.init(color: .black, location: 0)]
                                       : [.init(color: .clear, location: 0.03), .init(color: .black, location: 0.14),
                                          .init(color: .black, location: 0.86), .init(color: .clear, location: 0.97)],
                                       startPoint: .leading, endPoint: .trailing)
                    }
            } else {
                Text(name).font(.heading(size: 16 * k)).foregroundStyle(.white.opacity(0.9)).lineLimit(2).multilineTextAlignment(.center).padding(12 * k)
            }
        }
        .task(id: logo) { if let logo { self.art = await ServiceArt.load(logo, name: name) } }
    }
}

/// A service's logo made ready for its tile. The images are app icons: a
/// mark on white is lifted off to sit on the brand's colour, a few others are
/// lifted off their own background, and the rest have their edges carried out
/// to the tile's.
struct ServiceArt: @unchecked Sendable {
    enum Field: Sendable {
        case brand, solid(Color), edges([Color], [Color])
        var isEdges: Bool { if case .edges = self { true } else { false } }
    }

    let image: CGImage
    let field: Field

    private static let lock = NSLock()
    nonisolated(unsafe) private static var made: [URL: ServiceArt] = [:]

    static func cached(_ url: URL) -> ServiceArt? { lock.withLock { made[url] } }

    static func load(_ url: URL, name: String) async -> ServiceArt? {
        if let a = cached(url) { return a }
        guard let image = await ArtworkCache.shared.image(url) else { return nil }
        let art = await Task.detached(priority: .userInitiated) { make(image, name: name) }.value
        if let art { lock.withLock { made[url] = art } }
        return art
    }

    /// Icons whose own background wouldn't carry to the tile's edges: the
    /// tile's colour, how the mark is told from its background, and whether
    /// it keeps its colours.
    private static let lifted: [String: (field: (Double, Double, Double), floor: Double, gain: Double, keep: Bool)] = [
        "Hulu": ((0.071, 0.604, 0.341), 175, 3.4, false),
        "Disney+": ((0.027, 0.353, 0.439), 120, 2, false),
        "Apple TV+": ((0.086, 0.086, 0.086), 75, 2.4, true),
        "Apple TV": ((0.086, 0.086, 0.086), 75, 2.4, true),
        "Peacock": ((0.122, 0.11, 0.114), 75, 2.4, true),
        "Peacock Premium": ((0.122, 0.11, 0.114), 75, 2.4, true),
    ]

    private static func make(_ image: CGImage, name: String) -> ServiceArt? {
        let n = 300
        var px = [UInt8](repeating: 0, count: n * n * 4)
        let space = CGColorSpaceCreateDeviceRGB(), info = CGImageAlphaInfo.premultipliedLast.rawValue
        guard let ctx = CGContext(data: &px, width: n, height: n, bitsPerComponent: 8, bytesPerRow: n * 4, space: space, bitmapInfo: info) else { return nil }
        ctx.interpolationQuality = .high
        ctx.setFillColor(gray: 1, alpha: 1)
        ctx.fill(CGRect(x: 0, y: 0, width: n, height: n))
        ctx.draw(image, in: CGRect(x: 0, y: 0, width: n, height: n))
        func at(_ x: Double, _ y: Double) -> (Double, Double, Double) {
            let i = (Int(y * Double(n - 1)) * n + Int(x * Double(n - 1))) * 4
            return (Double(px[i]), Double(px[i + 1]), Double(px[i + 2]))
        }
        let ys = [0.1, 0.5, 0.88]
        let left = ys.map { at(0.08, $0) }, right = ys.map { at(0.92, $0) }
        func lift(_ alpha: (Int, Int, Double, Double, Double) -> Double, keep: Bool) -> CGImage? {
            var out = px
            for y in 0..<n {
                for x in 0..<n {
                    let i = (y * n + x) * 4
                    let a = min(max(alpha(x, y, Double(px[i]), Double(px[i + 1]), Double(px[i + 2])), 0), 255) / 255
                    for c in 0..<3 { out[i + c] = UInt8((keep ? Double(px[i + c]) : 255) * a) }
                    out[i + 3] = UInt8(a * 255)
                }
            }
            return out.withUnsafeMutableBytes { b in
                CGContext(data: b.baseAddress, width: n, height: n, bitsPerComponent: 8, bytesPerRow: n * 4, space: space, bitmapInfo: info)?.makeImage()
            }
        }
        let white = [left[1], right[1]].allSatisfy { min($0.0, $0.1, $0.2) >= 240 }
        if white {
            return lift({ _, _, r, g, b in (248 - min(r, g, b)) * 1.7 }, keep: false).map { ServiceArt(image: $0, field: .brand) }
        }
        if let l = lifted[name] {
            let inside = 0.07...0.95
            return lift({ x, y, r, g, b in
                let u = Double(x) / Double(n), v = Double(y) / Double(n)
                // Past the icon's rounded corners is white, not the mark.
                guard inside.contains(u), v >= 0.1, v <= 0.9, abs(2 * u - 1) * abs(2 * v - 1) < 0.55 else { return 0 }
                return ((l.keep ? max(r, g, b) : min(r, g, b)) - l.floor) * l.gain
            }, keep: l.keep).map { ServiceArt(image: $0, field: .solid(Color(red: l.field.0, green: l.field.1, blue: l.field.2))) }
        }
        func colors(_ s: [(Double, Double, Double)]) -> [Color] { s.map { Color(red: $0.0 / 255, green: $0.1 / 255, blue: $0.2 / 255) } }
        return ServiceArt(image: image, field: .edges(colors(left), colors(right)))
    }
}
