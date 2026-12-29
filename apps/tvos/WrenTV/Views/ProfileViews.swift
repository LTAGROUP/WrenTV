import SwiftUI

/// Everything about profiles, over the whole app: who's watching, the PIN,
/// adding and changing them, and setting up the first. For the remote.
struct ProfilePages: View {
    @Environment(AppState.self) private var state
    @Environment(Menus.self) private var menus
    let start: ProfilePage

    private enum Step: Hashable {
        case who, manage, edit, pick, name, others, news
        case pin(Profile, PINUse)
        /// Choosing one, for the profile being changed or for the main profile.
        case newPIN(main: Bool)
    }

    private enum PINUse: Hashable { case open, manage, add }

    @State private var steps: [Step] = []
    @State private var draft = ProfileDraft()
    /// Setting up a new account: a few steps rather than one page.
    @State private var setup = false
    @State private var busy = false
    @State private var error: String?

    /// The app is still asking who's watching, so there's nothing behind this.
    private var atDoor: Bool { state.profiles.waiting != nil }
    private var list: [Profile] { state.profiles.list }

    var body: some View {
        ZStack {
            Color.wrenBackground
            Glow(color: tint)
            page.id(steps.last).transition(.opacity)
        }
        .frame(width: 1920, height: 1080)
        .ignoresSafeArea()
        .foregroundStyle(Color.wrenCream)
        .animation(.wren(0.25), value: steps)
        .onAppear(perform: begin)
        .onExitCommand(perform: canGoBack ? { back() } : nil)
    }

    private func begin() {
        guard steps.isEmpty else { return }
        switch start {
        case .who: steps = [.who]
        case .manage: steps = [.manage]
        case .add: draft = ProfileDraft(); steps = [.edit]
        case .news: steps = [.news]
        case .setup: startSetup()
        case .edit(let id):
            guard let p = list.first(where: { $0.id == id }) else { return close() }
            draft = ProfileDraft(p)
            steps = [.edit]
        case .open(let id):
            guard let p = list.first(where: { $0.id == id }) else { return close() }
            steps = [.pin(p, .open)]
        }
    }

    private func startSetup() {
        guard let main = state.profiles.main else { return close() }
        setup = true
        draft = ProfileDraft(main)
        steps = [.name]
    }

    private var tint: Color {
        switch steps.last {
        case .pin(let p, _): ProfileFace.ground(p.avatar, p.color)
        case .edit, .pick, .name, .newPIN: ProfileFace.ground(draft.avatar, draft.color)
        default: (state.profile ?? list.first).map { ProfileFace.ground($0.avatar, $0.color) } ?? .wrenEmber
        }
    }

    // MARK: Moving about

    private var canGoBack: Bool {
        switch steps.last {
        // From here Back leaves the app, or there's nothing to go back to.
        case .who, .others, nil: false
        case .name: !atDoor
        default: true
        }
    }

    private func go(_ s: Step) { error = nil; steps.append(s) }

    private func back() {
        error = nil
        if steps.count > 1 { steps.removeLast() } else if atDoor { steps = [.who] } else { close() }
    }

    /// Back to the page of this kind, or where a saved profile leads.
    private func saved() {
        error = nil
        if let i = steps.lastIndex(where: { $0 == .manage || $0 == .others }) { steps = Array(steps[...i]) } else if atDoor { steps = [.who] } else { close() }
    }

    private func close() { state.profiles.page = nil }

    private func run(_ f: @escaping () async throws -> Void) {
        guard !busy else { return }
        busy = true
        error = nil
        Task {
            defer { busy = false }
            do { try await f() } catch { self.error = error.localizedDescription }
        }
    }

    private func open(_ p: Profile) {
        state.profiles.note = nil
        if p.hasPin { return go(.pin(p, .open)) }
        run {
            do { try await state.openProfile(p) } catch let e as WrenTVError where e.pinRequired {
                await state.refreshProfiles()
                go(.pin(list.first { $0.id == p.id } ?? p, .open))
            }
        }
    }

