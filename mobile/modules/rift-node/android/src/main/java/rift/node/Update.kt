package rift.node

import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.net.ConnectivityManager
import android.os.Build
import android.util.Log
import riftbind.Network
import java.io.File
import java.io.IOException

private const val UPDATED_ID = 3

// Unmetered lets the node download a new version by itself only where that costs the user nothing.
class Unmetered(private val ctx: Context) : Network {
  override fun mayDownload(): Boolean {
    val net = ctx.getSystemService(ConnectivityManager::class.java)
    return net.activeNetwork != null && !net.isActiveNetworkMetered
  }
}

// Update hands a downloaded version to the system, which alone can install it, and ends the app when it has.
object Update {
  private class Waiting(val session: Int, val answer: (Boolean, String?) -> Unit)

  // The install the user is waiting for. One that works has no answer: the app has ended by then.
  @Volatile private var waiting: Waiting? = null

  private fun kept(ctx: Context) = ctx.getSharedPreferences("rift.update", Context.MODE_PRIVATE)

  // Before Android 8 this was one switch for the whole phone, which the system asks about itself.
  fun mayInstall(ctx: Context) = Build.VERSION.SDK_INT < 26 || ctx.packageManager.canRequestPackageInstalls()

  // done gets false when the user said no, or why it did not work.
  fun install(ctx: Context, file: File, done: (Boolean, String?) -> Unit) {
    val installer = ctx.packageManager.packageInstaller
    // Left by an install that was cut off; the system keeps their copies of the app.
    for (s in installer.mySessions) runCatching { installer.abandonSession(s.sessionId) }
    // The system's copy, and what it makes of it.
    if (ctx.filesDir.usableSpace < file.length() * 2) return done(false, FULL)
    var id = -1
    try {
      val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
      params.setAppPackageName(ctx.packageName)
      params.setSize(file.length())
      // The user has just said so in the app; where the system still asks, it sends STATUS_PENDING_USER_ACTION.
      if (Build.VERSION.SDK_INT >= 31) params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
      id = installer.createSession(params)
      installer.openSession(id).use { session ->
        session.openWrite("rift.apk", 0, file.length()).use { out ->
          file.inputStream().use { it.copyTo(out) }
          session.fsync(out)
        }
        waiting = Waiting(id, done)
        // Kept, so that only an update the app asked for is told of afterwards.
        kept(ctx).edit().putBoolean("asked", true).commit()
        // Mutable: the system adds the outcome to it. It names this very receiver, which takes nothing from other apps.
        val flags = PendingIntent.FLAG_UPDATE_CURRENT or (if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0)
        val told = Intent(ctx, InstallReceiver::class.java).putExtra(SESSION, id)
        session.commit(PendingIntent.getBroadcast(ctx, id, told, flags).intentSender)
      }
    } catch (e: Exception) {
      Log.w("Rift", "install: ${e.message}")
      if (id >= 0) runCatching { installer.abandonSession(id) }
      waiting = Waiting(id, done)
      // A session that cannot be made at all is one there is no room for.
      settle(ctx, id, false, if (id < 0 && e is IOException) FULL else REFUSED)
    }
  }

  // Word of another install than the one the user waits for comes late, and changes nothing.
  fun settle(ctx: Context, session: Int, ok: Boolean, error: String?) {
    val w = waiting
    if (w == null || w.session != session) return
    waiting = null
    if (!ok) kept(ctx).edit().remove("asked").apply()
    w.answer(ok, error)
  }

  // Whether the version that runs now came from an install the app asked for; only told once.
  fun wasAsked(ctx: Context): Boolean {
    val asked = kept(ctx).getBoolean("asked", false)
    kept(ctx).edit().remove("asked").apply()
    return asked
  }

  const val SESSION = "session"
  const val FULL = "手机空间不够，清理一些再试"
  const val REFUSED = "系统没有装上新版本，当前版本照常可用"
}

// InstallReceiver hears from the system how an install goes.
class InstallReceiver : BroadcastReceiver() {
  override fun onReceive(ctx: Context, i: Intent) {
    val session = i.getIntExtra(Update.SESSION, -1)
    when (val status = i.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
      PackageInstaller.STATUS_PENDING_USER_ACTION -> {
        @Suppress("DEPRECATION")
        val ask = i.getParcelableExtra<Intent>(Intent.EXTRA_INTENT)
        try {
          ctx.startActivity(ask!!.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        } catch (e: Exception) {
          Update.settle(ctx, session, false, Update.REFUSED)
        }
      }
      PackageInstaller.STATUS_SUCCESS -> Update.settle(ctx, session, true, null)
      PackageInstaller.STATUS_FAILURE_ABORTED -> Update.settle(ctx, session, false, null)
      else -> {
        Log.w("Rift", "install: $status ${i.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE)}")
        Update.settle(ctx, session, false, if (status == PackageInstaller.STATUS_FAILURE_STORAGE) Update.FULL else Update.REFUSED)
      }
    }
  }
}

// ReplacedReceiver runs first in the new version. The system has ended the app to install it, and with it the service
// that tells of tasks; this is one of the few moments a service may be started without the app being on screen.
class ReplacedReceiver : BroadcastReceiver() {
  override fun onReceive(ctx: Context, i: Intent) {
    if (i.action != Intent.ACTION_MY_PACKAGE_REPLACED) return
    if (Watch.inBackground(ctx)) {
      try {
        ctx.startForegroundService(Intent(ctx, WatchService::class.java))
      } catch (e: Exception) {
        // It is started again with the app.
        Log.w("Rift", "watch after update: ${e.javaClass.simpleName}")
      }
    }
    if (!Update.wasAsked(ctx)) return
    val version = ctx.packageManager.getPackageInfo(ctx.packageName, 0).versionName
    ctx.getSystemService(NotificationManager::class.java).notify(
      UPDATED_ID,
      Watch.quiet(ctx).setContentTitle("Rift 已更新到 $version").setContentText("点一下回到 Rift").setAutoCancel(true).build(),
    )
  }
}
