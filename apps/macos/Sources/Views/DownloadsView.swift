import SwiftUI

/// Movies and episodes saved on this Mac. Plays without a connection.
struct DownloadsView: View {
    @Environment(AppState.self) private var state
    @State private var confirmRemove: OfflineItem?

    private var downloads: DownloadManager { state.downloads }

    var body: some View {
        let movies = downloads.items.filter { !$0.isEpisode }.sorted { $0.title < $1.title }
        let shows = Dictionary(grouping: downloads.items.filter(\.isEpisode)) { $0.showTitle ?? "" }
            .sorted { $0.key < $1.key }
        PageScroll(maxWidth: 900) {
            PageHeader("Downloads", subtitle: downloads.usedBytes > 0 ? ByteCountFormatter.string(fromByteCount: downloads.usedBytes, countStyle: .file) + " on this Mac" : nil) {
                Button { NSWorkspace.shared.open(downloads.folder) } label: { Label("Show in Finder", systemImage: "folder") }.buttonStyle(ChipStyle())
            }
            if downloads.items.isEmpty {
                ContentUnavailableView("No downloads", systemImage: "arrow.down.circle",
                                       description: Text("Use Download on a movie, episode or season to watch it without a connection."))
                    .frame(maxWidth: .infinity)
                    .padding(.top, 80)
            }
            if !movies.isEmpty {
                CardSection("Movies", subtitle: count(movies.count, "movie")) { ForEach(movies) { row($0) } }
            }
            ForEach(shows, id: \.key) { show, eps in
                CardSection(show, subtitle: count(eps.count, "episode")) {
                    ForEach(eps.sorted { ($0.seasonNumber, $0.episodeNumber) < ($1.seasonNumber, $1.episodeNumber) }) { row($0) }
                }
            }
        }
        .pageScroll()
        .confirmationDialog("Remove \(confirmRemove?.displayTitle ?? "")?", isPresented: Binding(get: { confirmRemove != nil }, set: { if !$0 { confirmRemove = nil } })) {
            Button("Remove Download", role: .destructive) {
                if let x = confirmRemove { downloads.remove(x.id) }
            }
        } message: {
            Text("The copy on this Mac is deleted. It stays on the server.")
        }
    }

    private func count(_ n: Int, _ noun: String) -> String { "\(n) \(noun)\(n == 1 ? "" : "s")" }

    private func row(_ x: OfflineItem) -> some View {
        HStack(spacing: 16) {
            poster(x)
            VStack(alignment: .leading, spacing: 4) {
                Text(x.isEpisode ? "S\(x.seasonNumber) · E\(x.episodeNumber) · \(x.title)" : x.title).font(.system(size: 14.5, weight: .semibold)).lineLimit(1)
                statusLine(x)
                if x.active || x.status == .paused, x.size > 0 {
                    Capsule().fill(Color.wrenCream.opacity(0.14)).frame(height: 4)
                        .overlay(alignment: .leading) {
                            GeometryReader { g in Capsule().fill(Color.wrenEmber).frame(width: max(4, g.size.width * min(x.fraction, 1))) }
                        }
                        .frame(maxWidth: 360).padding(.top, 5)
                }
            }
            Spacer(minLength: 0)
            actions(x)
        }
        .contentShape(Rectangle())
        .onTapGesture(count: 2) { state.play(x) }
        .rightClickMenu {
            MenuTitle(title: x.title, detail: x.isEpisode ? x.displayTitle : nil)
            if x.status == .done {
                MenuRow("Play", symbol: "play.fill") { state.play(x) }
                MenuRow("Start over", symbol: "arrow.counterclockwise") { state.play(x, fromStart: true) }
                MenuRow("Show in Finder", symbol: "folder") { downloads.revealInFinder(x) }
                MenuDivider()
            }
            MenuRow("Remove download", symbol: "trash", destructive: true) { confirmRemove = x }
        }
    }

    private func poster(_ x: OfflineItem) -> some View {
        // A still where there is one; a movie's poster fills the same space.
        Color.wrenRaised
            .overlay {
                if let url = downloads.posterURL(x), let img = NSImage(contentsOf: url) {
                    Image(nsImage: img).resizable().aspectRatio(contentMode: .fill)
                } else {
                    Image(systemName: x.isEpisode ? "tv" : "film").foregroundStyle(Color.wrenMuted)
                }
            }
            .frame(width: 150, height: 84)
            .clipShape(RoundedRectangle(cornerRadius: 9, style: .continuous))
    }

