package rift.node

import android.app.NotificationManager
import android.content.Intent
import android.net.Uri
import android.os.PowerManager
import android.provider.Settings
import expo.modules.kotlin.exception.CodedException
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition

class RiftNodeModule : Module() {
  private fun ctx() = appContext.reactContext!!.applicationContext
  private fun node() = SharedNode.get(ctx())
  private fun service() = Intent(ctx(), WatchService::class.java)
  private fun show(i: Intent) = ctx().startActivity(i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))

  override fun definition() = ModuleDefinition {
    Name("RiftNode")
    AsyncFunction("start") {
      try {
        node().start()
      } catch (e: Exception) {
        // Pass the Go error text through as is; it is already written for the user.
        throw CodedException("ERR_RIFT_START", e.message ?: "Rift 启动失败", e)
      }
    }
    Function("resume") { node().resume() }
    AsyncFunction("stop") { node().stop() }

    AsyncFunction("watch") { scheme: String, background: Boolean ->
      Watch.setScheme(ctx(), scheme)
      if (background) {
        ctx().startForegroundService(service())
      } else {
        ctx().stopService(service())
        Watch.start(ctx())
      }
    }
    AsyncFunction("unwatch") {
      ctx().stopService(service())
      node().stopWatch()
    }
    Function("setWatch") { settings: String -> node().setWatch(settings) }
    Function("dismiss") { key: String -> Watch.dismiss(ctx(), key) }
    Function("mayNotify") {
      ctx().getSystemService(NotificationManager::class.java).areNotificationsEnabled()
    }
    Function("mayRunFreely") {
      ctx().getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(ctx().packageName)
    }
    Function("askToRunFreely") {
      show(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:" + ctx().packageName)))
    }
    View(InputView::class) {
      Events("onEnter", "onSecondary")
      Prop("takesEnter") { v: InputView, on: Boolean -> v.takesEnter = on }
      Prop("takesSecondary") { v: InputView, on: Boolean -> v.takesSecondary = on }
    }
    View(SideScrollView::class) {}
    Function("openNotificationSettings") {
      show(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, ctx().packageName))
    }
  }
}
