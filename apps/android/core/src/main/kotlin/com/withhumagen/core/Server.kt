package com.withhumagen.core

import java.net.URI
import java.net.URISyntaxException

/** The Humagen server an app talks to. */
@ConsistentCopyVisibility
data class Server private constructor(val url: String) {
    /** Why what a person typed is no server. */
    enum class Problem {
        ADDRESS,

        /** An `http` address that is not this device. A token would cross the network in the clear. */
        INSECURE,
    }

    class Invalid(val problem: Problem) : Exception(problem.name)

    /** The host, as a person reads it. */
    val name: String get() = url.substringAfter("://")

    /** Where the console shows a session. */
    fun console(session: String): String = "$url/sessions/$session"

    companion object {
        /** An emulator reaches its host's loopback at this address, and nothing else does. */
        private val LOOPBACK = setOf("localhost", "127.0.0.1", "[::1]", "10.0.2.2")

        /** Reads what a person types: `humagen.example.com`, or a whole address. */
        fun read(typed: String): Server {
            var text = typed.trim()
            if (text.isEmpty()) throw Invalid(Problem.ADDRESS)
            if ("://" !in text) {
                val place = text.substringBefore('/')
                val host = if (place.startsWith("[")) place.substringBefore(']') + "]" else place.substringBefore(':')
                text = (if (host.lowercase() in LOOPBACK) "http://" else "https://") + text
            }
            val uri = try {
                URI(text)
            } catch (_: URISyntaxException) {
                throw Invalid(Problem.ADDRESS)
            }
            val scheme = uri.scheme?.lowercase()
            val host = uri.host?.lowercase()
            if (host.isNullOrEmpty() || uri.userInfo != null || (scheme != "https" && scheme != "http")) {
                throw Invalid(Problem.ADDRESS)
            }
            if (scheme == "http" && host !in LOOPBACK) throw Invalid(Problem.INSECURE)
            return Server("$scheme://$host" + if (uri.port > 0) ":${uri.port}" else "")
        }
    }
}
