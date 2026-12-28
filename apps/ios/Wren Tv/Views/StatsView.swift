import Charts
import SwiftUI

// The server's dashboard for its admins: what's playing now and the machine's
// load, what's been played, everyone who can use the server, and the libraries.
// Looking after the server itself is left to its own web console.

enum StatsTab: String, CaseIterable {
    case now, history, people, libraries

    var title: String { rawValue.capitalized }
}

/// Which tab is open, and where one tab sends another.
@MainActor @Observable
final class StatsNav {
    var tab = StatsTab(rawValue: UserDefaults.standard.string(forKey: "statsTab") ?? "") ?? .now {
        didSet { UserDefaults.standard.set(tab.rawValue, forKey: "statsTab") }
    }
    /// The person open on the People tab.
    var viewer: String?
    /// History's viewer filter, set when a viewer's "Full history" is followed.
    var historyUser = ""
    /// Totals and charts, by period.
    var stats: [Int: StatsResponse] = [:]

    func openViewer(_ id: String) {
        viewer = id
        tab = .people
    }
}

struct DashboardView: View {
    @Environment(AppState.self) private var state
    #if os(iOS)
    @Environment(\.metrics) private var m
    @Environment(\.horizontalSizeClass) private var sizeClass
    #endif
    @AppStorage("statsDays") private var days = 30
    @State private var nav = StatsNav()

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                header
                switch nav.tab {
                case .now: ActivityTab()
                case .history: HistoryPages(days: $days)
                case .people: PeopleTab()
                case .libraries: LibrariesTab()
                }
            }
            .padding(gutter)
        }
        .navigationTitle("Dashboard")
        .environment(nav)
        .environment(\.statsCompact, compact)
        #if os(iOS)
        .refreshable { state.refreshTick += 1 }
        #endif
    }

    private var gutter: CGFloat {
        #if os(iOS)
        m.gutter
        #else
        28
        #endif
    }

    private var compact: Bool {
        #if os(iOS)
        sizeClass == .compact
        #else
        false
        #endif
    }

    private var header: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(StatsTab.allCases, id: \.self) { t in
                    Chip(t.title, selected: nav.tab == t) {
                        if t == .people && nav.tab == .people { nav.viewer = nil }
                        nav.tab = t
                    }
                }
            }
        }
        .scrollClipDisabled()
    }
}

/// History's pages: every play, the ones that failed, and totals over time.
private struct HistoryPages: View {
    @Binding var days: Int
    @State private var page = "time"

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    Chip("Totals", selected: page == "time") { page = "time" }
                    Chip("Every play", selected: page == "plays") { page = "plays" }
                    Chip("Failed", selected: page == "failed") { page = "failed" }
                    if page == "time" {
                        ChipMenu(symbol: "calendar", options: [(7, "7 days"), (30, "30 days"), (90, "90 days"), (365, "1 year")], selection: $days)
                    }
                }
            }
            .scrollClipDisabled()
            switch page {
            case "failed": FailedPlays()
            case "time":
                OverviewTab(days: days)
                GraphsTab(days: days)
            default: HistoryTab()
            }
        }
    }
}

/// Plays that didn't work, and why.
private struct FailedPlays: View {
    @Environment(AppState.self) private var state
    @Environment(StatsNav.self) private var nav
    @State private var search = ""
    @State private var page: AttemptPage?
    @State private var limit = 50
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            FindField("Search titles", text: $search)
            StatPanel("Failed plays") {
                if let page {
                    if page.rows.isEmpty {
                        Text(search.isEmpty ? "Nothing has failed in the last 90 days." : "No failed plays match.").foregroundStyle(Color.wrenMuted).padding(.vertical, 20)
                    } else {
                        VStack(spacing: 0) {
                            ForEach(page.rows) { a in
                                row(a).padding(.vertical, 8)
                                if a.id != page.rows.last?.id { Divider().opacity(0.5) }
                            }
                        }
                        if page.total > page.rows.count { Button("Show more") { limit += 50 }.font(.callout) }
                    }
                } else if let error {
                    Text(error).foregroundStyle(Color.wrenBad)
                } else {
                    WrenSpinner().frame(maxWidth: .infinity, minHeight: 120)
                }
            }
        }
        .task(id: "\(search)|\(limit)|\(state.refreshTick)") {
            // Waits out typing in the search box.
            try? await Task.sleep(for: .milliseconds(250))
            guard !Task.isCancelled, let api = state.api else { return }
            do {
                page = try await api.attempts(days: 90, user: "", outcome: "failed", search: search, offset: 0, limit: limit)
                error = nil
            } catch is CancellationError {
            } catch {
                self.error = statsError(error)
            }
        }
    }

    private func reason(_ a: PlayAttempt) -> String {
        guard let e = a.error, !e.isEmpty else { return "The player didn’t say why." }
        return e.prefix(1).uppercased() + e.dropFirst()
    }

    private func row(_ a: PlayAttempt) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(alignment: .firstTextBaseline) {
                Text(a.title).fontWeight(.semibold).lineLimit(1)
                Spacer(minLength: 8)
                Text(Fmt.ago(a.startedAt)).font(.caption).foregroundStyle(Color.wrenMuted)
            }
            Text([a.userName, a.client].filter { !$0.isEmpty }.joined(separator: " · ")).font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
            Text(reason(a)).font(.callout).foregroundStyle(StatColor.transcode)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(Rectangle())
        .onTapGesture { if let id = a.userId { nav.openViewer(id) } }
    }
}

private struct StatsCompactKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    /// A phone's width: tables become stacked rows.
    var statsCompact: Bool {
        get { self[StatsCompactKey.self] }
        set { self[StatsCompactKey.self] = newValue }
    }
}

// MARK: - Activity

