package com.wrentv.tv.data

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** "1 title", "8 titles". */
fun counted(n: Int, word: String): String = "$n $word${if (n == 1) "" else "s"}"

/**
 * A list the viewer put on their own pages, from an addon, a list site or an
 * account they linked. Nobody else sees it.
 */
@Serializable
data class MyCatalog(
    val id: String,
    val name: String = "",
    /** Where it comes from: "MDBList", or an addon's address. */
    val from: String = "",
    val showOnHome: Boolean = false,
    val titles: Int = 0,
    /** Its titles are being read for the first time. */
    val loading: Boolean = false,
    val error: String? = null,
) {
    val detail: String get() = "$from · ${error?.takeIf { it.isNotEmpty() } ?: if (loading) "Reading its titles…" else counted(titles, "title")}"
}

/** Something that can be added. */
@Serializable
data class FoundCatalog(
    val source: String,
    val ref: String? = null,
    val sourceId: Int? = null,
    val name: String = "",
    /** Tells ones of the same name apart ("Movies"). */
    val detail: String? = null,
    val count: Int? = null,
    val added: Boolean? = null,
) {
    val id: String get() = "$source|${ref.orEmpty()}|${sourceId ?: 0}"
    val about: String get() = listOfNotNull(detail?.takeIf { it.isNotEmpty() }, count?.takeIf { it > 0 }?.let { counted(it, "title") }).joinToString(" · ")
}

/** A linked account, and the lists it has. */
@Serializable
data class CatalogAccount(val tracker: String, val label: String = "", val lists: List<FoundCatalog> = emptyList(), val error: String? = null)

/** The viewer's catalogs, and what they can add. Used from the main thread. */
class MyCatalogs {
    var list by mutableStateOf<List<MyCatalog>?>(null); private set
    /** Why the list couldn't load. */
    var error by mutableStateOf<String?>(null); private set
    var accounts by mutableStateOf<List<CatalogAccount>>(emptyList()); private set
    /** What the address typed holds. */
    var found by mutableStateOf<List<FoundCatalog>>(emptyList()); private set
    var finding by mutableStateOf(false); private set
    /** Why there's nothing to add from the address. */
    var note by mutableStateOf<String?>(null); private set
    /** Being added now. */
    var adding by mutableStateOf<Set<String>>(emptySet()); private set
    /** Changing it loads again. */
    var tick by mutableIntStateOf(0); private set

    /** Loads everything, then keeps checking while one is being read. */
    suspend fun watch(api: WrenTVApi?) {
        if (api == null) return
        load(api)
        if (list != null && accounts.isEmpty()) attempt { api.catalogAccounts() }?.let { accounts = it }
        while (list?.any { it.loading } == true) {
            delay(2000)
            load(api)
        }
    }

    private suspend fun load(api: WrenTVApi) {
        try {
            list = api.catalogs()
            error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (list == null) error = if ((e as? WrenTVException)?.status == 404) "This server needs an update first. Ask its owner to install the newest Wren TV." else e.message ?: "Couldn’t load"
        }
    }

    suspend fun find(address: String, api: WrenTVApi?) {
        val url = address.trim()
        if (api == null || url.isEmpty() || finding) return
        finding = true
        note = null
        found = emptyList()
        try {
            found = api.findCatalogs(url)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            note = e.message ?: "Couldn’t find anything there"
        } finally {
            finding = false
        }
    }

    suspend fun add(f: FoundCatalog, api: WrenTVApi?) {
        if (api == null || f.id in adding) return
        adding = adding + f.id
        try {
            list = api.addCatalogs(listOf(f))
            fun mark(l: List<FoundCatalog>) = l.map { if (it.id == f.id) it.copy(added = true) else it }
            found = mark(found)
            accounts = accounts.map { it.copy(lists = mark(it.lists)) }
            tick++
        } finally {
            adding = adding - f.id
        }
    }

    /** Changes one, and shows it at once. */
    suspend fun set(c: MyCatalog, api: WrenTVApi?, name: String? = null, home: Boolean? = null) {
        if (api == null) return
        val before = list
        list = before?.map { if (it.id == c.id) it.copy(name = name ?: it.name, showOnHome = home ?: it.showOnHome) else it }
        try { api.setCatalog(c.id, name, home) } catch (e: Exception) { list = before; throw e }
    }

    suspend fun refresh(c: MyCatalog, api: WrenTVApi?) {
        if (api == null) return
        api.refreshCatalog(c.id)
        load(api)
        tick++
    }

    suspend fun remove(c: MyCatalog, api: WrenTVApi?) {
        if (api == null) return
        api.deleteCatalog(c.id)
        list = list?.filter { it.id != c.id }
        // It can be added again.
        found = emptyList()
        accounts = attempt { api.catalogAccounts() }.orEmpty()
    }

    private suspend fun <T> attempt(f: suspend () -> T): T? = try { f() } catch (e: CancellationException) { throw e } catch (_: Exception) { null }

    companion object {
        const val ABOUT = "Paste a Stremio addon’s address, or a list from MDBList, Letterboxd, AniList or TMDB. Only you see what you add."
        const val HOME_NOTE = "Turned off, a catalog leaves Home and stays under Collections. Change the order in Page layouts."
        const val EMPTY = "Add one below. It becomes a row on your Home, and a page of its own."
        const val REMOVING = "Its row and page go. Your movies and shows aren’t touched."
    }
}

@Serializable private data class Mine(val catalogs: List<MyCatalog> = emptyList())
@Serializable private data class Found(val catalogs: List<FoundCatalog> = emptyList())
@Serializable private data class Accounts(val accounts: List<CatalogAccount> = emptyList())

suspend fun WrenTVApi.catalogs(): List<MyCatalog> = json.decodeFromString<Mine>(send("GET", "/api/me/catalogs")).catalogs

suspend fun WrenTVApi.addCatalogs(c: List<FoundCatalog>): List<MyCatalog> =
    json.decodeFromString<Mine>(send("POST", "/api/me/catalogs", body = buildJsonObject { put("catalogs", json.encodeToJsonElement(ListSerializer(FoundCatalog.serializer()), c)) })).catalogs

suspend fun WrenTVApi.findCatalogs(url: String): List<FoundCatalog> =
    json.decodeFromString<Found>(send("POST", "/api/me/catalogs/find", body = buildJsonObject { put("url", url) })).catalogs

suspend fun WrenTVApi.catalogAccounts(): List<CatalogAccount> = json.decodeFromString<Accounts>(send("GET", "/api/me/catalogs/lists")).accounts

suspend fun WrenTVApi.setCatalog(id: String, name: String?, home: Boolean?) {
    send("PATCH", "/api/me/catalogs/$id", body = buildJsonObject { name?.let { put("name", it) }; home?.let { put("showOnHome", it) } })
}

suspend fun WrenTVApi.refreshCatalog(id: String) { send("POST", "/api/me/catalogs/$id/refresh") }
suspend fun WrenTVApi.deleteCatalog(id: String) { send("DELETE", "/api/me/catalogs/$id") }
