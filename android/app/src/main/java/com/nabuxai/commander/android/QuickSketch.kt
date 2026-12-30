package com.nabuxai.commander.android

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Path
import android.view.Gravity
import android.view.MotionEvent
import android.view.View
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import java.io.ByteArrayOutputStream

/** Local drawing surface, independent of the system WebView and the cloud connection. */
internal class QuickSketch(context: Context, recovered: Boolean, save: (SketchPaper) -> Unit) :
    LinearLayout(context) {
    init {
        orientation = VERTICAL
        setBackgroundColor(0xff15112b.toInt())
        respectBars()
        addView(TextView(context).apply {
            setText(R.string.quick_sketch)
            textSize = 22f
            setTypeface(typeface, android.graphics.Typeface.BOLD)
            setTextColor(0xfff2edff.toInt())
            setPadding(dp(16), dp(12), dp(16), 0)
        })
        addView(TextView(context).apply {
            setText(if (recovered) R.string.sketch_recovery else R.string.sketch_intro)
            setTextColor(0xffd1c6ef.toInt())
            setPadding(dp(16), dp(4), dp(16), dp(8))
        })
        val actions = LinearLayout(context).apply {
            gravity = Gravity.CENTER
            setPadding(dp(12), dp(8), dp(12), dp(12))
        }
        fun action(label: Int, primary: Boolean): Button = Button(context).apply {
            setText(label)
            styleAction(primary)
            isEnabled = false
            alpha = 0.5f
            actions.addView(this, LayoutParams(0, -2, 1f).apply { setMargins(dp(4), 0, dp(4), 0) })
        }
        val undo = action(R.string.sketch_undo, false)
        val export = action(R.string.sketch_save, true)
        val paper = SketchPaper(context) { ready ->
            for (button in listOf(undo, export)) {
                button.isEnabled = ready
                button.alpha = if (ready) 1f else 0.5f
            }
        }
        addView(paper, LayoutParams(-1, 0, 1f).apply { setMargins(dp(16), dp(4), dp(16), 0) })
        addView(actions, LayoutParams(-1, -2))
        undo.setOnClickListener { paper.undo() }
        export.setOnClickListener { save(paper) }
    }
}

internal class SketchPaper(context: Context, private val ready: (Boolean) -> Unit) : View(context) {
    private val strokes = mutableListOf<Path>()
    private var current: Path? = null
    private var pointer = MotionEvent.INVALID_POINTER_ID
    private var paperWidth = 0
    private var paperHeight = 0
    private var scale = 1f
    private var leftEdge = 0f
    private var topEdge = 0f

    init {
        setBackgroundColor(0xff15112b.toInt())
        contentDescription = context.getString(R.string.sketch_paper)
    }

    // Retain paper coordinates on rotation. Never stretch the user's drawing.
    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        if (w <= 0 || h <= 0) return
        if (paperWidth == 0) {
            val factor = 1600f / maxOf(w, h)
            paperWidth = maxOf(1, (w * factor).toInt())
            paperHeight = maxOf(1, (h * factor).toInt())
        }
        scale = minOf(w.toFloat() / paperWidth, h.toFloat() / paperHeight)
        leftEdge = (w - scale * paperWidth) / 2
        topEdge = (h - scale * paperHeight) / 2
    }

    override fun onDraw(canvas: Canvas) {
        canvas.save()
        canvas.translate(leftEdge, topEdge)
        canvas.scale(scale, scale)
        canvas.clipRect(0, 0, paperWidth, paperHeight)
        drawPage(canvas, strokes, current)
        canvas.restore()
    }

    override fun onTouchEvent(event: MotionEvent): Boolean {
        if (paperWidth == 0) return false
        if (event.actionMasked == MotionEvent.ACTION_CANCEL) {
            current = null
            pointer = MotionEvent.INVALID_POINTER_ID
            invalidate()
            return true
        }
        if (event.actionMasked == MotionEvent.ACTION_DOWN) pointer = event.getPointerId(0)
        val index = event.findPointerIndex(pointer)
        if (index < 0) return false
        val x = (event.getX(index) - leftEdge) / scale
        val y = (event.getY(index) - topEdge) / scale
        when (event.actionMasked) {
            MotionEvent.ACTION_DOWN -> {
                if (x !in 0f..paperWidth.toFloat() || y !in 0f..paperHeight.toFloat()) return false
                current = Path().apply { moveTo(x, y); rLineTo(0.1f, 0f) }
            }
            MotionEvent.ACTION_MOVE -> current?.lineTo(x, y)
            MotionEvent.ACTION_UP, MotionEvent.ACTION_POINTER_UP -> {
                if (event.actionIndex != index) return true
                current?.let { it.lineTo(x, y); strokes.add(it) }
                current = null
                pointer = MotionEvent.INVALID_POINTER_ID
                ready(strokes.isNotEmpty())
                performClick()
            }
        }
        invalidate()
        return true
    }

    override fun performClick(): Boolean {
        super.performClick()
        return true
    }

    fun undo() {
        if (strokes.isNotEmpty()) strokes.removeAt(strokes.lastIndex)
        ready(strokes.isNotEmpty())
        invalidate()
    }

    // Copy completed paths on the UI thread. Rasterization and compression run off it.
    fun snapshot(): () -> ByteArray {
        val paths = strokes.map { Path(it) }
        val w = paperWidth
        val h = paperHeight
        return {
            val bitmap = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
            try {
                drawPage(Canvas(bitmap), paths, null)
                ByteArrayOutputStream().use {
                    check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                    it.toByteArray()
                }
            } finally {
                bitmap.recycle()
            }
        }
    }

    private companion object {
        fun drawPage(canvas: Canvas, paths: List<Path>, active: Path?) {
            canvas.drawColor(0xff272043.toInt())
            val ink = Paint(Paint.ANTI_ALIAS_FLAG).apply {
                color = 0xffc2a6ff.toInt()
                strokeWidth = 9f
                style = Paint.Style.STROKE
                strokeCap = Paint.Cap.ROUND
                strokeJoin = Paint.Join.ROUND
            }
            paths.forEach { canvas.drawPath(it, ink) }
            if (active != null) canvas.drawPath(active, ink)
        }
    }
}
