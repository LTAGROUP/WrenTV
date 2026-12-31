import AVFoundation
import SwiftUI

// Every kind of subtitle follows the look: the file's own and found online, in
// either player. Pictures of text (Blu-ray, DVD), and in mpv subtitles with a
// design of their own (ASS), only change size and height.

extension SubtitleStyle {
    /// The same look in mpv's words.
    /// `clear` is the room the controls need under a line, as a part of the
    /// window's height.
    func mpv(clear: Double = 0) -> [(String, String)] {
        let (r, g, b) = rgb
        let hex = { (x: Double) in String(format: "%02X", Int((min(max(x, 0), 1) * 255).rounded())) }
        let boxed = background > 0.005, onEdge = place == .screen
        let margin = onEdge ? 6.0 : 34, up = max(0, clear - margin / 720)
        return [
            ("sub-bold", bold ? "yes" : "no"),
            ("sub-scale", String(size)),
            ("sub-color", "#FF" + hex(r) + hex(g) + hex(b)),
            ("sub-outline-size", edge == .outline ? "2.2" : "0"),
            ("sub-border-style", boxed ? "background-box" : "outline-and-shadow"),
            // The box's colour, or the shadow's where there's no box.
            ("sub-back-color", "#" + (boxed ? hex(background) : edge == .shadow ? "D0" : "00") + "000000"),
            // The box's margin, or the shadow's distance.
            ("sub-shadow-offset", boxed ? "5" : edge == .shadow ? "2" : "0"),
            // In 720ths of the window's height; 34 is mpv's own.
            ("sub-margin-y", String(Int(margin))),
            // Styled ones go into the black under a wide picture too.
            ("sub-ass-force-margins", onEdge ? "yes" : "no"),
            ("sub-pos", String(max(0, Int((100 - (raised + up) * 100).rounded())))),
        ]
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
            .font(.system(size: size, weight: style.weight))
            .multilineTextAlignment(.center)
            .foregroundStyle(style.color)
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
        row("Bold") { Toggle("Bold", isOn: $look.style.bold).labelsHidden().toggleStyle(.switch).tint(.wrenEmber).controlSize(.small) }
        row("Color") {
            HStack(spacing: 8) {
                ForEach(SubtitleStyle.Tint.allCases, id: \.self) { t in
                    let on = look.style.hex == nil && look.style.tint == t
                    Button { look.style.pick(t) } label: {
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
        row("Custom color") { HexField() }
        row("Background") { amount("Background", $look.style.background, in: 0...1) }
        row("Edge") { Segments(SubtitleStyle.Edge.allCases.map { ($0, $0.rawValue.capitalized) }, selection: $look.style.edge) }
        row("Rests on") { Segments(SubtitleStyle.Place.allCases.map { ($0, $0.name) }, selection: $look.style.place) }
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

/// A color of the viewer's own: picked, or typed as a HEX code.
private struct HexField: View {
    private let look = SubtitleLook.shared
    @State private var typed = ""
    @FocusState private var typing: Bool

    var body: some View {
        HStack(spacing: 10) {
            ColorPicker("Pick a color", selection: Binding(get: { look.style.color }, set: { look.style.hex = $0.hexCode }), supportsOpacity: false).labelsHidden()
            TextField("HEX color", text: $typed, prompt: Text("#FF8800"))
                .textFieldStyle(.plain).font(.system(size: 13, design: .monospaced)).autocorrectionDisabled()
                .focused($typing)
                .padding(.horizontal, 10).frame(width: 96, height: 30)
                .background(Color.wrenCream.opacity(0.08), in: RoundedRectangle(cornerRadius: 8))
                // A whole code shows at once; a short or empty one once it's done.
                .onChange(of: typed) { _, t in
                    if typing, t.filter(\.isHexDigit).count == 6, let h = SubtitleStyle.hex(t) { look.style.hex = h }
                }
                .onSubmit { typing = false }
                .onChange(of: typing) { _, on in if !on { done() } }
        }
        .onAppear { typed = look.style.hex ?? "" }
        .onChange(of: look.style.hex) { _, h in if !typing { typed = h ?? "" } }
    }

    private func done() {
        let empty = typed.trimmingCharacters(in: .whitespaces).isEmpty
        if empty || SubtitleStyle.hex(typed) != nil { look.style.hex = SubtitleStyle.hex(typed) }
        typed = look.style.hex ?? ""
    }
}

private extension Color {
    var hexCode: String? {
        guard let c = NSColor(self).usingColorSpace(.sRGB) else { return nil }
        let n = { (v: CGFloat) in Int((min(max(v, 0), 1) * 255).rounded()) }
        return String(format: "#%02X%02X%02X", n(c.redComponent), n(c.greenComponent), n(c.blueComponent))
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
                    .padding(.bottom, look.style.bottom(18, height: 200))
            }
            .frame(height: 190)
            .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
            .accessibilityHidden(true)
    }
}
