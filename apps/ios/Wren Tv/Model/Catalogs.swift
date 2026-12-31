import Foundation

/// The page of the viewer's own catalogs.
struct CatalogsRoute: Hashable {}

/// A list the viewer put on their own pages, from an addon, a list site or
/// an account they linked. Nobody else sees it.
struct MyCatalog: Decodable, Identifiable, Hashable {
    var id: String
    var name: String
    /// Where it comes from: "MDBList", or an addon's address.
    var from: String
    var showOnHome: Bool
    var titles: Int
    /// Its titles are being read for the first time.
    var loading: Bool?
    var error: String?

    var detail: String {
        "\(from) · \(error?.isEmpty == false ? error! : loading == true ? "Reading its titles…" : counted(titles, "title"))"
    }
}

/// Something that can be added.
struct FoundCatalog: Codable, Identifiable, Hashable {
    var source: String
    var ref: String?
    var sourceId: Int?
    var name: String
    /// Tells ones of the same name apart ("Movies").
    var detail: String?
    var count: Int?
    var added: Bool?

    var id: String { "\(source)|\(ref ?? "")|\(sourceId ?? 0)" }
    var about: String {
        [detail, count.flatMap { $0 > 0 ? counted($0, "title") : nil }].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
    }
}

/// A linked account, and the lists it has.
struct CatalogAccount: Decodable, Identifiable {
    var tracker: String
    var label: String
    var lists: [FoundCatalog]
    var error: String?
    var id: String { tracker }
}

/// The viewer's catalogs, and what they can add.
@MainActor @Observable
final class MyCatalogs {
    private(set) var list: [MyCatalog]?
    /// Why the list couldn't load.
    private(set) var error: String?
    private(set) var accounts: [CatalogAccount] = []
    /// What the address typed holds.
    private(set) var found: [FoundCatalog] = []
    private(set) var finding = false
    /// Why there's nothing to add from the address.
    private(set) var note: String?
    /// Being added now.
    private(set) var adding: Set<String> = []
    private var ticks = 0
    /// Changing it loads again.
    var tick: Int { ticks }

    static let about = "Paste a Stremio addon’s address, or a list from MDBList, Letterboxd, AniList or TMDB. Only you see what you add."
    static let homeNote = "Turned off, a catalog leaves Home and stays under Collections. Change the order in Page layouts."
    static let empty = "Add one below. It becomes a row on your Home, and a page of its own."

    /// Loads everything, then keeps checking while one is being read.
    func watch(_ api: WrenTVAPI?) async {
        guard let api else { return }
        await load(api)
        if list != nil, accounts.isEmpty, let a = try? await api.catalogAccounts() { accounts = a }
        while !Task.isCancelled, list?.contains(where: { $0.loading == true }) == true {
            try? await Task.sleep(for: .seconds(2))
            await load(api)
        }
    }

    private func load(_ api: WrenTVAPI) async {
        do {
            list = try await api.catalogs()
            error = nil
        } catch {
            guard !Task.isCancelled, list == nil else { return }
            self.error = (error as? WrenTVError)?.status == 404 ? "This server needs an update first. Ask its owner to install the newest Wren TV." : error.localizedDescription
        }
    }

    func find(_ address: String, _ api: WrenTVAPI?) async {
        let url = address.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let api, !url.isEmpty, !finding else { return }
        finding = true
        note = nil
        found = []
        defer { finding = false }
        do { found = try await api.findCatalogs(url) } catch { note = error.localizedDescription }
    }

    func add(_ f: FoundCatalog, _ api: WrenTVAPI?) async throws {
        guard let api, adding.insert(f.id).inserted else { return }
        defer { adding.remove(f.id) }
        list = try await api.addCatalogs([f])
        for i in found.indices where found[i].id == f.id { found[i].added = true }
        for a in accounts.indices { for i in accounts[a].lists.indices where accounts[a].lists[i].id == f.id { accounts[a].lists[i].added = true } }
        ticks += 1
    }

    /// Changes one, and shows it at once.
    func set(_ c: MyCatalog, name: String? = nil, home: Bool? = nil, _ api: WrenTVAPI?) async throws {
        guard let api, let i = list?.firstIndex(where: { $0.id == c.id }) else { return }
        let before = list
        if let name { list?[i].name = name }
        if let home { list?[i].showOnHome = home }
        do { try await api.setCatalog(c.id, name: name, home: home) } catch {
            list = before
            throw error
        }
    }

    func refresh(_ c: MyCatalog, _ api: WrenTVAPI?) async throws {
        guard let api else { return }
        try await api.refreshCatalog(c.id)
        await load(api)
    }

    func remove(_ c: MyCatalog, _ api: WrenTVAPI?) async throws {
        guard let api else { return }
        try await api.deleteCatalog(c.id)
        list?.removeAll { $0.id == c.id }
        // It can be added again.
        found = []
        accounts = (try? await api.catalogAccounts()) ?? []
    }
}

extension WrenTVAPI {
    private struct Mine: Decodable { var catalogs: [MyCatalog] }

    func catalogs() async throws -> [MyCatalog] {
        let r: Mine = try await get("/api/me/catalogs")
        return r.catalogs
    }

    func addCatalogs(_ c: [FoundCatalog]) async throws -> [MyCatalog] {
        let r: Mine = try await post("/api/me/catalogs", ["catalogs": c])
        return r.catalogs
    }

    func findCatalogs(_ url: String) async throws -> [FoundCatalog] {
        struct Found: Decodable { var catalogs: [FoundCatalog] }
        let r: Found = try await post("/api/me/catalogs/find", ["url": url])
        return r.catalogs
    }

    func catalogAccounts() async throws -> [CatalogAccount] {
        struct Accounts: Decodable { var accounts: [CatalogAccount] }
        let r: Accounts = try await get("/api/me/catalogs/lists")
        return r.accounts
    }

    func setCatalog(_ id: String, name: String?, home: Bool?) async throws {
        struct Change: Encodable { var name: String?; var showOnHome: Bool? }
        try await send("PATCH", "/api/me/catalogs/\(id)", body: Change(name: name, showOnHome: home))
    }

    func refreshCatalog(_ id: String) async throws { try await send("POST", "/api/me/catalogs/\(id)/refresh") }
    func deleteCatalog(_ id: String) async throws { try await send("DELETE", "/api/me/catalogs/\(id)") }
}
