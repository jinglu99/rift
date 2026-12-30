package rift.node

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import android.util.Log
import riftbind.PagesListener
import kotlin.concurrent.thread

private const val PAGES = "pages"
private const val PAGES_ID = 2
private const val CLOSE = "rift.node.CLOSE_PAGES"

// Pages keeps the app running while the phone's browser shows pages of other devices (decision 0167): without it the
// system freezes the app, and with it their connection, soon after the browser takes over.
class Pages(private val ctx: Context) : PagesListener {
  // Called before the app opens the browser, so it is still in front and may start the service.
  override fun onPages(text: String) {
    open = text
    if (running) {
      // The service may not be started again from behind the browser, but its notification may change.
      if (text.isEmpty()) ctx.stopService(intent(ctx))
      else if (text != shown) {
        shown = text
        ctx.getSystemService(NotificationManager::class.java).notify(PAGES_ID, notification(ctx))
      }
      return
    }
    if (text.isEmpty()) return
    try {
      ctx.startForegroundService(intent(ctx))
    } catch (e: Exception) {
      // The page still opens; it stops loading once the system freezes the app.
      Log.w("Rift", "pages: ${e.javaClass.simpleName}")
    }
  }

  companion object {
    // What is open now, "" for nothing.
    @Volatile var open = ""
    @Volatile var running = false
    // What the notification says of it.
    @Volatile var shown = ""

    fun intent(ctx: Context) = Intent(ctx, PagesService::class.java)

    fun notification(ctx: Context): Notification {
      ctx.getSystemService(NotificationManager::class.java).createNotificationChannel(
        NotificationChannel(PAGES, "正在打开的网页", NotificationManager.IMPORTANCE_LOW),
      )
      val close = PendingIntent.getService(ctx, 0, intent(ctx).setAction(CLOSE), PendingIntent.FLAG_IMMUTABLE)
      return Notification.Builder(ctx, PAGES)
        .setSmallIcon(R.drawable.rift_notify)
        .setContentTitle("正在打开其他设备的网页")
        .setContentText(shown)
        .setContentIntent(Watch.open(ctx, "devices/ports"))
        .setOngoing(true)
        .setOnlyAlertOnce(true)
        .setVisibility(Notification.VISIBILITY_SECRET)
        .addAction(Notification.Action.Builder(null, "停止", close).build())
        .build()
    }
  }
}

class PagesService : Service() {
  override fun onBind(i: Intent?): IBinder? = null

  override fun onStartCommand(i: Intent?, flags: Int, id: Int): Int {
    // Always first: the system ends an app whose started service does not come forward in time.
    if (!Pages.running || Pages.shown != Pages.open) {
      Pages.shown = Pages.open
      val n = Pages.notification(this)
      if (Build.VERSION.SDK_INT >= 34) startForeground(PAGES_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
      else startForeground(PAGES_ID, n)
      Pages.running = true
    }
    if (i?.action == CLOSE) {
      val ctx = applicationContext
      thread { SharedNode.get(ctx).closePages() }
    }
    // Closed again before the service came up.
    if (Pages.open.isEmpty()) stopSelf()
    // The pages end with the process, so there is nothing to come back for.
    return START_NOT_STICKY
  }

  override fun onDestroy() {
    Pages.running = false
    super.onDestroy()
  }
}
