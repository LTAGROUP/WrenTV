package com.wrentv.tv.data

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CompletableDeferred
import okhttp3.HttpUrl

private val HOME_NAMES = listOf(".local", ".localhost", ".lan", ".home", ".internal", ".home.arpa", ".ts.net")

/** Whether anything sent to this address could be read on the way: it's http://, and not on a home or Tailscale network. */
val HttpUrl.isExposed: Boolean
    get() {
        if (isHttps) return false
        val h = host.trimEnd('.')
        // IPv6: this device, private (fc00::/7) and link-local (fe80::/10).
        if (':' in h) return h != "::1" && !Regex("^(f[cd]|fe[89ab])").containsMatchIn(h)
        val n = h.split('.').map { it.toIntOrNull() }
        if (n.size == 4 && n.all { it != null && it in 0..255 }) {
            val a = n[0]!!
            val b = n[1]!!
            return !(a == 10 || a == 127 || a == 192 && b == 168 || a == 169 && b == 254 || a == 172 && b in 16..31 || a == 100 && b in 64..127)
        }
        // Names only a home network or Tailscale answers for.
        return '.' in h && HOME_NAMES.none { h.endsWith(it) }
    }

/**
 * Asks before a sign-in goes to an exposed address. A yes is remembered for
 * that address; a no lasts until the app is opened again or someone tries
 * again. Main thread only.
 */
class PlainHttp(private val store: Store) {
    class Question(val host: String, internal val key: String) {
        internal val answer = CompletableDeferred<Boolean>()
        val message get() = "$host doesn’t use HTTPS. Your sign-in and what you watch could be read by others on the way."
    }

    var question by mutableStateOf<Question?>(null)
        private set
    private val declined = HashSet<String>()

    /** True when a sign-in may be sent to this address. [again] asks even after a no: for something the person just did. */
    suspend fun allows(url: HttpUrl, again: Boolean): Boolean {
        if (!url.isExposed) return true
        val key = "${url.host}:${url.port}"
        if (store.bool("plainHttp:$key", false)) return true
        if (!again && key in declined) return false
        if (question?.key != key) answer(false) // about somewhere else
        val q = question ?: Question(url.host, key).also { question = it }
        return q.answer.await()
    }

    fun answer(yes: Boolean) {
        val q = question ?: return
        question = null
        if (yes) {
            declined.remove(q.key)
            store.setBool("plainHttp:${q.key}", true)
        } else {
            declined.add(q.key)
        }
        q.answer.complete(yes)
    }

    companion object {
        const val TITLE = "This connection isn’t encrypted"
        const val REFUSED = "This server's address isn't encrypted, so you weren't signed in. Ask its owner for an https:// address, or try again to connect anyway."
    }
}
