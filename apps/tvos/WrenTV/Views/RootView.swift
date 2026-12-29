import SwiftUI

/// Signed in: the app. Otherwise the sign-in screen. Who's watching, and
/// everything else about profiles, goes over both, and the players over all.
struct RootView: View {
    @Environment(AppState.self) private var state
    @Environment(\.scenePhase) private var phase
    /// When the app was last left.
    @State private var left: Date?

    var body: some View {
        @Bindable var state = state
        let asking = state.profiles.page != nil || state.profiles.greeting != nil
        ZStack {
            WrenBackground()
            if state.restoring {
                WrenSpinner()
            } else if state.user != nil, state.api != nil {
                // Someone else's pages are their own.
                MainView().id(state.user?.id).disabled(asking).accessibilityHidden(asking)
            } else if state.profiles.waiting == nil {
                ConnectView()
            }
            ProfileLayer()
            ToastLayer()
        }
        .onChange(of: state.user?.id) { PageCache.clear() }
        .onChange(of: phase) { _, now in
            if now == .active {
                // Whoever picks the remote up hours later may be someone else.
                if let left, Date().timeIntervalSince(left) > 4 * 3600, state.playing == nil, state.playingLive == nil { Task { await state.askAgain() } }
                left = nil
            } else if left == nil {
                left = Date()
            }
        }
        .fullScreenCover(item: $state.playing) { target in PlayerScreen(target: target).environment(state) }
        .fullScreenCover(item: $state.playingLive) { target in LivePlayerScreen(target: target).environment(state) }
    }
}
