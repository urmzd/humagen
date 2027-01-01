package com.withhumagen.app

import android.provider.Settings
import androidx.annotation.DrawableRes
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.withhumagen.core.Status
import com.withhumagen.core.Words

/** Humagen's mark: four squares, in the theme's own black or white. */
@Composable
fun HumagenMark(size: Dp) = Glyph(R.drawable.ic_mark, null, size = size, tint = colors.fg)

@Composable
fun Glyph(@DrawableRes id: Int, label: String?, modifier: Modifier = Modifier, size: Dp = 24.dp, tint: Color = colors.fg) =
    Icon(painterResource(id), label, modifier.size(size), tint)

private val Characters = mapOf(
    "detective" to (R.drawable.character_detective_body to R.drawable.character_detective_outfit),
    "writer" to (R.drawable.character_writer_body to R.drawable.character_writer_outfit),
    "engineer" to (R.drawable.character_engineer_body to R.drawable.character_engineer_outfit),
    "scientist" to (R.drawable.character_scientist_body to R.drawable.character_scientist_outfit),
    "inspector" to (R.drawable.character_inspector_body to R.drawable.character_inspector_outfit),
    "spy" to (R.drawable.character_spy_body to R.drawable.character_spy_outfit),
    "plain" to (R.drawable.character_plain_body to R.drawable.character_plain_outfit),
)

/**
 * An agent as its character, in its own color. The entry agent is the product
 * itself and wears its mark. It breathes while it works, and is still when it
 * waits on a person.
 */
@Composable
fun AgentMark(model: AppModel, agent: String, size: Dp = 28.dp, live: Boolean = false) {
    if (agent == "humagen") {
        Box(Modifier.size(size), Alignment.Center) { HumagenMark(size * 0.86f) }
        return
    }
    val (body, outfit) = Characters[model.character(agent)] ?: Characters.getValue("plain")
    val color = Color(0xFF000000.toInt() or Words.color(model.hue(agent), colors.dark))
    val scale = if (live && moves()) breath() else 1f
    Box(
        Modifier.size(size).graphicsLayer {
            scaleX = scale
            scaleY = scale
            transformOrigin = TransformOrigin(0.5f, 1f)
        },
    ) {
        Image(painterResource(body), null, Modifier.size(size), colorFilter = ColorFilter.tint(color))
        Image(painterResource(outfit), null, Modifier.size(size))
    }
}

/** Whether the person lets things move. */
@Composable
private fun moves(): Boolean =
    Settings.Global.getFloat(LocalContext.current.contentResolver, Settings.Global.ANIMATOR_DURATION_SCALE, 1f) > 0f

@Composable
private fun breath(): Float {
    val scale by rememberInfiniteTransition(label = "breath").animateFloat(
        initialValue = 1f,
        targetValue = 1.05f,
        animationSpec = infiniteRepeatable(tween(1100, easing = FastOutSlowInEasing), RepeatMode.Reverse),
        label = "scale",
    )
    return scale
}

/** A state of work: one shape and one word. [need] is what it waits on the person for, when it does. */
@Composable
fun StateMark(status: Status, need: String? = null) {
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
        when (status) {
            Status.DONE -> Glyph(R.drawable.ic_check, null, size = 14.dp, tint = colors.ok)
            Status.WAITING -> Glyph(R.drawable.ic_pause, null, size = 14.dp, tint = colors.warn)
            Status.FAILED -> Glyph(R.drawable.ic_close, null, size = 14.dp, tint = colors.bad)
            Status.STOPPED -> Glyph(R.drawable.ic_stop, null, size = 14.dp, tint = colors.muted)
            Status.WORKING, Status.OTHER -> Unit
        }
        Text(need ?: Words.status(status), color = colors.muted, style = MaterialTheme.typography.bodyMedium, maxLines = 1)
    }
}

/** The place of rows that are being read for the first time. It is still. */
@Composable
fun SkeletonRows() {
    Column(
        Modifier.padding(top = 16.dp).semantics { contentDescription = "Loading" },
        Arrangement.spacedBy(20.dp),
    ) {
        for (width in listOf(220.dp, 160.dp, 190.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(32.dp).background(colors.subtle, CircleShape))
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Box(Modifier.size(width, 14.dp).background(colors.subtle, RoundedCornerShape(4.dp)))
                    Box(Modifier.size(96.dp, 12.dp).background(colors.subtle, RoundedCornerShape(4.dp)))
                }
            }
        }
    }
}

/** Something went wrong, in one line, with the way to try again at its end. */
@Composable
fun ProblemLine(text: String, modifier: Modifier = Modifier, retry: (() -> Unit)? = null) {
    Row(modifier, Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
        Glyph(R.drawable.ic_warning, null, size = 18.dp, tint = colors.bad)
        Text(text, Modifier.weight(1f), colors.bad)
        if (retry != null) EdgeButton("Retry", onClick = retry)
    }
}
