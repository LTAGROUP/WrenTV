import SwiftUI

/// How subtitles look, on this device: the file's own and those found online.
struct SubtitleStyle: Codable, Equatable {
    enum Tint: String, Codable, CaseIterable {
        case white, yellow, grey, cyan, green

        var rgb: (Double, Double, Double) {
            switch self {
            case .white: (1, 1, 1)
            case .yellow: (1, 0.9, 0.3)
            case .grey: (0.76, 0.76, 0.76)
            case .cyan: (0.5, 0.93, 1)
            case .green: (0.55, 0.96, 0.58)
            }
        }

        var color: Color { Color(red: rgb.0, green: rgb.1, blue: rgb.2) }
    }

    enum Edge: String, Codable, CaseIterable { case outline, shadow, none }

    /// Where the lines rest: near the foot of the picture, or on the very
    /// bottom edge of the screen, in the black under a wide picture.
    enum Place: String, Codable, CaseIterable {
        case picture, screen
        var name: String { self == .picture ? "Picture" : "Screen edge" }
        /// For a narrow menu.
        var short: String { self == .picture ? "Picture" : "Edge" }
    }

    static let sizes: [(value: Double, name: String, short: String)] = [
        (0.4, "Tiny", "XXS"), (0.55, "Extra small", "XS"), (0.75, "Small", "S"), (1, "Medium", "M"), (1.3, "Large", "L"), (1.65, "Extra large", "XL")]
    static let highest = 0.3

    var size = 1.0
    var tint = Tint.white
    /// A color of the viewer's own in place of the tint, as "#FF8800".
    var hex: String?
    /// How solid the black behind the words is.
    var background = 0.0
    var edge = Edge.outline
    var place = Place.picture
    /// How far up from where they rest, as a part of the picture's height.
    var raised = 0.0
    /// Heavier letters.
    var bold = false

    init() {}

    /// A look kept before some of these existed keeps the rest of itself.
    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let usual = SubtitleStyle()
        size = (try? c.decode(Double.self, forKey: .size)) ?? usual.size
        tint = (try? c.decode(Tint.self, forKey: .tint)) ?? usual.tint
        hex = (try? c.decode(String.self, forKey: .hex)).flatMap(Self.hex)
        background = (try? c.decode(Double.self, forKey: .background)) ?? usual.background
        edge = (try? c.decode(Edge.self, forKey: .edge)) ?? usual.edge
        place = (try? c.decode(Place.self, forKey: .place)) ?? usual.place
        raised = (try? c.decode(Double.self, forKey: .raised)) ?? usual.raised
        bold = (try? c.decode(Bool.self, forKey: .bold)) ?? usual.bold
    }

    /// What someone typed as a color: "f80", "#FF8800". Nil when it isn't one.
    static func hex(_ typed: String) -> String? {
        var t = typed.trimmingCharacters(in: .whitespaces).uppercased()
        if t.hasPrefix("#") { t.removeFirst() }
        if t.count == 3 { t = t.map { "\($0)\($0)" }.joined() }
        return t.count == 6 && t.allSatisfy { $0.isASCII && $0.isHexDigit } ? "#" + t : nil
    }

    var rgb: (Double, Double, Double) {
        guard let hex, let n = Int(hex.dropFirst(), radix: 16) else { return tint.rgb }
        return (Double(n >> 16 & 255) / 255, Double(n >> 8 & 255) / 255, Double(n & 255) / 255)
    }

    var color: Color { Color(red: rgb.0, green: rgb.1, blue: rgb.2) }

    /// One of the ready colors, which takes the place of the viewer's own.
    mutating func pick(_ t: Tint) {
        tint = t
        hex = nil
    }

    var weight: Font.Weight { bold ? .heavy : .semibold }

    /// The letters' size on a picture this tall.
    func points(_ height: CGFloat) -> CGFloat {
        #if os(macOS)
        max(height * 0.045 * size, 8)
        #else
        max(max(height * 0.048, 15) * size, 8)
        #endif
    }

    /// How far a line sits from the screen's bottom edge. `usual` is its place
    /// near the foot of the picture, and `clear` what the controls need under it.
    func bottom(_ usual: CGFloat, clear: CGFloat = 0, height: CGFloat) -> CGFloat {
        max(place == .screen ? height * 0.008 : usual, clear) + raised * height
    }
}

/// How far the viewer has moved the subtitles that are on, in seconds: later,
/// or earlier below zero. It lasts until others are turned on.
enum SubtitleShift {
    static func moved(_ shift: Double, by d: Double) -> Double { min(max(((shift + d) * 10).rounded() / 10, -300), 300) }

    static func name(_ shift: Double) -> String {
        shift == 0 ? "As they are" : "\(abs(shift).formatted(.number.precision(.fractionLength(1)))) s \(shift < 0 ? "earlier" : "later")"
    }
}

/// The look in use, kept on this device.
@Observable @MainActor
final class SubtitleLook {
    static let shared = SubtitleLook()
    private static let key = "subtitleStyle"

    var style: SubtitleStyle {
        didSet {
            if style != oldValue, let d = try? JSONEncoder().encode(style) { UserDefaults.standard.set(d, forKey: Self.key) }
        }
    }

    private init() {
        style = UserDefaults.standard.data(forKey: Self.key).flatMap { try? JSONDecoder().decode(SubtitleStyle.self, from: $0) } ?? SubtitleStyle()
    }
}
