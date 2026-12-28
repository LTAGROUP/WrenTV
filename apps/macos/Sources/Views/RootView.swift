import SwiftUI

struct RootView: View {
    @Environment(AppState.self) private var state

    var body: some View {
        ZStack {
            Group {
                if state.restoring {
                    WrenSpinner().frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if state.profiles.waiting != nil {
                    Color.clear
                } else if state.user == nil {
                    ConnectView()
                } else {
                    // Everything starts over for each person.
                    MainView().id(state.user?.id)
                }
            }
            // The page waits underneath as it was, out of reach.
            .disabled(covered || asking)
            .accessibilityHidden(covered || asking)
            ProfileLayer()
            PlayerLayer()
        }
        .background(Color.wrenBackground.ignoresSafeArea())
        .toolbar(removing: .title)
        .background(WindowSetup(buttonsHidden: covered))
    }

    private var asking: Bool { state.profiles.page != nil || state.profiles.greeting != nil }
    private var covered: Bool { state.playing != nil || state.live != nil }
}

/// Whatever's playing, filling the window.
struct PlayerLayer: View {
    @Environment(AppState.self) private var state

    var body: some View {
        ZStack {
            if let target = state.playing {
                PlayerView(target: target) { state.playing = nil }
                    .id(target)
                    .transition(.opacity)
            } else if let target = state.live {
                LivePlayerView(target: target) { state.live = nil }
                    .id(target)
                    .transition(.opacity)
            }
        }
        .animation(.easeOut(duration: 0.25), value: state.playing)
        .animation(.easeOut(duration: 0.25), value: state.live)
    }
}

/// Puts the window's own buttons in the menu's corner, and hides them while
/// something plays.
struct WindowSetup: NSViewRepresentable {
    var buttonsHidden = false
    /// How far down the buttons' middle is.
    var middle: CGFloat = 32

    func makeNSView(context: Context) -> Setup { Setup() }

    func updateNSView(_ v: Setup, context: Context) {
        v.middle = middle
        v.hide = buttonsHidden
        v.place()
    }

    final class Setup: NSView {
        var middle: CGFloat = 32
        var hide = false
        private var watching: [NSObjectProtocol] = []

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            watching.forEach(NotificationCenter.default.removeObserver)
            watching = []
            guard let window else { return }
            window.titlebarAppearsTransparent = true
            window.titlebarSeparatorStyle = .none
            for name in [NSWindow.didResizeNotification, NSWindow.didExitFullScreenNotification, NSWindow.didEnterFullScreenNotification,
                         NSWindow.didBecomeKeyNotification, NSWindow.didResignKeyNotification] {
                watching.append(NotificationCenter.default.addObserver(forName: name, object: window, queue: .main) { [weak self] _ in
                    MainActor.assumeIsolated { self?.place() }
                })
            }
            DispatchQueue.main.async { self.place() }
        }

        func place() {
            guard let window else { return }
            let buttons = [NSWindow.ButtonType.closeButton, .miniaturizeButton, .zoomButton].compactMap(window.standardWindowButton)
            buttons.forEach { $0.isHidden = hide }
            // Full screen keeps the title bar in a window of its own.
            guard !window.styleMask.contains(.fullScreen), let bar = buttons.first?.superview, let box = bar.superview else { return }
            let height = middle * 2
            var f = box.frame
            f.size.height = height
            f.origin.y = window.frame.height - height
            if box.frame != f { box.frame = f }
            for (i, b) in buttons.enumerated() {
                let at = NSPoint(x: 19 + CGFloat(i) * 20, y: (bar.bounds.height - b.frame.height) / 2)
                if b.frame.origin != at { b.setFrameOrigin(at) }
            }
        }
    }
}

struct ConnectView: View {
    @Environment(AppState.self) private var state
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

