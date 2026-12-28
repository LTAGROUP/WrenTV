import SwiftUI
import Vision
import VisionKit

/// Signs a TV in as this user. Before it knows any server, a TV shows a code
/// and a QR code of watch.wrentv.com/link?code=… (approved with the Wren TV
/// account); a TV connected by address to a server with its own usernames shows
/// <server>/link?code=… instead. Scan either, or type the code.
struct LinkTVView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    @State private var code = ""
    @State private var scanning = false
    @State private var pending: Pending?
    @State private var linked: String?
    @State private var error: String?
    @State private var busy = false

    private func card(@ViewBuilder _ content: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 0) { content() }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.wrenPanel, in: RoundedRectangle(cornerRadius: 16))
    }

    /// The camera, once it's asked for.
    private var camera: some View {
        Group {
            if scanning {
                QRScanner { text in
                    scanning = false
                    if let c = Self.code(from: text) { lookUp(c) } else { error = "That isn’t a Wren TV sign-in code." }
                }
            } else {
                Button { scanning = true } label: {
                    VStack(spacing: 18) {
                        Image(systemName: "qrcode.viewfinder").font(.system(size: 64, weight: .light))
                        Text("Scan the code on your TV").font(.callout.weight(.medium)).foregroundStyle(Color.wrenMuted)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .contentShape(Rectangle())
                }
                .buttonStyle(PlainPress())
            }
        }
        .frame(height: 300)
        .background(Color.wrenRaised)
        .clipShape(RoundedRectangle(cornerRadius: 16))
    }

    private var canScan: Bool { DataScannerViewController.isSupported && DataScannerViewController.isAvailable }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                if let linked {
                    card {
                        Label("\(linked) is signed in as \(state.user == nil ? "you" : state.viewerName)", systemImage: "checkmark.circle.fill").font(.body.weight(.semibold)).foregroundStyle(Color.wrenGood)
                        Button("Sign in another TV") { self.linked = nil; code = "" }.buttonStyle(.glassCapsule).padding(.top, 14)
                    }
                } else {
                    if canScan { camera }
                    card {
                        RowName(canScan ? "Or type the code" : "Type the code on your TV", "On the TV, choose Sign in with your phone.")
                        HStack(spacing: 10) {
                            TextField("Code", text: $code, prompt: Text("ABCD-EFGH").foregroundStyle(Color.wrenFaint))
                                .textInputAutocapitalization(.characters)
                                .autocorrectionDisabled()
                                .font(.body.weight(.semibold).monospaced())
                                .padding(.horizontal, 14).frame(height: 46)
                                .background(Color.wrenBackground, in: RoundedRectangle(cornerRadius: 12))
                                .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(.white.opacity(0.12)))
                                .onSubmit { lookUp(code) }
                            Button("Continue") { lookUp(code) }.buttonStyle(.primaryCapsule).disabled(Self.normalize(code).count < 8 || busy)
                        }
                        .padding(.top, 12)
                        if let error { Text(error).font(.footnote).foregroundStyle(Color.wrenBad).padding(.top, 10) }
                    }
                }
            }
            .frame(maxWidth: 560)
            .padding(.horizontal, m.gutter).padding(.vertical, 12)
            .frame(maxWidth: .infinity, alignment: m.compact ? .center : .leading)
        }
        .scrollDismissesKeyboard(.interactively)
        .navigationTitle("Sign in a TV")
        .alert("Sign in this TV?", isPresented: Binding(get: { pending != nil }, set: { if !$0 { pending = nil } }), presenting: pending) { p in
            Button("Sign In") { approve(p) }
            Button("Cancel", role: .cancel) {}
        } message: { p in
            if p.account {
                Text("\(p.device) will be signed in to your Wren TV account (\(state.accountEmail ?? "this account")) and open your servers.")
            } else {
                Text("\(p.device) will be signed in to \(state.server?.name ?? "this server") as \(state.user == nil ? "you" : state.viewerName).")
            }
        }
    }

    /// Codes are 8 characters; the TV shows them as ABCD-EFGH.
    static func normalize(_ s: String) -> String {
        let alpha = Set("ABCDEFGHJKLMNPQRSTUVWXYZ23456789")
        return String(s.uppercased().filter { alpha.contains($0) })
    }

    /// Takes the code from a scanned link. Only the code is used: the approval
    /// always goes to the server this app is signed in to, never to an address
    /// read from a QR code.
    static func code(from text: String) -> String? {
        if let c = URLComponents(string: text), c.path.hasSuffix("/link"),
           let v = c.queryItems?.first(where: { $0.name == "code" })?.value {
            let n = normalize(v)
            return n.count == 8 ? n : nil
        }
        let n = normalize(text)
        return n.count == 8 && text.count <= 12 ? n : nil
    }

    struct Pending {
        var code: String
        var device: String
        /// An account sign-in code (the TV doesn't know a server yet), not this server's own.
        var account: Bool
    }

    /// The account's access token, when signed in with a Wren TV account.
    private func accountToken() async -> String? {
        guard let auth = state.api?.auth, await auth.accountSession != nil else { return nil }
        return try? await auth.accountToken()
    }

    private func lookUp(_ raw: String) {
        let c = Self.normalize(raw)
        guard c.count == 8, let api = state.api else { return }
        error = nil
        busy = true
        Task {
            defer { busy = false }
            var accountError: Error?
            if let token = await accountToken() {
                do {
                    let d = try await AccountClient(.wrenTV).linkDevice(code: c, check: true, accessToken: token)
                    pending = Pending(code: c, device: d.deviceName.isEmpty ? "TV" : d.deviceName, account: true)
                    return
                } catch {
                    accountError = error
                }
            }
            // Not an account code: one from this server's own sign-in.
            do {
                let info = try await api.pairInfo(c)
                if info.approved {
                    error = "This code was already used. Get a new one on the TV."
                } else {
                    pending = Pending(code: c, device: info.device, account: false)
                }
            } catch {
                self.error = (accountError ?? error).localizedDescription
            }
        }
    }

    private func approve(_ p: Pending) {
        guard let api = state.api else { return }
        Task {
            do {
                if p.account {
                    guard let token = await accountToken() else { return }
                    _ = try await AccountClient(.wrenTV).linkDevice(code: p.code, check: false, accessToken: token)
                } else {
                    try await api.approvePair(p.code)
                }
                linked = p.device
                code = ""
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

/// A camera view that reports the first QR code it sees.
private struct QRScanner: UIViewControllerRepresentable {
    var found: (String) -> Void

    func makeUIViewController(context: Context) -> DataScannerViewController {
        let vc = DataScannerViewController(recognizedDataTypes: [.barcode(symbologies: [.qr])],
                                           qualityLevel: .balanced, isHighlightingEnabled: true)
        vc.delegate = context.coordinator
        try? vc.startScanning()
        return vc
    }

    func updateUIViewController(_ vc: DataScannerViewController, context: Context) {}

    static func dismantleUIViewController(_ vc: DataScannerViewController, coordinator: Coordinator) {
        vc.stopScanning()
    }

    func makeCoordinator() -> Coordinator { Coordinator(found: found) }

    final class Coordinator: NSObject, DataScannerViewControllerDelegate {
        let found: (String) -> Void
        var done = false
        init(found: @escaping (String) -> Void) { self.found = found }

        func dataScanner(_ scanner: DataScannerViewController, didAdd items: [RecognizedItem], allItems: [RecognizedItem]) {
            guard !done else { return }
            for case .barcode(let b) in items {
                if let s = b.payloadStringValue {
                    done = true
                    found(s)
                    return
                }
            }
        }
    }
}
