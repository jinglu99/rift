import ExpoModulesCore
import Riftbind
import UserNotifications

// The one node of the process: screens that are built again go on with it.
private let sharedNode: RiftbindNode? = {
  let support = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
  var dir = support.appendingPathComponent("rift", isDirectory: true)
  try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
  // The login belongs to this device: a backup must not bring it onto another.
  var values = URLResourceValues()
  values.isExcludedFromBackup = true
  try? dir.setResourceValues(values)
  return RiftbindNewNode(dir.path, UIDevice.current.name)
}()

internal final class StartException: GenericException<String>, @unchecked Sendable {
  override var reason: String { param }
}

public class RiftNodeModule: Module {
  private let notes = Notes()

  public func definition() -> ModuleDefinition {
    Name("RiftNode")

    // On a queue of its own: it blocks while the saved login rejoins.
    AsyncFunction("start") { () -> String in
      guard let node = sharedNode else { throw StartException("Rift 启动失败") }
      var error: NSError?
      let address = node.start(&error)
      if let error { throw StartException(error.localizedDescription) }
      return address
    }
    .runOnQueue(DispatchQueue(label: "rift.node"))

    Function("resume") { sharedNode?.resume() }
    AsyncFunction("stop") { try sharedNode?.stop() }

    // iOS keeps no app at work in the background, so background changes nothing here.
    AsyncFunction("watch") { (scheme: String, _: Bool) in
      self.notes.scheme = scheme
      UNUserNotificationCenter.current().delegate = self.notes
      try sharedNode?.watch(self.notes)
    }
    AsyncFunction("unwatch") { sharedNode?.stopWatch() }
    Function("setWatch") { (settings: String) in try sharedNode?.setWatch(settings) }
    Function("dismiss") { (key: String) in
      UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: [key, "\(key)#line"])
    }
    AsyncFunction("askToNotify") { () async -> Bool in
      (try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])) ?? false
    }
    AsyncFunction("mayNotify") { () async -> Bool in
      let s = await UNUserNotificationCenter.current().notificationSettings()
      return s.authorizationStatus == .authorized
    }
    View(InputView.self) {
      Events("onEnter", "onSecondary")
      Prop("takesEnter") { (v: InputView, on: Bool) in v.takesEnter = on }
      Prop("takesSecondary") { (v: InputView, on: Bool) in v.takesSecondary = on }
    }
    AsyncFunction("openNotificationSettings") {
      if let url = URL(string: UIApplication.openNotificationSettingsURLString) { UIApplication.shared.open(url) }
    }
    .runOnQueue(.main)
  }
}

private final class Notes: NSObject, RiftbindListenerProtocol, UNUserNotificationCenterDelegate {
  var scheme = "rift"

  func onChange(_ device: String?, task: String?, about: String?, title: String?, body: String?) {
    guard let device, let task else { return }
    let note = UNMutableNotificationContent()
    note.title = title.flatMap { $0.isEmpty ? nil : $0 } ?? "未命名任务"
    note.body = body ?? ""
    note.sound = .default
    note.userInfo = ["path": "task/\(device)/\(task)"]
    UNUserNotificationCenter.current().add(
      UNNotificationRequest(identifier: "\(device)/\(task)" + (about.flatMap { $0.isEmpty ? nil : "#\($0)" } ?? ""), content: note, trigger: nil))
  }

  // Rift is open whenever it can tell of something, and iOS would keep that to itself.
  func userNotificationCenter(
    _ center: UNUserNotificationCenter, willPresent notification: UNNotification
  ) async -> UNNotificationPresentationOptions { [.banner, .list, .sound] }

  func userNotificationCenter(
    _ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse
  ) async {
    guard let path = response.notification.request.content.userInfo["path"] as? String,
      let url = URL(string: "\(scheme)://\(path)")
    else { return }
    await MainActor.run { UIApplication.shared.open(url) }
  }
}
