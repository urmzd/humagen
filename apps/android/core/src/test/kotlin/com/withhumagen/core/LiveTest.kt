package com.withhumagen.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue
import kotlin.time.Duration.Companion.seconds
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.runningFold
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.jupiter.api.condition.EnabledIfEnvironmentVariable

/** The client against a real server: scripts/native/serve.mjs, named by HUMAGEN_URL. Without one these are left out. */
@EnabledIfEnvironmentVariable(named = "HUMAGEN_URL", matches = ".+")
class LiveTest {
    private val api by lazy { Api(Server.read(System.getenv("HUMAGEN_URL")), token = null) }

    private fun live(test: suspend () -> Unit) = runBlocking { withTimeout(30.seconds) { test() } }

    private suspend fun follow(session: String, until: (Transcript) -> Boolean): Transcript =
        api.stream(session).runningFold(Transcript()) { transcript, update -> transcript.with(update) }.first(until)

    @Test
    fun `asks and is answered`() = live {
        assertEquals(Api.SignInKind.NONE, api.signInKind())
        val session = api.start("@helper Did Dana see the email?")
        val done = follow(session.id) { it.status == Status.DONE }
        assertEquals("Dana approved the last draft this morning.", done.text(done.messages.last()))
        api.post("And the email after that?", session.id)
        follow(session.id) { it.status == Status.DONE && it.messages.size == 4 }
        assertTrue(api.sessions().sessions.any { it.id == session.id })
    }

    @Test
    fun `approves what an agent asks`() = live {
        val session = api.start("@writer Write the release note for version 2.5")
        val run = follow(session.id) { it.status == Status.WAITING }.messages.last().run!!
        api.answer(Answer.APPROVE, run.open.first().id, run.id)
        val done = follow(session.id) { it.status == Status.DONE }
        assertTrue("release-note.md" in done.text(done.messages.last()))
    }

    @Test
    fun `stops and retries`() = live {
        val slow = api.start("@helper Where are we with the launch? Take your time")
        follow(slow.id) { now -> now.messages.lastOrNull()?.let { it.isAgent && now.text(it).isNotEmpty() } == true }
        api.stop(slow.id)
        follow(slow.id) { it.status == Status.STOPPED }
        val failed = api.start("@helper A question that cannot be answered")
        api.retry(follow(failed.id) { it.status == Status.FAILED }.messages.last().run!!.id)
    }

    @Test
    fun `says what the server refuses`() = live {
        assertFailsWith<ApiError.Refused> { api.session("s_none") }
        assertFailsWith<ApiError.Unreachable> { Api(Server.read("127.0.0.1:9"), null).me() }
    }

    @Test
    fun `carries a file`() = live {
        val session = api.start("@helper What does the email say?", listOf(Upload("notes.txt", "Prices on Friday.".toByteArray())))
        val done = follow(session.id) { it.status == Status.DONE }
        val message = done.messages.first()
        assertEquals("notes.txt", message.message?.attachments?.first()?.name)
        assertEquals("Prices on Friday.", api.file(0, message.id, session.id).decodeToString())
    }
}
