import SwiftUI

// What the pages, menus and heroes can all do to a title.
extension AppState {
    /// A few words at the bottom of the window, gone again shortly.
    func say(_ text: String) {
        toast = text
        toastTask?.cancel()
        toastTask = Task {
            try? await Task.sleep(for: .seconds(3.2))
            if !Task.isCancelled { toast = nil }
        }
    }

    /// Plays a title whatever it is: a movie, a show's next episode, or one
    /// the server only has the listing of, which is added first.
    func play(title t: TitleView) async {
        if let i = t.item { return await play(any: i) }
        guard canStream else { return }
        do {
            guard let i = try await api?.addStreamTitle(tmdbId: t.tmdbId, mediaType: t.mediaType) else { return }
            await play(any: i)
        } catch {
            say(error.localizedDescription)
        }
    }

    func play(any i: Item) async {
        if i.isPlayable { return play(i) }
        do {
            guard let next = try await api?.item(i.id).nextEpisode else { return say("There’s no episode to play yet") }
            play(next, show: i.title)
        } catch {
            say(error.localizedDescription)
        }
    }

    func download(_ item: Item, show: Item? = nil, fileId: String? = nil) {
        downloads.add(item, show: show, fileId: fileId, server: server?.name ?? "")
        say("Downloading \(item.kind == "episode" ? item.episodeLabel : item.title)")
    }

    /// Asks the server to look for more versions. The title's page shows them
    /// as they come.
    func findVersions(_ item: Item) {
        Task {
            do {
                _ = try await api?.findVersions(item.id)
                say("Looking for new versions of \(item.showTitle ?? item.title)…")
                refreshTick += 1
            } catch {
                say(error.localizedDescription)
            }
        }
    }

    func stopContinuing(_ item: Item) {
        Task {
            do {
                try await api?.hideFromContinue(item.id)
                say("Removed from Continue Watching")
                refreshTick += 1
            } catch let e as WrenTVError where e.status == 404 || e.status == 405 {
                say("Your Wren TV server needs an update for this")
            } catch {
                say(error.localizedDescription)
            }
        }
    }
}

/// Words that show briefly at the bottom of the window.
struct ToastLayer: View {
    @Environment(AppState.self) private var state

    var body: some View {
        ZStack {
            if let t = state.toast {
                Text(t).font(.system(size: 13.5, weight: .medium)).foregroundStyle(Color.wrenCream)
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, 18).padding(.vertical, 11)
                    .background(Color.wrenRaisedHigh, in: Capsule())
                    .overlay(Capsule().strokeBorder(.white.opacity(0.1)))
                    .shadow(color: .black.opacity(0.45), radius: 16, y: 8)
                    .padding(.horizontal, 60).padding(.bottom, 28)
                    .id(t)
                    .transition(.opacity.combined(with: .offset(y: 12)))
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottom)
        .animation(.wren(0.3), value: state.toast)
        .allowsHitTesting(false)
    }
}

/// Puts a movie or show in one of the hand-picked collections, or takes it out.
struct CollectSheet: View {
    @Environment(AppState.self) private var state
    @Environment(\.dismiss) private var dismiss
    let item: Item
    @State private var collections: [WrenCollection]?
    @State private var inside: Set<String> = []
    @State private var error: String?
    @State private var listHeight: CGFloat = 0

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Add to collection").font(.heading(size: 20))
                    Text(item.title).font(.system(size: 13)).foregroundStyle(Color.wrenMuted).lineLimit(1)
                }
                Spacer()
                Button("Done") { dismiss() }.buttonStyle(.softCapsule).keyboardShortcut(.cancelAction)
            }
            if let collections {
                if collections.isEmpty {
                    VStack(spacing: 6) {
                        Image(systemName: "square.stack").font(.system(size: 26)).foregroundStyle(Color.wrenMuted).padding(.bottom, 6)
                        Text("No hand-picked collections").font(.system(size: 14.5, weight: .semibold))
                        Text("Make one in the server’s web console, then add to it here.")
                            .font(.system(size: 13)).foregroundStyle(Color.wrenMuted)
                            .multilineTextAlignment(.center).fixedSize(horizontal: false, vertical: true)
                    }
                    .frame(maxWidth: .infinity).padding(.vertical, 22)
                } else {
                    ScrollView {
                        VStack(spacing: 0) {
                            ForEach(collections) { c in
                                MenuRow(c.name, detail: "\(c.itemCount ?? 0) title\(c.itemCount == 1 ? "" : "s")", selected: inside.contains(c.id), keepsOpen: true) { toggle(c) }
                            }
                        }
                        .onGeometryChange(for: CGFloat.self, of: \.size.height) { listHeight = $0 }
                    }
                    // As tall as the list, until it's long enough to scroll.
                    .frame(height: min(max(listHeight, 40), 380))
                    .padding(.horizontal, -8)
                }
            } else {
                WrenSpinner().frame(maxWidth: .infinity).frame(height: 130)
            }
            if let error { Text(error).font(.system(size: 12.5)).foregroundStyle(Color.wrenBad) }
        }
        .padding(22)
        .frame(width: 400)
        .fixedSize(horizontal: false, vertical: true)
        .background(Color.wrenPanel)
        .foregroundStyle(Color.wrenCream)
        .task {
            do {
                async let all = state.api?.collections()
                async let mine = state.api?.itemCollections(item.id)
                inside = Set(try await mine ?? [])
                collections = (try await all ?? []).filter { $0.kind == "manual" }
            } catch {
                self.error = error.localizedDescription
                collections = collections ?? []
            }
        }
    }

    private func toggle(_ c: WrenCollection) {
        let on = !inside.contains(c.id)
        if on { inside.insert(c.id) } else { inside.remove(c.id) }
        Task {
            do {
                if on { try await state.api?.addToCollection(c.id, items: [item.id]) } else { try await state.api?.removeFromCollection(c.id, item: item.id) }
                error = nil
                state.refreshTick += 1
            } catch {
                if on { inside.remove(c.id) } else { inside.insert(c.id) }
                self.error = error.localizedDescription
            }
        }
    }
}
