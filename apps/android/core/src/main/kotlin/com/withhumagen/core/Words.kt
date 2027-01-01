package com.withhumagen.core

import java.net.URI
import java.time.Duration
import java.time.Instant
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.pow
import kotlin.math.roundToInt
import kotlin.math.sin

/** What the apps say of what the API names. The words are the console's (packages/components/src/copy.ts). */
object Words {
    /** A handle as a person reads it: `release-notes` is `Release Notes`. */
    fun name(handle: String): String =
        handle.split('-', '_', ' ').filter { it.isNotEmpty() }
            .joinToString(" ") { part -> part.replaceFirstChar { it.uppercase() } }

    /** What an alert says. The server names agents and tools by their handles. */
    fun title(alert: Alert): String =
        ASKED.matchEntire(alert.title)?.destructured?.let { (agent, tool) -> wants(name(agent), tool) }
            ?: sentence(alert.title)

    /** The line under it. */
    fun detail(alert: Alert): String = if (alert.kind == "run_failed") failure(alert.body) else alert.body.orEmpty()

    private val ASKED = Regex("(\\S+) wants to run (\\S+)")

    private fun sentence(text: String) = text.replaceFirstChar { it.uppercase() }

    /** What a tool is doing, while it does it. */
    fun doing(tool: String): String = when (tool) {
        "file_read", "file_list" -> "Reading files"
        "file_write" -> "Writing a file"
        "shell" -> "Running a command"
        "web_search" -> "Searching the web"
        "web_fetch" -> "Reading a web page"
        "corpus_search" -> "Searching knowledge bases"
        else -> "Using ${name(tool)}"
    }

    /** What a person is asked to allow. */
    fun ask(question: Question, agent: String): String {
        val tool = question.tool
        if (question.kind != "approval" || tool == null) return question.prompt
        return wants(name(agent), tool.name)
    }

    private fun wants(who: String, tool: String) = when (tool) {
        "file_write" -> "$who wants to write a file"
        "shell" -> "$who wants to run a command"
        "web_fetch" -> "$who wants to read a web page"
        else -> "$who wants to use ${name(tool)}"
    }

    /**
     * Why a run failed, in the last words of its error: what wraps them says
     * which part of the server passed it on.
     */
    fun failure(error: String?): String {
        val line = error.orEmpty().lines().lastOrNull { it.isNotBlank() } ?: return "It did not finish."
        val inner = line.substringAfterLast(": ").trim().take(201)
        if (inner.isEmpty()) return "It did not finish."
        val said = sentence(inner)
        return if (said.last() in ".!?") said else "$said."
    }

    fun status(status: Status): String = when (status) {
        Status.WORKING -> "Working"
        Status.WAITING -> "Waiting"
        Status.DONE -> "Done"
        Status.FAILED -> "Failed"
        Status.STOPPED -> "Stopped"
        Status.OTHER -> ""
    }

    /** What a session waits on the person for. */
    fun need(session: SessionSummary): String =
        if (session.conversation.waitingKind == "approval") "Needs approval" else "Needs an answer"

    /** How long ago, as short as it goes. */
    fun ago(then: Instant, now: Instant = Instant.now()): String {
        val past = Duration.between(then, now)
        return when {
            past.toMinutes() < 1 -> "now"
            past.toHours() < 1 -> "${past.toMinutes()}m"
            past.toDays() < 1 -> "${past.toHours()}h"
            else -> "${past.toDays()}d"
        }
    }

    /** What a notification says of one update: the words a push carries (push_copy_generated.go). */
    fun update(kind: String): String = when (kind) {
        "alert" -> "An alert needs a look"
        "announcement" -> "There is a new announcement"
        "approval" -> "An approval is waiting"
        "artifact" -> "A file is ready"
        "budget" -> "A limit needs a look"
        "clarification" -> "A question is waiting"
        "failure" -> "Something failed"
        "memory" -> "A memory is waiting for review"
        "mention" -> "Someone mentioned you"
        "operation" -> "Work needs a person"
        "result" -> "A result is ready"
        "source" -> "A source needs a look"
        else -> "There is a new update"
    }

    /** A hue for an agent the server has given none, as the console picks one. */
    fun hue(agent: String): Double {
        var hash = 186
        for (char in agent) hash = (hash * 31 + char.code) % 1_000_003
        return hash % 12 * 30.0
    }

    /** The character an agent's name suggests (packages/web/src/Mascot.tsx). */
    fun character(agent: String): String {
        val name = agent.lowercase()
        fun has(vararg words: String) = words.any { it in name }
        return when {
            name == "lead" || has("orchestr") -> "spy"
            has("research", "investig", "detect") -> "detective"
            has("writ", "editor", "copy") -> "writer"
            has("engineer", "dev", "build", "ops") -> "engineer"
            has("analy", "data", "scien") -> "scientist"
            has("qa", "review", "audit", "test") -> "inspector"
            else -> "plain"
        }
    }

    /**
     * An agent's color as 0xRRGGBB: its hue at the lightness the console gives
     * an accent in each theme (packages/renderweb/src/theme.css), from OKLCH.
     */
    fun color(hue: Double, dark: Boolean): Int {
        val lightness = if (dark) 0.72 else 0.5
        val chroma = if (dark) 0.16 else 0.17
        val a = chroma * cos(hue * PI / 180)
        val b = chroma * sin(hue * PI / 180)
        val l = (lightness + 0.3963377774 * a + 0.2158037573 * b).pow(3)
        val m = (lightness - 0.1055613458 * a - 0.0638541728 * b).pow(3)
        val s = (lightness - 0.0894841775 * a - 1.2914855480 * b).pow(3)
        fun encode(x: Double): Int {
            val light = if (x <= 0.0031308) 12.92 * x else 1.055 * x.pow(1 / 2.4) - 0.055
            return (light.coerceIn(0.0, 1.0) * 255).roundToInt()
        }
        return (encode(4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s) shl 16) or
            (encode(-1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s) shl 8) or
            encode(-0.0041960863 * l - 0.7034186147 * m + 1.7076147010 * s)
    }
}

/** Where a link opens the app: `humagen://session/<id>`, `humagen://new?text=…` or `humagen://alerts`. */
sealed interface Place {
    data class Conversation(val id: String) : Place
    data class New(val text: String) : Place
    data object Alerts : Place

    companion object {
        private val ID = Regex("[A-Za-z0-9_-]{1,200}")

        fun of(link: String): Place? {
            val uri = runCatching { URI(link) }.getOrNull() ?: return null
            if (uri.scheme != SignIn.SCHEME) return null
            return when (uri.host) {
                "session" -> uri.rawPath.orEmpty().removePrefix("/").takeIf { ID.matches(it) }?.let { Conversation(it) }
                "new" -> New(query(uri)["text"].orEmpty())
                "alerts" -> Alerts
                else -> null
            }
        }
    }
}
