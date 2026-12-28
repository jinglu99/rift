package rift.node

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.Uri
import android.os.Build
import android.os.IBinder
import android.util.Log
import riftbind.Listener
import riftbind.Node
import riftbind.Riftbind
import kotlin.concurrent.thread

private const val LINK = "link"
private const val TASKS = "tasks"

// The one node of the process, shared by the screens and the service that outlives them.
object SharedNode {
  private var node: Node? = null

  @Synchronized
  fun get(ctx: Context): Node =
    // filesDir is private to the app, so the login and tailnet state are not readable by other apps.
    node ?: Riftbind.newNode(ctx.filesDir.absolutePath + "/rift", Build.MODEL).also {
      it.watchPages(Pages(ctx.applicationContext))
      it.watchNetwork(Unmetered(ctx.applicationContext))
      node = it
    }
}

// Watch shows what the node tells of tasks as notifications.
object Watch {
  private fun manager(ctx: Context) = ctx.getSystemService(NotificationManager::class.java)
  private fun kept(ctx: Context) = ctx.getSharedPreferences("rift.watch", Context.MODE_PRIVATE)

  // The scheme of the app's links, which the test version has another of; the service has to know it without the screens.
  fun setScheme(ctx: Context, scheme: String) = kept(ctx).edit().putString("scheme", scheme).apply()

  // Whether the service is to run while the app is put away, for when nobody but the system can start it.
  fun setInBackground(ctx: Context, on: Boolean) = kept(ctx).edit().putBoolean("background", on).apply()
  fun inBackground(ctx: Context) = kept(ctx).getBoolean("background", false)

  private fun open(ctx: Context, path: String): PendingIntent {
    val uri = Uri.parse("${kept(ctx).getString("scheme", "rift")}://$path")
    val intent = Intent(Intent.ACTION_VIEW, uri).setPackage(ctx.packageName)
    return PendingIntent.getActivity(ctx, path.hashCode(), intent, PendingIntent.FLAG_IMMUTABLE)
  }

  fun channels(ctx: Context) = manager(ctx).createNotificationChannels(
    listOf(
      NotificationChannel(TASKS, "任务", NotificationManager.IMPORTANCE_HIGH),
      NotificationChannel(LINK, "后台保持连接", NotificationManager.IMPORTANCE_LOW),
    ),
  )

  // Blocks while the saved login rejoins, so it is called off the main thread.
  fun start(ctx: Context) {
    channels(ctx)
    SharedNode.get(ctx).watch(object : Listener {
      override fun onChange(device: String, task: String, title: String, body: String) {
        // It opens at what the task asks of the user, if anything (taskHref).
        val path = "task/${Uri.encode(device)}/${Uri.encode(task)}?at=asked"
        val n = Notification.Builder(ctx, TASKS)
          .setSmallIcon(R.drawable.rift_notify)
          .setContentTitle(title.ifEmpty { "未命名任务" })
          .setContentText(body)
          .setAutoCancel(true)
          .setContentIntent(open(ctx, path))
          .build()
        manager(ctx).notify("$device/$task", 0, n)
      }
    })
  }

  fun dismiss(ctx: Context, key: String) = manager(ctx).cancel(key, 0)

  fun standing(ctx: Context): Notification = quiet(ctx)
    .setContentTitle("Rift 在后台保持连接")
    .setContentText("任务要你处理、做完或出错时会通知你")
    .setOngoing(true)
    .build()

  // One that makes no sound and opens the app.
  fun quiet(ctx: Context): Notification.Builder {
    channels(ctx)
    return Notification.Builder(ctx, LINK).setSmallIcon(R.drawable.rift_notify).setContentIntent(open(ctx, ""))
  }
}

// WatchService keeps the process and its connections alive while the app is put away.
class WatchService : Service() {
  override fun onBind(i: Intent?): IBinder? = null

  override fun onStartCommand(i: Intent?, flags: Int, id: Int): Int {
    Watch.channels(this)
    val n = Watch.standing(this)
    if (Build.VERSION.SDK_INT >= 34) startForeground(1, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
    else startForeground(1, n)
    val ctx = applicationContext
    thread {
      try {
        Watch.start(ctx)
      } catch (e: Exception) {
        // No address or key is in what the node says of a failed start.
        Log.w("Rift", "watch: ${e.message}")
      }
    }
    // The system may end it; it comes back without the screens.
    return START_STICKY
  }
}
