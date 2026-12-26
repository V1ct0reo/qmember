package io.github.v1ct0reo.qmember.upload

import android.app.Activity
import android.app.Application
import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.core.util.Consumer
import expo.modules.core.interfaces.ReactActivityLifecycleListener

/**
 * The share that waits for the share screen. It is caught by the activity itself and not by the
 * module: when Android has ended the process but kept the task, a new share arrives before React
 * Native runs, and React Native drops it. The activity then also gets the intent it was first
 * started with once more, and that may be a share from last week.
 */
object SharedIntents : Application.ActivityLifecycleCallbacks, ReactActivityLifecycleListener {
  private var intent: Intent? = null
  private var number = 0

  /** Told when one arrives. */
  @Volatile var onShared: (() -> Unit)? = null

  private fun offer(new: Intent?) {
    synchronized(this) {
      if (!SharedIn.isShare(new) || new === intent) return
      intent = new
      number += 1
    }
    onShared?.invoke()
  }

  /** The number of the share that waits, or null. Each share has its own. */
  @Synchronized fun waiting(): Int? = if (intent == null) null else number

  @Synchronized fun take(): Intent? = intent.also { intent = null }

  // MainActivity doesn't pass its saved state on, so only here one sees that it was there before.
  override fun onActivityPreCreated(activity: Activity, savedInstanceState: Bundle?) {
    if (savedInstanceState == null) offer(activity.intent)
    (activity as? ComponentActivity)?.addOnNewIntentListener(Consumer { offer(it) })
  }

  // React's activity keeps the intent from the listener above once Expo has loaded the app, and
  // tells only this one.
  override fun onNewIntent(intent: Intent?): Boolean {
    offer(intent)
    return false
  }

  override fun onActivityCreated(activity: Activity, savedInstanceState: Bundle?) {}
  override fun onActivityStarted(activity: Activity) {}
  override fun onActivityResumed(activity: Activity) {}
  override fun onActivityPaused(activity: Activity) {}
  override fun onActivityStopped(activity: Activity) {}
  override fun onActivitySaveInstanceState(activity: Activity, outState: Bundle) {}
  override fun onActivityDestroyed(activity: Activity) {}
}