private struct ActivityTab: View {
    @Environment(AppState.self) private var state
    @Environment(\.statsCompact) private var compact
    @AppStorage("statsSysRange") private var range = "1h"
    @State private var act: ActivityResponse?
    @State private var sys: SystemResponse?
    @State private var sysFailed = false
    /// Server clock minus ours, so positions move on from the server's reports.
    @State private var skew: Double = 0
    @State private var error: String?
    @State private var stopping: NowPlaying?
    @State private var stopMessage = ""
    @State private var stopError: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            if let act {
                nowPlaying(act)
                if act.sessions.count > 1 { KPIRow(items: totals(act.totals)) }
            } else if let error {
                LoadFailed(message: error)
            } else {
                WrenSpinner().frame(maxWidth: .infinity, minHeight: 160)
            }
            HStack {
                Text("Server").font(.heading(size: 19)).accessibilityAddTraits(.isHeader)
                if let up = sys?.uptime { Text("Up \(Fmt.uptime(up))").font(.footnote).foregroundStyle(Color.wrenMuted).lineLimit(1) }
                Spacer()
                Segments([("1h", "1h"), ("6h", "6h"), ("24h", "24h")], selection: $range)
            }
            .padding(.top, 6)
            if let sys {
                SystemSection(sys: sys)
            } else if sysFailed {
                Text("System figures are unavailable.").foregroundStyle(Color.wrenMuted)
            } else {
                WrenSpinner().frame(maxWidth: .infinity, minHeight: 120)
            }
        }
        .task(id: "\(range)|\(state.refreshTick)") { await poll() }
        .alert("Stop stream", isPresented: Binding(get: { stopping != nil }, set: { if !$0 { stopping = nil } }), presenting: stopping) { s in
            TextField("Message to the viewer (optional)", text: $stopMessage)
            Button("Stop stream", role: .destructive) { Task { await kill(s) } }
            Button("Cancel", role: .cancel) {}
        } message: { s in
            Text("Stop \(who(s))? Their player stops and shows your message.")
        }
        .alert("Couldn’t stop the stream", isPresented: Binding(get: { stopError != nil }, set: { if !$0 { stopError = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(stopError ?? "")
        }
    }

    /// Sessions every three seconds; the load charts every few polls.
    private func poll() async {
        guard let api = state.api else { return }
        do { sys = try await api.system(range: range); sysFailed = false } catch { sysFailed = sys == nil }
        var polls = 0
        while !Task.isCancelled {
            do {
                let a = try await api.activity()
                act = a
                skew = a.serverTime - Date().timeIntervalSince1970
                error = nil
            } catch is CancellationError {
                return
            } catch {
                if act == nil { self.error = statsError(error) }
            }
            try? await Task.sleep(for: .seconds(3))
            polls += 1
            if polls % (range == "1h" ? 4 : 20) == 0, let s = try? await api.system(range: range) { sys = s }
        }
    }

    private func kill(_ s: NowPlaying) async {
        let message = stopMessage.trimmingCharacters(in: .whitespacesAndNewlines)
        stopMessage = ""
        do {
            try await state.api?.killSession(s.sessionId, message: message)
            act?.sessions.removeAll { $0.sessionId == s.sessionId }
            if let a = try? await state.api?.activity() { act = a }
        } catch {
            stopError = error.localizedDescription
        }
    }

    private func who(_ s: NowPlaying) -> String {
        "\(s.title)\(s.subtitle.map { " (\($0))" } ?? "") for \(s.userName)"
    }

    private func totals(_ t: ActivityTotals) -> [KPI] {
        let split = [t.direct > 0 ? "\(t.direct) original" : nil, t.remux > 0 ? "\(t.remux) repackaged" : nil,
                     t.transcode > 0 ? "\(t.transcode) converting" : nil].compactMap { $0 }.joined(separator: " · ")
        return [
            KPI(value: Fmt.num(t.streams), label: t.streams == 1 ? "Stream" : "Streams", sub: split.isEmpty ? "Nobody is watching" : split),
            KPI(value: Fmt.rate(t.kbps), label: "Bandwidth",
                sub: t.kbps > 0 ? "\(Fmt.rate(t.lanKbps)) local · \(Fmt.rate(t.wanKbps)) remote" : "Nothing streaming"),
            KPI(value: Fmt.num(t.transcode), label: "Converting", sub: t.transcode > 0 ? "Using the server’s CPU or GPU" : "None running"),
        ]
    }

    @ViewBuilder
    private func nowPlaying(_ act: ActivityResponse) -> some View {
        let list = act.sessions
        if list.isEmpty {
            StatPanel("Now playing") {
                Text("Nobody is watching right now.").foregroundStyle(Color.wrenMuted)
            }
        } else {
            StatHeading("Now playing") {
                Text("\(list.count) watching · \(Fmt.rate(act.totals.kbps))").font(.footnote.monospacedDigit()).foregroundStyle(Color.wrenMuted)
            }
            .padding(.bottom, -8)
            LazyVGrid(columns: [GridItem(.adaptive(minimum: compact ? 280 : 360), spacing: 16, alignment: .top)], alignment: .leading, spacing: 16) {
                ForEach(list) { s in
                    NowPlayingCard(session: s, skew: skew) { stopping = s }
                }
            }
        }
    }
}

private struct NowPlayingCard: View {
    @Environment(AppState.self) private var state
    let session: NowPlaying
    let skew: Double
    let stop: () -> Void
    @State private var open = false

    private var n: NowPlaying { session }
    private var method: String { n.audioOnly ? "audio transcode" : n.method }
    private var color: Color { StatColor.method(n.method) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let url = state.api?.imageURL(n.backdropPath, size: "w780") {
                Color.clear.aspectRatio(21 / 9, contentMode: .fit)
                    .overlay { RemoteImage(url: url) }
                    .clipped()
                    .allowsHitTesting(false)
            }
            VStack(alignment: .leading, spacing: 12) {
                head
                footer
                if open { details }
                HStack(spacing: 8) {
                    Button("Stop", systemImage: "stop.fill", action: stop).buttonStyle(.glassCapsule)
                    Button(open ? "Hide details" : "Details", systemImage: "info.circle") { withAnimation(.wren(0.25)) { open.toggle() } }.buttonStyle(.glassCapsule)
                }
            }
            .padding(.horizontal, 16).padding(.vertical, 14)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .clipShape(RoundedRectangle(cornerRadius: 16))
        .statCard()
    }

    private var head: some View {
        HStack(alignment: .top, spacing: 12) {
            if n.isLive || n.backdropPath == nil { artwork }
            VStack(alignment: .leading, spacing: 3) {
                ItemLink(id: n.isLive ? nil : n.itemId) {
                    Text(n.title).font(.heading(size: 17)).lineLimit(2)
                }
                if let sub = n.subtitle, !sub.isEmpty {
                    Text(sub).font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
                } else if let y = n.year {
                    Text(String(y)).font(.caption).foregroundStyle(Color.wrenMuted)
                }
                Text("\(Text(n.userName).bold()) \(Text("· \(n.client.isEmpty ? "Unknown player" : n.client)").foregroundStyle(Color.wrenMuted))")
                    .font(.caption).lineLimit(1).padding(.top, 4)
                if let ip = n.ip, !ip.isEmpty {
                    Text("\(ip) · \(n.local == true ? "Local" : "Remote")").font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
                }
                tags.padding(.top, 4)
            }
            Spacer(minLength: 0)
        }
    }

    @ViewBuilder
    private var artwork: some View {
        if n.isLive {
            RemoteImage(url: state.api?.liveLogoURL(n.channelLogo), contentMode: .fit)
                .frame(width: 60, height: 60)
                .padding(6)
                .background(.white.opacity(0.06), in: RoundedRectangle(cornerRadius: 6))
        } else {
            RemoteImage(url: state.api?.imageURL(n.posterPath, size: "w185"))
                .frame(width: 60, height: 90)
                .clipShape(RoundedRectangle(cornerRadius: 6))
        }
    }

    private var tags: some View {
        HStack(spacing: 5) {
            Tag(text: Fmt.method(method), color: color)
                .help((n.reasons ?? []).joined(separator: "; "))
            if !n.isLive, let s = n.stream, s.height != nil {
                Tag(text: Fmt.res(s.width, s.height))
            }
            if n.method == "transcode", n.videoCopy != true, let hw = n.hw, !hw.isEmpty {
                Tag(text: Fmt.hw(hw))
            }
            if let lib = n.library, !lib.isEmpty {
                Tag(text: lib, plain: true)
            }
        }
        .lineLimit(1)
    }

    private struct Row {
        var label: String
        var value: Text
        var tip: String?
    }

    private var rows: [Row] {
        var r: [Row] = []
        let dot = Text(Image(systemName: "circle.fill")).font(.system(size: 7)).foregroundStyle(color)
        let engine = n.engine == "mpv" ? Text(" · mpv").foregroundStyle(Color.wrenMuted) : Text("")
        r.append(Row(label: "Stream", value: Text("\(dot) \(Fmt.method(method))\(engine)"), tip: (n.reasons ?? []).joined(separator: "; ")))
        if !n.isLive {
            let s = n.source ?? TrackInfo(), o = n.stream ?? TrackInfo()
            let from = Fmt.container(s.container), to = Fmt.container(o.container)
            r.append(Row(label: "Container", value: Text(s.container != nil && o.container != nil && from != to ? "\(from) → \(to)" : from)))
            if s.videoCodec != nil { r.append(Row(label: "Video", value: videoLine(s, o))) }
            if s.audioCodec != nil { r.append(Row(label: "Audio", value: audioLine(s, o))) }
            if !n.quality.isEmpty { r.append(Row(label: "Version", value: Text(n.quality))) }
        }
        let rate = n.stream?.kbps ?? n.delivery?.kbps
        let file = n.source?.kbps.flatMap { $0 != rate ? Text(" · file \(Fmt.rate($0))").foregroundStyle(Color.wrenMuted) : nil } ?? Text("")
        r.append(Row(label: "Bitrate", value: Text("\(Fmt.rate(rate))\(file)")))
        if let d = n.delivery, let bytes = d.bytes, bytes > 0 {
            let now = d.kbps.map { Text(" · \(Fmt.rate($0)) now").foregroundStyle(Color.wrenMuted) } ?? Text("")
            r.append(Row(label: "Sent", value: Text("\(Fmt.size(bytes))\(now)")))
        }
        if n.method == "transcode", let d = n.delivery {
            var parts: [String] = []
            if let sp = d.speed, sp > 0 { parts.append(String(format: "%.1f× speed", sp)) }
            if d.encodeDone == true { parts.append("Finished encoding") } else if let b = d.bufferSeconds, b > 0 { parts.append("\(Int(b.rounded())) s ahead") }
            if let hw = n.hw, !hw.isEmpty, n.videoCopy != true {
                parts.append(Fmt.hw(hw) + (n.hwDecode == true ? " decode + encode" : " encode"))
            } else if n.videoCopy == true {
                parts.append("Audio only")
            }
            let slow = (d.speed ?? 1) < 1 && (d.speed ?? 0) > 0
            r.append(Row(label: "Converter", value: Text(parts.isEmpty ? "Starting" : parts.joined(separator: " · ")).foregroundStyle(slow ? Color.orange : Color.primary),
                         tip: slow ? "Encoding slower than real time: the viewer may buffer." : nil))
        }
        return r
    }

    private func videoLine(_ s: TrackInfo, _ o: TrackInfo) -> Text {
        let fps = s.frameRate.map { "\(String(format: "%g", ($0 * 100).rounded() / 100)) fps" }
        let hdr = s.hdr.flatMap { $0.isEmpty ? nil : $0 } ?? "SDR"
        let src = [Fmt.codec(s.videoCodec) + (s.videoProfile.map { " \($0)" } ?? ""), Fmt.res(s.width, s.height), hdr, fps ?? ""]
            .filter { !$0.isEmpty }.joined(separator: " · ")
        if o.video == "transcode" {
            let out = [Fmt.codec(o.videoCodec), Fmt.res(o.width, o.height), o.kbps.map(Fmt.rate) ?? "", n.tonemap == true ? "tone-mapped to SDR" : ""]
                .filter { !$0.isEmpty }.joined(separator: " · ")
            return Text("\(src)\n\(Text("→").foregroundStyle(Color.wrenMuted)) \(out)")
        }
        let how = o.video == "copy" ? (n.stripDolbyVision == true ? "Copied, Dolby Vision removed" : "Copied") : "Direct"
        return Text("\(src) \(Text("· \(how)").foregroundStyle(Color.wrenMuted))")
    }

    private func audioLine(_ s: TrackInfo, _ o: TrackInfo) -> Text {
        let src = [Fmt.codec(s.audioCodec), Fmt.channels(s.audioChannels, s.audioLayout), Fmt.language(s.audioLanguage)]
            .filter { !$0.isEmpty }.joined(separator: " · ")
        if o.audio == "transcode" {
            let out = [Fmt.codec(o.audioCodec), Fmt.channels(o.audioChannels, o.audioLayout)].filter { !$0.isEmpty }.joined(separator: " · ")
            return Text("\(src)\n\(Text("→").foregroundStyle(Color.wrenMuted)) \(out)")
        }
        return Text("\(src) \(Text("· \(o.audio == "copy" ? "Copied" : "Direct")").foregroundStyle(Color.wrenMuted))")
    }

    private var details: some View {
        Grid(alignment: .topLeading, horizontalSpacing: 12, verticalSpacing: 5) {
            ForEach(rows, id: \.label) { row in
                GridRow {
                    Text(row.label).foregroundStyle(Color.wrenMuted)
                    row.value.fixedSize(horizontal: false, vertical: true)
                        .help(row.tip ?? "")
                }
            }
        }
        .font(.caption)
    }

    /// Moves on every second from the last report, like the web dashboard.
    private var footer: some View {
        TimelineView(.periodic(from: .now, by: 1)) { ctx in
            let pos = n.position(at: ctx.date.timeIntervalSince1970 + skew)
            let fraction = n.isLive ? 1 : n.duration > 0 ? min(1, pos / n.duration) : 0
            VStack(spacing: 8) {
                GeometryReader { g in
                    ZStack(alignment: .leading) {
                        Capsule().fill(.white.opacity(0.1))
                        Capsule().fill(Color.wrenEmber).frame(width: g.size.width * fraction)
                    }
                }
                .frame(height: 4)
                HStack(spacing: 8) {
                    Label(n.isPaused ? "Paused" : "Playing", systemImage: n.isPaused ? "pause.fill" : "play.fill")
                        .labelStyle(.titleAndIcon)
                        .foregroundStyle(n.isPaused ? Color.wrenMuted : Color.primary)
                    if n.isLive {
                        Text("Watching for \(formatClock(pos))").monospacedDigit()
                    } else {
                        Text("\(formatClock(pos)) / \(formatClock(n.duration))").monospacedDigit()
                        if n.duration > 0, !n.isPaused {
                            Text("ends \(ctx.date.addingTimeInterval(n.duration - pos).formatted(date: .omitted, time: .shortened))")
                                .foregroundStyle(Color.wrenMuted).lineLimit(1)
                        }
                    }
                    Spacer(minLength: 0)
                }
                .font(.caption)
            }
        }
    }
}

private struct SystemSection: View {
    let sys: SystemResponse

    private var info: SystemInfo? { sys.info }
    private var samples: [SystemSample] { sys.samples ?? [] }
    private var proc: String { info?.procLabel ?? "Wren TV" }
    private var hostName: String { info?.host == false ? "Machine" : "Host" }
    private var memCap: Int64? {
        guard let limit = info?.memLimit, let total = info?.memTotal, limit > 0, limit < total else { return nil }
        return limit
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            KPIRow(items: kpis)
            PanelGrid(minimum: 360) {
                StatPanel("Storage") { disks }
                StatPanel("Processor over time") { chart(cpu: true) }
                StatPanel("Memory over time") { chart(cpu: false) }
                StatPanel("About this server") { facts }
            }
        }
    }

    private var kpis: [KPI] {
        guard let last = samples.last else { return [KPI(value: "—", label: "Processor"), KPI(value: "—", label: "Memory")] }
        var out = [
            KPI(value: "\(Int(last.cpu.rounded()))%", label: "Processor", line: samples.map(\.cpu), top: 100, color: .wrenEmberText),
            KPI(value: "\(Fmt.size(last.mem)) of \(Fmt.size(info?.memTotal))", label: "Memory",
                line: samples.map { Double($0.mem) }, top: Double(info?.memTotal ?? 0), color: Color(red: 0.42, green: 0.66, blue: 0.94)),
        ]
        if let down = last.netDown, let up = last.netUp {
            let mbps = { (b: Double) in Fmt.rate(Int(b * 8 / 1000)) }
            out.append(KPI(value: mbps(down), label: "Download", line: samples.map { $0.netDown ?? 0 }, color: .wrenGood))
            out.append(KPI(value: mbps(up), label: "Upload", line: samples.map { $0.netUp ?? 0 }, color: Color(red: 0.89, green: 0.66, blue: 0.23)))
        }
        return out
    }

    private func lines(cpu: Bool) -> [LineSeries] {
        var series = [LineSeries(name: hostName, color: StatColor.a, values: samples.map { cpu ? $0.cpu : Double($0.mem) })]
        if !cpu || info?.procCpuAvailable != false {
            series.append(LineSeries(name: proc, color: StatColor.b, values: samples.map { cpu ? $0.procCpu : Double($0.procMem) }))
        }
        return series
    }

    @ViewBuilder
    private func chart(cpu: Bool) -> some View {
        let times = samples.map { Date(timeIntervalSince1970: TimeInterval($0.t)) }
        let series = lines(cpu: cpu)
        Legend(items: series.map { ($0.name, $0.color) })
        if samples.count > 1 {
            if cpu {
                LineChart(times: times, series: series, yMax: 100,
                          format: { String(format: $0 < 10 ? "%.1f%%" : "%.0f%%", $0) }, axis: { "\(Int($0.rounded()))%" })
            } else {
                LineChart(times: times, series: series, yMax: info.map { Double($0.memTotal) },
                          format: { Fmt.size(Int64($0), zero: "0 B") }, axis: { Fmt.gigabytes($0) })
            }
        } else {
            Text("Collecting samples…").foregroundStyle(Color.wrenMuted).frame(maxWidth: .infinity, minHeight: 120)
        }
    }

    private var facts: some View {
        let hw = sys.hardware
        let rows: [(String, String)] = [
            ("Wren TV", sys.version ?? "—"),
            ("System", [Fmt.os(info?.os), info?.arch ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")),
            ("Processor", info.map { i in
                "\(i.cpus) core\(i.cpus == 1 ? "" : "s")" + (i.cpuLimit.map { " · \(proc.lowercased()) limited to \(String(format: "%g", $0))" } ?? "")
            } ?? "—"),
            ("Memory", (info.map { Fmt.size($0.memTotal) } ?? "—") + (memCap.map { " · \(proc.lowercased()) limited to \(Fmt.size($0))" } ?? "")),
            ("Converts with", hw.map { "\(Fmt.hw($0.kind)) · \($0.h264Encoder ?? "")\($0.hwDecode == true ? " · hardware decode" : "")" } ?? "—"),
            ("Tone mapping", hw?.tonemap.flatMap { $0.isEmpty || $0 == "none" ? nil : $0 + (hw?.dovi == true ? " · Dolby Vision aware" : "") } ?? "Not available"),
            ("Up for", sys.uptime.map(Fmt.uptime) ?? "—"),
        ]
        return Grid(alignment: .topLeading, horizontalSpacing: 14, verticalSpacing: 7) {
            ForEach(rows, id: \.0) { k, v in
                GridRow {
                    Text(k).foregroundStyle(Color.wrenMuted)
                    Text(v).textSelection(.enabled)
                }
            }
        }
        .font(.callout)
    }

    @ViewBuilder
    private var disks: some View {
        let list = sys.disks ?? []
        if list.isEmpty {
            Text("No disks found.").foregroundStyle(Color.wrenMuted)
        } else {
            VStack(alignment: .leading, spacing: 14) {
                ForEach(list, id: \.path) { d in
                    let used = d.total - d.free
                    let pct = d.total > 0 ? Double(used) / Double(d.total) : 0
                    VStack(alignment: .leading, spacing: 5) {
                        HStack {
                            Text(d.label).fontWeight(.semibold).lineLimit(1)
                            Spacer()
                            Text("\(Fmt.size(d.free)) free of \(Fmt.size(d.total))").monospacedDigit().foregroundStyle(Color.wrenMuted)
                        }
                        Meter(fraction: pct, color: pct > 0.9 ? Color.wrenBad : Color.wrenEmber)
                            .accessibilityLabel("\(d.label) used")
                            .accessibilityValue("\(Int((pct * 100).rounded())) percent")
                        Text("\(d.path) · \(Int((pct * 100).rounded()))% used").font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1).truncationMode(.middle)
                    }
                    .font(.callout)
                }
            }
        }
    }
}

// MARK: - Overview

/// Loads the period's stats once for Overview and Graphs.
private struct StatsLoader<Content: View>: View {
    @Environment(AppState.self) private var state
    @Environment(StatsNav.self) private var nav
    let days: Int
    @ViewBuilder var content: (StatsResponse) -> Content
    @State private var error: String?

    var body: some View {
        Group {
            if let d = nav.stats[days] {
                content(d)
            } else if let error {
                LoadFailed(message: error)
            } else {
                WrenSpinner().frame(maxWidth: .infinity, minHeight: 200)
            }
        }
        .task(id: "\(days)|\(state.refreshTick)") {
            do {
                if let d = try await state.api?.stats(days: days) { nav.stats[days] = d }
                error = nil
            } catch {
                if nav.stats[days] == nil { self.error = statsError(error) }
            }
        }
    }
}

private struct OverviewTab: View {
    @Environment(StatsNav.self) private var nav
    let days: Int

    var body: some View {
        StatsLoader(days: days) { d in
            let s = d.stats
            VStack(alignment: .leading, spacing: 18) {
                KPIRow(items: kpis(s))
                PanelGrid(minimum: 320) {
                    StatPanel("Most watched shows") { TopList(rows: s.topShows ?? []) }
                    StatPanel("Most watched movies") { TopList(rows: s.topMovies ?? []) }
                    StatPanel("Apps") {
                        HBars(rows: (s.byClient ?? []).map { StatCount(name: $0.name.replacingOccurrences(of: "Wren TV for ", with: ""), count: $0.count) })
                    }
                    StatPanel("Most popular shows") { TopList(rows: s.popularShows ?? [], byUsers: true) }
                    StatPanel("Most popular movies") { TopList(rows: s.popularMovies ?? [], byUsers: true) }
                    StatPanel("Top viewers") { TopUsers(rows: s.topUsers ?? []) }
                    StatPanel("Libraries") {
                        HBars(rows: (s.byLibrary ?? []).filter { $0.plays > 0 }.map { StatCount(name: $0.name, count: $0.plays) })
                    }
                }
                if let added = d.recentlyAdded, !added.isEmpty {
                    VStack(alignment: .leading, spacing: 10) {
                        StatHeading("Recently added") {}
                        RecentlyAddedRow(items: added)
                    }
                }
                StatPanel("Recent plays", accessory: {
                    Button("Full history") { nav.tab = .history }.buttonStyle(.borderless).font(.callout)
                }) {
                    HistoryTable(rows: Array((d.recent ?? []).prefix(15)))
                }
            }
        }
    }

    private func kpis(_ s: PlayStats) -> [KPI] {
        let transcodes = (s.byMethod ?? []).filter { $0.name == "transcode" || $0.name == "audio transcode" }.reduce(0) { $0 + $1.count }
        return [
            KPI(value: Fmt.num(s.plays), label: "Plays"),
            KPI(value: Fmt.hours(s.hours), label: "Hours watched",
                sub: s.hours > 0 ? "\(Fmt.hours(s.movieHours ?? 0)) h movies · \(Fmt.hours(s.episodeHours ?? 0)) h TV" : ""),
            KPI(value: Fmt.num(s.users), label: "Active viewers"),
            KPI(value: Fmt.num(s.titles), label: "Titles"),
            KPI(value: Fmt.num(s.peakStreams ?? 0), label: "Most at once",
                sub: s.peakAt.map { Date(timeIntervalSince1970: TimeInterval($0)).formatted(.dateTime.month(.abbreviated).day().hour().minute()) } ?? ""),
            KPI(value: s.plays > 0 ? "\(Int((Double(transcodes) / Double(s.plays) * 100).rounded()))%" : "—", label: "Converted",
                sub: s.plays > 0 ? "\(Fmt.num(transcodes)) of \(Fmt.num(s.plays)) plays" : ""),
        ]
    }
}

private struct RecentlyAddedRow: View {
    @Environment(AppState.self) private var state
    let items: [RecentlyAdded]

    private struct Card: Identifiable {
        let id: String
        let title: String
        let sub: String
        let poster: String?
    }

    /// A season that arrives together is one card, not one for each episode.
    private var cards: [Card] {
        var order: [String] = []
        var groups: [String: [RecentlyAdded]] = [:]
        for a in items {
            let id = a.kind == "episode" ? (a.showId ?? a.itemId) : a.itemId
            if groups[id] == nil { order.append(id) }
            groups[id, default: []].append(a)
        }
        return order.compactMap { id in
            guard let list = groups[id], let a = list.first else { return nil }
            let episode = a.kind == "episode"
            let sub = !episode ? a.year.map(String.init) ?? "" : list.count > 1 ? "\(list.count) new episodes" : "S\(a.season ?? 0) · E\(a.episode ?? 0)"
            return Card(id: id, title: episode ? (a.showTitle ?? a.title) : a.title, sub: sub, poster: a.posterPath)
        }
    }

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            LazyHStack(alignment: .top, spacing: 12) {
                ForEach(cards) { c in
                    ItemLink(id: c.id) {
                        VStack(alignment: .leading, spacing: 3) {
                            RemoteImage(url: state.api?.imageURL(c.poster, size: "w342"))
                                .frame(width: 112, height: 168)
                                .clipShape(RoundedRectangle(cornerRadius: 10))
                                .padding(.bottom, 4)
                            Text(c.title).font(.footnote.weight(.semibold)).lineLimit(1)
                            Text(c.sub).font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
                        }
                        .frame(width: 112, alignment: .leading)
                    }
                }
            }
        }
        .scrollClipDisabled()
    }
}

