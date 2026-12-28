import SwiftUI

/// Opens a title the server doesn't have yet: adds it to the streaming
/// library, then shows it like any other item.
struct StreamTitleView: View {
    @Environment(AppState.self) private var state
    let route: StreamTitleRoute
    @State private var item: Item?
    @State private var error: String?

    var body: some View {
        Group {
            if let item {
                ItemDetailView(itemId: item.id, seed: item)
            } else if let error {
                ContentUnavailableView("Couldn't open \(route.title)", systemImage: "exclamationmark.triangle", description: Text(error))
            } else {
                VStack(spacing: 16) {
                    WrenSpinner()
                    Text("Opening \(route.title)…").font(.system(size: 14)).foregroundStyle(Color.wrenMuted)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .task(id: route) {
            do {
                item = try await state.api?.addStreamTitle(tmdbId: route.tmdbId, mediaType: route.mediaType)
                await state.reloadLibraries()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}
