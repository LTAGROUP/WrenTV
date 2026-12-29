import SwiftUI

/// A profile's monster in its circle.
struct ProfileFace: View {
    let avatar: String
    var color: String?
    /// Its first letter stands in for a monster this app doesn't have.
    var name = ""
    let size: CGFloat
    /// Now and then, where it's big enough to see.
    var blinks = false
    @Environment(\.accessibilityReduceMotion) private var still
    @State private var closed = false

    init(_ p: Profile, size: CGFloat, blinks: Bool = false) {
        self.init(avatar: p.avatar, color: p.color, name: p.name, size: size, blinks: blinks)
    }

    init(avatar: String, color: String? = nil, name: String = "", size: CGFloat, blinks: Bool = false) {
        self.avatar = avatar
        self.color = color
        self.name = name
        self.size = size
        self.blinks = blinks
    }

    static func ground(_ avatar: String, _ color: String?) -> Color {
        color.flatMap(Color.init(hex:)) ?? Monster.named(avatar).flatMap { Color(hex: $0.color) } ?? .wrenEmber
    }

    var body: some View {
        Group {
            if let monster = Monster.named(avatar) {
                Canvas { g, box in
                    g.scaleBy(x: box.width / 200, y: box.height / 200)
                    for s in monster.shapes {
                        var g = g
                        if closed, s.eye >= 0, s.eye < monster.eyes.count {
                            let e = monster.eyes[s.eye]
                            g.translateBy(x: e.x, y: e.y)
                            g.scaleBy(x: 1, y: 0.1)
                            g.translateBy(x: -e.x, y: -e.y)
                        }
                        if let f = s.fill { g.fill(s.path, with: .color(f)) }
                        if let c = s.stroke { g.stroke(s.path, with: .color(c), style: StrokeStyle(lineWidth: s.width, lineCap: .round, lineJoin: .round)) }
                    }
                }
            } else {
                Text(name.first.map { String($0).uppercased() } ?? "?").font(.heading(size: size * 0.44)).foregroundStyle(.white)
            }
        }
        .frame(width: size, height: size)
        .background(Self.ground(avatar, color))
        .clipShape(Circle())
        .accessibilityHidden(true)
        .task(id: "\(blinks) \(still)") {
            guard blinks, !still else { return }
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(.random(in: 2.4...6)))
                guard !Task.isCancelled else { break }
                closed = true
                try? await Task.sleep(for: .milliseconds(130))
                closed = false
            }
        }
    }
}

/// Whoever is watching: their monster, or their initial on a server that has
/// no profiles.
struct ViewerFace: View {
    @Environment(AppState.self) private var state
    let size: CGFloat

    var body: some View {
        if let p = state.profile { ProfileFace(p, size: size) } else { Avatar(name: state.viewerName, size: size) }
    }
}

/// A round face with something small on its corner: a lock, or a pencil.
struct FaceBadge: View {
    let symbol: String
    let size: CGFloat
    var ground = Color.wrenBackground

    var body: some View {
        Image(systemName: symbol).font(.system(size: size * 0.46, weight: .semibold)).foregroundStyle(Color.wrenCream)
            .frame(width: size, height: size)
            .background(Color.wrenRaisedHigh, in: Circle())
            .background(Circle().fill(ground).padding(-size * 0.12))
            .accessibilityHidden(true)
    }
}

/// Everyone else on the account, in the profile menu.
struct ProfileSwitchRow: View {
    @Environment(AppState.self) private var state
    /// Closes the menu this is in.
    let close: () -> Void

    var body: some View {
        ScrollView(.horizontal) {
            HStack(alignment: .top, spacing: 0) {
                ForEach(state.profiles.list.filter { $0.id != state.profile?.id }) { p in
                    cell(p.name, hint: p.hasPin ? "Has a PIN" : "") {
                        ProfileFace(p, size: 50)
                            .overlay(alignment: .bottomTrailing) { if p.hasPin { FaceBadge(symbol: "lock.fill", size: 19, ground: .wrenRaised).offset(x: 3, y: 3) } }
                    } action: {
                        close()
                        state.switchTo(p)
                    }
                }
                if state.profiles.canManage {
                    cell("Add", hint: "") { AddFace(size: 50) } action: {
                        close()
                        state.profiles.page = .add
                    }
                }
            }
            .padding(.vertical, 6)
        }
        .scrollIndicators(.hidden)
        .scrollBounceBehavior(.basedOnSize, axes: .horizontal)
    }