// MARK: - Graphs

private struct GraphsTab: View {
    let days: Int

    var body: some View {
        StatsLoader(days: days) { d in
            GraphsBody(s: d.stats, days: days)
        }
    }
}

private struct GraphsBody: View {
    let s: PlayStats
    let days: Int

    private var every: Int { days <= 7 ? 1 : days <= 30 ? 5 : days <= 90 ? 14 : 60 }
    private var daily: [DayStat] { s.daily }
    private func other(_ x: DayStat) -> Int { max(0, x.plays - (x.movies ?? 0) - (x.episodes ?? 0)) }
    private var hasOther: Bool { daily.contains { other($0) > 0 } }
    private var typeSeries: [StackSeries] {
        var t = [StackSeries(name: "Movies", color: StatColor.a), StackSeries(name: "TV", color: StatColor.b)]
        if hasOther { t.append(StackSeries(name: "Other", color: StatColor.c)) }
        return t
    }
    private let methods = [StackSeries(name: "Original", color: StatColor.direct), StackSeries(name: "Repackaged", color: StatColor.remux),
                           StackSeries(name: "Converted", color: StatColor.transcode)]
    private let plays = [StackSeries(name: "Plays", color: StatColor.a)]

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            StatPanel("Plays per day by type") {
                if s.plays > 0 {
                    Legend(items: typeSeries.map { ($0.name, $0.color) })
                    StackedBars(points: daily.map { x in
                        StackPoint(id: x.date, label: Fmt.shortDay(x.date), title: Fmt.longDay(x.date),
                                   values: hasOther ? [x.movies ?? 0, x.episodes ?? 0, other(x)] : [x.movies ?? 0, x.episodes ?? 0],
                                   note: "\(Fmt.hours(x.hours)) h watched")
                    }, series: typeSeries, labelEvery: every, height: 190)
                } else { EmptyChart() }
            }
            StatPanel("Plays per day by stream type") {
                if s.plays > 0 {
                    Legend(items: methods.map { ($0.name, $0.color) })
                    StackedBars(points: daily.map { x in
                        StackPoint(id: x.date, label: Fmt.shortDay(x.date), title: Fmt.longDay(x.date), values: [x.direct ?? 0, x.remux ?? 0, x.transcode ?? 0])
                    }, series: methods, labelEvery: every, height: 190)
                } else { EmptyChart() }
            }
            PanelGrid(minimum: 360) {
                StatPanel("Most streams at once, per day") {
                    if s.plays > 0 {
                        StackedBars(points: daily.map { x in
                            StackPoint(id: x.date, label: Fmt.shortDay(x.date), title: Fmt.longDay(x.date), values: [x.peak ?? 0])
                        }, series: [StackSeries(name: "At once", color: StatColor.a)], labelEvery: every, height: 150)
                    } else { EmptyChart() }
                }
                StatPanel("Plays per month") {
                    let monthly = s.monthly ?? []
                    if monthly.contains(where: { $0.plays > 0 }) {
                        Legend(items: typeSeries.prefix(2).map { ($0.name, $0.color) })
                        StackedBars(points: monthly.map { m in
                            StackPoint(id: m.month, label: Fmt.month(m.month), title: Fmt.month(m.month, long: true),
                                       values: [m.movies, m.episodes], note: "\(Fmt.hours(m.hours)) h watched")
                        }, series: Array(typeSeries.prefix(2)), labelEvery: 2, height: 150)
                    } else { EmptyChart() }
                }
                StatPanel("By time of day") {
                    if s.plays > 0 {
                        StackedBars(points: s.byHour.enumerated().map { h, v in
                            StackPoint(id: String(h), label: Fmt.hour(h), title: "\(Fmt.hour(h))–\(Fmt.hour((h + 1) % 24))", values: [v])
                        }, series: plays, labelEvery: 6, height: 140)
                    } else { EmptyChart() }
                }
                StatPanel("By day of week") {
                    if s.plays > 0 {
                        StackedBars(points: s.byWeekday.enumerated().map { i, v in
                            StackPoint(id: String(i), label: Fmt.weekday(i), title: Fmt.weekday(i, long: true), values: [v])
                        }, series: plays, height: 140)
                    } else { EmptyChart() }
                }
                StatPanel("Source resolution") { HBars(rows: s.sourceResolutions ?? []) }
                StatPanel("Stream resolution") { HBars(rows: s.streamResolutions ?? []) }
                StatPanel("Players by stream type") {
                    Legend(items: methods.map { ($0.name, $0.color) })
                    SplitBars(rows: s.clientMethods ?? [])
                }
                StatPanel("Viewers by stream type") {
                    Legend(items: methods.map { ($0.name, $0.color) })
                    SplitBars(rows: s.userMethods ?? [])
                }
            }
        }
    }
}

