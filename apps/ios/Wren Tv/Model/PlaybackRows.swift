import AVFoundation

/// What the stats overlay shows: how the title is playing right now. The rows,
/// their names and their order are the same in every app.
struct PlaybackRows {
    var method = ""
    var offline = false
    var response: PlayResponse?
    var version: String?
    var audioIndex: Int?
    /// The picture as it's shown, "1920×1080".
    var showing: String?
    var decoder: String?
    var streamBitrate = 0.0
    /// Seconds ready past the spot that's playing.
    var ahead: Double?
    var dropped: String?
    /// How fast the video has been coming in, in bits a second.
    var connection = 0.0
    var stalls = 0
    /// The subtitles that are on; nil when none are.
    var subtitles: String?
    var markers: String?

    /// Fills in what AVPlayer knows.
    mutating func read(_ item: AVPlayerItem) {
        let size = item.presentationSize
        if size.width > 0 { showing = "\(Int(size.width))×\(Int(size.height))" }
        ahead = max(0, (item.ready ?? 0) - item.currentTime().seconds)
        guard let log = item.accessLog()?.events, let e = log.last else { return }
        streamBitrate = e.indicatedBitrate
        // The last to bring real video: turning subtitles on starts another,
        // whose few small files say nothing about the connection.
        let measured = log.last { $0.numberOfBytesTransferred > 1_000_000 } ?? e
        connection = measured.observedBitrate
        // A file played as it is has no segments to time.
        if connection <= 0, measured.transferDuration > 0 { connection = Double(measured.numberOfBytesTransferred) * 8 / measured.transferDuration }
        if e.numberOfDroppedVideoFrames >= 0 { dropped = "\(e.numberOfDroppedVideoFrames)" }
        stalls = e.numberOfStalls
    }

    var all: [(String, String)] {
        let d = response?.decision, info = response?.info
        let video = info?.video?.first.map { v in
            let size = v.width.map { "\($0)×\(v.height ?? 0)" }
            return Self.join([v.codec, size, v.hdr]) + (d.map { $0.method == "direct" || $0.videoCopy == true ? " → original" : " → transcoded" } ?? "")
        }
        let audio = (info?.audio?.first { $0.typeIndex == (audioIndex ?? d?.audioIndex) } ?? info?.audio?.first).map { a in
            guard let d else { return a.codecLabel }
            return a.codecLabel + " → " + (d.method == "direct" || d.audioCopy == true ? "original" : d.audioCodec?.nonEmpty?.uppercased() ?? "transcoded")
        }
        let rows: [(String, String?)] = [
            ("Playback", Self.join([method, response?.engine]).nonEmpty ?? (offline ? "Downloaded" : "—")),
            ("Version", version),
            ("Container", info?.container),
            ("Video", video),
            ("Audio", audio),
            ("Source bitrate", Self.mbps(Double(info?.bitrate ?? 0))),
            ("Showing", showing),
            ("Decoder", decoder),
            ("Stream bitrate", Self.mbps(streamBitrate)),
            ("Buffer ahead", ahead.map { String(format: "%.1f s", $0) }),
            ("Dropped frames", dropped),
            ("Connection", Self.mbps(connection)),
            ("Stalls", stalls > 0 ? "\(stalls)" : nil),
            ("Subtitles", subtitles?.nonEmpty ?? "Off"),
            ("Skip markers", markers?.nonEmpty ?? "none"),
            ("Why", d?.reasons?.joined(separator: "; ")),
        ]
        return rows.compactMap { k, v in v?.nonEmpty.map { (k, $0) } }
    }

    private static func mbps(_ bps: Double) -> String? { bps > 0 ? String(format: "%.1f Mbps", bps / 1_000_000) : nil }
    private static func join(_ parts: [String?]) -> String { parts.compactMap { $0?.nonEmpty }.joined(separator: " · ") }
}

extension AVPlayerItem {
    /// How far the video is ready without a gap, from the spot that's playing.
    var ready: Double? {
        let now = currentTime().seconds
        return loadedTimeRanges.map(\.timeRangeValue).filter { $0.start.seconds <= now + 0.5 && $0.end.seconds > now }.map(\.end.seconds).max()
    }
}

extension String {
    var nonEmpty: String? { isEmpty ? nil : self }
}
