import AVFoundation
import Combine
import MediaPlayer
import Observation
import UIKit
import VideoToolbox

extension ClientCaps {
    /// What this device can play natively. The server remuxes or converts the rest.
    @MainActor
    static func current() -> ClientCaps {
        var video = ["h264"]
        // The simulator decodes HEVC in software but reports no hardware decoder;
        // claim it anyway so the server remuxes as it would for a real iPhone.
        #if targetEnvironment(simulator)
        video.append("hevc")
        #else
        if VTIsHardwareDecodeSupported(kCMVideoCodecType_HEVC) { video.append("hevc") }
        #endif
        if VTIsHardwareDecodeSupported(kCMVideoCodecType_AV1) { video.append("av1") }
        #if os(tvOS)
        // The TV's HDR formats, as the Apple TV is set to output them.
        let hdr = AVPlayer.eligibleForHDRPlayback
        let dv = AVPlayer.availableHDRModes.contains(.dolbyVision)
        #else
        let screen = UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.screen }.first
        let hdr = (screen?.potentialEDRHeadroom ?? 1) > 1
        let dv = hdr
        #endif
        // FLAC/Opus are omitted on purpose: CoreMedia rejects them in fMP4 HLS, so the
        // server converts them to lossless ALAC instead.
        return ClientCaps(engines: ["avplayer"], nativeVideo: video,
                          nativeAudio: ["aac", "ac3", "eac3", "alac", "mp3"],
                          nativeContainers: ["mp4", "mov"], dolbyVision: dv, hdr: hdr, maxKbps: 0)
    }
}

/// Seconds before an unmarked episode ends that the next-episode popup appears.
private let upNextLead = 30.0

/// A subtitle file drawn over the video by the app, for the subtitle-site
/// downloads: AVPlayer can't add a track to a stream it's already playing.
struct SideSubtitle: Equatable {
    struct Cue: Equatable { var start: Double; var end: Double; var text: String }
    var track: SubtitleTrack
    var cues: [Cue]

    /// Reads WebVTT, which is what the server hands out.
    static func parse(_ vtt: String) -> [Cue] {
        var cues: [Cue] = []
        for block in vtt.replacingOccurrences(of: "\r\n", with: "\n").components(separatedBy: "\n\n") {
            let lines = block.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
            guard let i = lines.firstIndex(where: { $0.contains("-->") }) else { continue }
            let parts = lines[i].components(separatedBy: "-->")
            guard parts.count == 2, let a = clock(parts[0]), let b = clock(parts[1].split(separator: " ").first.map(String.init) ?? "") else { continue }
            let text = lines[(i + 1)...].joined(separator: "\n")
                .replacingOccurrences(of: "<[^>]+>", with: "", options: .regularExpression)
                .replacingOccurrences(of: "&amp;", with: "&").replacingOccurrences(of: "&lt;", with: "<").replacingOccurrences(of: "&gt;", with: ">")
                .trimmingCharacters(in: .whitespacesAndNewlines)
            if !text.isEmpty { cues.append(Cue(start: a, end: b, text: text)) }
        }
        return cues.sorted { $0.start < $1.start }
    }

    private static func clock(_ s: String) -> Double? {
        let f = s.trimmingCharacters(in: .whitespaces).replacingOccurrences(of: ",", with: ".").split(separator: ":").compactMap { Double($0) }
        guard !f.isEmpty else { return nil }
        return f.reduce(0) { $0 * 60 + $1 }
    }

    /// Whether a newer copy has the line at `t` where this one does.
    func agrees(with new: [Cue], at t: Double) -> Bool {
        guard new.count == cues.count, !cues.isEmpty else { return false }
        let i = max(0, (cues.lastIndex { $0.start <= t } ?? 0))
        return abs(cues[i].start - new[i].start) < 0.2
    }

    func text(at t: Double) -> String? {
        // Every cue that has started is checked, since a long one (a sign,
        // a song) can still be up under many short ones; a file's few
        // thousand cues are cheap to scan.
        var lo = 0, hi = cues.count
        while lo < hi { let m = (lo + hi) / 2; if cues[m].start <= t { lo = m + 1 } else { hi = m } }
        let on = cues[..<lo].filter { $0.end > t }.map(\.text)
        return on.isEmpty ? nil : on.joined(separator: "\n")
    }
}

@MainActor
@Observable
final class PlayerModel {
    enum Phase: Equatable {
        case loading
        case pending(String)
        case error(String)
        case playing
        case ended
    }

    /// Containers AVPlayer opens from a file on disk.
    static let playableFileTypes: Set<String> = ["mp4", "m4v", "mov"]

    let api: WrenTVAPI
    /// Signed in, so a download the device can't open can stream instead.
    private let online: Bool
    private(set) var itemId: String
    private(set) var title: String
    private(set) var subtitle: String?
    private var fromStart: Bool
    /// Plays a downloaded file instead of asking the server.
    private var localFile: URL?
    private var localPosition: Double?
    /// Saves the spot in a downloaded copy.
    @ObservationIgnored var onLocalProgress: ((String, Double, Double) -> Void)?

    var phase: Phase = .loading
    var methodLabel = ""
    var avPlayer: AVPlayer?

    var position = 0.0
    var duration = 0.0
    /// Where the viewer sent it, until the picture gets there. The timeline
    /// stays on this spot, and further skips count from it.
    private(set) var seekTarget: Double?
    /// The spot the controls show.
    var shown: Double { seekTarget ?? position }
    var paused = false
    var buffering = false
    /// How far the video is ready to play, for the timeline.
    private(set) var ready = 0.0

    var audioStreams: [MediaStream] = []
    var audioIndex: Int?
    /// Text tracks in the stream (the server's subtitles and any captions in the video).
    var legibleOptions: [AVMediaSelectionOption] = []
    var selectedLegible: AVMediaSelectionOption?
    var upNext: Item?
    /// The item's versions, and the one playing.
    var versions: [MediaVersion] = []
    var fileId: String?