// MARK: - History

private struct HistoryTab: View {
    @Environment(AppState.self) private var state
    @Environment(StatsNav.self) private var nav
    @Environment(\.statsCompact) private var compact
    @State private var search = ""
    @State private var days = 0
    @State private var kind = ""
    @State private var method = ""
    @State private var offset = 0
    @State private var page: HistoryPage?
    @State private var viewers: [Viewer] = []
    @State private var error: String?
    private let limit = 50

    var body: some View {
        @Bindable var nav = nav
        VStack(alignment: .leading, spacing: 18) {
            VStack(alignment: .leading, spacing: 12) { filters(user: $nav.historyUser) }
            StatPanel("Every play") {
                if let page {
                    if page.rows.isEmpty {
                        Text("No plays match.").foregroundStyle(Color.wrenMuted).padding(.vertical, 20)
                    } else {
                        HistoryTable(rows: page.rows, full: true)
                    }
                    pager(page)
                } else if let error {
                    Text(error).foregroundStyle(Color.wrenBad)
                } else {
                    WrenSpinner().frame(maxWidth: .infinity, minHeight: 120)
                }
            }
        }
        .task { viewers = (try? await state.api?.viewers()) ?? [] }
        .task(id: "\(search)|\(days)|\(nav.historyUser)|\(kind)|\(method)|\(offset)|\(state.refreshTick)") {
            // Waits out typing in the search box.
            try? await Task.sleep(for: .milliseconds(250))
            guard !Task.isCancelled, let api = state.api else { return }
            do {
                page = try await api.history(days: days, user: nav.historyUser, kind: kind, method: method, search: search, offset: offset, limit: limit)
                error = nil
            } catch is CancellationError {
            } catch {
                self.error = statsError(error)
            }
        }
        .onChange(of: "\(search)|\(days)|\(nav.historyUser)|\(kind)|\(method)") { offset = 0 }
    }

    @ViewBuilder
    private func filters(user: Binding<String>) -> some View {
        let field = FindField("Search titles, players or addresses", text: $search)
        let menus = HStack(spacing: 8) {
            ChipMenu(symbol: "calendar", options: [(0, "All time"), (1, "Last 24 hours"), (7, "Last 7 days"), (30, "Last 30 days"), (90, "Last 90 days"), (365, "Last year")], selection: $days)
            ChipMenu(symbol: "person", options: [("", "All viewers")] + viewers.map { ($0.userId, $0.name) }, selection: user)
            ChipMenu(symbol: "film", options: [("", "Everything"), ("movie", "Movies"), ("episode", "TV episodes")], selection: $kind)
            ChipMenu(symbol: "play.circle", options: [("", "Any playback"), ("direct", "Original"), ("remux", "Repackaged"), ("transcode", "Converted")], selection: $method)
        }
        .fixedSize()
        if compact {
            field
            ScrollView(.horizontal, showsIndicators: false) { menus }.scrollClipDisabled()
        } else {
            HStack(spacing: 10) {
                field.frame(minWidth: 200)
                menus
            }
        }
    }

    private func pager(_ page: HistoryPage) -> some View {
        let end = min(page.total, offset + page.rows.count)
        return HStack {
            if page.total > 0 {
                Text("\(Fmt.num(offset + 1))–\(Fmt.num(end)) of \(Fmt.num(page.total))").font(.callout).foregroundStyle(Color.wrenMuted).monospacedDigit()
            }
            Spacer()
            Button("Previous") { offset = max(0, offset - limit) }.disabled(offset == 0)
            Button("Next") { offset += limit }.disabled(end >= page.total)
        }
        .controlSize(.small)
        .padding(.top, 6)
    }
}

/// Plays as rows: a table when there's room, stacked lines on a phone.
private struct HistoryTable: View {
    @Environment(AppState.self) private var state
    @Environment(StatsNav.self) private var nav
    @Environment(\.statsCompact) private var compact
    let rows: [HistoryRow]
    var full = false
    var noViewer = false

