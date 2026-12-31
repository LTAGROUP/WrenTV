import SwiftUI

// The app's own menus and panels, over the page they belong to. One cover
// shows whichever is open, so the remote stays inside it and goes back to
// where it was when it closes.

@MainActor
@Observable
final class Menus {
    enum Place { case under, above, beside, center }

    struct Open: Identifiable {
        let id = UUID()
        var anchor: CGRect
        var place: Place
        var width: CGFloat
        var content: AnyView
    }

    var open: Open? {
        didSet {
            back = nil
            if oldValue == nil, open != nil, giveBack == nil { giveBack = asked }
        }
    }
    /// The last thing pressed with nothing open.
    var asked: (() -> Void)?
    /// Where Back goes from a list inside the menu, rather than closing it.
    var back: (() -> Void)?

    /// Opens under its button, `above` it as the player's are, or `beside` the card it's about.
    func show(_ anchor: CGRect, _ place: Place = .under, width: CGFloat = 560, @ViewBuilder _ content: () -> some View) {
        open = Open(anchor: anchor, place: place, width: width, content: AnyView(content()))
    }

    /// A panel in the middle, with the page dimmed behind it.
    func panel(width: CGFloat = 1000, @ViewBuilder _ content: () -> some View) {
        open = Open(anchor: .zero, place: .center, width: width, content: AnyView(content()))
    }

    func confirm(_ title: String, _ message: String, _ yes: String, danger: Bool = false, action: @escaping () -> Void) {
        panel(width: 1000) { Confirm(title: title, message: message, yes: yes, danger: danger, action: action) }
    }

    /// Gives the remote back to whatever opened the menu.
    var giveBack: (() -> Void)?

    func close() {
        open = nil
        Task {
            try? await Task.sleep(for: .milliseconds(60))
            // One menu can lead straight to another.
            guard open == nil else { return }
            giveBack?()
            giveBack = nil
        }
    }

    func goBack() {
        guard let back else { return close() }
        self.back = nil
        back()
    }
}

/// Gives what's inside menus of its own. The players and the pages over the
/// app each need one, as a cover can't open from under another.
struct MenuHost: ViewModifier {
    @Environment(AppState.self) private var state
    @State private var menus = Menus()

    func body(content: Content) -> some View {
        content
            .environment(menus)
            .remoteCover(menus.open != nil, back: { menus.goBack() }) {
                ZStack {
                    if let m = menus.open { MenuPanel(menu: m).id(m.id) }
                }
                .environment(menus).environment(state)
            }
    }
}

extension View {
    func menuHost() -> some View { modifier(MenuHost()) }
}

private struct MenuPanel: View {
    let menu: Menus.Open
    @State private var shown = false
    @State private var height: CGFloat = 0
    @State private var more = More()

    var body: some View {
        let center = menu.place == .center
        let shape = RoundedRectangle(cornerRadius: center ? 40 : 32, style: .continuous)
        ZStack {
            Color.black.opacity(center ? 0.55 : 0).ignoresSafeArea()
            MenuPlacing(anchor: menu.anchor, place: menu.place) {
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) { menu.content }
                        .padding(center ? 48 : 12)
                        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { h in withTransaction(Transaction(animation: nil)) { height = h } }
                }
                .scrollIndicators(.hidden)
                .scrollBounceBehavior(.basedOnSize)
                .onScrollGeometryChange(for: More.self) {
                    More(above: $0.visibleRect.minY > 8, below: $0.visibleRect.maxY < $0.contentSize.height - 8)
                } action: { _, m in more = m }
                .frame(width: menu.width)
                .frame(maxHeight: max(height, 1))
                .background(Color(red: 0x20 / 255, green: 0x1D / 255, blue: 0x25 / 255).opacity(0.97), in: shape)
                .overlay(shape.strokeBorder(.white.opacity(0.1), lineWidth: 2))
                .clipShape(shape)
                .overlay(alignment: .topTrailing) { if more.above { arrow("chevron.up") } }
                .overlay(alignment: .bottomTrailing) { if more.below { arrow("chevron.down") } }
                .shadow(color: .black.opacity(0.5), radius: 40, y: 20)
            }
            .ignoresSafeArea()
            .opacity(shown && height > 0 ? 1 : 0)
            .offset(y: shown ? 0 : menu.place == .above ? 16 : -16)
            .animation(.wren(0.2), value: shown)
        }
        .onAppear { shown = true }
    }

    /// Whether the menu goes on past its edges.
    private struct More: Equatable {
        var above = false
        var below = false
    }

    private func arrow(_ symbol: String) -> some View {
        Image(systemName: symbol).font(.ui(20, .bold)).foregroundStyle(Color.wrenCream)
            .padding(.horizontal, 26).padding(.vertical, 8)
            .background(Color(red: 0x3A / 255, green: 0x36 / 255, blue: 0x42 / 255), in: Capsule())
            .padding(.horizontal, 24).padding(.vertical, 12)
            .accessibilityHidden(true)
    }
}