    /// Only the main profile changes the others, so it's opened first.
    private func asMain(_ use: PINUse) {
        guard atDoor else { return arrived(use) }
        guard let main = state.profiles.main else { return }
        if main.hasPin { return go(.pin(main, use)) }
        run {
            if !state.profiles.canManage { try await state.unlockMainProfile(pin: nil) }
            arrived(use)
        }
    }

    private func arrived(_ use: PINUse) {
        steps = steps.filter { if case .pin = $0 { false } else { true } }
        if use == .add { draft = ProfileDraft(); go(.edit) } else { go(.manage) }
    }

    // MARK: Pages

    @ViewBuilder private var page: some View {
        switch steps.last {
        case .who: who
        case .manage: manage
        case .edit: edit
        case .pick: MonsterPicker(draft: $draft, setup: setup && draft.main, busy: busy, error: error) { if setup, draft.main { saveSetup() } else { back() } }
        case .name: name
        case .others: others
        case .news: news
        case .pin(let p, let use):
            PINPad(face: ProfileDraft(p), title: "Hi, \(p.name)", hint: "Type your PIN", back: back, forgot: { forgot(p) }) { pin in
                if use == .open { try await state.openProfile(p, pin: pin) } else {
                    try await state.unlockMainProfile(pin: pin)
                    arrived(use)
                }
            }
        case .newPIN(let main):
            NewPIN(face: main ? state.profiles.main.map(ProfileDraft.init) ?? draft : draft, back: back) { pin in
                if main, let id = state.profiles.main?.id { try await state.saveProfile(id, ProfileChange(pin: pin)) } else { draft.pin = pin }
                back()
            }
        case nil: Color.clear
        }
    }

    private var who: some View {
        VStack(spacing: 0) {
            Image("Lockup").resizable().scaledToFit().frame(height: 56).accessibilityLabel("Wren TV").padding(.bottom, 56)
            BigTitle("Who’s watching?")
            if let note = state.profiles.note {
                Label(note, systemImage: "info.circle").font(.ui(28)).padding(.horizontal, 32).padding(.vertical, 18)
                    .background(.white.opacity(0.07), in: RoundedRectangle(cornerRadius: 24)).padding(.top, 28)
            }
            // The first of the faces has the remote, or whoever watched last here.
            FaceRow(profiles: list, start: lastHere, badge: { $0.hasPin ? "lock.fill" : nil }, detail: { $0.kids ? "Kids" : nil }, add: { asMain(.add) }, open: { open($0) })
            problem
            HStack(spacing: 24) {
                PillButton("Manage profiles", symbol: "pencil", height: 76) { asMain(.manage) }
                PillButton("Sign out", height: 76) { state.signOut() }
            }
            .padding(.top, 60).focusSection()
        }
        .disabled(busy)
    }

    private var lastHere: String? {
        let id = UserDefaults.standard.string(forKey: "lastProfile")
        return list.contains { $0.id == id } ? id : list.first?.id
    }

    private var manage: some View {
        VStack(spacing: 0) {
            BigTitle("Manage profiles", "Pick one to change it.")
            FaceRow(profiles: list, start: draft.id ?? list.first?.id, badge: { _ in "pencil" }, detail: { $0.main ? "Main profile" : $0.kids ? "Kids" : nil },
                    add: { draft = ProfileDraft(); go(.edit) }, open: { draft = ProfileDraft($0); go(.edit) })
            PillButton("Done", primary: true) { back() }.padding(.top, 60).focusSection()
        }
    }

    // MARK: A new account

    private var name: some View {
        VStack(spacing: 0) {
            Steps(step: 1)
            ProfileFace(avatar: draft.avatar, color: draft.color, name: draft.name, size: 300, blinks: true).padding(.bottom, 36)
            BigTitle("What should we call you?", "This is your profile. You can change it any time.")
            NameField(name: $draft.name, placeholder: "Your name").padding(.top, 44)
            PillButton("Continue", primary: true) { go(.pick) }.disabled(!draft.named).padding(.top, 32).focusSection()
        }
    }

    private func saveSetup() {
        run {
            try await state.saveProfile(draft.id, draft.change(others: false))
            go(.others)
        }
    }

