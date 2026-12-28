package com.wrentv.tv.data

import kotlinx.serialization.Serializable

// What the server's dashboard shows: plays, the people behind them, and what each may do.

@Serializable
data class HistoryPage(val total: Int = 0, val rows: List<HistoryRow> = emptyList())

/** One press of play and how it went. */
@Serializable
data class PlayAttempt(
    val id: String,
    val userId: String? = null,
    val userName: String = "",
    val title: String = "",
    val client: String = "",
    val startedAt: Long = 0,
    val outcome: String = "",
    val error: String? = null,
)

@Serializable
data class AttemptPage(val total: Int = 0, val rows: List<PlayAttempt> = emptyList())

@Serializable
data class Viewer(
    val userId: String,
    val name: String = "",
    val admin: Boolean = false,
    val plays: Int = 0,
    val hours: Double = 0.0,
    val lastSeen: Long? = null,
    val lastPlayed: String? = null,
)

@Serializable
data class ViewerDetail(
    val userId: String,
    val name: String = "",
    val admin: Boolean = false,
    val joined: Long = 0,
    val plays: Int = 0,
    val hours: Double = 0.0,
    val lastSeen: Long? = null,
    val totals: List<Totals> = emptyList(),
    val topTitles: List<TopTitle> = emptyList(),
    val recent: List<HistoryRow> = emptyList(),
    val players: List<UsedFrom> = emptyList(),
    val addresses: List<UsedFrom> = emptyList(),
    val methods: MethodSplit = MethodSplit(),
) {
    @Serializable
    data class Totals(val label: String = "", val plays: Int = 0, val hours: Double = 0.0)

    /** A player or an address they have watched from. */
    @Serializable
    data class UsedFrom(val name: String = "", val plays: Int = 0, val hours: Double = 0.0, val lastSeen: Long = 0, val detail: String? = null)
}

/** A device someone has signed in with. */
@Serializable
data class ViewerDevice(val id: String, val name: String = "", val client: String = "", val version: String? = null, val lastSeen: Long = 0)

/**
 * What an owner limits one viewer to. Every field is kept, so saving one from
 * a phone doesn't lose what only the server console can edit.
 */
@Serializable
data class ViewerRules(
    val maxRating: String? = null,
    /** "allow" or "block" (the default), for titles without a rating. */
    val unrated: String? = null,
    val allowedHours: Map<String, List<Hours>>? = null,
    val timezone: String? = null,
    val maxHeight: Int? = null,
    /** Away from home. */
    val maxKbps: Int? = null,
    val allowTranscode: Boolean? = null,
    val localOnly: Boolean? = null,
) {
    @Serializable
    data class Hours(val from: String, val to: String)
}

/** [exempt]: owners and admins, whom rules don't apply to. */
@Serializable
data class ViewerRulesResponse(val rules: ViewerRules = ViewerRules(), val exempt: Boolean = false)

/** Someone the server is shared with. No library list means all of them. */
@Serializable
data class ServerShare(val user_id: String, val library_ids: List<String>? = null)

/** An invite its recipient hasn't answered yet. */
@Serializable
data class SentInvite(val id: String, val email: String, val library_ids: List<String>? = null)

@Serializable
data class AccountProfile(val id: String, val display_name: String? = null, val email: String? = null)

data class ServerSharing(
    val shares: List<ServerShare> = emptyList(),
    val invites: List<SentInvite> = emptyList(),
    val profiles: List<AccountProfile> = emptyList(),
)

/** Someone with a way in: an account this server knows, a share that hasn't been used yet, or both. */
data class ServerPerson(
    val id: String,
    val name: String,
    val email: String,
    val user: ServerUser? = null,
    val share: ServerShare? = null,
    val stats: Viewer? = null,
)

