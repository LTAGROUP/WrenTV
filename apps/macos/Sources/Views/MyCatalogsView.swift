import SwiftUI

/// The viewer's own catalogs: what they've added, and adding more from an
/// addon, a list site or a linked account.
struct MyCatalogsView: View {
    @Environment(AppState.self) private var state
    @State private var catalogs = MyCatalogs()
    @State private var address = ""
    @State private var renaming: MyCatalog?
    @State private var name = ""
    @State private var removing: MyCatalog?

    var body: some View {
        PageScroll(maxWidth: 780) {
            PageHeader("My catalogs")
            if let list = catalogs.list {
                CardSection("Yours", footer: list.isEmpty ? nil : MyCatalogs.homeNote) {
                    ForEach(list) { row($0) }
                    if list.isEmpty { SettingRow("None yet", detail: MyCatalogs.empty) { EmptyView() } }
                }
                CardSection("Add from an address", footer: catalogs.note ?? MyCatalogs.about) {
                    HStack(spacing: 10) {
                        TextField("Address", text: $address, prompt: Text("https://…")).wrenField().onSubmit(find)
                        Button(action: find) { Text(catalogs.finding ? "Looking…" : "Find") }
                            .buttonStyle(.softCapsule).disabled(catalogs.finding || address.trimmingCharacters(in: .whitespaces).isEmpty)
                    }
                    ForEach(catalogs.found) { foundRow($0) }
                }
                ForEach(catalogs.accounts) { a in
                    CardSection("From \(a.label)") {
                        ForEach(a.lists) { foundRow($0) }
                        if a.lists.isEmpty { SettingRow("No lists yet", detail: a.error ?? "Lists you make on \(a.label) show up here.") { EmptyView() } }
                    }
                }
            } else if let e = catalogs.error {
                ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(e))
            } else {
                WrenSpinner().frame(maxWidth: .infinity).padding(.vertical, 60)
            }
        }
        .task(id: catalogs.tick) { await catalogs.watch(state.api) }
        .alert("Rename catalog", isPresented: shown($renaming), presenting: renaming) { c in
            TextField("Name", text: $name)
            Button("Save") {
                let n = name.trimmingCharacters(in: .whitespaces)
                if !n.isEmpty { act { try await catalogs.set(c, name: n, state.api) } }
            }
            Button("Cancel", role: .cancel) {}
        }
        .alert("Remove \(removing?.name ?? "this catalog")?", isPresented: shown($removing), presenting: removing) { c in
            Button("Remove", role: .destructive) { act { try await catalogs.remove(c, state.api) } }
            Button("Cancel", role: .cancel) {}
        } message: { _ in Text("Its row and page go. Your movies and shows aren’t touched.") }
    }

    private func row(_ c: MyCatalog) -> some View {
        SettingRow(c.name, detail: c.detail) {
            HStack(spacing: 12) {
                Toggle("Show \(c.name) on Home", isOn: Binding(get: { c.showOnHome }, set: { on in act { try await catalogs.set(c, home: on, state.api) } }))
                    .toggleStyle(EmberToggleStyle()).help("Show on Home")
                MenuButton(id: "catalog-\(c.id)", style: { RoundStyle(size: 32, on: $0, filled: false) }) {
                    VStack(alignment: .leading, spacing: 0) {
                        MenuRow("Rename", symbol: "pencil") { name = c.name; renaming = c }
                        MenuRow("Refresh", symbol: "arrow.clockwise") { act { try await catalogs.refresh(c, state.api) } }
                        MenuDivider()
                        MenuRow("Remove", symbol: "trash", destructive: true) { removing = c }
                    }
                } label: { Image(systemName: "ellipsis").accessibilityLabel("More for \(c.name)") }
            }
        }
    }

    private func foundRow(_ f: FoundCatalog) -> some View {
        SettingRow(f.name, detail: f.about.nonEmpty) {
            if f.added == true {
                Label("Added", systemImage: "checkmark").font(.system(size: 12.5, weight: .semibold)).foregroundStyle(Color.wrenMuted)
            } else {
                Button("Add") { act { try await catalogs.add(f, state.api) } }.buttonStyle(.softCapsule).disabled(catalogs.adding.contains(f.id))
                    .accessibilityLabel("Add \(f.name)")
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

    private func shown(_ c: Binding<MyCatalog?>) -> Binding<Bool> { Binding(get: { c.wrappedValue != nil }, set: { if !$0 { c.wrappedValue = nil } }) }
}
