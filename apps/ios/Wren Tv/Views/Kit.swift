import SwiftUI

// The app's own controls: buttons, menus and motion, shared by the pages and
// the player so they look and move the same everywhere.

extension Animation {
    /// The app's movement: quick to start, soft to land.
    static func wren(_ seconds: Double = 0.35) -> Animation { .timingCurve(0.2, 0.8, 0.2, 1, duration: seconds) }
}

func languageName(_ code: String) -> String { Locale.current.localizedString(forLanguageCode: code) ?? code }

/// "eng" and "en-US" are both English.
func sameLanguage(_ a: String?, _ b: String?) -> Bool {
    guard let a, let b, !a.isEmpty, !b.isEmpty else { return false }
    let short = { (s: String) in Locale.Language(identifier: s).languageCode?.identifier(.alpha2) ?? s.lowercased() }
    return short(a) == short(b)
}

// MARK: Buttons

/// The main action: cream with dark text.
struct PrimaryCapsuleStyle: ButtonStyle {
    @Environment(\.isEnabled) private var enabled
    var height: CGFloat = 46
    /// As wide as it's allowed, for the one action on a phone's page.
    var wide = false

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(height > 40 ? .body.weight(.semibold) : .subheadline.weight(.semibold))
            .lineLimit(1)
            .foregroundStyle(Color.wrenInk)
            .padding(.horizontal, height > 40 ? 24 : 16)
            .frame(maxWidth: wide ? .infinity : nil, minHeight: height)
            .background(Color.wrenCream, in: Capsule())
            .contentShape(Capsule())
            .hoverEffect(.highlight)
            .opacity(enabled ? 1 : 0.4)
            .scaleEffect(configuration.isPressed ? 0.96 : 1)
            .animation(.wren(0.15), value: configuration.isPressed)
    }
}

/// Everything else beside it: a faint capsule.
struct GlassCapsuleStyle: ButtonStyle {
    @Environment(\.isEnabled) private var enabled
    var height: CGFloat = 46
    var wide = false

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(height > 40 ? .body.weight(.medium) : .subheadline.weight(.medium))
            .lineLimit(1)
            .foregroundStyle(configuration.role == .destructive ? Color.wrenBad : Color.wrenCream)
            .padding(.horizontal, height > 40 ? 20 : 15)
            .frame(maxWidth: wide ? .infinity : nil, minHeight: height)
            .background(Color.wrenCream.opacity(configuration.isPressed ? 0.2 : 0.13), in: Capsule())
            .background(Color.wrenBackground.opacity(0.34), in: Capsule())
            .overlay(Capsule().strokeBorder(Color.wrenCream.opacity(0.1)))
            .contentShape(Capsule())
            .hoverEffect(.highlight)
            .opacity(enabled ? 1 : 0.4)
            .scaleEffect(configuration.isPressed ? 0.96 : 1)
            .animation(.wren(0.15), value: configuration.isPressed)
    }
}

extension ButtonStyle where Self == PrimaryCapsuleStyle {
    static var primaryCapsule: PrimaryCapsuleStyle { PrimaryCapsuleStyle() }
}

extension ButtonStyle where Self == GlassCapsuleStyle {
    static var glassCapsule: GlassCapsuleStyle { GlassCapsuleStyle() }
    /// The same, sized for rows in a card.
    static var softCapsule: GlassCapsuleStyle { GlassCapsuleStyle(height: 36) }
}

/// The look of a round button, for buttons and links alike.
struct RoundStyle: ButtonStyle {
    @Environment(\.isEnabled) private var enabled
    var size: CGFloat = 44
    var on = false
    var filled = true

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: size * 0.4, weight: .medium))
            .foregroundStyle(on ? Color.wrenEmberText : Color.wrenCream)
            .frame(width: size, height: size)
            .background(on ? Color.wrenEmber.opacity(0.22) : Color.wrenCream.opacity(configuration.isPressed ? 0.2 : filled ? 0.13 : 0), in: Circle())
            .background(Color.wrenBackground.opacity(filled ? 0.34 : 0), in: Circle())
            .overlay(Circle().strokeBorder(Color.wrenCream.opacity(filled && !on ? 0.1 : 0)))
            .contentShape(Circle())
            .hoverEffect(.highlight)
            .opacity(enabled ? 1 : 0.35)
            .scaleEffect(configuration.isPressed ? 0.94 : 1)
            .animation(.wren(0.15), value: configuration.isPressed)
    }
}

