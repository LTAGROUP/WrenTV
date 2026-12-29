import SwiftUI

// The app's own buttons, chips, rows and messages. Whatever has the remote is
// cream with dark words; what's chosen is ember.

extension Animation {
    static func wren(_ seconds: Double = 0.35) -> Animation { .timingCurve(0.2, 0.8, 0.2, 1, duration: seconds) }
}

extension Font {
    /// The system's font at a set size on the 1920×1080 screen.
    static func ui(_ size: CGFloat, _ weight: Font.Weight = .regular) -> Font { .system(size: size, weight: weight) }
}

/// Anything that can be pressed. Its label is told when it has the remote;
/// `hold` is called with where it is on screen, for a menu beside it.
struct Press<Label: View>: View {
    var grow: CGFloat = 1.06
    var name: String?
    /// Takes the remote as it appears.
    var first = false
    /// Takes the remote each time this goes up. Asking from in here works on something only just switched on; from outside it doesn't.
    var pull = 0
    var hold: ((CGRect) -> Void)?
    var onFocus: ((Bool) -> Void)?
    let action: () -> Void
    @ViewBuilder let label: (Bool) -> Label
    @Environment(\.isEnabled) private var enabled
    @Environment(Chrome.self) private var chrome: Chrome?
    @Environment(Menus.self) private var menus: Menus?
    @FocusState private var focused: Bool
    @State private var down = false
    @State private var landed = false
    @State private var place = Place()

    private final class Place { var frame = CGRect.zero }

    var body: some View {
        let on = focused && enabled
        label(on)
            .scaleEffect(down ? 0.97 : on ? grow : 1)
            .animation(.wren(0.2), value: on)
            .animation(.wren(0.12), value: down)
            .contentShape(Rectangle())
            .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { place.frame = $0 }
            .focusable(enabled)
            .focused($focused)
            .onLongPressGesture(minimumDuration: 0.5) {
                run { if let hold { hold(place.frame) } else { action() } }
            } onPressingChanged: { down = $0 }
            .onTapGesture { run(action) }
            .onChange(of: focused) { _, f in
                // The page has something under the remote, so the menu above can take it too.
                if f, chrome?.landing == true { chrome?.landing = false }
                LastPress.focus(ObjectIdentifier(place), f)
                onFocus?(f)
            }
            // Once: coming back to a page leaves the remote where it was. It can't
            // land on anything while who's watching still covers the app.
            .onChange(of: first && enabled, initial: true) { _, now in
                if now, !landed { landed = true; focused = true }
            }
            .onChange(of: pull) { _, n in if n > 0 { focused = true } }
            .onDisappear { LastPress.forget(ObjectIdentifier(place)) }
            .modifier(Named(name: name, action: action))
    }

    /// A menu this opens gives the remote back here.
    private func run(_ act: () -> Void) {
        if menus?.open == nil { LastPress.note(ObjectIdentifier(place)) { focused = true } }
        act()
        if let menus, menus.open != nil, menus.giveBack == nil { menus.giveBack = { focused = true } }
    }

    private struct Named: ViewModifier {
        let name: String?
        let action: () -> Void
        func body(content: Content) -> some View {
            let v = content.accessibilityElement(children: name == nil ? .combine : .ignore)
                .accessibilityAddTraits(.isButton).accessibilityAction(.default, action)
            if let name { v.accessibilityLabel(name) } else { v }
        }
    }
}

// MARK: Buttons

/// Cream on dark; Play and what a page is for are filled.
struct PillButton: View {
    let title: String
    var symbol: String?
    var primary = false
    var danger = false
    var busy = false
    var first = false
    var height: CGFloat = 88
    let action: () -> Void
    @Environment(\.isEnabled) private var enabled

    init(_ title: String, symbol: String? = nil, primary: Bool = false, danger: Bool = false, busy: Bool = false, first: Bool = false, height: CGFloat = 88, action: @escaping () -> Void) {
        self.title = title
        self.symbol = symbol
        self.primary = primary
        self.danger = danger
        self.busy = busy
        self.first = first
        self.height = height
        self.action = action
    }

