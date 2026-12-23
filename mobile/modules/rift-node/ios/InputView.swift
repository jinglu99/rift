import ExpoModulesCore
import UIKit

// InputView tells of what a keyboard and a mouse do to what is inside it, which React Native keeps to itself.
internal final class InputView: ExpoView {
  // Enter does something instead of starting a new line.
  var takesEnter = false
  // The other mouse button opens a menu, as a long press does.
  var takesSecondary = false
  let onEnter = EventDispatcher()
  let onSecondary = EventDispatcher()

  // While an input method has a word open, Enter picks it.
  private func composing(in view: UIView) -> Bool {
    if view.isFirstResponder, let input = view as? UITextInput { return input.markedTextRange != nil }
    return view.subviews.contains { composing(in: $0) }
  }

  override var keyCommands: [UIKeyCommand]? {
    guard takesEnter, !composing(in: self) else { return nil }
    let enter = UIKeyCommand(input: "\r", modifierFlags: [], action: #selector(entered))
    enter.wantsPriorityOverSystemBehavior = true
    return [enter]
  }

  @objc private func entered() { onEnter() }

  override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
    guard takesSecondary, event?.buttonMask.contains(.secondary) == true else {
      return super.touchesBegan(touches, with: event)
    }
    // Taken back from the row, which would open otherwise: React Native hears of touches by a recognizer at the root.
    var view: UIView? = self
    while let v = view {
      for g in v.gestureRecognizers ?? [] where String(describing: type(of: g)).contains("TouchHandler") {
        g.isEnabled = false
        g.isEnabled = true
      }
      view = v.superview
    }
    onSecondary()
  }
}