    private var others: some View {
        VStack(spacing: 0) {
            Steps(step: 3)
            BigTitle("Does anyone else watch here?", "Give them a profile, so their shows and history stay out of yours.")
            FaceRow(profiles: list, start: nil, detail: { $0.kids ? "Kids" : nil }, addTitle: "Add someone",
                    add: { draft = ProfileDraft(); go(.edit) }, open: { draft = ProfileDraft($0); go(.edit) })
            PillButton(list.count > 1 ? "Start watching" : "Just me for now", primary: true, first: true) { run { try await state.enterWaitingProfile() } }
                .disabled(busy).padding(.top, 60).focusSection()
            problem
        }
    }

    private var news: some View {
        VStack(spacing: 0) {
            HStack(spacing: -36) {
                ProfileFace(avatar: "oogle", size: 200, blinks: true)
                ProfileFace(avatar: "chomp", size: 230, blinks: true).background(Circle().fill(Color.wrenBackground).padding(-10)).offset(y: -16).zIndex(1)
                ProfileFace(avatar: "derp", size: 200, blinks: true)
            }
            .padding(.bottom, 48)
            BigTitle("Everyone gets a profile", "Give each person their own history, watchlist and Simkl. Yours stays exactly as it is.")
            HStack(spacing: 28) {
                PillButton("Set up profiles", primary: true, first: true, action: startSetup)
                PillButton("Not now", action: close)
            }
            .padding(.top, 56)
        }
    }

    // MARK: Changing one

    private var edit: some View {
        let mainProfile = state.profiles.main, manages = state.profiles.canManage
        return HStack(alignment: .center, spacing: 110) {
            VStack(spacing: 24) {
                Press(name: draft.avatar == Monster.egg ? "Pick a monster" : "Change monster", first: true, action: { go(.pick) }) { on in
                    VStack(spacing: 24) {
                        ProfileFace(avatar: draft.avatar, color: draft.color, name: draft.name, size: 340, blinks: true)
                            .overlay(Circle().strokeBorder(Color.wrenCream, lineWidth: 8).padding(-16).opacity(on ? 1 : 0))
                            .overlay(alignment: .bottomTrailing) { FaceBadge(symbol: "pencil", size: 84) }
                        Text(draft.avatar == Monster.egg ? "Pick a monster" : "Change monster").font(.ui(32, .medium)).foregroundStyle(on ? Color.wrenCream : .wrenEmberText).padding(.top, 8)
                    }
                }
            }
            .frame(width: 440).focusSection()
            VStack(alignment: .leading, spacing: 0) {
                Text(draft.isNew ? "New profile" : "Edit profile").font(.heading(size: 60)).padding(.bottom, 30)
                VStack(alignment: .leading, spacing: 0) {
                    NameField(name: $draft.name, placeholder: draft.main ? "Your name" : "Their name").padding(12)
                    if manages, !draft.main {
                        ToggleRow(title: "Kids’ profile", detail: "Hides titles above a rating, unrated titles, Live TV and Settings", on: draft.kids) { draft.kids = $0 }
                        if draft.kids {
                            PickRow(title: "Highest rating", options: ProfileDraft.ratings(with: draft.rating), selection: draft.rating) { draft.rating = $0 }
                            if let m = mainProfile, !m.hasPin {
                                // A child could open the main profile.
                                ListRow(title: "Add a PIN to \(m.name)’s profile", detail: "It has none, so \(draft.named ? draft.trimmed : "they") could open it.",
                                        leading: { Image(systemName: "exclamationmark.triangle").font(.ui(32)).foregroundStyle(Color.wrenWarn) }, trailing: { Chevron(focused: $0) }) { go(.newPIN(main: true)) }
                            }
                        }
                    }
                    ToggleRow(title: "PIN", detail: draft.hasPIN ? "Asked for each time this profile opens" : "Anyone on this account can open this profile", on: draft.hasPIN) { on in
                        if on { go(.newPIN(main: false)) } else { draft.removePIN() }
                    }
                    if draft.hasPIN { ListRow(title: "Change PIN", leading: { EmptyView() }, trailing: { Chevron(focused: $0) }) { go(.newPIN(main: false)) } }
                }
                .padding(12)
                .background(Color.wrenPanel, in: RoundedRectangle(cornerRadius: 32, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 32, style: .continuous).strokeBorder(.white.opacity(0.06), lineWidth: 2))
                if draft.main { EditNote("This is the main profile. It adds and removes the others, and it’s the only one that can manage the server.") }
                else if draft.isNew { EditNote("Starts with an empty history, watchlist and settings.") }
                HStack(spacing: 24) {
                    PillButton(draft.isNew ? "Create" : "Save", primary: true, busy: busy, action: save).disabled(busy || !draft.named)
                    PillButton("Cancel", action: back)
                    if manages, !draft.main, !draft.isNew {
                        // At the far end: Down from the list lands on what's nearest its middle.
                        Spacer()
                        PillButton("Delete profile", danger: true, action: askDelete)
                    }
                }
                .padding(.top, 34).focusSection()
                problem
            }
            .frame(width: 1060)
        }
    }

