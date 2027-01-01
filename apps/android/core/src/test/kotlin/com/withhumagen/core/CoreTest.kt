package com.withhumagen.core

import com.sun.net.httpserver.HttpServer
import java.io.File
import java.net.InetSocketAddress
import java.time.Instant
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** What a server answered, as scripts/native/record.mjs recorded it. */
private fun fixture(name: String) = File(System.getProperty("fixtures"), name).readText()

private inline fun <reified T> read(name: String): T = api.decodeFromString(fixture(name))

private fun updates(): List<SessionUpdate> {
    val parser = EventParser()
    return fixture("stream.txt").lines().mapNotNull { parser.take(it) }.mapNotNull { SessionUpdate.of(it) }
}

class ServerTest {
    @Test
    fun `reads an address`() {
        mapOf(
            "humagen.example.com" to "https://humagen.example.com",
            " https://Humagen.example.com/sessions/s_1 " to "https://humagen.example.com",
            "localhost:8080" to "http://localhost:8080",
            "10.0.2.2:8181" to "http://10.0.2.2:8181",
            "http://[::1]:8080" to "http://[::1]:8080",
        ).forEach { (typed, url) -> assertEquals(url, Server.read(typed).url) }
    }

    @Test
    fun `refuses a token in the clear`() {
        for (typed in listOf("http://humagen.example.com", "http://127.0.0.1.evil.example")) {
            assertEquals(Server.Problem.INSECURE, assertFailsWith<Server.Invalid> { Server.read(typed) }.problem)
        }
    }

    @Test
    fun `refuses what is no server`() {
        for (typed in listOf("", "ftp://humagen.example.com", "https://", "https://me:pw@humagen.example.com", "a b")) {
            assertEquals(Server.Problem.ADDRESS, assertFailsWith<Server.Invalid> { Server.read(typed) }.problem)
        }
    }
}

class SignInTest {
    private val signIn = SignIn(
        Server.read("humagen.example.com"),
        verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk",
        state = "a-state-the-app-made",
    )

    @Test
    fun `asks with a digest of its secret`() {
        // The pair RFC 7636 gives as its example.
        assertTrue("challenge=E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" in signIn.page)
        assertTrue("app=1" in signIn.page)
        assertFalse(signIn.verifier in signIn.page)
    }

    @Test
    fun `takes only the answer to itself`() {
        fun problem(link: String) = assertFailsWith<SignIn.Failed> { signIn.code(link) }.problem
        assertEquals("abc", signIn.code("humagen://signed-in?code=abc&state=a-state-the-app-made"))
        assertEquals(SignIn.Problem.MISMATCH, problem("humagen://signed-in?code=abc&state=another"))
        assertEquals(SignIn.Problem.MISMATCH, problem("https://signed-in?code=abc&state=a-state-the-app-made"))
        assertEquals(SignIn.Problem.REFUSED, problem("humagen://signed-in?error=refused&state=a-state-the-app-made"))
    }

    @Test
    fun `makes a secret the server takes`() {
        val made = SignIn(signIn.server)
        assertTrue(Regex("[A-Za-z0-9_-]{16,128}").matches(made.state))
        assertEquals(43, made.verifier.length)
        assertNotEquals(made.verifier, SignIn(signIn.server).verifier)
    }
}

class AnswerTest {
    @Test
    fun `reads what the server answers`() {
        val me = read<Me>("me.json")
        assertEquals("Developer", me.name)
        assertTrue(me.may("alerts:read") && !me.may("nothing:read"))
        assertFalse(api.decodeFromString<Me>("""{"principal":{"subject":"a","tenant":"t"},"permissions":null}""").may("alerts:read"))
        val page = read<SessionPage>("sessions.json")
        assertEquals(setOf(Status.DONE, Status.FAILED, Status.WAITING), page.sessions.map { it.status }.toSet())
        assertEquals(listOf("writer"), page.sessions.filter { it.waitsOnYou }.map { it.agent })
        val alerts = read<AlertPage>("alerts.json").alerts
        assertEquals(
            setOf("Annual prices are missing", "Helper failed", "Writer wants to write a file"),
            alerts.map { Words.title(it) }.toSet(),
        )
        assertEquals(1, alerts.count { it.asks })
        assertTrue(read<DeliveryPage>("notifications.json").notifications.isNotEmpty())
        assertEquals(120.0, read<Agents>("agents.json").hues["writer"])
    }

    @Test
    fun `asks a person in words`() {
        val message = read<Session>("session-waiting.json").messages.last()
        val run = message.run!!
        val question = run.open.single()
        assertEquals(true, message.ask?.yours)
        assertEquals("Writer wants to write a file", Words.ask(question, run.agent))
        // The path is read first.
        assertEquals(listOf("path", "content"), question.tool!!.fields.map { it.first })
    }

