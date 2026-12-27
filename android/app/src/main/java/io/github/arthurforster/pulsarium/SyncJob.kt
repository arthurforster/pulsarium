package io.github.arthurforster.pulsarium

import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.content.Context
import android.os.RemoteException
import android.util.Log
import androidx.health.connect.client.HealthConnectClient
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelChildren
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.io.IOException
import java.time.Clock
import java.util.concurrent.TimeUnit

/** Sends new values every hour. Android chooses the moment and wakes nothing for it. */
class SyncJob : JobService() {
    private var running: Job? = null

    override fun onStartJob(params: JobParameters): Boolean {
        running = scope.launch {
            try {
                sync(applicationContext)
            } finally {
                jobFinished(params, false)
            }
        }
        return true
    }

    /** What is missing follows with the next sync. */
    override fun onStopJob(params: JobParameters): Boolean {
        running?.cancel()
        return false
    }

    companion object {
        private const val ID = 1
        private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        private val mutex = Mutex()

        fun schedule(context: Context, wanted: Boolean) {
            val jobs = context.getSystemService(JobScheduler::class.java)
            if (!wanted) {
                jobs.cancel(ID)
            } else if (jobs.getPendingJob(ID) == null) { // Scheduling again would start the hour anew.
                jobs.schedule(
                    JobInfo.Builder(ID, ComponentName(context, SyncJob::class.java))
                        .setPeriodic(TimeUnit.HOURS.toMillis(1))
                        .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY)
                        .setPersisted(true)
                        .build(),
                )
            }
        }

        /** Runs a sync that goes on if the screen closes. */
        suspend fun syncNow(context: Context) = scope.async { sync(context) }.await()

        /** Changes where the data goes. A running sync must not write its position after that. */
        suspend fun connect(context: Context, server: Server?) {
            scope.coroutineContext.cancelChildren()
            mutex.withLock { Settings(context).server = server }
        }

        /** Never runs twice at the same time. */
        private suspend fun sync(context: Context) = mutex.withLock {
            val settings = Settings(context)
            val server = settings.server ?: return@withLock
            settings.problem = attempt {
                Sync(HealthConnectClient.getOrCreate(context), settings, Clock.systemDefaultZone(), Upload(server)::send).run()
                settings.lastSync = System.currentTimeMillis()
            }
        }
    }
}

/** Returns why the action failed, or null. */
suspend fun attempt(action: suspend () -> Unit): Problem? {
    val error = try {
        action()
        return null
    } catch (e: CancellationException) { // This is an IllegalStateException too, but no problem.
        throw e
    } catch (e: UploadException) {
        return e.problem
    } catch (e: IOException) {
        e
    } catch (e: RemoteException) {
        e
    } catch (e: SecurityException) { // The user has just withdrawn the access.
        e
    } catch (e: IllegalStateException) { // Health Connect is being updated.
        e
    }
    Log.w("SyncJob", "Health Connect: ${error.javaClass.simpleName}")
    return Problem.HEALTH_CONNECT
}