    var chapters: [Chapter] = []
    var markers = Markers()
    /// What the skip button offers right now.
    var skip: Skip?
    /// Set when playback is done and the player should close.
    var closeRequested = false
    /// The episode after this one, looked up when playback starts.
    private(set) var nextEpisode: Item?
    /// The playing episode, once looked up, for the episode list.
    private(set) var episode: Item?
    /// The server can search subtitle sites for this title.
    private(set) var onlineSubtitles = false
    /// Subtitles downloaded from subtitle sites, which the app draws itself.
    private(set) var sideTracks: [SubtitleTrack] = []
    private(set) var sideSubtitle: SideSubtitle?
    /// The side subtitle's line showing now.
    private(set) var sideCue: String?
    /// The last play response, for the stats overlay.
    private(set) var response: PlayResponse?
    /// Every subtitle the server lists for this file.
    private(set) var subtitles: [SubtitleTrack] = []
    /// How many seconds later the viewer has moved the subtitles that are on.
    private(set) var subtitleShift = 0.0
    /// What the stream's own subtitle says now, where the app draws it.
    private(set) var avCue: AttributedString?
    /// The line to draw. Over a TV or in a floating window the system draws it.
    var cue: AttributedString? { elsewhere ? nil : sideCue.map { AttributedString($0) } ?? avCue }
    /// Picture in Picture has the video.
    var floating = false { didSet { drawCues() } }
    /// A TV has it.
    private(set) var external = false { didSet { drawCues() } }
    private var elsewhere: Bool { floating || external }
    /// The download that's on, by its track number.
    var sideOn: Int? { sideSubtitle?.track.index }
    /// What's happening with the subtitles, said over the picture.
    private(set) var subtitleNote: SubtitleNote?
    /// The language the server is finding (or found) subtitles in.
    private(set) var autoLanguage: String?
    /// A word about versions, said over the picture for a moment.
    private(set) var notice: String?
    /// Looking for new versions right now.
    private(set) var looking = false
    /// The viewer's settings, for putting their language first.
    private(set) var prefs: UserPrefs?
    /// The style is being chosen, so there should be a line to see it on.
    var stylingSubtitles = false

    struct SubtitleNote: Equatable { var text: String; var done = false; var busy = true }

    enum Skip: Equatable { case recap, intro, credits }

    /// The chapter playing now.
    var currentChapter: Chapter? { chapters.last(where: { $0.start <= position + 0.01 }) }

    /// The subtitle the viewer had on, kept across stream restarts.
    @ObservationIgnored private var keptSubtitle: String?
    @ObservationIgnored private var sessionId: String?
    @ObservationIgnored private var recovery = RecoveryLimit()
    /// A broken stream is being started again; further errors are the same break.
    @ObservationIgnored private var recovering = false
    @ObservationIgnored private var timing = PlaybackStats()
    /// Where this stream was started, the spot to keep if it never showed a picture.
    @ObservationIgnored private var resumeAt = 0.0
    @ObservationIgnored private var timeObserver: Any?
    @ObservationIgnored private var loadTask: Task<Void, Never>?
    @ObservationIgnored private var progressTask: Task<Void, Never>?
    @ObservationIgnored private var subs: Set<AnyCancellable> = []
    @ObservationIgnored private var endObserver: NSObjectProtocol?
    @ObservationIgnored private var stopped = false
    @ObservationIgnored private var dismissed: Set<Skip> = []
    @ObservationIgnored private var versionsTask: Task<Void, Never>?
    @ObservationIgnored private var remoteTargets: [Any] = []
    /// Paused by the viewer, as opposed to by the system (a screen recording
    /// starting, Control Center, a call), which shouldn't keep it paused.
    @ObservationIgnored private var userPaused = false
    @ObservationIgnored private var resumeObservers: [NSObjectProtocol] = []
    @ObservationIgnored private var cueObserver: Any?
    @ObservationIgnored private var sideRefresh: Task<Void, Never>?
    /// The next play is a retry, and the version that broke partway, if one did.
    @ObservationIgnored private var freshLink = false
    @ObservationIgnored private var failedFile: String?
    /// Looking into a failure, or waiting for the server to come back.
    @ObservationIgnored private var recoveryTask: Task<Void, Never>?
    @ObservationIgnored private var seekID = 0
    @ObservationIgnored private var autoTask: Task<Void, Never>?
    @ObservationIgnored private var noticeTask: Task<Void, Never>?
    @ObservationIgnored private var lookTask: Task<Void, Never>?
    /// The viewer chose subtitles themself, so none are chosen for them.
    @ObservationIgnored private var subtitlesByHand = false
    /// They chose none, which a restarted stream should keep to.
    @ObservationIgnored private var subtitlesOff = false
    /// The download on now was the server's pick for this file.
    @ObservationIgnored private var sideIsAuto = false
    @ObservationIgnored private var cueReader: CueReader?
    @ObservationIgnored private var toggled = Date.distantPast
    /// The system's own player has the picture (Apple TV's), which draws
    /// subtitles itself and has nowhere to say what's happening with them.
    @ObservationIgnored var systemControls = false

    init(target: PlayTarget, api: WrenTVAPI, online: Bool) {
        self.api = api
        self.online = online
        itemId = target.itemId
        title = target.title
        subtitle = target.subtitle
        fromStart = target.fromStart
        fileId = target.fileId
        localFile = target.localFile.map { URL(fileURLWithPath: $0) }
        localPosition = target.localPosition
    }

    var isOffline: Bool { localFile != nil }

    private var spot: Double { seekTarget ?? (timing.firstFrameMs == nil ? resumeAt : position) }
    private var health: PlaybackHealth { PlaybackHealth(sessionId: sessionId, stats: timing) }

    // MARK: Lifecycle

    func start(at override: Double? = nil) {
        loadTask?.cancel()
        loadTask = Task { await run(startAt: override) }
    }

