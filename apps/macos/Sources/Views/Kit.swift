import AppKit
import SwiftUI

// The Mac app's own controls: buttons, menus and motion, shared by the pages
// and the player so they look and move the same everywhere.

extension Animation {
    /// The app's movement: quick to start, soft to land.
    static func wren(_ seconds: Double = 0.35) -> Animation { .timingCurve(0.2, 0.8, 0.2, 1, duration: seconds) }
}

/// Room on either side of every page.
let pageGutter: CGFloat = 40

// MARK: Buttons

/// Gives a button style's look the pointer and press states.
private struct HoverBody<Content: View>: View {
    @Environment(\.isEnabled) private var enabled
    @State private var hover = false
    let pressed: Bool
    @ViewBuilder let content: (Bool) -> Content

    var body: some View {
        content(hover && enabled)
            .scaleEffect(pressed ? 0.96 : 1)
            .opacity(enabled ? 1 : 0.4)
            .onHover { hover = $0 }
            .handPointer()
            .animation(.wren(0.18), value: hover)
            .animation(.wren(0.15), value: pressed)
    }
}

/// The main action: cream with dark text.
struct PrimaryCapsuleStyle: ButtonStyle {
    var height: CGFloat = 44

    func makeBody(configuration: Configuration) -> some View {
        HoverBody(pressed: configuration.isPressed) { hover in
            configuration.label
                .font(.system(size: height > 40 ? 15 : 13, weight: .semibold))
                .foregroundStyle(Color.wrenInk)
                .padding(.horizontal, height > 40 ? 24 : 16)
                .frame(height: height)
                .background(hover ? Color.white : Color.wrenCream, in: Capsule())
                .contentShape(Capsule())
        }
    }
}

/// Everything else beside it: a faint capsule.
struct GlassCapsuleStyle: ButtonStyle {
    var height: CGFloat = 44

    func makeBody(configuration: Configuration) -> some View {
        HoverBody(pressed: configuration.isPressed) { hover in
            configuration.label
                .font(.system(size: height > 40 ? 15 : 13, weight: .medium))
                .foregroundStyle(configuration.role == .destructive ? Color.wrenBad : Color.wrenCream)
                .padding(.horizontal, height > 40 ? 20 : 15)
                .frame(height: height)
                .background(Color.wrenCream.opacity(hover ? 0.2 : 0.11), in: Capsule())
                .overlay(Capsule().strokeBorder(Color.wrenCream.opacity(0.1)))
                .contentShape(Capsule())
        }
    }
}

/// A choice in a page's row of controls that isn't on or off.
struct ChipStyle: ButtonStyle {
    var on = false

    func makeBody(configuration: Configuration) -> some View {
        HoverBody(pressed: configuration.isPressed) { hover in
            configuration.label
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(on ? Color.wrenInk : Color.wrenCream)
                .padding(.horizontal, 14)
                .frame(height: 32)
                .background(on ? Color.wrenCream : Color.wrenCream.opacity(hover ? 0.16 : 0.08), in: Capsule())
                .contentShape(Capsule())
        }
    }
}

/// Words that do something, beside the page's real buttons.
struct QuietLinkStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        HoverBody(pressed: configuration.isPressed) { hover in
            configuration.label
                .font(.system(size: 13.5, weight: .medium))
                .foregroundStyle(hover ? Color.wrenCream : Color.wrenMuted)
                .padding(.vertical, 4)
                .contentShape(Rectangle())
        }
    }
}

extension ButtonStyle where Self == QuietLinkStyle {
    static var quietLink: QuietLinkStyle { QuietLinkStyle() }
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
    var size: CGFloat = 44
    var on = false
    var filled = true

    func makeBody(configuration: Configuration) -> some View {
        HoverBody(pressed: configuration.isPressed) { hover in
            configuration.label
                .font(.system(size: size * 0.38, weight: .medium))
                .foregroundStyle(on ? Color.wrenEmberText : Color.wrenCream)
                .frame(width: size, height: size)
                .background(on ? Color.wrenEmber.opacity(0.22) : Color.wrenCream.opacity(hover ? 0.2 : filled ? 0.11 : 0), in: Circle())
                .overlay(Circle().strokeBorder(Color.wrenCream.opacity(filled && !on ? 0.1 : 0)))
                .contentShape(Circle())
        }
    }
}

