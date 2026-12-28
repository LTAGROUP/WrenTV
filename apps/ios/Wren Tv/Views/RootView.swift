import SwiftUI

struct RootView: View {
    @Environment(AppState.self) private var state

    var body: some View {
        @Bindable var state = state
        let covered = state.profiles.page != nil || state.profiles.greeting != nil
        ZStack {
            Group {
                if state.restoring {
                    WrenSpinner().frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if state.profiles.waiting != nil {
                    Color.clear
                } else if state.user == nil {
                    NavigationStack { ConnectView() }
                } else {
                    // Everything starts over for each person.
                    MainView().id(state.user?.id)
                }
            }
            .disabled(covered)
            .accessibilityHidden(covered)
            ProfileLayer()
        }
        .background(Color.wrenBackground.ignoresSafeArea())
        .fullScreenCover(item: $state.playing) { target in
            PlayerView(target: target)
                .environment(state)
                .preferredColorScheme(.dark)
        }
        .fullScreenCover(item: $state.playingLive) { target in
            LivePlayerView(target: target)
                .environment(state)
                .preferredColorScheme(.dark)
        }
    }
}

struct ConnectView: View {
    @Environment(AppState.self) private var state
    @Environment(\.openURL) private var openURL
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var address = ""
    @State private var username = ""
    @State private var email = ""
    @State private var name = ""
    @State private var password = ""
    @State private var creating = false
    @State private var notice: String?
    @State private var busy = false
    @State private var error: String?
    @State private var connected = false
    /// Signing in to an account server with a local username instead.
    @State private var useUsername = false
    /// Connecting by typing a server's address instead of through an account.
    @State private var byAddress = false
    @State private var opening: String?

    private var compact: Bool { sizeClass == .compact }

    var body: some View {
        GeometryReader { g in
            ScrollView {
                VStack(spacing: 0) {
                    Image("Lockup").resizable().scaledToFit().frame(height: 38)
                        .accessibilityLabel("Wren TV")
                        .padding(.bottom, 26)
                    VStack(spacing: 11) {
                        step
                        if let error {
                            Text(error).font(.footnote).foregroundStyle(Color.wrenBad).multilineTextAlignment(.center)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    .frame(maxWidth: 400)
                    VStack(spacing: 4) { otherWays }
                        .buttonStyle(QuietLink())
                        .padding(.top, 24)
                }
                .foregroundStyle(Color.wrenCream)
                .padding(.horizontal, 24)
                .padding(.top, 40).padding(.bottom, 24)
                .frame(maxWidth: .infinity, minHeight: g.size.height, alignment: compact ? .bottom : .center)
            }
            .scrollBounceBehavior(.basedOnSize)
            .scrollDismissesKeyboard(.interactively)
        }
        .background { PosterWall() }
        .toolbar(.hidden, for: .navigationBar)
        .onAppear {
            if let url = state.serverURL, state.account == nil {
                byAddress = true
                address = url.absoluteString
                connect()
            }
        }
    }

    @ViewBuilder
    private var step: some View {
        if state.account != nil && !byAddress {
            serverPicker
        } else if !byAddress {
            accountForm
        } else if !connected {
            LoginHeading("Connect to a server", "Type its address on your network, or the one its owner gave you.")
            LoginField("192.168.1.10:32500", text: $address, kind: .URL, keyboard: .URL, submit: connect)
            main("Connect", action: connect).disabled(address.isEmpty || busy)
        } else if let server = state.server {
            HStack(spacing: 10) {
                Image(systemName: "server.rack").font(.subheadline).foregroundStyle(Color.wrenEmberText)
                Text(server.name).font(.subheadline.weight(.semibold)).lineLimit(1)
                Spacer(minLength: 8)
                Button("Change") { connected = false; state.accessIssue = nil }.buttonStyle(.softCapsule)
            }
            .padding(.leading, 16).padding(.trailing, 8).frame(minHeight: 52)
            .loginCard()
            .padding(.bottom, 8)
            if let issue = state.accessIssue {
                accessIssueView(issue)
            } else if server.usesAccounts && !useUsername {
                accountForm
            } else {
                localForm(server)
            }
        }
    }

    /// What else can be done from here, under the step itself.
    @ViewBuilder
    private var otherWays: some View {
        if state.account != nil && !byAddress {
            Button("Connect by address instead") { byAddress = true; error = nil }
            Button("Sign out") { state.signOut() }
            DeleteAccountButton()
        } else if !byAddress {
            Button { byAddress = true; error = nil } label: { Label("Connect to a server by address", systemImage: "server.rack") }
        } else if !connected {
            Button(state.account != nil ? "Back to your servers" : "Sign in with a Wren TV account instead") { byAddress = false; error = nil }
        } else if let server = state.server, server.usesAccounts, state.accessIssue == nil {
            if useUsername {
                Button("Sign in with a Wren TV account instead") { useUsername = false; error = nil }
            } else if server.localAccounts == true {
                Button("Have a username for this server? Sign in with it") { useUsername = true; error = nil }
            }
        }
        // Downloads play offline, so they're reachable before connecting.
        if !state.downloads.items.isEmpty {
            NavigationLink { DownloadsView() } label: { Label("Watch downloads", systemImage: "arrow.down.circle") }
        }
    }

    /// The step's one main action, across the page.
    private func main(_ title: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 9) {
                if busy { ProgressView().controlSize(.small).environment(\.colorScheme, .light) }
                Text(title)
            }
        }
        .buttonStyle(PrimaryCapsuleStyle(height: 50, wide: true))
        .padding(.top, 3)
    }

