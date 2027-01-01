package com.withhumagen.core

import java.io.IOException
import java.net.HttpURLConnection
import java.net.URI
import java.net.URLEncoder
import java.util.Base64
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.channelFlow
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.job
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.encodeToString

/** Why the API did not do what was asked. [line] is what a person reads. */
sealed class ApiError(val line: String) : Exception(line) {
    /** The sign-in ended, or there is none. */
    class SignedOut : ApiError("Your sign-in ended. Sign in again.")

    /** The server said no, in words for a person. */
    class Refused(val status: Int, val code: String, detail: String) :
        ApiError(detail.replaceFirstChar { it.uppercase() })

    class Unreachable : ApiError("The server did not answer. Check your connection.")

    /** It answered as no Humagen server does. */
    class Unreadable : ApiError("That address answered, but not as a Humagen server.")
}

/** The routes the app uses, as one person. */
class Api(val server: Server, private val token: String?) {
    enum class SignInKind {
        /** Every request is the same person: a development server. */
        NONE,
        BROWSER,

        /** The server is from before the apps, and would not come back to one. */
        TOO_OLD,
    }

    /** How this server takes a person, asked before anything is opened. */
    suspend fun signInKind(): SignInKind = try {
        me()
        SignInKind.NONE
    } catch (_: ApiError.SignedOut) {
        // The server says here whether it can sign an app in at all.
        val answer = read<Map<String, String>>(send("GET", SignIn(server).page.removePrefix(server.url)))
        if (answer["returns"] == "app") SignInKind.BROWSER else SignInKind.TOO_OLD
    }

    @Serializable
    private data class Trade(val code: String, val code_verifier: String)

    @Serializable
    private data class Traded(val token: String)

    /** Trades a sign-in's code, once, for the token the app keeps. */
    suspend fun trade(code: String, signIn: SignIn): String =
        read<Traded>(send("POST", "/auth/cli/token", api.encodeToString(Trade(code, signIn.verifier)))).token

    suspend fun signOut() {
        send("POST", "/auth/logout", "{}")
    }

    suspend fun me(): Me = read(send("GET", "/api/v1/me"))

    suspend fun agents(): Agents = read(send("GET", "/api/v1/agents"))

    /** The person's conversations, newest first. */
    suspend fun sessions(after: String? = null): SessionPage =
        read(send("GET", "/api/v1/sessions?roots=true&mine=true" + after?.let { "&after=${part(it)}" }.orEmpty()))

    suspend fun session(id: String, before: String? = null): Session =
        read(send("GET", "/api/v1/sessions/${part(id)}" + before?.let { "?before=${part(it)}" }.orEmpty()))

    suspend fun alerts(): List<Alert> = read<AlertPage>(send("GET", "/api/v1/alerts?mine=true&state=open")).alerts

    /** What the person's own settings say to tell them now. */
    suspend fun deliveries(): List<Delivery> =
        read<DeliveryPage>(send("GET", "/api/v1/me/notifications")).notifications

    @Serializable
    private data class File(val name: String, val data: String)

    @Serializable
    private data class Post(val text: String, val fresh: Boolean? = null, val uploads: List<File>? = null)

    private fun post(text: String, fresh: Boolean?, files: List<Upload>) = api.encodeToString(
        Post(
            text,
            fresh,
            files.map { File(it.name, Base64.getEncoder().encodeToString(it.data)) }.ifEmpty { null },
        ),
    )

    /** Starts a conversation. With no agent named in the text, the workspace's entry agent answers. */
    suspend fun start(text: String, files: List<Upload> = emptyList()): Session =
        read(send("POST", "/api/v1/sessions", post(text, true, files)))

    suspend fun post(text: String, session: String, files: List<Upload> = emptyList()) {
        send("POST", "/api/v1/sessions/${part(session)}/messages", post(text, null, files))
    }

    suspend fun stop(session: String) {
        send("POST", "/api/v1/sessions/${part(session)}/stop", "{}")
    }

    suspend fun retry(run: String) {
        send("POST", "/api/v1/runs/${part(run)}/retry")
    }