/// A round icon button whose name shows above it under the pointer.
struct RoundButton: View {
    let symbol: String
    let help: String
    var size: CGFloat = 44
    var on = false
    var filled = true
    let action: () -> Void

    init(_ symbol: String, _ help: String, size: CGFloat = 44, on: Bool = false, filled: Bool = true, action: @escaping () -> Void) {
        self.symbol = symbol
        self.help = help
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
        .tip(help)
    }
}

extension View {
    /// A button's name, over it once the pointer rests there.
    func tip(_ text: String) -> some View { modifier(Tip(text: text)) }
}

private struct Tip: ViewModifier {
    let text: String
    @State private var shown = false
    @State private var wait: Task<Void, Never>?
    /// When a tip was last up: moving on to the next button shows its own at once.
    private static var last = Date.distantPast

    func body(content: Content) -> some View {
        content
            .accessibilityLabel(text)
            .onHover { inside in
                wait?.cancel()
                if inside {
                    wait = Task {
                        // Just long enough not to flash on the way past.
                        if Date().timeIntervalSince(Self.last) > 0.3 { try? await Task.sleep(for: .milliseconds(70)) }
                        if !Task.isCancelled { withAnimation(.wren(0.1)) { shown = true } }
                    }
                } else {
                    if shown { Self.last = Date() }
                    shown = false
                }
            }
            .simultaneousGesture(TapGesture().onEnded { wait?.cancel(); shown = false })
            .overlay(alignment: .top) {
                if shown {
                    Text(text)
                        .font(.system(size: 12, weight: .medium))
                        .foregroundStyle(Color.wrenCream)
                        .fixedSize()
                        .padding(.horizontal, 9).padding(.vertical, 5)
                        .background(Color.wrenRaisedHigh, in: RoundedRectangle(cornerRadius: 7))
                        .shadow(color: .black.opacity(0.4), radius: 8, y: 3)
                        .offset(y: -34)
                        .allowsHitTesting(false)
                        .accessibilityHidden(true)
                        .transition(.opacity)
                }
            }
            .zIndex(shown ? 5 : 0)
    }
}

/// An ember switch.
struct EmberToggleStyle: ToggleStyle {
    func makeBody(configuration: Configuration) -> some View {
        Button { withAnimation(.wren(0.2)) { configuration.isOn.toggle() } } label: {
            Capsule()
                .fill(configuration.isOn ? Color.wrenEmber : Color.wrenCream.opacity(0.18))
                .frame(width: 44, height: 26)
                .overlay(alignment: configuration.isOn ? .trailing : .leading) {
                    Circle().fill(Color.wrenCream).padding(3).shadow(color: .black.opacity(0.3), radius: 2, y: 1)
                }
                .contentShape(Capsule())
        }
        .buttonStyle(.plain).handPointer()
        .accessibilityRepresentation { Toggle(isOn: configuration.$isOn) { configuration.label } }
    }
}

// MARK: Menus

/// Holds the menu that's open over a page or the player.
@MainActor
@Observable
final class MenuHost {
    struct Open {
        var id: String
        var anchor: CGRect
        /// Over its button rather than under it, as the player's are.
        var above: Bool
        var minWidth: CGFloat
        var radius: CGFloat
        /// Where a right click was, for the menu it opens there.
        var point: CGPoint?
        var content: AnyView
    }

    fileprivate(set) var open: Open?
    /// Opens a page, for menu lines that lead to one: a menu is drawn over
    /// the pages, where links have nothing to follow.
    @ObservationIgnored var go: (any Hashable) -> Void = { _ in }
    /// Everything on show with a menu of its own. One listener for the window
    /// looks through them on a right click, so cards needn't each have a view
    /// for it, nor wait to be told the pointer is over them.
    @ObservationIgnored fileprivate var targets: [UUID: (page: Int, frame: () -> CGRect, menu: () -> AnyView)] = [:]
    /// How many pages are open over the first. The ones underneath stay
    /// alive, and what's on them can be right where the pointer is.
    @ObservationIgnored var depth = 0
    /// Something else covers the pages.
    @ObservationIgnored var covered = false
    @ObservationIgnored fileprivate var panel = CGRect.zero

