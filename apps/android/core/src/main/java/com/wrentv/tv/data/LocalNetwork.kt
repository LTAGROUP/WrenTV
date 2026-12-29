package com.wrentv.tv.data

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.ComponentActivity
import androidx.activity.result.ActivityResultLauncher
import androidx.activity.result.contract.ActivityResultContracts
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.HttpUrl
import java.net.Inet6Address
import java.net.InetAddress

/**
 * Permission to reach the home network. From Android 17 an app can't without
 * asking: connections to a server at home just time out, though the internet
 * (and the same server in a browser) works.
 */
object LocalNetwork {
    /** Shown when a server at home can't be reached because the answer was no. */
    const val DENIED = "Wren TV isn’t allowed to reach devices on your network. Allow “Nearby devices” for Wren TV in your device’s settings, under Apps, then try again."

    private val asker = MutableStateFlow<ActivityResultLauncher<String>?>(null)
    private var answer: CompletableDeferred<Unit>? = null

    /** Lets the app ask while [activity] is open. Call it from onCreate. */
    fun attach(activity: ComponentActivity) {
        if (Build.VERSION.SDK_INT < 37) return
        lateinit var mine: ActivityResultLauncher<String>
        mine = activity.registerForActivityResult(ActivityResultContracts.RequestPermission()) {
            answer?.complete(Unit)
            answer = null
        }
        activity.lifecycle.addObserver(object : androidx.lifecycle.DefaultLifecycleObserver {
            override fun onStart(owner: androidx.lifecycle.LifecycleOwner) { asker.value = mine }
            override fun onDestroy(owner: androidx.lifecycle.LifecycleOwner) { if (asker.value === mine) asker.value = null }
        })
    }

    fun blocked(context: Context): Boolean = Build.VERSION.SDK_INT >= 37 &&
        context.checkSelfPermission(Manifest.permission.ACCESS_LOCAL_NETWORK) != PackageManager.PERMISSION_GRANTED

    /**
     * Asks, and waits for the answer. Android itself stops showing the question
     * after a second no. False when the app isn't on screen, so nobody was
     * asked. Main thread only.
     */
    suspend fun ask(context: Context): Boolean {
        if (!blocked(context)) return true
        val waiting = answer ?: run {
            val launcher = withTimeoutOrNull(3_000) { asker.filterNotNull().first() } ?: return false
            answer ?: CompletableDeferred<Unit>().also {
                answer = it
                launcher.launch(Manifest.permission.ACCESS_LOCAL_NETWORK)
            }
        }
        waiting.await()
        return true
    }

    /** One of these is on the home network, by its number or by what its name leads to. */
    suspend fun anyLocal(urls: List<HttpUrl>): Boolean = withContext(Dispatchers.IO) { urls.any { isLocal(it.host) } }

    private fun isLocal(host: String): Boolean {
        if (host.endsWith(".local") || '.' !in host && ':' !in host) return true
        val found = runCatching { InetAddress.getAllByName(host) }.getOrNull() ?: return false
        return found.any { it.isSiteLocalAddress || it.isLinkLocalAddress || it is Inet6Address && (it.address[0].toInt() and 0xfe) == 0xfc }
    }
}
