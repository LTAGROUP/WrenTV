@file:OptIn(UnstableApi::class)

package com.wrentv.tv.player

import android.content.Context
import android.net.Uri
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DataSource
import androidx.media3.datasource.DataSpec
import androidx.media3.datasource.DefaultDataSource
import androidx.media3.datasource.TransferListener

/**
 * How fast the video really comes in, for the stats. ExoPlayer's own estimate
 * waits for a request to end, and a file played as it is comes in one that
 * lasts the whole film. So this times the reads themselves. Once the buffer is
 * full the player only reads as fast as the film plays, which says nothing
 * about the connection: the last speed seen while it was filling stays.
 */
class ConnectionMeter(context: Context) : DataSource.Factory {
    private val usual = DefaultDataSource.Factory(context)
    private var bytes = 0L
    private var nanos = 0L
    private var settled = false

    /** Bits a second; 0 until enough has come in to tell. */
    @Volatile var speed = 0.0
        private set

    override fun createDataSource(): DataSource = Timed(usual.createDataSource())

    @Synchronized
    private fun count(n: Int, took: Long) {
        bytes += n
        nanos += took
        if (bytes < ENOUGH || nanos <= 0) return
        val whole = nanos >= WINDOW
        // The first figure is shown as it settles; after that, only whole ones.
        if (whole || !settled) speed = bytes * 8e9 / nanos
        if (whole) { settled = true; bytes = 0; nanos = 0 }
    }

    private inner class Timed(private val of: DataSource) : DataSource {
        private var last = 0L
        /** Still to come of what piled up while the player wasn't reading. */
        private var piled = 0L

        override fun addTransferListener(l: TransferListener) = of.addTransferListener(l)
        override fun open(s: DataSpec): Long = of.open(s).also { last = System.nanoTime(); piled = 0 }
        override fun getUri(): Uri? = of.uri
        override fun getResponseHeaders(): Map<String, List<String>> = of.responseHeaders
        override fun close() = of.close()

        override fun read(into: ByteArray, offset: Int, length: Int): Int {
            val from = System.nanoTime()
            if (from - last > PAUSE) piled = PILE
            val n = of.read(into, offset, length)
            last = System.nanoTime()
            if (n > 0) { if (piled > 0) piled -= n else count(n, last - from) }
            return n
        }
    }

    private companion object {
        const val PAUSE = 50_000_000L
        const val WINDOW = 1_000_000_000L
        const val ENOUGH = 1_000_000L
        const val PILE = 4_000_000L
    }
}