    /// Opens the menu of whatever is at a point: the smallest, where one
    /// thing is on another.
    fileprivate func openTarget(at point: CGPoint) {
        let hit = covered ? nil : targets.values.filter { $0.page == depth }.map { (frame: $0.frame(), menu: $0.menu) }.filter { $0.frame.contains(point) }
            .min { $0.frame.width * $0.frame.height < $1.frame.width * $1.frame.height }
        guard let hit else { return close() }
        openMenu(hit.menu(), at: point)
    }

    fileprivate func openMenu(_ menu: AnyView, at point: CGPoint) {
        show(.init(id: "context.\(UUID())", anchor: CGRect(origin: point, size: .zero), above: false, minWidth: 236, radius: 12,
                   point: point, content: menu))
    }

    func close() { withAnimation(.wren(0.15)) { open = nil } }
    fileprivate func show(_ o: Open) { withAnimation(.wren(0.2)) { open = o } }
}

extension EnvironmentValues {
    @Entry var menus: MenuHost?
    /// How many pages are under this one.
    @Entry var pageDepth = 0
}

private let menuSpace = "wren.menus"

extension View {
    /// Draws the menus opened by buttons inside this view over all of it.
    func menuHost(_ host: MenuHost) -> some View { modifier(MenuLayer(host: host)) }

    /// The app's own menu on a right click, in place of the system's.
    func rightClickMenu<M: View>(@ViewBuilder _ menu: @escaping () -> M) -> some View { modifier(RightClickMenu(menu: menu)) }
}

private struct RightClickMenu<M: View>: ViewModifier {
    @Environment(\.menus) private var menus
    @Environment(\.pageDepth) private var page
    @ViewBuilder let menu: () -> M
    @State private var id = UUID()
    @State private var latest = Latest()

    /// The menu as it was last drawn: what's registered below is only set up
    /// when a card appears, and the card's title can change after that.
    private final class Latest { var panel: () -> AnyView = { AnyView(EmptyView()) } }

    func body(content: Content) -> some View {
        let _ = latest.panel = panel
        if M.self == EmptyView.self {
            content
        } else {
            content
                .background {
                    GeometryReader { g in
                        Color.clear
                            .onAppear { menus?.targets[id] = (page, { g.frame(in: .named(menuSpace)) }, { [latest] in latest.panel() }) }
                            .onDisappear { menus?.targets[id] = nil }
                    }
                }
                .accessibilityAction(named: "Show menu") { menus?.openMenu(panel(), at: CGPoint(x: 400, y: 200)) }
        }
    }

    private func panel() -> AnyView { AnyView(VStack(alignment: .leading, spacing: 0) { menu() }) }
}

/// Listens for right clicks in the window it's in.
private struct RightClicks: NSViewRepresentable {
    let host: MenuHost

    func makeNSView(context: Context) -> Listener { Listener() }
    func updateNSView(_ view: Listener, context: Context) { view.host = host }
    static func dismantleNSView(_ view: Listener, coordinator: ()) { view.stop() }

    final class Listener: NSView {
        weak var host: MenuHost?
        private var monitor: Any?
        /// A Control-click was taken, so its release is too.
        private var swallowed = false
        override var isFlipped: Bool { true }
        override func hitTest(_ point: NSPoint) -> NSView? { nil }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            stop()
            guard window != nil else { return }
            monitor = NSEvent.addLocalMonitorForEvents(matching: [.rightMouseDown, .rightMouseUp, .leftMouseDown, .leftMouseUp, .scrollWheel, .keyDown]) { [weak self] e in
                guard let self, let host, e.window === window else { return e }
                if e.type == .keyDown {
                    // Keys typed in a field skip the page's own, so Escape would miss the menu.
                    guard e.keyCode == Key.escape, host.open != nil, window?.firstResponder is NSText else { return e }
                    host.close()
                    return nil
                }
                let at = convert(e.locationInWindow, from: nil)
                if e.type == .scrollWheel {
                    // The page would slide away from under a menu on it.
                    if host.open?.point != nil, !host.panel.contains(at) { host.close() }
                    return e
                }
                if e.type == .leftMouseUp {
                    defer { swallowed = false }
                    return swallowed ? nil : e
                }
                guard e.type != .leftMouseDown || e.modifierFlags.contains(.control) else { return e }
                // Text keeps the system's menu, with its Paste.
                if window?.contentView?.superview?.hitTest(e.locationInWindow) is NSText { return e }
                // Never passed on: a card would take it for a click and play.
                if e.type == .rightMouseUp { return nil }
                swallowed = e.type == .leftMouseDown
                if host.open != nil, host.panel.contains(at) { return nil }
                // Cards slide under the menu bar; it has nothing of its own.
                if at.y > TopMenu.height { host.openTarget(at: at) } else { host.close() }
                return nil
            }
        }

