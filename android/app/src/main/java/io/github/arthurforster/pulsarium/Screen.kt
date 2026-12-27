package io.github.arthurforster.pulsarium

import android.view.View

/** Keeps the content clear of status bar, navigation and keyboard. */
@Suppress("DEPRECATION") // The new way needs Android 11.
fun View.keepOffBars() = setOnApplyWindowInsetsListener { view, insets ->
    view.setPadding(
        insets.systemWindowInsetLeft, insets.systemWindowInsetTop,
        insets.systemWindowInsetRight, insets.systemWindowInsetBottom, // includes the keyboard
    )
    insets.consumeSystemWindowInsets()
}
