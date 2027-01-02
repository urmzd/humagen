package com.withhumagen.core

import java.io.IOException
import java.net.URLEncoder
import java.util.Base64
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.channelFlow
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.encodeToString
import okhttp3.Call
import okhttp3.Callback
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response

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

    /** A page of the person's conversations: what needs them, then the newest. */
    suspend fun sessions(after: String? = null, limit: Int = PAGE): SessionPage {
        val from = after?.let { "&after=${part(it)}" }.orEmpty()
        return read(send("GET", "/api/v1/sessions?roots=true&mine=true&limit=$limit$from"))
    }

    /**
     * The first [count] of them, and never less than a page: a list a person has
     * read further down, read again. Any of them may have moved, so none is kept
     * from the last read.
     */
    suspend fun firstSessions(count: Int): SessionPage {
        var all = sessions(limit = count.coerceIn(PAGE, MOST))
        while (all.next.isNotEmpty() && all.sessions.size < count) {
            val more = sessions(all.next, (count - all.sessions.size).coerceAtMost(MOST))
            all = SessionPage((all.sessions + more.sessions).distinctBy { it.id }, more.next)
        }
        return all
    }

    suspend fun session(id: String, before: String? = null): Session =
        read(send("GET", "/api/v1/sessions/${part(id)}" + before?.let { "?before=${part(it)}" }.orEmpty()))

    /** A file sent with a message, by its place in the message from 0. */
    suspend fun file(index: Int, message: String, session: String): ByteArray =
        bytes("GET", "/api/v1/sessions/${part(session)}/messages/${part(message)}/attachments/$index/content")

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
        while (isActive) {
            val request = request("GET", "/api/v1/sessions/${part(session)}/stream", null).newBuilder()
                .header("Accept", "text/event-stream")
            last?.let { request.header("Last-Event-ID", it) }
            val call = streaming.newCall(request.build())
            // A blocked read hears nothing of a cancelled collector. Ending the call does.
            val ending = launch {
                try {
                    awaitCancellation()
                } finally {
                    call.cancel()
                }
            }
            try {
                call.execute().use { response ->
                    check(response)
                    val parser = EventParser()
                    val source = response.body.source()
                    while (true) {
                        val event = parser.take(source.readUtf8Line() ?: break) ?: continue
                        last = event.id ?: last
                        wait = 1000
                        SessionUpdate.of(event)?.let { send(it) }
                    }
                }
            } catch (e: ApiError.SignedOut) {
                throw e
            } catch (e: ApiError.Refused) {
                if (e.status < 500 && e.status != 429) throw e
            } catch (_: IOException) {
            } catch (_: SerializationException) {
            } catch (_: ApiError) {
            } finally {
                ending.cancel()
            }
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

    private fun request(method: String, path: String, body: String?): Request = Request.Builder()
        .url(server.url + path)
        .method(method, if (method == "GET") null else body.orEmpty().toRequestBody(JSON.takeIf { body != null }))
        .header("Accept", "application/json")
        .apply { token?.let { header("Authorization", "Bearer $it") } }
        .build()

    private suspend fun send(method: String, path: String, body: String? = null): String =
        bytes(method, path, body).decodeToString()

    private suspend fun bytes(method: String, path: String, body: String? = null): ByteArray {
        try {
            val response = http.newCall(request(method, path, body)).await()
            return withContext(Dispatchers.IO) {
                response.use {
                    check(it)
                    it.body.bytes()
                }
            }
        } catch (_: IOException) {
            throw ApiError.Unreachable()
        }
    }

    @Serializable
    private data class Problem(val detail: String? = null, val code: String? = null)

    private fun check(response: Response) {
        if (response.isSuccessful) return
        if (response.code == 401) throw ApiError.SignedOut()
        val problem = runCatching { api.decodeFromString<Problem>(response.body.string()) }.getOrNull()
        throw problem?.detail?.let { ApiError.Refused(response.code, problem.code.orEmpty(), it) } ?: ApiError.Unreadable()
    }

    private companion object {
        /** How many sessions a page holds, and the most the server gives in one. */
        const val PAGE = 50
        const val MOST = 200

        val JSON = "application/json".toMediaType()

        // No cache and no cookies: the token is the whole credential. The API
        // makes no redirect, and a token sent on would reach another server.
        val http = OkHttpClient.Builder()
            .followRedirects(false)
            .followSslRedirects(false)
            .readTimeout(30, TimeUnit.SECONDS)
            .build()

        // The server says it is there every few seconds, so silence is a drop.
        val streaming = http.newBuilder().readTimeout(60, TimeUnit.SECONDS).build()
    }
}

private suspend fun Call.await(): Response = suspendCancellableCoroutine { waiting ->
    waiting.invokeOnCancellation { cancel() }
    enqueue(object : Callback {
        override fun onFailure(call: Call, e: IOException) = waiting.resumeWithException(e)
        override fun onResponse(call: Call, response: Response) = waiting.resume(response) { _, late, _ -> late.close() }
    })
}