    private func run(startAt: Double?) async {
        phase = .loading
        timing = PlaybackStats()
        resumeAt = startAt ?? 0
        try? AVAudioSession.sharedInstance().setActive(true)
        setUpRemoteCommands()
        if let file = localFile {
            if Self.playableFileTypes.contains(file.pathExtension.lowercased()) {
                methodLabel = "Downloaded"
                startAV(file, start: startAt ?? (fromStart ? 0 : (localPosition ?? 0)), subtitle: nil, direct: true)
                phase = .playing
                startProgressLoop()
                return
            }
            // AVPlayer can't open this container from disk; stream it while connected.
            guard online else {
                phase = .error("This download is a .\(file.pathExtension) file, which \(UIDevice.current.model) can’t play offline. Connect to your server to stream it instead.")
                return
            }
            localFile = nil
            fromStart = fromStart || (localPosition ?? 0) < 1
        }
        var resp: PlayResponse
        // Only the first ask says it's a retry.
        let restarting = freshLink
        var retry = freshLink ? true : nil
        var failed = failedFile
        freshLink = false
        failedFile = nil
        var busy = 0, away = 0
        while true {
            if Task.isCancelled || stopped { return }
            let asked = ContinuousClock.now
            do {
                resp = try await api.play(itemId, PlayRequest(fileId: fileId, audioIndex: audioIndex, caps: .current(), retry: retry, failedFileId: failed))
                retry = nil
                failed = nil
            } catch {
                if Task.isCancelled || stopped { return }
                // The server is full: say so and ask a few more times.
                if let e = error as? WrenTVError, e.status == 429 || e.status == 503, busy < 5 {
                    busy += 1
                    phase = .pending(e.message)
                    try? await Task.sleep(for: .seconds(4))
                    continue
                }
                // Starting a broken stream again while the server restarts.
                if restarting, away < 6, RecoveryLimit.serverAway(error) {
                    away += 1
                    phase = .pending("Reconnecting to the server…")
                    try? await Task.sleep(for: .seconds(5))
                    continue
                }
                phase = .error(error.localizedDescription)
                return
            }
            // A streamed title is still being found: keep the user here and retry.
            if resp.status == "pending" {
                phase = .pending(resp.message ?? "Finding a stream…")
                // One the server already held for a while has the next source on its way.
                try? await Task.sleep(for: max(.seconds(3) - (ContinuousClock.now - asked), .milliseconds(300)))
                continue
            }
            break
        }
        guard let path = resp.url else {
            phase = .error("The server didn’t return a stream.")
            return
        }
        if stopped {
            if let sid = resp.sessionId { await api.stopSession(sid) }
            return
        }
        sessionId = resp.sessionId
        response = resp
        onlineSubtitles = resp.onlineSubtitles ?? false
        // Subtitle-site downloads aren't in the stream; the app draws them.
        subtitles = resp.subtitles ?? []
        sideTracks = subtitles.filter { $0.index >= 10000 && $0.url != nil }
        // Keep the same file when restarting for an audio change.
        fileId = resp.fileId ?? fileId
        versions = resp.versions ?? []
        watchVersions()
        audioStreams = resp.info?.audio ?? []
        if audioIndex == nil { audioIndex = resp.decision?.audioIndex }
        duration = resp.duration ?? 0
        chapters = resp.chapters ?? resp.info?.chapters ?? []
        markers = resp.markers ?? Markers()
        methodLabel = describe(resp)
        let start = startAt ?? (fromStart ? 0 : (resp.resumePosition ?? localPosition ?? 0))
        if resp.method != "direct" {
            // Wait for the server's first segments here: AVPlayer gives up on them after 6 seconds.
            phase = .pending("Starting the stream…")
            let ready = await StreamWarmup.prepare(api.absolute(path), start: start)
            if Task.isCancelled || stopped { return }
            guard ready else {
                fail("The server couldn’t read this stream from its source. Try again, or pick another version.")
                return
            }
        }
        startAV(api.absolute(path), start: start, subtitle: resp.subtitleIndex.flatMap { $0 >= 0 ? $0 : nil }, direct: resp.method == "direct")
        phase = .playing
        startProgressLoop()
        if nextEpisode == nil { Task { nextEpisode = await findNextEpisode() } }
        if prefs == nil { Task { prefs = try? await api.prefs() } }
        guard !systemControls, !subtitlesByHand, sideSubtitle == nil else { return }
        if let lang = resp.autoSubtitles, !lang.isEmpty {
            startAuto(lang)
        } else if let i = resp.subtitleIndex, i >= 0, let t = subtitles.first(where: { $0.index == i }), let lang = t.language, !lang.isEmpty {
            startAuto(lang, track: Self.isPicture(t.codec) ? nil : i)
        }
    }