    /// The account's servers, once signed in to a Wren TV account.
    @ViewBuilder
    private var serverPicker: some View {
        LoginHeading("Choose a server", "You can switch later from your profile.")
        if let servers = state.accountServers {
            if servers.isEmpty && state.accountInvites.isEmpty {
                LoginNote("No servers yet. Install Wren TV on a computer and claim it with this account, or ask a server’s owner to share it with \(state.accountEmail ?? "this email").")
            }
            ForEach(servers) { s in
                Button { open(s) } label: { serverRow(s) }
                    .buttonStyle(PlainPress())
                    .disabled(opening != nil)
            }
        } else if let e = state.accountServersError {
            Text(e).font(.footnote).foregroundStyle(Color.wrenBad).multilineTextAlignment(.center)
        } else {
            WrenSpinner().frame(maxWidth: .infinity).padding(.vertical, 18)
        }
        InviteList()
        if let issue = state.accessIssue { LoginNote(issue) }
        Button { Task { await state.loadAccountServers() } } label: { Label("Refresh", systemImage: "arrow.clockwise") }
            .buttonStyle(.softCapsule).padding(.top, 6)
    }

    private func serverRow(_ s: AccountServer) -> some View {
        HStack(spacing: 13) {
            Image(systemName: "server.rack").font(.system(size: 18)).foregroundStyle(Color.wrenEmberText).frame(width: 26)
            VStack(alignment: .leading, spacing: 2) {
                Text(s.name).font(.body.weight(.semibold)).lineLimit(1)
                Text(serverDetail(s)).font(.footnote).foregroundStyle(Color.wrenMuted).lineLimit(1)
            }
            Spacer(minLength: 8)
            if opening == s.id {
                ProgressView().controlSize(.small)
            } else {
                Image(systemName: "chevron.right").font(.footnote.bold()).foregroundStyle(Color.wrenMuted)
            }
        }
        .padding(.horizontal, 16).padding(.vertical, 14)
        .loginCard()
        .contentShape(Rectangle())
    }

    private func serverDetail(_ s: AccountServer) -> String {
        let whose = s.owner_id == state.account?.userId ? "Yours" : "Shared with you"
        guard let seen = s.lastSeen else { return whose + " · never online" }
        if Date().timeIntervalSince(seen) < 600 { return whose + " · online" }
        return whose + " · seen " + seen.formatted(.relative(presentation: .named))
    }

