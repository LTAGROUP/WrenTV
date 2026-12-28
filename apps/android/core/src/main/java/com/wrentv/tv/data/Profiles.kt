package com.wrentv.tv.data

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable

// Profiles: several people on one account, each with their own history,
// watchlist and settings. The server keeps them and says who a token is for,
// so switching means swapping the app's token for another person's.
//
// Only the open profile's token is ever saved. The one from signing in is the
// main profile's, and keeping it beside a child's would be a way around its PIN.

@Serializable
data class Profile(
    val id: String,
    val name: String = "",
    /** One of [Monsters], unless a newer app picked it. */
    val avatar: String = "",
    /** "#rrggbb", or null for the monster's own. */
    val color: String? = null,
    /** The account's first profile, which looks after the others. */
    val main: Boolean = false,
    val kids: Boolean = false,
    val kidsRating: String? = null,
    val hasPin: Boolean = false,
)

@Serializable
data class ProfileList(
    val profiles: List<Profile> = emptyList(),
    /** The open profile may add, change and delete the others. */
    val canManage: Boolean = false,
    /** A new account that hasn't picked a name and monster yet. */
    val setup: Boolean = false,
)

/** What to change about a profile. Whatever is null stays as it is. */
@Serializable
data class ProfileChange(
    val name: String? = null,
    val avatar: String? = null,
    /** "" for the monster's own. */
    val color: String? = null,
    val kids: Boolean? = null,
    val kidsRating: String? = null,
    /** Four numbers, or "" to remove it. */
    val pin: String? = null,
)

@Serializable
data class OpenedProfile(val token: String, val profile: Profile)

/** A page about profiles, over the whole app. */
sealed interface ProfilePage {
    data object Who : ProfilePage
    data object Setup : ProfilePage
    data object Manage : ProfilePage
    data object Add : ProfilePage
    data object News : ProfilePage
    data class Edit(val id: String) : ProfilePage
    /** Asks for this one's PIN. */
    data class Open(val id: String) : ProfilePage
}

/** The account's profiles, and the page about them that's open. */
class ProfileStore {
    var list by mutableStateOf<List<Profile>>(emptyList())
        internal set
    var canManage by mutableStateOf(false)
        internal set
    var page by mutableStateOf<ProfilePage?>(null)
    /** Said above Who's watching, when something changed. */
    var note by mutableStateOf<String?>(null)
    /** Just opened: greeted while their pages load. */
    var greeting by mutableStateOf<Profile?>(null)
        internal set
    /** Signed in, but nobody has said who's watching yet. */
    var waiting by mutableStateOf<WrenTVApi?>(null)
        internal set
    /** Where the open profile's token is kept. */
    internal var key = ""

    val main: Profile? get() = list.firstOrNull { it.main }

    internal fun take(l: ProfileList) {
        list = l.profiles
        canManage = l.canManage
    }

    fun clear() {
        list = emptyList()
        canManage = false
        page = null
        note = null
        greeting = null
        waiting = null
    }
}

/** Who's watching. Null on a server from before profiles. */
val AppState.profile: Profile? get() = profiles.list.firstOrNull { it.id == user?.id }
val AppState.viewerName: String get() = profile?.name ?: user?.displayName?.ifEmpty { user?.username } ?: ""
val AppState.isKids: Boolean get() = profile?.kids == true

/**
 * Ask who's watching each time the app opens, rather than going to the last
 * one. A TV always asks; a phone is usually one person's, so there it's a
 * setting, kept on this device.
 */
var AppState.askWhosWatching: Boolean
    get() = Client.isTv || store.bool("askWhosWatching", false)
    set(v) = store.setBool("askWhosWatching", v)

// Coming in

/**
 * Signed in: goes to the profile the token names, or asks who's watching.
 * [fresh] when the token came from signing in just now, so it's the main
 * profile's whoever is holding the device.
 */
internal suspend fun AppState.arrive(api: WrenTVApi, me: MeResponse, key: String, fresh: Boolean) {
    profiles.key = key
    if (server?.profiles == true) {
        try {
            val l = api.profiles()
            profiles.take(l)
            if (l.canManage && l.setup) return wait(api, ProfilePage.Setup)
            if (l.isChoice && (fresh || askWhosWatching)) return wait(api, ProfilePage.Who)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if ((e as? WrenTVException)?.profileGone == true) throw e
            // Never past a PIN just because the list didn't load.
            if (fresh || askWhosWatching) {
                accessIssue = e.message ?: "Couldn't load the profiles"
                return
            }
            me.profile?.let { profiles.take(ProfileList(listOf(it))) }
        }
    } else {
        profiles.clear()
    }
    admit(api, me)
}

private val ProfileList.isChoice: Boolean get() = profiles.size > 1 || profiles.any { it.hasPin }

private fun AppState.wait(api: WrenTVApi, page: ProfilePage) {
    profiles.waiting = api
    profiles.page = page
}

private suspend fun AppState.admit(api: WrenTVApi, me: MeResponse) {
    val token = api.auth?.token()
    if (token != null && store.token(profiles.key) != token) store.setToken(profiles.key, token)
    profiles.waiting = null
    profiles.page = null
    profiles.note = null
    limits = me.limits
    downloads.showFor(me.user.id, profiles.main?.id ?: me.user.id, profiles.list.map { it.id })
    signedIn(api, me.user)
    // Told once that others can have their own.
    val told = "profilesNews:" + me.user.id
    if (profiles.canManage && profiles.list.size == 1 && !store.bool(told, false)) {
        store.setBool(told, true)
        profiles.page = ProfilePage.News
    }
}

