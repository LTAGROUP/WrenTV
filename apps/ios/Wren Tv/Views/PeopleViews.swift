import SwiftUI

// The dashboard's people: who can use the server, what they've been doing,
// and what each of them may do.

/// Someone with a way in: an account this server knows, a share that hasn't
/// been used yet, or both.
struct ServerPerson: Identifiable, Hashable {
    var id: String
    var name: String
    var email: String
    var user: ServerUser?
    var share: ServerShare?
    var stats: Viewer?

    /// Nobody can sign in to a server that isn't shared with them any more.
    func lostAccess(sharingKnown: Bool, me: String?) -> Bool {
        sharingKnown && user?.externalId != nil && share == nil && user?.isAdmin == false && user?.id != me
    }
}

/// Everyone and every invite, and the changes an owner can make to them.
@MainActor @Observable
final class PeopleModel {
    private(set) var people: [ServerPerson]?
    private(set) var invites: [SentInvite] = []
    private(set) var libraries: [Library] = []
    private(set) var defaults = UserDefaultsSettings()
    /// Shares could be read, so somebody without one has no access.
    private(set) var sharingKnown = false
    private(set) var error: String?
    private(set) var sharingError: String?

    /// Shares and invites belong to the server owner's Wren TV account.
    static func isOwner(_ state: AppState) -> Bool {
        state.user?.role == "owner" && state.server?.serverId != nil && state.server?.usesAccounts == true
    }

    func load(_ state: AppState) async {
        guard let api = state.api else { return }
        do {
            async let users = api.users()
            async let viewers = api.viewers()
            async let libs = api.libraries()
            async let settings = try? api.settings()
            var sharing = ServerSharing()
            if state.server?.usesAccounts == true, let id = state.server?.serverId, let auth = api.auth, await auth.accountSession != nil {
                do {
                    sharing = try await client(state).sharing(server: id, accessToken: auth.accountToken())
                    // Someone the server is shared with can read only their own share.
                    sharingKnown = Self.isOwner(state)
                    sharingError = nil
                } catch is CancellationError {
                    return
                } catch {
                    sharingKnown = false
                    sharingError = "Couldn’t load invites and shared libraries. \(error.localizedDescription)"
                }
            }
            let (u, v) = try await (users, viewers)
            libraries = (try? await libs)?.filter { !$0.isStream } ?? []
            if let s = await settings { defaults = s.userDefaults }
            people = Self.join(users: u, viewers: v, sharing: sharing)
            invites = sharing.invites
            error = nil
        } catch is CancellationError {
        } catch {
            if people == nil { self.error = error.localizedDescription }
        }
    }

    private static func join(users: [ServerUser], viewers: [Viewer], sharing: ServerSharing) -> [ServerPerson] {
        let stats = Dictionary(viewers.map { ($0.userId, $0) }, uniquingKeysWith: { a, _ in a })
        let shares = Dictionary(sharing.shares.map { ($0.user_id, $0) }, uniquingKeysWith: { a, _ in a })
        var out = users.map { u in
            ServerPerson(id: u.id, name: u.displayName.isEmpty ? u.username : u.displayName, email: u.email ?? "", user: u,
                   share: u.externalId.flatMap { shares[$0] }, stats: stats[u.id])
        }
        let known = Set(users.compactMap(\.externalId))
        for s in sharing.shares where !known.contains(s.user_id) {
            let p = sharing.profiles.first { $0.id == s.user_id }
            let name = [p?.display_name, p?.email].compactMap { $0 }.first { !$0.isEmpty }
            out.append(ServerPerson(id: s.user_id, name: name ?? "Invited person", email: p?.email ?? "", share: s))
        }
        return out
    }

    private func client(_ state: AppState) -> AccountClient { AccountClient(state.server?.supabase ?? .wrenTV) }

    private func owner(_ state: AppState) async throws -> (AccountClient, server: String, token: String) {
        guard let id = state.server?.serverId, let auth = state.api?.auth else { throw WrenTVError(message: "Sign in with your Wren TV account to change this.") }
        return (client(state), id, try await auth.accountToken())
    }