    var body: some View {
        Press(name: title, first: first, action: action) { on in
            HStack(spacing: 18) {
                if busy { WrenSpinner(size: 32) } else if let symbol { Image(systemName: symbol).font(.ui(32, .semibold)) }
                Text(title).font(.ui(32, .semibold)).lineLimit(1)
            }
            .foregroundStyle(on ? Color.wrenInk : danger ? .wrenBad : primary ? .wrenInk : .wrenCream)
            .padding(.horizontal, 44).frame(height: height)
            .background(on ? Color.white : primary ? .wrenCream.opacity(0.86) : .wrenCream.opacity(0.12), in: Capsule())
            .opacity(enabled ? 1 : 0.4)
        }
    }
}

/// A round button beside Play. Its name shows underneath while it has the remote.
struct RoundButton: View {
    let symbol: String
    let name: String
    var on = false
    var size: CGFloat = 88
    var above = false
    let action: () -> Void
    @State private var focused = false
    @Environment(\.isEnabled) private var enabled

    var body: some View {
        Press(grow: 1.1, name: name, onFocus: { focused = $0 }, action: action) { f in
            Image(systemName: symbol).font(.ui(size * 0.4, .semibold))
                .foregroundStyle(f ? Color.wrenInk : on ? .wrenEmberText : .wrenCream)
                .frame(width: size, height: size)
                .background(f ? Color.white : on ? .wrenEmber.opacity(0.24) : .wrenCream.opacity(0.12), in: Circle())
                .opacity(enabled ? 1 : 0.35)
        }
        .overlay(alignment: above ? .top : .bottom) {
            Text(name).font(.ui(25, .medium)).foregroundStyle(Color.wrenCream).lineLimit(1).fixedSize()
                .offset(y: above ? -52 : 50).opacity(focused ? 1 : 0).animation(.wren(0.2), value: focused)
                .accessibilityHidden(true)
        }
    }
}

/// A choice on a page.
struct Chip: View {
    let title: String
    var symbol: String?
    var on = false
    var opens = false
    let action: () -> Void

    init(_ title: String, symbol: String? = nil, on: Bool = false, opens: Bool = false, action: @escaping () -> Void) {
        self.title = title
        self.symbol = symbol
        self.on = on
        self.opens = opens
        self.action = action
    }

    var body: some View { Press(grow: 1.05, name: title, action: action) { ChipFace(title: title, symbol: symbol, on: on, opens: opens, focused: $0) } }
}

struct ChipFace: View {
    let title: String
    var symbol: String?
    var on = false
    var opens = false
    let focused: Bool

