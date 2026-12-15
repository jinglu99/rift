package rift.node

import android.os.Build
import expo.modules.kotlin.exception.CodedException
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition
import riftbind.Node
import riftbind.Riftbind

class RiftNodeModule : Module() {
  private var node: Node? = null

  private fun node(): Node {
    node?.let { return it }
    // filesDir is private to the app, so the identity and tailnet state are not readable by other apps.
    val dir = appContext.reactContext!!.filesDir.absolutePath + "/rift"
    return Riftbind.newNode(dir, Build.MODEL).also { node = it }
  }

  override fun definition() = ModuleDefinition {
    Name("RiftNode")
    Function("joined") { node().joined() }
    AsyncFunction("start") { link: String ->
      try {
        node().start(link)
      } catch (e: Exception) {
        // Pass the Go error text through as is; it is already written for the user.
        throw CodedException("ERR_RIFT_START", e.message ?: "Rift 启动失败", e)
      }
    }
    Function("resume") { node().resume() }
    AsyncFunction("stop") { node().stop() }
  }
}