    private func open(_ s: AccountServer) {
        opening = s.id
        error = nil
        Task {
            defer { opening = nil }
            do {
                try await state.open(s)
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    @ViewBuilder
    private var accountForm: some View {
        LoginHeading(creating ? "Create your account" : "Sign in to Wren TV",
                     creating ? "One account works on every device." : "Your servers connect by themselves.")
        if creating { LoginField("Name", text: $name, kind: .name) }
        LoginField("Email", text: $email, kind: .username, keyboard: .emailAddress)
        LoginField("Password", text: $password, kind: creating ? .newPassword : .password, secret: true, submit: accountSignIn)
        main(creating ? "Create account" : "Sign in", action: accountSignIn)
            .disabled(email.isEmpty || password.isEmpty || (creating && name.isEmpty) || busy)
        if let notice { LoginNote(notice) }
        Button(creating ? "Already have an account? Sign in" : "Create an account") {
            creating.toggle()
            error = nil
            notice = nil
        }
        .buttonStyle(QuietLink(color: .wrenEmberText))
    }

    @ViewBuilder
    private func localForm(_ server: ServerInfo) -> some View {
        if server.needsOwner {
            LoginHeading("Create the owner account", "Whoever has it runs this server.")
        } else {
            LoginHeading("Sign in", server.usesAccounts ? "With the username the server’s admin gave you." : nil)
        }
        LoginField("Username", text: $username, kind: .username)
        LoginField("Password", text: $password, kind: server.needsOwner ? .newPassword : .password, secret: true, submit: signIn)
        main(server.needsOwner ? "Create account" : "Sign in", action: signIn)
            .disabled(username.isEmpty || password.isEmpty || busy)
    }

    @ViewBuilder
    private func accessIssueView(_ issue: String) -> some View {
        LoginHeading("Not quite there", state.accountEmail)
        LoginNote(issue)
        InviteList()
        main("Check again") {
            busy = true
            Task { await state.retryAccess(); busy = false }
        }
        .disabled(busy)
        HStack(spacing: 8) {
            if state.server?.setupRequired == true, let url = state.serverURL {
                Button("Open in browser") { openURL(url) }
            }
            Button("Sign out") { state.signOut() }
        }
        .buttonStyle(.softCapsule)
    }

    private func accountSignIn() {
        busy = true
        error = nil
        notice = nil
        Task {
            defer { busy = false }
            do {
                let e = email.trimmingCharacters(in: .whitespaces)
                let n = creating ? name.trimmingCharacters(in: .whitespaces) : nil
                // Signed in through a server typed in by address, or straight to the account.
                let ok = connected
                    ? try await state.accountSignIn(email: e, password: password, name: n)
                    : try await state.signInToAccount(email: e, password: password, name: n)
                if !ok {
                    notice = "Check your email to confirm your account, then sign in."
                    creating = false
                }
                password = ""
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    private func connect() {
        busy = true
        error = nil
        Task {
            defer { busy = false }
            do {
                _ = try await state.connect(address)
                connected = true
            } catch {
                self.error = "Couldn’t reach server: \(error.localizedDescription)"
            }
        }
    }

    private func signIn() {
        busy = true
        error = nil
        Task {
            defer { busy = false }
            do {
                try await state.login(username: username, password: password, createOwner: state.server?.needsOwner ?? false)
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

/// Posters this device has already loaded, tilted behind the sign-in pages.
/// Before any have been, it's the mark's own warmth.
private struct PosterWall: View {
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var posters = ArtworkCache.shared.posters

    var body: some View {
        GeometryReader { g in
            let across = sizeClass == .compact ? 4 : 8
            if posters.count >= across * 2 {
                let width = (g.size.width + 80) / CGFloat(across) - 8
                LazyVGrid(columns: Array(repeating: GridItem(.fixed(width), spacing: 8), count: across), spacing: 8) {
                    ForEach(0..<across * 4, id: \.self) { i in
                        Image(decorative: posters[i % posters.count], scale: 1).resizable().scaledToFill()
                            .frame(width: width, height: width * 1.5)
                            .clipShape(RoundedRectangle(cornerRadius: 8))
                    }
                }
                .frame(width: g.size.width + 80)
                .rotationEffect(.degrees(-7))
                .offset(x: -40, y: -60)
                .opacity(0.5)
                LinearGradient(stops: [.init(color: .wrenBackground.opacity(0.25), location: 0), .init(color: .wrenBackground, location: 0.58)],
                               startPoint: .top, endPoint: .bottom)
            } else {
                RadialGradient(colors: [.wrenEmber.opacity(0.24), .clear], center: UnitPoint(x: 0.5, y: -0.1), startRadius: 0, endRadius: max(g.size.width, 560))
            }
        }
        .background(Color.wrenBackground)
        .ignoresSafeArea()
        .accessibilityHidden(true)
    }
}

private struct LoginHeading: View {
    let title: String
    let detail: String?
    init(_ title: String, _ detail: String? = nil) { self.title = title; self.detail = detail }

    var body: some View {
        VStack(spacing: 6) {
            Text(title).font(.heading(size: 27)).accessibilityAddTraits(.isHeader)
            if let detail, !detail.isEmpty { Text(detail).font(.subheadline).foregroundStyle(Color.wrenMuted) }
        }
        .multilineTextAlignment(.center)
        .fixedSize(horizontal: false, vertical: true)
        .padding(.bottom, 10)
    }
}

private struct LoginNote: View {
    let text: String
    init(_ text: String) { self.text = text }
    var body: some View {
        Text(text).font(.footnote).foregroundStyle(Color.wrenMuted).multilineTextAlignment(.center).fixedSize(horizontal: false, vertical: true)
    }
}

/// A line to type in, the height of the button under it.
private struct LoginField: View {
    let title: String
    @Binding var text: String
    let kind: UITextContentType?
    let keyboard: UIKeyboardType
    let secret: Bool
    let submit: () -> Void
    @FocusState private var focused: Bool

    init(_ title: String, text: Binding<String>, kind: UITextContentType? = nil, keyboard: UIKeyboardType = .default,
         secret: Bool = false, submit: @escaping () -> Void = {}) {
        self.title = title
        _text = text
        self.kind = kind
        self.keyboard = keyboard
        self.secret = secret
        self.submit = submit
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
        let prompt = Text(title).foregroundStyle(Color.wrenMuted)
        Group {
            if secret { SecureField(title, text: $text, prompt: prompt) } else { TextField(title, text: $text, prompt: prompt) }
        }
        .textContentType(kind)
        .keyboardType(keyboard)
        .textInputAutocapitalization(kind == .name ? .words : .never)
        .autocorrectionDisabled()
        .submitLabel(.go)
        .focused($focused)
        .onSubmit(submit)
        .padding(.horizontal, 16).frame(minHeight: 50)
        .background(Color.wrenRaised.opacity(0.92), in: shape)
        .overlay(shape.strokeBorder(focused ? Color.wrenCream.opacity(0.45) : .white.opacity(0.12), lineWidth: focused ? 1.5 : 1))
        .contentShape(shape)
        .onTapGesture { focused = true }
        .animation(.wren(0.18), value: focused)
    }
}

/// Words that do something, with room for a finger.
private struct QuietLink: ButtonStyle {
    var color = Color.wrenMuted
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.font(.subheadline).foregroundStyle(color)
            .multilineTextAlignment(.center)
            .frame(minHeight: 42)
            .contentShape(Rectangle())
            .opacity(configuration.isPressed ? 0.6 : 1)
    }
}

private extension View {
    func loginCard() -> some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        return background(Color.wrenRaised.opacity(0.94), in: shape).overlay(shape.strokeBorder(.white.opacity(0.08)))
    }
}

/// Servers other people want to share with the account. Nothing is added
/// until an invite is accepted.
private struct InviteList: View {
    @Environment(AppState.self) private var state
    @State private var answering: String?
    @State private var error: String?

    var body: some View {
        if !state.accountInvites.isEmpty {
            ForEach(state.accountInvites) { i in
                VStack(alignment: .leading, spacing: 11) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("You’re invited to \(i.server_name)").font(.body.weight(.semibold))
                        Text("From \(i.from). Only accept servers from people you know.").font(.footnote).foregroundStyle(Color.wrenMuted)
                    }
                    .fixedSize(horizontal: false, vertical: true)
                    HStack(spacing: 10) {
                        Button("Accept") { answer(i, true) }.buttonStyle(PrimaryCapsuleStyle(height: 42, wide: true))
                        Button("Decline") { answer(i, false) }.buttonStyle(GlassCapsuleStyle(height: 42, wide: true))
                        if answering == i.id { ProgressView().controlSize(.small) }
                    }
                    .disabled(answering != nil)
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
                .loginCard()
            }
        }
        if let error { Text(error).font(.footnote).foregroundStyle(Color.wrenBad) }
    }

    private func answer(_ i: ServerInvite, _ accept: Bool) {
        answering = i.id
        error = nil
        Task {
            defer { answering = nil }
            do { try await state.answer(i, accept: accept) } catch { self.error = error.localizedDescription }
        }
    }
}
