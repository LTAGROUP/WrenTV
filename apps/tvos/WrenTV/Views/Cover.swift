import SwiftUI
import UIKit

extension View {
    /// Something over the whole screen, like `fullScreenCover`, that decides for
    /// itself what Back on the remote does. SwiftUI's own closes on Back without
    /// asking. The remote stays inside it, and goes back to where it was after.
    func remoteCover(_ shown: Bool, back: @escaping () -> Void, @ViewBuilder content: @escaping () -> some View) -> some View {
        background { Presenter(shown: shown, back: back, content: content).frame(width: 0, height: 0).accessibilityHidden(true) }
    }
}

private struct Presenter<Content: View>: UIViewControllerRepresentable {
    let shown: Bool
    let back: () -> Void
    @ViewBuilder let content: () -> Content

    func makeUIViewController(context: Context) -> Anchor { Anchor() }

    func updateUIViewController(_ anchor: Anchor, context: Context) {
        anchor.back = back
        if shown {
            if let cover = anchor.cover { cover.rootView = AnyView(content()) } else { anchor.show(AnyView(content())) }
        } else { anchor.hide() }
    }

    static func dismantleUIViewController(_ anchor: Anchor, coordinator: ()) { anchor.hide() }

    /// Presents from where it sits, once that's on the screen.
    final class Anchor: UIViewController {
        var back: () -> Void = {}
        private(set) var cover: CoverController?

        func show(_ root: AnyView) {
            let c = CoverController(rootView: root)
            c.back = { [weak self] in self?.back() }
            c.modalPresentationStyle = .overFullScreen
            c.view.backgroundColor = .clear
            cover = c
            // Not in the middle of SwiftUI's update.
            DispatchQueue.main.async { [weak self] in self?.present() }
        }

        func hide() {
            guard let c = cover else { return }
            cover = nil
            DispatchQueue.main.async { if c.presentingViewController != nil { c.dismiss(animated: false) } }
        }

        override func viewDidAppear(_ animated: Bool) {
            super.viewDidAppear(animated)
            present()
        }

        private func present() {
            guard let c = cover, c.presentingViewController == nil, view.window != nil else { return }
            var from: UIViewController = self
            while let up = from.presentedViewController, !up.isBeingDismissed { from = up }
            from.present(c, animated: false)
        }
    }
}

final class CoverController: UIHostingController<AnyView> {
    var back: () -> Void = {}
    private var pressed = false

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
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
