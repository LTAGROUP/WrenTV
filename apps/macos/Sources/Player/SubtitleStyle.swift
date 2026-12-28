import AVFoundation
import SwiftUI

/// How subtitles look, on this Mac. Every kind follows it: the file's own and
/// found online, in either player. Pictures of text (Blu-ray, DVD), and in
/// mpv subtitles with a design of their own (ASS), only change size and height.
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

    static let sizes: [(value: Double, name: String, short: String)] = [(0.75, "Small", "S"), (1, "Medium", "M"), (1.3, "Large", "L"), (1.65, "Extra large", "XL")]
    static let highest = 0.3

    var size = 1.0
    var tint = Tint.white
    /// How solid the black behind the words is.
    var background = 0.0
    var edge = Edge.outline
    /// How far up from the usual place, as a part of the picture's height.
    var raised = 0.0

    /// The letters' size on a picture this tall.
    func points(_ height: CGFloat) -> CGFloat { height * 0.045 * size }

    /// The same look in mpv's words.
    var mpv: [(String, String)] {
        let (r, g, b) = tint.rgb
        let hex = { (x: Double) in String(format: "%02X", Int((min(max(x, 0), 1) * 255).rounded())) }
        let boxed = background > 0.005
        return [
            ("sub-scale", String(size)),
            ("sub-color", "#FF" + hex(r) + hex(g) + hex(b)),
            ("sub-outline-size", edge == .outline ? "2.2" : "0"),
            ("sub-border-style", boxed ? "background-box" : "outline-and-shadow"),
            // The box's colour, or the shadow's where there's no box.
            ("sub-back-color", "#" + (boxed ? hex(background) : edge == .shadow ? "D0" : "00") + "000000"),
            // The box's margin, or the shadow's distance.
            ("sub-shadow-offset", boxed ? "5" : edge == .shadow ? "2" : "0"),
            ("sub-pos", String(Int((100 - raised * 100).rounded()))),
        ]
    }
}

/// The look in use, kept on this Mac.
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

/// A line of subtitles as the app draws it.
struct CueText: View {
    let text: AttributedString
    let style: SubtitleStyle
    /// The picture's, which the letters grow with.
    let height: CGFloat

    init(_ text: AttributedString, style: SubtitleStyle, height: CGFloat) {
        self.text = text
        self.style = style
        self.height = height
    }

    var body: some View {
        let size = style.points(height)
        let line = style.edge == .outline ? max(0.8, size * 0.035) : 0
        Text(text)
            .font(.system(size: size, weight: .semibold))
            .multilineTextAlignment(.center)
            .foregroundStyle(style.tint.color)
            .shadow(color: .black.opacity(line > 0 ? 1 : 0), radius: 0, x: line, y: line)
            .shadow(color: .black.opacity(line > 0 ? 1 : 0), radius: 0, x: -line, y: -line)
            .shadow(color: .black.opacity(style.edge == .none ? 0 : 0.9), radius: size * 0.09, y: style.edge == .shadow ? size * 0.06 : 0)
            .padding(.horizontal, size * 0.35).padding(.vertical, size * 0.12)
            .background(Color.black.opacity(style.background), in: RoundedRectangle(cornerRadius: size * 0.2, style: .continuous))
            .padding(.horizontal, 60)
    }
}

/// Hands over the words of the subtitle AVPlayer has on, instead of its
/// drawing them.
final class CueReader: NSObject, AVPlayerItemLegibleOutputPushDelegate {
    let output = AVPlayerItemLegibleOutput()
    private let show: (AttributedString?) -> Void

    init(show: @escaping (AttributedString?) -> Void) {
        self.show = show
        super.init()
        output.suppressesPlayerRendering = true
        output.setDelegate(self, queue: .main)
    }

    func legibleOutput(_ output: AVPlayerItemLegibleOutput, didOutputAttributedStrings strings: [NSAttributedString],
                       nativeSampleBuffers: [Any], forItemTime itemTime: CMTime) {
        let lines = strings.map(Self.plain).filter { !$0.characters.isEmpty }
        show(lines.isEmpty ? nil : lines.dropFirst().reduce(lines[0]) { $0 + AttributedString("\n") + $1 })
    }

