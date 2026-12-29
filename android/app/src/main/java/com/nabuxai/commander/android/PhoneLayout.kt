package com.nabuxai.commander.android

import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.os.Build
import android.view.View
import android.view.WindowInsets
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView

internal fun View.dp(value: Int) = (value * resources.displayMetrics.density + 0.5f).toInt()

internal fun View.respectBars() {
    if (Build.VERSION.SDK_INT >= 35) {
        setOnApplyWindowInsetsListener { view, insets ->
            val safe = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout() or WindowInsets.Type.ime())
            view.setPadding(safe.left, safe.top, safe.right, safe.bottom)
            insets
        }
        requestApplyInsets()
    }
}

internal fun LinearLayout.section(title: String) {
    addView(TextView(context).apply {
        text = title
        textSize = 20f
        setTextColor(Color.parseColor("#312356"))
        setTypeface(typeface, android.graphics.Typeface.BOLD)
        setPadding(0, dp(20), 0, dp(8))
        if (Build.VERSION.SDK_INT >= 28) isAccessibilityHeading = true
    })
}

internal fun Button.styleAction(primary: Boolean = false) {
    isAllCaps = false
    textSize = 16f
    minHeight = dp(48)
    setTextColor(Color.parseColor(if (primary) "#FFFFFF" else "#392464"))
    setPadding(dp(12), dp(10), dp(12), dp(10))
    val shape = GradientDrawable().apply {
        cornerRadius = dp(13).toFloat()
        setColor(Color.parseColor(if (primary) "#5E34BD" else "#ECE7FA"))
    }
    background = android.graphics.drawable.RippleDrawable(
        android.content.res.ColorStateList.valueOf(0x335C40AA), shape, null)
    layoutParams = LinearLayout.LayoutParams(-1, -2).apply { setMargins(0, dp(4), 0, dp(4)) }
}