    var body: some View {
        VStack(spacing: 0) {
            Image("Lockup").resizable().scaledToFit().frame(height: 46)
                .accessibilityLabel("Wren TV")
                .padding(.bottom, 34)
            VStack(alignment: .leading, spacing: 14) {
                step
                if let error {
                    Text(error).font(.system(size: 13.5)).foregroundStyle(Color.wrenBad).fixedSize(horizontal: false, vertical: true)
                }
            }
            .padding(30)
            .frame(width: 440)
            .background(Color.wrenCream.opacity(0.05), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 20, style: .continuous).strokeBorder(.white.opacity(0.08)))
            Group {
                if state.account != nil && !byAddress {
                    Button("Connect by address instead") { byAddress = true; error = nil }
                } else if !byAddress {
                    Button("Connect to a server by address") { byAddress = true; error = nil }
                } else if !connected {
                    Button(state.account != nil ? "Back to your servers" : "Sign in with a Wren TV account instead") { byAddress = false; error = nil }
                } else if let server = state.server, server.usesAccounts, state.accessIssue == nil {
                    if useUsername {
                        Button("Sign in with a Wren TV account instead") { useUsername = false; error = nil }
                    } else if server.localAccounts == true {
                        Button("Have a username for this server? Sign in with it") { useUsername = true; error = nil }
                    }
                }
            }
            .buttonStyle(.quietLink)
            .padding(.top, 20)
            if !state.downloads.items.isEmpty {
                OpenDownloadsButton(count: state.downloads.items.filter { $0.status == .done }.count).padding(.top, 10)
            }
        }
        .foregroundStyle(Color.wrenCream)
        .padding(.vertical, 60)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background {
            // The mark's own warmth, low in the window.
            RadialGradient(colors: [.wrenEmber.opacity(0.22), .clear], center: UnitPoint(x: 0.5, y: 1.15), startRadius: 0, endRadius: 760)
                .ignoresSafeArea()
        }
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
            LoginField("192.168.1.10:32500", text: $address, submit: connect)
            wide("Connect", action: connect).disabled(address.isEmpty || busy)
        } else if let server = state.server {
            HStack(spacing: 10) {
                Image(systemName: "server.rack").font(.system(size: 14)).foregroundStyle(Color.wrenEmberText)
                Text(server.name).font(.system(size: 14, weight: .semibold)).lineLimit(1)
                Spacer(minLength: 8)
                Button("Change") { connected = false; state.accessIssue = nil }.buttonStyle(.softCapsule)
            }
            .padding(.leading, 14).padding(.trailing, 8).frame(height: 50)
            .background(Color.wrenCream.opacity(0.06), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            .padding(.bottom, 4)
            if let issue = state.accessIssue {
                accessIssueView(issue)
            } else if server.usesAccounts && !useUsername {
                accountForm
            } else {
                localForm(server)
            }
        }
    }

    /// The step's one main action, across the card.
    private func wide(_ title: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 9) {
                if busy { ProgressView().controlSize(.small).environment(\.colorScheme, .light) }
                Text(title)
            }
            .frame(maxWidth: .infinity)
        }
        .buttonStyle(.primaryCapsule)
        .padding(.top, 4)
    }

    /// The account's servers, once signed in to a Wren TV account.
    @ViewBuilder
    private var serverPicker: some View {
        HStack(alignment: .firstTextBaseline) {
            LoginHeading("Your servers", state.accountEmail)
            Spacer(minLength: 8)
            RoundButton("arrow.clockwise", "Refresh", size: 34) { Task { await state.loadAccountServers() } }
        }
        InviteList()
        if let servers = state.accountServers {
            if servers.isEmpty && state.accountInvites.isEmpty {
                LoginNote("No servers yet. Install Wren TV on a computer and claim it with this account, or ask a server's owner to share it with \(state.accountEmail ?? "this email").")
            }
            ForEach(servers) { s in
                Button { open(s) } label: { serverRow(s) }
                    .buttonStyle(PlainPress())
                    .disabled(opening != nil)
            }
        } else if let e = state.accountServersError {
            Text(e).font(.system(size: 13.5)).foregroundStyle(Color.wrenBad)
        } else {
            WrenSpinner(size: 30).frame(maxWidth: .infinity).padding(.vertical, 18)
        }
        if let issue = state.accessIssue { LoginNote(issue) }
        Button("Sign out") { state.signOut() }.buttonStyle(.softCapsule).padding(.top, 4)
    }

    private func serverRow(_ s: AccountServer) -> some View {
        HStack(spacing: 14) {
            Image(systemName: "server.rack").font(.system(size: 17)).foregroundStyle(Color.wrenEmberText).frame(width: 26)
            VStack(alignment: .leading, spacing: 2) {
                Text(s.name).font(.system(size: 15, weight: .semibold)).lineLimit(1)
                Text(serverDetail(s)).font(.system(size: 12.5)).foregroundStyle(Color.wrenMuted).lineLimit(1)
            }
            Spacer(minLength: 8)
            if opening == s.id {
                ProgressView().controlSize(.small)
            } else {
                Image(systemName: "chevron.right").font(.system(size: 12, weight: .bold)).foregroundStyle(Color.wrenMuted)
            }
        }
        .padding(.horizontal, 16).frame(height: 64)
        .background(Color.wrenCream.opacity(0.06))
        .hoverLift(cornerRadius: 14)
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
        LoginHeading(creating ? "Create your account" : "Sign in", creating ? "One Wren TV account works on every device." : "With your Wren TV account.")
        if creating { LoginField("Name", text: $name, kind: .name) }
        LoginField("Email", text: $email, kind: .username)
        LoginField("Password", text: $password, kind: creating ? .newPassword : .password, secret: true, submit: accountSignIn)
        wide(creating ? "Create account" : "Sign in", action: accountSignIn)
            .disabled(email.isEmpty || password.isEmpty || (creating && name.isEmpty) || busy)
        if let notice { LoginNote(notice) }
        Button(creating ? "Already have an account? Sign in" : "New to Wren TV? Create an account") {
            creating.toggle()
            error = nil
            notice = nil
        }
        .buttonStyle(.quietLink)
        .frame(maxWidth: .infinity)
    }

    @ViewBuilder
    private func localForm(_ server: ServerInfo) -> some View {
        if server.needsOwner {
            LoginHeading("Create the owner account", "Whoever has it runs this server.")
        } else {
            LoginHeading("Sign in", server.usesAccounts ? "With the username the server's admin gave you." : nil)
        }
        LoginField("Username", text: $username, kind: .username)
        LoginField("Password", text: $password, kind: .password, secret: true, submit: signIn)
        wide(server.needsOwner ? "Create account" : "Sign in", action: signIn)
            .disabled(username.isEmpty || password.isEmpty || busy)
    }

    @ViewBuilder
    private func accessIssueView(_ issue: String) -> some View {
        LoginHeading("Not quite there", state.accountEmail)
        LoginNote(issue)
        InviteList()
        wide("Check again") {
            busy = true
            Task { await state.retryAccess(); busy = false }
        }
        .disabled(busy)
        HStack(spacing: 8) {
            if state.server?.setupRequired == true, let url = state.serverURL {
                Button("Open in browser") { NSWorkspace.shared.open(url) }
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
                self.error = "Couldn't reach server: \(error.localizedDescription)"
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

private struct LoginHeading: View {
    let title: String
    let detail: String?
    init(_ title: String, _ detail: String? = nil) { self.title = title; self.detail = detail }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title).font(.heading(size: 26))
            if let detail, !detail.isEmpty { Text(detail).font(.system(size: 14)).foregroundStyle(Color.wrenMuted).fixedSize(horizontal: false, vertical: true) }
        }
        .padding(.bottom, 6)
    }
}

