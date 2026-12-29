import SwiftUI

/// What the remote does in the player. With the controls away, OK shows them
/// on Pause (a second OK pauses), and left and right move through the film.
/// Down from the buttons opens the season's episodes. Back puts away
/// whatever is showing, then leaves.
@MainActor
@Observable
final class PlayerDesk {
    let model: PlayerModel
    @ObservationIgnored let close: () -> Void

    private(set) var up = false
    private(set) var shelf = false
    var stats = false
    /// Where the viewer is looking for a spot, before going there.
    private(set) var scrub: Double?
    /// Found by swiping, which waits for OK: a brush of the remote shouldn't move the film.
    private(set) var waitsForOK = false
    /// The controls opened to move through the film, so they start on the timeline.
    private(set) var toLine = false
    /// Counts each time the controls open, which are made anew.
    private(set) var opened = 0
    private(set) var pullPicture = 0
    private(set) var pullEpisodes = 0
    var menuOpen = false { didSet { if menuOpen != oldValue { touch() } } }

    @ObservationIgnored private var line = false
    @ObservationIgnored private var button: String?
    @ObservationIgnored private var landed = Date.distantPast
    @ObservationIgnored private var entered = false
    @ObservationIgnored private var hiding: Task<Void, Never>?
    @ObservationIgnored private var jump: Task<Void, Never>?
    @ObservationIgnored private var repeating: Task<Void, Never>?
    @ObservationIgnored private var swiped = (x: 0.0, used: false)

    init(model: PlayerModel, close: @escaping () -> Void) {
        self.model = model
        self.close = close
    }

    var playing: Bool { model.phase == .playing }
    /// The next episode is offered over the credits.
    var credits: Bool { playing && model.skip == .credits && model.nextEpisode != nil }
    var at: Double { scrub ?? model.shown }

    // MARK: Showing and hiding

    func show(onLine: Bool = false) {
        guard playing else { return }
        if !up {
            toLine = onLine
            opened += 1
            up = true
        }
        touch()
    }

    func hide() {
        hiding?.cancel()
        stopScrub()
        shelf = false
        guard up else { return }
        up = false
        line = false
        button = nil
        pullPicture += 1
    }

    /// Something was pressed: the controls stay a while longer.
    func touch(for seconds: Double = 5) {
        hiding?.cancel()
        guard up, !menuOpen, !shelf, !model.paused else { return }
        hiding = Task {
            try? await Task.sleep(for: .seconds(seconds))
            if !Task.isCancelled { hide() }
        }
    }

    func pausedChanged() { touch(for: model.paused ? 5 : 3) }

    func phaseChanged() { if !playing { hide(); pullPicture += 1 } }

    func openShelf(_ open: Bool) {
        guard open != shelf, !open || model.episode != nil else { return }
        shelf = open
        entered = false
        if !open { pullEpisodes += 1 }
        touch()
    }

    // MARK: Where the remote is

    func onLine(_ on: Bool) {
        line = on
        if on { landed = Date() } else if waitsForOK { stopScrub() }
        touch()
    }

    func on(_ name: String, _ focused: Bool) {
        if focused {
            button = name
            landed = Date()
            // Up out of the episodes closes them.
            if shelf, entered { openShelf(false) }
        } else if button == name {
            button = nil
            if shelf {
                Task {
                    try? await Task.sleep(for: .milliseconds(80))
                    if shelf, button == nil { entered = true }
                }
            }
        }
        touch()
    }

    // MARK: The remote

    func ok() {
        switch model.skip {
        case .recap: model.skipRecap()
        case .intro: model.skipIntro()
        case .credits: model.skipCredits()
        case nil: show()
        }
    }

    func okOnLine() {
        touch()
        if scrub != nil { go() } else { model.togglePause() }
    }

    func press(_ key: RemoteInput.Key, _ down: Bool) {
        guard down else {
            repeating?.cancel()
            return
        }
        touch()
        guard playing else { return }
        switch key {
        case .play:
            model.remoteToggle()
            show()
        case .left, .right:
            if !up {
                // The credits' card has the remote.
                if credits { return }
                show(onLine: true)
            } else if !line { return }
            hold(key == .left ? -1 : 1)
        case .up:
            show()
        case .down:
            // The press that brought the remote down to the buttons isn't also this one.
            if !up { show() } else if button != nil, !shelf, Date().timeIntervalSince(landed) > 0.25 { openShelf(true) }
        }
    }

    /// Ten seconds a tap, and faster the longer it's held.
    private func hold(_ way: Double) {
        repeating?.cancel()
        waitsForOK = false
        move(way * 10)
        repeating = Task {
            try? await Task.sleep(for: .milliseconds(420))
            var n = 0
            while !Task.isCancelled, n < 600 {
                n += 1
                move(way * (n < 6 ? 10 : n < 16 ? 30 : n < 30 ? 60 : 120))
                try? await Task.sleep(for: .milliseconds(110))
            }
        }
    }

    private func move(_ by: Double) {
        guard model.duration > 0 else { return }
        scrub = min(max((scrub ?? model.shown) + by, 0), model.duration - 1)
        touch()
        jump?.cancel()
        guard !waitsForOK else { return }
        // The jump comes a moment after the last press, not at every stop on the way.
        jump = Task {
            try? await Task.sleep(for: .milliseconds(800))
            if !Task.isCancelled { go() }
        }
    }

    private func go() {
        guard let t = scrub else { return }
        stopScrub()
        model.seek(to: t)
    }

    private func stopScrub() {
        jump?.cancel()
        repeating?.cancel()
        scrub = nil
        waitsForOK = false
    }

    func swipe(_ s: RemoteInput.Swipe) {
        if s.began { swiped = (s.x, false) }
        guard playing, !swiped.used else { return }
        touch()
        if !up {
            guard !credits, max(abs(s.x), abs(s.y)) > 160 else { return }
            swiped.used = true
            show(onLine: abs(s.x) > abs(s.y))
        } else if line {
            let dx = s.x - swiped.x
            // A finger resting or going up and down moves nothing.
            if scrub == nil, abs(s.x) < 60 || abs(s.x) < abs(s.y) * 1.5 { return }
            swiped.x = s.x
            waitsForOK = true
            // A slow swipe across is a couple of minutes; a flick goes much further.
            move(dx / 1920 * 150 * (1 + min(abs(s.speed) / 1200, 6)))
        } else if s.ended, button != nil, !shelf, s.y > 260, s.y > abs(s.x) * 2, Date().timeIntervalSince(landed) > 0.4 {
            openShelf(true)
        }
    }

    func back() {
        if scrub != nil { stopScrub(); touch() }
        else if shelf { openShelf(false) }
        else if up { hide() }
        else if credits { model.dismissCredits(); pullPicture += 1 }
        else { close() }
    }

    func stop() {
        hiding?.cancel()
        stopScrub()
    }
}
