import SwiftUI

/// Opens the page that deletes the Wren TV account. The App Store requires
/// one in any app that can create accounts. Shared with the Apple TV app.
struct DeleteAccountButton: View {
    @State private var showing = false

    var body: some View {
        Button("Delete account", role: .destructive) { showing = true }
            #if os(tvOS)
            .fullScreenCover(isPresented: $showing) { DeleteAccountView().background(Color.black) }
            #else
            .sheet(isPresented: $showing) { NavigationStack { DeleteAccountView() } }
            #endif
    }
}

/// Says what deleting does, and asks for the password.
struct DeleteAccountView: View {
    @Environment(AppState.self) private var state
    @Environment(\.dismiss) private var dismiss
    @State private var password = ""
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        Form {
            Group {
            Section {
                Text("This permanently deletes \(state.accountEmail ?? "your account") and can’t be undone.")
                Text("Servers you own are removed from Wren TV accounts, and the people you share them with lose access. Your media files aren’t touched.")
                Text("Servers other people shared with you keep the watch history you have there. Ask their owners to remove it.")
            }
            Section {
                SecureField("Password", text: $password)
                    .textContentType(.password)
                    .disabled(busy)
                    .accessibilityIdentifier("delete-account-password")
            } header: {
                Text("Enter your password to confirm")
            } footer: {
                if let error {
                    Text(error).foregroundStyle(Color.wrenBad)
                } else {
                    Text("Forgot it? Reset it at watch.wrentv.com first.")
                }
            }
            Section {
                Button(role: .destructive, action: delete) {
                    HStack {
                        Text("Delete account permanently")
                        if busy { Spacer(); ProgressView() }
                    }
                }
                .disabled(password.isEmpty || busy)
                #if os(tvOS)
                Button("Cancel") { dismiss() }.disabled(busy)
                #endif
            }
            }
            #if os(iOS)
            .listRowBackground(Color.wrenPanel)
            #endif
        }
        #if os(iOS)
        .wrenForm()
        #endif
        .navigationTitle("Delete account")
        .interactiveDismissDisabled(busy)
        #if os(tvOS)
        .frame(maxWidth: 1100)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        #else
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() }.disabled(busy) }
        }
        #endif
    }

    private func delete() {
        busy = true
        error = nil
        Task {
            defer { busy = false }
            do {
                // Signs out too, which takes this page away with the rest.
                try await state.deleteAccount(password: password)
                dismiss()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

/// The credits TMDB's and Trakt's terms ask for.
struct DataCredits: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Image("TMDB").resizable().scaledToFit()
                #if os(tvOS)
                .frame(height: 44)
                #else
                .frame(height: 22)
                #endif
                .accessibilityLabel("TMDB")
            Text("This product uses the TMDB API but is not endorsed or certified by TMDB.")
                .font(.footnote)
                .foregroundStyle(.secondary)
            Text(Tracker.traktCredit)
                .font(.footnote)
                .foregroundStyle(.secondary)
        }
        #if os(tvOS)
        .padding(.vertical, 16)
        #endif
        .accessibilityElement(children: .combine)
    }
}
