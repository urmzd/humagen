package com.withhumagen.core

import java.net.URI
import java.net.URLDecoder
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Base64

/**
 * One sign-in, from the page it opens to the code it is answered with. The
 * server signs the person in itself and opens the app at `humagen://signed-in`.
 * Another app may claim that link, so the code is worth nothing without
 * [verifier], which never goes through the browser.
 */
class SignIn(val server: Server, val verifier: String = random(32), val state: String = random(24)) {
    enum class Problem {
        /** The person, or their provider, said no. */
        REFUSED,

        /** The provider knows them and this workspace does not take them. */
        OUTSIDER,
        UNAVAILABLE,

        /** The answer is not to this sign-in. */
        MISMATCH,
    }

    class Failed(val problem: Problem) : Exception(problem.name)

    /** The page that asks the person, and then signs them in. */
    val page: String
        get() {
            val digest = MessageDigest.getInstance("SHA-256").digest(verifier.toByteArray())
            return "${server.url}/auth/cli?challenge=${encode(digest)}&state=$state&app=1"
        }

    /** The code in the link the app was opened at. */
    fun code(link: String): String {
        val uri = runCatching { URI(link) }.getOrNull() ?: throw Failed(Problem.MISMATCH)
        val query = query(uri)
        if (uri.scheme != SCHEME || uri.host != "signed-in" || query["state"] != state) throw Failed(Problem.MISMATCH)
        query["code"]?.takeIf { it.isNotEmpty() }?.let { return it }
        throw Failed(
            when (query["error"]) {
                "refused", "unverified" -> Problem.REFUSED
                "outsider" -> Problem.OUTSIDER
                else -> Problem.UNAVAILABLE
            },
        )
    }

    companion object {
        const val SCHEME = "humagen"

        private fun random(count: Int) = encode(ByteArray(count).also { SecureRandom().nextBytes(it) })

        private fun encode(bytes: ByteArray) = Base64.getUrlEncoder().withoutPadding().encodeToString(bytes)
    }
}

internal fun query(uri: URI): Map<String, String> =
    uri.rawQuery.orEmpty().split('&').filter { '=' in it }.associate {
        URLDecoder.decode(it.substringBefore('='), Charsets.UTF_8.name()) to
            URLDecoder.decode(it.substringAfter('='), Charsets.UTF_8.name())
    }