/// Puts a menu by its button and keeps it on the screen.
private struct MenuPlacing: Layout {
    let anchor: CGRect
    let place: Menus.Place

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize { proposal.replacingUnspecifiedDimensions(by: CGSize(width: 1920, height: 1080)) }

    func placeSubviews(in b: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        guard let v = subviews.first else { return }
        let edge: CGFloat = 60, gap: CGFloat = 18
        let room: CGFloat = switch place {
        case .above: anchor.minY - gap - edge
        case .under: b.height - edge - anchor.maxY - gap
        case .beside, .center: b.height - edge * 2
        }
        // Near the bottom there's no room under a button: it opens beside it, up from there.
        let p = ProposedViewSize(width: nil, height: max(room, 560))
        let s = v.sizeThatFits(p)
        var x: CGFloat, y: CGFloat
        switch place {
        case .center:
            x = (b.width - s.width) / 2
            y = (b.height - s.height) / 2
        case .beside:
            x = anchor.maxX + gap + s.width <= b.width - edge ? anchor.maxX + gap : anchor.minX - gap - s.width
            y = anchor.minY
        case .above:
            x = anchor.midX - s.width / 2
            y = anchor.minY - gap - s.height
        case .under:
            x = anchor.midX > b.width / 2 ? anchor.maxX - s.width : anchor.minX
            y = anchor.maxY + gap
        }
        x = min(max(x, edge), max(edge, b.width - edge - s.width))
        y = min(max(y, edge), max(edge, b.height - edge - s.height))
        v.place(at: CGPoint(x: b.minX + x, y: b.minY + y), proposal: p)
    }
}

/// A button that opens a menu.
struct MenuButton<Label: View, Content: View>: View {
    @Environment(Menus.self) private var menus
    var name: String
    var place = Menus.Place.under
    var width: CGFloat = 560
    var grow: CGFloat = 1.05
    var onFocus: ((Bool) -> Void)?
    @ViewBuilder var content: (Menus) -> Content
    @ViewBuilder var label: (Bool) -> Label
    @State private var at = CGRect.zero

    var body: some View {
        Press(grow: grow, name: name, onFocus: onFocus, action: { menus.show(at, place, width: width) { content(menus) } }, label: label)
            .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { at = $0 }
    }
}

/// One line of a menu. Pressing it closes the menu, unless `stays`.
struct MenuRow: View {
    @Environment(Menus.self) private var menus
    let title: String
    var detail: String?
    var symbol: String?
    /// Nil where nothing in the menu is ticked.
    var selected: Bool?
    var trailing: String?
    var isNew = false
    var spinning = false
    var danger = false
    var stays = false
    /// Starts here when the menu opens; the ticked line does by itself.
    var first = false
    /// False on the way back from a list inside the menu, when the ticked line isn't where the remote was.
    var lands = true
    let action: () -> Void

