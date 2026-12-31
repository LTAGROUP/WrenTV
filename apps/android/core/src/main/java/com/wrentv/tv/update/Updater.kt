package com.wrentv.tv.update

import android.content.Context
import android.content.Intent
import android.content.SharedPreferences
import android.content.pm.ApplicationInfo
import android.os.Build
import android.os.SystemClock
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.content.FileProvider
import androidx.core.content.edit
import com.wrentv.tv.data.Client
import com.wrentv.tv.data.Http
import com.wrentv.tv.data.await
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import okhttp3.Request
import java.io.File
import java.io.IOException
import java.security.MessageDigest

/** A newer version of the app, and where its APK is. */
@Serializable
data class Update(val version: String, val url: String, val size: Long = 0, val sha256: String? = null)

/**
 * Keeps the app current from the project's GitHub releases, as there's no store
 * to do it. A new version is offered on Home, and installed by Android's own
 * installer once the viewer says yes. From Android 12, an app allowed to install
 * apps may update itself unasked: then it does so a while after it's left
 * (see [UpdateJob]), and nobody is asked again.
 */
object Updater {
    private const val LATEST = "https://api.github.com/repos/LTAGROUP/WrenTV/releases/latest"
    private const val DOWNLOADS = "https://github.com/LTAGROUP/WrenTV/releases/download/"
    private const val SOON = 5 * 60_000L

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val json = Json { ignoreUnknownKeys = true }
    private val fetching = Mutex()
    private lateinit var app: Context
    private lateinit var store: SharedPreferences
    /** When GitHub last answered, since this process started. */
    private var checkedAt = 0L

    var version = ""
        private set
    /** Off for builds from Android Studio, and where a store does the updating. */
    var enabled = false
        private set
    var offer by mutableStateOf<Update?>(null)
        private set
    var checking by mutableStateOf(false)
        private set
    /** Someone looked, and there was nothing newer. */
    var checked by mutableStateOf(false)
        private set
    /** How much of the update is here, while it's downloading. */
    var progress by mutableStateOf<Float?>(null)
        private set
    var problem by mutableStateOf<String?>(null)
        private set
    private var later by mutableStateOf<String?>(null)
    private var allowed by mutableStateOf(false)
    private var automaticValue by mutableStateOf(true)
    /** The version someone said yes to: offered until it's in, even if Android's installer was backed out of. */
    private var wanted by mutableStateOf<String?>(null)
    /** The version that wouldn't install unasked: it's offered instead. */
    private var refused by mutableStateOf<String?>(null)

    /** The app is on screen: never the moment to replace it. */
    var open = false
        private set
    /** Something is going on that an update would cut short. */
    var busy: () -> Boolean = { false }

    /** Only Android 12 and later let an app update itself unasked. */
    val canBeAutomatic: Boolean get() = Build.VERSION.SDK_INT >= Build.VERSION_CODES.S
    var automatic: Boolean
        get() = automaticValue
        set(v) { automaticValue = v; store.edit { putBoolean("automatic", v) } }
    /** Android will ask the viewer to allow installing before the first update. */
    val needsAllowing: Boolean get() = !allowed

    /** Updates arrive by themselves here. */
    private val quiet: Boolean get() = canBeAutomatic && automatic && allowed && refused != offer?.version
    /** There's a version to ask about, and it hasn't been put off. */
    val asks: Boolean get() = enabled && offer != null && (!quiet || wanted == offer?.version) && later != offer?.version

    /** Called as the process starts, before anything is on screen. */
    fun start(context: Context) {
        app = context.applicationContext
        store = app.getSharedPreferences("updates", Context.MODE_PRIVATE)
        val pm = app.packageManager
        version = runCatching { pm.getPackageInfo(app.packageName, 0).versionName }.getOrNull().orEmpty()
        val debuggable = app.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE != 0
        @Suppress("DEPRECATION")
        val installer = runCatching { pm.getInstallerPackageName(app.packageName) }.getOrNull()
        enabled = !debuggable && installer != "com.android.vending" && version.isNotEmpty()
        later = store.getString("later", null)
        refused = store.getString("refused", null)
        automaticValue = store.getBoolean("automatic", true)
        allowed = pm.canRequestPackageInstalls()
        offer = store.getString("offer", null)?.let { runCatching { json.decodeFromString<Update>(it) }.getOrNull() }?.takeIf { newer(it.version, version) }
        // The one just installed, or an older try.
        if (offer == null) scope.launch(Dispatchers.IO) { folder.deleteRecursively() }
    }

    /** The app came on screen. */
    fun opened() {
        open = true
        allowed = app.packageManager.canRequestPackageInstalls()
        if (!enabled) return
        UpdateJob.cancel(app)
        scope.launch { runCatching { check() } }
    }

    /** It left the screen: a good while later, it may update itself. */
    fun left() {
        open = false
        if (enabled && canBeAutomatic && automatic && allowed) UpdateJob.schedule(app)
    }

    fun putOff() {
        later = offer?.version
        store.edit { putString("later", later) }
        problem = null
    }

    /** Looks for a newer version now, because someone asked. */
    fun checkNow() {
        if (checking) return
        checking = true
        problem = null
        scope.launch {
            try { check(force = true); checked = true } catch (e: CancellationException) { throw e } catch (_: Exception) { problem = "Couldn’t check for updates. Try again later." } finally { checking = false }
        }
    }

