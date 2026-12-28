import SwiftUI

/// Everything about profiles, over the whole app: who's watching, the PIN,
/// adding and changing them, and setting up the first. The same on iPhone,
/// iPad and Mac.
struct ProfilePages: View {
    @Environment(AppState.self) private var state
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
    @State private var card: Card?

    private enum Card: Hashable { case delete, forgot(Profile) }

    /// The app is still asking who's watching, so there's nothing behind this.
    private var atDoor: Bool { state.profiles.waiting != nil }
    private var list: [Profile] { state.profiles.list }

    var body: some View {
        ZStack {
            if steps.last == .news { news } else {
                Color.wrenBackground.ignoresSafeArea()
                Glow(color: tint)
                page.id(steps.last).transition(.opacity)
            }
            if let card { overCard(card).transition(.opacity) }
        }
        .foregroundStyle(Color.wrenCream)
        .animation(.wren(0.25), value: steps)
        .animation(.wren(0.2), value: card)
        .onAppear(perform: begin)
        .background {
            // Escape goes back wherever Back is shown.
            if card == nil, canGoBack { Button("", action: back).keyboardShortcut(.cancelAction).hidden() }
        }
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
        case .who, .name, .others, nil: false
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

    @ViewBuilder
    private var page: some View {
        switch steps.last {
        case .who: who
        case .manage: manage
        case .edit: edit
        case .pick: MonsterPicker(draft: $draft, setup: setup && draft.main, busy: busy, error: error, back: back) {
            if setup, draft.main { saveSetup() } else { back() }
        }
        case .name: name
        case .others: others
        case .pin(let p, let use):
            PINPad(face: ProfileDraft(p), title: "Hi, \(p.name)", hint: "Type your PIN", back: back, forgot: { card = .forgot(p) }) { pin in
                if use == .open { try await state.openProfile(p, pin: pin) } else {
                    try await state.unlockMainProfile(pin: pin)
                    arrived(use)
                }
                return nil
            }
        case .newPIN(let main): newPIN(main)
        case .news, nil: Color.clear
        }
    }

    private var who: some View {
        ProfileScreen { m in
            Image("Lockup").resizable().scaledToFit().frame(height: 28).accessibilityLabel("Wren TV").padding(.bottom, m.compact ? 24 : 40)
            BigTitle("Who’s watching?", m)
            if let note = state.profiles.note {
                Label(note, systemImage: "info.circle").font(ProfileFont.small)
                    .padding(.horizontal, 16).padding(.vertical, 11)
                    .background(.white.opacity(0.07), in: RoundedRectangle(cornerRadius: 14))
                    .padding(.top, 20)
            }
            FaceGrid(profiles: list, m: m, badge: { $0.hasPin ? "lock.fill" : nil }, detail: { $0.kids ? "Kids" : nil }, add: { asMain(.add) }, open: { open($0) })
            Button { asMain(.manage) } label: { Label("Manage profiles", systemImage: "pencil") }
                .buttonStyle(.glassCapsule).padding(.top, m.compact ? 28 : 44)
            problem
            Button("Sign out") { state.signOut() }.buttonStyle(ProfileLink(color: .wrenMuted)).padding(.top, 6)
        }
        .disabled(busy)
    }

    private var manage: some View {
        #if os(macOS)
        let start: (() -> Void)? = { back() }, done: (String, () -> Void)? = nil
        #else
        let start: (() -> Void)? = atDoor ? nil : { back() }, done: (String, () -> Void)? = ("Done", { back() })
        #endif
        return ProfileScreen(back: start, action: done) { m in
            BigTitle("Manage profiles", m, "Pick one to change it.")
            FaceGrid(profiles: list, m: m, badge: { _ in "pencil" }, detail: { $0.main ? "Main profile" : $0.kids ? "Kids" : nil },
                     add: { draft = ProfileDraft(); go(.edit) }, open: { draft = ProfileDraft($0); go(.edit) })
        }
    }

    // MARK: A new account

    private var name: some View {
        ProfileScreen(step: 1) { m in
            ProfileFace(avatar: draft.avatar, color: draft.color, name: draft.name, size: m.compact ? 148 : 170, blinks: true).padding(.bottom, 22)
            BigTitle("What should we call you?", m, "This is your profile. You can change it any time.")
            BigField("Your name", text: $draft.name) { if draft.named { go(.pick) } }.padding(.top, 28)
            Button("Continue") { go(.pick) }.buttonStyle(WideButton()).keyboardShortcut(.defaultAction)
                .disabled(!draft.named).padding(.top, 14)
        }
    }

    private func saveSetup() {
        run {
            try await state.saveProfile(draft.id, draft.change(others: false))
            go(.others)
        }
    }

    private var others: some View {
        ProfileScreen(step: 3) { m in
            BigTitle("Does anyone else watch here?", m, "Give them a profile, so their shows and history stay out of yours.")
            FaceGrid(profiles: list, m: m, detail: { $0.kids ? "Kids" : nil }, addTitle: "Add someone",
                     add: { draft = ProfileDraft(); go(.edit) }, open: { draft = ProfileDraft($0); go(.edit) })
            Button(list.count > 1 ? "Start watching" : "Just me for now") { run { try await state.enterWaitingProfile() } }
                .buttonStyle(WideButton()).disabled(busy).padding(.top, 40)
            problem
        }
    }

    private var news: some View {
        ProfileCard(title: "Everyone gets a profile", close: close) {
            HStack(spacing: -18) {
                ProfileFace(avatar: "oogle", size: 86, blinks: true)
                ProfileFace(avatar: "chomp", size: 98, blinks: true).background(Circle().fill(Color.wrenRaised).padding(-5)).offset(y: -8).zIndex(1)
                ProfileFace(avatar: "derp", size: 86, blinks: true)
            }
            .padding(.vertical, 8)
            CardNote("Give each person their own history, watchlist and Simkl. Yours stays exactly as it is.")
            HStack(spacing: 10) {
                Button("Not now", action: close).buttonStyle(.glassCapsule)
                Button("Set up profiles", action: startSetup).buttonStyle(.primaryCapsule).keyboardShortcut(.defaultAction)
            }
        }
    }

    // MARK: Changing one

    private var edit: some View {
        let mainProfile = state.profiles.main
        let manages = state.profiles.canManage
        return ProfileScreen(back: back, title: draft.isNew ? "New profile" : "Edit profile", action: (draft.isNew ? "Create" : "Save", save), waiting: busy || !draft.named) { m in
            VStack(spacing: 14) {
                Button { go(.pick) } label: {
                    VStack(spacing: 8) {
                        ProfileFace(avatar: draft.avatar, color: draft.color, name: draft.name, size: 128, blinks: true)
                            .overlay(alignment: .bottomTrailing) { FaceBadge(symbol: "pencil", size: 36) }
                        Text(draft.avatar == Monster.egg ? "Pick a monster" : "Change monster").font(ProfileFont.body.weight(.medium)).foregroundStyle(Color.wrenEmberText)
                            .frame(minHeight: 34)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(FacePress())
                .padding(.bottom, 6)
                problem
                ProfileBox {
                    ProfileRow("Name") {
                        TextField("Name", text: $draft.name, prompt: Text("Their name").foregroundStyle(Color.wrenMuted))
                            .textFieldStyle(.plain).font(ProfileFont.body.weight(.medium)).multilineTextAlignment(.trailing)
                            .nameField($draft.name)
                            .frame(maxWidth: 230, minHeight: 34)
                    }
                    if manages, !draft.main {
                        ProfileRow("Kids’ profile", "Hides titles above a rating, unrated titles, Live TV and Settings") {
                            Toggle("Kids’ profile", isOn: $draft.kids.animation(.wren(0.2))).labelsHidden().profileSwitch()
                        }
                        if draft.kids {
                            ProfileRow("Highest rating") {
                                Picker("Highest rating", selection: $draft.rating) {
                                    ForEach(ProfileDraft.ratings(with: draft.rating), id: \.0) { Text($0.1).tag($0.0) }
                                }
                                .labelsHidden().pickerStyle(.menu).tint(Color.wrenCream).fixedSize()
                            }
                            if let mainProfile, !mainProfile.hasPin { unlocked(mainProfile) }
                        }
                    }
                }
                ProfileBox {
                    ProfileRow("PIN", draft.hasPIN ? "Asked for each time this profile opens" : "Anyone on this account can open this profile") {
                        Toggle("PIN", isOn: Binding(get: { draft.hasPIN }, set: { $0 ? go(.newPIN(main: false)) : draft.removePIN() }))
                            .labelsHidden().profileSwitch()
                    }
                    if draft.hasPIN {
                        Button { go(.newPIN(main: false)) } label: { ProfileRow("Change PIN") { Chevron() }.contentShape(Rectangle()) }.buttonStyle(.plain)
                    }
                }
                if draft.main {
                    EditNote("This is the main profile. It adds and removes the others, and it’s the only one that can manage the server.")
                } else if draft.isNew {
                    EditNote("Starts with an empty history, watchlist and settings.")
                } else if manages {
                    ProfileBox {
                        Button { card = .delete } label: {
                            Label("Delete profile", systemImage: "trash").font(ProfileFont.body.weight(.semibold)).foregroundStyle(Color.wrenBad)
                                .frame(maxWidth: .infinity, minHeight: 52, alignment: .leading).contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            .frame(maxWidth: 620)
        }
    }

    /// A child could open the main profile.
    private func unlocked(_ main: Profile) -> some View {
        HStack(spacing: 13) {
            Image(systemName: "exclamationmark.triangle")
            Text("\(main.name)’s profile has no PIN, so \(draft.named ? draft.trimmed : "they") could open it.").font(ProfileFont.small)
                .fixedSize(horizontal: false, vertical: true).frame(maxWidth: .infinity, alignment: .leading)
            Button("Add PIN") { go(.newPIN(main: true)) }.buttonStyle(.plain).font(ProfileFont.small.weight(.semibold)).foregroundStyle(Color.wrenCream)
        }
        .foregroundStyle(Color.wrenWarn)
        .padding(.vertical, 12)
    }

    private func save() {
        run {
            let new = draft.isNew
            try await state.saveProfile(draft.id, draft.change(others: state.profiles.canManage && !draft.main))
            if !atDoor { state.say(new ? "\(draft.trimmed) is ready" : "Saved") }
            saved()
        }
    }

    private func newPIN(_ main: Bool) -> some View {
        let whose = main ? state.profiles.main.map(ProfileDraft.init) ?? draft : draft
        return NewPIN(face: whose, back: back) { pin in
            if main, let id = state.profiles.main?.id { try await state.saveProfile(id, ProfileChange(pin: pin)) } else { draft.pin = pin }
            back()
        }
    }

    // MARK: Questions

    @ViewBuilder
    private func overCard(_ c: Card) -> some View {
        switch c {
        case .delete:
            ProfileCard(title: "Delete \(draft.trimmed)?", close: { card = nil }) {
                ProfileFace(avatar: draft.avatar, color: draft.color, name: draft.name, size: 86)
                CardNote("\(draft.trimmed)’s history, watchlist, settings and Simkl link are deleted. This can’t be undone.")
                problem
                HStack(spacing: 10) {
                    Button("Cancel") { card = nil }.buttonStyle(.glassCapsule).keyboardShortcut(.cancelAction)
                    Button("Delete", role: .destructive) {
                        guard let id = draft.id else { return }
                        run {
                            try await state.deleteProfile(id)
                            card = nil
                            if !atDoor { state.say("\(draft.trimmed) was deleted") }
                            saved()
                        }
                    }
                    .buttonStyle(.glassCapsule).tint(.wrenBad)
                }
                .disabled(busy)
            }
        case .forgot(let p):
            if p.main { ForgotMainPIN(close: { card = nil }) } else {
                ProfileCard(title: "Forgot the PIN?", close: { card = nil }) {
                    let main = state.profiles.main?.name ?? "The main profile"
                    CardNote("\(main) can remove it: open \(main)’s profile, then Manage profiles, then \(p.name).")
                    Button("OK") { card = nil }.buttonStyle(.primaryCapsule).keyboardShortcut(.defaultAction)
                }
            }
        }
    }

    @ViewBuilder
    private var problem: some View {
        if let error { Text(error).font(ProfileFont.small).foregroundStyle(Color.wrenBad).multilineTextAlignment(.center).padding(.top, 10) }
    }
}

/// A profile as it's being changed.
struct ProfileDraft: Hashable {
    var id: String?
    var name = ""
    var avatar = Monster.egg
    var color: String?
    var main = false
    var kids = false
    var rating = "TV-PG"
    private var hadPIN = false
    /// A new PIN, or "" to take it away.
    var pin: String?

    init() {}
    init(_ p: Profile) {
        id = p.id
        name = p.name
        avatar = p.avatar
        color = p.color.flatMap { $0.isEmpty ? nil : $0 }
        main = p.main
        kids = p.kids
        rating = p.kidsRating ?? rating
        hadPIN = p.hasPin
    }

    var isNew: Bool { id == nil }
    var trimmed: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }
    var named: Bool { !trimmed.isEmpty }
    var hasPIN: Bool { pin.map { !$0.isEmpty } ?? hadPIN }
    mutating func removePIN() { pin = hadPIN ? "" : nil }

    /// `others` when the kids settings may be sent: only the main profile's to change.
    func change(others: Bool) -> ProfileChange {
        ProfileChange(name: trimmed, avatar: avatar, color: color ?? "", kids: others ? kids : nil, kidsRating: others && kids ? rating : nil, pin: pin)
    }

    /// The server goes by age, so films and shows share each of these.
    static func ratings(with now: String) -> [(String, String)] {
        let usual = [("TV-G", "G and TV-G"), ("TV-Y7", "TV-Y7"), ("TV-PG", "PG and TV-PG"), ("PG-13", "PG-13"), ("TV-14", "TV-14")]
        return usual.contains { $0.0 == now } ? usual : usual + [(now, now)]
    }
}

// MARK: The PIN

/// Four numbers, by touch, pointer or keyboard.
private struct PINPad: View {
    @Environment(\.accessibilityReduceMotion) private var still
    let face: ProfileDraft
    let title: String
    /// What went wrong just before this one.
    var problem: String?
    let hint: String
    let back: () -> Void
    var forgot: (() -> Void)?
    /// Does what the PIN is for, or says what's wrong with it.
    let done: (String) async throws -> String?

    @State private var typed = ""
    @State private var wrong: String?
    @State private var shake = 0
    @State private var busy = false
    @State private var wait = 0
    @FocusState private var focused: Bool

    var body: some View {
        ProfileScreen(back: back) { m in
            let key: CGFloat = m.compact && m.height > 700 ? 76 : 64
            ProfileFace(avatar: face.avatar, color: face.color, name: face.name, size: m.height > 700 ? 104 : 84, blinks: true).padding(.bottom, 18)
            BigTitle(title, m)
            HStack(spacing: 20) {
                ForEach(0..<4, id: \.self) { i in
                    Circle().fill(i < typed.count ? Color.wrenCream : .clear)
                        .overlay(Circle().strokeBorder(Color.wrenCream.opacity(i < typed.count ? 0 : 0.45), lineWidth: 2)).frame(width: 16, height: 16)
                }
            }
            .modifier(Shake(turns: CGFloat(shake)))
            .padding(.top, 24).padding(.bottom, 10)
            .accessibilityElement().accessibilityLabel("\(typed.count) of 4 numbers typed")
            Text(wait > 0 ? "Too many tries. Wait \(wait) second\(wait == 1 ? "" : "s")." : wrong ?? (typed.isEmpty ? problem : nil) ?? hint).font(ProfileFont.small.monospacedDigit())
                .foregroundStyle(wrong != nil || wait > 0 || (problem != nil && typed.isEmpty) ? Color.wrenBad : .wrenMuted).multilineTextAlignment(.center).frame(minHeight: 24)
            LazyVGrid(columns: Array(repeating: GridItem(.fixed(key), spacing: 22), count: 3), spacing: 12) {
                ForEach(1..<10, id: \.self) { n in number(n, key) }
                Button("Cancel", action: back).buttonStyle(KeyStyle(size: key, plain: true))
                number(0, key)
                Button("Delete") { typed = String(typed.dropLast()) }.buttonStyle(KeyStyle(size: key, plain: true))
            }
            .disabled(busy || wait > 0)
            .padding(.top, 14)
            if let forgot { Button("Forgot PIN?", action: forgot).buttonStyle(ProfileLink()).padding(.top, 10) }
        }
        .focusable().focusEffectDisabled().focused($focused)
        .onKeyPress(characters: .decimalDigits) { k in press(k.characters); return .handled }
        .onKeyPress(.delete) { typed = String(typed.dropLast()); return .handled }
        .onAppear { focused = true }
        .task(id: wait > 0) {
            while wait > 0, !Task.isCancelled {
                try? await Task.sleep(for: .seconds(1))
                if !Task.isCancelled { wait -= 1 }
            }
        }
    }

    private func number(_ n: Int, _ size: CGFloat) -> some View {
        Button("\(n)") { press("\(n)") }.buttonStyle(KeyStyle(size: size))
    }

    private func press(_ n: String) {
        guard typed.count < 4, !busy, wait == 0, n.count == 1 else { return }
        wrong = nil
        typed += n
        guard typed.count == 4 else { return }
        busy = true
        Task {
            defer { busy = false }
            do {
                if let why = try await done(typed) { fail(why) }
            } catch let e as WrenTVError where e.pinRequired {
                wait = e.retryAfter ?? 0
                fail("That’s not it. Try again.")
            } catch {
                fail(error.localizedDescription)
            }
        }
    }

    private func fail(_ why: String) {
        wrong = why
        typed = ""
        if !still { withAnimation(.linear(duration: 0.4)) { shake += 1 } }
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
        PINPad(face: face, title: first == nil ? "Choose a PIN" : "Type it again",
               problem: mismatch ? "Those didn’t match. Start again." : nil,
               hint: first == nil ? "4 numbers. You’ll need it to open this profile." : "So we know it’s right",
               back: { if first == nil { back() } else { first = nil } }) { pin in
            guard let first else { mismatch = false; self.first = pin; return nil }
            guard pin == first else { mismatch = true; self.first = nil; return nil }
            try await done(pin)
            return nil
        }
        // A pad of its own each time, with nothing typed.
        .id(first)
    }
}

private struct KeyStyle: ButtonStyle {
    let size: CGFloat
    var plain = false
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(plain ? .system(size: 15, weight: .semibold) : .custom("Figtree-SemiBold", fixedSize: size * 0.38))
            .foregroundStyle(configuration.isPressed && !plain ? Color.wrenInk : .wrenCream)
            .frame(width: size, height: size)
            .background(configuration.isPressed && !plain ? Color.wrenCream : .wrenCream.opacity(plain ? 0 : 0.1), in: Circle())
            .contentShape(Circle())
            .opacity(enabled ? configuration.isPressed && plain ? 0.6 : 1 : 0.5)
    }
}

private struct Shake: GeometryEffect {
    var turns: CGFloat
    var animatableData: CGFloat { get { turns } set { turns = newValue } }
    func effectValue(size: CGSize) -> ProjectionTransform {
        ProjectionTransform(CGAffineTransform(translationX: 11 * sin(turns * .pi * 4), y: 0))
    }
}

/// The main profile's PIN is anyone's to remove who can sign in again.
private struct ForgotMainPIN: View {
    @Environment(AppState.self) private var state
    let close: () -> Void
    @State private var password = ""
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        ProfileCard(title: "Forgot the PIN?", close: close) {
            CardNote("Type the \(state.account != nil ? "Wren TV account’s" : "account’s") password to remove it.")
            BigField("Password", text: $password, secret: true, submit: go)
            if let error { Text(error).font(ProfileFont.small).foregroundStyle(Color.wrenBad).multilineTextAlignment(.center) }
            HStack(spacing: 10) {
                Button("Cancel", action: close).buttonStyle(.glassCapsule).keyboardShortcut(.cancelAction)
                Button("Remove PIN", action: go).buttonStyle(.primaryCapsule).disabled(password.isEmpty || busy)
            }
        }
    }

    private func go() {
        guard !password.isEmpty, !busy else { return }
        busy = true
        error = nil
        Task {
            defer { busy = false }
            do { try await state.resetMainPIN(password: password) } catch { self.error = error.localizedDescription }
        }
    }
}

// MARK: Picking a monster

private struct MonsterPicker: View {
    @Environment(AppState.self) private var state
    @Environment(\.accessibilityReduceMotion) private var still
    @Binding var draft: ProfileDraft
    let setup: Bool
    let busy: Bool
    let error: String?
    let back: () -> Void
    let done: () -> Void

    private enum Hatch { case none, shaking, open }
    @State private var hatch = Hatch.none
    @State private var tilt = 0.0
    @State private var bounce: CGFloat = 1
    @State private var fly = false

    private static let hues = ["#E04A2A", "#FFC145", "#35A862", "#12AFA2", "#3B79F7", "#6B4BD8", "#DB2F8D", "#33204F"]

    var body: some View {
        GeometryReader { g in
            let compact = g.size.width < 700
            VStack(spacing: 0) {
                ProfileBar(back: back, title: compact ? (setup ? "" : "Pick a monster") : "", step: setup ? 2 : nil)
                if compact {
                    stage(148, compact: true).padding(.top, 4)
                    ScrollView { grid(4, 14).padding(.horizontal, 20).padding(.top, 15).padding(.bottom, 24) }
                        .scrollIndicators(.hidden)
                        .padding(.top, 8)
                    HStack(spacing: 10) {
                        Button(action: surprise) { Image(systemName: "dice") }.buttonStyle(.glassCapsule).accessibilityLabel("Surprise me")
                        Button(doneTitle, action: done).buttonStyle(WideButton())
                    }
                    .padding(.horizontal, 20).padding(.vertical, 12)
                } else {
                    Text(setup ? "Pick a monster, \(draft.trimmed)" : "Pick a monster").font(.heading(size: 38)).accessibilityAddTraits(.isHeader).padding(.bottom, 22)
                    HStack(alignment: .top, spacing: 46) {
                        VStack(spacing: 10) {
                            stage(g.size.height > 700 ? 236 : 180, compact: false).padding(.bottom, 14)
                            Button(doneTitle, action: done).buttonStyle(WideButton()).keyboardShortcut(.defaultAction)
                            Button(action: surprise) { Label("Surprise me", systemImage: "dice") }.buttonStyle(.glassCapsule)
                        }
                        .frame(width: 300)
                        ScrollView { grid(g.size.width > 960 ? 6 : 4, 20).padding(12).padding(.bottom, 40) }.scrollIndicators(.hidden)
                    }
                    .frame(maxWidth: 1080, maxHeight: .infinity, alignment: .top)
                    .padding(.horizontal, 48)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        }
        .disabled(busy)
    }

    private var doneTitle: String {
        if draft.avatar == Monster.egg { return setup ? "Stay an egg" : "Keep the egg" }
        return setup ? "Continue" : "Use \(Monster.named(draft.avatar)?.name ?? "it")"
    }

    private func stage(_ size: CGFloat, compact: Bool) -> some View {
        let m = Monster.named(draft.avatar)
        return VStack(spacing: 0) {
            ZStack {
                ProfileFace(avatar: hatch == .shaking ? Monster.egg : draft.avatar, color: hatch == .shaking ? nil : draft.color, name: draft.name, size: size, blinks: true)
                    .rotationEffect(.degrees(tilt), anchor: .bottom)
                    .scaleEffect(bounce)
                if hatch == .open {
                    ForEach(0..<12, id: \.self) { i in
                        let a = Double(i) * .pi / 6
                        Shell().fill(Color(hex: "#FFF1D8")!).frame(width: 20, height: 20)
                            .rotationEffect(.degrees(fly ? Double(i) * 70 : 0))
                            .offset(x: fly ? cos(a) * size * 0.95 : 0, y: fly ? sin(a) * size * 0.95 : 0)
                            .opacity(fly ? 0 : 1)
                    }
                    .allowsHitTesting(false)
                }
            }
            Text(draft.avatar == Monster.egg ? "An egg" : m?.name ?? "").font(.heading(size: compact ? 24 : 30)).padding(.top, 12)
            Text(m?.line ?? " ").font(ProfileFont.body).foregroundStyle(Color.wrenMuted)
            HStack(spacing: 7) {
                swatch(nil, m?.color)
                ForEach(Self.hues.filter { $0 != m?.color }.prefix(6), id: \.self) { swatch($0, $0) }
            }
            .padding(.top, 10)
            if let error { Text(error).font(ProfileFont.small).foregroundStyle(Color.wrenBad).padding(.top, 8) }
        }
        .accessibilityElement(children: .contain)
    }

    private func swatch(_ value: String?, _ shown: String?) -> some View {
        let on = draft.color == value
        return Button { withAnimation(.wren(0.2)) { draft.color = value } } label: {
            Circle().fill(shown.flatMap(Color.init(hex:)) ?? .wrenEmber).frame(width: 28, height: 28)
                .overlay(Circle().strokeBorder(.white.opacity(0.18)))
                .overlay(Circle().strokeBorder(Color.wrenCream, lineWidth: 2.5).padding(-5).opacity(on ? 1 : 0))
                .frame(width: 38, height: 40).contentShape(Rectangle())
        }
        .buttonStyle(FacePress())
        .accessibilityLabel(value == nil ? "Its own color" : "Color \(Self.names[value!] ?? "")")
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    private static let names = ["#E04A2A": "orange", "#FFC145": "yellow", "#35A862": "green", "#12AFA2": "teal", "#3B79F7": "blue",
                                "#6B4BD8": "purple", "#DB2F8D": "pink", "#33204F": "plum"]

    private func grid(_ columns: Int, _ gap: CGFloat) -> some View {
        let used = Dictionary(state.profiles.list.filter { $0.id != draft.id && $0.avatar != Monster.egg }.map { ($0.avatar, $0.name) }) { a, _ in a }
        return LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: gap), count: columns), spacing: gap) {
            ForEach(Monster.all) { x in
                let on = x.id == draft.avatar
                Button { choose(x.id) } label: {
                    GeometryReader { g in ProfileFace(avatar: x.id, size: g.size.width) }
                        .aspectRatio(1, contentMode: .fit)
                        .overlay(Circle().strokeBorder(Color.wrenCream, lineWidth: 3).padding(-6).opacity(on ? 1 : 0))
                        .overlay(alignment: .bottom) {
                            if let who = used[x.id] {
                                Text(who.split(separator: " ").first.map(String.init) ?? who).font(.system(size: 11, weight: .semibold)).foregroundStyle(Color.wrenMuted).lineLimit(1)
                                    .padding(.horizontal, 8).padding(.vertical, 1.5).background(Color.wrenRaisedHigh, in: Capsule()).offset(y: 4)
                            }
                        }
                        .contentShape(Circle())
                }
                .buttonStyle(FacePress())
                .accessibilityLabel(x.id == Monster.egg ? "Egg" : x.name)
                .accessibilityValue(used[x.id].map { "\($0) has it" } ?? "")
                .accessibilityAddTraits(on ? .isSelected : [])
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
        guard !still else { return }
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

private struct Shell: Shape {
    func path(in r: CGRect) -> Path {
        Path { p in
            p.addLines([CGPoint(x: r.width * 0.1, y: 0), CGPoint(x: r.width, y: r.height * 0.28), CGPoint(x: r.width * 0.7, y: r.height), CGPoint(x: 0, y: r.height * 0.7)])
            p.closeSubpath()
        }
    }
}

// MARK: Parts

private struct ScreenSize {
    var width: CGFloat
    var height: CGFloat
    var compact: Bool { width < 700 }
}

private enum ProfileFont {
    #if os(macOS)
    static let body = Font.system(size: 14.5)
    static let small = Font.system(size: 13)
    #else
    static let body = Font.body
    static let small = Font.footnote
    #endif
}

/// The way back, the page's name and what finishes it.
private struct ProfileBar: View {
    var back: (() -> Void)?
    var title = ""
    var action: (String, () -> Void)?
    var waiting = false
    var step: Int?

    var body: some View {
        HStack {
            if let back { RoundButton("chevron.left", "Back", action: back) }
            Spacer()
            if let action {
                Button(action.0, action: action.1).buttonStyle(ProfileLink()).fontWeight(.semibold).disabled(waiting).opacity(waiting ? 0.45 : 1)
                    .keyboardShortcut(.defaultAction)
            }
        }
        .overlay {
            if let step {
                HStack(spacing: 7) {
                    ForEach(1..<4) { i in Capsule().fill(i <= step ? Color.wrenEmber : .white.opacity(0.19)).frame(width: 24, height: 4) }
                }
                .accessibilityElement().accessibilityLabel("Step \(step) of 3")
            } else {
                Text(title).font(.heading(size: 17)).accessibilityAddTraits(.isHeader)
            }
        }
        .frame(height: 44)
        .padding(.horizontal, 16)
        #if os(macOS)
        // Under the window's own buttons.
        .padding(.top, 48)
        #else
        .padding(.top, 6)
        #endif
        .padding(.bottom, 8)
    }
}

/// One of these pages: in the middle, scrolling when it has to.
private struct ProfileScreen<Content: View>: View {
    var back: (() -> Void)?
    var title = ""
    var action: (String, () -> Void)?
    var waiting = false
    var step: Int?
    @ViewBuilder let content: (ScreenSize) -> Content

    var body: some View {
        GeometryReader { g in
            let m = ScreenSize(width: g.size.width, height: g.size.height)
            VStack(spacing: 0) {
                ProfileBar(back: back, title: title, action: action, waiting: waiting, step: step)
                GeometryReader { room in
                    ScrollView {
                        VStack(spacing: 0) { content(m) }
                            .padding(.horizontal, 20).padding(.top, 6).padding(.bottom, 40)
                            .frame(maxWidth: .infinity, minHeight: room.size.height, alignment: title.isEmpty ? .center : .top)
                    }
                    .scrollBounceBehavior(.basedOnSize)
                    .scrollIndicators(.hidden)
                }
            }
        }
    }
}

private struct BigTitle: View {
    let text: String
    let m: ScreenSize
    let lead: String?
    init(_ text: String, _ m: ScreenSize, _ lead: String? = nil) { self.text = text; self.m = m; self.lead = lead }

    var body: some View {
        VStack(spacing: 8) {
            Text(text).font(.heading(size: m.compact ? 30 : 38)).accessibilityAddTraits(.isHeader)
            if let lead { Text(lead).font(ProfileFont.body).foregroundStyle(Color.wrenMuted).frame(maxWidth: 440) }
        }
        .multilineTextAlignment(.center)
        .fixedSize(horizontal: false, vertical: true)
    }
}

/// Everyone's faces, as many across as fit, and one to add someone.
private struct FaceGrid: View {
    let profiles: [Profile]
    let m: ScreenSize
    var badge: (Profile) -> String? = { _ in nil }
    var detail: (Profile) -> String? = { _ in nil }
    var addTitle = "Add profile"
    let add: () -> Void
    let open: (Profile) -> Void

    var body: some View {
        let many = profiles.count > 6
        let size: CGFloat = m.compact ? (many ? 92 : 116) : (many ? 118 : 146)
        let gap: CGFloat = m.compact ? (many ? 18 : 26) : (many ? 30 : 40)
        CenteredFlow(gap: gap, rowGap: many ? 20 : 26) {
            ForEach(profiles) { p in
                cell(p.name, detail(p), size) {
                    ProfileFace(p, size: size, blinks: true)
                        .overlay(alignment: .bottomTrailing) { if let b = badge(p) { FaceBadge(symbol: b, size: max(28, size * 0.27)) } }
                } action: { open(p) }
                    .accessibilityHint(p.hasPin ? "Has a PIN" : "")
            }
            cell(addTitle, nil, size) { AddFace(size: size) } action: { add() }
        }
        .frame(maxWidth: m.compact ? 340 : many ? 880 : 960)
        .padding(.top, m.compact ? 28 : 46)
    }

    private func cell(_ name: String, _ detail: String?, _ size: CGFloat, @ViewBuilder face: () -> some View, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            VStack(spacing: 11) {
                face()
                VStack(spacing: 2) {
                    Text(name).font(ProfileFont.body.weight(.semibold)).lineLimit(1)
                    if let detail { Text(detail).font(ProfileFont.small).foregroundStyle(Color.wrenMuted).lineLimit(1) }
                }
            }
            .frame(width: size)
            .contentShape(Rectangle())
        }
        .buttonStyle(FacePress())
        .accessibilityElement(children: .combine)
    }
}

/// Rows of whatever fits, each in the middle.
private struct CenteredFlow: Layout {
    let gap: CGFloat
    let rowGap: CGFloat

    private func rows(_ width: CGFloat, _ views: Subviews) -> [[(Int, CGSize)]] {
        var out: [[(Int, CGSize)]] = [[]], x: CGFloat = 0
        for (i, v) in views.enumerated() {
            let s = v.sizeThatFits(.unspecified)
            if x > 0, x + s.width > width { out.append([]); x = 0 }
            out[out.count - 1].append((i, s))
            x += s.width + gap
        }
        return out
    }

    // Plain loops: as one expression, Xcode 26 gave up working out the types.
    private func length(_ row: [(Int, CGSize)]) -> CGFloat {
        var w = gap * CGFloat(max(0, row.count - 1))
        for (_, s) in row { w += s.width }
        return w
    }

    private func tallest(_ row: [(Int, CGSize)]) -> CGFloat {
        var h: CGFloat = 0
        for (_, s) in row { h = max(h, s.height) }
        return h
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let r = rows(proposal.width ?? .infinity, subviews)
        var height = rowGap * CGFloat(max(0, r.count - 1)), widest: CGFloat = 0
        for row in r {
            height += tallest(row)
            widest = max(widest, length(row))
        }
        return CGSize(width: proposal.width.map { max($0, widest) } ?? widest, height: height)
    }

    func placeSubviews(in b: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var y = b.minY
        for row in rows(b.width, subviews) {
            var x = b.midX - length(row) / 2
            for (i, s) in row {
                subviews[i].place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(s))
                x += s.width + gap
            }
            y += tallest(row) + rowGap
        }
    }
}

private struct Glow: View {
    let color: Color
    var body: some View {
        GeometryReader { g in
            RadialGradient(colors: [color.opacity(0.3), .clear], center: UnitPoint(x: 0.5, y: -0.05), startRadius: 0, endRadius: max(g.size.width * 0.7, 480))
        }
        .ignoresSafeArea()
        .allowsHitTesting(false)
        .animation(.easeOut(duration: 0.4), value: color)
    }
}

private struct WideButton: ButtonStyle {
    @Environment(\.isEnabled) private var enabled
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.font(ProfileFont.body.weight(.semibold)).foregroundStyle(Color.wrenInk).lineLimit(1)
            .frame(maxWidth: 400, minHeight: 50)
            .background(Color.wrenCream, in: Capsule())
            .contentShape(Capsule())
            .opacity(enabled ? 1 : 0.4)
            .scaleEffect(configuration.isPressed ? 0.97 : 1)
            .animation(.wren(0.15), value: configuration.isPressed)
    }
}

private struct ProfileLink: ButtonStyle {
    var color = Color.wrenEmberText
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.font(ProfileFont.body.weight(.medium)).foregroundStyle(color)
            .padding(.horizontal, 10).frame(minHeight: 44).contentShape(Rectangle())
            .opacity(configuration.isPressed ? 0.6 : 1)
    }
}

/// The one thing to type on a page.
private struct BigField: View {
    let title: String
    @Binding var text: String
    var secret: Bool
    let submit: () -> Void
    @FocusState private var focused: Bool

    init(_ title: String, text: Binding<String>, secret: Bool = false, submit: @escaping () -> Void) {
        self.title = title
        _text = text
        self.secret = secret
        self.submit = submit
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        let prompt = Text(title).foregroundStyle(Color.wrenMuted)
        Group {
            if secret { SecureField(title, text: $text, prompt: prompt).textContentType(.password) } else { TextField(title, text: $text, prompt: prompt).nameField($text) }
        }
        .textFieldStyle(.plain).font(.system(size: 20, weight: .medium)).multilineTextAlignment(.center)
        .focused($focused).onSubmit(submit)
        .padding(.horizontal, 18).frame(maxWidth: 400, minHeight: 58)
        .background(Color.wrenRaised.opacity(0.9), in: shape)
        .overlay(shape.strokeBorder(focused ? Color.wrenEmberText : .white.opacity(0.16), lineWidth: focused ? 2 : 1))
        .contentShape(shape).onTapGesture { focused = true }
        .onAppear { if secret { focused = true } }
    }
}

private struct ProfileBox<Content: View>: View {
    @ViewBuilder let content: Content
    var body: some View {
        Group(subviews: content) { rows in
            VStack(spacing: 0) {
                ForEach(rows) { r in
                    if r.id != rows.first?.id { Rectangle().fill(.white.opacity(0.07)).frame(height: 1) }
                    r
                }
            }
        }
        .padding(.horizontal, 16)
        .background(Color.wrenPanel, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 16, style: .continuous).strokeBorder(.white.opacity(0.06)))
    }
}

private struct ProfileRow<Control: View>: View {
    let title: String
    let detail: String?
    let control: Control
    init(_ title: String, _ detail: String? = nil, @ViewBuilder control: () -> Control) { self.title = title; self.detail = detail; self.control = control() }

    var body: some View {
        HStack(spacing: 14) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(ProfileFont.body.weight(.semibold))
                if let detail { Text(detail).font(ProfileFont.small).foregroundStyle(Color.wrenMuted).fixedSize(horizontal: false, vertical: true) }
            }
            Spacer(minLength: 8)
            control
        }
        .padding(.vertical, 10).frame(minHeight: 56)
        // As tall as its words need, however little room is offered.
        .fixedSize(horizontal: false, vertical: true)
    }
}

private struct Chevron: View {
    var body: some View { Image(systemName: "chevron.right").font(.system(size: 13, weight: .bold)).foregroundStyle(Color.wrenMuted) }
}

private struct EditNote: View {
    let text: String
    init(_ text: String) { self.text = text }
    var body: some View {
        Text(text).font(ProfileFont.small).foregroundStyle(Color.wrenMuted).frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal, 6)
    }
}