    /// Returns what went wrong with the email, if anything: the invite is saved either way.
    func invite(_ email: String, libraries: [String]?, _ state: AppState) async throws -> String? {
        let (client, server, token) = try await owner(state)
        let made = try await client.invite(email, server: server, libraries: libraries, accessToken: token)
        invites.append(made)
        do {
            try await client.emailInvite(made.id, accessToken: token)
            return nil
        } catch {
            return "The invite is saved, but it wasn’t emailed. \(error.localizedDescription) They can still accept it by signing in with that email."
        }
    }

    func resend(_ invite: SentInvite, _ state: AppState) async throws {
        let (client, _, token) = try await owner(state)
        try await client.emailInvite(invite.id, accessToken: token)
    }

    func cancel(_ invite: SentInvite, _ state: AppState) async throws {
        let (client, _, token) = try await owner(state)
        try await client.cancelInvite(invite.id, accessToken: token)
        invites.removeAll { $0.id == invite.id }
    }

    func setLibraries(_ ids: [String]?, for p: ServerPerson, _ state: AppState) async throws {
        if let share = p.share {
            let (client, server, token) = try await owner(state)
            try await client.setShare(server: server, user: share.user_id, libraries: ids, accessToken: token)
        } else if let u = p.user {
            try await state.api?.setLibraries(ids ?? [], for: u.id)
        }
    }

    /// Ends someone's access. The share goes first, so that a device signed
    /// out a moment later can't sign straight back in.
    func remove(_ p: ServerPerson, _ state: AppState) async throws {
        if let share = p.share {
            let (client, server, token) = try await owner(state)
            try await client.removeShare(server: server, user: share.user_id, accessToken: token)
            guard let u = p.user else { return }
            do {
                try await state.api?.signOut(user: u.id)
            } catch {
                throw WrenTVError(message: "They can’t sign in again, but their devices weren’t signed out. Try Sign out everywhere. \(error.localizedDescription)")
            }
        } else if let u = p.user, u.externalId == nil {
            try await state.api?.deleteUser(u.id)
        }
    }
}

// MARK: - The list

struct PeopleTab: View {
    @Environment(AppState.self) private var state
    @Environment(StatsNav.self) private var nav
    @State private var model = PeopleModel()
    @State private var inviting = false
    @State private var editing: ServerPerson?
    @State private var cancelling: SentInvite?
    @State private var notice: String?

    var body: some View {
        page
            .alert("Cancel this invite?", isPresented: isCancelling, presenting: cancelling) { i in
                Button("Cancel invite", role: .destructive) { act { try await model.cancel(i, state) } }
                Button("Keep it", role: .cancel) {}
            } message: { i in
                Text("\(i.email) won’t be able to accept it.")
            }
            .alert(notice ?? "", isPresented: hasNotice) { Button("OK", role: .cancel) {} }
    }

    private var isCancelling: Binding<Bool> { Binding(get: { cancelling != nil }, set: { if !$0 { cancelling = nil } }) }
    private var hasNotice: Binding<Bool> { Binding(get: { notice != nil }, set: { if !$0 { notice = nil } }) }

    private var page: some View {
        Group {
            if let id = nav.viewer {
                PersonDetail(id: id, person: model.people?.first { $0.id == id }) { editing = $0 }
            } else {
                list
            }
        }
        .task(id: state.refreshTick) { await model.load(state) }
        .sheet(isPresented: $inviting) { InviteSheet(model: model) { notice = $0 } }
        .sheet(item: $editing) { p in
            AccessSheet(person: p, model: model) { removed in
                if removed { nav.viewer = nil }
                Task { await model.load(state) }
            }
        }
    }