    /**
     * Asks GitHub for the latest release: at every start of the app, and when it's
     * back on screen unless that was minutes ago. [force] asks regardless.
     */
    internal suspend fun check(force: Boolean = false) {
        val now = SystemClock.elapsedRealtime()
        if (!force && checkedAt != 0L && now - checkedAt < SOON) return
        val asset = if (Client.isTv) "WrenTV-AndroidTV.apk" else "WrenTV-Android.apk"
        val found = withContext(Dispatchers.IO) {
            val req = Request.Builder().url(LATEST).header("Accept", "application/vnd.github+json").header("User-Agent", "WrenTV-Android/$version").build()
            Http.client.newCall(req).await().use { r ->
                if (!r.isSuccessful) throw IOException("HTTP ${r.code}")
                val rel = json.decodeFromString<Release>(r.body!!.string())
                val apk = rel.assets.firstOrNull { it.name == asset && it.url.startsWith(DOWNLOADS) }
                apk?.let { Update(rel.tag.removePrefix("v"), it.url, it.size, it.digest?.removePrefix("sha256:")) }
            }
        }?.takeIf { newer(it.version, version) }
        offer = found
        checkedAt = now
        store.edit {
            if (found == null) remove("offer") else putString("offer", json.encodeToString(Update.serializer(), found))
        }
    }

    /** Downloads the update and hands it to Android's installer, which asks to go ahead. */
    fun install(done: () -> Unit = {}) {
        val u = offer ?: return
        if (progress != null) return
        wanted = u.version
        progress = 0f
        problem = null
        scope.launch {
            try {
                val apk = fetch(u)
                val uri = FileProvider.getUriForFile(app, app.packageName + ".updates", apk)
                app.startActivity(Intent(Intent.ACTION_VIEW).setDataAndType(uri, "application/vnd.android.package-archive").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK or Intent.FLAG_GRANT_READ_URI_PERMISSION))
                done()
            } catch (e: CancellationException) {
                throw e
            } catch (_: android.content.ActivityNotFoundException) {
                problem = "This device won’t let apps install updates. Get the new version from wrentv.com."
            } catch (_: Exception) {
                problem = "The update didn’t download. Check the connection and try again."
            } finally {
                progress = null
            }
        }
    }

    /** It couldn't go in unasked, so it's offered. */
    internal fun refuse() {
        refused = offer?.version
        store.edit { putString("refused", refused) }
    }

    private val folder get() = File(app.cacheDir, "updates")

    /** The update's APK, from the last try if it's all there. */
    internal suspend fun fetch(u: Update): File = fetching.withLock {
        withContext(Dispatchers.IO) {
            val apk = File(folder, "WrenTV-${u.version}.apk")
            if (apk.exists() && whole(apk, u)) return@withContext apk
            folder.deleteRecursively()
            folder.mkdirs()
            val part = File(folder, "part")
            Http.client.newCall(Request.Builder().url(u.url).build()).await().use { r ->
                if (!r.isSuccessful) throw IOException("HTTP ${r.code}")
                val buf = ByteArray(64 * 1024)
                var got = 0L
                r.body!!.byteStream().use { input ->
                    part.outputStream().use { out ->
                        while (true) {
                            ensureActive()
                            val n = input.read(buf)
                            if (n < 0) break
                            out.write(buf, 0, n)
                            got += n
                            val f = if (u.size > 0) (got.toFloat() / u.size).coerceAtMost(1f) else 0f
                            withContext(Dispatchers.Main) { if (progress != null) progress = f }
                        }
                    }
                }
            }
            if (!whole(part, u)) throw IOException("The download is damaged")
            if (!part.renameTo(apk)) throw IOException("Couldn't save the update")
            apk
        }
    }

    private fun whole(f: File, u: Update): Boolean {
        if (u.size > 0 && f.length() != u.size) return false
        val want = u.sha256 ?: return true
        val sum = MessageDigest.getInstance("SHA-256")
        f.inputStream().use { input ->
            val buf = ByteArray(64 * 1024)
            while (true) { val n = input.read(buf); if (n < 0) break; sum.update(buf, 0, n) }
        }
        return sum.digest().joinToString("") { "%02x".format(it) }.equals(want, ignoreCase = true)
    }

    /** Whether version [a] comes after [b]: 1.10.0 is after 1.9.2. */
    internal fun newer(a: String, b: String): Boolean {
        fun parts(v: String) = v.split('.', '-', '+').map { it.toIntOrNull() ?: 0 }
        val x = parts(a)
        val y = parts(b)
        for (i in 0 until maxOf(x.size, y.size)) {
            val d = x.getOrElse(i) { 0 }.compareTo(y.getOrElse(i) { 0 })
            if (d != 0) return d > 0
        }
        return false
    }
}

@Serializable
private data class Release(@SerialName("tag_name") val tag: String = "", val assets: List<Asset> = emptyList())

@Serializable
private data class Asset(val name: String = "", val size: Long = 0, val digest: String? = null, @SerialName("browser_download_url") val url: String = "")

/** Its own class, so it can't clash with a library's provider in the merged manifest. */
class UpdateFiles : FileProvider()
