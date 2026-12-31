import AVKit
import SwiftUI

// What the film player and the live player share, drawn over the picture.

/// How much room the player has. An iPad (and an open iPhone Duo) puts the
/// playing buttons in the bar like the Mac; an iPhone puts them, bigger, in
/// the middle of the picture, or under it when it's upright.
enum PlayerShape {
    case wide, sideways, upright

    init(_ size: CGSize) {
        self = min(size.width, size.height) >= 600 ? .wide : size.width > size.height ? .sideways : .upright
    }

    var margin: CGFloat {
        switch self {
        case .wide: 28
        case .sideways: 10
        case .upright: 16
        }
    }
}

/// Darkens the picture behind the controls. Pure black: the app's own ground would light up the bars around the picture.
struct PlayerScrims: View {
    let shape: PlayerShape

    var body: some View {
        ZStack {
            LinearGradient(stops: [.init(color: .black.opacity(0.85), location: 0), .init(color: .black.opacity(0), location: 0.26),
                                   .init(color: .black.opacity(0), location: 0.55), .init(color: .black.opacity(0.92), location: 1)],
                           startPoint: .top, endPoint: .bottom)
            // The buttons are on the picture itself here.
            if shape == .sideways { Color.black.opacity(0.28) }
        }
        .ignoresSafeArea()
        .allowsHitTesting(false)
    }
}

/// The way back, what's on, and where to show it.
struct PlayerTopBar: View {
    let title: String
    let subtitle: String?
    var live = false
    let shape: PlayerShape
    /// Whether there's a picture to send somewhere.
    var picture = true
    @Binding var fill: Bool
    let pip: AVPictureInPictureController?
    let close: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            RoundButton("chevron.left", "Back", action: close)
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 8) {
                    Text(title).font(.heading(size: shape == .wide ? 20 : 17)).lineLimit(1)
                    if live {
                        Text("LIVE").font(.system(size: 10.5, weight: .bold)).foregroundStyle(.white)
                            .padding(.horizontal, 6).padding(.vertical, 2).background(Color.wrenLive, in: RoundedRectangle(cornerRadius: 5))
                            .fixedSize()
                    }
                }
                if let subtitle, !subtitle.isEmpty {
                    Text(subtitle).font(.system(size: 13.5)).foregroundStyle(Color.wrenCream.opacity(0.75)).lineLimit(1)
                }
            }
            .shadow(color: .black.opacity(0.4), radius: 6)
            .padding(.leading, 4)
            Spacer(minLength: 4)
            if picture {
                if let pip, AVPictureInPictureController.isPictureInPictureSupported() {
                    RoundButton("pip.enter", "Picture in picture", size: 42, filled: false) { pip.startPictureInPicture() }
                }
                AirPlayButton().frame(width: 42, height: 42)
                RoundButton(fill ? "arrow.down.right.and.arrow.up.left" : "arrow.up.left.and.arrow.down.right",
                            fill ? "Show the whole picture" : "Fill the screen", size: 42, filled: false) { withAnimation(.wren()) { fill.toggle() } }
            }
        }
        .padding(.horizontal, shape.margin)
        .padding(.top, shape == .wide ? 14 : 8)
    }
}

/// Play, with a step either side: 10 seconds, or a channel.
struct Transport: View {
    let paused: Bool
    var big = true
    let back: (symbol: String, name: String, go: () -> Void)
    let ahead: (symbol: String, name: String, go: () -> Void)
    var canStep = true
    let toggle: () -> Void

    var body: some View {
        HStack(spacing: big ? 40 : 14) {
            step(back)
            Button(action: toggle) {
                Image(systemName: paused ? "play.fill" : "pause.fill")
                    .font(.system(size: big ? 30 : 21)).contentTransition(.symbolEffect(.replace))
                    // A play triangle looks left of centre when it's in the centre.
                    .offset(x: paused ? (big ? 2 : 1.5) : 0)
                    .foregroundStyle(Color.wrenInk)
                    .frame(width: big ? 70 : 54, height: big ? 70 : 54)
                    .background(Color.wrenCream, in: Circle())
                    .contentShape(Circle())
            }
            .buttonStyle(PlainPress())
            .accessibilityLabel(paused ? "Play" : "Pause")
            step(ahead)
        }
        .fixedSize()
    }

    private func step(_ s: (symbol: String, name: String, go: () -> Void)) -> some View {
        Button(action: s.go) {
            Image(systemName: s.symbol).font(.system(size: big ? 27 : 20, weight: .medium))
                .foregroundStyle(Color.wrenCream)
                .frame(width: big ? 54 : 44, height: big ? 54 : 44)
                .background(Color.black.opacity(big ? 0.45 : 0), in: Circle())
                .contentShape(Circle())
        }
        .buttonStyle(PlainPress())
        .disabled(!canStep)
        .opacity(canStep ? 1 : 0.35)
        .accessibilityLabel(s.name)
    }
}

/// The controls along the bottom, arranged for the room there is.
struct PlayerDeck<Line: View, Times: View, Play: View, Buttons: View>: View {
    let shape: PlayerShape
    @ViewBuilder let line: Line
    @ViewBuilder let times: Times
    @ViewBuilder let play: Play
    @ViewBuilder let buttons: Buttons

