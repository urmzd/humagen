package com.withhumagen.app

import android.app.Application
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.withhumagen.core.Agents
import com.withhumagen.core.Alert
import com.withhumagen.core.Api
import com.withhumagen.core.ApiError
import com.withhumagen.core.Me
import com.withhumagen.core.Place
import com.withhumagen.core.Server
import com.withhumagen.core.SessionSummary
import com.withhumagen.core.SignIn
import com.withhumagen.core.Upload
import com.withhumagen.core.Words
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** What the app knows: the server, the person, and what waits on them. */
class AppModel(application: Application) : AndroidViewModel(application) {
    private val app = application as HumagenApp
    private val keep = app.keep

    /** The person's way in. Nothing is the connect screen. */
    var api by mutableStateOf(if (keep.server != null) keep.api() else null)
        private set
    var me by mutableStateOf<Me?>(null)
        private set
    var agents by mutableStateOf<Agents?>(null)
        private set
    var sessions by mutableStateOf<List<SessionSummary>?>(null)
        private set
    var next by mutableStateOf("")
        private set
    var alerts by mutableStateOf<List<Alert>?>(null)
        private set

    /** Why the lists are not up to date, in words. */
    var problem by mutableStateOf<String?>(null)
        private set

    /** Where the app is. Nothing is a tab. */
    var place by mutableStateOf<Place?>(null)
    var tab by mutableStateOf(Tab.HOME)
    val draft = TextFieldState()
    var files by mutableStateOf(emptyList<Upload>())

    enum class Tab { HOME, SESSIONS, ALERTS }

    val needs: List<SessionSummary> get() = sessions.orEmpty().filter { it.waitsOnYou }

    // Connecting

    /** The server a person is asked to sign in to, once it was found. */
    var signingIn by mutableStateOf(keep.signIn?.server)
        private set
    var connectProblem by mutableStateOf<String?>(null)
        private set
    var busy by mutableStateOf(false)
        private set
    val lastServer: String get() = keep.server?.url.orEmpty()

    fun find(typed: String) = connecting {
        val server = Server.read(typed)
        when (Api(server, null).signInKind()) {
            Api.SignInKind.NONE -> begin(server, null)
            Api.SignInKind.BROWSER -> signingIn = server
            Api.SignInKind.TOO_OLD ->
                connectProblem = "Update your Humagen server first. This version cannot sign the app in."
        }
    }

    /** The page a sign-in opens in the person's browser. */
    fun startSignIn(server: Server): String {
        connectProblem = null
        return SignIn(server).also { keep.signIn = it }.page
    }

    fun back() {
        signingIn = null
        connectProblem = null
        keep.signIn = null
    }

    private fun finishSignIn(link: String) = connecting {
        val signIn = keep.signIn ?: return@connecting
        val code = signIn.code(link)
        begin(signIn.server, Api(signIn.server, null).trade(code, signIn))
    }

    private fun connecting(work: suspend () -> Unit) {
        if (busy) return
        busy = true
        connectProblem = null
        viewModelScope.launch {
            try {
                work()
            } catch (e: Server.Invalid) {
                connectProblem = when (e.problem) {
                    Server.Problem.ADDRESS -> "That is not an address."
                    Server.Problem.INSECURE -> "Only this device's own server can be reached without https."
                }
            } catch (e: SignIn.Failed) {
                connectProblem = when (e.problem) {
                    SignIn.Problem.REFUSED -> "You were not signed in."
                    SignIn.Problem.OUTSIDER -> "That account is not in this workspace."
                    SignIn.Problem.UNAVAILABLE, SignIn.Problem.MISMATCH -> "Sign-in did not finish. Try again."
                }
            } catch (e: ApiError) {
                connectProblem = e.line
            } finally {
                busy = false
            }
        }
    }

    private suspend fun begin(server: Server, token: String?) {
        keep.connect(server, token)
        signingIn = null
        api = keep.api()
        refresh()
    }

    fun signOut() {
        val leaving = api
        viewModelScope.launch {
            try {
                leaving?.signOut()
            } catch (_: ApiError) {
                // The server ends the sign-in by itself within a day. This device forgets it now.
            }
            leave()
            keep.forget()
        }
    }

    private fun leave() {
        app.notifier.clear()
        keep.signedOut()
        api = null
        me = null
        agents = null
        sessions = null
        alerts = null
        next = ""
        problem = null
        place = null
        draft.clearText()
        files = emptyList()
    }

    /** Says what went wrong, and asks the person to sign in when that is it. */
    fun fail(error: ApiError): String {
        if (error is ApiError.SignedOut) {
            leave()
            connectProblem = error.line
        }
        return error.line
    }

    // Reading

    /** Keeps the lists current while the app is in front. */
    suspend fun follow() {
        while (true) {
            refresh()
            delay(10_000)
        }
    }

    suspend fun refresh() {
        val api = api ?: return
        try {
            val who = me ?: api.me().also { me = it }
            // A read a person's role does not allow is left out, so it stops no other.
            if (agents == null && who.may("agents:read")) agents = api.agents()
            val page = api.sessions()
            val waiting = if (who.may("alerts:read")) api.alerts() else emptyList()
            val updates = api.deliveries()
            if (this.api !== api) return
            // Pages a person asked for stay under the newest one.
            val fresh = page.sessions.map { it.id }.toSet()
            val older = sessions.orEmpty().drop(page.sessions.size).filter { it.id !in fresh }
            if (older.isEmpty()) next = page.next
            sessions = page.sessions + older
            // A question already under "Needs you" is not said again as an alert.
            val asked = needs.map { it.id }.toSet()
            alerts = waiting.filter { it.session != null && it.priority != "low" && !(it.asks && it.session in asked) }
            problem = null
            app.notifier.show(updates, quiet = true)
        } catch (e: ApiError) {
            problem = fail(e)
        }
    }

    fun loadMore() = acting { api ->
        val page = api.sessions(next)
        val here = sessions.orEmpty().map { it.id }.toSet()
        sessions = sessions.orEmpty() + page.sessions.filter { it.id !in here }
        next = page.next
    }

    fun settle(alert: Alert) = acting { api ->
        api.settleAlert(alert.id)
        alerts = alerts?.filter { it.id != alert.id }
    }

    private fun acting(work: suspend (Api) -> Unit) {
        val api = api ?: return
        viewModelScope.launch {
            try {
                work(api)
            } catch (e: ApiError) {
                problem = fail(e)
            }
        }
    }

    // Going places

    fun open(link: String) {
        if (link.startsWith("${SignIn.SCHEME}://signed-in")) return finishSignIn(link)
        when (val to = Place.of(link)) {
            is Place.New -> compose(to.text)
            Place.Alerts -> {
                place = null
                tab = Tab.ALERTS
            }
            is Place.Conversation -> place = to
            null -> Unit
        }
    }

    /** Starts a message with what was shared to the app. */
    fun compose(text: String, with: List<Upload> = emptyList()) {
        place = null
        tab = Tab.HOME
        draft.setTextAndPlaceCursorAtEnd(text)
        files = with
    }

    // Agents

    fun hue(agent: String): Double = agents?.hues?.get(agent) ?: Words.hue(agent)
    fun character(agent: String): String =
        agents?.looks?.get(agent)?.character?.takeIf { it.isNotEmpty() } ?: Words.character(agent)
    fun name(agent: String): String =
        agents?.looks?.get(agent)?.displayName?.takeIf { it.isNotEmpty() } ?: Words.name(agent)

    val notifications: Boolean get() = app.notifier.allowed
}
