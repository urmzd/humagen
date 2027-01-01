package com.withhumagen.app

import android.content.ClipData
import android.content.Intent
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.input.rememberTextFieldState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.platform.ClipEntry
import androidx.compose.ui.platform.LocalClipboard
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.withhumagen.core.Answer
import com.withhumagen.core.Api
import com.withhumagen.core.ApiError
import com.withhumagen.core.Message
import com.withhumagen.core.Question
import com.withhumagen.core.Run
import com.withhumagen.core.SessionUpdate
import com.withhumagen.core.Status
import com.withhumagen.core.Transcript
import com.withhumagen.core.Upload
import com.withhumagen.core.Words
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

/** One conversation on screen: what it says now, and what a person does in it. */
private class Conversation(private val id: String, private val app: AppModel, private val scope: CoroutineScope) {
    var transcript by mutableStateOf(Transcript())
        private set
    var problem by mutableStateOf<String?>(null)
        private set
    var reconnecting by mutableStateOf(false)
        private set

    /** Sent and not yet on the stream, so a message is seen the moment it is sent. */
    var sending by mutableStateOf<String?>(null)
        private set

    /** What a person is doing now, by the id it is done to, so it is done once. */
    var busy by mutableStateOf(emptySet<String>())
        private set

    val canStop: Boolean get() = transcript.working && id !in busy

    suspend fun follow() {
        val api = app.api ?: return
        try {
            api.stream(id).collect { update ->
                reconnecting = update == SessionUpdate.Reconnecting
                transcript = transcript.with(update)
                if (!reconnecting) problem = null
                if (update is SessionUpdate.Snapshot) sending = null
            }
        } catch (e: ApiError) {
            problem = app.fail(e)
        }
    }

    /** Sends a message, and says why when it was not sent. */
    suspend fun send(text: String, files: List<Upload>): String? {
        val api = app.api ?: return null
        sending = text
        return try {
            api.post(text, id, files)
            null
        } catch (e: ApiError) {
            sending = null
            app.fail(e)
        }
    }

    fun loadEarlier() = act("earlier") { transcript = transcript.before(it.session(id, transcript.next)) }
    fun stop() = act(id) { it.stop(id) }
    fun retry(run: Run) = act(run.id) { it.retry(run.id) }
    fun answer(answer: Answer, question: Question, run: Run) = act(question.id) {
        it.answer(answer, question.id, run.id)
        app.refresh()
    }