    @ViewBuilder
    private var list: some View {
        if let people = model.people {
            VStack(alignment: .leading, spacing: 18) {
                if !PeopleModel.isOwner(state), state.server?.usesAccounts == true {
                    Text("Only the server’s owner can invite people or remove them.").font(.callout).foregroundStyle(Color.wrenMuted)
                }
                if let e = model.sharingError { Text(e).font(.callout).foregroundStyle(Color.wrenBad) }
                if !model.invites.isEmpty {
                    StatPanel("Waiting for an answer") {
                        rows(model.invites) { i in inviteRow(i) }
                    }
                }
                StatPanel("People", accessory: {
                    if PeopleModel.isOwner(state) {
                        Button { inviting = true } label: { ChipLabel("Invite someone", symbol: "plus") }.buttonStyle(.plain)
                    }
                }) {
                    if people.isEmpty {
                        Text("Nobody has access yet.").foregroundStyle(Color.wrenMuted)
                    } else {
                        rows(people) { p in
                            Button {
                                if p.user != nil { nav.openViewer(p.id) } else { editing = p }
                            } label: { personRow(p) }
                                .buttonStyle(.plain)
                        }
                    }
                }
            }
        } else if let error = model.error {
            LoadFailed(message: error)
        } else {
            WrenSpinner().frame(maxWidth: .infinity, minHeight: 160)
        }
    }

    private func rows<T: Identifiable, Row: View>(_ list: [T], @ViewBuilder row: @escaping (T) -> Row) -> some View {
        VStack(spacing: 0) {
            ForEach(list) { x in
                row(x).padding(.vertical, 8)
                if x.id != list.last?.id { Divider().opacity(0.5) }
            }
        }
    }

    private func personRow(_ p: ServerPerson) -> some View {
        HStack(spacing: 13) {
            Avatar(name: p.name, size: 36, hue: p.id)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(p.name).fontWeight(.semibold).lineLimit(1)
                    if let t = tag(p) { Tag(text: t, plain: true) }
                }
                Text(watched(p)).font(.footnote).foregroundStyle(Color.wrenMuted).lineLimit(1)
            }
            Spacer(minLength: 4)
            Image(systemName: "chevron.right").font(.caption.weight(.semibold)).foregroundStyle(Color.wrenFaint)
        }
        .contentShape(Rectangle())
    }

    private func watched(_ p: ServerPerson) -> String {
        guard let v = p.stats, v.plays > 0 else { return p.email.isEmpty ? "Nothing watched yet" : p.email }
        return ["\(Fmt.num(v.plays)) play\(v.plays == 1 ? "" : "s")", "\(Fmt.hours(v.hours)) hours", v.lastSeen.map(Fmt.ago)].compactMap { $0 }.joined(separator: " · ")
    }

    private func tag(_ p: ServerPerson) -> String? {
        if p.user == nil { return "Not signed in yet" }
        if p.user?.isAdmin == true { return p.user?.id == state.user?.id && PeopleModel.isOwner(state) ? "Owner" : "Admin" }
        return p.lostAccess(sharingKnown: model.sharingKnown, me: state.user?.id) ? "No access" : nil
    }

    private func inviteRow(_ i: SentInvite) -> some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text(i.email).fontWeight(.semibold).lineLimit(1).truncationMode(.middle)
                Text(libraryNames(i.library_ids, model.libraries)).font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
            }
            Spacer()
            Menu {
                Button("Send it again", systemImage: "envelope") {
                    act { try await model.resend(i, state); notice = "Invite sent to \(i.email)." }
                }
                Button("Cancel invite", systemImage: "xmark", role: .destructive) { cancelling = i }
            } label: {
                Image(systemName: "ellipsis").frame(width: 36, height: 36).contentShape(Rectangle())
            }
            .accessibilityLabel("Invite options")
        }
    }

    private func act(_ work: @escaping () async throws -> Void) {
        Task { do { try await work() } catch { notice = error.localizedDescription } }
    }
}

func libraryNames(_ ids: [String]?, _ libraries: [Library]) -> String {
    guard let ids else { return "All libraries" }
    let names = ids.compactMap { id in libraries.first { $0.id == id }?.name }
    return names.isEmpty ? "No libraries" : names.joined(separator: ", ")
}

