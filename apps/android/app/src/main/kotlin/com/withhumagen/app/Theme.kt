package com.withhumagen.app

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp

/** The console's colors (packages/renderweb/src/theme.css): black and white, and a color only for what a state means. */
@Immutable
data class Colors(
    val dark: Boolean,
    val bg: Color,
    val surface: Color,
    val fg: Color,
    val muted: Color,
    val subtle: Color,
    val border: Color,
    val primary: Color,
    val onPrimary: Color,
    val ok: Color,
    val warn: Color,
    val bad: Color,
)

private val Light = Colors(
    dark = false,
    bg = Color(0xFFFFFFFF),
    surface = Color(0xFFFCFCFC),
    fg = Color(0xFF010101),
    muted = Color(0xFF3A3A3A),
    subtle = Color(0xFFF0F0F0),
    border = Color(0xFFD4D4D4),
    primary = Color(0xFF0F0F0F),
    onPrimary = Color(0xFFFFFFFF),
    ok = Color(0xFF05773B),
    warn = Color(0xFF7D5E00),
    bad = Color(0xFFB32322),
)

private val Dark = Colors(
    dark = true,
    bg = Color(0xFF121212),
    surface = Color(0xFF1D1D1D),
    fg = Color(0xFFFFFFFF),
    muted = Color(0xFFC4C4C4),
    subtle = Color(0xFF262626),
    border = Color(0xFF383838),
    primary = Color(0xFFDEDEDE),
    onPrimary = Color(0xFF010101),
    ok = Color(0xFF5DC47E),
    warn = Color(0xFFE3B842),
    bad = Color(0xFFF9786C),
)

private val Local = staticCompositionLocalOf { Light }

val colors: Colors @Composable get() = Local.current

@Composable
fun HumagenTheme(content: @Composable () -> Unit) {
    val now = if (isSystemInDarkTheme()) Dark else Light
    val scheme = (if (now.dark) darkColorScheme() else lightColorScheme()).copy(
        primary = now.primary,
        onPrimary = now.onPrimary,
        background = now.bg,
        onBackground = now.fg,
        surface = now.bg,
        onSurface = now.fg,
        onSurfaceVariant = now.muted,
        surfaceContainer = now.surface,
        surfaceContainerHigh = now.surface,
        surfaceContainerHighest = now.subtle,
        secondaryContainer = now.subtle,
        onSecondaryContainer = now.fg,
        outline = now.border,
        outlineVariant = now.border,
        error = now.bad,
        surfaceTint = Color.Transparent,
    )
    CompositionLocalProvider(Local provides now) {
        // A surface gives words their color on a screen that has no scaffold.
        MaterialTheme(colorScheme = scheme) { Surface(color = now.bg, contentColor = now.fg, content = content) }
    }
}

private val Shape = RoundedCornerShape(10.dp)
private val Inside = PaddingValues(horizontal = 16.dp)

/** A button with an edge, or filled for the one main action in view. Both are as tall as a finger needs. */
@Composable
fun EdgeButton(label: String, modifier: Modifier = Modifier, filled: Boolean = false, enabled: Boolean = true, onClick: () -> Unit) {
    val tall = modifier.heightIn(min = 48.dp)
    if (filled) {
        Button(onClick, tall, enabled, Shape, contentPadding = Inside) { Text(label, maxLines = 1) }
    } else {
        OutlinedButton(
            onClick,
            tall,
            enabled,
            Shape,
            ButtonDefaults.outlinedButtonColors(contentColor = colors.fg),
            border = BorderStroke(1.dp, colors.border),
            contentPadding = Inside,
        ) { Text(label, maxLines = 1) }
    }
}