    suspend fun answer(answer: Answer, question: String, run: String) {
        send("POST", "/api/v1/runs/${part(run)}/questions/${part(question)}/answer", api.encodeToString(answer))
    }

    suspend fun settleAlert(id: String) {
        send("POST", "/api/v1/alerts/${part(id)}/ack")
    }

    /**
     * A session and everything that happens in it, until the caller stops
     * collecting. A dropped stream is opened again where it left off.
     */
    fun stream(session: String): Flow<SessionUpdate> = channelFlow {
        var last: String? = null
        var wait = 1000L
        while (true) {
            try {
                val connection = open("GET", "/api/v1/sessions/${part(session)}/stream")
                connection.setRequestProperty("Accept", "text/event-stream")
                last?.let { connection.setRequestProperty("Last-Event-ID", it) }
                // The server says it is there every few seconds, so silence is a drop.
                connection.readTimeout = 60_000
                // A blocked read hears nothing of a cancelled collector. Closing it does.
                val closing = currentCoroutineContext().job.invokeOnCompletion { connection.disconnect() }
                try {
                    check(connection)
                    val parser = EventParser()
                    connection.inputStream.bufferedReader().useLines { lines ->
                        for (line in lines) {
                            currentCoroutineContext().ensureActive()
                            val event = parser.take(line) ?: continue
                            last = event.id ?: last
                            wait = 1000
                            SessionUpdate.of(event)?.let { send(it) }
                        }
                    }
                } finally {
                    closing.dispose()
                    connection.disconnect()
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiError.SignedOut) {
                throw e
            } catch (e: ApiError.Refused) {
                if (e.status < 500 && e.status != 429) throw e
            } catch (_: IOException) {
            } catch (_: SerializationException) {
            } catch (_: ApiError) {
            }
            currentCoroutineContext().ensureActive()
            send(SessionUpdate.Reconnecting)
            delay(wait)
            wait = (wait * 2).coerceAtMost(30_000)
        }
    }.flowOn(Dispatchers.IO)

    private fun part(text: String) = URLEncoder.encode(text, Charsets.UTF_8.name()).replace("+", "%20")

    private inline fun <reified T> read(text: String): T = try {
        api.decodeFromString(text)
    } catch (_: SerializationException) {
        throw ApiError.Unreadable()
    } catch (_: IllegalArgumentException) {
        throw ApiError.Unreadable()
    }

    private fun open(method: String, path: String): HttpURLConnection {
        val connection = URI(server.url + path).toURL().openConnection() as HttpURLConnection
        connection.requestMethod = method
        connection.connectTimeout = 15_000
        connection.readTimeout = 30_000
        connection.useCaches = false
        // The API makes no redirect, and a token sent on would reach another server.
        connection.instanceFollowRedirects = false
        connection.setRequestProperty("Accept", "application/json")
        token?.let { connection.setRequestProperty("Authorization", "Bearer $it") }
        return connection
    }

    private suspend fun send(method: String, path: String, body: String? = null): String =
        withContext(Dispatchers.IO) {
            try {
                val connection = open(method, path)
                try {
                    if (body != null) {
                        connection.doOutput = true
                        connection.setRequestProperty("Content-Type", "application/json")
                        connection.outputStream.use { it.write(body.toByteArray()) }
                    }
                    check(connection)
                    connection.inputStream.use { it.readBytes().decodeToString() }
                } finally {
                    connection.disconnect()
                }
            } catch (_: IOException) {
                throw ApiError.Unreachable()
            }
        }

    @Serializable
    private data class Problem(val detail: String? = null, val code: String? = null)

    private fun check(connection: HttpURLConnection) {
        val status = connection.responseCode
        if (status in 200..299) return
        if (status == 401) throw ApiError.SignedOut()
        val text = connection.errorStream?.use { it.readBytes().decodeToString() }.orEmpty()
        val problem = runCatching { api.decodeFromString<Problem>(text) }.getOrNull()
        throw problem?.detail?.let { ApiError.Refused(status, problem.code.orEmpty(), it) } ?: ApiError.Unreadable()
    }
}
