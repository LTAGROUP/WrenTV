import AVKit
import SwiftUI

// What the film player and the live player share.

/// Whether Apple TV's own player is used instead of ours.
enum ApplePlayerChoice {
    static let key = "applePlayer"
    static var on: Bool { UserDefaults.standard.bool(forKey: key) }
}

/// The picture alone. It's Apple's player with its controls off, so the TV
/// still switches to the film's own frame rate and range.
struct PlayerPicture: UIViewControllerRepresentable {
    let player: AVPlayer

    func makeUIViewController(context: Context) -> AVPlayerViewController {
        let c = AVPlayerViewController()
        c.showsPlaybackControls = false
        c.player = player
        // The remote belongs to the controls over it.
        c.view.isUserInteractionEnabled = false
        return c
    }

    func updateUIViewController(_ c: AVPlayerViewController, context: Context) {
        if c.player !== player { c.player = player }
    }
}

/// Darkens the picture behind the controls, in pure black: the app's own ground would light up the bars around the picture.
/// `more` reaches higher, for a row under them.
struct PlayerScrims: View {
    var more = false

    var body: some View {
        LinearGradient(stops: [.init(color: .black.opacity(0.85), location: 0), .init(color: .black.opacity(0), location: 0.22),
                               .init(color: .black.opacity(0), location: more ? 0.3 : 0.6), .init(color: .black.opacity(0.92), location: 1)],
                       startPoint: .top, endPoint: .bottom)
            .animation(.wren(0.3), value: more)
            .allowsHitTesting(false)
    }
}

/// A button on the bar, cream while the remote is on it, with its name over
/// it. Play is always cream, and has a ring instead.
struct PlayerButton: View {
    let symbol: String
    let name: String
    var big = false
    var on = false
    var first = false
    var pull = 0
    var focus: (Bool) -> Void = { _ in }
    /// Told where the button is, for a menu over it.
    let action: (CGRect) -> Void
    @State private var focused = false
    @State private var place = CGRect.zero

    var body: some View {
        let ring: CGFloat = 128, size: CGFloat = big ? 108 : 88
        Press(grow: 1.06, name: name, first: first, pull: pull, onFocus: { focused = $0; focus($0) }, action: { action(place) }) { f in
            Image(systemName: symbol).font(.ui(big ? 46 : 36, .semibold))
                // A play triangle looks left of centre when it's in the centre.
                .offset(x: symbol == "play.fill" ? 4 : 0)
                .foregroundStyle(big || f ? Color.wrenInk : on ? .wrenEmberText : .wrenCream)
                .frame(width: size, height: size)
                .background(big || f ? Color.wrenCream : on ? .wrenEmber.opacity(0.24) : .clear, in: Circle())
                .frame(width: big ? ring : size, height: big ? ring : size)
                .overlay { if big { Circle().strokeBorder(Color.wrenCream, lineWidth: 6).opacity(f ? 1 : 0) } }
        }
        .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { place = $0 }
        .overlay(alignment: .top) {
            Text(name).font(.ui(25, .medium)).foregroundStyle(Color.wrenCream).lineLimit(1).fixedSize()
                .padding(.horizontal, 18).padding(.vertical, 8)
                .background(Color.wrenRaisedHigh, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                .frame(width: 0)
                .offset(y: big ? -58 : -64)
                .opacity(focused ? 1 : 0).animation(.wren(0.2), value: focused)
                .accessibilityHidden(true)
        }
    }
}

/// What's on, at the top.
struct PlayerTitle: View {
    let title: String
    var subtitle: String?
    var live = false
    var paused = false

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 24) {
                Text(title).font(.heading(size: 46)).lineLimit(1)
                if live { if paused { LiveBadge(text: "PAUSED", color: .white.opacity(0.28)) } else { LiveBadge() } }
            }
            if let subtitle, !subtitle.isEmpty { Text(subtitle).font(.ui(29)).foregroundStyle(Color.wrenCream.opacity(0.75)).lineLimit(1) }
        }
        .foregroundStyle(Color.wrenCream)
        .shadow(color: .black.opacity(0.4), radius: 10)
        .accessibilityElement(children: .combine)
    }
}

/// What's happening, over the picture for a moment.
struct PlayerNote: View {
    let text: String
    var done = false
    var busy = false

    var body: some View {
        HStack(spacing: 18) {
            if done { Image(systemName: "checkmark").font(.ui(26, .bold)).foregroundStyle(Color.wrenGood) } else if busy { WrenSpinner(size: 30) }
            Text(text).font(.ui(30, .medium)).lineLimit(1)
        }
        .foregroundStyle(Color.wrenCream)
        .padding(.horizontal, 36).padding(.vertical, 18)
        .background(Color.wrenRaisedHigh.opacity(0.94), in: Capsule())
        .overlay(Capsule().strokeBorder(.white.opacity(0.1), lineWidth: 2))
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.updatesFrequently)
    }
}

/// A spinner in the middle, with why.
struct PlayerWaiting: View {
    let text: String

    var body: some View {
        VStack(spacing: 36) {
            WrenSpinner()
            Text(text).font(.ui(32)).foregroundStyle(Color.wrenMuted).multilineTextAlignment(.center).frame(maxWidth: 960)
        }
    }
}

/// Holds the remote while nothing else is up. OK is its own.
struct PlayerSurface: View {
    let on: Bool
    var pull = 0
    let press: () -> Void

    var body: some View {
        Press(grow: 1, name: "Video", first: on, pull: pull, action: press) { _ in Color.clear.frame(maxWidth: .infinity, maxHeight: .infinity) }
            .disabled(!on)
    }
}
