package com.wrentv.tv.update

import android.app.PendingIntent
import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.os.Build
import androidx.annotation.RequiresApi
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File

/** Updates the app unasked, some minutes after it was left. Android 12 and later. */
class UpdateJob : JobService() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private var work: Job? = null

    override fun onStartJob(params: JobParameters): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.S || !may()) return false
        work = scope.launch {
            try {
                Updater.check()
                val u = Updater.offer
                if (u != null) {
                    val apk = Updater.fetch(u)
                    // The viewer may have come back meanwhile.
                    if (may()) install(apk)
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // Another go the next time the app is left.
            }
            jobFinished(params, false)
        }
        return true
    }

    private fun may() = Updater.enabled && Updater.automatic && !Updater.open && !Updater.busy() && packageManager.canRequestPackageInstalls()

    @RequiresApi(Build.VERSION_CODES.S)
    private suspend fun install(apk: File) = withContext(Dispatchers.IO) {
        val installer = packageManager.packageInstaller
        val p = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
        p.setAppPackageName(packageName)
        p.setSize(apk.length())
        p.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
        val id = installer.createSession(p)
        try {
            installer.openSession(id).use { s ->
                s.openWrite("wrentv", 0, apk.length()).use { out -> apk.inputStream().use { it.copyTo(out) }; s.fsync(out) }
                val told = PendingIntent.getBroadcast(applicationContext, id, Intent(applicationContext, UpdateResult::class.java), PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_MUTABLE)
                s.commit(told.intentSender)
            }
        } catch (e: Exception) {
            runCatching { installer.abandonSession(id) }
            throw e
        }
    }

    override fun onStopJob(params: JobParameters): Boolean {
        work?.cancel()
        return false
    }

    override fun onDestroy() {
        scope.cancel()
        super.onDestroy()
    }

    companion object {
        private const val ID = 7101
        private const val WAIT = 10 * 60_000L

        fun schedule(context: Context) {
            val job = JobInfo.Builder(ID, ComponentName(context, UpdateJob::class.java))
                .setMinimumLatency(WAIT).setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY).build()
            runCatching { context.getSystemService(JobScheduler::class.java).schedule(job) }
        }

        fun cancel(context: Context) {
            runCatching { context.getSystemService(JobScheduler::class.java).cancel(ID) }
        }
    }
}

/** How an unasked install went. After a good one the app has been replaced, and this mostly isn't heard. */
class UpdateResult : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
        if (status == PackageInstaller.STATUS_SUCCESS) return
        // Android wants a yes after all, or turned it down: ask on Home next time.
        val id = intent.getIntExtra(PackageInstaller.EXTRA_SESSION_ID, -1)
        if (id >= 0) runCatching { context.packageManager.packageInstaller.abandonSession(id) }
        Updater.refuse()
    }
}