    private func save() {
        run {
            let new = draft.isNew
            try await state.saveProfile(draft.id, draft.change(others: state.profiles.canManage && !draft.main))
            if !atDoor { state.say(new ? "\(draft.trimmed) is ready" : "Saved") }
            saved()
        }
    }

    // MARK: Questions

    private func askDelete() {
        guard let id = draft.id else { return }
        let who = draft.trimmed
        menus.confirm("Delete \(who)?", "\(who)’s history, watchlist, settings and Simkl link are deleted. This can’t be undone.", "Delete", danger: true) {
            run {
                try await state.deleteProfile(id)
                if !atDoor { state.say("\(who) was deleted") }
                saved()
            }
        }
    }

    private func forgot(_ p: Profile) {
        if p.main { return menus.panel(width: 1000) { ForgotMainPIN() } }
        let main = state.profiles.main?.name ?? "The main profile"
        menus.panel(width: 1000) {
            VStack(alignment: .leading, spacing: 26) {
                Text("Forgot the PIN?").font(.heading(size: 46))
                Text("\(main) can remove it: open \(main)’s profile, then Manage profiles, then \(p.name).").font(.ui(31)).foregroundStyle(Color.wrenMuted)
                PillButton("OK", primary: true, first: true) { menus.close() }.padding(.top, 20)
            }
        }
    }

    @ViewBuilder private var problem: some View {
        if let error { Text(error).font(.ui(28)).foregroundStyle(Color.wrenBad).multilineTextAlignment(.center).padding(.top, 24) }
    }
}

// MARK: The PIN

/// Four numbers with the remote: two rows, so none is far.
private struct PINPad: View {
    let face: ProfileDraft
    let title: String
    /// What went wrong just before this one.
    var problem: String?
    let hint: String
    let back: () -> Void
    var forgot: (() -> Void)?
    /// Does what the PIN is for.
    let done: (String) async throws -> Void

    @State private var typed = ""
    @State private var wrong: String?
    @State private var shake = 0
    @State private var busy = false
    @State private var wait = 0

    var body: some View {
        let bad = wrong != nil || wait > 0 || (problem != nil && typed.isEmpty)
        VStack(spacing: 0) {
            ProfileFace(avatar: face.avatar, color: face.color, name: face.name, size: 230, blinks: true).padding(.bottom, 32)
            BigTitle(title)
            HStack(spacing: 40) {
                ForEach(0..<4, id: \.self) { i in
                    Circle().fill(i < typed.count ? Color.wrenCream : .clear)
                        .overlay(Circle().strokeBorder(Color.wrenCream.opacity(i < typed.count ? 0 : 0.45), lineWidth: 4)).frame(width: 32, height: 32)
                }
            }
            .modifier(Shake(turns: CGFloat(shake)))
            .padding(.top, 44).padding(.bottom, 24)
            .accessibilityElement().accessibilityLabel("\(typed.count) of 4 numbers typed")
            Text(wait > 0 ? "Too many tries. Wait \(wait) second\(wait == 1 ? "" : "s")." : wrong ?? (typed.isEmpty ? problem : nil) ?? hint)
                .font(.ui(30).monospacedDigit()).foregroundStyle(bad ? Color.wrenBad : .wrenMuted).frame(height: 44)
            VStack(spacing: 24) {
                HStack(spacing: 24) { ForEach([1, 2, 3, 4, 5], id: \.self) { number($0) } }
                HStack(spacing: 24) { ForEach([6, 7, 8, 9, 0], id: \.self) { number($0) } }
            }
            .padding(.top, 34).focusSection()
            HStack(spacing: 24) {
                PillButton("Delete", symbol: "delete.left", height: 72) { typed = String(typed.dropLast()) }
                if let forgot { PillButton("Forgot PIN?", height: 72, action: forgot) }
                PillButton("Cancel", height: 72, action: back)
            }
            .padding(.top, 44).focusSection()
        }
        .task(id: wait > 0) {
            while wait > 0, !Task.isCancelled {
                try? await Task.sleep(for: .seconds(1))
                if !Task.isCancelled { wait -= 1 }
            }
        }
    }

