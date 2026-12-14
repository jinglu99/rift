package rift.mobilenet

import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition
import mobilenet.Mobilenet
import mobilenet.Node

class MobilenetModule : Module() {
  private var node: Node? = null

  private fun node(): Node {
    node?.let { return it }
    val dir = appContext.reactContext!!.filesDir.absolutePath + "/rift"
    return Mobilenet.newNode(dir).also { node = it }
  }

  override fun definition() = ModuleDefinition {
    Name("Mobilenet")
    Function("joined") { node().joined() }
    Function("start") { joinArg: String, name: String -> node().start(joinArg, name) }
    Function("status") { node().status() }
    AsyncFunction("info") { nodeId: String -> node().info(nodeId) }
  }
}
