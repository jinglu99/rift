package rift.node

import android.app.NotificationManager
import android.content.Intent
import android.net.Uri
import android.os.PowerManager
import android.provider.Settings
import expo.modules.kotlin.Promise
import expo.modules.kotlin.exception.CodedException
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition
import java.io.File

class RiftNodeModule : Module() {
  private fun ctx() = appContext.reactContext!!.applicationContext
  private fun node() = SharedNode.get(ctx())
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
      Watch.setInBackground(ctx(), background)
      if (background) {
        WatchService.start(ctx())
      } else {
        WatchService.stop(ctx())
        Watch.start(ctx())
      }
    }
    AsyncFunction("unwatch") {
      Watch.setInBackground(ctx(), false)
      WatchService.stop(ctx())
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
    Function("mayInstall") { Update.mayInstall(ctx()) }
    Function("askToInstall") {
      show(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + ctx().packageName)))
    }
    AsyncFunction("installUpdate") { promise: Promise ->
      val file = try {
        File(node().updatePackage())
      } catch (e: Exception) {
        promise.reject(CodedException("ERR_RIFT_UPDATE", e.message ?: Update.REFUSED, e))
        return@AsyncFunction
      }
      Update.install(ctx(), file) { ok, error ->
        if (error != null) promise.reject(CodedException("ERR_RIFT_UPDATE", error, null)) else promise.resolve(ok)
      }
    }
    View(InputView::class) {
      Events("onEnter", "onKey", "onSecondary")
      Prop("takesEnter") { v: InputView, on: Boolean -> v.takesEnter = on }
      Prop("takesKeys") { v: InputView, keys: List<String> -> v.takesKeys = keys }
      Prop("takesSecondary") { v: InputView, on: Boolean -> v.takesSecondary = on }
    }
    View(SideScrollView::class) {}
    Function("openNotificationSettings") {
      show(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, ctx().packageName))
    }
  }
}