        func stop() {
            if let monitor { NSEvent.removeMonitor(monitor) }
            monitor = nil
        }
    }
}

private struct MenuLayer: ViewModifier {
    let host: MenuHost

    func body(content: Content) -> some View {
        content
            .environment(\.menus, host)
            .background(RightClicks(host: host))
            .overlay {
                GeometryReader { g in
                    if let m = host.open {
                        Color.black.opacity(0.001)
                            .contentShape(Rectangle())
                            .pointerStyle(.default)
                            .onTapGesture { host.close() }
                        MenuPanel(menu: m, bounds: g.size)
                            .id(m.id)
                            .environment(\.menus, host)
                            .transition(.opacity.combined(with: .scale(scale: 0.97, anchor: m.point.map { UnitPoint(x: $0.x / max(g.size.width, 1), y: $0.y / max(g.size.height, 1)) } ?? (m.above ? .bottom : .top))))
                    }
                }
            }
            .coordinateSpace(.named(menuSpace))
    }
}

private struct MenuPanel: View {
    @Environment(\.menus) private var host
    let menu: MenuHost.Open
    let bounds: CGSize
    @State private var size = CGSize.zero

    var body: some View {
        let limit = menu.above ? min(460, bounds.height * 0.62) : min(560, bounds.height * 0.8)
        let h = min(size.height, limit)
        let shape = RoundedRectangle(cornerRadius: menu.radius, style: .continuous)
        ScrollViewReader { proxy in
            ScrollView(showsIndicators: false) {
                menu.content
                    .padding(6)
                    .frame(minWidth: menu.minWidth, alignment: .leading)
                    .fixedSize()
                    .onGeometryChange(for: CGSize.self, of: \.size) { size = $0 }
            }
            .frame(width: max(size.width, menu.minWidth), height: max(h, 1))
            .task {
                // Open where the choice made last is, once it's laid out.
                try? await Task.sleep(for: .milliseconds(20))
                if size.height > limit { proxy.scrollTo(menuCurrent, anchor: .center) }
            }
        }
        .background(Color(red: 0.125, green: 0.114, blue: 0.145).opacity(0.97), in: shape)
        .clipShape(shape)
        .overlay(shape.strokeBorder(.white.opacity(0.1)))
        .shadow(color: .black.opacity(0.5), radius: 24, y: 12)
        .opacity(size == .zero ? 0 : 1)
        .offset(origin(h))
        .foregroundStyle(Color.wrenCream)
        .onChange(of: size, initial: true) {
            let o = origin(h)
            host?.panel = CGRect(x: o.width, y: o.height, width: max(size.width, menu.minWidth), height: h)
        }
        .onDisappear { if host?.open == nil { host?.panel = .zero } }
    }

    private func origin(_ h: CGFloat) -> CGSize {
        let a = menu.anchor, w = max(size.width, menu.minWidth)
        if let p = menu.point {
            return CGSize(width: max(12, min(p.x, bounds.width - w - 12)), height: max(12, min(p.y, bounds.height - h - 12)))
        }
        let x = menu.above ? a.midX - w / 2 : a.minX
        var y = menu.above ? a.minY - 10 - h : a.maxY + 8
        if !menu.above, y + h > bounds.height - 12 { y = a.minY - 8 - h }
        return CGSize(width: max(12, min(x, bounds.width - w - 12)), height: max(12, y))
    }
}

private let menuCurrent = "menu.current"

/// A button that opens a menu of the app's own.
struct MenuButton<Label: View, Panel: View, Style: ButtonStyle>: View {
    @Environment(\.menus) private var menus
    let id: String
    var above = false
    var minWidth: CGFloat = 200
    let style: (Bool) -> Style
    @ViewBuilder let panel: () -> Panel
    @ViewBuilder let label: () -> Label
    @State private var frame = CGRect.zero