    init(_ title: String, detail: String? = nil, symbol: String? = nil, selected: Bool? = nil, trailing: String? = nil, isNew: Bool = false,
         spinning: Bool = false, danger: Bool = false, stays: Bool = false, first: Bool = false, lands: Bool = true, action: @escaping () -> Void) {
        self.title = title
        self.detail = detail
        self.symbol = symbol
        self.selected = selected
        self.trailing = trailing
        self.isNew = isNew
        self.spinning = spinning
        self.danger = danger
        self.stays = stays
        self.first = first
        self.lands = lands
        self.action = action
    }

    var body: some View {
        Press(grow: 1, first: first || selected == true && lands) {
            if !stays { menus.close() }
            action()
        } label: { on in
            let ink = on ? Color.wrenInk : danger ? .wrenBad : .wrenCream
            HStack(spacing: 20) {
                ZStack {
                    if spinning { WrenSpinner(size: 30) } else if let symbol { Image(systemName: symbol).font(.ui(28, .medium)).foregroundStyle(ink.opacity(danger ? 1 : 0.8)) }
                    else if selected == true { Image(systemName: "checkmark").font(.ui(26, .bold)).foregroundStyle(Color.wrenEmber) }
                }
                .frame(width: 40)
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).font(.ui(30, selected == true ? .semibold : .medium)).foregroundStyle(ink).lineLimit(1)
                    if let detail, !detail.isEmpty { Text(detail).font(.ui(25)).foregroundStyle(on ? Color.wrenInk.opacity(0.7) : .wrenMuted).lineLimit(1) }
                }
                Spacer(minLength: 12)
                if isNew { Text("New").font(.ui(22, .bold)).foregroundStyle(.white).padding(.horizontal, 14).padding(.vertical, 3).background(Color.wrenEmber, in: Capsule()) }
                if let trailing { Text(trailing).font(.ui(26)).foregroundStyle(on ? Color.wrenInk.opacity(0.7) : .wrenMuted).lineLimit(1) }
            }
            .padding(.horizontal, 20).padding(.vertical, 10)
            .frame(minHeight: 78)
            .background(on ? Color.wrenCream : .clear, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        }
        .accessibilityAddTraits(selected == true ? .isSelected : [])
    }
}

struct MenuDivider: View {
    var body: some View { Rectangle().fill(.white.opacity(0.09)).frame(height: 2).padding(.horizontal, 16).padding(.vertical, 10) }
}

struct MenuHeading: View {
    let text: String
    var note: String?

    init(_ text: String, note: String? = nil) {
        self.text = text
        self.note = note
    }

    var body: some View {
        HStack {
            Text(text).font(.ui(25, .semibold))
            Spacer(minLength: 20)
            if let note { Text(note).font(.ui(25)).opacity(0.8) }
        }
        .foregroundStyle(Color.wrenMuted).lineLimit(1)
        .padding(.horizontal, 20).padding(.top, 14).padding(.bottom, 8)
    }
}

/// What a menu is about.
struct MenuTitle: View {
    let title: String
    var detail: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title).font(.heading(size: 32)).lineLimit(1)
            if let detail, !detail.isEmpty { Text(detail).font(.ui(26)).foregroundStyle(Color.wrenMuted).lineLimit(1) }
        }
        .padding(.horizontal, 20).padding(.vertical, 12)
        MenuDivider()
    }
}

private struct Confirm: View {
    @Environment(Menus.self) private var menus
    let title: String
    let message: String
    let yes: String
    let danger: Bool
    let action: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 26) {
            Text(title).font(.heading(size: 46))
            Text(message).font(.ui(31)).foregroundStyle(Color.wrenMuted)
            HStack(spacing: 28) {
                PillButton("Cancel", first: true) { menus.close() }
                PillButton(yes, primary: !danger, danger: danger) { menus.close(); action() }
            }
            .padding(.top, 20)
        }
    }
}