    // Kept pressable while a PIN is checked, so the remote stays where it is.
    private func number(_ n: Int) -> some View {
        Press(grow: 1.1, name: "\(n)", first: n == 1, action: { press(n) }) { on in
            Text("\(n)").font(.heading(size: 46)).foregroundStyle(on ? Color.wrenInk : .wrenCream)
                .frame(width: 116, height: 116).background(on ? Color.wrenCream : .wrenCream.opacity(0.1), in: Circle())
                .opacity(busy || wait > 0 ? 0.5 : 1)
        }
    }

    private func press(_ n: Int) {
        guard typed.count < 4, !busy, wait == 0 else { return }
        wrong = nil
        typed += "\(n)"
        guard typed.count == 4 else { return }
        busy = true
        Task {
            defer { busy = false }
            do { try await done(typed) } catch let e as WrenTVError where e.pinRequired {
                wait = e.retryAfter ?? 0
                fail("That’s not it. Try again.")
            } catch { fail(error.localizedDescription) }
        }
    }

    private func fail(_ why: String) {
        wrong = why
        typed = ""
        withAnimation(.linear(duration: 0.4)) { shake += 1 }
    }
}

/// Asked for twice, so a slip doesn't lock anyone out.
private struct NewPIN: View {
    let face: ProfileDraft
    let back: () -> Void
    let done: (String) async throws -> Void
    @State private var first: String?
    @State private var mismatch = false

    var body: some View {
        PINPad(face: face, title: first == nil ? "Choose a PIN" : "Type it again", problem: mismatch ? "Those didn’t match. Start again." : nil,
               hint: first == nil ? "4 numbers. You’ll need it to open this profile." : "So we know it’s right",
               back: { if first == nil { back() } else { first = nil } }) { pin in
            guard let was = first else { mismatch = false; first = pin; return }
            guard pin == was else { mismatch = true; first = nil; return }
            try await done(pin)
        }
        // A pad of its own each time, with nothing typed.
        .id(first)
    }
}

private struct Shake: GeometryEffect {
    var turns: CGFloat
    var animatableData: CGFloat { get { turns } set { turns = newValue } }
    func effectValue(size: CGSize) -> ProjectionTransform { ProjectionTransform(CGAffineTransform(translationX: 22 * sin(turns * .pi * 4), y: 0)) }
}

/// The main profile's PIN is anyone's to remove who can sign in again.
private struct ForgotMainPIN: View {
    @Environment(AppState.self) private var state
    @Environment(Menus.self) private var menus
    @State private var password = ""
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 26) {
            Text("Forgot the PIN?").font(.heading(size: 46))
            Text("Type the \(state.account != nil ? "Wren TV account’s" : "account’s") password to remove it.").font(.ui(31)).foregroundStyle(Color.wrenMuted)
            SecureField("Password", text: $password).textContentType(.password).onSubmit(go)
            if let error { Text(error).font(.ui(28)).foregroundStyle(Color.wrenBad) }
            HStack(spacing: 28) {
                PillButton("Remove PIN", primary: true, busy: busy, action: go).disabled(password.isEmpty || busy)
                PillButton("Cancel") { menus.close() }
            }
            .padding(.top, 14)
        }
    }

    private func go() {
        guard !password.isEmpty, !busy else { return }
        busy = true
        error = nil
        Task {
            defer { busy = false }
            do {
                try await state.resetMainPIN(password: password)
                menus.close()
            } catch { self.error = error.localizedDescription }
        }
    }
}

