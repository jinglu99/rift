package rift.node

import android.content.Context
import android.view.MotionEvent
import android.view.ViewConfiguration
import expo.modules.kotlin.AppContext
import expo.modules.kotlin.views.ExpoView
import kotlin.math.abs
import kotlin.math.max

// SideScrollView gives a drag to what scrolls sideways in it when it goes more sideways than up or down. Left alone, the
// page around it is asked first and takes every drag that is a little aslant.
class SideScrollView(context: Context, appContext: AppContext) : ExpoView(context, appContext) {
  private enum class Drag { NONE, UNDECIDED, SIDEWAYS, UPRIGHT }

  private val slop = ViewConfiguration.get(context).scaledTouchSlop
  private var drag = Drag.NONE
  private var x0 = 0f
  private var y0 = 0f

  // React Native places what is inside; the LinearLayout this is would move it back within its own bounds.
  override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {}

  private fun scrolls() = getChildAt(0)?.let { it.canScrollHorizontally(1) || it.canScrollHorizontally(-1) } ?: false

  override fun dispatchTouchEvent(e: MotionEvent): Boolean {
    when (e.actionMasked) {
      MotionEvent.ACTION_DOWN -> {
        x0 = e.x
        y0 = e.y
        drag = if (scrolls()) Drag.UNDECIDED else Drag.NONE
        if (drag == Drag.UNDECIDED) parent.requestDisallowInterceptTouchEvent(true)
      }
      MotionEvent.ACTION_MOVE -> {
        val dx = abs(e.x - x0)
        val dy = abs(e.y - y0)
        if (drag == Drag.UNDECIDED && max(dx, dy) > slop) {
          drag = if (dx > dy) Drag.SIDEWAYS else Drag.UPRIGHT
          if (drag == Drag.UPRIGHT) parent.requestDisallowInterceptTouchEvent(false)
        }
        // Not seen inside, where it would be taken back; the page takes the next one.
        if (drag == Drag.UPRIGHT) return true
      }
    }
    return super.dispatchTouchEvent(e)
  }
}