private struct CardNote: View {
    let text: String
    init(_ text: String) { self.text = text }
    var body: some View {
        Text(text).font(ProfileFont.body).foregroundStyle(Color.wrenMuted).multilineTextAlignment(.center).fixedSize(horizontal: false, vertical: true)
    }
}

/// A question over one of these pages.
private struct ProfileCard<Content: View>: View {
    let title: String
    let close: () -> Void
    @ViewBuilder let content: Content

    var body: some View {
        ZStack {
            Color.black.opacity(0.6).ignoresSafeArea().onTapGesture(perform: close).accessibilityHidden(true)
            VStack(spacing: 18) {
                Text(title).font(.heading(size: 22)).multilineTextAlignment(.center).accessibilityAddTraits(.isHeader)
                content
            }
            .padding(24)
            .frame(maxWidth: 420)
            .background(Color.wrenRaised, in: RoundedRectangle(cornerRadius: 24, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 24, style: .continuous).strokeBorder(.white.opacity(0.09)))
            .shadow(color: .black.opacity(0.5), radius: 30, y: 12)
            .padding(20)
        }
        .accessibilityAddTraits(.isModal)
    }
}

/// Said while someone's pages load.
struct ProfileGreeting: View {
    let profile: Profile

    var body: some View {
        ZStack {
            Color.wrenBackground.ignoresSafeArea()
            Glow(color: ProfileFace.ground(profile.avatar, profile.color))
            VStack(spacing: 22) {
                ProfileFace(profile, size: 190)
                Text("Hi, \(profile.name)").font(.heading(size: 34)).foregroundStyle(Color.wrenCream)
            }
        }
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
    }
}

private extension View {
    /// The app's switch on either system.
    @ViewBuilder func profileSwitch() -> some View {
        #if os(macOS)
        toggleStyle(EmberToggleStyle())
        #else
        toggleStyle(SwitchToggleStyle(tint: .wrenEmber))
        #endif
    }

    func nameField(_ text: Binding<String>) -> some View {
        autocorrectionDisabled()
            #if os(iOS)
            .textInputAutocapitalization(.words).submitLabel(.done)
            #endif
            .onChange(of: text.wrappedValue) { _, new in if new.count > 24 { text.wrappedValue = String(new.prefix(24)) } }
    }
}