/// A round icon button.
struct RoundButton: View {
    let symbol: String
    let name: String
    var size: CGFloat = 44
    var on = false
    var filled = true
    let action: () -> Void

    init(_ symbol: String, _ name: String, size: CGFloat = 44, on: Bool = false, filled: Bool = true, action: @escaping () -> Void) {
        self.symbol = symbol
        self.name = name
        self.size = size
        self.on = on
        self.filled = filled
        self.action = action
    }

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol).contentTransition(.symbolEffect(.replace))
        }
        .buttonStyle(RoundStyle(size: size, on: on, filled: filled))
        .accessibilityLabel(name)
        // A tick's own symbol would say it's selected when it isn't.
        .accessibilityRemoveTraits(on ? [] : .isSelected)
        .help(name)
    }
}

/// A press that only sinks a little.
struct PlainPress: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? 0.97 : 1)
            .opacity(configuration.isPressed ? 0.85 : 1)
            .animation(.wren(0.15), value: configuration.isPressed)
    }
}

// MARK: Menus

extension EnvironmentValues {
    /// Closes the menu a row is in.
    @Entry var closeMenu: () -> Void = {}
    /// Closes it and, once it's gone, does something: a question asked any sooner opens on top of the menu.
    @Entry var afterMenu: ((@escaping () -> Void) -> Void)?
}

let menuGround = Color(red: 0.125, green: 0.114, blue: 0.145)

/// A button that opens a menu of the app's own beside it.
struct MenuButton<Label: View, Panel: View, Style: ButtonStyle>: View {
    var width: CGFloat = 280
    let style: (Bool) -> Style
    @ViewBuilder let panel: () -> Panel
    @ViewBuilder let label: () -> Label
    @State private var open = false
    @State private var next: (() -> Void)?

    var body: some View {
        Button { open = true } label: { label() }
            .buttonStyle(style(open))
            .popover(isPresented: $open) {
                MenuPanel(width: width, limit: 640, content: panel)
                    .environment(\.closeMenu) { open = false }
                    .environment(\.afterMenu) { next = $0; open = false }
                    // Never a background of ours: the system's bubble has its own corners and an
                    // arrow, which stick out behind it and look like two boxes. The page is
                    // dimmed instead, which darkens the bubble enough to read.
                    .background(PageDim())
                    .onDisappear {
                        let then = next
                        next = nil
                        then?()
                    }
                    .presentationCompactAdaptation(.popover)
                    .preferredColorScheme(.dark)
            }
            .accessibilityHint("Opens a menu")
    }
}

/// Dims what's behind the popover this is in.
private struct PageDim: UIViewControllerRepresentable {
    func makeUIViewController(context: Context) -> Finder { Finder() }
    func updateUIViewController(_ controller: Finder, context: Context) {}

    final class Finder: UIViewController {
        private weak var behind: UIView?

        override func loadView() {
            view = UIView()
            view.isUserInteractionEnabled = false
        }

        override func viewWillAppear(_ animated: Bool) {
            super.viewWillAppear(animated)
            var top: UIViewController = self
            while let up = top.parent { top = up }
            behind = top.popoverPresentationController?.containerView
            UIView.animate(withDuration: 0.25) { self.behind?.backgroundColor = UIColor.black.withAlphaComponent(0.55) }
        }

        override func viewWillDisappear(_ animated: Bool) {
            super.viewWillDisappear(animated)
            UIView.animate(withDuration: 0.2) { self.behind?.backgroundColor = .clear }
        }
    }
}