// MARK: Picking a monster

private struct MonsterPicker: View {
    @Environment(AppState.self) private var state
    @Binding var draft: ProfileDraft
    let setup: Bool
    let busy: Bool
    let error: String?
    let done: () -> Void

    private enum Hatch { case none, shaking, open }
    @State private var hatch = Hatch.none
    @State private var tilt = 0.0
    @State private var bounce: CGFloat = 1
    @State private var fly = false

    private static let hues = [("#E04A2A", "orange"), ("#FFC145", "yellow"), ("#35A862", "green"), ("#12AFA2", "teal"), ("#3B79F7", "blue"),
                               ("#6B4BD8", "purple"), ("#DB2F8D", "pink"), ("#33204F", "plum")]

    var body: some View {
        VStack(spacing: 0) {
            if setup { Steps(step: 2) }
            Text(setup ? "Pick a monster, \(draft.trimmed)" : "Pick a monster").font(.heading(size: 64)).padding(.bottom, 30)
            HStack(alignment: .top, spacing: 80) {
                VStack(spacing: 24) {
                    stage
                    PillButton(doneTitle, primary: true, busy: busy, action: done)
                    PillButton("Surprise me", symbol: "dice", action: surprise)
                }
                .frame(width: 520).focusSection()
                ScrollView { grid.padding(.horizontal, 30).padding(.vertical, 30) }
                    .scrollIndicators(.hidden).frame(width: 1130, height: setup ? 780 : 860).focusSection()
            }
        }
        .padding(.top, 60).frame(maxHeight: .infinity, alignment: .top)
        .disabled(busy)
    }

    private var doneTitle: String {
        if draft.avatar == Monster.egg { return setup ? "Stay an egg" : "Keep the egg" }
        return setup ? "Continue" : "Use \(Monster.named(draft.avatar)?.name ?? "it")"
    }

    private var stage: some View {
        let m = Monster.named(draft.avatar), size: CGFloat = 340
        return VStack(spacing: 0) {
            ZStack {
                ProfileFace(avatar: hatch == .shaking ? Monster.egg : draft.avatar, color: hatch == .shaking ? nil : draft.color, name: draft.name, size: size, blinks: true)
                    .rotationEffect(.degrees(tilt), anchor: .bottom).scaleEffect(bounce)
                if hatch == .open {
                    ForEach(0..<12, id: \.self) { i in
                        let a = Double(i) * .pi / 6
                        RoundedRectangle(cornerRadius: 6).fill(Color(red: 1, green: 0.945, blue: 0.847)).frame(width: 30, height: 30)
                            .rotationEffect(.degrees(fly ? Double(i) * 70 : 20))
                            .offset(x: fly ? cos(a) * size * 0.85 : 0, y: fly ? sin(a) * size * 0.85 : 0).opacity(fly ? 0 : 1)
                    }
                }
            }
            Text(draft.avatar == Monster.egg ? "An egg" : m?.name ?? "").font(.heading(size: 48)).padding(.top, 20)
            Text(m?.line ?? " ").font(.ui(29)).foregroundStyle(Color.wrenMuted).multilineTextAlignment(.center)
            HStack(spacing: 6) {
                swatch(nil, m?.color, "Its own color")
                ForEach(Self.hues.filter { $0.0 != m?.color }.prefix(6), id: \.0) { swatch($0.0, $0.0, "Color \($0.1)") }
            }
            .padding(.vertical, 14).focusSection()
            if let error { Text(error).font(.ui(28)).foregroundStyle(Color.wrenBad) }
        }
    }

    private func swatch(_ value: String?, _ shown: String?, _ name: String) -> some View {
        let chosen = draft.color == value
        return Press(grow: 1.15, name: name, action: { withAnimation(.wren(0.2)) { draft.color = value } }) { on in
            Circle().fill(shown.flatMap { Color(hex: $0) } ?? .wrenEmber).frame(width: 46, height: 46)
                .overlay(Circle().strokeBorder(Color.wrenCream, lineWidth: on ? 6 : 4).padding(-9).opacity(on ? 1 : chosen ? 0.55 : 0))
                .frame(width: 66, height: 70)
        }
        .accessibilityAddTraits(chosen ? .isSelected : [])
    }