    var body: some View {
        let open = menus?.open?.id == id
        Button {
            guard let menus else { return }
            if open { return menus.close() }
            menus.show(.init(id: id, anchor: frame, above: above, minWidth: minWidth, radius: above ? 16 : 12, content: AnyView(panel())))
        } label: {
            label()
        }
        .buttonStyle(style(open))
        .onGeometryChange(for: CGRect.self, of: { $0.frame(in: .named(menuSpace)) }) { frame = $0 }
        .accessibilityAddTraits(.isButton)
        .accessibilityHint("Opens a menu")
    }
}

/// One line of a menu.
struct MenuRow: View {
    @Environment(\.menus) private var menus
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
    @State private var hover = false

    init(_ title: String, detail: String? = nil, symbol: String? = nil, selected: Bool? = nil, trailing: String? = nil,
         isNew: Bool = false, spinning: Bool = false, keepsOpen: Bool = false, destructive: Bool = false, action: @escaping () -> Void) {
        self.destructive = destructive
        self.title = title
        self.detail = detail
        self.symbol = symbol
        self.selected = selected
        self.trailing = trailing
        self.isNew = isNew
        self.spinning = spinning
        self.keepsOpen = keepsOpen
        self.action = action
    }

    var body: some View {
        Button {
            if !keepsOpen { menus?.close() }
            action()
        } label: {
            HStack(spacing: 9) {
                Group {
                    if spinning {
                        ProgressView().controlSize(.mini)
                    } else if let symbol {
                        Image(systemName: symbol).font(.system(size: 13, weight: .medium)).foregroundStyle(destructive ? Color.menuRed : Color.wrenMuted)
                    } else if selected == true {
                        Image(systemName: "checkmark").font(.system(size: 12, weight: .bold)).foregroundStyle(Color.wrenEmber)
                    } else {
                        Color.clear
                    }
                }
                .frame(width: 17, height: 16)
                AtMost(width: 380) {
                    VStack(alignment: .leading, spacing: 1) {
                        Text(title).font(.system(size: 13.5, weight: selected == true ? .semibold : .medium)).lineLimit(1)
                            .foregroundStyle(destructive ? Color.menuRed : Color.wrenCream)
                        if let detail, !detail.isEmpty {
                            Text(detail).font(.system(size: 12)).foregroundStyle(Color.wrenMuted).lineLimit(1)
                        }
                    }
                }
                // Ahead of the space after it, but never wider than the menu.
                .layoutPriority(1)
                Spacer(minLength: 14)
                if isNew {
                    Text("New").font(.system(size: 10.5, weight: .bold)).foregroundStyle(.white).fixedSize()
                        .padding(.horizontal, 6).padding(.vertical, 2).background(Color.wrenEmber, in: Capsule())
                }
                if let trailing { Text(trailing).font(.system(size: 12).monospacedDigit()).foregroundStyle(Color.wrenMuted).fixedSize() }
            }
            .padding(.horizontal, 10).padding(.vertical, 7)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(hover ? Color.white.opacity(0.1) : .clear, in: RoundedRectangle(cornerRadius: 7))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).handPointer()
        .onHover { hover = $0 }
        .id(selected == true ? menuCurrent : "menu.\(title).\(detail ?? "").\(trailing ?? "")")
        .accessibilityAddTraits(selected == true ? .isSelected : [])
    }
}

private extension Color { static let menuRed = Color(red: 0.949, green: 0.396, blue: 0.353) }

/// What a right-click menu is for, along its top.
struct MenuTitle: View {
    let title: String
    var detail: String?

    var body: some View {
        AtMost(width: 270) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.system(size: 13.5, weight: .semibold)).lineLimit(2)
                if let detail, !detail.isEmpty { Text(detail).font(.system(size: 12.5)).foregroundStyle(Color.wrenMuted).lineLimit(1) }
            }
        }
        .padding(.horizontal, 10).padding(.top, 6).padding(.bottom, 8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .bottom) { Rectangle().fill(.white.opacity(0.09)).frame(height: 1).padding(.horizontal, 8) }
        .padding(.bottom, 5)
    }
}

/// Holds what's in it to a width, and is as tall as that makes it. A frame's
/// maxWidth isn't: asked for its ideal size, as a menu asks, it gives the
/// height of text that never had to wrap.
private struct AtMost: Layout {
    let width: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let view = subviews.first else { return .zero }
        let w = min(view.sizeThatFits(.unspecified).width, width, proposal.width ?? .infinity)
        return view.sizeThatFits(.init(width: w, height: nil))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: .init(width: bounds.width, height: bounds.height))
    }
}