/// A menu's lines: as tall as they are, until they have to scroll.
struct MenuPanel<Content: View>: View {
    let width: CGFloat
    let limit: CGFloat
    @ViewBuilder let content: () -> Content
    @State private var height: CGFloat = 0

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) { content() }
                    .padding(8)
                    .onGeometryChange(for: CGFloat.self, of: \.size.height) { height = $0 }
            }
            .scrollBounceBehavior(.basedOnSize)
            .frame(maxWidth: width)
            .frame(height: height == 0 ? nil : min(height, limit))
            .task {
                // Open where the choice made last is, once it's laid out.
                try? await Task.sleep(for: .milliseconds(30))
                if height > limit { proxy.scrollTo(menuCurrent, anchor: .center) }
            }
        }
        .foregroundStyle(Color.wrenCream)
    }
}

private let menuCurrent = "menu.current"

/// One line of a menu.
struct MenuRow: View {
    @Environment(\.closeMenu) private var close
    @Environment(\.afterMenu) private var after
    let title: String
    var detail: String?
    var symbol: String?
    /// nil where nothing in the menu is ticked.
    var selected: Bool?
    var trailing: String?
    var isNew = false
    var spinning = false
    var keepsOpen = false
    /// Takes something away.
    var destructive = false
    let action: () -> Void

    init(_ title: String, detail: String? = nil, symbol: String? = nil, selected: Bool? = nil, trailing: String? = nil,
         isNew: Bool = false, spinning: Bool = false, keepsOpen: Bool = false, destructive: Bool = false, action: @escaping () -> Void) {
        self.title = title
        self.detail = detail
        self.symbol = symbol
        self.selected = selected
        self.trailing = trailing
        self.isNew = isNew
        self.spinning = spinning
        self.keepsOpen = keepsOpen
        self.destructive = destructive
        self.action = action
    }

    var body: some View {
        Button {
            if destructive, let after { return after(action) }
            if !keepsOpen { close() }
            action()
        } label: {
            HStack(spacing: 11) {
                Group {
                    if spinning {
                        ProgressView().controlSize(.small)
                    } else if let symbol {
                        Image(systemName: symbol).font(.system(size: 16, weight: .medium)).foregroundStyle(destructive ? Color.wrenBad : Color.wrenMuted)
                    } else if selected == true {
                        Image(systemName: "checkmark").font(.system(size: 14, weight: .bold)).foregroundStyle(Color.wrenEmberText)
                    } else {
                        Color.clear
                    }
                }
                .frame(width: 22, height: 20)
                VStack(alignment: .leading, spacing: 1) {
                    Text(title).font(.callout.weight(selected == true ? .semibold : .medium)).lineLimit(2)
                        .foregroundStyle(destructive ? Color.wrenBad : Color.wrenCream)
                    if let detail, !detail.isEmpty {
                        Text(detail).font(.footnote).foregroundStyle(Color.wrenMuted).lineLimit(2)
                    }
                }
                .multilineTextAlignment(.leading)
                Spacer(minLength: 8)
                if isNew {
                    Text("New").font(.caption2.bold()).foregroundStyle(.white).fixedSize()
                        .padding(.horizontal, 7).padding(.vertical, 2).background(Color.wrenEmber, in: Capsule())
                }
                if let trailing { Text(trailing).font(.footnote.monospacedDigit()).foregroundStyle(Color.wrenMuted).fixedSize() }
            }
            .padding(.horizontal, 10).padding(.vertical, 7)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(MenuRowStyle())
        .id(selected == true ? menuCurrent : "menu.\(title).\(detail ?? "").\(trailing ?? "")")
        .accessibilityAddTraits(selected == true ? .isSelected : [])
    }
}

private struct MenuRowStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .background(Color.white.opacity(configuration.isPressed ? 0.1 : 0), in: RoundedRectangle(cornerRadius: 10))
            .hoverEffect(.highlight)
    }
}

struct MenuDivider: View {
    var body: some View { Rectangle().fill(.white.opacity(0.09)).frame(height: 1).padding(.horizontal, 10).padding(.vertical, 5) }
}

struct MenuHeading: View {
    let text: String
    /// Said at the other end of the line.
    var note: String?
    init(_ text: String, note: String? = nil) {
        self.text = text
        self.note = note
    }

    var body: some View {
        HStack(spacing: 14) {
            Text(text).font(.footnote.weight(.semibold)).lineLimit(1)
            if let note {
                Spacer(minLength: 0)
                Text(note).font(.footnote).opacity(0.85).lineLimit(1)
            }
        }
        .foregroundStyle(Color.wrenMuted)
        .padding(.horizontal, 10).padding(.top, 8).padding(.bottom, 4)
        .accessibilityAddTraits(.isHeader)
    }
}