    func outputSequenceWasFlushed(_ output: AVPlayerItemOutput) { show(nil) }

    /// The words, and which of them lean. The look is the viewer's.
    private static func plain(_ s: NSAttributedString) -> AttributedString {
        var out = AttributedString()
        s.enumerateAttributes(in: NSRange(location: 0, length: s.length)) { a, r, _ in
            var part = AttributedString((s.string as NSString).substring(with: r))
            if a[NSAttributedString.Key(kCMTextMarkupAttribute_ItalicStyle as String)] as? Bool == true { part.inlinePresentationIntent = .emphasized }
            out += part
        }
        while let last = out.characters.last, last.isWhitespace { out.characters.removeLast() }
        return out
    }
}

// MARK: Choosing it

/// The choices, one to a line: in Settings, and over the film in the player.
struct SubtitleStyleRows: View {
    @Bindable private var look = SubtitleLook.shared
    /// The short form, for a menu.
    var compact = false

    var body: some View {
        row("Size") { Segments(SubtitleStyle.sizes.map { ($0.value, compact ? $0.short : $0.name) }, names: SubtitleStyle.sizes.map(\.name), selection: $look.style.size) }
        row("Color") {
            HStack(spacing: 8) {
                ForEach(SubtitleStyle.Tint.allCases, id: \.self) { t in
                    let on = look.style.tint == t
                    Button { look.style.tint = t } label: {
                        Circle().fill(t.color).frame(width: 20, height: 20)
                            .padding(3)
                            .overlay(Circle().strokeBorder(on ? Color.wrenEmber : .clear, lineWidth: 2))
                            .contentShape(Circle())
                    }
                    .buttonStyle(.plain).handPointer()
                    .accessibilityLabel(t.rawValue.capitalized)
                    .accessibilityAddTraits(on ? .isSelected : [])
                }
            }
        }
        row("Background") { amount("Background", $look.style.background, in: 0...1) }
        row("Edge") { Segments(SubtitleStyle.Edge.allCases.map { ($0, $0.rawValue.capitalized) }, selection: $look.style.edge) }
        row("Height") { amount("Height", $look.style.raised, in: 0...SubtitleStyle.highest) }
        if look.style != SubtitleStyle() {
            HStack {
                Spacer()
                Button("Reset") { look.style = SubtitleStyle() }.buttonStyle(.softCapsule)
            }
        }
    }

    @ViewBuilder
    private func row(_ title: String, @ViewBuilder control: () -> some View) -> some View {
        if compact {
            HStack(spacing: 14) {
                Text(title).font(.system(size: 13, weight: .medium)).fixedSize()
                Spacer(minLength: 0)
                control()
            }
            .frame(minHeight: 32)
        } else {
            SettingRow(title, control: control)
        }
    }

    private func amount(_ name: String, _ value: Binding<Double>, in range: ClosedRange<Double>) -> some View {
        HStack(spacing: 10) {
            Slider(value: value, in: range) { Text(name) }.labelsHidden().controlSize(.small).tint(.wrenEmber).frame(width: compact ? 130 : 180)
            Text("\(Int((value.wrappedValue / range.upperBound * 100).rounded()))%")
                .font(.system(size: 12.5).monospacedDigit()).foregroundStyle(Color.wrenMuted).frame(width: 38, alignment: .trailing)
        }
    }
}

/// The look on a made-up scene.
struct SubtitlePreview: View {
    private let look = SubtitleLook.shared

    var body: some View {
        LinearGradient(colors: [Color(red: 0.16, green: 0.22, blue: 0.36), Color(red: 0.72, green: 0.45, blue: 0.36), Color(red: 0.93, green: 0.78, blue: 0.6)],
                       startPoint: .top, endPoint: .bottom)
            .overlay(alignment: .bottom) {
                CueText("I’ll meet you by the harbor\nbefore the lights go out.", style: look.style, height: 560)
                    .padding(.bottom, 18 + look.style.raised * 200)
            }
            .frame(height: 190)
            .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
            .accessibilityHidden(true)
    }
}