    @Test
    fun `says a failure in its last words`() {
        val run = read<Session>("session-failed.json").messages.last().run!!
        assertEquals("The model refused this request.", Words.failure(run.error))
        assertEquals("It did not finish.", Words.failure(null))
        assertEquals("Timed out.", Words.failure("timed out"))
    }

    @Test
    fun `says a color as the console does`() = assertEquals(0xB02B27, Words.color(27.0, dark = false))

    @Test
    fun `says how long ago`() {
        val now = Instant.parse("2027-01-02T00:00:00Z")
        assertEquals(
            listOf("now", "5m", "3h", "2d"),
            listOf(20L, 300, 10_800, 172_800).map { Words.ago(now.minusSeconds(it), now) },
        )
    }
}

/** A list read further down, against a server that pages as Humagen's does. */
class SessionListTest {
    private val order = (300 downTo 1).map { "s$it" }.toMutableList()
    private val asked = mutableListOf<Int>()

    private fun served(test: suspend (Api) -> Unit) {
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/api/v1/sessions") { call ->
            val query = call.requestURI.query.split("&").associate { it.substringBefore("=") to it.substringAfter("=") }
            val limit = query.getValue("limit").toInt().also { asked += it }
            val page = order.drop(query["after"]?.let { order.indexOf(it) + 1 } ?: 0).take(limit)
            val rows = page.joinToString(",") {
                """{"id":"$it","agent":"a","title":"","status":"done","updated_at":"2026-12-31T00:00:00Z",""" +
                    """"conversation":{}}"""
            }
            val next = page.last().takeIf { it != order.last() }.orEmpty()
            val answer = """{"sessions":[$rows],"next":"$next"}""".toByteArray()
            call.sendResponseHeaders(if (limit in 1..200) 200 else 400, answer.size.toLong())
            call.responseBody.use { it.write(answer) }
        }
        server.start()
        try {
            runBlocking { test(Api(Server.read("127.0.0.1:${server.address.port}"), token = null)) }
        } finally {
            server.stop(0)
        }
    }

    @Test
    fun `loses no session when others move above it`() = served { api ->
        assertEquals(order.take(50), api.firstSessions(0).sessions.map { it.id })
        // One is started, one waits on the person, and one is gone.
        order.add(0, "new")
        order.add(0, order.removeAt(90))
        order.remove("s290")
        val page = api.firstSessions(100)
        assertEquals(order.take(100), page.sessions.map { it.id })
        assertEquals(order.drop(100).take(50), api.sessions(page.next).sessions.map { it.id })
    }

    @Test
    fun `reads a long list in as few pages as the server allows`() = served { api ->
        val page = api.firstSessions(250)
        assertEquals(order.take(250), page.sessions.map { it.id })
        assertEquals(listOf(200, 50), asked)
        assertEquals(order, api.firstSessions(900).sessions.map { it.id })
        assertEquals("", api.firstSessions(900).next)
    }
}

class TranscriptTest {
    private fun event(seq: Long, type: String, run: String = "r1", session: String = "s", data: Map<String, String> = emptyMap()) =
        SessionUpdate.Event(
            RunEvent(type, run, "writer", session, Instant.now(), seq, buildJsonObject { data.forEach { (k, v) -> put(k, v) } }),
        )

    private val working = Transcript().with(snapshot("working"))

    private fun snapshot(status: String) =
        SessionUpdate.Snapshot(
            api.decodeFromString(
                """{"id":"s","agent":"helper","title":"t","status":"$status","messages":[{"id":"r1",
                "author":{"kind":"agent","name":"helper"},"status":"working","parts":[{"type":"text"}],
                "at":"2027-01-01T00:00:00Z","run":{"id":"r1","agent":"helper","status":"running"}}]}""",
            ),
            reset = false,
        )

    /** The server reads a session and its turns one after the other. */
    @Test
    fun `works until its last turn is over`() {
        val torn = Transcript().with(snapshot("done"))
        assertEquals(Status.WORKING, torn.status)
        val over = torn.with(event(9, "run.completed.v1", data = mapOf("text" to "All done")))
        assertEquals(Status.DONE, over.status)
        assertEquals(listOf("All done"), over.messages.map { over.text(it) })
    }

    @Test
    fun `folds a recorded answer`() {
        val whole = "Dana approved the last draft this morning."
        val said = updates().runningFold(Transcript()) { transcript, update -> transcript.with(update) }
            .mapNotNull { transcript -> transcript.messages.lastOrNull()?.takeIf { it.isAgent }?.let { transcript.text(it) } }
        assertEquals(whole, said.last())
        assertTrue(said.toSet().size > 2, "the answer must grow as it is said")
        assertTrue(said.all { whole.startsWith(it) })
    }

