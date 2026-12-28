import SwiftUI

struct TabItem: Identifiable {
    var tab: AppTab
    var title: String
    var id: AppTab { tab }
}

/// How far the page on show has scrolled, so the menu can turn solid over
/// it. Pages without artwork at the top say nothing and get a solid menu.
@MainActor
@Observable
final class PageScrollState {
    private var pages: [(id: UUID, solid: Bool)] = []
    var solid: Bool { pages.last?.solid ?? true }

    func appeared(_ id: UUID, _ solid: Bool) {
        pages.removeAll { $0.id == id }
        pages.append((id, solid))
    }

    func left(_ id: UUID) { pages.removeAll { $0.id == id } }

    func set(_ id: UUID, _ solid: Bool) {
        guard let i = pages.firstIndex(where: { $0.id == id }), pages[i].solid != solid else { return }
        pages[i].solid = solid
    }
}

extension EnvironmentValues {
    /// The menu runs along the top, so pages have no search bar of their own.
    @Entry var topMenu = false
}

extension View {
    /// Lets the menu stay clear over a page's artwork until it scrolls by.
    func artworkPage() -> some View { modifier(ArtworkPage()) }
}

private struct ArtworkPage: ViewModifier {
    @Environment(PageScrollState.self) private var state: PageScrollState?
    @State private var id = UUID()
    @State private var solid = false

    func body(content: Content) -> some View {
        content
            .onScrollGeometryChange(for: Bool.self, of: { $0.contentOffset.y > 220 }) { _, on in
                solid = on
                state?.set(id, on)
            }
            .onAppear { state?.appeared(id, solid) }
            .onDisappear { state?.left(id) }
    }
}

/// The menu along the top of every page on iPad.
struct TopMenu: View {
    @Environment(PageScrollState.self) private var scroll
    let items: [TabItem]
    let tab: AppTab
    let searching: Bool
    @Binding var search: String
    let open: (AppTab) -> Void

    static let height: CGFloat = 60