    var body: some View {
        VStack(spacing: 0) {
            line
            switch shape {
            case .wide:
                // Play stays in the middle, whatever is on either side of it.
                HStack(spacing: 14) {
                    HStack { times }.frame(maxWidth: .infinity, alignment: .leading)
                    play
                    HStack(spacing: 8) { buttons }.frame(maxWidth: .infinity, alignment: .trailing)
                }
                .padding(.top, 4)
            case .sideways:
                HStack(spacing: 4) {
                    times
                    Spacer(minLength: 8)
                    buttons
                }
            case .upright:
                times.frame(maxWidth: .infinity)
                play.padding(.top, 14)
                HStack(spacing: 0) {
                    Group { buttons }.frame(maxWidth: .infinity)
                }
                .padding(.top, 18)
            }
        }
        .padding(.horizontal, shape.margin)
        .padding(.bottom, shape == .sideways ? 2 : 12)
    }
}

/// One of the player's menus: at the side of a phone held sideways, along
/// the bottom of an upright one, over the buttons on an iPad.
struct PlayerSheet<Content: View>: View {
    let shape: PlayerShape
    let room: CGSize
    let close: () -> Void
    @ViewBuilder let content: () -> Content

    var body: some View {
        let ground = RoundedRectangle(cornerRadius: 18, style: .continuous)
        MenuPanel(width: shape == .upright ? .infinity : 330, limit: limit, content: content)
            .environment(\.closeMenu, close)
            .background(menuGround.opacity(0.97), in: ground)
            .clipShape(ground)
            .overlay(ground.strokeBorder(.white.opacity(0.1)))
            .shadow(color: .black.opacity(0.5), radius: 24, y: 12)
            .padding(.horizontal, shape == .upright ? 10 : shape.margin)
            .padding(.bottom, shape == .wide ? 96 : 8)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: shape == .upright ? .bottom : .bottomTrailing)
            .transition(.opacity.combined(with: .offset(y: 14)))
            .accessibilityAction(.escape, close)
    }

    private var limit: CGFloat {
        switch shape {
        case .wide: min(560, room.height * 0.66)
        case .sideways: room.height - 16
        case .upright: room.height * 0.62
        }
    }
}

/// What's happening, said near the top of the picture.
struct PlayerNote: View {
    let text: String
    var done = false
    var busy = false

    var body: some View {
        HStack(spacing: 9) {
            if done {
                Image(systemName: "checkmark").font(.system(size: 12, weight: .bold)).foregroundStyle(Color.wrenGood)
            } else if busy {
                ProgressView().controlSize(.small)
            }
            Text(text).font(.system(size: 14, weight: .medium)).multilineTextAlignment(.center)
        }
        .foregroundStyle(Color.wrenCream)
        .padding(.horizontal, 16).padding(.vertical, 8)
        .frame(minHeight: 38)
        .background(Color.wrenRaised.opacity(0.94), in: RoundedRectangle(cornerRadius: 19))
        .overlay(RoundedRectangle(cornerRadius: 19).strokeBorder(.white.opacity(0.1)))
        .padding(.horizontal, 20)
        .allowsHitTesting(false)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.updatesFrequently)
    }
}

/// The video itself, on an AVPlayerLayer so Picture in Picture works with
/// the app's own controls.
struct VideoLayerView: UIViewRepresentable {
    let player: AVPlayer
    let fill: Bool
    @Binding var pip: AVPictureInPictureController?
    /// Told when the floating window takes the video, and gives it back.
    var floating: (Bool) -> Void = { _ in }

    final class LayerView: UIView {
        override class var layerClass: AnyClass { AVPlayerLayer.self }
        var playerLayer: AVPlayerLayer { layer as! AVPlayerLayer }
    }

    final class Floater: NSObject, AVPictureInPictureControllerDelegate {
        var floating: (Bool) -> Void = { _ in }
        func pictureInPictureControllerWillStartPictureInPicture(_ c: AVPictureInPictureController) { floating(true) }
        func pictureInPictureControllerDidStopPictureInPicture(_ c: AVPictureInPictureController) { floating(false) }
        func pictureInPictureController(_ c: AVPictureInPictureController, failedToStartPictureInPictureWithError error: any Error) { floating(false) }
        /// The player is still open underneath, so there's nothing to put back.
        func pictureInPictureController(_ c: AVPictureInPictureController,
                                        restoreUserInterfaceForPictureInPictureStopWithCompletionHandler done: @escaping (Bool) -> Void) { done(true) }
    }

    func makeCoordinator() -> Floater { Floater() }

    func makeUIView(context: Context) -> LayerView {
        let v = LayerView()
        v.backgroundColor = .black
        v.playerLayer.player = player
        v.playerLayer.videoGravity = fill ? .resizeAspectFill : .resizeAspect
        let controller = AVPictureInPictureController(playerLayer: v.playerLayer)
        controller?.canStartPictureInPictureAutomaticallyFromInline = true
        controller?.delegate = context.coordinator
        context.coordinator.floating = floating
        DispatchQueue.main.async { pip = controller }
        return v
    }

    func updateUIView(_ v: LayerView, context: Context) {
        context.coordinator.floating = floating
        if v.playerLayer.player !== player { v.playerLayer.player = player }
        let gravity: AVLayerVideoGravity = fill ? .resizeAspectFill : .resizeAspect
        if v.playerLayer.videoGravity != gravity { v.playerLayer.videoGravity = gravity }
    }
}

struct AirPlayButton: UIViewRepresentable {
    func makeUIView(context: Context) -> AVRoutePickerView {
        let v = AVRoutePickerView()
        v.tintColor = UIColor(Color.wrenCream)
        v.activeTintColor = UIColor(Color.wrenEmberText)
        v.prioritizesVideoDevices = true
        return v
    }

    func updateUIView(_ v: AVRoutePickerView, context: Context) {}
}