    /// A streamed title's lookup goes on after play starts: pick up the
    /// versions it finds while it's still looking.
    private func watchVersions() {
        versionsTask?.cancel()
        let id = itemId
        versionsTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(5))
            for _ in 0..<15 {
                guard let self, !Task.isCancelled, let r = try? await self.api.versions(id), id == self.itemId else { return }
                if let v = r.versions, !v.isEmpty { self.versions = v }
                if let f = self.fileId, let m = r.markers?[f] { self.markers = m }
                if r.looking != true { return }
                try? await Task.sleep(for: .seconds(20))
            }
        }
    }

    /// Asks for the versions again, for when the picker opens.
    func refreshVersions() {
        let id = itemId
        Task { [weak self] in
            guard let self, let r = try? await self.api.versions(id), id == self.itemId, let v = r.versions, !v.isEmpty else { return }
            self.versions = v
        }
    }

    func stop() {
        guard !stopped else { return }
        stopped = true
        loadTask?.cancel()
        versionsTask?.cancel()
        lookTask?.cancel()
        noticeTask?.cancel()
        let (pos, dur, sid, item) = (shown, duration, sessionId, itemId)
        let health = self.health
        let api = self.api
        if isOffline { onLocalProgress?(item, pos, dur) }
        Task.detached {
            if pos > 5 { await api.reportProgress(item, position: pos, duration: dur, health: health) }
            if let sid { await api.stopSession(sid) }
        }
        teardown()
        tearDownRemoteCommands()
        MPNowPlayingInfoCenter.default().nowPlayingInfo = nil
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }

    private func teardown() {
        autoTask?.cancel()
        subtitleNote = nil
        seekTarget = nil
        seekID += 1
        avCue = nil
        cueReader = nil
        floating = false
        external = false
        progressTask?.cancel()
        recoveryTask?.cancel()
        recovering = false
        subs = []
        if let endObserver { NotificationCenter.default.removeObserver(endObserver) }
        endObserver = nil
        resumeObservers.forEach(NotificationCenter.default.removeObserver)
        resumeObservers = []
        if let avPlayer {
            avPlayer.pause()
            if let timeObserver { avPlayer.removeTimeObserver(timeObserver) }
            avPlayer.replaceCurrentItem(with: nil)
        }
        timeObserver = nil
        if let cueObserver { avPlayer?.removeTimeObserver(cueObserver) }
        cueObserver = nil
        avPlayer = nil
        legibleOptions = []
        selectedLegible = nil
    }

    // MARK: AVPlayer

    private func startAV(_ url: URL, start: Double, subtitle: Int?, direct: Bool) {
        resumeAt = start
        let item = AVPlayerItem(url: url)
        let player = AVPlayer(playerItem: item)
        player.appliesMediaSelectionCriteriaAutomatically = false
        player.allowsExternalPlayback = true
        if start > 1 {
            player.seek(to: CMTime(seconds: start, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .positiveInfinity)
        }
        if !systemControls {
            let reader = CueReader(now: { [weak item] in item?.currentTime().seconds ?? 0 }) { [weak self] c in MainActor.assumeIsolated { self?.avCue = c } }
            item.add(reader.output)
            cueReader = reader
        }
        #if os(iOS)
        player.publisher(for: \.isExternalPlaybackActive).receive(on: DispatchQueue.main).sink { [weak self] on in
            if self?.external != on { self?.external = on }
        }.store(in: &subs)
        #endif
        avPlayer = player
        timeObserver = player.addPeriodicTimeObserver(forInterval: CMTime(value: 1, timescale: 4), queue: .main) { [weak self] t in
            MainActor.assumeIsolated { self?.tick(t.seconds) }
        }
        ready = 0
        // It goes on filling while the picture is paused.
        item.publisher(for: \.loadedTimeRanges).receive(on: DispatchQueue.main).sink { [weak self, weak item] _ in
            guard let self, let item, self.avPlayer?.currentItem === item else { return }
            let to = (item.ready ?? 0).rounded(.down)
            if to != self.ready { self.ready = to }
        }.store(in: &subs)
        item.publisher(for: \.status).receive(on: DispatchQueue.main).sink { [weak self] status in
            if status == .failed {
                self?.failed(item.error?.localizedDescription ?? "Playback failed")
            }
        }.store(in: &subs)
        NotificationCenter.default.publisher(for: AVPlayerItem.failedToPlayToEndTimeNotification, object: item)
            .receive(on: DispatchQueue.main).sink { [weak self] n in
                let err = n.userInfo?[AVPlayerItemFailedToPlayToEndTimeErrorKey] as? Error
                self?.failed(err?.localizedDescription ?? "Playback failed")
            }.store(in: &subs)
        watchHealth(item, player, &subs)
        player.publisher(for: \.timeControlStatus).receive(on: DispatchQueue.main).sink { [weak self] s in
            self?.buffering = s == .waitingToPlayAtSpecifiedRate
            self?.paused = s == .paused
            self?.updateNowPlaying()
        }.store(in: &subs)
        endObserver = NotificationCenter.default.addObserver(forName: AVPlayerItem.didPlayToEndTimeNotification, object: item, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.finished() }
        }
        userPaused = false
        observeInterruptions()
        if sideSubtitle != nil { watchCues() }
        player.play()
        // The server lists its text tracks in the stream, next to any captions
        // in the video. They start off unless the viewer's language setting
        // picks one (or one was on before a stream restart).
        let kept = keptSubtitle
        keptSubtitle = nil
        let off = sideSubtitle != nil || subtitlesOff
        Task { [weak self] in
            guard let group = try? await item.asset.loadMediaSelectionGroup(for: .legible) else { return }
            // The system adds a transcription of its own to some files, written
            // as it listens. Only some files get it and it ignores the style.
            let options = group.options.filter { !$0.hasMediaCharacteristic(AVMediaCharacteristic(rawValue: "public.machine-generated")) }
            let pick: AVMediaSelectionOption?
            if off {
                pick = nil
            } else if let kept, let same = options.first(where: { $0.displayName == kept }) {
                pick = same
            } else if let subtitle {
                if direct {
                    // A file played directly lists its subtitle tracks in order.
                    let subs = options.filter { $0.mediaType != .closedCaption }
                    pick = subtitle < subs.count ? subs[subtitle] : nil
                } else {
                    // Streams name track index 2 "English (3)"; AVFoundation may add
                    // the language after it ("English (3) - English").
                    let tag = "(\(subtitle + 1))"
                    pick = options.first { $0.displayName.hasSuffix(tag) || $0.displayName.contains(tag + " - ") }
                }
            } else {
                pick = nil
            }
            guard let self, self.avPlayer?.currentItem === item else { return }
            self.avCue = nil
            self.cueReader?.forget()
            item.select(pick, in: group)
            self.legibleOptions = options
            self.selectedLegible = pick
        }
    }

    /// Times the first picture and the rebuffers, and notices a session the
    /// server no longer has (410), which AVPlayer may only log.
    private func watchHealth(_ item: AVPlayerItem, _ player: AVPlayer, _ subs: inout Set<AnyCancellable>) {
        player.publisher(for: \.timeControlStatus).receive(on: DispatchQueue.main).sink { [weak self, weak player] s in
            switch s {
            case .playing: self?.timing.playing()
            case .paused: self?.timing.endStall()
            default: if player?.reasonForWaitingToPlay == .toMinimizeStalls { self?.timing.waiting() }
            }
        }.store(in: &subs)
        NotificationCenter.default.publisher(for: AVPlayerItem.timeJumpedNotification, object: item)
            .receive(on: DispatchQueue.main).sink { [weak self] _ in self?.timing.sought() }.store(in: &subs)
        NotificationCenter.default.publisher(for: AVPlayerItem.newErrorLogEntryNotification, object: item)
            .receive(on: DispatchQueue.main).sink { [weak self, weak item] _ in
                guard let e = item?.errorLog()?.events.last,
                      e.errorStatusCode == 410 || e.errorComment?.contains("HTTP 410") == true else { return }
                self?.failed("The server no longer has this stream.")
            }.store(in: &subs)
    }

    private func tick(_ t: Double) {
        guard t.isFinite else { return }
        position = t
        if let r = cueReader {
            r.played(to: t)
            if r.waiting, selectedLegible != nil {
                let line = r.remembered(at: t)
                if avCue != line { avCue = line }
            }
        }
        if let d = avPlayer?.currentItem?.duration.seconds, d.isFinite, d > 0 { duration = d }
        updateSkip()
    }

    // MARK: Controls

    func togglePause() {
        guard let p = avPlayer else { return }
        p.rate == 0 ? play() : pause()
    }

    /// The remote's play button can arrive both as a press and as a command
    /// from the system: one press, one change.
    func remoteToggle() {
        guard Date().timeIntervalSince(toggled) > 0.35 else { return }
        toggled = Date()
        togglePause()
    }

    /// The frame nearest a time, when the server has them.
    func thumbURL(_ seconds: Double) -> URL? {
        guard !isOffline, let t = response?.thumbs, t.interval > 0 else { return nil }
        return api.absolute("\(t.url)\(max(0, Int((seconds / t.interval).rounded()))).jpg")
    }

    private func play() {
        userPaused = false
        avPlayer?.play()
    }

    private func pause() {
        userPaused = true
        avPlayer?.pause()
    }

    /// Starting a screen recording (and opening Control Center to do it)
    /// interrupts the audio session, and AVPlayer stays paused afterwards.
    /// Pick up again once the app is back, unless the viewer paused.
    private func observeInterruptions() {
        let nc = NotificationCenter.default
        resumeObservers = [
            // Pauses from the PiP window or AirPlay controls count as the viewer's.
            nc.addObserver(forName: AVPlayer.rateDidChangeNotification, object: avPlayer, queue: .main) { [weak self] n in
                guard let p = n.object as? AVPlayer else { return }
                let reason = n.userInfo?[AVPlayer.rateDidChangeReasonKey] as? AVPlayer.RateDidChangeReason
                MainActor.assumeIsolated {
                    if p.rate > 0 { self?.userPaused = false } else if reason == .setRateCalled, self?.stopped == false { self?.userPaused = true }
                }
            },
            nc.addObserver(forName: AVAudioSession.interruptionNotification, object: nil, queue: .main) { [weak self] n in
                guard let raw = n.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt,
                      AVAudioSession.InterruptionType(rawValue: raw) == .ended else { return }
                let opts = (n.userInfo?[AVAudioSessionInterruptionOptionKey] as? UInt).map(AVAudioSession.InterruptionOptions.init) ?? []
                guard opts.contains(.shouldResume) else { return }
                MainActor.assumeIsolated { self?.resumeIfSystemPaused() }
            },
            nc.addObserver(forName: UIApplication.didBecomeActiveNotification, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.resumeIfSystemPaused() }
            },
            nc.addObserver(forName: UIScreen.capturedDidChangeNotification, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.resumeIfSystemPaused() }
            },
        ]
    }

    private func resumeIfSystemPaused() {
        guard !userPaused, !stopped, phase == .playing, let p = avPlayer, p.rate == 0 else { return }
        try? AVAudioSession.sharedInstance().setActive(true)
        p.play()
    }

    func seek(by d: Double) {
        let t = max(0, shown + d)
        seek(to: duration > 0 ? min(t, duration) : t)
    }

    func seek(to t: Double) {
        guard let avPlayer else { return }
        seekID += 1
        let id = seekID
        seekTarget = t
        timing.sought()
        updateNowPlaying()
        avPlayer.seek(to: CMTime(seconds: t, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero) { [weak self] there in
            Task { @MainActor in
                // A newer seek took over: its spot is the one to hold.
                guard let self, there, self.seekID == id else { return }
                self.position = t
                self.seekTarget = nil
                self.updateNowPlaying()
            }
        }
        // Whatever happens, the timeline doesn't stay on a spot that never comes.
        Task { [weak self] in
            try? await Task.sleep(for: .seconds(30))
            if let self, self.seekID == id { self.seekTarget = nil }
        }
    }

    /// Switching audio needs a new stream from the server.
    func selectAudio(_ typeIndex: Int) {
        guard typeIndex != audioIndex else { return }
        audioIndex = typeIndex
        restartStream(at: spot)
    }

    /// The viewer turned on one of the file's own tracks, or subtitles off.
    func selectSubtitle(_ option: AVMediaSelectionOption?) {
        byHand()
        subtitlesOff = option == nil
        clearSideSubtitle()
        guard let item = avPlayer?.currentItem else { return }
        avCue = nil
        cueReader?.forget()
        selectedLegible = option
        Task {
            guard let group = try? await item.asset.loadMediaSelectionGroup(for: .legible), selectedLegible == option else { return }
            item.select(option, in: group)
        }
        // Watch that it loads.
        if !systemControls, let option, let t = track(of: option), let lang = t.language, !lang.isEmpty { startAuto(lang, track: t.index) }
    }

    /// What the server knows about one of the stream's tracks: it names
    /// track 2 "English (3)".
    func track(of o: AVMediaSelectionOption) -> SubtitleTrack? {
        subtitles.first { $0.index < 10000 && (o.displayName.hasSuffix("(\($0.index + 1))") || o.displayName.contains("(\($0.index + 1)) - ")) }
    }

    /// Plays another version of the item from the same spot.
    func selectVersion(_ id: String) {
        guard id != fileId else { return }
        fileId = id
        // Track numbers differ between files; let the server pick again.
        forgetFile()
        restartStream(at: spot)
    }

    /// Another file: its tracks are its own, and a download that fitted the
    /// last one may not fit this.
    private func forgetFile() {
        audioIndex = nil
        subtitleShift = 0
        if sideIsAuto { dropSide() }
    }

    /// This version doesn't work right: the server picks another, from the same spot.
    func tryAnotherVersion() {
        failedFile = fileId
        freshLink = true
        fileId = nil
        forgetFile()
        restartStream(at: spot)
    }

    /// Looks for new versions while this one keeps playing.
    func lookForVersions() {
        guard !looking, !isOffline else { return }
        looking = true
        let id = itemId
        let had = Set(versions.map(\.id))
        say("Looking for new versions…", for: nil)
        lookTask = Task { [weak self, api] in
            do {
                var r = try await api.findVersions(id)
                var misses = 0
                while r.looking == true, misses < 4 {
                    try await Task.sleep(for: .seconds(3))
                    do { r = try await api.versions(id) } catch { misses += 1 }
                }
                guard let self, id == self.itemId, !Task.isCancelled else { return }
                if let v = r.versions, !v.isEmpty { self.versions = v }
                let n = self.versions.filter { !had.contains($0.id) }.count
                self.say(n == 0 ? "Nothing new was found." : "Found \(n) new version\(n == 1 ? "" : "s").")
            } catch {
                if !Task.isCancelled { self?.say(error.localizedDescription, for: 5) }
            }
            if !Task.isCancelled { self?.looking = false }
        }
    }

    /// Says something over the picture for a moment, or until the next word.
    private func say(_ text: String, for seconds: Double? = 3) {
        notice = text
        noticeTask?.cancel()
        guard let seconds else { return }
        noticeTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(seconds))
            if !Task.isCancelled { self?.notice = nil }
        }
    }

    // MARK: Automatic subtitles

    /// Pictures of text (Blu-ray, DVD, broadcast): this player can't show them.
    static func isPicture(_ codec: String?) -> Bool {
        ["hdmv_pgs_subtitle", "dvd_subtitle", "dvb_subtitle", "xsub"].contains(codec ?? "")
    }

    private func byHand() {
        subtitlesByHand = true
        subtitlesOff = false
        sideIsAuto = false
        autoTask?.cancel()
        autoLanguage = nil
        subtitleNote = nil
    }

    /// The system draws the subtitles where the app can't.
    private func drawCues() {
        cueReader?.output.suppressesPlayerRendering = !elsewhere
    }

    /// Has the server find subtitles that fit, and shows what it's doing.
    /// The video never waits for it.
    private func startAuto(_ lang: String, track: Int? = nil, wrong: Bool = false) {
        guard onlineSubtitles, let sid = sessionId else { return }
        autoTask?.cancel()
        autoLanguage = lang
        let id = itemId
        let name = Locale.current.localizedString(forLanguageCode: lang) ?? lang
        if wrong { subtitleNote = SubtitleNote(text: "Finding a better match…") }
        autoTask = Task { [weak self, api] in
            var misses = 0
            var checks = 0
            var tried = wrong
            var got = try? await api.startAutoSubtitles(id, session: sid, language: lang, track: track, wrong: wrong)
            if got == nil {
                // A server from before this: whatever the player shows stays.
                if !Task.isCancelled { self?.subtitleNote = wrong ? SubtitleNote(text: "Another match couldn’t be looked for.", busy: false) : nil }
                try? await Task.sleep(for: .seconds(4))
                if !Task.isCancelled { self?.subtitleNote = nil }
                return
            }
            while let a = got {
                guard let self, !Task.isCancelled, sid == self.sessionId else { return }
                switch a.state {
                case "loading":
                    self.subtitleNote = SubtitleNote(text: "Loading \(name) subtitles…")
                case "searching":
                    if !tried { self.subtitleNote = SubtitleNote(text: track == nil ? "Finding \(name) subtitles…" : "Those didn’t load. Finding the best match online…") }
                case "checking":
                    if let t = a.track, self.autoShown != t.index { await self.showAuto(t) }
                    // They're showing, and a check can take minutes, so it isn't mentioned.
                    checks += 1
                    self.subtitleNote = checks <= 2 ? SubtitleNote(text: "\(name) subtitles are on", done: true, busy: false) : nil
                case "retrying":
                    self.dropSide()
                    if !wrong { self.subtitleNote = SubtitleNote(text: "Those don’t line up. Trying another…") }
                    tried = true
                    checks = 0
                case "on":
                    if let t = a.track, self.autoShown != t.index { await self.showAuto(t) }
                    self.subtitleNote = checks > 2 ? nil : SubtitleNote(text: "\(name) subtitles are on", done: true, busy: false)
                case "none":
                    self.dropSide()
                    self.subtitleNote = SubtitleNote(text: a.message ?? "No subtitles were found.", busy: false)
                default:
                    self.subtitleNote = nil
                }
                guard !Task.isCancelled else { return }
                if a.done {
                    try? await Task.sleep(for: .seconds(a.state == "none" ? 5 : 2.2))
                    if !Task.isCancelled { self.subtitleNote = nil }
                    return
                }
                try? await Task.sleep(for: .seconds(1))
                guard !Task.isCancelled else { return }
                let next = try? await api.autoSubtitles(id, session: sid, language: lang)
                misses = next == nil ? misses + 1 : 0
                if misses > 10 { break }
                got = next ?? a
            }
            if !Task.isCancelled { self?.subtitleNote = nil }
        }
    }

    /// The downloaded track the server picked that's on now.
    private var autoShown: Int? { sideIsAuto ? sideOn : nil }

    private func showAuto(_ t: SubtitleTrack) async {
        dropSide()
        if !sideTracks.contains(where: { $0.index == t.index }) { sideTracks.append(t) }
        try? await turnOnSide(t)
        // Picking one by hand meanwhile wins.
        if !Task.isCancelled { sideIsAuto = sideOn == t.index }
    }

    /// Takes a downloaded subtitle off the picture.
    private func dropSide() {
        sideIsAuto = false
        clearSideSubtitle()
    }

    /// The subtitles on now can be swapped for another match.
    var canSwapSubtitles: Bool { onlineSubtitles && sessionId != nil && (sideOn != nil || selectedLegible != nil) }

    /// The viewer asked for a language the file doesn't have.
    func findSubtitles(_ lang: String) {
        byHand()
        subtitlesByHand = false
        startAuto(lang)
    }

    /// The viewer says the subtitles showing are wrong.
    func wrongSubtitles() {
        let lang = autoLanguage
            ?? sideTracks.first { $0.index == sideOn }?.language
            ?? selectedLegible.flatMap { track(of: $0)?.language }
            ?? prefs?.subtitleLanguage.flatMap { $0.isEmpty ? nil : $0 }
            ?? "en"
        subtitlesByHand = false
        if sideOn != nil {
            dropSide()
        } else if let item = avPlayer?.currentItem {
            selectedLegible = nil
            avCue = nil
            cueReader?.forget()
            Task {
                guard let group = try? await item.asset.loadMediaSelectionGroup(for: .legible), selectedLegible == nil else { return }
                item.select(nil, in: group)
            }
        }
        startAuto(lang, wrong: true)
    }

    /// Starts over after a failure. The failed stream is closed on the server
    /// first, or it keeps reading the source (and holding a stream slot).
    func retry() {
        freshLink = true
        let old = sessionId
        sessionId = nil
        let at = spot
        teardown()
        if let old { Task { await api.stopSession(old) } }
        start(at: at > 0 ? at : nil)
    }

    /// A stream that fails partway is started again from the same spot, a few
    /// times at most: the server resolves a fresh link or plays another version.
    /// A server that stopped answering is waited for instead, since the file
    /// did nothing wrong.
    private func failed(_ message: String) {
        guard phase == .playing, !recovering else { return }
        guard !isOffline else {
            phase = .error(message)
            return
        }
        recovering = true
        let (item, sid) = (itemId, sessionId)
        // The server owner may have stopped it: say so rather than starting again.
        recoveryTask = Task {
            var away = false
            switch await api.report(item, position: spot, duration: duration, paused: true, health: health) {
            case .stopped(let why):
                if !Task.isCancelled, !stopped, item == itemId, sid == sessionId { stoppedByServer(why) }
                return
            case .away:
                away = true
            case .sent:
                // A server that is stopping still answers, but not for streams.
                if let path = response?.url { away = await api.streamState(path) == .away }
            }
            guard !Task.isCancelled else { return }
            recovering = false
            guard !stopped, item == itemId, sid == sessionId, phase == .playing else { return }
            if away {
                waitForServer()
                return
            }
            // Reported with the next play, whether it's this retry or Try Again.
            failedFile = fileId
            if recovery.allow() { retry() } else { fail(message) }
        }
    }

    /// Waits out a server that is restarting or unreachable, then carries on in
    /// the same session. Only one the server no longer has is asked for again.
    private func waitForServer() {
        guard let resp = response, let path = resp.url else {
            retry()
            return
        }
        let at = spot
        let off = sideSubtitle != nil || (!legibleOptions.isEmpty && selectedLegible == nil)
        let kept = selectedLegible?.displayName
        teardown()
        keptSubtitle = kept
        phase = .pending("Waiting for the server…")
        let (item, sid) = (itemId, sessionId)
        recoveryTask = Task {
            let state = await api.waitForStream(path)
            guard !Task.isCancelled, !stopped, item == itemId, sid == sessionId else { return }
            switch state {
            case .there:
                if resp.method != "direct" {
                    _ = await StreamWarmup.prepare(api.absolute(path), start: at)
                    if Task.isCancelled || stopped { return }
                }
                startAV(api.absolute(path), start: at,
                        subtitle: off ? nil : resp.subtitleIndex.flatMap { $0 >= 0 ? $0 : nil }, direct: resp.method == "direct")
                phase = .playing
                startProgressLoop()
            case .gone:
                // It may be gone because the server owner stopped it.
                let outcome = await api.report(item, position: at, duration: duration, health: health)
                guard !Task.isCancelled, !stopped, item == itemId, sid == sessionId else { return }
                if case .stopped(let why) = outcome {
                    sessionId = nil
                    phase = .error(why)
                } else {
                    retry()
                }
            default:
                phase = .error("Couldn’t reach the server.")
            }
        }
    }

    /// Gives up on this stream, telling the server why.
    private func fail(_ message: String) {
        if !isOffline, sessionId != nil {
            let (api, item, pos, dur) = (api, itemId, spot, duration)
            let report = PlaybackHealth(sessionId: sessionId, stats: timing, error: message)
            Task { await api.reportProgress(item, position: pos, duration: dur, health: report) }
        }
        phase = .error(message)
    }

    /// The server owner stopped this stream from the dashboard.
    private func stoppedByServer(_ message: String) {
        guard phase == .playing else { return }
        sessionId = nil
        // Stopped on purpose: the file didn't fail.
        failedFile = nil
        teardown()
        phase = .error(message)
    }

    private func restartStream(at pos: Double) {
        keptSubtitle = selectedLegible?.displayName
        let old = sessionId
        sessionId = nil
        teardown()
        if let old { Task { await api.stopSession(old) } }
        start(at: pos)
    }

    // MARK: Lock screen & Control Center

    private func setUpRemoteCommands() {
        guard remoteTargets.isEmpty else { return }
        let c = MPRemoteCommandCenter.shared()
        remoteTargets = [
            c.playCommand.addTarget { [weak self] _ in self?.play(); return .success },
            c.pauseCommand.addTarget { [weak self] _ in self?.pause(); return .success },
            c.togglePlayPauseCommand.addTarget { [weak self] _ in self?.remoteToggle(); return .success },
            c.skipForwardCommand.addTarget { [weak self] _ in self?.seek(by: 10); return .success },
            c.skipBackwardCommand.addTarget { [weak self] _ in self?.seek(by: -10); return .success },
            c.changePlaybackPositionCommand.addTarget { [weak self] e in
                guard let e = e as? MPChangePlaybackPositionCommandEvent else { return .commandFailed }
                self?.seek(to: e.positionTime)
                return .success
            },
        ]
        c.skipForwardCommand.preferredIntervals = [10]
        c.skipBackwardCommand.preferredIntervals = [10]
    }

    private func tearDownRemoteCommands() {
        let c = MPRemoteCommandCenter.shared()
        for cmd in [c.playCommand, c.pauseCommand, c.togglePlayPauseCommand, c.skipForwardCommand,
                    c.skipBackwardCommand, c.changePlaybackPositionCommand] as [MPRemoteCommand] {
            cmd.removeTarget(nil)
        }
        remoteTargets = []
    }

    private func updateNowPlaying() {
        guard avPlayer != nil else { return }
        var info: [String: Any] = [
            MPMediaItemPropertyTitle: subtitle ?? title,
            MPNowPlayingInfoPropertyElapsedPlaybackTime: shown,
            MPNowPlayingInfoPropertyPlaybackRate: paused ? 0.0 : 1.0,
            MPNowPlayingInfoPropertyMediaType: MPNowPlayingInfoMediaType.video.rawValue,
        ]
        if subtitle != nil { info[MPMediaItemPropertyAlbumTitle] = title }
        if duration > 0 { info[MPMediaItemPropertyPlaybackDuration] = duration }
        MPNowPlayingInfoCenter.default().nowPlayingInfo = info
    }

    // MARK: Chapters & skipping

    func seek(toChapter c: Chapter) { seek(to: c.start) }

    private func updateSkip() {
        let t = position
        // An episode with no credits marker counts down over its last
        // seconds instead, so it can still roll on to the next.
        let credits = markers.credits ?? (nextEpisode != nil && duration >= 300 ? TimeRange(start: duration - upNextLead, end: duration + 1) : nil)
        // Seeking back before a marker offers it again.
        if let r = markers.recap, t < r.start { dismissed.remove(.recap) }
        if let i = markers.intro, t < i.start { dismissed.remove(.intro) }
        if let c = credits, t < c.start - 1 { dismissed.remove(.credits) }

        var next: Skip?
        if let r = markers.recap, t >= r.start, t < r.end - 1, !dismissed.contains(.recap) {
            next = .recap
        } else if let i = markers.intro, t >= i.start, t < i.end - 1, !dismissed.contains(.intro) {
            next = .intro
        } else if let c = credits, t >= c.start, t < c.end - 1, !dismissed.contains(.credits) {
            next = .credits
        }
        if skip != next { skip = next }
    }

    func skipRecap() {
        guard let r = markers.recap else { return }
        dismissed.insert(.recap)
        skip = nil
        seek(to: r.end)
    }

    func skipIntro() {
        guard let i = markers.intro else { return }
        dismissed.insert(.intro)
        skip = nil
        seek(to: i.end)
    }

    /// Skips the credits: the next episode when there is one, else the end.
    func skipCredits() {
        dismissed.insert(.credits)
        skip = nil
        if nextEpisode != nil {
            upNext = nextEpisode
            playNext()
        } else {
            finished()
            closeRequested = true
        }
    }

    /// Keeps watching the credits.
    func dismissCredits() {
        dismissed.insert(.credits)
        skip = nil
    }

    /// The episode after this one: the next in its season, else the first of
    /// the next season.
    private func findNextEpisode() async -> Item? {
        guard let d = try? await api.item(itemId), d.item.kind == "episode" else { return nil }
        let ep = d.item
        if ep.id == itemId { episode = ep }
        if let pid = ep.parentId, let season = try? await api.item(pid),
           let n = (season.children ?? []).filter({ $0.episodeNumber > ep.episodeNumber }).min(by: { $0.episodeNumber < $1.episodeNumber }) {
            return n
        }
        guard let sid = ep.showId, let show = try? await api.item(sid),
              let s = (show.children ?? []).filter({ $0.seasonNumber > ep.seasonNumber }).min(by: { $0.seasonNumber < $1.seasonNumber }),
              let sd = try? await api.item(s.id) else { return nil }
        return (sd.children ?? []).min(by: { $0.episodeNumber < $1.episodeNumber })
    }

    // MARK: Progress & up next

    private func startProgressLoop() {
        progressTask?.cancel()
        progressTask = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(10))
                guard let self, !Task.isCancelled else { return }
                guard self.position > 5 else { continue }
                if self.isOffline {
                    if !self.paused { self.onLocalProgress?(self.itemId, self.position, self.duration) }
                    continue
                }
                // Reported while paused too, so the dashboard shows it paused.
                if let msg = await self.api.reportProgress(self.itemId, position: self.position, duration: self.duration, paused: self.paused, health: self.health) {
                    self.stoppedByServer(msg)
                }
            }
        }
    }

    private func finished() {
        guard phase == .playing else { return }
        phase = .ended
        let (api, id, dur, health) = (api, itemId, duration, self.health)
        if let n = nextEpisode { upNext = n }
        Task {
            await api.reportProgress(id, position: dur, duration: dur, health: health)
            if upNext != nil { return }
            if let d = try? await api.item(id), d.item.kind == "episode", let showId = d.item.showId,
               let show = try? await api.item(showId), let next = show.nextEpisode, next.id != id {
                upNext = next
            }
        }
    }

    func playNext() {
        guard let next = upNext else { return }
        // Moving on counts as finishing this one.
        let (api, id, dur, health) = (api, itemId, duration, self.health)
        if phase == .playing { Task { await api.reportProgress(id, position: dur, duration: dur, health: health) } }
        switchTo(next)
    }

    /// Plays another episode picked from the episode list.
    func playEpisode(_ ep: Item) {
        guard ep.id != itemId else { return }
        let (api, id, pos, dur, health) = (api, itemId, position, duration, self.health)
        if phase == .playing, pos > 5 { Task { await api.reportProgress(id, position: pos, duration: dur, health: health) } }
        switchTo(ep)
    }

    private func switchTo(_ next: Item) {
        freshLink = false
        failedFile = nil
        episode = nil
        subtitlesByHand = false
        subtitlesOff = false
        sideIsAuto = false
        autoLanguage = nil
        lookTask?.cancel()
        looking = false
        noticeTask?.cancel()
        notice = nil
        subtitles = []
        sideTracks = []
        sideRefresh?.cancel()
        subtitleShift = 0
        sideSubtitle = nil
        sideCue = nil
        localFile = nil // the next episode streams from the server
        localPosition = nil
        let old = sessionId
        sessionId = nil
        teardown()
        if let old { Task { await api.stopSession(old) } }
        itemId = next.id
        subtitle = "\(next.episodeLabel) · \(next.title)"
        upNext = nil
        nextEpisode = nil
        dismissed = []
        skip = nil
        chapters = []
        markers = Markers()
        fromStart = false
        fileId = nil
        versions = []
        audioIndex = nil
        keptSubtitle = nil
        position = 0
        start()
    }

    // MARK: Episodes

    /// A season's episodes, or a show's seasons.
    func children(_ id: String) async -> [Item] {
        (try? await api.item(id).children) ?? []
    }

    // MARK: Subtitle sites

    /// Searches the subtitle sites for this title; throws when the search fails.
    func searchOnlineSubtitles(languages: String? = nil) async throws -> [OnlineSubtitle] {
        try await api.searchOnlineSubtitles(itemId, languages: languages).results ?? []
    }

    /// Downloads a subtitle the search found and shows it.
    func addOnlineSubtitle(_ sub: OnlineSubtitle) async throws {
        let track = try await api.fetchOnlineSubtitle(itemId, sub, sessionId: sessionId)
        sideTracks.removeAll { $0.index == track.index }
        sideTracks.append(track)
        try await showSideSubtitle(track)
    }

    /// Turns on a subtitle-site download the viewer picked.
    func showSideSubtitle(_ track: SubtitleTrack) async throws {
        byHand()
        try await turnOnSide(track)
    }

    /// Turns on a download, in place of the stream's subtitles.
    private func turnOnSide(_ track: SubtitleTrack) async throws {
        guard let url = track.url else { return }
        let (text, complete) = try await api.subtitleText(url)
        try Task.checkCancellation()
        let cues = SideSubtitle.parse(text)
        guard !cues.isEmpty else { throw WrenTVError(message: "That subtitle file is empty.") }
        if let item = avPlayer?.currentItem, let group = try? await item.asset.loadMediaSelectionGroup(for: .legible) {
            item.select(nil, in: group)
            selectedLegible = nil
        }
        if sideOn != track.index { subtitleShift = 0 }
        sideSubtitle = SideSubtitle(track: track, cues: cues)
        watchCues()
        if !complete { refreshSide(track, last: text) }
    }

    /// The server answers at once with the subtitle moved onto the file's
    /// timing as far as it can tell yet (it reads the file's own subtitle
    /// track as the file plays), so it's asked again until it's done.
    private func refreshSide(_ track: SubtitleTrack, last: String?) {
        sideRefresh?.cancel()
        guard let url = track.url else { return }
        sideRefresh = Task { [weak self, api] in
            var last = last, misses = 0
            while !Task.isCancelled, misses < 5 {
                try? await Task.sleep(for: .seconds(4))
                guard let got = try? await api.subtitleText(url) else { misses += 1; continue }
                guard let self, !Task.isCancelled else { return }
                if got.0 != last {
                    last = got.0
                    if !self.sideChanged(track, got.0) { return }
                }
                if got.1 { return }
            }
        }
    }

    /// Shows a newer copy of the subtitle; false once it's no longer on.
    private func sideChanged(_ track: SubtitleTrack, _ text: String) -> Bool {
        guard sideSubtitle?.track == track else { return false }
        let cues = SideSubtitle.parse(text)
        // Better timing where the viewer is takes the place of their own.
        if let had = sideSubtitle, !had.agrees(with: cues, at: position - subtitleShift) { subtitleShift = 0 }
        if !cues.isEmpty { sideSubtitle = SideSubtitle(track: track, cues: cues) }
        return true
    }

    /// Only those the app draws can be moved: the system times the stream's own.
    var canMoveSubtitles: Bool { sideSubtitle != nil }

    func moveSubtitles(by d: Double) {
        guard let side = sideSubtitle else { return }
        subtitleShift = SubtitleShift.moved(subtitleShift, by: d)
        if let now = avPlayer?.currentTime().seconds { sideCue = side.text(at: now - subtitleShift) }
    }

    func clearSideSubtitle() {
        sideRefresh?.cancel()
        subtitleShift = 0
        sideSubtitle = nil
        sideCue = nil
        if let cueObserver { avPlayer?.removeTimeObserver(cueObserver) }
        cueObserver = nil
    }

    private func watchCues() {
        guard let player = avPlayer, cueObserver == nil else { return }
        cueObserver = player.addPeriodicTimeObserver(forInterval: CMTime(value: 1, timescale: 10), queue: .main) { [weak self] t in
            MainActor.assumeIsolated {
                guard let self, let side = self.sideSubtitle else { return }
                let line = side.text(at: t.seconds - self.subtitleShift)
                if line != self.sideCue { self.sideCue = line }
            }
        }
    }

    // MARK: Stats

    /// What the stats overlay shows: how the title is playing right now.
    func stats() -> [(String, String)] {
        var r = PlaybackRows()
        r.method = methodLabel
        r.offline = isOffline
        r.response = response
        r.version = versions.first { $0.id == fileId }?.label
        r.audioIndex = audioIndex
        r.subtitles = sideSubtitle.map { "\($0.track.label) · Found online" } ?? selectedLegible.map { track(of: $0)?.label ?? $0.displayName }
        r.markers = markers.source
        if let item = avPlayer?.currentItem { r.read(item) }
        return r.all
    }

    private func describe(_ r: PlayResponse) -> String {
        var parts: [String] = []
        switch r.method {
        case "direct": parts.append("Direct Play")
        case "remux": parts.append("Direct Stream")
        case "transcode": parts.append("Transcode")
        default: break
        }
        if let v = r.info?.video?.first {
            if let h = v.hdr, !h.isEmpty { parts.append(v.dvProfile.map { "\(h) P\($0)" } ?? h) }
        }
        if let a = r.info?.audio?.first(where: { $0.typeIndex == r.decision?.audioIndex }) {
            parts.append(r.decision?.audioCodec == "alac" && a.codec != "alac" ? "\(a.codecLabel) → ALAC" : a.codecLabel)
        }
        return parts.joined(separator: " · ")
    }
}
