import SwiftUI
import UIKit

extension View {
    /// Something over the whole screen, like `fullScreenCover`, that decides for
    /// itself what Back on the remote does. SwiftUI's own closes on Back without
    /// asking. The remote stays inside it, and goes back to where it was after.
    /// `input` hears the rest of the remote too, for the players.
    func remoteCover(_ shown: Bool, input: RemoteInput? = nil, back: @escaping () -> Void, @ViewBuilder content: @escaping () -> some View) -> some View {
        background { Presenter(shown: shown, input: input, back: back, content: content).frame(width: 0, height: 0).accessibilityHidden(true) }
    }
}

/// The remote as the players use it: its edges, held or tapped, its play
/// button, and a finger moving on it. What has the focus still gets them too.
@MainActor
final class RemoteInput: NSObject, UIGestureRecognizerDelegate {
    enum Key { case left, right, up, down, play }
    struct Swipe { var began = false, ended = false; var x = 0.0, y = 0.0, speed = 0.0 }

    var press: (Key, _ down: Bool) -> Void = { _, _ in }
    var swipe: (Swipe) -> Void = { _ in }
    /// Set by whatever is shown; nil until it's there.
    var back: (() -> Void)?

    func clear() {
        press = { _, _ in }
        swipe = { _ in }
        back = nil
    }
    private var keys: [ObjectIdentifier: Key] = [:]