/// A few choices side by side, one of them on.
struct Segments<Value: Hashable>: View {
    let options: [(Value, String)]
    /// What each is called in full, where it's shortened.
    var names: [String]?
    @Binding var selection: Value

    init(_ options: [(Value, String)], names: [String]? = nil, selection: Binding<Value>) {
        self.options = options
        self.names = names
        self._selection = selection
    }

    var body: some View {
        HStack(spacing: 0) {
            ForEach(Array(options.enumerated()), id: \.element.0) { i, o in
                let on = selection == o.0
                Button { withAnimation(.wren()) { selection = o.0 } } label: {
                    Text(o.1).font(.subheadline.weight(on ? .semibold : .regular)).foregroundStyle(on ? Color.wrenCream : Color.wrenMuted)
                        .lineLimit(1).fixedSize()
                        .padding(.horizontal, 11).frame(minHeight: 34)
                        .background(Color.wrenCream.opacity(on ? 0.17 : 0), in: RoundedRectangle(cornerRadius: 8))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(names?[i] ?? o.1)
                .accessibilityAddTraits(on ? .isSelected : [])
            }
        }
        .padding(3)
        .background(Color.wrenCream.opacity(0.08), in: RoundedRectangle(cornerRadius: 11))
    }
}

// MARK: Marks

/// A turning ring: the app's one spinner.
struct WrenSpinner: View {
    @Environment(\.accessibilityReduceMotion) private var still
    var size: CGFloat = 46
    @State private var turning = false

    var body: some View {
        Circle().trim(from: 0, to: 0.28)
            .stroke(Color.wrenCream, style: StrokeStyle(lineWidth: size / 13, lineCap: .round))
            .rotationEffect(.degrees(turning ? 360 : 0))
            .background(Circle().stroke(Color.wrenCream.opacity(0.18), lineWidth: size / 13))
            .frame(width: size, height: size)
            .shadow(color: .black.opacity(0.4), radius: 8)
            .onAppear { withAnimation(.linear(duration: still ? 2 : 0.9).repeatForever(autoreverses: false)) { turning = true } }
            .allowsHitTesting(false)
            .accessibilityLabel("Loading")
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
    guard let local = cal.date(from: parts), local >= cal.startOfDay(for: .now) else { return nil }
    if cal.isDateInToday(local) { return "Today" }
    if cal.isDateInTomorrow(local) { return "Tomorrow" }
    let sameYear = cal.component(.year, from: local) == cal.component(.year, from: .now)
    return local.formatted(sameYear ? .dateTime.month(.abbreviated).day() : .dateTime.month(.abbreviated).day().year())
}

/// Where you type to look for something on a page.
struct FindField: View {
    let title: String
    @Binding var text: String

    init(_ title: String, text: Binding<String>) {
        self.title = title
        _text = text
    }

    var body: some View {
        HStack(spacing: 9) {
            Image(systemName: "magnifyingglass").foregroundStyle(Color.wrenMuted)
            TextField(title, text: $text, prompt: Text(title).foregroundStyle(Color.wrenMuted))
                .autocorrectionDisabled().textInputAutocapitalization(.never).submitLabel(.search)
            if !text.isEmpty {
                Button { text = "" } label: {
                    Image(systemName: "xmark.circle.fill").foregroundStyle(Color.wrenMuted).frame(width: 32, height: 44).contentShape(Rectangle())
                }
                .buttonStyle(.plain).accessibilityLabel("Clear").padding(.trailing, -8)
            }
        }
        .padding(.horizontal, 15).frame(minHeight: 44)
        .background(Color.wrenRaised, in: Capsule())
        .overlay(Capsule().strokeBorder(.white.opacity(0.11)))
    }
}

extension View {
    /// A form on the app's own ground. Its rows take the app's card color themselves.
    func wrenForm() -> some View {
        scrollContentBackground(.hidden)
            .background(Color.wrenBackground.ignoresSafeArea())
            .tint(.wrenEmber)
            .preferredColorScheme(.dark)
    }
}
