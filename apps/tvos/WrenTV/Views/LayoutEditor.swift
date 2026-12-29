import SwiftUI

/// The pages whose rows can be arranged.
struct LayoutsView: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router

    var body: some View {
        EditorColumn(title: "Page layouts", actions: { EmptyView() }) {
            FormSection("Pages", footer: "Choose the rows each page shows, and their order. Saved to your account, so it applies on every device.") {
                row("home", "Home")
                if state.canStream {
                    row("movies", "Movies")
                    row("shows", "TV Shows")
                }
                ForEach(state.libraries) { row("library:\($0.id)", $0.name, "Library") }
            }
        }
    }

    private func row(_ scope: String, _ title: String, _ detail: String? = nil) -> some View {
        ListRow(title: title, detail: detail, first: scope == "home", leading: { EmptyView() }, trailing: { Chevron(focused: $0) }) { router.push(LayoutEditorRoute(scope: scope, title: title)) }
    }
}

/// One page's rows. Changes save as they're made, to the user's own layout.
struct LayoutEditorView: View {
    @Environment(AppState.self) private var state
    let route: LayoutEditorRoute
    @State private var config: LayoutConfig?
    @State private var error: String?

    var body: some View {
        EditorColumn(title: "\(route.title) layout", actions: {
            let have = Set((config?.entries ?? []).map(\.id))
            let options = (config?.options ?? []).filter { !have.contains($0.id) }
            if !options.isEmpty {
                MenuButton(name: "Add a row") { _ in
                    ForEach(options) { o in MenuRow(o.title ?? o.ref, detail: o.detail) { save((config?.entries ?? []) + [o]) } }
                } label: { ChipFace(title: "Add a row", symbol: "plus", focused: $0) }
            }
            if config?.custom == true { Chip("Use the default", symbol: "arrow.uturn.backward", action: reset) }
        }) {
            if let c = config {
                FormSection("Rows", footer: c.custom == true ? "Your own layout, on every device."
                    : c.hasDefault == true ? "Showing the server’s default. Changing anything makes it your own." : "Showing Wren TV’s built-in layout. Changing anything makes it your own.") {
                    if c.entries.isEmpty { Text("No rows. Add one to fill the page.").font(.ui(30)).foregroundStyle(Color.wrenMuted).padding(28).frame(maxWidth: .infinity, alignment: .leading) }
                    ForEach(Array(c.entries.enumerated()), id: \.element.id) { i, e in
                        HStack(spacing: 18) {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(e.title ?? e.ref).font(.ui(32, .medium)).foregroundStyle(Color.wrenCream)
                                if let d = e.detail, !d.isEmpty { Text(d).font(.ui(26)).foregroundStyle(Color.wrenMuted) }
                            }
                            .lineLimit(1).opacity(e.isHidden ? 0.5 : 1)
                            Spacer(minLength: 12)
                            button("chevron.up", "Move \(e.title ?? "") up", i > 0) { move(e, -1) }
                            button("chevron.down", "Move \(e.title ?? "") down", i < c.entries.count - 1) { move(e, 1) }
                            button(e.isHidden ? "eye.slash" : "eye", e.isHidden ? "Show" : "Hide") { save(c.entries.map { x in var x = x; if x.id == e.id { x.hidden = !x.isHidden }; return x }) }
                            button("minus.circle", "Remove") { save(c.entries.filter { $0.id != e.id }) }
                        }
                        .padding(.horizontal, 28).padding(.vertical, 12).frame(minHeight: 100)
                    }
                }
                .animation(.wren(0.25), value: c.entries.map(\.id))
            } else if let error {
                EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark")
            } else {
                Loading()
            }
        }
        .task(id: route.scope) { await load() }
    }

    // Keeps the remote at either end of the list, where there's no further to go.
    private func button(_ symbol: String, _ name: String, _ enabled: Bool = true, action: @escaping () -> Void) -> some View {
        Press(name: name, action: { if enabled { action() } }) { on in
            Image(systemName: symbol).font(.ui(30, .semibold)).foregroundStyle(on ? Color.wrenInk : .wrenCream).opacity(enabled ? 1 : 0.35)
                .frame(width: 74, height: 74).background(on ? Color.wrenCream : .wrenCream.opacity(0.09), in: Circle())
        }
    }

    private func load() async {
        do {
            config = try await state.api?.layoutConfig(route.scope, everyone: false)
            error = nil
        } catch is CancellationError {
        } catch { self.error = error.localizedDescription }
    }

    private func move(_ e: LayoutEntry, _ by: Int) {
        guard var list = config?.entries, let i = list.firstIndex(where: { $0.id == e.id }), list.indices.contains(i + by) else { return }
        list.insert(list.remove(at: i), at: i + by)
        save(list)
    }

    private func save(_ entries: [LayoutEntry]) {
        let before = config
        config?.entries = entries
        config?.custom = true
        Task {
            do {
                try await state.api?.setLayout(route.scope, everyone: false, entries: entries)
                state.refreshTick += 1
            } catch {
                config = before
                state.say("Couldn’t save: \(error.localizedDescription)")
            }
        }
    }

    private func reset() {
        Task {
            do {
                try await state.api?.resetLayout(route.scope, everyone: false)
                state.refreshTick += 1
                await load()
            } catch { state.say("Couldn’t reset: \(error.localizedDescription)") }
        }
    }
}

private struct EditorColumn<Actions: View, Content: View>: View {
    let title: String
    @ViewBuilder var actions: () -> Actions
    @ViewBuilder var content: () -> Content

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 36) {
                HStack(spacing: 18) {
                    Text(title).font(.heading(size: 64)).foregroundStyle(Color.wrenCream).lineLimit(1)
                    Spacer(minLength: 20)
                    actions()
                }
                .focusSection()
                content()
            }
            .frame(width: 1440).frame(maxWidth: .infinity)
            .padding(.top, 100).padding(.bottom, 100)
        }
        .scrollIndicators(.hidden)
        .frame(width: 1920, height: 1080)
        .background { WrenBackground() }
        .ignoresSafeArea()
    }
}
