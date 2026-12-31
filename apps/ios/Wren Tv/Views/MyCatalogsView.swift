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
        Form {
            Group {
                if let list = catalogs.list {
                    Section {
                        ForEach(list) { row($0) }
                        if list.isEmpty { RowName("None yet", MyCatalogs.empty) }
                    } header: { RowsHeading("Yours") } footer: { if !list.isEmpty { Text(MyCatalogs.homeNote) } }
                    adding
                    ForEach(catalogs.accounts) { account($0) }
                } else if let e = catalogs.error {
                    ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(e))
                } else {
                    WrenSpinner().frame(maxWidth: .infinity).padding(.vertical, 60)
                }
            }
            .listRowBackground(Color.wrenPanel)
        }
        .toggleStyle(SwitchToggleStyle(tint: .wrenEmber))
        .navigationTitle("My catalogs")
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
        HStack(spacing: 10) {
            RowName(c.name, c.detail)
            Spacer(minLength: 4)
            Toggle("Show \(c.name) on Home", isOn: Binding(get: { c.showOnHome }, set: { on in act { try await catalogs.set(c, home: on, state.api) } })).labelsHidden()
            Menu {
                Button { name = c.name; renaming = c } label: { Label("Rename", systemImage: "pencil") }
                Button { act { try await catalogs.refresh(c, state.api) } } label: { Label("Refresh", systemImage: "arrow.clockwise") }
                Button(role: .destructive) { removing = c } label: { Label("Remove", systemImage: "trash") }
            } label: {
                Image(systemName: "ellipsis").font(.subheadline.bold()).foregroundStyle(Color.wrenMuted).frame(width: 34, height: 40).contentShape(Rectangle())
            }
            .accessibilityLabel("More for \(c.name)")
        }
    }

    private var adding: some View {
        Section {
            HStack(spacing: 10) {
                TextField("https://…", text: $address)
                    .textContentType(.URL).keyboardType(.URL).textInputAutocapitalization(.never).autocorrectionDisabled().submitLabel(.search)
                    .onSubmit(find)
                Button(action: find) { if catalogs.finding { ProgressView().controlSize(.small) } else { Text("Find") } }
                    .buttonStyle(.softCapsule).disabled(catalogs.finding || address.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            .alignmentGuide(.listRowSeparatorLeading) { $0[.leading] }
            ForEach(catalogs.found) { foundRow($0) }
        } header: { RowsHeading("Add from an address") } footer: {
            Text(catalogs.note ?? MyCatalogs.about).foregroundStyle(catalogs.note == nil ? Color.secondary : Color.wrenBad)
        }
    }

    @ViewBuilder
    private func account(_ a: CatalogAccount) -> some View {
        Section {
            ForEach(a.lists) { foundRow($0) }
            if a.lists.isEmpty { RowName("No lists yet", a.error ?? "Lists you make on \(a.label) show up here.") }
        } header: { RowsHeading("From \(a.label)") }
    }

    private func foundRow(_ f: FoundCatalog) -> some View {
        HStack(spacing: 10) {
            RowName(f.name, f.about.nonEmpty)
            Spacer(minLength: 4)
            if f.added == true {
                Label("Added", systemImage: "checkmark").font(.footnote.weight(.semibold)).foregroundStyle(Color.wrenMuted)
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