private struct LoginNote: View {
    let text: String
    init(_ text: String) { self.text = text }
    var body: some View {
        Text(text).font(.system(size: 13.5)).foregroundStyle(Color.wrenMuted).lineSpacing(2).fixedSize(horizontal: false, vertical: true)
    }
}

/// A line to type in, the height of the button under it.
private struct LoginField: View {
    let title: String
    @Binding var text: String
    var kind: NSTextContentType?
    var secret = false
    var submit: () -> Void
    @FocusState private var focused: Bool

    init(_ title: String, text: Binding<String>, kind: NSTextContentType? = nil, secret: Bool = false, submit: @escaping () -> Void = {}) {
        self.title = title
        _text = text
        self.kind = kind
        self.secret = secret
        self.submit = submit
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
        let prompt = Text(title).foregroundStyle(Color.wrenMuted)
        Group {
            if secret { SecureField(title, text: $text, prompt: prompt) } else { TextField(title, text: $text, prompt: prompt) }
        }
        .textFieldStyle(.plain)
        .textContentType(kind)
        .font(.system(size: 15))
        .focused($focused)
        .onSubmit(submit)
        .padding(.horizontal, 16).frame(height: 46)
        .background(Color.wrenBackground.opacity(0.6), in: shape)
        .overlay(shape.strokeBorder(focused ? Color.wrenCream.opacity(0.45) : .white.opacity(0.12), lineWidth: focused ? 1.5 : 1))
        .contentShape(shape)
        .onTapGesture { focused = true }
        .animation(.wren(0.18), value: focused)
    }
}

/// Downloads play offline, so they're reachable before connecting.
private struct OpenDownloadsButton: View {
    @Environment(\.openWindow) private var openWindow
    let count: Int

    var body: some View {
        Button { openWindow(id: "downloads") } label: {
            Label("Watch downloads\(count > 0 ? " (\(count))" : "")", systemImage: "arrow.down.circle")
        }
        .buttonStyle(.quietLink)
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
            VStack(alignment: .leading, spacing: 8) {
                Text("Invites").font(.heading(size: 17))
                LoginNote("Only accept servers from people you know.")
                ForEach(state.accountInvites) { i in
                    VStack(alignment: .leading, spacing: 12) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(i.server_name).font(.system(size: 15, weight: .semibold)).lineLimit(1)
                            Text("From \(i.from)").font(.system(size: 12.5)).foregroundStyle(Color.wrenMuted)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        HStack(spacing: 8) {
                            Button("Accept") { answer(i, true) }.buttonStyle(PrimaryCapsuleStyle(height: 36))
                            Button("Decline") { answer(i, false) }.buttonStyle(.softCapsule)
                            if answering == i.id { ProgressView().controlSize(.small) }
                        }
                        .disabled(answering != nil)
                    }
                    .padding(16)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Color.wrenCream.opacity(0.06), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                }
            }
            .padding(.bottom, 6)
        }
        if let error { Text(error).font(.system(size: 13.5)).foregroundStyle(Color.wrenBad) }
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
