import SwiftUI

/// Four posters from a list, dimmed, behind the words on the card that opens it.
struct PosterMosaic: View {
    @Environment(AppState.self) private var state
    let posters: [String]

    var body: some View {
        ZStack {
            if posters.count >= 4 {
                VStack(spacing: 0) {
                    HStack(spacing: 0) { piece(posters[0]); piece(posters[1]) }
                    HStack(spacing: 0) { piece(posters[2]); piece(posters[3]) }
                }
            } else if let only = posters.first {
                piece(only)
            }
            if !posters.isEmpty {
                LinearGradient(colors: [.wrenBackground.opacity(0.58), .wrenBackground.opacity(0.8)], startPoint: .top, endPoint: .bottom)
            }
        }
        .accessibilityHidden(true)
    }

    private func piece(_ path: String) -> some View {
        Color.clear.overlay { RemoteImage(url: state.api?.imageURL(path, size: "w300")) }.clipped()
    }
}