    @Test
    fun `counts no event twice`() {
        val once = updates().fold(Transcript()) { transcript, update -> transcript.with(update) }
        assertEquals(once, updates().fold(Transcript()) { transcript, update -> transcript.with(update).with(update) })
    }

    @Test
    fun `starts over when a try fails`() {
        var now = working.with(event(1, "run.delta.text.v1", data = mapOf("text" to "Half an")))
            .with(event(2, "run.failed.v1", data = mapOf("error" to "dropped")))
            .with(event(3, "run.delta.tool.call.v1", data = mapOf("name" to "web_search")))
        assertEquals("web_search", now.live(now.messages[0])?.tool)
        now = now.with(event(4, "run.delta.text.v1", data = mapOf("text" to "A whole answer")))
        assertEquals("A whole answer", now.text(now.messages[0]))
        assertNull(now.live(now.messages[0])?.tool)
    }

    /** The server sends no snapshot when a run starts, only what the run does. */
    @Test
    fun `shows a run before a snapshot has it`() {
        val said = mapOf("text" to "On it")
        val now = working.with(event(1, "run.delta.text.v1", run = "r2", data = said))
        assertEquals(listOf("r1", "r2"), now.messages.map { it.id })
        assertEquals("On it", now.text(now.messages.last()))
        // A child session's run is read there.
        assertEquals(now.messages, now.with(event(1, "run.delta.text.v1", run = "r3", session = "child", data = said)).messages)
    }
}

class EventParserTest {
    @Test
    fun `reads events and passes over the rest`() {
        val parser = EventParser()
        val events = ": keep-alive\n\nid: 7\nevent: run\ndata: {\"a\":\ndata: 1}\n\ndata: é\n\ndata: unfinished".lines()
            .mapNotNull { parser.take(it) }
        assertEquals(listOf("{\"a\":\n1}", "é"), events.map { it.data })
        assertEquals(listOf("run", "message"), events.map { it.name })
        assertEquals("7", events.first().id)
    }
}

class PlaceTest {
    @Test
    fun `opens only its own places`() {
        assertEquals(Place.Conversation("s_12ab"), Place.of("humagen://session/s_12ab"))
        assertEquals(Place.New("Write & send 50%"), Place.of("humagen://new?text=Write%20%26%20send%2050%25"))
        assertEquals(Place.Alerts, Place.of("humagen://alerts"))
        for (link in listOf("humagen://session/a%2Fb", "humagen://signed-in?code=x", "https://session/s_1", "not a link")) {
            assertNull(Place.of(link), link)
        }
    }
}

class MarkdownTest {
    @Test
    fun `reads an answer's blocks`() {
        val text = """
            ## Left to do

            The launch is **on track**.
            Two lines are one paragraph.

            1. First
               goes on
            - Second
              - Nested

            > Quoted

            | Page | State |
            |------|:-----:|
            | Pricing | Draft |

            ---
            ```sh
            make release

            # not a heading
            ```
        """.trimIndent()
        assertEquals(
            listOf(
                Markdown.Block.Heading(2, "Left to do"),
                Markdown.Block.Paragraph("The launch is **on track**.\nTwo lines are one paragraph."),
                Markdown.Block.Item("1.", 0, "First\ngoes on"),
                Markdown.Block.Item("•", 0, "Second"),
                Markdown.Block.Item("•", 1, "Nested"),
                Markdown.Block.Quote("Quoted"),
                Markdown.Block.Table(listOf(listOf("Page", "State"), listOf("Pricing", "Draft"))),
                Markdown.Block.Rule,
                Markdown.Block.Code("make release\n\n# not a heading"),
            ),
            Markdown.blocks(text),
        )
    }

    @Test
    fun `reads the marks inside a line`() {
        assertEquals(
            listOf(
                Markdown.Span("Run "),
                Markdown.Span("make release", code = true),
                Markdown.Span(" once "),
                Markdown.Span("Dana", bold = true),
                Markdown.Span(" says "),
                Markdown.Span("so", italic = true),
                Markdown.Span(", see "),
                Markdown.Span("the page", link = "https://example.com/a_b"),
                Markdown.Span("."),
            ),
            Markdown.spans("Run `make release` once **Dana** says *so*, see [the page](https://example.com/a_b)."),
        )
        // Names with underscores, and a mark still being written, are read as they are.
        assertEquals(listOf(Markdown.Span("file_write_all is **not do")), Markdown.spans("file_write_all is **not do"))
    }
}
