import AVFoundation
import SwiftUI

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
            .padding(.horizontal, 24)
    }
}

/// Hands over the words of the subtitle AVPlayer has on, instead of its
/// drawing them.
final class CueReader: NSObject, AVPlayerItemLegibleOutputPushDelegate {
    let output = AVPlayerItemLegibleOutput()
    private let show: (AttributedString?) -> Void

    // After a jump back into video it already has, AVPlayer says nothing until
    // the line next changes. Until then the lines it gave before are used.
    private var seen: [(from: Double, to: Double, text: AttributedString?)] = []
    private var last: (at: Double, text: AttributedString?)?
    private var clock = 0.0
    /// AVPlayer hasn't said what's on since the last jump.
    var waiting: Bool { last == nil }

    private let now: () -> Double

    init(now: @escaping () -> Double, show: @escaping (AttributedString?) -> Void) {
        self.now = now
        self.show = show
        super.init()
        output.suppressesPlayerRendering = true
        output.setDelegate(self, queue: .main)
    }

    func legibleOutput(_ output: AVPlayerItemLegibleOutput, didOutputAttributedStrings strings: [NSAttributedString],
                       nativeSampleBuffers: [Any], forItemTime itemTime: CMTime) {
        let lines = strings.map(Self.plain).filter { !$0.characters.isEmpty }
        let text = lines.isEmpty ? nil : lines.dropFirst().reduce(lines[0]) { $0 + AttributedString("\n") + $1 }
        let at = itemTime.seconds
        if let last, at > last.at { keep(last.at, at, last.text) }
        last = (at, text)
        clock = at
        show(text)
    }

    func outputSequenceWasFlushed(_ output: AVPlayerItemOutput) {
        if let last, clock > last.at { keep(last.at, clock, last.text) }
        last = nil
        show(remembered(at: now()))
    }

    /// The film has played on to `t`. A jump isn't playing on.
    func played(to t: Double) {
        if last != nil, t > clock, t - clock < 1.5 { clock = t }
    }

    /// What was on at `t` the last time it played.
    func remembered(at t: Double) -> AttributedString? {
        seen.last { $0.from <= t && t < $0.to }?.text
    }

    /// Another track is on.
    func forget() {
        seen = []
        last = nil
    }

    private func keep(_ from: Double, _ to: Double, _ text: AttributedString?) {
        if let l = seen.last, l.text == text, abs(l.to - from) < 0.01 { seen[seen.count - 1].to = to } else { seen.append((from, to, text)) }
    }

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

#if !os(tvOS) // Apple TV has its own, for the remote.
/// The choices, one to a line: in Settings, and over the film in the player.
struct SubtitleStyleRows: View {
    @Bindable private var look = SubtitleLook.shared

    var body: some View {
        row("Size") { Segments(SubtitleStyle.sizes.map { ($0.value, $0.short) }, names: SubtitleStyle.sizes.map(\.name), selection: $look.style.size) }
        row("Bold") { Toggle("Bold", isOn: $look.style.bold).labelsHidden().toggleStyle(.switch).tint(.wrenEmber) }
        row("Color") {
            HStack(spacing: 2) {
                ForEach(SubtitleStyle.Tint.allCases, id: \.self) { t in
                    let on = look.style.hex == nil && look.style.tint == t
                    Button { look.style.pick(t) } label: {
                        Circle().fill(t.color).frame(width: 22, height: 22)
                            .padding(3)
                            .overlay(Circle().strokeBorder(on ? Color.wrenEmber : .clear, lineWidth: 2))
                            .frame(width: 36, height: 40)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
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

    private func row(_ title: String, @ViewBuilder control: () -> some View) -> some View {
        HStack(spacing: 12) {
            Text(title).font(.subheadline.weight(.medium)).lineLimit(1).fixedSize()
            Spacer(minLength: 0)
            control()
        }
        .frame(minHeight: 44)
    }

    private func amount(_ name: String, _ value: Binding<Double>, in range: ClosedRange<Double>) -> some View {
        HStack(spacing: 8) {
            Slider(value: value, in: range) { Text(name) }.labelsHidden().tint(.wrenEmber).frame(minWidth: 80, maxWidth: 200)
            Text("\(Int((value.wrappedValue / range.upperBound * 100).rounded()))%")
                .font(.footnote.monospacedDigit()).foregroundStyle(Color.wrenMuted).frame(width: 40, alignment: .trailing)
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
            TextField("#FF8800", text: $typed)
                .font(.subheadline.monospaced()).multilineTextAlignment(.trailing)
                .textInputAutocapitalization(.characters).autocorrectionDisabled().submitLabel(.done)
                .focused($typing).frame(width: 92)
                .accessibilityLabel("HEX color")
                // A whole code shows at once; a short or empty one once it's done.
                .onChange(of: typed) { _, t in
                    if typing, t.filter(\.isHexDigit).count == 6, let h = SubtitleStyle.hex(t) { look.style.hex = h }
                }
                .onSubmit { typing = false }
                .onChange(of: typing) { _, on in if !on { done() } }
            ColorPicker("Pick a color", selection: Binding(get: { look.style.color }, set: { look.style.hex = $0.hexCode }), supportsOpacity: false).labelsHidden()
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
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0
        guard UIColor(self).getRed(&r, green: &g, blue: &b, alpha: nil) else { return nil }
        let n = { (v: CGFloat) in Int((min(max(v, 0), 1) * 255).rounded()) }
        return String(format: "#%02X%02X%02X", n(r), n(g), n(b))
    }
}

#endif

/// The look on a made-up scene.
struct SubtitlePreview: View {
    private let look = SubtitleLook.shared

    var body: some View {
        LinearGradient(colors: [Color(red: 0.16, green: 0.22, blue: 0.36), Color(red: 0.72, green: 0.45, blue: 0.36), Color(red: 0.93, green: 0.78, blue: 0.6)],
                       startPoint: .top, endPoint: .bottom)
            .overlay(alignment: .bottom) {
                CueText("I’ll meet you by the harbor\nbefore the lights go out.", style: look.style, height: 400)
                    .padding(.bottom, look.style.bottom(18, height: 180))
            }
            .frame(height: 170)
            .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
            .accessibilityHidden(true)
    }
}
