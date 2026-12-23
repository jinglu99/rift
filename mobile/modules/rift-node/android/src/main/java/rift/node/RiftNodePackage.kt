package rift.node

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.os.Bundle
import expo.modules.core.interfaces.Package
import expo.modules.core.interfaces.ReactActivityLifecycleListener
import java.lang.ref.WeakReference

class RiftNodePackage : Package {
  override fun createReactActivityLifecycleListeners(ctx: Context?): List<ReactActivityLifecycleListener> =
    listOf(LatestLink())
}

// LatestLink lets a link reach screens that are still being built. Android builds them again with the link they were first
// opened with, and hands over the new one, of a notification say, before there is anybody to take it.
private class LatestLink : ReactActivityLifecycleListener {
  private var activity = WeakReference<Activity>(null)

  override fun onCreate(a: Activity?, state: Bundle?) {
    activity = WeakReference(a)
  }

  override fun onNewIntent(intent: Intent?): Boolean {
    if (intent != null) activity.get()?.intent = intent
    return false
  }
}
