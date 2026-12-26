package io.github.v1ct0reo.qmember.upload

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.content.Context
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.os.Build
import android.util.Log
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.ForegroundInfo
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.util.concurrent.atomic.AtomicBoolean

private const val TAG = "QmemberUpload"

/**
 * Runs the queue in this process, at most once at a time. A request that arrives during a run
 * (a new item, a metered override) is picked up by that run before it ends, so the running
 * transfer is never interrupted by rescheduling it.
 */
object UploadRunner {
  private val lock = Any()
  private var running = false
  private var again = false

  fun engine(context: Context): UploadEngine {
    val app = context.applicationContext
    val cm = app.getSystemService(ConnectivityManager::class.java)
    return UploadEngine(UploadDatabase.get(app), ContentFileSource(app), { cm.isActiveNetworkMetered })
  }

  /** True if a run is in progress; otherwise marks one as started and returns false. */
  private fun begin(): Boolean = synchronized(lock) {
    if (running) {
      again = true
      true
    } else {
      running = true
      again = false
      false
    }
  }

  /** Runs until nothing new arrived during the last pass. Null if another run is active. */
  fun runAll(context: Context, stopped: () -> Boolean): UploadEngine.Result? {
    if (begin()) return null
    try {
      val notifier = Notifier(context)
      while (true) {
        val result = engine(context).run(ConfigStore(context).load(), stopped) {
          if (it.state == UploadItem.UPLOADED) SharedIn.release(context, it.fileUri)
          notifier.progress()
        }
        synchronized(lock) {
          if (!again || result == UploadEngine.Result.STOPPED || result == UploadEngine.Result.UNAUTHORIZED) {
            running = false
            return result
          }
          again = false
        }
      }
    } catch (e: Exception) {
      // Never the message: it could hold a URL. The class name is enough to debug.
      Log.w(TAG, "upload run failed: ${e.javaClass.simpleName}")
      synchronized(lock) { running = false }
      return UploadEngine.Result.RETRY
    }
  }

  /** Asks for a run soon: wakes the active run, or schedules one with the right network. */
  fun kick(context: Context) {
    synchronized(lock) {
      if (running) {
        again = true
        return
      }
    }
    val pending = engine(context).pending()
    if (pending.isEmpty()) return
    val anyNetwork = pending.any { it.allowMetered }
    val bytes = pending.sumOf { (it.bytesTotal - it.bytesSent).coerceAtLeast(0) }
    UploadScheduler.schedule(context, anyNetwork, bytes)
  }
}

object UploadScheduler {
  private const val JOB_ID = 0x51_4d_55 // "QMU"
  private const val WORK_NAME = "qmember-upload"

  fun schedule(context: Context, anyNetwork: Boolean, estimatedBytes: Long) {
    val app = context.applicationContext
    if (Build.VERSION.SDK_INT >= 34) {
      // A user-initiated data transfer job (ADR 0021): exempt from the normal job quotas and
      // from the 6 h dataSync cap. It can only be scheduled while the app is visible; from the
      // background a regular job takes over until the app is opened again.
      val js = app.getSystemService(JobScheduler::class.java)
      fun info(userInitiated: Boolean): JobInfo {
        val builder = JobInfo.Builder(JOB_ID, ComponentName(app, UploadJobService::class.java))
          .setRequiredNetworkType(if (anyNetwork) JobInfo.NETWORK_TYPE_ANY else JobInfo.NETWORK_TYPE_UNMETERED)
          .setPersisted(true)
          .setBackoffCriteria(30_000, JobInfo.BACKOFF_POLICY_EXPONENTIAL)
        if (estimatedBytes > 0) builder.setEstimatedNetworkBytes(0, estimatedBytes)
        if (userInitiated) builder.setUserInitiated(true)
        return builder.build()
      }
      try {
        js.schedule(info(userInitiated = true))
      } catch (e: Exception) {
        js.schedule(info(userInitiated = false))
      }
    } else {
      // Android 10 to 13: WorkManager, promoted to a dataSync foreground service by the worker.
      val request = OneTimeWorkRequestBuilder<UploadWorker>()
        .setConstraints(
          Constraints.Builder()
            .setRequiredNetworkType(if (anyNetwork) NetworkType.CONNECTED else NetworkType.UNMETERED)
            .build(),
        )
        .setBackoffCriteria(androidx.work.BackoffPolicy.EXPONENTIAL, 30, java.util.concurrent.TimeUnit.SECONDS)
        .build()
      WorkManager.getInstance(app).enqueueUniqueWork(WORK_NAME, ExistingWorkPolicy.REPLACE, request)
    }
  }
}

/** Android 14+: the job that runs the queue. */
class UploadJobService : JobService() {
  /** One stop flag per run: a stopped run's thread may still be finishing when the next starts. */
  private val runs = java.util.concurrent.ConcurrentHashMap<Int, AtomicBoolean>()

