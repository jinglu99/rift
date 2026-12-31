package rift.node

import android.content.Context
import android.view.KeyEvent
import android.view.MotionEvent
import com.facebook.react.uimanager.events.NativeGestureUtil
import expo.modules.kotlin.AppContext
import expo.modules.kotlin.viewevent.EventDispatcher
import expo.modules.kotlin.views.ExpoView

// InputView tells of what a keyboard and a mouse do to what is inside it, which React Native keeps to itself.
class InputView(context: Context, appContext: AppContext) : ExpoView(context, appContext) {
  // Enter does something instead of starting a new line.
  var takesEnter = false
  // The other mouse button opens a menu, as a long press does.
  var takesSecondary = false
  // The other keys that do something here, by their names in KEYS.
  var takesKeys = listOf<String>()
  private val onEnter by EventDispatcher()
  private val onKey by EventDispatcher()
  private val onSecondary by EventDispatcher()

  init {
    clipChildren = false
    clipToPadding = false
  }

  // React Native places what is inside; the LinearLayout this is would move it back within its own bounds.
  override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {}

  // It measures it too: the LinearLayout would let a message box be as wide as what is in it now, and what
  // is written next would wrap there, in a box that stays one line high.
  override fun onMeasure(w: Int, h: Int) = setMeasuredDimension(MeasureSpec.getSize(w), MeasureSpec.getSize(h))

  private fun isEnter(e: KeyEvent) =
    takesEnter && (e.keyCode == KeyEvent.KEYCODE_ENTER || e.keyCode == KeyEvent.KEYCODE_NUMPAD_ENTER) &&
      e.hasNoModifiers() && e.flags and KeyEvent.FLAG_SOFT_KEYBOARD == 0

  // An input method has had the key before: the Enter that picks a word never gets here.
  override fun dispatchKeyEvent(e: KeyEvent): Boolean {
    val key = KEYS[e.keyCode]
    if (key != null && key in takesKeys && e.hasNoModifiers()) {
      if (e.action == KeyEvent.ACTION_DOWN) onKey(mapOf("key" to key))
      return true
    }
    if (!isEnter(e)) return super.dispatchKeyEvent(e)
    if (e.action == KeyEvent.ACTION_DOWN && e.repeatCount == 0) onEnter(mapOf())
    return true
  }

  override fun dispatchTouchEvent(e: MotionEvent): Boolean {
    if (takesSecondary && e.actionMasked == MotionEvent.ACTION_DOWN && e.buttonState and MotionEvent.BUTTON_SECONDARY != 0) {
      // Taken back from the row, which would open otherwise.
      NativeGestureUtil.notifyNativeGestureStarted(this, e)
      onSecondary(mapOf())
      return true
    }
    return super.dispatchTouchEvent(e)
  }

  private companion object {
    val KEYS = mapOf(
      KeyEvent.KEYCODE_DPAD_UP to "ArrowUp",
      KeyEvent.KEYCODE_DPAD_DOWN to "ArrowDown",
      KeyEvent.KEYCODE_DPAD_RIGHT to "ArrowRight",
      KeyEvent.KEYCODE_ESCAPE to "Escape",
    )
  }
}