    var body: some View {
        if rows.isEmpty {
            Text("Plays show up here as people watch.").foregroundStyle(Color.wrenMuted)
        } else if compact {
            VStack(spacing: 0) {
                ForEach(rows) { h in
                    compactRow(h).padding(.vertical, 8)
                    if h.id != rows.last?.id { Divider().opacity(0.5) }
                }
            }
        } else {
            Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 8) {
                GridRow {
                    Text("Title")
                    if !noViewer { Text("Viewer") }
                    Text("Player")
                    if full { Text("Address") }
                    Text("Playback")
                    Text("Watched").gridColumnAlignment(.trailing)
                    if full { Text("Progress").gridColumnAlignment(.trailing) }
                    Text("When")
                }
                .font(.caption.weight(.semibold))
                .foregroundStyle(Color.wrenMuted)
                ForEach(rows) { h in
                    Divider().opacity(0.5)
                    GridRow {
                        title(h).frame(minWidth: 200, maxWidth: .infinity, alignment: .leading)
                        if !noViewer { viewer(h) }
                        Text(h.client.isEmpty ? "—" : h.client).font(.caption).lineLimit(1)
                        if full { Text(h.ip ?? "—").font(.caption.monospacedDigit()).lineLimit(1) }
                        playback(h)
                        Text(watched(h)).monospacedDigit()
                        if full { Text(progress(h)).monospacedDigit() }
                        when(h)
                    }
                    .font(.callout)
                }
            }
        }
    }

    private func title(_ h: HistoryRow) -> some View {
        HStack(spacing: 10) {
            RemoteImage(url: state.api?.imageURL(h.posterPath, size: "w92"))
                .frame(width: 30, height: 45)
                .clipShape(RoundedRectangle(cornerRadius: 3))
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 4) {
                    ItemLink(id: h.itemId) { Text(titleText(h)).fontWeight(.semibold).lineLimit(1) }
                    if h.completed {
                        Image(systemName: "checkmark.circle.fill").font(.caption).foregroundStyle(StatColor.direct).help("Finished")
                    }
                }
                if let q = h.quality, !q.isEmpty { Text(q).font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1) }
            }
        }
    }

    private func viewer(_ h: HistoryRow) -> some View {
        Button(h.userName) { if let id = h.userId { nav.openViewer(id) } }
            .buttonStyle(.plain)
            .lineLimit(1)
    }

    private func playback(_ h: HistoryRow) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            HStack(spacing: 5) {
                Circle().fill(StatColor.method(h.method)).frame(width: 7, height: 7)
                Text(Fmt.method(methodName(h)))
            }
            if let res = resolution(h) { Text(res).foregroundStyle(Color.wrenMuted) }
        }
        .font(.caption)
        .lineLimit(1)
        .help(h.reasons ?? "")
    }

    private func when(_ h: HistoryRow) -> some View {
        let date = Date(timeIntervalSince1970: TimeInterval(h.startedAt))
        return Text(full ? date.formatted(.dateTime.month(.abbreviated).day().hour().minute()) : Fmt.ago(h.startedAt))
            .font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
            .help(date.formatted(date: .complete, time: .shortened))
    }

    private func compactRow(_ h: HistoryRow) -> some View {
        HStack(alignment: .top, spacing: 10) {
            RemoteImage(url: state.api?.imageURL(h.posterPath, size: "w92"))
                .frame(width: 36, height: 54)
                .clipShape(RoundedRectangle(cornerRadius: 4))
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 4) {
                    ItemLink(id: h.itemId) { Text(titleText(h)).fontWeight(.semibold).lineLimit(1) }
                    if h.completed { Image(systemName: "checkmark.circle.fill").font(.caption).foregroundStyle(StatColor.direct) }
                }
                Text([noViewer ? nil : h.userName, h.client.isEmpty ? nil : h.client].compactMap { $0 }.joined(separator: " · "))
                    .font(.caption).lineLimit(1)
                HStack(spacing: 5) {
                    Circle().fill(StatColor.method(h.method)).frame(width: 7, height: 7)
                    Text([Fmt.method(methodName(h)), resolution(h), watched(h), Fmt.ago(h.startedAt)].compactMap { $0 }.joined(separator: " · "))
                        .lineLimit(1)
                }
                .font(.caption)
                .foregroundStyle(Color.wrenMuted)
            }
            Spacer(minLength: 0)
        }
        .contentShape(Rectangle())
    }

    private func titleText(_ h: HistoryRow) -> String {
        h.kind == "episode" && h.showTitle != nil ? "\(h.showTitle!) — \(h.title)" : h.title
    }
    private func methodName(_ h: HistoryRow) -> String { h.method == "transcode" && h.videoCopy == true ? "audio transcode" : h.method }
    private func resolution(_ h: HistoryRow) -> String? {
        guard let height = h.height, height > 0 else { return nil }
        var r = Fmt.res(0, height)
        if let sh = h.streamHeight, sh > 0, sh != height { r += " → \(Fmt.res(0, sh))" }
        return r
    }
    private func watched(_ h: HistoryRow) -> String { h.playedSeconds >= 60 ? formatDuration(h.playedSeconds) : "<1 min" }
    private func progress(_ h: HistoryRow) -> String {
        guard let d = h.duration, d > 0 else { return "—" }
        return "\(min(100, Int(((h.position ?? 0) / d * 100).rounded())))%"
    }
}

// MARK: - One viewer

struct ViewerDetailView: View {
    @Environment(AppState.self) private var state
    @Environment(StatsNav.self) private var nav
    let id: String
    @State private var v: ViewerDetail?
    @State private var devices: [ViewerDevice] = []
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            if let v {
                header(v)
                KPIRow(items: v.totals.map { KPI(value: Fmt.num($0.plays), label: $0.label, sub: "\(Fmt.hours($0.hours)) h") })
                PanelGrid(minimum: 360) {
                    StatPanel("Most watched") { TopList(rows: v.topTitles, own: true) }
                    StatPanel("Stream types") {
                        HBars(rows: [StatCount(name: "Original", count: v.methods.direct), StatCount(name: "Repackaged", count: v.methods.remux),
                                     StatCount(name: "Converted", count: v.methods.transcode)].filter { $0.count > 0 })
                        Text("Players").font(.headline).padding(.top, 10)
                        UsedTable(rows: v.players, addresses: false)
                    }
                }
                if !devices.isEmpty { StatPanel("Devices") { deviceList } }
                StatPanel("Addresses") { UsedTable(rows: v.addresses, addresses: true) }
                StatPanel("Recent plays", accessory: {
                    Button("Full history") {
                        nav.historyUser = v.userId
                        nav.tab = .history
                    }
                    .buttonStyle(.borderless).font(.callout)
                }) {
                    HistoryTable(rows: v.recent, full: true, noViewer: true)
                }
            } else if let error {
                LoadFailed(message: error)
            } else {
                WrenSpinner().frame(maxWidth: .infinity, minHeight: 200)
            }
        }
        .task(id: "\(id)|\(state.refreshTick)") {
            do { v = try await state.api?.viewer(id); error = nil } catch { self.error = statsError(error) }
            devices = (try? await state.api?.devices(of: id)) ?? []
        }
    }

    private var deviceList: some View {
        VStack(spacing: 0) {
            ForEach(devices) { d in
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(d.name.isEmpty ? d.client : d.name).fontWeight(.semibold).lineLimit(1)
                        Text([d.client, d.version ?? ""].filter { !$0.isEmpty }.joined(separator: " ")).font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
                    }
                    Spacer()
                    Text(Fmt.ago(d.lastSeen)).font(.caption).foregroundStyle(Color.wrenMuted)
                }
                .padding(.vertical, 8)
                if d.id != devices.last?.id { Divider().opacity(0.5) }
            }
        }
    }

    private func header(_ v: ViewerDetail) -> some View {
        HStack(spacing: 14) {
            Avatar(name: v.name, size: 54, hue: id)
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 8) {
                    Text(v.name).font(.heading(.title2))
                    if v.admin { Tag(text: "Admin", plain: true) }
                }
                Text([v.joined > 0 ? "Joined \(Date(timeIntervalSince1970: TimeInterval(v.joined)).formatted(date: .abbreviated, time: .omitted))" : nil,
                      v.lastSeen.map { "Last seen \(Fmt.ago($0))" }].compactMap { $0 }.joined(separator: " · "))
                    .font(.callout).foregroundStyle(Color.wrenMuted)
            }
        }
    }
}

/// The players or addresses a viewer has watched from.
private struct UsedTable: View {
    let rows: [ViewerDetail.UsedFrom]
    let addresses: Bool

    var body: some View {
        if rows.isEmpty {
            Text("Nothing yet.").foregroundStyle(Color.wrenMuted)
        } else {
            Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 7) {
                GridRow {
                    Text(addresses ? "Address" : "Player")
                    if addresses { Text("Player") }
                    Text("Plays").gridColumnAlignment(.trailing)
                    Text("Hours").gridColumnAlignment(.trailing)
                    Text("Last used")
                }
                .font(.caption.weight(.semibold))
                .foregroundStyle(Color.wrenMuted)
                ForEach(rows, id: \.name) { u in
                    GridRow {
                        HStack(spacing: 6) {
                            Text(u.name).fontWeight(.semibold).lineLimit(1).monospacedDigit()
                            if addresses { Text(Fmt.isPrivate(u.name) ? "Local" : "Remote").font(.caption).foregroundStyle(Color.wrenMuted) }
                        }
                        if addresses { Text(u.detail ?? "—").font(.caption).lineLimit(1) }
                        Text(Fmt.num(u.plays)).monospacedDigit()
                        Text(Fmt.hours(u.hours)).monospacedDigit()
                        Text(Fmt.ago(u.lastSeen)).font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
                    }
                    .font(.callout)
                }
            }
        }
    }
}

// MARK: - Libraries

private struct LibrariesTab: View {
    @Environment(AppState.self) private var state
    @Environment(\.statsCompact) private var compact
    @State private var lib: LibraryStats?
    @State private var scanned: [String: Int64] = [:]
    @State private var pages: [String: Library] = [:]
    @State private var added: [RecentlyAdded] = []
    @State private var error: String?

