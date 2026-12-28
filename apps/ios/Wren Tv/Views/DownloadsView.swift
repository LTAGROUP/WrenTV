import SwiftUI

/// Movies and episodes saved on this device. Plays without a connection.
struct DownloadsView: View {
    @Environment(AppState.self) private var state
    @State private var confirmRemove: OfflineItem?

    private var downloads: DownloadManager { state.downloads }

    var body: some View {
        let movies = downloads.items.filter { !$0.isEpisode }.sorted { $0.title < $1.title }
        let shows = Dictionary(grouping: downloads.items.filter(\.isEpisode)) { $0.showTitle ?? "" }
            .sorted { $0.key < $1.key }
        List {
            if downloads.items.isEmpty {
                ContentUnavailableView("No downloads", systemImage: "arrow.down.circle",
                                       description: Text("Use Download on a movie, episode or season to watch it without a connection."))
                    .frame(maxWidth: .infinity, minHeight: 360)
                    .listRowSeparator(.hidden)
                    .listRowBackground(Color.clear)
            }
            if !movies.isEmpty {
                Section { ForEach(movies) { row($0) } } header: { RowsHeading("Movies") }
            }
            ForEach(shows, id: \.key) { show, eps in
                Section {
                    ForEach(eps.sorted { ($0.seasonNumber, $0.episodeNumber) < ($1.seasonNumber, $1.episodeNumber) }) { row($0) }
                } header: { RowsHeading(show) }
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle("Downloads")
        .navigationSubtitleIfAvailable(downloads.usedBytes > 0 ? ByteCountFormatter.string(fromByteCount: downloads.usedBytes, countStyle: .file) + " on this \(UIDevice.current.model)" : "")
        .scrollContentBackground(.hidden)
        .background(Color.wrenBackground.ignoresSafeArea())
        .removeDownloadAlert($confirmRemove)
    }

    private func row(_ x: OfflineItem) -> some View {
        HStack(spacing: 12) {
            poster(x)
            VStack(alignment: .leading, spacing: 3) {
                Text(x.isEpisode ? "S\(x.seasonNumber) · E\(x.episodeNumber) · \(x.title)" : x.title).font(.subheadline.weight(.semibold)).lineLimit(1)
                statusLine(x)
                if x.active || x.status == .paused, x.size > 0 {
                    ProgressView(value: x.fraction).tint(Color.wrenEmber).padding(.top, 3)
                }
            }
            Spacer(minLength: 4)
            actions(x)
            MenuButton(width: 240, style: { RoundStyle(size: 38, on: $0) }) {
                if x.status == .done {
                    MenuRow("Play", symbol: "play.fill") { play(x) }
                    MenuRow("Start over", symbol: "arrow.counterclockwise") { play(x, fromStart: true) }
                    MenuDivider()
                }
                MenuRow("Remove download", symbol: "trash", destructive: true) { confirmRemove = x }
            } label: { Image(systemName: "ellipsis") }
                .accessibilityLabel("More")
        }
        .padding(.vertical, 3)
        .contentShape(Rectangle())
        .onTapGesture { if x.status == .done { play(x) } }
        .listRowInsets(EdgeInsets(top: 8, leading: 12, bottom: 8, trailing: 12))
        .listRowBackground(Color.wrenPanel)
        .swipeActions {
            // Not `.destructive`: that takes the row away before the question is answered.
            Button { confirmRemove = x } label: { Label("Remove", systemImage: "trash") }.tint(.wrenEmber)
        }
    }

    private func poster(_ x: OfflineItem) -> some View {
        let w: CGFloat = x.isEpisode ? 104 : 46
        return Group {
            if let url = downloads.posterURL(x), let img = UIImage(contentsOfFile: url.path) {
                Image(uiImage: img).resizable().aspectRatio(contentMode: .fill)
            } else {
                Color.wrenRaised.overlay(Image(systemName: x.isEpisode ? "tv" : "film").foregroundStyle(Color.wrenMuted))
            }
        }
        .frame(width: w, height: x.isEpisode ? 59 : 69)
        .clipShape(RoundedRectangle(cornerRadius: 8))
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
        .font(.footnote)
        .foregroundStyle(Color.wrenMuted)
        .lineLimit(1)
    }

    @ViewBuilder
    private func actions(_ x: OfflineItem) -> some View {
        switch x.status {
        case .done:
            Button { play(x) } label: {
                Image(systemName: "play.fill").font(.system(size: 14)).foregroundStyle(Color.wrenInk).offset(x: 1)
                    .frame(width: 38, height: 38).background(Color.wrenCream, in: Circle())
            }
            .buttonStyle(PlainPress())
            .accessibilityLabel("Play")
        case .downloading, .preparing, .waiting: RoundButton("pause.fill", "Pause", size: 38) { downloads.pause(x.id) }
        case .paused, .failed:
            RoundButton(x.status == .failed ? "arrow.clockwise" : "arrow.down.to.line", x.status == .failed ? "Try again" : "Resume", size: 38) { downloads.resume(x.id) }
                .disabled(state.api == nil)
        }
    }

    private func play(_ x: OfflineItem, fromStart: Bool = false) {
        guard let url = downloads.localURL(x) else { return }
        state.play(PlayTarget(itemId: x.id, title: x.displayTitle, subtitle: x.subtitle, fromStart: fromStart,
                                                    localFile: url.path, localPosition: x.position))
    }
}

/// Download controls for a movie or episode page.
struct DownloadButton: View {
    @Environment(AppState.self) private var state
    let item: Item
    var show: Item?
    var fileId: String?
    @State private var confirmRemove: OfflineItem?

    var body: some View {
        let x = state.downloads.item(item.id)
        if let x, x.status == .done {
            ActionCaption("Downloaded") {
                MenuButton(width: 260, style: { _ in RoundStyle(size: 46, on: true) }) {
                    MenuRow("Play the download", symbol: "play.fill") { state.play(x) }
                    MenuRow("Remove download", symbol: "trash", destructive: true) { confirmRemove = x }
                } label: { Image(systemName: "arrow.down.to.line") }
                .accessibilityLabel("Downloaded")
            }
            .removeDownloadAlert($confirmRemove)
        } else if let x, x.active || x.status == .waiting {
            ActionCaption(x.status == .downloading ? "\(Int(x.fraction * 100))%" : "Preparing") {
                Button { state.downloads.pause(x.id) } label: {
                    Image(systemName: "pause.fill")
                        .frame(width: 46, height: 46)
                        .overlay { Circle().trim(from: 0, to: x.status == .downloading ? x.fraction : 0).stroke(Color.wrenEmber, lineWidth: 3).rotationEffect(.degrees(-90)).padding(1.5) }
                }
                .buttonStyle(RoundStyle(size: 46))
                .accessibilityLabel("Downloading. Pause")
            }
        } else {
            ActionButton(symbol: x?.status == .failed ? "arrow.clockwise" : "arrow.down.to.line",
                         name: x?.status == .failed ? "Try the download again" : x?.status == .paused ? "Resume download" : "Download", caption: "Download") {
                state.download(item, show: show, fileId: fileId)
            }
        }
    }
}

private extension View {
    /// Asks before a download goes, in the middle of the screen: the system's
    /// other question is a bubble that points at whatever it's attached to.
    func removeDownloadAlert(_ item: Binding<OfflineItem?>) -> some View { modifier(RemoveDownloadAlert(item: item)) }
}

private struct RemoveDownloadAlert: ViewModifier {
    @Environment(AppState.self) private var state
    @Binding var item: OfflineItem?

    func body(content: Content) -> some View {
        content.alert("Remove this download?", isPresented: Binding(get: { item != nil }, set: { if !$0 { item = nil } }), presenting: item) { x in
            Button("Remove", role: .destructive) { state.downloads.remove(x.id) }
            Button("Cancel", role: .cancel) {}
        } message: { x in
            Text("\(x.subtitle.map { "\(x.displayTitle), \($0)" } ?? x.displayTitle) is deleted from this \(UIDevice.current.model). It stays on the server.")
        }
    }
}