struct MenuDivider: View {
    var body: some View { Rectangle().fill(.white.opacity(0.09)).frame(height: 1).padding(.horizontal, 8).padding(.vertical, 5) }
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
            Text(text).font(.system(size: 12, weight: .semibold)).lineLimit(1)
            if let note {
                Spacer(minLength: 0)
                Text(note).font(.system(size: 12)).opacity(0.8).lineLimit(1)
            }
        }
        .foregroundStyle(Color.wrenMuted)
        .padding(.horizontal, 10).padding(.top, 6).padding(.bottom, 3)
    }
}

/// A chip that opens a list to pick one thing from.
struct PickChip<Value: Hashable>: View {
    let id: String
    var symbol: String?
    let options: [(Value, String)]
    @Binding var selection: Value
    /// Drawn cream when the choice isn't the usual one.
    var on = false

    var body: some View {
        MenuButton(id: id, style: { _ in ChipStyle(on: on) }) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(options, id: \.0) { o in MenuRow(o.1, selected: o.0 == selection) { selection = o.0 } }
            }
        } label: {
            HStack(spacing: 7) {
                if let symbol { Image(systemName: symbol) }
                Text(options.first { $0.0 == selection }?.1 ?? options.first?.1 ?? "")
                Image(systemName: "chevron.down").font(.system(size: 9, weight: .bold)).opacity(0.6)
            }
        }
    }
}

/// The same for a row in a settings card.
struct PickField<Value: Hashable>: View {
    let id: String
    let options: [(Value, String)]
    @Binding var selection: Value

    var body: some View {
        MenuButton(id: id, style: { _ in GlassCapsuleStyle(height: 36) }) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(options, id: \.0) { o in MenuRow(o.1, selected: o.0 == selection) { selection = o.0 } }
            }
        } label: {
            HStack(spacing: 8) {
                Text(options.first { $0.0 == selection }?.1 ?? "").lineLimit(1)
                Image(systemName: "chevron.down").font(.system(size: 9, weight: .bold)).opacity(0.6)
            }
        }
    }
}

// MARK: Motion

/// Eases a page's parts in one after another.
private struct Rise: ViewModifier {
    @Environment(\.accessibilityReduceMotion) private var still
    let order: Int
    @State private var shown = false

    func body(content: Content) -> some View {
        content
            .opacity(shown || still ? 1 : 0)
            .offset(y: shown || still ? 0 : 18)
            .onAppear {
                guard !shown else { return }
                withAnimation(.wren(0.55).delay(0.08 + Double(order) * 0.06)) { shown = true }
            }
    }
}

extension View {
    func rise(_ order: Int) -> some View { modifier(Rise(order: order)) }
}

/// Artwork that very slowly grows. Core Animation does the growing: as a
/// SwiftUI animation it had the whole page drawn again every frame, which
/// made scrolling stutter.
struct DriftingArt: View {
    @Environment(\.accessibilityReduceMotion) private var still
    let url: URL?
    var to: CGFloat = 1.12
    var over: Double = 30
    @State private var loaded: (url: URL, image: CGImage)?

    var body: some View {
        let image = url.flatMap { u in loaded?.url == u ? loaded?.image : ArtworkCache.shared.cached(u) }
        // An overlay, so the art's own shape can't stretch the page.
        Color.clear
            .overlay {
                if let image {
                    DriftLayer(image: image, to: still ? 1 : to, over: over).transition(.opacity)
                }
            }
            .clipped()
            .task(id: url) {
                guard let url, ArtworkCache.shared.cached(url) == nil else { return }
                if let img = await ArtworkCache.shared.image(url), !Task.isCancelled {
                    withAnimation(.easeOut(duration: 0.3)) { loaded = (url, img) }
                }
            }
    }
}

private struct DriftLayer: NSViewRepresentable {
    let image: CGImage
    let to: CGFloat
    let over: Double

    func makeNSView(context: Context) -> Art {
        let v = Art()
        v.begin(to: to, over: over)
        return v
    }

    func updateNSView(_ v: Art, context: Context) { v.show(image) }

    final class Art: NSView {
        private let art = CALayer()

        override init(frame: NSRect) {
            super.init(frame: frame)
            wantsLayer = true
            layer?.masksToBounds = true
            art.contentsGravity = .resizeAspectFill
            art.minificationFilter = .trilinear
            layer?.addSublayer(art)
        }