    var body: some View {
        Group {
            if let lib {
                VStack(alignment: .leading, spacing: 18) {
                    if !added.isEmpty {
                        VStack(alignment: .leading, spacing: 10) {
                            StatHeading("Recently added") {}
                            RecentlyAddedRow(items: added)
                        }
                    }
                    if let libs = lib.libraries, !libs.isEmpty {
                        StatPanel("Libraries") { libraries(libs) }
                    }
                    KPIRow(items: [
                        KPI(value: Fmt.num(lib.movies), label: "Movies"),
                        KPI(value: Fmt.num(lib.shows), label: "Shows"),
                        KPI(value: Fmt.num(lib.episodes), label: "Episodes"),
                        KPI(value: Fmt.size(lib.bytes, zero: "0 B"), label: "On disk", sub: "\(Fmt.num(lib.files)) files"),
                        KPI(value: Fmt.hours(lib.hours), label: "Hours of media"),
                    ])
                    PanelGrid(minimum: 360) {
                        StatPanel("Resolution") { HBars(rows: lib.resolutions ?? []) }
                        StatPanel("Dynamic range") { HBars(rows: lib.hdr ?? []) }
                        StatPanel("Video codec") { HBars(rows: lib.videoCodecs ?? []) }
                        StatPanel("Container") { HBars(rows: lib.containers ?? []) }
                    }
                }
            } else if let error {
                LoadFailed(message: error)
            } else {
                WrenSpinner().frame(maxWidth: .infinity, minHeight: 200)
            }
        }
        .task(id: state.refreshTick) {
            if let libs = try? await state.api?.libraries() {
                pages = Dictionary(libs.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
                scanned = Dictionary(libs.compactMap { l in l.lastScanAt.map { (l.id, $0) } }, uniquingKeysWith: { a, _ in a })
            }
            do {
                let s = try await state.api?.stats(days: 30)
                lib = s?.library
                added = s?.recentlyAdded ?? []
                error = nil
            } catch { if lib == nil { self.error = statsError(error) } }
        }
    }

    @ViewBuilder
    private func libraries(_ libs: [LibraryStats.Lib]) -> some View {
        if compact {
            VStack(spacing: 0) {
                ForEach(libs, id: \.id) { l in
                    libraryLink(l) {
                        HStack(spacing: 13) {
                            Image(systemName: l.type == "shows" ? "tv" : "film").font(.system(size: 17)).foregroundStyle(Color.wrenMuted).frame(width: 24)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(l.name).fontWeight(.semibold)
                                Text(libSummary(l)).font(.footnote).foregroundStyle(Color.wrenMuted)
                                Text("\(Fmt.num(l.plays ?? 0)) plays · \(Fmt.hours(l.hours ?? 0)) hours").font(.footnote).foregroundStyle(Color.wrenMuted)
                            }
                            Spacer(minLength: 0)
                            if pages[l.id] != nil { Image(systemName: "chevron.right").font(.caption.weight(.semibold)).foregroundStyle(Color.wrenFaint) }
                        }
                        .contentShape(Rectangle())
                    }
                    .padding(.vertical, 8)
                    if l.id != libs.last?.id { Divider().opacity(0.5) }
                }
            }
        } else {
            Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 8) {
                GridRow {
                    Text("Name")
                    Text("Type")
                    Text("Titles").gridColumnAlignment(.trailing)
                    Text("Episodes").gridColumnAlignment(.trailing)
                    Text("Size").gridColumnAlignment(.trailing)
                    Text("Plays").gridColumnAlignment(.trailing)
                    Text("Hours watched").gridColumnAlignment(.trailing)
                    Text("Last played")
                }
                .font(.caption.weight(.semibold))
                .foregroundStyle(Color.wrenMuted)
                ForEach(libs, id: \.id) { l in
                    Divider().opacity(0.5)
                    GridRow {
                        Text(l.name).fontWeight(.semibold).lineLimit(1)
                        Text(l.type == "shows" ? "Shows" : "Movies").foregroundStyle(Color.wrenMuted)
                        Text(Fmt.num(l.items)).monospacedDigit()
                        Text(l.type == "shows" ? Fmt.num(l.episodes ?? 0) : "—").monospacedDigit()
                        Text(l.bytes > 0 ? Fmt.size(l.bytes) : "—").monospacedDigit()
                        Text(Fmt.num(l.plays ?? 0)).monospacedDigit()
                        Text(Fmt.hours(l.hours ?? 0)).monospacedDigit()
                        VStack(alignment: .leading, spacing: 1) {
                            Text(l.lastPlayed ?? "—").lineLimit(1)
                            if let at = l.lastPlayedAt { Text(Fmt.ago(at)).font(.caption).foregroundStyle(Color.wrenMuted) }
                        }
                        .frame(maxWidth: 240, alignment: .leading)
                    }
                    .font(.callout)
                }
            }
        }
    }

    /// To the library's own page, when it can be opened.
    @ViewBuilder
    private func libraryLink<Row: View>(_ l: LibraryStats.Lib, @ViewBuilder row: () -> Row) -> some View {
        if let page = pages[l.id] {
            NavigationLink(value: LibraryPageRoute(library: page), label: row).buttonStyle(.plain)
        } else {
            row()
        }
    }

    private func libSummary(_ l: LibraryStats.Lib) -> String {
        var parts = ["\(Fmt.num(l.items)) \(l.type == "shows" ? "shows" : "movies")"]
        if l.type == "shows", let e = l.episodes { parts.append("\(Fmt.num(e)) episodes") }
        if l.bytes > 0 { parts.append(Fmt.size(l.bytes)) }
        if let at = scanned[l.id], at > 0 { parts.append("scanned \(Fmt.ago(at))") }
        return parts.joined(separator: " · ")
    }
}

// MARK: - Pieces

private struct KPI: Hashable {
    var value: String
    var label: String
    var sub: String = ""
    /// How it's been going, drawn small under the number.
    var line: [Double] = []
    /// What the line is measured against; its own highest point when it's 0.
    var top: Double = 0
    var color = Color.wrenEmber
}

private struct KPIRow: View {
    @Environment(\.statsCompact) private var compact
    let items: [KPI]

    var body: some View {
        // Two to a line on a phone, where an odd one out takes the whole line.
        let across = compact ? 2 : max(items.count, 1)
        VStack(spacing: 10) {
            ForEach(Array(stride(from: 0, to: items.count, by: across)), id: \.self) { i in
                HStack(spacing: 10) {
                    ForEach(items[i..<min(i + across, items.count)], id: \.label) { tile($0) }
                }
                .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private func tile(_ k: KPI) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(k.label).font(.footnote).foregroundStyle(Color.wrenMuted).lineLimit(1)
            Text(k.value).font(.heading(size: 21).monospacedDigit()).lineLimit(1).minimumScaleFactor(0.6)
            if !k.sub.isEmpty { Text(k.sub).font(.footnote).foregroundStyle(Color.wrenMuted).lineLimit(1).minimumScaleFactor(0.8) }
            if k.line.count > 1 {
                Spark(values: k.line, top: k.top).stroke(k.color, style: StrokeStyle(lineWidth: 2, lineCap: .round, lineJoin: .round))
                    .frame(height: 34).accessibilityHidden(true)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .padding(.horizontal, 14).padding(.vertical, 12)
        .statCard()
        .accessibilityElement(children: .combine)
    }
}

/// A line through a handful of values.
private struct Spark: Shape {
    let values: [Double]
    var top: Double = 0

    func path(in r: CGRect) -> Path {
        // A day of samples is more than a small line can show: average them down.
        let step = max(1, values.count / 48)
        let v = stride(from: 0, to: values.count, by: step).map { i in
            let part = values[i..<min(i + step, values.count)]
            return part.reduce(0, +) / Double(part.count)
        }
        let high = max(top, v.max() ?? 0)
        guard v.count > 1, high > 0 else {
            return Path { $0.move(to: CGPoint(x: r.minX, y: r.maxY - 1)); $0.addLine(to: CGPoint(x: r.maxX, y: r.maxY - 1)) }
        }
        return Path { p in
            for (i, x) in v.enumerated() {
                let at = CGPoint(x: r.minX + r.width * Double(i) / Double(v.count - 1), y: r.maxY - 1 - (r.height - 2) * min(1, x / high))
                if i == 0 { p.move(to: at) } else { p.addLine(to: at) }
            }
        }
    }
}

/// The words over a card, and what goes at the other end of their line.
struct StatHeading<Accessory: View>: View {
    let title: String
    let accessory: Accessory

    init(_ title: String, @ViewBuilder accessory: () -> Accessory) {
        self.title = title
        self.accessory = accessory()
    }

    var body: some View {
        HStack {
            Text(title).font(.heading(size: 19)).accessibilityAddTraits(.isHeader)
            Spacer(minLength: 8)
            accessory
        }
    }
}

/// A card with its title over it.
struct StatPanel<Accessory: View, Content: View>: View {
    let title: String
    @ViewBuilder var accessory: Accessory
    @ViewBuilder var content: Content

    init(_ title: String, @ViewBuilder accessory: () -> Accessory, @ViewBuilder content: () -> Content) {
        self.title = title
        self.accessory = accessory()
        self.content = content()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            StatHeading(title) { accessory }
            VStack(alignment: .leading, spacing: 12) { content }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 16).padding(.vertical, 14)
                .statCard()
        }
    }
}

extension StatPanel where Accessory == EmptyView {
    init(_ title: String, @ViewBuilder content: () -> Content) {
        self.init(title, accessory: { EmptyView() }, content: content)
    }
}

/// Panels side by side when there's room.
private struct PanelGrid<Content: View>: View {
    var minimum: CGFloat = 340
    @ViewBuilder var content: Content

    var body: some View {
        LazyVGrid(columns: [GridItem(.adaptive(minimum: minimum), spacing: 18, alignment: .top)], alignment: .leading, spacing: 18) {
            content
        }
    }
}

struct LoadFailed: View {
    let message: String

    var body: some View {
        ContentUnavailableView("Couldn’t load stats", systemImage: "exclamationmark.triangle", description: Text(message))
            .frame(maxWidth: .infinity)
            .padding(.top, 60)
    }
}

private struct EmptyChart: View {
    var body: some View { Text("No plays in this period yet.").foregroundStyle(Color.wrenMuted) }
}

struct Tag: View {
    let text: String
    var color: Color?
    var plain = false

    var body: some View {
        Text(text)
            .font(.caption2.weight(.semibold))
            .padding(.horizontal, 7)
            .padding(.vertical, 2)
            .foregroundStyle(color == nil ? Color.wrenMuted : Color.white)
            .background(color?.opacity(0.85) ?? Color.white.opacity(plain ? 0.06 : 0.12), in: Capsule())
    }
}

private struct Legend: View {
    let items: [(String, Color)]

    var body: some View {
        if items.count > 1 {
            HStack(spacing: 14) {
                ForEach(items, id: \.0) { name, color in
                    HStack(spacing: 5) {
                        RoundedRectangle(cornerRadius: 2).fill(color).frame(width: 10, height: 10)
                        Text(name).font(.caption).foregroundStyle(Color.wrenMuted)
                    }
                }
            }
        }
    }
}

private struct Meter: View {
    let fraction: Double
    let color: Color

    var body: some View {
        GeometryReader { g in
            ZStack(alignment: .leading) {
                Capsule().fill(.white.opacity(0.08))
                Capsule().fill(color).frame(width: max(4, g.size.width * min(1, fraction)))
            }
        }
        .frame(height: 8)
    }
}

/// Opens an item's page when there is one.
private struct ItemLink<Label: View>: View {
    let id: String?
    @ViewBuilder var label: Label

    var body: some View {
        if let id, !id.isEmpty {
            NavigationLink(value: ItemIDRoute(id: id)) { label }.buttonStyle(.plain)
        } else {
            label
        }
    }
}

/// Horizontal bars in one hue, labelled with the count.
private struct HBars: View {
    let rows: [StatCount]

    var body: some View {
        if rows.isEmpty {
            Text("Nothing in this period yet.").foregroundStyle(Color.wrenMuted)
        } else {
            let maxCount = max(rows.map(\.count).max() ?? 1, 1)
            let total = max(rows.map(\.count).reduce(0, +), 1)
            VStack(spacing: 7) {
                ForEach(rows, id: \.name) { r in
                    let name = Fmt.method(r.name)
                    HStack(spacing: 10) {
                        Text(name).lineLimit(1).frame(width: 118, alignment: .leading)
                        Meter(fraction: Double(r.count) / Double(maxCount), color: .wrenEmber)
                        Text(Fmt.num(r.count)).monospacedDigit().foregroundStyle(Color.wrenMuted).frame(minWidth: 44, alignment: .trailing)
                    }
                    .font(.callout)
                    .help("\(name): \(r.count) (\(Int((Double(r.count) / Double(total) * 100).rounded()))%)")
                }
            }
        }
    }
}

/// One bar per player or viewer, split by stream type.
private struct SplitBars: View {
    let rows: [MethodSplit]