/** Everything the People page shows, and the changes an owner can make. */
class PeopleAdmin(private val state: AppState) {
    data class Everyone(
        val people: List<ServerPerson>,
        val invites: List<SentInvite>,
        val libraries: List<Library>,
        val defaults: UserDefaultsSettings,
        /** Shares could be read, so somebody without one has no access. */
        val sharingKnown: Boolean,
        val sharingError: String?,
    )

    private val api get() = state.api ?: throw WrenTVException("Not connected to a server")
    private val client get() = AccountClient(state.server?.supabase ?: WrenAccounts)
    private val serverId get() = state.server?.serverId ?: throw WrenTVException("Sign in with your Wren TV account to change this.")
    private suspend fun token(): String = api.auth?.accountToken() ?: throw WrenTVException("Sign in with your Wren TV account to change this.")

    /** Shares and invites belong to the server owner's Wren TV account. */
    val isOwner: Boolean get() = state.user?.role == "owner" && state.server?.serverId != null && state.server?.usesAccounts == true

    suspend fun load(): Everyone {
        val users = api.users()
        val viewers = api.viewers().associateBy { it.userId }
        val libraries = api.libraries().filter { !it.isStream }
        val defaults = runCatching { api.settings().userDefaults }.getOrDefault(UserDefaultsSettings())
        var sharing = ServerSharing()
        var error: String? = null
        if (state.server?.usesAccounts == true && state.server?.serverId != null && api.auth?.accountSession != null) try {
            sharing = client.sharing(serverId, token())
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (e: Exception) {
            error = "Couldn't load invites and shared libraries. ${e.message ?: ""}"
        }
        val shares = sharing.shares.associateBy { it.user_id }
        val known = users.mapNotNull { it.externalId }.toSet()
        val people = users.map { u -> ServerPerson(u.id, u.displayName.ifEmpty { u.username }, u.email ?: "", u, u.externalId?.let { shares[it] }, viewers[u.id]) } +
            sharing.shares.filter { it.user_id !in known }.map { s ->
                val p = sharing.profiles.firstOrNull { it.id == s.user_id }
                ServerPerson(s.user_id, listOf(p?.display_name, p?.email).firstOrNull { !it.isNullOrEmpty() } ?: "Invited person", p?.email ?: "", share = s)
            }
        // Someone the server is shared with can read only their own share.
        return Everyone(people, sharing.invites, libraries, defaults, isOwner && error == null, error)
    }

    /** Returns what went wrong with the email, if anything: the invite is saved either way. */
    suspend fun invite(email: String, libraries: List<String>?): String? {
        val made = client.invite(email, serverId, libraries, token())
        return try {
            client.emailInvite(made.id, token())
            null
        } catch (e: WrenTVException) {
            "The invite is saved, but it wasn't emailed. ${e.message} They can still accept it by signing in with that email."
        } catch (e: java.io.IOException) {
            "The invite is saved, but it wasn't emailed. They can still accept it by signing in with that email."
        }
    }

    suspend fun resend(i: SentInvite) = client.emailInvite(i.id, token())
    suspend fun cancel(i: SentInvite) = client.cancelInvite(i.id, token())

    suspend fun setLibraries(p: ServerPerson, ids: List<String>?) {
        val share = p.share
        if (share != null) client.setShare(serverId, share.user_id, ids, token())
        else if (p.user != null) api.setLibraries(p.user.id, ids ?: emptyList())
    }

    /**
     * Ends someone's access. The share goes first, so that a device signed out
     * a moment later can't sign straight back in.
     */
    suspend fun remove(p: ServerPerson) {
        val share = p.share
        if (share != null) {
            client.removeShare(serverId, share.user_id, token())
            val u = p.user ?: return
            try {
                api.signOutUser(u.id)
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (e: Exception) {
                throw WrenTVException("They can't sign in again, but their devices weren't signed out. Try Sign out everywhere. ${e.message ?: ""}")
            }
        } else if (p.user != null && p.user.externalId == null) api.deleteUser(p.user.id)
    }
}
