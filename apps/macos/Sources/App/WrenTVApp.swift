import Sparkle
import SwiftUI

struct PlayTarget: Codable, Hashable {
    var itemId: String
    var title: String
    var subtitle: String?
    var fromStart = false
    /// A specific version (file) to play; nil lets the server choose.
    var fileId: String?
    /// A downloaded copy on this Mac, played without the server.
    var localFile: String?
    var localPosition: Double?
}

@main
struct WrenTVApp: App {
    @State private var state = AppState()
    /// Checks for a new version at every start; see SUFeedURL in project.yml.
    private let updater = SPUStandardUpdaterController(startingUpdater: true, updaterDelegate: nil, userDriverDelegate: nil)

    init() {
        WrenFonts.register()
        URLCache.shared = URLCache(memoryCapacity: 96 << 20, diskCapacity: 1 << 30)
        ScrollActivity.start()
        // Left to itself Sparkle checks once a day, so starting the app sooner
        // than that found nothing. It only speaks up when there's an update.
        if updater.updater.automaticallyChecksForUpdates { updater.updater.checkForUpdatesInBackground() }
    }

    var body: some Scene {
        WindowGroup("Wren TV", id: "main") {
            RootView()
                .environment(state)
                .frame(minWidth: 980, minHeight: 620)
                .preferredColorScheme(.dark)
        }
        // The menu runs along the top of the pages, with the window's
        // buttons in its corner.
        .windowStyle(.hiddenTitleBar)
        .defaultSize(width: 1320, height: 840)
        .commands {
            CommandGroup(after: .appInfo) {
                Button("Check for Updates…") { updater.checkForUpdates(nil) }
                if state.user != nil, !state.isKids {
                    Button("Sign Out") { state.signOut() }
                }
            }
        }

        Window("Downloads", id: "downloads") {
            DownloadsWindow()
                .environment(state)
                .frame(minWidth: 720, minHeight: 480)
                .preferredColorScheme(.dark)
        }
        .windowStyle(.hiddenTitleBar)
        .defaultSize(width: 980, height: 680)
        .keyboardShortcut("j", modifiers: [.command, .option])

        Settings {
            SettingsWindow()
                .environment(state)
                .preferredColorScheme(.dark)
        }
    }
}