/** Goes in as the profile that's open but waiting, once it's set up. */
suspend fun AppState.enterWaitingProfile() {
    val api = profiles.waiting ?: run { profiles.page = null; return }
    val me = api.me()
    store.setBool("profilesNews:" + me.user.id, true)
    admit(api, me)
}

/** Someone may have walked off with the app open: whoever is back says who they are. */
fun AppState.askAgain() {
    val api = api ?: return
    if (user == null || !ProfileList(profiles.list).isChoice) return
    wait(api, ProfilePage.Who)
    leaveProfile()
    // Their PINs and names may have changed.
    scope.launch { refreshProfiles() }
}

private fun AppState.leaveProfile() {
    forgetViewer()
    user = null
    api = null
    limits = null
    downloads.disconnect()
}

// Switching

/** The client for changing profiles: the open one's, or the waiting one's. */
private val AppState.profileApi: WrenTVApi? get() = profiles.waiting ?: api

suspend fun AppState.openProfile(p: Profile, pin: String? = null) {
    val old = profileApi ?: return
    become(old.openProfile(p.id, pin), old)
}

/** Opens the main profile to add or change the others, while the app is still asking who's watching. */
suspend fun AppState.unlockMainProfile(pin: String?) {
    val old = profiles.waiting ?: return
    val main = profiles.main ?: return
    val next = old.opening(old.openProfile(main.id, pin).token)
    profiles.waiting = next
    profiles.take(next.profiles())
}

private suspend fun AppState.become(r: OpenedProfile, old: WrenTVApi) {
    val next = old.opening(r.token)
    val me = next.me()
    val list = next.profiles()
    forgetViewer()
    profiles.take(list)
    profiles.greeting = r.profile
    admit(next, me)
    scope.launch {
        delay(1_100)
        if (profiles.greeting?.id == r.profile.id) profiles.greeting = null
    }
}

/** Removes the main profile's forgotten PIN and opens it, for whoever knows the account's password. */
suspend fun AppState.resetMainPin(password: String) {
    val old = profileApi ?: return
    val session = old.auth?.accountSession ?: return become(old.resetMainPin("password", password), old)
    val fresh = try {
        accounts.signIn(session.email, password)
    } catch (e: WrenTVException) {
        throw if (e.status == 400) WrenTVException("That password isn’t right.", 400) else e
    }
    become(old.resetMainPin("ticket", accounts.serverTicket(server?.serverId.orEmpty(), fresh.accessToken)), old)
}

/** The open profile was deleted, here or on another device. */
internal suspend fun AppState.profileWasDeleted(api: WrenTVApi) {
    profiles.greeting = null
    // Every page open at the time hears of it.
    val l = try { api.profiles() } catch (e: CancellationException) { throw e } catch (_: Exception) { return }
    if (profiles.waiting != null) return
    profiles.take(l)
    profiles.note = "That profile was deleted on another device."
    wait(api, ProfilePage.Who)
    leaveProfile()
}

// Changing them

suspend fun AppState.refreshProfiles() {
    if (server?.profiles != true) return
    val api = profileApi ?: return
    val l = try { api.profiles() } catch (e: CancellationException) { throw e } catch (_: Exception) { return }
    // Someone else may have come in meanwhile.
    if (api !== profileApi) return
    profiles.take(l)
    val me = profile
    if (me != null && profiles.waiting == null) downloads.showFor(me.id, profiles.main?.id ?: me.id, l.profiles.map { it.id })
}

/** Adds a profile, or changes the one with this id. */
suspend fun AppState.saveProfile(id: String?, change: ProfileChange) {
    val api = profileApi ?: return
    if (id != null) api.changeProfile(id, change) else api.createProfile(change)
    refreshProfiles()
}

suspend fun AppState.deleteProfile(id: String) {
    val api = profileApi ?: return
    api.deleteProfile(id)
    refreshProfiles()
}

/** Goes to someone else's profile, asking for their PIN if they have one. */
fun AppState.switchTo(p: Profile, problem: (String) -> Unit) {
    if (p.id == profile?.id) return
    if (p.hasPin) { profiles.page = ProfilePage.Open(p.id); return }
    scope.launch {
        try {
            openProfile(p)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if ((e as? WrenTVException)?.pinRequired == true) {
                // It got one since the list was loaded.
                refreshProfiles()
                profiles.page = ProfilePage.Open(p.id)
            } else problem(e.message ?: "Couldn't switch profiles")
        }
    }
}

/** A line about it for settings. */
fun Profile.about(now: Boolean): String = listOfNotNull(
    if (main) "Main profile" else null,
    if (kids) "Kids" + (kidsRating?.let { r -> ", up to ${KidsRatings.firstOrNull { it.first == r }?.second ?: r}" } ?: "") else null,
    if (hasPin) "PIN" else null,
    if (now) "Watching now" else null,
).joinToString(" · ").ifEmpty { "No PIN" }

/** The server goes by age, so films and shows share each of these. */
val KidsRatings = listOf("TV-G" to "G and TV-G", "TV-Y7" to "TV-Y7", "TV-PG" to "PG and TV-PG", "PG-13" to "PG-13", "TV-14" to "TV-14")