    private func cell(_ name: String, hint: String, @ViewBuilder face: () -> some View, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            VStack(spacing: 7) {
                face()
                Text(name).font(.system(size: 12.5, weight: .medium)).foregroundStyle(Color.wrenCream).lineLimit(1).frame(maxWidth: 68)
            }
            .frame(width: 74)
            .padding(.vertical, 4)
            .contentShape(Rectangle())
        }
        .buttonStyle(FacePress())
        .accessibilityLabel(name == "Add" ? "Add profile" : "Switch to \(name)")
        .accessibilityHint(hint)
    }
}

/// The dashed circle that adds someone.
struct AddFace: View {
    let size: CGFloat

    var body: some View {
        Image(systemName: "plus").font(.system(size: size * 0.3, weight: .medium)).foregroundStyle(Color.wrenMuted)
            .frame(width: size, height: size)
            .background(.white.opacity(0.04), in: Circle())
            .overlay(Circle().strokeBorder(.white.opacity(0.24), style: StrokeStyle(lineWidth: size > 80 ? 2.5 : 2, dash: [size * 0.07, size * 0.055])))
            .accessibilityHidden(true)
    }
}

/// Faces grow a little under the pointer and sink when pressed.
struct FacePress: ButtonStyle {
    @State private var hover = false

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? 0.95 : hover ? 1.05 : 1)
            .animation(.wren(0.2), value: configuration.isPressed)
            .animation(.wren(0.2), value: hover)
            #if !os(tvOS)
            .onHover { hover = $0 }
            #endif
    }
}

extension AppState {
    /// Goes to someone else's profile, asking for their PIN if they have one.
    func switchTo(_ p: Profile) {
        guard p.id != profile?.id else { return }
        if p.hasPin { return profiles.page = .open(p.id) }
        Task {
            do { try await openProfile(p) } catch let e as WrenTVError where e.pinRequired {
                // It got one since the list was loaded.
                await refreshProfiles()
                profiles.page = .open(p.id)
            } catch { say(error.localizedDescription) }
        }
    }
}

extension Profile {
    /// A line about it for settings.
    func about(now: Bool) -> String {
        let up = kidsRating.map { r in ProfileDraft.ratings(with: r).first { $0.0 == r }?.1 ?? r }
        let parts = [main ? "Main profile" : nil, kids ? "Kids" + (up.map { ", up to \($0)" } ?? "") : nil, hasPin ? "PIN" : nil, now ? "Watching now" : nil]
        let text = parts.compactMap { $0 }.joined(separator: " · ")
        return text.isEmpty ? "No PIN" : text
    }
}

/// A profile as it's being changed.
struct ProfileDraft: Hashable {
    var id: String?
    var name = ""
    var avatar = Monster.egg
    var color: String?
    var main = false
    var kids = false
    var rating = "TV-PG"
    private var hadPIN = false
    /// A new PIN, or "" to take it away.
    var pin: String?

    init() {}
    init(_ p: Profile) {
        id = p.id
        name = p.name
        avatar = p.avatar
        color = p.color.flatMap { $0.isEmpty ? nil : $0 }
        main = p.main
        kids = p.kids
        rating = p.kidsRating ?? rating
        hadPIN = p.hasPin
    }

    var isNew: Bool { id == nil }
    var trimmed: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }
    var named: Bool { !trimmed.isEmpty }
    var hasPIN: Bool { pin.map { !$0.isEmpty } ?? hadPIN }
    mutating func removePIN() { pin = hadPIN ? "" : nil }

    /// `others` when the kids settings may be sent: only the main profile's to change.
    func change(others: Bool) -> ProfileChange {
        ProfileChange(name: trimmed, avatar: avatar, color: color ?? "", kids: others ? kids : nil, kidsRating: others && kids ? rating : nil, pin: pin)
    }

    /// The server goes by age, so films and shows share each of these.
    static func ratings(with now: String) -> [(String, String)] {
        let usual = [("TV-G", "G and TV-G"), ("TV-Y7", "TV-Y7"), ("TV-PG", "PG and TV-PG"), ("PG-13", "PG-13"), ("TV-14", "TV-14")]
        return usual.contains { $0.0 == now } ? usual : usual + [(now, now)]
    }
}
