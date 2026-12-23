package com.wrentv.tv.player

/**
 * When a stream that broke is started again by itself: up to 6 times in 10
 * minutes, at least 5 s apart. The server decides what plays next; this only
 * stops a loop.
 */
class RecoveryLimit {
    private val times = ArrayDeque<Long>()

    fun allow(now: Long): Boolean {
        times.removeAll { now - it >= 600_000 }
        if (times.size >= 6) return false
        if (times.isNotEmpty() && now - times.last() < 5_000) return false
        times.addLast(now)
        return true
    }
}

/**
 * How one play went, for the server's owner: the wait for the first picture and
 * the rebuffers after it. Times are elapsed milliseconds.
 */
class PlaybackTiming(private val pressed: Long) {
    var firstFrameMs: Long? = null; private set
    var stalls = 0; private set
    var stallMs = 0L; private set
    private var stalledAt: Long? = null
    private var soughtAt: Long? = null

    fun playing(now: Long) {
        if (firstFrameMs == null) firstFrameMs = now - pressed
        endStall(now)
    }

    /** The picture stopped to buffer. Waiting for the first picture or just after a seek isn't counted. */
    fun waiting(now: Long) {
        if (firstFrameMs == null || stalledAt != null) return
        if (soughtAt?.let { now - it < 5_000 } == true) return
        stalledAt = now
        stalls++
    }

    fun endStall(now: Long) {
        stalledAt?.let { stallMs += now - it }
        stalledAt = null
    }

    fun sought(now: Long) { soughtAt = now }
}