    private var grid: some View {
        let used = Dictionary(state.profiles.list.filter { $0.id != draft.id && $0.avatar != Monster.egg }.map { ($0.avatar, $0.name) }) { a, _ in a }
        return LazyVGrid(columns: Array(repeating: GridItem(.fixed(180), spacing: 36), count: 5), spacing: 36) {
            ForEach(Monster.all) { x in
                let chosen = x.id == draft.avatar
                // Pressing the one already picked takes it.
                Press(grow: 1.08, name: x.id == Monster.egg ? "Egg" : x.name, first: chosen, action: { if chosen { done() } else { choose(x.id) } }) { on in
                    ProfileFace(avatar: x.id, size: 172)
                        .overlay(Circle().strokeBorder(on ? Color.wrenCream : .wrenEmber, lineWidth: 6).padding(-11).opacity(on || chosen ? 1 : 0))
                        .overlay(alignment: .bottom) {
                            if let who = used[x.id] {
                                Text(who.split(separator: " ").first.map(String.init) ?? who).font(.ui(22, .semibold)).foregroundStyle(Color.wrenMuted).lineLimit(1)
                                    .padding(.horizontal, 16).padding(.vertical, 3).background(Color.wrenRaisedHigh, in: Capsule()).offset(y: 8)
                            }
                        }
                }
                .accessibilityValue(used[x.id].map { "\($0) has it" } ?? "")
                .accessibilityAddTraits(chosen ? .isSelected : [])
            }
        }
    }

    private func surprise() {
        let taken = Set(state.profiles.list.map(\.avatar)).union([Monster.egg, draft.avatar])
        if let x = Monster.all.filter({ !taken.contains($0.id) }).randomElement() ?? Monster.all.randomElement() { choose(x.id) }
    }

    /// The first one hatches out of the egg.
    private func choose(_ id: String) {
        guard hatch != .shaking, id != draft.avatar else { return }
        let egg = draft.avatar == Monster.egg
        draft.avatar = id
        draft.color = nil
        guard !UIAccessibility.isReduceMotionEnabled else { return }
        guard egg else { return pop(from: 0.86) }
        hatch = .shaking
        Task {
            for a in [-9.0, 9, -9, 9, 0] {
                withAnimation(.easeInOut(duration: 0.13)) { tilt = a }
                try? await Task.sleep(for: .milliseconds(135))
            }
            fly = false
            hatch = .open
            pop(from: 0.55)
            try? await Task.sleep(for: .milliseconds(20))
            withAnimation(.timingCurve(0.1, 0.7, 0.4, 1, duration: 0.8)) { fly = true }
            try? await Task.sleep(for: .milliseconds(850))
            if hatch == .open { hatch = .none }
        }
    }

    private func pop(from: CGFloat) {
        bounce = from
        withAnimation(.spring(duration: 0.45, bounce: 0.45)) { bounce = 1 }
    }
}

// MARK: Parts

/// Where setting up is: three steps.
private struct Steps: View {
    let step: Int
    var body: some View {
        HStack(spacing: 14) { ForEach(1..<4) { i in Capsule().fill(i <= step ? Color.wrenEmber : .white.opacity(0.19)).frame(width: 60, height: 8) } }
            .padding(.bottom, 44).accessibilityElement().accessibilityLabel("Step \(step) of 3")
    }
}

private struct BigTitle: View {
    let text: String
    let lead: String?
    init(_ text: String, _ lead: String? = nil) { self.text = text; self.lead = lead }

    var body: some View {
        VStack(spacing: 14) {
            Text(text).font(.heading(size: 76)).accessibilityAddTraits(.isHeader)
            if let lead { Text(lead).font(.ui(32)).foregroundStyle(Color.wrenMuted).frame(maxWidth: 1100) }
        }
        .multilineTextAlignment(.center)
    }
}

private struct NameField: View {
    @Binding var name: String
    let placeholder: String

    var body: some View {
        TextField(placeholder, text: $name).autocorrectionDisabled().textInputAutocapitalization(.words).frame(maxWidth: 800)
            .onChange(of: name) { _, new in if new.count > 24 { name = String(new.prefix(24)) } }
    }
}