    var body: some View {
        HStack(spacing: 14) {
            if let symbol { Image(systemName: symbol).font(.ui(25, .semibold)) }
            Text(title).font(.ui(28, .medium)).lineLimit(1)
            if opens { Image(systemName: "chevron.down").font(.ui(20, .bold)).opacity(0.7) }
        }
        .foregroundStyle(focused ? Color.wrenInk : on ? .wrenEmberText : .wrenCream)
        .padding(.horizontal, 34).frame(height: 70)
        .background(focused ? Color.wrenCream : on ? .wrenEmber.opacity(0.24) : .wrenCream.opacity(0.08), in: Capsule())
        .fixedSize()
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// A chip that opens a list to pick one thing from.
struct PickChip<T: Hashable>: View {
    @Environment(Menus.self) private var menus
    let options: [(T, String)]
    @Binding var selection: T
    var symbol: String?
    var on = false

    var body: some View {
        let now = options.first { $0.0 == selection }?.1 ?? options.first?.1 ?? ""
        MenuButton(name: now) { _ in
            ForEach(options, id: \.0) { v, name in MenuRow(name, selected: v == selection) { selection = v } }
        } label: { ChipFace(title: now, symbol: symbol, on: on, opens: true, focused: $0) }
    }
}

// MARK: Rows

/// A line in a list or on a settings page.
struct ListRow<Leading: View, Trailing: View>: View {
    let title: String
    var detail: String?
    var value: String?
    var checked: Bool?
    var danger = false
    var first = false
    @ViewBuilder var leading: () -> Leading
    @ViewBuilder var trailing: (Bool) -> Trailing
    let action: () -> Void
    @Environment(\.isEnabled) private var enabled

    var body: some View {
        Press(grow: 1, first: first, action: action) { on in
            HStack(spacing: 28) {
                if let checked { Image(systemName: "checkmark").font(.ui(28, .bold)).foregroundStyle(Color.wrenEmber).opacity(checked ? 1 : 0).frame(width: 36) }
                leading().foregroundStyle(on ? Color.wrenInk : .wrenCream)
                VStack(alignment: .leading, spacing: 4) {
                    Text(title).font(.ui(32, .medium)).foregroundStyle(on ? Color.wrenInk : danger ? .wrenBad : .wrenCream).lineLimit(2)
                    if let detail, !detail.isEmpty { Text(detail).font(.ui(26)).foregroundStyle(on ? Color.wrenInk.opacity(0.7) : .wrenMuted).lineLimit(2) }
                }
                .multilineTextAlignment(.leading)
                Spacer(minLength: 20)
                if let value { Text(value).font(.ui(29)).foregroundStyle(on ? Color.wrenInk.opacity(0.7) : .wrenMuted).lineLimit(1) }
                trailing(on)
            }
            .padding(.horizontal, 28).padding(.vertical, 18)
            .frame(minHeight: 100)
            .background(on ? Color.wrenCream : .clear, in: RoundedRectangle(cornerRadius: 24, style: .continuous))
            .opacity(enabled ? 1 : 0.45)
        }
    }
}

extension ListRow where Leading == EmptyView, Trailing == EmptyView {
    init(_ title: String, detail: String? = nil, value: String? = nil, checked: Bool? = nil, danger: Bool = false, first: Bool = false, action: @escaping () -> Void) {
        self.init(title: title, detail: detail, value: value, checked: checked, danger: danger, first: first, leading: { EmptyView() }, trailing: { _ in EmptyView() }, action: action)
    }
}

struct Chevron: View {
    let focused: Bool
    var body: some View { Image(systemName: "chevron.right").font(.ui(24, .semibold)).foregroundStyle(focused ? Color.wrenInk.opacity(0.7) : .wrenMuted) }
}

/// The app's switch.
struct EmberSwitch: View {
    let on: Bool

    var body: some View {
        Capsule().fill(on ? Color.wrenEmber : Color(white: 0.5).opacity(0.45)).frame(width: 84, height: 50)
            .overlay(alignment: on ? .trailing : .leading) { Circle().fill(.white).frame(width: 42, height: 42).padding(4) }
            .animation(.wren(0.2), value: on)
    }
}

struct ToggleRow: View {
    let title: String
    var detail: String?
    let on: Bool
    let change: (Bool) -> Void

    var body: some View {
        ListRow(title: title, detail: detail, leading: { EmptyView() }, trailing: { _ in EmberSwitch(on: on) }) { change(!on) }
            .accessibilityValue(on ? "On" : "Off")
    }
}

/// A row whose choices open in a menu beside its value.
struct PickRow<T: Hashable>: View {
    let title: String
    var detail: String?
    let options: [(T, String)]
    let selection: T
    let pick: (T) -> Void
    @Environment(Menus.self) private var menus
    @State private var at = CGRect.zero

    var body: some View {
        ListRow(title: title, detail: detail, leading: { EmptyView() }, trailing: { on in
            let ink = on ? Color.wrenInk : .wrenCream
            HStack(spacing: 10) {
                Text(options.first { $0.0 == selection }?.1 ?? "").font(.ui(29)).lineLimit(1)
                Image(systemName: "chevron.up.chevron.down").font(.ui(20, .semibold)).opacity(0.6)
            }
            .foregroundStyle(ink).padding(.leading, 24).padding(.trailing, 16).padding(.vertical, 10)
            .background(ink.opacity(0.09), in: RoundedRectangle(cornerRadius: 18, style: .continuous))
            .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { at = $0 }
        }) {
            menus.show(at) { ForEach(options, id: \.0) { v, name in MenuRow(name, selected: v == selection) { pick(v) } } }
        }
        .accessibilityValue(options.first { $0.0 == selection }?.1 ?? "")
    }
}

/// A titled card of settings rows.
struct FormSection<Content: View>: View {
    let title: String
    var footer: String?
    @ViewBuilder var content: () -> Content

    init(_ title: String, footer: String? = nil, @ViewBuilder content: @escaping () -> Content) {
        self.title = title
        self.footer = footer
        self.content = content
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            Text(title).font(.heading(size: 36)).padding(.leading, 8)
            VStack(spacing: 0) { content() }
                .padding(12)
                .background(Color.wrenRaised, in: RoundedRectangle(cornerRadius: 32, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 32, style: .continuous).strokeBorder(.white.opacity(0.05), lineWidth: 2))
            if let footer { Text(footer).font(.ui(25)).foregroundStyle(Color.wrenMuted).padding(.horizontal, 8) }
        }
        .padding(.bottom, 44)
        .focusSection()
    }
}

// MARK: Waiting and words

/// The app's spinner: an ember arc going round.
struct WrenSpinner: View {
    var size: CGFloat = 64
    @State private var turn = false