  override fun onStartJob(params: JobParameters): Boolean {
    val stopped = AtomicBoolean(false)
    runs[params.jobId] = stopped
    if (Build.VERSION.SDK_INT >= 34 && params.isUserInitiatedJob) {
      setNotification(params, Notifier.ID, Notifier(this).build(), JOB_END_NOTIFICATION_POLICY_REMOVE)
    }
    Thread {
      val result = UploadRunner.runAll(this) { stopped.get() }
      runs.remove(params.jobId, stopped)
      if (stopped.get()) return@Thread // onStopJob already asked for a reschedule.
      when (result) {
        UploadEngine.Result.IDLE, UploadEngine.Result.UNAUTHORIZED -> jobFinished(params, false)
        // null: an earlier run is still winding down; try again shortly instead of dropping it.
        null, UploadEngine.Result.RETRY, UploadEngine.Result.STOPPED -> jobFinished(params, true)
        UploadEngine.Result.WAIT_UNMETERED -> {
          jobFinished(params, false)
          UploadRunner.kick(this) // schedules again, waiting for an unmetered network
        }
      }
      Notifier(this).finished()
    }.start()
    return true
  }

  override fun onStopJob(params: JobParameters): Boolean {
    runs[params.jobId]?.set(true)
    return true
  }
}

/** Android 10 to 13: the WorkManager worker, in a dataSync foreground service. */
class UploadWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
  override suspend fun getForegroundInfo(): ForegroundInfo =
    ForegroundInfo(Notifier.ID, Notifier(applicationContext).build(), ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)

  override suspend fun doWork(): Result {
    try {
      setForeground(getForegroundInfo())
    } catch (e: Exception) {
      // Started from the background on Android 12+: run without the service; the system may
      // stop it, and it is retried.
      Log.w(TAG, "no foreground service: ${e.javaClass.simpleName}")
    }
    val result = withContext(Dispatchers.IO) { UploadRunner.runAll(applicationContext) { isStopped } }
    Notifier(applicationContext).finished()
    return when (result) {
      UploadEngine.Result.IDLE, UploadEngine.Result.UNAUTHORIZED -> Result.success()
      null, UploadEngine.Result.RETRY, UploadEngine.Result.STOPPED -> Result.retry()
      UploadEngine.Result.WAIT_UNMETERED -> {
        UploadRunner.kick(applicationContext)
        Result.success()
      }
    }
  }
}

/** The one upload notification: what is happening, never a file name, host or title. */
class Notifier(context: Context) {
  private val app = context.applicationContext
  private val nm = app.getSystemService(NotificationManager::class.java)
  private var lastPost = 0L

  init {
    nm.createNotificationChannel(
      NotificationChannel(CHANNEL, "Uploads", NotificationManager.IMPORTANCE_LOW).apply {
        description = "Progress of memories being uploaded to your Qmember server"
      },
    )
  }

  fun build(): Notification {
    val items = UploadDatabase.get(app).all().filter { !it.isTerminal }
    val total = items.sumOf { it.bytesTotal }
    val sent = items.sumOf { it.bytesSent }
    val active = items.firstOrNull { it.state == UploadItem.UPLOADING || it.state == UploadItem.FINALISING || it.state == UploadItem.HASHING }
    val text = when {
      items.isEmpty() -> "Uploads finished"
      active?.state == UploadItem.HASHING -> "Preparing ${items.size} upload(s)"
      active?.state == UploadItem.FINALISING -> "Saving on the server"
      active != null -> "Uploading ${items.size} memory(ies)"
      else -> "Waiting to upload ${items.size} memory(ies)"
    }
    val launch = app.packageManager.getLaunchIntentForPackage(app.packageName)?.let {
      PendingIntent.getActivity(app, 0, it, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }
    val builder = Notification.Builder(app, CHANNEL)
      .setSmallIcon(R.drawable.qmember_notification)
      .setContentTitle("Qmember")
      .setContentText(text)
      .setOngoing(items.isNotEmpty())
      .setOnlyAlertOnce(true)
      .setContentIntent(launch)
    if (total > 0 && active?.state == UploadItem.UPLOADING) {
      builder.setProgress(1000, ((sent * 1000) / total).toInt(), false)
    } else if (active != null) {
      builder.setProgress(0, 0, true)
    }
    return builder.build()
  }

  /** Called on every engine change; posts at most twice a second. */
  fun progress() {
    val now = System.currentTimeMillis()
    if (now - lastPost < 500) return
    lastPost = now
    try {
      nm.notify(ID, build())
    } catch (_: SecurityException) {
      // POST_NOTIFICATIONS denied: the job still runs.
    }
  }

  fun finished() {
    nm.cancel(ID)
  }

  companion object {
    const val ID = 0x51_4d
    const val CHANNEL = "qmember-uploads"
  }
}