private struct EditNote: View {
    let text: String
    init(_ text: String) { self.text = text }
    var body: some View { Text(text).font(.ui(27)).foregroundStyle(Color.wrenMuted).padding(.horizontal, 12).padding(.top, 22) }
}

/// Everyone's faces in rows, and one to add someone.
private struct FaceRow: View {
    let profiles: [Profile]
    /// Whose face has the remote as the page opens.
    let start: String?
    var badge: (Profile) -> String? = { _ in nil }
    var detail: (Profile) -> String? = { _ in nil }
    var addTitle = "Add profile"
    let add: () -> Void
    let open: (Profile) -> Void

    var body: some View {
        // Six fit across; more go on another row.
        let many = profiles.count > 4, size: CGFloat = profiles.count > 5 ? 200 : many ? 226 : 270
        let cells: [Profile?] = profiles.map { $0 } + [nil]
        let across = many ? 6 : cells.count
        VStack(spacing: 40) {
            ForEach(Array(stride(from: 0, to: cells.count, by: across)), id: \.self) { r in
                HStack(alignment: .top, spacing: many ? 56 : 64) {
                    ForEach(r..<min(r + across, cells.count), id: \.self) { i in
                        if let p = cells[i] {
                            cell(p.name, detail(p), size, first: p.id == start, hint: p.hasPin ? ", has a PIN" : "", badge: badge(p)) {
                                ProfileFace(p, size: size, blinks: true)
                            } action: { open(p) }
                        } else {
                            cell(addTitle, nil, size, first: false, hint: "") { AddFace(size: size) } action: { add() }
                        }
                    }
                }
                .focusSection()
            }
        }
        .padding(.top, 76)
    }

    private func cell(_ name: String, _ detail: String?, _ size: CGFloat, first: Bool, hint: String, badge: String? = nil, @ViewBuilder face: @escaping () -> some View, action: @escaping () -> Void) -> some View {
        Press(grow: 1.08, name: name + hint, first: first, action: action) { on in
            VStack(spacing: 26) {
                face().overlay(Circle().strokeBorder(Color.wrenCream, lineWidth: 8).padding(-14).opacity(on ? 1 : 0))
                    .overlay(alignment: .bottomTrailing) { if let badge { FaceBadge(symbol: badge, size: size * 0.27) } }
                VStack(spacing: 2) {
                    Text(name).font(.ui(34, .semibold)).foregroundStyle(on ? Color.wrenCream : .wrenCream.opacity(0.8)).lineLimit(1)
                    if let detail { Text(detail).font(.ui(27)).foregroundStyle(Color.wrenMuted).lineLimit(1) }
                }
            }
            .frame(width: size)
        }
    }
}

private struct Glow: View {
    let color: Color
    var body: some View {
        RadialGradient(colors: [color.opacity(0.3), .clear], center: UnitPoint(x: 0.5, y: -0.05), startRadius: 0, endRadius: 1340)
            .animation(.easeOut(duration: 0.4), value: color)
    }
}

/// Said while someone's pages load.
private struct ProfileGreeting: View {
    let profile: Profile

    var body: some View {
        ZStack {
            Color.wrenBackground
            Glow(color: ProfileFace.ground(profile.avatar, profile.color))
            VStack(spacing: 40) {
                ProfileFace(profile, size: 380)
                Text("Hi, \(profile.name)").font(.heading(size: 72)).foregroundStyle(Color.wrenCream)
            }
        }
        .ignoresSafeArea()
        .accessibilityElement(children: .combine)
    }
}

/// The pages about profiles over whatever the app is showing.
struct ProfileLayer: View {
    @Environment(AppState.self) private var state

    var body: some View {
        ZStack {
            if let page = state.profiles.page { ProfilePages(start: page).id(page).transition(.opacity) }
            if let p = state.profiles.greeting { ProfileGreeting(profile: p).transition(.opacity) }
        }
        .animation(.easeOut(duration: 0.25), value: state.profiles.page)
        .animation(.easeOut(duration: 0.3), value: state.profiles.greeting)
        .menuHost()
    }
}