    var body: some View {
        let solid = scroll.solid || searching
        HStack(spacing: 0) {
            Button { open(.home) } label: {
                Image("Lockup").resizable().scaledToFit().frame(height: 26)
            }
            .buttonStyle(PlainPress())
            .accessibilityLabel("Wren TV, Home")
            .padding(.trailing, 14)
            // As many pages as fit, the rest under More.
            ViewThatFits(in: .horizontal) {
                ForEach((min(2, items.count)...items.count).reversed(), id: \.self) { n in row(n) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            MenuSearchField(text: $search)
            AccountButton(size: 40, dashboard: true).padding(.leading, 12)
        }
        .clearOfWindowControls()
        .padding(.horizontal, 28)
        .frame(height: Self.height)
        .background {
            LinearGradient(stops: [.init(color: .wrenBackground.opacity(0.85), location: 0), .init(color: .wrenBackground.opacity(0.5), location: 0.6),
                                   .init(color: .wrenBackground.opacity(0), location: 1)], startPoint: .top, endPoint: .bottom)
                .padding(.bottom, -30)
                .ignoresSafeArea(edges: .top)
                .opacity(solid ? 0 : 1)
                .allowsHitTesting(false)
        }
        .background {
            Color.wrenBackground
                .overlay(alignment: .bottom) { Rectangle().fill(.white.opacity(0.07)).frame(height: 1) }
                .ignoresSafeArea(edges: .top)
                .opacity(solid ? 1 : 0)
        }
        .animation(.easeOut(duration: 0.2), value: solid)
    }

    private func row(_ n: Int) -> some View {
        HStack(spacing: 0) {
            ForEach(items.prefix(n)) { i in
                let on = !searching && i.tab == tab
                Button { open(i.tab) } label: { MenuTabLabel(title: i.title, on: on) }
                    .buttonStyle(PlainPress())
                    .accessibilityAddTraits(on ? .isSelected : [])
            }
            if n < items.count {
                let rest = Array(items.dropFirst(n))
                MenuButton(width: 230, style: { _ in PlainPress() }) {
                    ForEach(rest) { i in MenuRow(i.title, selected: i.tab == tab) { open(i.tab) } }
                } label: {
                    MenuTabLabel(title: "More", on: !searching && rest.contains { $0.tab == tab }, chevron: true)
                }
            }
        }
        .fixedSize()
    }
}

private struct MenuTabLabel: View {
    let title: String
    let on: Bool
    var chevron = false

    var body: some View {
        HStack(spacing: 5) {
            // Sized as if chosen, so choosing doesn't nudge the others.
            Text(title).font(.system(size: 15, weight: .semibold)).hidden()
                .overlay { Text(title).font(.system(size: 15, weight: on ? .semibold : .medium)).fixedSize() }
            if chevron { Image(systemName: "chevron.down").font(.system(size: 10, weight: .bold)) }
        }
        .foregroundStyle(Color.wrenCream.opacity(on ? 1 : 0.74))
        .padding(.horizontal, 11)
        .frame(height: 44)
        .overlay(alignment: .bottom) {
            Capsule().fill(Color.wrenEmber).frame(height: 2.5).padding(.horizontal, 11).padding(.bottom, 4).opacity(on ? 1 : 0)
        }
        .contentShape(Rectangle())
        .hoverEffect(.highlight)
        .animation(.wren(0.25), value: on)
    }
}

/// Search, at the end of the menu.
private struct MenuSearchField: View {
    @Binding var text: String
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: 7) {
            Image(systemName: "magnifyingglass").font(.system(size: 14, weight: .semibold)).foregroundStyle(Color.wrenMuted)
            TextField("Search", text: $text, prompt: Text("Search").foregroundStyle(Color.wrenMuted))
                .focused($focused)
                .submitLabel(.search)
                .autocorrectionDisabled()
                .onKeyPress(.escape) { text = ""; focused = false; return .handled }
            if !text.isEmpty {
                Button { text = "" } label: {
                    Image(systemName: "xmark.circle.fill").foregroundStyle(Color.wrenMuted).frame(width: 32, height: 40).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Clear")
                .padding(.trailing, -10)
            }
        }
        .font(.callout)
        .padding(.horizontal, 14)
        .frame(width: 210, height: 40)
        .background(Color.wrenBackground.opacity(0.72), in: Capsule())
        .overlay(Capsule().strokeBorder(.white.opacity(focused ? 0.35 : 0.12)))
        .contentShape(Capsule())
        .onTapGesture { focused = true }
        .background {
            // ⌘F jumps to search from anywhere.
            Button("") { focused = true }.keyboardShortcut("f").hidden()
        }
    }
}

private extension View {
    /// Room for an iPad window's own buttons, which sit in its top corner.
    @ViewBuilder func clearOfWindowControls() -> some View {
        if #available(iOS 26, *) { containerCornerOffset(.leading, sizeToFit: true) } else { self }
    }
}

extension View {
    /// Starts the stack's own bars, with Back and the title in them, under the
    /// menu. The system's bar ignores `safeAreaInset`, which moves only the pages.
    func barsBelowMenu() -> some View { modifier(BarsBelowMenu()) }
}

private struct BarsBelowMenu: ViewModifier {
    @Environment(\.topMenu) private var topMenu

    func body(content: Content) -> some View {
        content.background { StackInset(top: topMenu ? TopMenu.height : 0) }
    }
}

/// Insets the navigation controller the page is in.
private struct StackInset: UIViewControllerRepresentable {
    let top: CGFloat

    func makeUIViewController(context: Context) -> Finder { Finder() }
    func updateUIViewController(_ finder: Finder, context: Context) {
        finder.top = top
        finder.apply()
    }

    final class Finder: UIViewController {
        var top: CGFloat = 0

        override func viewWillAppear(_ animated: Bool) {
            super.viewWillAppear(animated)
            apply()
        }

        func apply() {
            guard let stack = navigationController, stack.additionalSafeAreaInsets.top != top else { return }
            stack.additionalSafeAreaInsets.top = top
        }
    }
}