// MARK: - One person

private struct PersonDetail: View {
    @Environment(StatsNav.self) private var nav
    let id: String
    let person: ServerPerson?
    let edit: (ServerPerson) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Button { nav.viewer = nil } label: { ChipLabel("Everyone", symbol: "chevron.left") }
                Spacer()
                if let person { Button { edit(person) } label: { ChipLabel("Access and limits", symbol: "slider.horizontal.3") } }
            }
            .buttonStyle(.plain)
            ViewerDetailView(id: id)
        }
    }
}

/// All libraries, or the ones picked. Streaming libraries aren't here: they
/// follow the streaming permission.
private struct LibraryChoice: View {
    let libraries: [Library]
    /// Nil is all of them, including ones added later.
    @Binding var ids: [String]?
    var allowsAll = true

    var body: some View {
        if allowsAll {
            Toggle("All libraries", isOn: Binding(get: { ids == nil }, set: { ids = $0 ? nil : libraries.map(\.id) }))
        }
        if let picked = ids {
            ForEach(libraries) { lib in
                Toggle(lib.name, isOn: Binding(get: { picked.contains(lib.id) }, set: { on in
                    ids = on ? picked + [lib.id] : picked.filter { $0 != lib.id }
                }))
            }
        }
    }
}

private struct InviteSheet: View {
    @Environment(AppState.self) private var state
    @Environment(\.dismiss) private var dismiss
    let model: PeopleModel
    let done: (String) -> Void
    @State private var email = ""
    @State private var ids: [String]?
    @State private var busy = false
    @State private var error: String?

    private var address: String { email.trimmingCharacters(in: .whitespaces).lowercased() }
    private var valid: Bool { address.wholeMatch(of: /[^\s@]+@[^\s@]+\.[^\s@]+/) != nil && ids?.isEmpty != true }