        required init?(coder: NSCoder) { nil }

        override func hitTest(_ point: NSPoint) -> NSView? { nil }

        override func layout() {
            super.layout()
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            art.bounds = CGRect(origin: .zero, size: bounds.size)
            art.position = CGPoint(x: bounds.midX, y: bounds.midY)
            CATransaction.commit()
        }

        func show(_ image: CGImage) {
            guard (art.contents as AnyObject?) !== image else { return }
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            art.contents = image
            CATransaction.commit()
        }

        func begin(to: CGFloat, over: Double) {
            guard to != 1 else { return }
            let a = CABasicAnimation(keyPath: "transform.scale")
            a.fromValue = 1
            a.toValue = to
            a.duration = over
            a.timingFunction = CAMediaTimingFunction(name: .easeOut)
            a.fillMode = .forwards
            a.isRemovedOnCompletion = false
            art.add(a, forKey: "drift")
        }
    }
}

/// A bar that fills up over time, drawn the same way.
struct FillingBar: NSViewRepresentable {
    let color: Color
    /// nil for full already.
    let over: Double?

    func makeNSView(context: Context) -> Bar { Bar() }
    func updateNSView(_ v: Bar, context: Context) { v.set(NSColor(color).cgColor, over) }

    final class Bar: NSView {
        private let bar = CALayer()
        private var over: Double??

        override init(frame: NSRect) {
            super.init(frame: frame)
            wantsLayer = true
            bar.anchorPoint = CGPoint(x: 0, y: 0.5)
            layer?.addSublayer(bar)
        }

        required init?(coder: NSCoder) { nil }

        override func hitTest(_ point: NSPoint) -> NSView? { nil }

        override func layout() {
            super.layout()
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            bar.bounds = CGRect(origin: .zero, size: bounds.size)
            bar.position = CGPoint(x: 0, y: bounds.midY)
            bar.cornerRadius = bounds.height / 2
            CATransaction.commit()
        }

        func set(_ color: CGColor, _ over: Double?) {
            bar.backgroundColor = color
            guard self.over != .some(over) else { return }
            self.over = .some(over)
            bar.removeAnimation(forKey: "fill")
            guard let over else { return }
            let a = CABasicAnimation(keyPath: "transform.scale.x")
            a.fromValue = 0
            a.toValue = 1
            a.duration = over
            bar.add(a, forKey: "fill")
        }
    }
}

// MARK: Keys

/// Keys for whatever covers the window, whichever view has the focus. Typing
/// in a text field is left alone.
struct KeyCatcher: NSViewRepresentable {
    /// Returns whether it used the key.
    let handle: (NSEvent) -> Bool

    func makeNSView(context: Context) -> Catcher { Catcher() }
    func updateNSView(_ v: Catcher, context: Context) { v.handle = handle }
    static func dismantleNSView(_ v: Catcher, coordinator: ()) { v.end() }

    final class Catcher: NSView {
        var handle: (NSEvent) -> Bool = { _ in false }
        private var monitor: Any?

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            end()
            guard window != nil else { return }
            monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] e in
                guard let self, let window = self.window, e.window === window, window.attachedSheet == nil,
                      e.modifierFlags.intersection([.command, .control, .option]).isEmpty,
                      !(window.firstResponder is NSText) else { return e }
                return self.handle(e) ? nil : e
            }
        }

        func end() {
            if let monitor { NSEvent.removeMonitor(monitor) }
            monitor = nil
        }
    }
}

enum Key {
    static let left: UInt16 = 123, right: UInt16 = 124, down: UInt16 = 125, up: UInt16 = 126
    static let space: UInt16 = 49, escape: UInt16 = 53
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
                    Text(o.1).font(.system(size: 13, weight: on ? .semibold : .regular)).foregroundStyle(on ? Color.wrenCream : Color.wrenMuted)
                        .lineLimit(1).fixedSize()
                        .padding(.horizontal, 14).padding(.vertical, 6)
                        .background(Color.wrenCream.opacity(on ? 0.17 : 0), in: RoundedRectangle(cornerRadius: 8))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain).handPointer()
                .accessibilityLabel(names?[i] ?? o.1)
                .accessibilityAddTraits(on ? .isSelected : [])
            }
        }
        .padding(3)
        .background(Color.wrenCream.opacity(0.08), in: RoundedRectangle(cornerRadius: 10))
    }
}