    var body: some View {
        if rows.isEmpty {
            Text("Nothing in this period yet.").foregroundStyle(Color.wrenMuted)
        } else {
            let maxTotal = max(rows.map(\.total).max() ?? 1, 1)
            VStack(spacing: 7) {
                ForEach(rows, id: \.name) { r in
                    HStack(spacing: 10) {
                        Text(r.name).lineLimit(1).frame(width: 130, alignment: .leading)
                        GeometryReader { g in
                            let unit = g.size.width / CGFloat(maxTotal)
                            ZStack(alignment: .leading) {
                                Capsule().fill(.white.opacity(0.06))
                                HStack(spacing: 2) {
                                    ForEach([(r.direct, StatColor.direct), (r.remux, StatColor.remux), (r.transcode, StatColor.transcode)].filter { $0.0 > 0 }, id: \.0) { n, c in
                                        Rectangle().fill(c).frame(width: max(2, unit * CGFloat(n) - 2))
                                    }
                                }
                                .clipShape(Capsule())
                            }
                        }
                        .frame(height: 8)
                        Text(Fmt.num(r.total)).monospacedDigit().foregroundStyle(Color.wrenMuted).frame(minWidth: 34, alignment: .trailing)
                    }
                    .font(.callout)
                    .help("\(r.name): \(r.direct) original, \(r.remux) repackaged, \(r.transcode) converted")
                }
            }
        }
    }
}

private struct TopList: View {
    @Environment(AppState.self) private var state
    let rows: [TopTitle]
    var byUsers = false
    /// One viewer's list: no viewer counts.
    var own = false

    private func line(_ t: TopTitle) -> String {
        let plays = "\(Fmt.num(t.plays)) play\(t.plays == 1 ? "" : "s")", viewers = "\(Fmt.num(t.users)) viewer\(t.users == 1 ? "" : "s")"
        return (own ? [plays] : byUsers ? [viewers, plays] : [plays, viewers]).joined(separator: " · ") + " · \(Fmt.hours(t.hours)) h"
    }

    var body: some View {
        if rows.isEmpty {
            Text("Nothing in this period yet.").foregroundStyle(Color.wrenMuted)
        } else {
            VStack(spacing: 10) {
                ForEach(Array(rows.prefix(10).enumerated()), id: \.offset) { i, t in
                    ItemLink(id: t.itemId) {
                        HStack(spacing: 12) {
                            Text("\(i + 1)").font(.heading(size: 15).monospacedDigit()).foregroundStyle(Color.wrenFaint).frame(width: 18)
                            RemoteImage(url: state.api?.imageURL(t.posterPath, size: "w185"))
                                .frame(width: 38, height: 57)
                                .clipShape(RoundedRectangle(cornerRadius: 5))
                            VStack(alignment: .leading, spacing: 2) {
                                Text(t.title).font(.subheadline.weight(.semibold)).lineLimit(1)
                                Text(line(t)).font(.footnote.monospacedDigit()).foregroundStyle(Color.wrenMuted).lineLimit(1)
                            }
                            Spacer(minLength: 0)
                        }
                        .contentShape(Rectangle())
                    }
                }
            }
        }
    }
}

private struct TopUsers: View {
    @Environment(StatsNav.self) private var nav
    let rows: [TopUser]

