import AVFoundation
import AppKit
import Combine
import Observation
import VideoToolbox

extension ClientCaps {
    /// What this Mac can play natively. Anything else goes to libmpv or the server.
    static func current() -> ClientCaps {
        var video = ["h264"]
        if VTIsHardwareDecodeSupported(kCMVideoCodecType_HEVC) { video.append("hevc") }
        if VTIsHardwareDecodeSupported(kCMVideoCodecType_AV1) { video.append("av1") }
        let edr = NSScreen.screens.map(\.maximumPotentialExtendedDynamicRangeColorComponentValue).max() ?? 1
        let hdr = edr > 1.0
        // FLAC/Opus are omitted on purpose: CoreMedia rejects them in fMP4 HLS, so the
        // server converts them to lossless ALAC instead.
        return ClientCaps(engines: ["avplayer", "mpv"], nativeVideo: video,
                          nativeAudio: ["aac", "ac3", "eac3", "alac", "mp3"],
                          nativeContainers: ["mp4", "mov"], dolbyVision: hdr, hdr: hdr, maxKbps: 0)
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

    let api: WrenTVAPI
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
    var engine = "avplayer"
    var methodLabel = ""
    var avPlayer: AVPlayer?
    var mpv: MPVController?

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
    @ObservationIgnored private var lastSpeed = 0.0
    var volume: Float = 1
    var muted = false

    var audioStreams: [MediaStream] = []
    var audioIndex: Int?
    var subtitles: [SubtitleTrack] = []
    var mpvTracks: [MPVTrack] = []
    /// AVPlayer's subtitle choices: the text tracks the server lists in the
    /// stream, and any captions in the video.
    var avSubtitles: [AVMediaSelectionOption] = []
    var avSubtitle: AVMediaSelectionOption?
    var upNext: Item?
    /// The item's versions, and the one playing.
    var versions: [MediaVersion] = []
    var fileId: String?
    /// The episode row under the controls, which keeps them up, and the stats panel.
    var shelfOpen = false
    var statsOpen = false

    var chapters: [Chapter] = []
    var markers = Markers()
    /// What the skip button offers right now.
    var skip: Skip?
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

    struct SubtitleNote: Equatable { var text: String; var done = false; var busy = true }

    /// Set when playback is done and the player should close.
    var closeRequested = false
    /// The episode after this one, looked up when playback starts.
    private(set) var nextEpisode: Item?
    /// This episode, for the episode list; nil for a movie.
    private(set) var episode: Item?
    /// The server can search the subtitle sites for this title.
    private(set) var onlineSubtitles = false
    /// Subtitles downloaded from the sites for this session.
    private(set) var sideTracks: [SubtitleTrack] = []
    /// The download shown over the video on the native player (mpv loads
    /// them as its own tracks), and the line showing now.
    private(set) var sideSubtitle: SideSubtitle?
    /// How many seconds later the viewer has moved the subtitles that are on.
    private(set) var subtitleShift = 0.0
    /// What mpv has loaded of a download, once the server was asked again.
    @ObservationIgnored private var loadedSide: SideSubtitle?
    private(set) var sideCue: String?
    /// What the stream's own subtitle says now; the app draws that too.
    private(set) var avCue: AttributedString?
    var cue: AttributedString? { sideCue.map { AttributedString($0) } ?? avCue }
    @ObservationIgnored private var cueReader: CueReader?
    /// The style is being chosen, so there should be a line to see it on.
    var stylingSubtitles = false
    /// The last play response, for the stats panel.
    @ObservationIgnored private var response: PlayResponse?

    enum Skip: Equatable { case recap, intro, credits }

    /// The chapter playing now.
    var currentChapter: Chapter? { chapters.last(where: { $0.start <= position + 0.01 }) }

    /// The AVKit subtitle the viewer had on, kept across stream restarts.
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
    @ObservationIgnored private var statusSub: AnyCancellable?
    @ObservationIgnored private var healthSubs: Set<AnyCancellable> = []
    @ObservationIgnored private var endObserver: NSObjectProtocol?
    @ObservationIgnored private var avSubtitleGroup: AVMediaSelectionGroup?
    @ObservationIgnored private var mpvLayer: MPVLayer?
    @ObservationIgnored private var pendingMPVLoad: (URL, Double)?
    @ObservationIgnored private var stopped = false
    @ObservationIgnored private var dismissed: Set<Skip> = []
    @ObservationIgnored private var versionsTask: Task<Void, Never>?
    @ObservationIgnored private var cueObserver: Any?
    @ObservationIgnored private var sideRefresh: Task<Void, Never>?
    /// The next play request asks for a new link: the last one failed.
    @ObservationIgnored private var freshLink = false
    /// The version that failed, so the server tries another first.
    @ObservationIgnored private var failedFile: String?
    @ObservationIgnored private var seekID = 0
    @ObservationIgnored private var autoTask: Task<Void, Never>?
    @ObservationIgnored private var noticeTask: Task<Void, Never>?
    @ObservationIgnored private var lookTask: Task<Void, Never>?
    /// The viewer chose subtitles themself, so none are chosen for them.
    @ObservationIgnored private var subtitlesByHand = false
    /// The download on now was the server's pick for this file.
    @ObservationIgnored private var sideIsAuto = false
    /// Looking into a failure, or waiting for the server to come back.
    @ObservationIgnored private var recoveryTask: Task<Void, Never>?

    init(target: PlayTarget, api: WrenTVAPI) {
        self.api = api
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
        if let localFile {
            // mpv plays any container, so downloads never need the server.
            engine = "mpv"
            methodLabel = "Downloaded"
            startMPV(localFile, start: startAt ?? (fromStart ? 0 : (localPosition ?? 0)), audioTrack: nil, subtitleTrack: nil)
            phase = .playing
            startProgressLoop()
            return
        }
        var resp: PlayResponse
        // Only the first answered ask says it's a retry.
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
                var req = PlayRequest(fileId: fileId, audioIndex: audioIndex, caps: .current())
                req.retry = retry
                req.failedFileId = failed
                resp = try await api.play(itemId, req)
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
            phase = .error("The server didn't return a stream.")
            return
        }
        if stopped {
            if let sid = resp.sessionId { await api.stopSession(sid) }
            return
        }
        sessionId = resp.sessionId
        ready = 0
        lastSpeed = 0
        response = resp
        onlineSubtitles = resp.onlineSubtitles ?? false
        sideTracks = (resp.subtitles ?? []).filter { $0.index >= 10000 && $0.url != nil }
        // Keep the same file when restarting for an audio change.
        fileId = resp.fileId ?? fileId
        versions = resp.versions ?? []
        watchVersions()
        audioStreams = resp.info?.audio ?? []
        if audioIndex == nil { audioIndex = resp.decision?.audioIndex }
        subtitles = resp.subtitles ?? []
        duration = resp.duration ?? 0
        chapters = resp.chapters ?? resp.info?.chapters ?? []
        markers = resp.markers ?? Markers()
        engine = resp.engine ?? "avplayer"
        methodLabel = describe(resp)
        let start = startAt ?? (fromStart ? 0 : (resp.resumePosition ?? 0))
        let url = api.absolute(path)

        if engine == "mpv" {
            // mpv picks its own audio track from the file; use the one the server
            // chose from the user's language preference (mpv counts from 1).
            let aid = resp.method == "direct" ? (audioIndex ?? resp.decision?.audioIndex).map { $0 + 1 } : nil
            // Likewise subtitles: off unless the viewer's language setting picks a track.
            let sid = resp.method == "direct" ? resp.subtitleIndex.flatMap { $0 >= 0 ? $0 + 1 : nil } : nil
            startMPV(url, start: start, audioTrack: aid, subtitleTrack: sid)
        } else {
            startAV(url, start: start, subtitle: resp.subtitleIndex.flatMap { $0 >= 0 ? $0 : nil }, direct: resp.method == "direct")
        }
        phase = .playing
        startProgressLoop()
        if nextEpisode == nil { Task { nextEpisode = await findNextEpisode() } }
        if prefs == nil { Task { prefs = try? await api.prefs() } }
        guard !subtitlesByHand, sideSubtitle == nil else { return }
        if let lang = resp.autoSubtitles, !lang.isEmpty {
            startAuto(lang)
        } else if let i = resp.subtitleIndex, i >= 0, let t = subtitles.first(where: { $0.index == i }), let lang = t.language, !lang.isEmpty {
            if Self.isPicture(t.codec) {
                // Only mpv can show it; it stays until a text one is found to fit.
                startAuto(lang, standIn: engine == "mpv")
            } else {
                startAuto(lang, track: i)
            }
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
        teardownEngines()
    }

    private func teardownEngines() {
        autoTask?.cancel()
        subtitleNote = nil
        seekTarget = nil
        progressTask?.cancel()
        recoveryTask?.cancel()
        recovering = false
        statusSub = nil
        healthSubs = []
        if let endObserver { NotificationCenter.default.removeObserver(endObserver) }
        endObserver = nil
        if let avPlayer {
            avPlayer.pause()
            if let timeObserver { avPlayer.removeTimeObserver(timeObserver) }
            avPlayer.replaceCurrentItem(with: nil)
        }
        timeObserver = nil
        if let cueObserver { avPlayer?.removeTimeObserver(cueObserver) }
        cueObserver = nil
        avPlayer = nil
        cueReader = nil
        avCue = nil
        avSubtitles = []
        avSubtitle = nil
        avSubtitleGroup = nil
        mpvLayer?.teardown()
        mpvLayer = nil
        mpv?.destroy()
        mpv = nil
    }

    // MARK: AVPlayer

    private func startAV(_ url: URL, start: Double, subtitle: Int?, direct: Bool) {
        resumeAt = start
        let item = AVPlayerItem(url: url)
        let player = AVPlayer(playerItem: item)
        player.appliesMediaSelectionCriteriaAutomatically = false
        if start > 1 {
            player.seek(to: CMTime(seconds: start, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .positiveInfinity)
        }
        let reader = CueReader { [weak self] c in MainActor.assumeIsolated { self?.avCue = c } }
        item.add(reader.output)
        cueReader = reader
        avPlayer = player
        applyVolume()
        timeObserver = player.addPeriodicTimeObserver(forInterval: CMTime(value: 1, timescale: 4), queue: .main) { [weak self] t in
            MainActor.assumeIsolated { self?.tick(t.seconds) }
        }
        // It goes on filling while the picture is paused.
        item.publisher(for: \.loadedTimeRanges).receive(on: DispatchQueue.main).sink { [weak self, weak item] _ in
            guard let self, let item, self.avPlayer?.currentItem === item else { return }
            let to = (item.ready ?? 0).rounded(.down)
            if to != self.ready { self.ready = to }
        }.store(in: &healthSubs)
        statusSub = item.publisher(for: \.status).receive(on: DispatchQueue.main).sink { [weak self] status in
            if status == .failed {
                self?.failed(item.error?.localizedDescription ?? "Playback failed")
            }
        }
        watchHealth(item, player, &healthSubs)
        NotificationCenter.default.publisher(for: AVPlayerItem.failedToPlayToEndTimeNotification, object: item)
            .receive(on: DispatchQueue.main).sink { [weak self] n in
                let err = n.userInfo?[AVPlayerItemFailedToPlayToEndTimeErrorKey] as? Error
                self?.failed(err?.localizedDescription ?? "Playback failed")
            }.store(in: &healthSubs)
        endObserver = NotificationCenter.default.addObserver(forName: AVPlayerItem.didPlayToEndTimeNotification, object: item, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.finished() }
        }
        player.play()
        if sideSubtitle != nil { watchCues() }
        // The server lists its text subtitle tracks in the stream, next to any
        // captions in the video. They start off
        // unless the viewer's language setting picks one (or one was on
        // before a stream restart).
        let kept = keptSubtitle
        keptSubtitle = nil
        Task { [weak self] in
            guard let group = try? await item.asset.loadMediaSelectionGroup(for: .legible) else { return }
            // macOS adds a transcription of its own to some files, written as it
            // listens. Only some files get it and it ignores the style: never offered.
            let options = group.options.filter { !$0.hasMediaCharacteristic(AVMediaCharacteristic(rawValue: "public.machine-generated")) }
            let pick: AVMediaSelectionOption?
            if self?.sideSubtitle != nil {
                pick = nil
            } else if let kept {
                pick = options.first { $0.displayName == kept }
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
            item.select(pick, in: group)
            self.avSubtitleGroup = group
            self.avSubtitles = options
            self.avSubtitle = pick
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
        if let d = avPlayer?.currentItem?.duration.seconds, d.isFinite, d > 0 { duration = d }
        paused = (avPlayer?.rate ?? 0) == 0
        buffering = avPlayer?.timeControlStatus == .waitingToPlayAtSpecifiedRate
        updateSkip()
    }

    // MARK: mpv

    private func startMPV(_ url: URL, start: Double, audioTrack: Int?, subtitleTrack: Int?) {
        resumeAt = start
        let c = MPVController()
        c.onStarted = { [weak self] in
            self?.timing.playing()
            self?.arrived()
        }
        c.onSeek = { [weak self] in self?.timing.sought() }
        c.onTime = { [weak self] t, d in
            self?.position = t
            if d > 0 { self?.duration = d }
            self?.updateSkip()
        }
        c.onPause = { [weak self] in
            self?.paused = $0
            if $0 { self?.timing.endStall() }
        }
        c.onBuffering = { [weak self] in
            guard let self else { return }
            buffering = $0
            if !$0 { timing.endStall() } else if !paused { timing.waiting() }
        }
        c.onReady = { [weak self] in self?.ready = $0 }
        c.onTracks = { [weak self] in self?.mpvTracks = $0 }
        c.onEnd = { [weak self] in
            guard let self else { return }
            // A stream that breaks partway ends early instead of failing.
            if self.duration > 0, self.position < self.duration - 120, !self.isOffline {
                self.failed("The stream ended early.")
            } else {
                self.finished()
            }
        }
        c.onError = { [weak self] in self?.failed($0) }
        if let audioTrack { c.set("aid", String(audioTrack)) }
        c.set("sid", subtitleTrack.map(String.init) ?? "no")
        mpv = c
        applySubtitleStyle()
        setShift(subtitleShift)
        applyVolume()
        pendingMPVLoad = (url, start)
    }

    /// Called by the video view once its layer exists.
    func attach(_ layer: MPVLayer) {
        mpvLayer = layer
        layer.onReady = { [weak self] in
            guard let self, let (url, start) = self.pendingMPVLoad else { return }
            self.pendingMPVLoad = nil
            self.mpv?.load(url, start: start)
        }
    }

    // MARK: Controls

    func togglePause() {
        if let mpv { mpv.togglePause(); return }
        guard let p = avPlayer else { return }
        p.rate == 0 ? p.play() : p.pause()
    }

    func seek(by d: Double) { seek(to: min(max(0, shown + d), max(duration, 0))) }

    func setVolume(_ v: Float) {
        volume = min(max(v, 0), 1)
        muted = false
        applyVolume()
    }

    func toggleMute() {
        muted.toggle()
        applyVolume()
    }

    private func applyVolume() {
        avPlayer?.volume = volume
        avPlayer?.isMuted = muted
        mpv?.set("volume", String(Int(volume * 100)))
        mpv?.set("mute", muted ? "yes" : "no")
    }

    func seek(to t: Double) {
        guard mpv != nil || avPlayer != nil else { return }
        seekID += 1
        let id = seekID
        seekTarget = t
        if let mpv {
            mpv.seek(to: t) // onStarted says it's there
        } else {
            avPlayer?.seek(to: CMTime(seconds: t, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero) { [weak self] there in
                Task { @MainActor in
                    guard let self, there, self.seekID == id else { return }
                    self.position = t
                    self.seekTarget = nil
                }
            }
        }
        // Whatever happens, the timeline doesn't stay on a spot that never comes.
        Task { [weak self] in
            try? await Task.sleep(for: .seconds(30))
            if let self, self.seekID == id { self.seekTarget = nil }
        }
    }

    /// mpv shows a picture again. After quick skips it can be the one of an
    /// earlier skip, so the timeline waits for its own.
    private func arrived() {
        guard let t = seekTarget else { return }
        if let at = mpv?.string("time-pos").flatMap(Double.init), abs(at - t) < 2 {
            position = at
            seekTarget = nil
            return
        }
        let id = seekID
        Task { [weak self] in
            try? await Task.sleep(for: .seconds(1.5))
            if let self, self.seekID == id { self.seekTarget = nil }
        }
    }

    /// Switching audio on the native path needs a new stream from the server.
    func selectAudio(_ typeIndex: Int) {
        guard typeIndex != audioIndex else { return }
        audioIndex = typeIndex
        restartStream(at: spot)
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
        keptSubtitle = nil
        setShift(0)
        if sideIsAuto { dropSide() }
    }

    /// This version doesn't work right: the server picks another, from the same spot.
    func tryAnotherVersion() {
        failedFile = fileId
        freshLink = true
        fileId = nil
        if phase == .playing { forgetFile() } else { audioIndex = nil }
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
            self?.looking = false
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

    /// Pictures of text (Blu-ray, DVD, broadcast): they can't be restyled.
    static func isPicture(_ codec: String?) -> Bool {
        ["hdmv_pgs_subtitle", "dvd_subtitle", "dvb_subtitle", "xsub"].contains(codec ?? "")
    }

    /// The subtitles on now are pictures.
    var picturesOn: Bool { mpvTracks.contains { $0.type == "sub" && $0.selected && Self.isPicture($0.codec) } }

    /// The viewer turned on one of the file's own tracks, or subtitles off.
    func selectAVSubtitle(_ o: AVMediaSelectionOption?) {
        byHand()
        clearSideSubtitle()
        guard let item = avPlayer?.currentItem, let avSubtitleGroup else { return }
        avCue = nil
        item.select(o, in: avSubtitleGroup)
        avSubtitle = o
        // Streams name track 2 "English (3)": watch that it loads.
        if let o, let t = subtitles.first(where: { $0.index < 10000 && (o.displayName.hasSuffix("(\($0.index + 1))") || o.displayName.contains("(\($0.index + 1)) - ")) }),
           let lang = t.language, !lang.isEmpty { startAuto(lang, track: t.index) }
    }

    /// The same for mpv's tracks.
    func chooseMPVSubtitle(_ t: MPVTrack?) {
        byHand()
        setShift(0)
        selectMPVTrack(t)
    }

    private func byHand() {
        subtitlesByHand = true
        sideIsAuto = false
        autoTask?.cancel()
        autoLanguage = nil
        subtitleNote = nil
    }

    /// What the controls cover at the foot of the window, as a part of its height.
    var covered = 0.0 { didSet { if covered != oldValue { applySubtitleStyle() } } }

    func applySubtitleStyle() {
        for (k, v) in SubtitleLook.shared.style.mpv(clear: covered) { mpv?.set(k, v) }
    }

    // MARK: Automatic subtitles

    /// Has the server find subtitles that fit, and shows what it's doing.
    /// The video never waits for it.
    /// standIn: the file's own is showing and right, but as pictures, so a
    /// text one takes over only once it's known to fit, and nothing is said.
    private func startAuto(_ lang: String, track: Int? = nil, wrong: Bool = false, standIn: Bool = false) {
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
                case _ where standIn && a.state != "on":
                    break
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
        sideIsAuto = true
    }

    /// Takes a downloaded subtitle off the picture.
    private func dropSide() {
        if let on = sideOn, let mpv {
            mpv.command("sub-remove") // the one showing, when it's a download
            sideTracks.removeAll { $0.index == on }
        }
        sideOn = nil
        sideIsAuto = false
        clearSideSubtitle()
    }

    /// The subtitles on now can be swapped for another match.
    var canSwapSubtitles: Bool { onlineSubtitles && sessionId != nil && (sideOn != nil || subtitlesOn) }

    private var subtitlesOn: Bool {
        engine == "mpv" ? mpvTracks.contains { $0.type == "sub" && $0.selected } : avSubtitle != nil
    }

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
            ?? prefs?.subtitleLanguage.flatMap { $0.isEmpty ? nil : $0 }
            ?? "en"
        subtitlesByHand = false
        if sideOn != nil { dropSide() } else if engine == "mpv" { selectMPVTrack(nil) } else {
            let was = avSubtitleGroup
            if let was, let item = avPlayer?.currentItem { item.select(nil, in: was) }
            avSubtitle = nil
        }
        startAuto(lang, wrong: true)
    }

    func selectMPVTrack(_ t: MPVTrack?) {
        if let t { mpv?.selectTrack(t) } else { mpv?.disableSubtitles() }
        // Refresh selection state.
        mpvTracks = mpvTracks.map { var x = $0; if x.type == (t?.type ?? "sub") { x.selected = x.id == t?.id }; return x }
    }

    /// Starts over after a failure. The failed stream is closed on the server
    /// first, or it keeps reading the source (and holding a stream slot).
    func retry() {
        freshLink = true
        let old = sessionId
        sessionId = nil
        let at = spot
        teardownEngines()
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
        let off = sideSubtitle != nil || (!avSubtitles.isEmpty && avSubtitle == nil)
        let kept = avSubtitle?.displayName
        let tracks = mpvTracks
        teardownEngines()
        keptSubtitle = kept
        phase = .pending("Waiting for the server…")
        let (item, sid) = (itemId, sessionId)
        recoveryTask = Task {
            let state = await api.waitForStream(path)
            guard !Task.isCancelled, !stopped, item == itemId, sid == sessionId else { return }
            switch state {
            case .there:
                if engine == "mpv" {
                    // The tracks that were on, else what the server picked.
                    var aid = resp.method == "direct" ? (audioIndex ?? resp.decision?.audioIndex).map { $0 + 1 } : nil
                    var sub = resp.method == "direct" ? resp.subtitleIndex.flatMap { $0 >= 0 ? $0 + 1 : nil } : nil
                    if !tracks.isEmpty {
                        aid = tracks.first { $0.type == "audio" && $0.selected }?.id ?? aid
                        sub = tracks.first { $0.type == "sub" && $0.selected }?.id
                    }
                    startMPV(api.absolute(path), start: at, audioTrack: aid, subtitleTrack: sub)
                } else {
                    startAV(api.absolute(path), start: at,
                            subtitle: off ? nil : resp.subtitleIndex.flatMap { $0 >= 0 ? $0 : nil }, direct: resp.method == "direct")
                }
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
                phase = .error("Couldn't reach the server.")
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
        teardownEngines()
        phase = .error(message)
    }

    private func restartStream(at pos: Double) {
        if avPlayer != nil { keptSubtitle = avSubtitle?.displayName }
        let old = sessionId
        sessionId = nil
        teardownEngines()
        if let old { Task { await api.stopSession(old) } }
        start(at: pos)
    }

    // MARK: Chapters & skipping

    func seek(toChapter c: Chapter) { seek(to: c.start) }

    private func updateSkip() {
        let t = position
        // Seeking back before a marker offers it again.
        if let r = markers.recap, t < r.start { dismissed.remove(.recap) }
        if let i = markers.intro, t < i.start { dismissed.remove(.intro) }
        // No credits marker: offer the next episode over the last seconds of an
        // episode that has one. It only moves on when the viewer picks it.
        let credits = markers.credits ?? (nextEpisode != nil && duration >= 300
            ? TimeRange(start: duration - upNextLead, end: duration + 1) : nil)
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
        episode = ep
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
        sideIsAuto = false
        sideOn = nil
        autoLanguage = nil
        lookTask?.cancel()
        looking = false
        notice = nil
        sideTracks = []
        sideRefresh?.cancel()
        setShift(0)
        sideSubtitle = nil
        sideCue = nil
        localFile = nil // the next episode streams from the server
        localPosition = nil
        let old = sessionId
        sessionId = nil
        teardownEngines()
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

    /// The download that's on, by its track number.
    private(set) var sideOn: Int?

    /// Turns on a subtitle-site download the viewer picked.
    func showSideSubtitle(_ track: SubtitleTrack) async throws {
        byHand()
        try await turnOnSide(track)
    }

    /// Turns on a download, in place of the stream's subtitles.
    private func turnOnSide(_ track: SubtitleTrack) async throws {
        guard let url = track.url else { return }
        if sideOn != track.index { setShift(0) }
        if let mpv {
            // mpv reads the file itself and lists it with its own tracks.
            let name = track.title ?? track.language ?? "Online"
            if let t = mpvTracks.first(where: { $0.type == "sub" && $0.title.contains(name) }) {
                selectMPVTrack(t)
            } else {
                mpv.command("sub-add", api.absolute(url).absoluteString, "select", name)
            }
            sideOn = track.index
            loadedSide = nil
            refreshSide(track, last: nil)
            return
        }
        let (text, complete) = try await api.subtitleText(url)
        let cues = SideSubtitle.parse(text)
        guard !cues.isEmpty else { throw WrenTVError(message: "That subtitle file is empty.") }
        if let item = avPlayer?.currentItem, let group = try? await item.asset.loadMediaSelectionGroup(for: .legible) {
            item.select(nil, in: group)
            avSubtitle = nil
        }
        sideSubtitle = SideSubtitle(track: track, cues: cues)
        sideOn = track.index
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
        let cues = SideSubtitle.parse(text)
        // Better timing where the viewer is takes the place of their own.
        if let had = mpv == nil ? sideSubtitle : loadedSide, !had.agrees(with: cues, at: position - subtitleShift) { setShift(0) }
        if let mpv {
            loadedSide = SideSubtitle(track: track, cues: cues)
            mpv.command("sub-reload")
            return true
        }
        guard sideSubtitle?.track == track else { return false }
        if !cues.isEmpty { sideSubtitle = SideSubtitle(track: track, cues: cues) }
        return true
    }

    /// mpv can move any subtitle. AVPlayer times the stream's own, so only
    /// those the app draws can be moved there.
    var canMoveSubtitles: Bool { engine == "mpv" ? subtitlesOn : sideSubtitle != nil }

    func moveSubtitles(by d: Double) {
        guard canMoveSubtitles else { return }
        setShift(SubtitleShift.moved(subtitleShift, by: d))
        if let now = avPlayer?.currentTime().seconds { sideCue = sideSubtitle?.text(at: now - subtitleShift) }
    }

    private func setShift(_ s: Double) {
        subtitleShift = s
        mpv?.set("sub-delay", String(s))
    }

    func clearSideSubtitle() {
        sideRefresh?.cancel()
        if mpv == nil { sideOn = nil }
        setShift(0)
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
        r.subtitles = sideTracks.first { $0.index == sideOn }.map { "\($0.label) · Found online" }
            ?? mpvTracks.first { $0.type == "sub" && $0.selected }?.title ?? avSubtitle?.displayName
        r.markers = markers.source
        if let mpv {
            let number = { (name: String) in mpv.string(name).flatMap(Double.init) ?? 0 }
            if let w = mpv.string("width"), let h = mpv.string("height") { r.showing = "\(w)×\(h)" }
            r.decoder = mpv.string("hwdec-current")?.nonEmpty.map { $0 == "no" ? "Software" : "Hardware (\($0))" }
            r.streamBitrate = number("video-bitrate")
            r.ahead = mpv.string("demuxer-cache-duration").flatMap(Double.init)
            r.dropped = mpv.string("frame-drop-count")
            // Nothing comes in while it's full; the last figure stands.
            let speed = number("cache-speed") * 8
            if speed > 0 { lastSpeed = speed }
            r.connection = lastSpeed
        }
        if let item = avPlayer?.currentItem { r.read(item) }
        return r.all
    }

    private func describe(_ r: PlayResponse) -> String {
        var parts: [String] = []
        switch r.method {
        case "direct": parts.append(r.engine == "mpv" ? "Direct Play (mpv)" : "Direct Play")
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
