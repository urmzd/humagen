package com.withhumagen.app

import android.content.ActivityNotFoundException
import androidx.activity.compose.BackHandler
import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri

/** Connecting asks one thing a screen: which server, then to sign in there. */
@Composable
fun ConnectScreen(model: AppModel) {
    val context = LocalContext.current
    var typed by rememberSaveable { mutableStateOf(model.lastServer) }
    var browserless by rememberSaveable { mutableStateOf(false) }
    val server = model.signingIn
    BackHandler(server != null) { model.back() }

    fun go() {
        if (model.busy) return
        if (server == null) {
            if (typed.isNotBlank()) model.find(typed)
            return
        }
        browserless = try {
            CustomTabsIntent.Builder().setShareState(CustomTabsIntent.SHARE_STATE_OFF).build()
                .launchUrl(context, model.startSignIn(server).toUri())
            false
        } catch (_: ActivityNotFoundException) {
            true
        }
    }

    Box(Modifier.fillMaxSize().background(colors.bg).safeDrawingPadding(), Alignment.TopCenter) {
        Column(Modifier.widthIn(max = 448.dp).fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 24.dp, vertical = 16.dp)) {
            // Back keeps its place on both screens, so the heading never moves.
            Box(Modifier.size(48.dp).offset(x = (-12).dp)) {
                if (server != null) IconButton({ model.back() }) { Glyph(R.drawable.ic_arrow_back, "Back") }
            }
            Spacer(Modifier.height(24.dp))
            HumagenMark(40.dp)
            Spacer(Modifier.height(24.dp))
            Text(
                if (server == null) "Where is your Humagen?" else "Sign in to ${server.name}",
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.SemiBold,
            )
            Spacer(Modifier.height(8.dp))
            Text(
                if (server == null) "The address you open it at in a browser." else "Your browser opens, and brings you back here.",
                color = colors.muted,
            )
            if (server == null) {
                Spacer(Modifier.height(24.dp))
                OutlinedTextField(
                    typed,
                    { typed = it },
                    Modifier.fillMaxWidth().semantics { contentDescription = "Server address" },
                    placeholder = { Text("humagen.example.com") },
                    singleLine = true,
                    shape = RoundedCornerShape(10.dp),
                    keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                    keyboardActions = KeyboardActions(onGo = { go() }),
                )
            }
            val problem = if (browserless) "This device has no browser to sign in with." else model.connectProblem
            if (problem != null) ProblemLine(problem, Modifier.padding(top = 16.dp))
            Spacer(Modifier.height(24.dp))
            EdgeButton(
                if (server == null) "Continue" else "Sign In",
                Modifier.fillMaxWidth(),
                filled = true,
                enabled = !model.busy && (server != null || typed.isNotBlank()),
            ) { go() }
        }
    }
}
