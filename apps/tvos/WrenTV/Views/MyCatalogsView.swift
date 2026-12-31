import SwiftUI

/// The viewer's own catalogs: what they've added, and adding more from an
/// addon, a list site or a linked account.
struct MyCatalogsView: View {
    @Environment(AppState.self) private var state
    @Environment(Menus.self) private var menus
    @State private var catalogs = MyCatalogs()
    @State private var address = ""

    var body: some View {
        EditorColumn(title: "My catalogs", actions: { EmptyView() }) {
            if let list = catalogs.list {
                FormSection("Yours", footer: list.isEmpty ? nil : MyCatalogs.homeNote) {
                    ForEach(list) { c in
                        ListRow(c.name, detail: c.detail, value: c.showOnHome ? "On Home" : "Off Home", first: c.id == list.first?.id) { open(c) }
                    }
                    if list.isEmpty { note("None yet. \(MyCatalogs.empty)") }
                }
                FormSection("Add from an address", footer: MyCatalogs.about) {
                    VStack(alignment: .leading, spacing: 20) {
                        TextField("https://…", text: $address).textContentType(.URL).keyboardType(.URL).autocorrectionDisabled().textInputAutocapitalization(.never).onSubmit(find)
                        PillButton("Find", symbol: "magnifyingglass", busy: catalogs.finding, action: find)
                            .disabled(catalogs.finding || address.trimmingCharacters(in: .whitespaces).isEmpty)
                        if let n = catalogs.note { Text(n).font(.ui(27)).foregroundStyle(Color.wrenBad) }
                    }
                    .padding(20).frame(maxWidth: .infinity, alignment: .leading)
                    ForEach(catalogs.found) { row($0) }
                }
                ForEach(catalogs.accounts) { a in
                    FormSection("From \(a.label)") {
                        ForEach(a.lists) { row($0) }
                        if a.lists.isEmpty { note(a.error ?? "No lists yet. Lists you make on \(a.label) show up here.") }
                    }
                }
            } else if let e = catalogs.error {
                EmptyState(title: "Couldn’t load", message: e, symbol: "wifi.exclamationmark").padding(.top, 120)
            } else {
                WrenSpinner().frame(maxWidth: .infinity).padding(.top, 160)
            }
        }
        .task(id: catalogs.tick) { await catalogs.watch(state.api) }
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.ui(29)).foregroundStyle(Color.wrenMuted).padding(28).frame(maxWidth: .infinity, alignment: .leading)
    }

    private func row(_ f: FoundCatalog) -> some View {
        let added = f.added == true
        return ListRow(f.name, detail: f.about, value: added ? "Added" : catalogs.adding.contains(f.id) ? "Adding…" : "Add") {
            if !added { act { try await catalogs.add(f, state.api) } }
        }
    }

    /// What can be done with one.
    private func open(_ c: MyCatalog) {
        menus.panel(width: 820) {
            MenuTitle(title: c.name, detail: c.detail)
            MenuRow("Show on Home", selected: c.showOnHome, first: true) { act { try await catalogs.set(c, home: !c.showOnHome, state.api) } }
            MenuRow("Rename", symbol: "pencil") {
                menus.panel { RenamePanel(name: c.name) { n in act { try await catalogs.set(c, name: n, state.api) } } }
            }
            MenuRow("Refresh", symbol: "arrow.clockwise") { act { try await catalogs.refresh(c, state.api) } }
            MenuRow("Remove", symbol: "trash", danger: true) {
                menus.confirm("Remove \(c.name)?", "Its row and page go. Your movies and shows aren’t touched.", "Remove", danger: true) { act { try await catalogs.remove(c, state.api) } }
            }
        }
    }

    private func find() { Task { await catalogs.find(address, state.api) } }

    /// Does it, says when it can't, and lets Home know its rows changed.
    private func act(_ f: @escaping () async throws -> Void) {
        Task {
            do {
                try await f()
                state.refreshTick += 1
            } catch { state.say(error.localizedDescription) }
        }
    }
}

private struct RenamePanel: View {
    @Environment(Menus.self) private var menus
    @State var name: String
    let save: (String) -> Void

    var body: some View {
        let n = name.trimmingCharacters(in: .whitespaces)
        VStack(alignment: .leading, spacing: 28) {
            Text("Rename catalog").font(.heading(size: 46))
            // Without a size of its own the text shrinks once it's been edited in here.
            TextField("Name", text: $name).font(.ui(34))
            HStack(spacing: 28) {
                PillButton("Cancel") { menus.close() }
                PillButton("Save", primary: true, first: true) { menus.close(); save(n) }.disabled(n.isEmpty)
            }
        }
    }
}

/// Typing a subtitle color of the viewer's own, in Settings and over a film.
struct HexEntry: View {
    private let look = SubtitleLook.shared
    @State private var typed = SubtitleLook.shared.style.hex ?? ""

    var body: some View {
        let good = typed.isEmpty || SubtitleStyle.hex(typed) != nil
        VStack(alignment: .leading, spacing: 18) {
            HStack(spacing: 24) {
                Circle().fill(look.style.color).frame(width: 60, height: 60).overlay(Circle().strokeBorder(.white.opacity(0.25), lineWidth: 2))
                TextField("#FF8800", text: $typed).autocorrectionDisabled().textInputAutocapitalization(.characters)
                    .onChange(of: typed) { if let h = SubtitleStyle.hex(typed) { look.style.hex = h } else if typed.isEmpty { look.style.hex = nil } }
            }
            Text(good ? "A HEX code, like #FF8800. Leave it empty for the ready colors." : "That isn’t a HEX code. It’s six of 0–9 and A–F, like #FF8800.")
                .font(.ui(25)).foregroundStyle(good ? Color.wrenMuted : .wrenBad).fixedSize(horizontal: false, vertical: true)
        }
        .padding(20)
    }
}