    func listen(on view: UIView) {
        for (type, key) in [(UIPress.PressType.leftArrow, Key.left), (.rightArrow, .right), (.upArrow, .up), (.downArrow, .down), (.playPause, .play)] {
            let r = UILongPressGestureRecognizer(target: self, action: #selector(pressed))
            r.minimumPressDuration = 0
            r.allowedPressTypes = [NSNumber(value: type.rawValue)]
            r.cancelsTouchesInView = false
            r.delegate = self
            keys[ObjectIdentifier(r)] = key
            view.addGestureRecognizer(r)
        }
        let pan = UIPanGestureRecognizer(target: self, action: #selector(panned))
        pan.allowedTouchTypes = [NSNumber(value: UITouch.TouchType.indirect.rawValue)]
        pan.cancelsTouchesInView = false
        pan.delegate = self
        view.addGestureRecognizer(pan)
    }

    @objc private func pressed(_ r: UILongPressGestureRecognizer) {
        guard let key = keys[ObjectIdentifier(r)] else { return }
        if r.state == .began { press(key, true) } else if r.state == .ended || r.state == .cancelled || r.state == .failed { press(key, false) }
    }

    @objc private func panned(_ r: UIPanGestureRecognizer) {
        let at = r.translation(in: r.view), v = r.velocity(in: r.view)
        swipe(Swipe(began: r.state == .began, ended: r.state == .ended || r.state == .cancelled, x: at.x, y: at.y, speed: v.x))
    }

    nonisolated func gestureRecognizer(_ a: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith b: UIGestureRecognizer) -> Bool { true }
}

/// What was pressed last, outside menus and players: a player that closes gives
/// the remote back there. Left alone, it lands on the menu.
@MainActor enum LastPress {
    private static var giveBack: (() -> Void)?
    private static var who: ObjectIdentifier?
    /// For when what was pressed is gone: with nothing under the remote, Back would leave the app.
    static var nowhere: (() -> Void)?
    static var playing = false {
        didSet {
            guard oldValue, !playing else { return }
            Task {
                guard ApplePlayerChoice.on else {
                    try? await Task.sleep(for: .milliseconds(60))
                    if !playing { (giveBack ?? nowhere)?() }
                    return
                }
                // Apple's takes its time sliding away, and until it has nothing under it can have the remote.
                for _ in 0..<20 {
                    try? await Task.sleep(for: .milliseconds(250))
                    if playing || on != nil { return }
                    giveBack?()
                }
                nowhere?()
            }
        }
    }
    static func note(_ id: ObjectIdentifier, _ back: @escaping () -> Void) { if !playing { giveBack = back; who = id } }
    /// It's gone: a film that was watched to the end leaves Continue Watching.
    static func forget(_ id: ObjectIdentifier) {
        if who == id { giveBack = nil; who = nil }
        // Not when the remote has moved on: the row it left often goes as the next one settles.
        guard on == id || (on == nil && lost?.0 == id && lost!.1.timeIntervalSinceNow > -0.5) else { return }
        on = nil
        Task {
            try? await Task.sleep(for: .milliseconds(400))
            if on == nil, !playing { nowhere?() }
        }
    }

    /// What has the remote, and what had it last.
    private static var on: ObjectIdentifier?
    private static var lost: (ObjectIdentifier, Date)?
    static func focus(_ id: ObjectIdentifier, _ f: Bool) {
        if f { on = id } else if on == id { on = nil; lost = (id, Date()) }
    }
}

private struct Presenter<Content: View>: UIViewControllerRepresentable {
    let shown: Bool
    let input: RemoteInput?
    let back: () -> Void
    @ViewBuilder let content: () -> Content

    func makeUIViewController(context: Context) -> Anchor { Anchor() }

    func updateUIViewController(_ anchor: Anchor, context: Context) {
        anchor.back = back
        anchor.input = input
        if shown {
            if let cover = anchor.cover {
                cover.rootView = AnyView(content())
                cover.takeRemote()
            } else { anchor.show(AnyView(content())) }
        } else { anchor.hide() }
    }

    static func dismantleUIViewController(_ anchor: Anchor, coordinator: ()) { anchor.hide() }

    /// Presents from where it sits, once that's on the screen.
    final class Anchor: UIViewController {
        var back: () -> Void = {}
        var input: RemoteInput?
        private(set) var cover: CoverController?

        func show(_ root: AnyView) {
            let c = CoverController(rootView: root)
            c.back = { [weak self] in self?.back() }
            c.modalPresentationStyle = .overFullScreen
            c.view.backgroundColor = .clear
            input?.listen(on: c.view)
            c.needsRemote = input == nil
            cover = c
            // Not in the middle of SwiftUI's update.
            DispatchQueue.main.async { [weak self] in self?.present() }
        }

        func hide() {
            guard let c = cover else { return }
            cover = nil
            c.leaving = true
            // From underneath: asked itself, it only closes what it has on top (Apple's Skip Intro).
            DispatchQueue.main.async { c.presentingViewController?.dismiss(animated: false) }
        }

        override func viewDidAppear(_ animated: Bool) {
            super.viewDidAppear(animated)
            present()
        }

        private func present() {
            guard let c = cover, c.presentingViewController == nil, view.window != nil else { return }
            var from: UIViewController = self
            while let up = from.presentedViewController {
                // A menu that's just closing would take this with it (Play in a card's menu).
                if up.isBeingDismissed || (up as? CoverController)?.leaving == true {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { [weak self] in self?.present() }
                    return
                }
                from = up
            }
            from.present(c, animated: false)
        }
    }
}

final class CoverController: UIHostingController<AnyView> {
    var back: () -> Void = {}
    /// On its way out, so nothing new opens from it.
    var leaving = false
    private var pressed = false

    /// A menu always has the remote. A player with its controls away needn't.
    var needsRemote = false
    private var taking: Task<Void, Never>?

    /// Sees that the remote is in here. A key pressed as this opens can leave it
    /// on the page behind, and one menu leading to another can leave it nowhere.
    func takeRemote() {
        guard needsRemote, taking == nil else { return }
        taking = Task { [weak self] in
            for _ in 0..<4 {
                try? await Task.sleep(for: .milliseconds(150))
                guard let self, !self.leaving, self.presentedViewController == nil, self.view.window != nil,
                      let system = UIFocusSystem.focusSystem(for: self) else { continue }
                if let item = system.focusedItem, (self as any UIFocusEnvironment).contains(item) { continue }
                system.requestFocusUpdate(to: self)
            }
            self?.taking = nil
        }
    }

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        takeRemote()
        // UIKit closes what's presented on Back as well, from the view around it.
        var around = view.superview
        while let v = around {
            for r in v.gestureRecognizers ?? [] where r is UITapGestureRecognizer && r.allowedPressTypes == [NSNumber(value: UIPress.PressType.menu.rawValue)] { r.isEnabled = false }
            around = v.superview
        }
    }

    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        if presses.contains(where: { $0.type == .menu }) { pressed = true } else { super.pressesBegan(presses, with: event) }
    }

    override func pressesEnded(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        guard presses.contains(where: { $0.type == .menu }) else { return super.pressesEnded(presses, with: event) }
        if pressed { pressed = false; back() }
    }

    override func pressesCancelled(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        if presses.contains(where: { $0.type == .menu }) { pressed = false } else { super.pressesCancelled(presses, with: event) }
    }
}