    var body: some View {
        if rows.isEmpty {
            Text("Nothing in this period yet.").foregroundStyle(Color.wrenMuted)
        } else {
            VStack(spacing: 10) {
                ForEach(Array(rows.prefix(10).enumerated()), id: \.offset) { i, u in
                    Button { nav.openViewer(u.userId) } label: {
                        HStack(spacing: 12) {
                            Text("\(i + 1)").font(.heading(size: 15).monospacedDigit()).foregroundStyle(Color.wrenFaint).frame(width: 18)
                            Avatar(name: u.name, size: 36, hue: u.userId)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(u.name).fontWeight(.semibold).lineLimit(1)
                                Text(u.lastPlayed).font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
                            }
                            Spacer(minLength: 4)
                            VStack(alignment: .trailing, spacing: 2) {
                                Text("\(Fmt.num(u.plays)) play\(u.plays == 1 ? "" : "s")").font(.callout.monospacedDigit())
                                Text("\(Fmt.hours(u.hours)) h").font(.caption.monospacedDigit()).foregroundStyle(Color.wrenMuted)
                            }
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }
}

// MARK: - Charts

private struct StackSeries {
    let name: String
    let color: Color
}

private struct StackPoint: Identifiable {
    let id: String
    let label: String
    /// The tooltip's heading.
    let title: String
    let values: [Int]
    var note: String?
}

/// Columns stacked by series, with a tooltip under the pointer.
private struct StackedBars: View {
    let points: [StackPoint]
    let series: [StackSeries]
    var labelEvery = 1
    var height: CGFloat = 160
    @State private var hover: String?

    private struct Bar: Identifiable {
        let id: String
        let x: String
        let series: String
        let value: Int
    }

    var body: some View {
        let bars = points.flatMap { p in
            p.values.enumerated().map { i, v in Bar(id: "\(p.id)|\(i)", x: p.id, series: series[i].name, value: v) }
        }
        let labels = Dictionary(uniqueKeysWithValues: points.map { ($0.id, $0.label) })
        let ticks = Set(points.enumerated().compactMap { $0.offset % max(1, labelEvery) == 0 ? $0.element.id : nil })
        Chart {
            ForEach(bars) { b in
                BarMark(x: .value("Day", b.x), y: .value("Plays", b.value))
                    .foregroundStyle(by: .value("Series", b.series))
                    .cornerRadius(2)
            }
            #if !os(macOS)
            if let hover, let p = points.first(where: { $0.id == hover }) {
                RuleMark(x: .value("Day", hover))
                    .foregroundStyle(Color.white.opacity(0.25))
                    .annotation(position: .top, spacing: 0, overflowResolution: .init(x: .fit(to: .chart), y: .fit(to: .chart))) {
                        tooltip(p)
                    }
            }
            #endif
        }
        .chartForegroundStyleScale(domain: series.map(\.name), range: series.map(\.color))
        .chartLegend(.hidden)
        .chartXAxis {
            AxisMarks { v in
                if let id = v.as(String.self), ticks.contains(id) {
                    AxisValueLabel { Text(labels[id] ?? "") }
                }
            }
        }
        .chartYAxis { AxisMarks(values: .automatic(desiredCount: 3)) }
        #if os(macOS)
        .modifier(BarHover(ids: points.map(\.id), selection: $hover) { id in
            if let p = points.first(where: { $0.id == id }) { tooltip(p) }
        })
        #else
        .chartXSelection(value: $hover)
        #endif
        .frame(height: height)
    }

    private func tooltip(_ p: StackPoint) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(p.title).font(.caption.bold())
            ForEach(Array(series.enumerated()), id: \.offset) { i, s in
                HStack(spacing: 6) {
                    RoundedRectangle(cornerRadius: 2).fill(s.color).frame(width: 8, height: 8)
                    Text(s.name)
                    Spacer(minLength: 10)
                    Text(Fmt.num(p.values[i])).monospacedDigit().bold()
                }
            }
            if let note = p.note { Text(note).foregroundStyle(Color.wrenMuted) }
        }
        .font(.caption)
        .padding(8)
        .frame(minWidth: 140)
        .chartTooltip()
    }
}

#if os(macOS)
/// Hover for a category axis, which can't turn a position back into a value
/// on the Mac: the bar is found from how far across the pointer is. The
/// highlight is drawn over the chart rather than in it, since changing the
/// chart's marks under the pointer ends the hover.
private struct BarHover<Tip: View>: ViewModifier {
    let ids: [String]
    @Binding var selection: String?
    @ViewBuilder let tooltip: (String) -> Tip
    @State private var plot = CGRect.zero

    func body(content: Content) -> some View {
        content
            .chartOverlay { proxy in
                GeometryReader { geo in
                    let frame = proxy.plotFrame.map { geo[$0] } ?? .zero
                    Color.clear
                        .onAppear { plot = frame }
                        .onChange(of: frame) { _, f in plot = f }
                }
            }
            .overlay { GeometryReader { geo in highlight(width: geo.size.width) }.allowsHitTesting(false) }
            .onContinuousHover { phase in
                guard case .active(let p) = phase, plot.width > 0, !ids.isEmpty else {
                    selection = nil
                    return
                }
                let i = Int((p.x - plot.minX) / plot.width * CGFloat(ids.count))
                selection = ids.indices.contains(i) ? ids[i] : nil
            }
    }

    @ViewBuilder
    private func highlight(width: CGFloat) -> some View {
        if let id = selection, let i = ids.firstIndex(of: id), plot.width > 0 {
            let x = plot.minX + plot.width / CGFloat(ids.count) * (CGFloat(i) + 0.5)
            let right = x < width / 2
            ZStack(alignment: .topLeading) {
                Rectangle().fill(.white.opacity(0.25))
                    .frame(width: 1, height: plot.height)
                    .offset(x: x, y: plot.minY)
                HStack(spacing: 0) {
                    if right { Spacer().frame(width: x + 8) } else { Spacer(minLength: 0) }
                    tooltip(id).fixedSize()
                    if right { Spacer(minLength: 0) } else { Spacer().frame(width: width - x + 8) }
                }
                .frame(width: width)
                .offset(y: plot.minY)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
    }
}
#endif

private struct LineSeries {
    let name: String
    let color: Color
    let values: [Double]
}

/// Lines over time on one axis, with a crosshair and the values under it.
private struct LineChart: View {
    let times: [Date]
    let series: [LineSeries]
    let yMax: Double?
    let format: (Double) -> String
    let axis: (Double) -> String
    @State private var hover: Date?

    private struct Point: Identifiable {
        let id: Int
        let t: Date
        let series: String
        let value: Double
    }

    var body: some View {
        let points = series.enumerated().flatMap { si, s in
            zip(times, s.values).enumerated().map { i, p in Point(id: si * 100_000 + i, t: p.0, series: s.name, value: p.1) }
        }
        let top = max(yMax ?? 0, series.flatMap(\.values).max() ?? 0, 1)
        let index = hover.map(nearest)
        Chart {
            ForEach(points) { p in
                LineMark(x: .value("Time", p.t), y: .value("Value", p.value), series: .value("Series", p.series))
                    .foregroundStyle(by: .value("Series", p.series))
                    .lineStyle(StrokeStyle(lineWidth: 2, lineCap: .round, lineJoin: .round))
                    .interpolationMethod(.monotone)
            }
            if let i = index {
                RuleMark(x: .value("Time", times[i]))
                    .foregroundStyle(Color.white.opacity(0.3))
                    .annotation(position: .top, spacing: 0, overflowResolution: .init(x: .fit(to: .chart), y: .fit(to: .chart))) {
                        tooltip(i)
                    }
                ForEach(series, id: \.name) { s in
                    PointMark(x: .value("Time", times[i]), y: .value("Value", s.values[i]))
                        .foregroundStyle(by: .value("Series", s.name))
                        .symbolSize(50)
                }
            }
        }
        .chartForegroundStyleScale(domain: series.map(\.name), range: series.map(\.color))
        .chartLegend(.hidden)
        .chartYScale(domain: 0...top)
        .chartYAxis {
            AxisMarks(values: .automatic(desiredCount: 4)) { v in
                AxisGridLine()
                AxisValueLabel { if let d = v.as(Double.self) { Text(axis(d)) } }
            }
        }
        .chartXAxis {
            AxisMarks(values: .automatic(desiredCount: 4)) { _ in
                AxisGridLine()
                AxisValueLabel(format: .dateTime.hour(.defaultDigits(amPM: .omitted)).minute())
            }
        }
        .chartHover($hover)
        .frame(height: 180)
    }

    private func nearest(_ d: Date) -> Int {
        var best = 0
        for (i, t) in times.enumerated() where abs(t.timeIntervalSince(d)) < abs(times[best].timeIntervalSince(d)) { best = i }
        return best
    }

    private func tooltip(_ i: Int) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(times[i].formatted(date: .omitted, time: .standard)).font(.caption.bold())
            ForEach(series, id: \.name) { s in
                HStack(spacing: 6) {
                    RoundedRectangle(cornerRadius: 2).fill(s.color).frame(width: 8, height: 8)
                    Text(s.name)
                    Spacer(minLength: 10)
                    Text(format(s.values[i])).monospacedDigit().bold()
                }
            }
        }
        .font(.caption)
        .padding(8)
        .frame(minWidth: 150)
        .chartTooltip()
    }
}

private extension View {
    /// The x value under the pointer on the Mac, or under a finger on iOS.
    @ViewBuilder
    func chartHover<P: Plottable>(_ selection: Binding<P?>) -> some View {
        #if os(macOS)
        chartOverlay { proxy in
            GeometryReader { geo in
                Rectangle().fill(.clear).contentShape(Rectangle())
                    .onContinuousHover { phase in
                        switch phase {
                        case .active(let p):
                            guard let plot = proxy.plotFrame else { return }
                            selection.wrappedValue = proxy.value(atX: p.x - geo[plot].origin.x, as: P.self)
                        case .ended:
                            selection.wrappedValue = nil
                        }
                    }
            }
        }
        #else
        chartXSelection(value: selection)
        #endif
    }

    /// A solid card: a material would sit over the chart as its own view on
    /// the Mac and take the pointer, ending the hover that showed it.
    func chartTooltip() -> some View {
        background(Color(white: 0.17).opacity(0.96), in: RoundedRectangle(cornerRadius: 8))
            .overlay(RoundedRectangle(cornerRadius: 8).stroke(.white.opacity(0.1)))
            .allowsHitTesting(false)
    }

    func statCard(cornerRadius: CGFloat = 16) -> some View {
        background(Color.wrenPanel, in: RoundedRectangle(cornerRadius: cornerRadius))
            .overlay(RoundedRectangle(cornerRadius: cornerRadius).strokeBorder(.white.opacity(0.06)))
    }
}

// MARK: - Formatting

/// Series colours, checked for colour-blind separation on the dark surface.
private enum StatColor {
    static let direct = Color(red: 0x19 / 255, green: 0x9E / 255, blue: 0x70 / 255)
    static let remux = Color(red: 0x39 / 255, green: 0x87 / 255, blue: 0xE5 / 255)
    static let transcode = Color(red: 0xD9 / 255, green: 0x59 / 255, blue: 0x26 / 255)
    static let a = remux
    static let b = transcode
    static let c = direct

    static func method(_ m: String) -> Color {
        m == "transcode" ? transcode : m == "remux" ? remux : direct
    }
}

enum Fmt {
    static func num(_ n: Int) -> String { n.formatted() }

    static func hours(_ h: Double) -> String {
        h >= 100 ? Int(h.rounded()).formatted() : h >= 10 ? String(Int(h.rounded())) : String(format: "%.1f", h)
    }

    static func rate(_ kbps: Int?) -> String {
        guard let k = kbps, k > 0 else { return "0 Mbps" }
        return k >= 1000 ? String(format: k >= 10000 ? "%.0f Mbps" : "%.1f Mbps", Double(k) / 1000) : "\(k) kbps"
    }

    static func size(_ bytes: Int64?, zero: String = "—") -> String {
        guard let bytes, bytes > 0 else { return zero }
        return ByteCountFormatter.string(fromByteCount: bytes, countStyle: .memory)
    }

    /// Axis labels for memory: whole gigabytes where they fit.
    static func gigabytes(_ b: Double) -> String {
        let gb = 1024.0 * 1024 * 1024
        if b <= 0 { return "0" }
        if b >= gb { return String(format: b >= 10 * gb ? "%.0f GB" : "%.1f GB", b / gb) }
        return "\(Int((b / 1024 / 1024).rounded())) MB"
    }

    static func uptime(_ s: Int64) -> String {
        let d = s / 86400, h = (s % 86400) / 3600, m = (s % 3600) / 60
        return d > 0 ? "\(d) d \(h) h" : h > 0 ? "\(h) h \(m) min" : "\(m) min"
    }

    nonisolated(unsafe) private static let relative: RelativeDateTimeFormatter = {
        let f = RelativeDateTimeFormatter()
        f.unitsStyle = .short
        return f
    }()
    static func ago(_ unix: Int64) -> String {
        relative.localizedString(for: Date(timeIntervalSince1970: TimeInterval(unix)), relativeTo: .now)
    }

    static func method(_ m: String) -> String {
        switch m {
        case "direct": "Original"
        case "remux": "Repackaged"
        case "transcode": "Converted"
        case "audio transcode": "Sound converted"
        default: m
        }
    }

    static func res(_ w: Int?, _ h: Int?) -> String {
        let w = w ?? 0, h = h ?? 0
        if w == 0 && h == 0 { return "" }
        if w >= 3200 || h >= 1600 { return "4K" }
        if w >= 1700 || h >= 1000 { return "1080p" }
        if w >= 1100 || h >= 700 { return "720p" }
        if h >= 560 { return "576p" }
        if h >= 470 { return "480p" }
        return h > 0 ? "\(h)p" : "SD"
    }

    private static let codecs = [
        "hevc": "HEVC", "h265": "HEVC", "h264": "H.264", "avc": "H.264", "av1": "AV1", "vp9": "VP9", "vp8": "VP8", "mpeg2video": "MPEG-2",
        "mpeg4": "MPEG-4", "vc1": "VC-1", "aac": "AAC", "ac3": "Dolby Digital", "eac3": "Dolby Digital+", "truehd": "TrueHD", "dts": "DTS",
        "dts-hd": "DTS-HD", "flac": "FLAC", "opus": "Opus", "mp3": "MP3", "vorbis": "Vorbis", "pcm_s16le": "PCM", "pcm_s24le": "PCM", "alac": "ALAC",
    ]
    static func codec(_ c: String?) -> String {
        let c = c ?? ""
        return codecs[c.lowercased()] ?? c.uppercased()
    }

    static func container(_ c: String?) -> String {
        let c = (c ?? "").lowercased()
        if c.isEmpty { return "—" }
        if c.contains("matroska") { return "MKV" }
        if c.contains("mp4") || c.contains("mov") { return "MP4" }
        if c == "mpegts" { return "MPEG-TS" }
        return String(c.split(separator: ",").first ?? "").uppercased()
    }

    static func channels(_ n: Int?, _ layout: String?) -> String {
        if let layout, let r = layout.range(of: #"^\d\.\d"#, options: .regularExpression) {
            return String(layout[r.lowerBound...]).replacingOccurrences(of: #"\(.*\)"#, with: "", options: .regularExpression)
        }
        switch n ?? 0 {
        case 0: return ""
        case 1: return "Mono"
        case 2: return "Stereo"
        case 6: return "5.1"
        case 8: return "7.1"
        default: return "\(n!) ch"
        }
    }

    private static let iso2 = ["eng": "en", "spa": "es", "fre": "fr", "fra": "fr", "ger": "de", "deu": "de", "jpn": "ja", "ita": "it",
                               "por": "pt", "kor": "ko", "chi": "zh", "zho": "zh", "rus": "ru"]
    static func language(_ code: String?) -> String {
        guard let code, !code.isEmpty, code != "und" else { return "" }
        return Locale.current.localizedString(forLanguageCode: iso2[code] ?? code) ?? code
    }

    static func hw(_ k: String?) -> String {
        let names = ["videotoolbox": "VideoToolbox", "nvenc": "NVIDIA NVENC", "qsv": "Intel Quick Sync", "vaapi": "VA-API", "amf": "AMD AMF", "software": "Software"]
        return names[k ?? ""] ?? k ?? ""
    }

    static func os(_ o: String?) -> String {
        ["linux": "Linux", "darwin": "macOS", "windows": "Windows", "freebsd": "FreeBSD"][o ?? ""] ?? o ?? ""
    }

    static func isPrivate(_ ip: String) -> Bool {
        ip.range(of: #"^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|127\.|::1$|fe80:|fc|fd)"#, options: [.regularExpression, .caseInsensitive]) != nil
    }

    private static let dayParser: DateFormatter = {
        let f = DateFormatter()
        f.dateFormat = "yyyy-MM-dd"
        f.timeZone = .current
        return f
    }()
    private static func day(_ s: String) -> Date? { dayParser.date(from: s) }
    static func shortDay(_ s: String) -> String { day(s)?.formatted(.dateTime.month(.abbreviated).day()) ?? s }
    static func longDay(_ s: String) -> String { day(s)?.formatted(.dateTime.weekday(.abbreviated).month(.abbreviated).day().year()) ?? s }
    static func month(_ m: String, long: Bool = false) -> String {
        guard let d = day(m + "-01") else { return m }
        return long ? d.formatted(.dateTime.month(.wide).year()) : d.formatted(.dateTime.month(.abbreviated))
    }

    static func hour(_ h: Int) -> String {
        let d = Calendar.current.date(bySettingHour: h, minute: 0, second: 0, of: .now) ?? .now
        return d.formatted(.dateTime.hour())
    }

    /// Sunday first, like the server.
    static func weekday(_ i: Int, long: Bool = false) -> String {
        let names = long ? Calendar.current.weekdaySymbols : Calendar.current.shortWeekdaySymbols
        return names[i % 7]
    }
}

/// What a stats page says when it can't load. A server from before a page
/// existed answers 404, or sends figures in an older shape.
func statsError(_ error: Error) -> String {
    if (error as? WrenTVError)?.status == 404 || error is DecodingError {
        return "This needs a newer Wren TV server. Update the server to see it."
    }
    return error.localizedDescription
}