    var body: some View {
        NavigationStack {
            Form {
                Group {
                Section {
                    TextField("Email address", text: $email, prompt: Text("Email address").foregroundStyle(Color.wrenMuted))
                        .keyboardType(.emailAddress).textContentType(.emailAddress).textInputAutocapitalization(.never).autocorrectionDisabled()
                } footer: {
                    Text("They get an email, and accept by signing in to Wren TV with this address.")
                }
                Section("Libraries they can see") { LibraryChoice(libraries: model.libraries, ids: $ids) }
                if let error { Text(error).foregroundStyle(Color.wrenBad).font(.callout) }
                }
                .listRowBackground(Color.wrenPanel)
            }
            .wrenForm()
            .navigationTitle("Invite someone")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) { Button("Send") { send() }.disabled(!valid || busy) }
            }
        }
    }

    private func send() {
        busy = true
        Task {
            defer { busy = false }
            do {
                let problem = try await model.invite(address, libraries: ids, state)
                dismiss()
                done(problem ?? "Invite sent to \(address).")
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

/// What one person can watch, how much, and their way in.
private struct AccessSheet: View {
    @Environment(AppState.self) private var state
    @Environment(\.dismiss) private var dismiss
    let person: ServerPerson
    let model: PeopleModel
    /// Called after a change; true when their access was removed.
    let done: (Bool) -> Void

    @State private var ids: [String]?
    @State private var allowStreaming = true
    @State private var allowDownloads = -1
    @State private var maxStreams = -1
    @State private var maxDownloads = -1
    @State private var saved: ViewerRules?
    @State private var rules = ViewerRules()
    @State private var rulesError: String?
    @State private var busy = false
    @State private var error: String?
    @State private var confirming: Confirm?

    private enum Confirm: Identifiable { case signOut, remove; var id: Self { self } }

    private var user: ServerUser? { person.user }
    private var isSelf: Bool { user?.id == state.user?.id }
    private var isLocal: Bool { user != nil && user?.externalId == nil }
    private var canSetLibraries: Bool { user?.isAdmin != true && (isLocal || (person.share != nil && PeopleModel.isOwner(state))) }
    private var canRemove: Bool { !isSelf && ((person.share != nil && PeopleModel.isOwner(state)) || (isLocal && user?.isAdmin == false)) }
    private var startIds: [String]? { person.share != nil ? person.share?.library_ids : user?.libraryIds ?? [] }

    var body: some View {
        NavigationStack {
            Form {
                Group {
                    libraries
                if let user {
                    limits
                    if !user.isAdmin { ruleSections }
                }
                access
                if let error { Text(error).foregroundStyle(Color.wrenBad).font(.callout) }
                }
                .listRowBackground(Color.wrenPanel)
            }
            .wrenForm()
            .navigationTitle(person.name)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) { Button("Save") { save() }.disabled(busy || (canSetLibraries && person.share != nil && ids?.isEmpty == true)) }
            }
            .alert(item: $confirming) { c in
                switch c {
                case .signOut:
                    Alert(title: Text("Sign \(person.name) out everywhere?"), message: Text("Anything they’re watching stops, and they have to sign in again on every device."),
                          primaryButton: .destructive(Text("Sign out")) { act(removed: false) { try await state.api?.signOut(user: person.id) } }, secondaryButton: .cancel())
                case .remove:
                    Alert(title: Text(isLocal ? "Delete \(person.name)'s account?" : "Remove \(person.name)?"),
                          message: Text(isLocal ? "They’re signed out, and their watch history is deleted. This can’t be undone."
                              : "They’re signed out and can’t use this server any more. Anything they’re watching stops. You can invite them again later."),
                          primaryButton: .destructive(Text(isLocal ? "Delete" : "Remove")) { act(removed: true) { try await model.remove(person, state) } }, secondaryButton: .cancel())
                }
            }
        }
        .onAppear {
            ids = startIds
            guard let user else { return }
            allowStreaming = user.allowStreaming
            allowDownloads = user.allowDownloads
            maxStreams = user.maxStreams
            maxDownloads = user.maxDownloads
        }
        .task { await loadRules() }
    }

    private var libraries: some View {
        Section("Libraries") {
            if user?.isAdmin == true {
                Text("Admins see every library.").foregroundStyle(Color.wrenMuted)
            } else if canSetLibraries {
                LibraryChoice(libraries: model.libraries, ids: $ids, allowsAll: person.share != nil)
            } else {
                Text(person.share != nil ? libraryNames(person.share?.library_ids, model.libraries) : "Only the server’s owner can see and change this.").foregroundStyle(Color.wrenMuted)
            }
        }
    }

    private var limits: some View {
        Section("Permissions and limits") {
            if state.server?.streaming == true { Toggle("Can stream titles that aren’t in a library", isOn: $allowStreaming) }
            Picker("Streams at once", selection: $maxStreams) { counts(maxStreams, standard: model.defaults.maxStreams) }
            Picker("Downloads to devices", selection: $allowDownloads) {
                Text("Default (\(model.defaults.deviceDownloads ? "allowed" : "off"))").tag(-1)
                Text("Allowed").tag(1)
                Text("Not allowed").tag(0)
            }
            if allowDownloads != 0 {
                Picker("Downloads at once", selection: $maxDownloads) { counts(maxDownloads, standard: model.defaults.maxDownloads) }
            }
        }
    }

    /// The server's default, no limit, and a few numbers, with whatever is set now among them.
    @ViewBuilder
    private func counts(_ now: Int, standard: Int) -> some View {
        Text("Default (\(standard > 0 ? String(standard) : "no limit"))").tag(-1)
        Text("No limit").tag(0)
        ForEach(Set([1, 2, 3, 4, 5, 6, 8, 10] + (now > 0 ? [now] : [])).sorted(), id: \.self) { Text(String($0)).tag($0) }
    }

    private static let ratings = [("", "No limit"), ("G", "G, everyone"), ("6", "6 and up"), ("PG", "PG, 8 and up"), ("12", "12 and up"),
                                  ("PG-13", "PG-13, 13 and up"), ("15", "15 and up"), ("16", "16 and up"), ("R", "R, 17 and up")]
    private static let heights = [(0, "No limit"), (2160, "4K"), (1080, "1080p"), (720, "720p"), (480, "480p")]

    @ViewBuilder
    private var ruleSections: some View {
        if saved != nil {
            Section {
                Picker("Highest rating", selection: $rules.maxRating.or("")) {
                    ForEach(Self.ratings, id: \.0) { Text($0.1).tag($0.0) }
                    if let r = rules.maxRating, !Self.ratings.contains(where: { $0.0 == r }) { Text(r).tag(r) }
                }
                if !(rules.maxRating ?? "").isEmpty {
                    Toggle("Show titles with no rating", isOn: Binding(get: { rules.unrated == "allow" }, set: { rules.unrated = $0 ? "allow" : "block" }))
                }
                Picker("Highest quality", selection: $rules.maxHeight.or(0)) {
                    ForEach(Self.heights, id: \.0) { Text($0.1).tag($0.0) }
                    if let h = rules.maxHeight, !Self.heights.contains(where: { $0.0 == h }) { Text("\(h)p").tag(h) }
                }
                Toggle("Only on the home network", isOn: $rules.localOnly.or(false))
                LabeledContent("Allowed hours", value: (rules.allowedHours ?? [:]).isEmpty ? "Any time" : "Limited")
            } header: {
                Text("What they can watch")
            } footer: {
                Text("Titles above the rating are hidden from them. Ratings and quality don’t apply to Live TV. Allowed hours are set in the server console.")
            }
        } else if let rulesError {
            Section("What they can watch") { Text(rulesError).foregroundStyle(Color.wrenBad) }
        } else {
            Section("What they can watch") { WrenSpinner().frame(maxWidth: .infinity) }
        }
    }

    @ViewBuilder
    private var access: some View {
        if (user != nil && !isSelf) || canRemove {
            Section {
                if user != nil, !isSelf { Button("Sign out everywhere", role: .destructive) { confirming = .signOut } }
                if canRemove { Button(isLocal ? "Delete account" : "Remove access", role: .destructive) { confirming = .remove } }
            }
            .disabled(busy)
        }
    }

    private func loadRules() async {
        guard let user, !user.isAdmin else { return }
        do {
            let r = try await state.api?.rules(for: user.id).rules ?? ViewerRules()
            rules = r
            saved = r
        } catch is CancellationError {
        } catch {
            rulesError = error.localizedDescription
        }
    }

    /// Saves only what changed.
    private func save() {
        act(removed: false) {
            if canSetLibraries, ids != startIds { try await model.setLibraries(ids, for: person, state) }
            guard let user, let api = state.api else { return }
            let l = UserLimitsPatch(allowStreaming: allowStreaming, allowDownloads: allowDownloads, maxStreams: maxStreams, maxDownloads: maxDownloads)
            if l.allowStreaming != user.allowStreaming || l.allowDownloads != user.allowDownloads || l.maxStreams != user.maxStreams || l.maxDownloads != user.maxDownloads {
                try await api.setUserLimits(user.id, l)
            }
            if let saved, rules != saved { try await api.setRules(rules, for: user.id) }
        }
    }

    private func act(removed: Bool, _ work: @escaping () async throws -> Void) {
        busy = true
        error = nil
        Task {
            defer { busy = false }
            do {
                try await work()
                done(removed)
                dismiss()
            } catch {
                self.error = error.localizedDescription
                // Part of it may have gone through.
                await model.load(state)
            }
        }
    }
}

private extension Binding {
    /// A binding to an optional's value, with nil read as `standard`.
    func or<T: Sendable>(_ standard: T) -> Binding<T> where Value == T? {
        Binding<T>(get: { wrappedValue ?? standard }, set: { wrappedValue = $0 })
    }
}
