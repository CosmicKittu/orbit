package app.orbit

import android.content.Context
import android.graphics.Color
import android.graphics.PixelFormat
import android.graphics.drawable.GradientDrawable
import android.os.CountDownTimer
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.view.WindowManager
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import androidx.core.graphics.toColorInt

/** Ten seconds between an impulse and the app. It asks; it never blocks. */
class PauseScreen(private val context: Context) {
    private val windows = context.getSystemService(WindowManager::class.java)
    private var view: View? = null
    private var timer: CountDownTimer? = null

    fun show(head: String, below: String?, app: String, answer: (back: Boolean) -> Unit) {
        hide()
        val dp = context.resources.displayMetrics.density
        fun text(t: String, size: Float, color: String) = TextView(context).apply {
            text = t; textSize = size; setTextColor(color.toColorInt()); setLineSpacing(0f, 1.15f); setPadding(0, 0, 0, (16 * dp).toInt())
        }
        fun button(t: String, ground: String?, color: String) = Button(context).apply {
            text = t; isAllCaps = false; textSize = 17f; stateListAnimator = null; minHeight = (54 * dp).toInt(); setTextColor(color.toColorInt())
            background = GradientDrawable().apply { cornerRadius = 12 * dp; setColor(ground?.toColorInt() ?: Color.TRANSPARENT) }
            layoutParams = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT).apply { topMargin = (10 * dp).toInt() }
        }
        val back = button("Go back", "#A9D3BD", "#10201A")
        val open = button("Open $app anyway in 10", null, "#7F918C").apply { isEnabled = false }
        val done = { b: Boolean -> hide(); answer(b) }
        back.setOnClickListener { done(true) }
        open.setOnClickListener { done(false) }

        val root = object : LinearLayout(context) {
            override fun dispatchKeyEvent(e: KeyEvent): Boolean {
                if (e.keyCode != KeyEvent.KEYCODE_BACK) return super.dispatchKeyEvent(e)
                if (e.action == KeyEvent.ACTION_UP) done(true)
                return true
            }
        }.apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER_VERTICAL
            setBackgroundColor("#F50F1615".toColorInt())
            setPadding((28 * dp).toInt(), (28 * dp).toInt(), (28 * dp).toInt(), (28 * dp).toInt())
            addView(text(head, 26f, "#E6ECEA"))
            below?.let { addView(text(it, 17f, "#9FB0AB")) }
            addView(back)
            addView(open)
        }
        val params = WindowManager.LayoutParams(
            WindowManager.LayoutParams.MATCH_PARENT, WindowManager.LayoutParams.MATCH_PARENT,
            WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY, 0, PixelFormat.TRANSLUCENT,
        ).apply { title = "Orbit" }
        runCatching { windows.addView(root, params) }.onFailure { return }
        view = root
        timer = object : CountDownTimer(10_000, 250) {
            override fun onTick(left: Long) { open.text = "Open $app anyway in ${(left + 999) / 1000}" }
            override fun onFinish() { open.text = "Open $app anyway"; open.isEnabled = true; open.setTextColor("#E6ECEA".toColorInt()) }
        }.start()
    }

    fun hide() {
        timer?.cancel()
        view?.let { runCatching { windows.removeView(it) } }
        view = null
    }
}