    var body: some View {
        Circle().trim(from: 0, to: 0.28).stroke(Color.wrenEmber, style: StrokeStyle(lineWidth: max(4, size * 0.09), lineCap: .round))
            .frame(width: size, height: size)
            .rotationEffect(.degrees(turn ? 360 : 0))
            .animation(.linear(duration: 0.9).repeatForever(autoreverses: false), value: turn)
            .onAppear { turn = true }
            .accessibilityLabel("Loading")
    }
}

struct Loading: View {
    var top: CGFloat = 120
    var body: some View { WrenSpinner().frame(maxWidth: .infinity).padding(.top, top) }
}

extension AppState {
    /// A few words at the bottom of the screen, gone again shortly.
    func say(_ text: String) {
        toast = text
        toastTask?.cancel()
        toastTask = Task {
            try? await Task.sleep(for: .seconds(4.5))
            if !Task.isCancelled { toast = nil }
        }
    }
}

struct ToastLayer: View {
    @Environment(AppState.self) private var state

    var body: some View {
        ZStack {
            if let t = state.toast {
                Text(t).font(.ui(31, .medium)).foregroundStyle(Color.wrenCream).multilineTextAlignment(.center)
                    .padding(.horizontal, 44).padding(.vertical, 22)
                    .background(Color.wrenRaisedHigh, in: Capsule())
                    .overlay(Capsule().strokeBorder(.white.opacity(0.1), lineWidth: 2))
                    .shadow(color: .black.opacity(0.45), radius: 24, y: 12)
                    .padding(.horizontal, 200).padding(.bottom, 80)
                    .id(t)
                    .transition(.opacity.combined(with: .offset(y: 20)))
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottom)
        .animation(.wren(0.3), value: state.toast)
        .allowsHitTesting(false)
        .ignoresSafeArea()
    }
}

/// Someone with no monster: their initial.
struct Avatar: View {
    let name: String
    let size: CGFloat

    var body: some View {
        Text(name.first.map { String($0).uppercased() } ?? "?").font(.heading(size: size * 0.44)).foregroundStyle(.white)
            .frame(width: size, height: size).background(Color.wrenEmber, in: Circle()).accessibilityHidden(true)
    }
}
