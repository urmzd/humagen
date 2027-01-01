package com.withhumagen.app

import android.app.Activity
import android.app.Instrumentation
import android.content.Intent
import android.graphics.Bitmap
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.core.net.toUri
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test

/**
 * The app as a person uses it, against the servers scripts/native/serve.mjs
 * runs: one where nobody signs in, and one where people do. Each screen on the
 * way is kept as a picture.
 */
@OptIn(ExperimentalTestApi::class)
class JourneyTest {
    @get:Rule val screen = createEmptyComposeRule()

    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val arguments = InstrumentationRegistry.getArguments()
    private val look = arguments.getString("look", "light")

    /** Each test starts the app as its icon does, with nothing kept and nothing left from the one before. */
    @Before
    fun start() {
        Keep(context).forget()
        context.startActivity(
            Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK),
        )
    }

    @Test
    fun asksApprovesAndStops() {
        keep("connect")
        connect("127.0.0.1:8181")
        see("What should we work on?")
        see("Release note for 2.4")
        keep("home")

        press("Release note for 2.4")
        see("Writer wants to write a file")
        keep("approval")
        press("Approve")
        see("Done. I saved the release note to release-note.md.")
        back()

        press("Launch status")
        see("The launch is on track. Three things are left:")
        keep("answer")
        back()

        press("Refused question")
        see("The model refused this request.")
        keep("failed")
        back()

        press("Alerts")
        see("Annual prices are missing")
        keep("alerts")
        press("Home")

        write("Ask anything", "@helper Where are we with the launch? Take your time")
        pressLabel("Send")
        seeLabel("Stop")
        see("The launch is")
        keep("working")
        pressLabel("Stop")
        see("Stopped")
    }

    @Test
    fun signsInThroughTheBrowser() {
        connect("127.0.0.1:8191")
        see("Sign in to 127.0.0.1:8191")
        keep("sign-in")
        // The system browser is stood in for, so this needs no browser's own set up.
        val opened = Opened()
        instrumentation.addMonitor(opened)
        press("Sign In")
        screen.waitUntil(10_000) { opened.page != null }
        instrumentation.removeMonitor(opened)
        val link = Browser().signIn(checkNotNull(opened.page))
        assertTrue(link, link.startsWith("humagen://signed-in?"))
        context.startActivity(Intent(Intent.ACTION_VIEW, link.toUri()).setPackage(context.packageName).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        see("What should we work on?")
        // The token is kept, and not in words a backup or another app could read.
        val kept = context.getSharedPreferences("humagen", 0).all.values.joinToString()
        assertTrue(kept, "humagen_cli_" !in kept)
        assertEquals("http://127.0.0.1:8191", Keep(context).server?.url)
        pressLabel("You")
        see("Ada Admin")
        press("Sign Out")
        press("Sign Out")
        see("Where is your Humagen?")
    }

    @Test
    fun takesWhatIsSharedToIt() {
        connect("127.0.0.1:8181")
        see("What should we work on?")
        context.startActivity(
            Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, "Read https://example.com/prices")
                .setClass(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        )
        see("Read https://example.com/prices")
        keep("shared")
    }

    private fun connect(server: String) {
        write("Server address", server)
        press("Continue")
    }

    private fun see(text: String) = screen.waitUntilAtLeastOneExists(hasText(text, substring = true), 20_000)
    private fun seeLabel(label: String) = screen.waitUntilAtLeastOneExists(hasContentDescription(label), 20_000)

    private fun press(text: String) {
        screen.waitUntilAtLeastOneExists(hasText(text), 20_000)
        screen.onAllNodesWithText(text).onFirst().performClick()
    }

    private fun pressLabel(label: String) {
        seeLabel(label)
        screen.onNode(hasContentDescription(label)).performClick()
    }

    private fun write(label: String, text: String) {
        seeLabel(label)
        screen.onNode(hasContentDescription(label) and hasSetTextAction()).performTextInput(text)
    }

    private fun back() = pressLabel("Back")

    /** The whole screen, as the person sees it. */
    private fun keep(name: String) {
        screen.waitForIdle()
        instrumentation.waitForIdleSync()
        Thread.sleep(400)
        val picture = instrumentation.uiAutomation.takeScreenshot()
        val folder = File(context.getExternalFilesDir(null), "screens").apply { mkdirs() }
        File(folder, "$name-$look.png").outputStream().use { picture.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    /** Takes the page the app opens in place of a browser. */
    private class Opened : Instrumentation.ActivityMonitor() {
        @Volatile var page: String? = null

        override fun onStartActivity(intent: Intent): Instrumentation.ActivityResult? {
            if (intent.action != Intent.ACTION_VIEW || intent.data?.scheme != "http") return null
            page = intent.dataString
            return Instrumentation.ActivityResult(Activity.RESULT_OK, null)
        }
    }
}