    @ViewBuilder
    private func statusLine(_ x: OfflineItem) -> some View {
        let size = x.size > 0 ? ByteCountFormatter.string(fromByteCount: x.size, countStyle: .file) : nil
        Group {
            switch x.status {
            case .done:
                Text([x.label, size, x.position > 30 && x.duration > 0 ? "\(Int(x.position / x.duration * 100))% watched" : nil]
                    .compactMap { $0 }.joined(separator: " · "))
            case .downloading:
                Text("\(ByteCountFormatter.string(fromByteCount: x.received, countStyle: .file))\(size.map { " of \($0)" } ?? "")")
            case .preparing:
                Text(x.message ?? "Preparing…")
            case .waiting:
                Text(state.api == nil ? "Waiting for the server" : "Queued")
            case .paused:
                Text(x.message ?? "Paused")
            case .failed:
                Text(x.message ?? "Failed").foregroundStyle(Color.wrenBad)
            }
        }
        .font(.system(size: 12.5))
        .foregroundStyle(Color.wrenMuted)
        .lineLimit(1)
    }

    private func actions(_ x: OfflineItem) -> some View {
        HStack(spacing: 8) {
            switch x.status {
            case .done:
                Button { state.play(x) } label: { Label("Play", systemImage: "play.fill") }.buttonStyle(PrimaryCapsuleStyle(height: 36))
            case .downloading, .preparing, .waiting:
                RoundButton("pause.fill", "Pause", size: 36) { downloads.pause(x.id) }
            case .paused, .failed:
                RoundButton(x.status == .failed ? "arrow.clockwise" : "arrow.down", x.status == .failed ? "Try again" : "Resume", size: 36) { downloads.resume(x.id) }
                    .disabled(state.api == nil)
            }
            RoundButton("trash", "Remove download", size: 36) { confirmRemove = x }
        }
    }
}

/// Downloads in a window of their own, which works without the server. What's
/// played from here plays here.
struct DownloadsWindow: View {
    @Environment(AppState.self) private var state
    @State private var menus = MenuHost()

    var body: some View {
        // Away from the server the main window has nothing to show, so the
        // player opens over this one.
        let away = state.user == nil && state.playing?.localFile != nil
        ZStack {
            DownloadsView().menuHost(menus).disabled(away)
            if state.user == nil { PlayerLayer() }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color.wrenBackground)
        .ignoresSafeArea()
        .foregroundStyle(Color.wrenCream)
        .background(WindowSetup(buttonsHidden: away))
    }
}

/// Saving a movie or episode to this Mac, on its page.
struct DownloadButton: View {
    @Environment(AppState.self) private var state
    let item: Item
    var show: Item?
    var fileId: String?

    var body: some View {
        let x = state.downloads.item(item.id)
        if let x, x.status == .done {
            MenuButton(id: "download", minWidth: 220, style: { _ in RoundStyle(on: true) }) {
                VStack(alignment: .leading, spacing: 0) {
                    MenuRow("Play the downloaded copy", symbol: "play.fill") { state.play(x) }
                    MenuRow("Show in Finder", symbol: "folder") { state.downloads.revealInFinder(x) }
                    MenuDivider()
                    MenuRow("Remove download", symbol: "trash") { state.downloads.remove(x.id) }
                }
            } label: { Image(systemName: "arrow.down.circle.fill") }
                .tip("Downloaded")
        } else if let x, x.active || x.status == .waiting {
            Button { state.downloads.pause(x.id) } label: {
                Image(systemName: "pause.fill").font(.system(size: 12))
                    .overlay {
                        Circle().trim(from: 0, to: x.status == .downloading ? max(0.02, x.fraction) : 0.02)
                            .stroke(Color.wrenEmber, style: StrokeStyle(lineWidth: 3, lineCap: .round))
                            .rotationEffect(.degrees(-90)).frame(width: 40, height: 40)
                    }
            }
            .buttonStyle(RoundStyle())
            .tip(x.status == .downloading ? "\(Int(x.fraction * 100))% downloaded. Click to pause" : (x.message ?? "Preparing…"))
        } else {
            RoundButton("arrow.down.to.line", x?.status == .failed ? "Try the download again" : x?.status == .paused ? "Resume download" : "Download") {
                if let x { state.downloads.resume(x.id) } else { state.download(item, show: show, fileId: fileId) }
            }
        }
    }
}