    private fun act(key: String, work: suspend (Api) -> Unit) {
        val api = app.api ?: return
        if (key in busy) return
        busy = busy + key
        scope.launch {
            try {
                work(api)
                problem = null
            } catch (e: ApiError) {
                problem = app.fail(e)
            } finally {
                busy = busy - key
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ConversationScreen(app: AppModel, id: String) {
    val scope = rememberCoroutineScope()
    val now = remember { Conversation(id, app, scope) }
    val owner = LocalLifecycleOwner.current
    LaunchedEffect(now) { owner.repeatOnLifecycle(Lifecycle.State.STARTED) { now.follow() } }
    val draft = rememberTextFieldState()
    var files by remember { mutableStateOf(emptyList<Upload>()) }
    val title = now.transcript.session?.title ?: app.sessions?.find { it.id == id }?.title.orEmpty()

    Scaffold(
        containerColor = colors.bg,
        topBar = {
            TopAppBar(
                title = {
                    Text(
                        title,
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                },
                navigationIcon = { IconButton({ app.place = null }) { Glyph(R.drawable.ic_arrow_back, "Back") } },
                actions = { app.api?.let { More(it.server.console(id)) } },
            )
        },
        bottomBar = {
            Composer(
                app,
                text = draft,
                files = files,
                onFiles = { files = it },
                prompt = "Reply",
                atFoot = true,
                stop = if (now.canStop) now::stop else null,
                send = now::send,
            )
        },
    ) { inside ->
        // It opens at its end and stays there as an answer grows, unless the
        // person has scrolled back to read.
        val list = rememberLazyListState()
        val atEnd by remember { derivedStateOf { !list.canScrollForward } }
        val last = now.transcript.messages.lastOrNull()
        val length = last?.let { now.transcript.text(it).length }
        var opened by remember { mutableStateOf(false) }
        LaunchedEffect(last?.id, length, now.sending, last?.status) {
            if (last != null && (!opened || atEnd || now.sending != null)) {
                opened = true
                // The last message, and then its end: it may be longer than the screen.
                list.scrollToItem(Int.MAX_VALUE)
                list.scrollBy(1_000_000f)
            }
        }
        LazyColumn(
            Modifier.fillMaxSize().padding(inside),
            list,
            PaddingValues(16.dp),
            verticalArrangement = Arrangement.spacedBy(24.dp),
        ) {
            if (now.transcript.next.isNotEmpty()) item(key = "earlier") { TextLink("See Earlier") { now.loadEarlier() } }
            items(now.transcript.messages, key = { it.id }) { message ->
                if (message.isAgent) {
                    AgentMessage(app, now, message, newest = message.id == last?.id)
                } else {
                    PersonMessage(message.text) {
                        message.message?.attachments.orEmpty().forEachIndexed { index, file ->
                            SentFile(app, file.name ?: "File", index, message.id, id)
                        }
                    }
                }
            }
            now.sending?.let { item(key = "sending") { Box(Modifier.alpha(0.6f)) { PersonMessage(it) } } }
            val problem = now.problem
            when {
                problem != null -> item(key = "problem") { ProblemLine(problem) }
                now.reconnecting -> item(key = "reconnecting") { Text("Reconnecting", color = colors.muted) }
            }
        }
    }
}

@Composable
private fun More(link: String) {
    var open by remember { mutableStateOf(false) }
    val browser = LocalUriHandler.current
    val context = LocalContext.current
    Box {
        IconButton({ open = true }) { Glyph(R.drawable.ic_more, "More") }
        DropdownMenu(open, { open = false }, containerColor = colors.surface) {
            DropdownMenuItem({ Text("Open in Browser") }, {
                open = false
                browser.openUri(link)
            })
            DropdownMenuItem({ Text("Share Link") }, {
                open = false
                val share = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, link)
                context.startActivity(Intent.createChooser(share, null))
            })
        }
    }
}

@Composable
private fun AgentMessage(app: AppModel, now: Conversation, message: Message, newest: Boolean) {
    val working = message.status == Status.WORKING
    val text = now.transcript.text(message)
    val live = now.transcript.live(message)
    val clipboard = LocalClipboard.current
    val scope = rememberCoroutineScope()
    Column(Modifier.fillMaxWidth(), Arrangement.spacedBy(12.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            AgentMark(app, message.author.name, live = working)
            Text(message.author.display ?: app.name(message.author.name), fontWeight = FontWeight.SemiBold)
            // What it is doing stands beside its name, so its words never move.
            if (working) Text(live?.tool?.let { Words.doing(it) } ?: "Working", color = colors.muted)
            if (message.status == Status.STOPPED) StateMark(Status.STOPPED)
        }
        if (text.isNotEmpty()) SelectionContainer { MarkdownText(text) }
        if (text.isNotEmpty() && message.status.over) {
            TextLink("Copy") { scope.launch { clipboard.setClipEntry(ClipEntry(ClipData.newPlainText("Answer", text))) } }
        }
        val run = message.run
        if (run != null) {
            for (question in run.open) QuestionCard(now, question, run, yours = message.ask?.yours == true)
            if (message.status == Status.FAILED) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    Glyph(R.drawable.ic_close, "Failed", size = 16.dp, tint = colors.bad)
                    Text(Words.failure(run.error), Modifier.weight(1f))
                    // Only the newest turn is asked again. An older one was answered since.
                    if (newest) EdgeButton("Retry", enabled = run.id !in now.busy) { now.retry(run) }
                }
            }
        }
    }
}

@Composable
private fun PersonMessage(text: String, files: @Composable () -> Unit = {}) {
    Column(Modifier.fillMaxWidth().padding(start = 48.dp), Arrangement.spacedBy(8.dp), Alignment.End) {
        Row(Modifier.horizontalScroll(rememberScrollState()), Arrangement.spacedBy(8.dp)) { files() }
        if (text.isNotEmpty()) {
            SelectionContainer(Modifier.background(colors.subtle, RoundedCornerShape(18.dp)).padding(horizontal = 14.dp, vertical = 10.dp)) {
                Text(text)
            }
        }
    }
}

/** What an agent waits on a person for. Nothing here moves. */
@Composable
private fun QuestionCard(now: Conversation, question: Question, run: Run, yours: Boolean) {
    var reply by rememberSaveable(question.id) { mutableStateOf("") }
    val free = question.id !in now.busy
    Column(
        Modifier.fillMaxWidth().border(BorderStroke(1.dp, colors.border), RoundedCornerShape(14.dp)).padding(16.dp),
        Arrangement.spacedBy(12.dp),
    ) {
        Text(Words.ask(question, run.agent), fontWeight = FontWeight.SemiBold)
        if (question.asksApproval) {
            for ((name, value) in question.tool?.fields.orEmpty()) {
                Column {
                    Text(Words.name(name), color = colors.muted, style = MaterialTheme.typography.bodyMedium)
                    Text(value.trim('\n'), fontFamily = if ('\n' in value) FontFamily.Monospace else null)
                }
            }
        }
        when {
            !yours -> StateMark(Status.WAITING)
            question.asksApproval -> Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                EdgeButton("Decline", Modifier.weight(1f), enabled = free) { now.answer(Answer.DECLINE, question, run) }
                EdgeButton("Approve", Modifier.weight(1f), filled = true, enabled = free) { now.answer(Answer.APPROVE, question, run) }
            }
            question.options.isNotEmpty() -> for (option in question.options) {
                EdgeButton(option, Modifier.fillMaxWidth(), enabled = free) { now.answer(Answer.choose(option), question, run) }
            }
            else -> {
                OutlinedTextField(reply, { reply = it }, Modifier.fillMaxWidth(), placeholder = { Text("Your answer") })
                EdgeButton("Answer", Modifier.fillMaxWidth(), filled = true, enabled = free && reply.isNotBlank()) {
                    now.answer(Answer.reply(reply), question, run)
                }
            }
        }
    }
}
