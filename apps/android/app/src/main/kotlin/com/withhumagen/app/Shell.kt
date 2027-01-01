package com.withhumagen.app

import android.Manifest
import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.withhumagen.core.Alert
import com.withhumagen.core.ApiError
import com.withhumagen.core.Place
import com.withhumagen.core.SessionSummary
import com.withhumagen.core.Status
import com.withhumagen.core.Words
import kotlinx.coroutines.launch

/** The places: three tabs, and a conversation over them. */
@Composable
fun Shell(model: AppModel) {
    val place = model.place
    if (place is Place.Conversation) {
        BackHandler { model.place = null }
        // Each conversation keeps its own stream and draft.
        key(place.id) { ConversationScreen(model, place.id) }
        return
    }
    BackHandler(model.tab != AppModel.Tab.HOME) { model.tab = AppModel.Tab.HOME }
    when (model.tab) {
        AppModel.Tab.HOME -> HomeScreen(model)
        AppModel.Tab.SESSIONS -> SessionsScreen(model)
        AppModel.Tab.ALERTS -> AlertsScreen(model)
    }
}

@Composable
private fun Places(model: AppModel) {
    NavigationBar(containerColor = colors.bg) {
        @Composable
        fun place(tab: AppModel.Tab, label: String, icon: Int, waiting: Int) = NavigationBarItem(
            selected = model.tab == tab,
            onClick = { model.tab = tab },
            icon = {
                BadgedBox({ if (waiting > 0) Badge { Text("$waiting") } }) { Glyph(icon, null) }
            },
            label = { Text(label) },
        )
        place(AppModel.Tab.HOME, "Home", R.drawable.ic_home, model.needs.size)
        place(AppModel.Tab.SESSIONS, "Sessions", R.drawable.ic_sessions, 0)
        place(AppModel.Tab.ALERTS, "Alerts", R.drawable.ic_bell, model.alerts?.size ?: 0)
    }
}

/** Where work starts: the box at the thumb, and over it what waits on the person. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun HomeScreen(model: AppModel) {
    var account by rememberSaveable { mutableStateOf(false) }
    Scaffold(
        containerColor = colors.bg,
        topBar = {
            TopAppBar({}, actions = { IconButton({ account = true }) { Glyph(R.drawable.ic_person, "You") } })
        },
        bottomBar = {
            Column {
                Composer(
                    model,
                    text = model.draft,
                    files = model.files,
                    onFiles = { model.files = it },
                    prompt = "Ask anything",
                ) { text, files ->
                    val api = model.api ?: return@Composer null
                    try {
                        model.place = Place.Conversation(api.start(text, files).id)
                        null
                    } catch (e: ApiError) {
                        model.fail(e)
                    }
                }
                Places(model)
            }
        },
    ) { inside ->
        Refreshed(model, inside) {
            item {
                Column(Modifier.padding(bottom = 16.dp), Arrangement.spacedBy(16.dp)) {
                    HumagenMark(36.dp)
                    Text("What should we work on?", style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.SemiBold)
                }
            }
            section("Needs you", model.needs, model)
            section("Recent", model.sessions.orEmpty().filter { !it.waitsOnYou }.take(5), model)
            if (model.sessions == null && model.problem == null) item { SkeletonRows() }
        }
    }
    if (account) ModalBottomSheet({ account = false }, containerColor = colors.bg) { Account(model) }
}

private fun androidx.compose.foundation.lazy.LazyListScope.section(title: String, sessions: List<SessionSummary>, model: AppModel) {
    if (sessions.isEmpty()) return
    item(key = title) {
        Text(
            title,
            Modifier.padding(top = 16.dp, bottom = 4.dp),
            colors.muted,
            style = MaterialTheme.typography.bodyMedium,
            fontWeight = FontWeight.SemiBold,
        )
    }
    items(sessions, key = { it.id }) { SessionRow(model, it, last = it === sessions.last()) }
}

/** A list read again by pulling it down, with why it is not up to date at its top. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun Refreshed(model: AppModel, inside: PaddingValues, content: androidx.compose.foundation.lazy.LazyListScope.() -> Unit) {
    val scope = rememberCoroutineScope()
    var pulled by remember { mutableStateOf(false) }
    fun read() = scope.launch {
        pulled = true
        model.refresh()
        pulled = false
    }
    PullToRefreshBox(pulled, { read() }, Modifier.fillMaxSize().padding(inside)) {
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp)) {
            model.problem?.let { item(key = "problem") { ProblemLine(it, Modifier.padding(bottom = 16.dp)) { read() } } }
            content()
        }
    }
}

/** A session in a list: who answers in it, what it is, and where it stands. */
@Composable
private fun SessionRow(model: AppModel, session: SessionSummary, last: Boolean) {
    Column(Modifier.fillMaxWidth().clickable { model.place = Place.Conversation(session.id) }) {
        Row(Modifier.padding(vertical = 12.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            AgentMark(model, session.agent, 32.dp, live = session.status == Status.WORKING)
            Column(Modifier.weight(1f), Arrangement.spacedBy(2.dp)) {
                Text(session.title, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    StateMark(session.status, if (session.waitsOnYou) Words.need(session) else null)
                    Text(Words.ago(session.updatedAt), color = colors.muted, style = MaterialTheme.typography.bodyMedium)
                }
            }
        }
        if (!last) HorizontalDivider()
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SessionsScreen(model: AppModel) {
    Scaffold(
        containerColor = colors.bg,
        topBar = { TopAppBar({ Text("Sessions", fontWeight = FontWeight.SemiBold) }) },
        bottomBar = { Places(model) },
    ) { inside ->
        val sessions = model.sessions
        Refreshed(model, inside) {
            if (sessions == null && model.problem == null) item { SkeletonRows() }
            if (sessions?.isEmpty() == true) item { Empty("No sessions yet", "New Session") { model.compose("") } }
            items(sessions.orEmpty(), key = { it.id }) { SessionRow(model, it, last = it === sessions?.last()) }
            if (model.next.isNotEmpty()) item { TextLink("See More") { model.loadMore() } }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AlertsScreen(model: AppModel) {
    Scaffold(
        containerColor = colors.bg,
        topBar = { TopAppBar({ Text("Alerts", fontWeight = FontWeight.SemiBold) }) },
        bottomBar = { Places(model) },
    ) { inside ->
        val alerts = model.alerts
        Refreshed(model, inside) {
            if (alerts == null && model.problem == null) item { SkeletonRows() }
            if (alerts?.isEmpty() == true) item { Empty("No alerts are open") }
            items(alerts.orEmpty(), key = { it.id }) { AlertRow(model, it, last = it === alerts?.last()) }
        }
    }
}

@Composable
private fun AlertRow(model: AppModel, alert: Alert, last: Boolean) {
    Column {
        Row(Modifier.padding(vertical = 12.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            Column(
                Modifier.weight(1f).clickable { alert.session?.let { model.place = Place.Conversation(it) } },
                Arrangement.spacedBy(2.dp),
            ) {
                Text(Words.title(alert), fontWeight = FontWeight.Medium, maxLines = 2, overflow = TextOverflow.Ellipsis)
                val detail = Words.detail(alert)
                if (detail.isNotEmpty()) {
                    Text(
                        detail,
                        color = colors.muted,
                        style = MaterialTheme.typography.bodyMedium,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            // A question is done when it is answered, in its session.
            if (!alert.asks) EdgeButton("Mark Done") { model.settle(alert) }
        }
        if (!last) HorizontalDivider()
    }
}

/** What is missing, and the one way to fill it. */
@Composable
private fun Empty(title: String, label: String? = null, action: () -> Unit = {}) {
    Column(Modifier.fillMaxWidth().padding(vertical = 96.dp), Arrangement.spacedBy(16.dp), Alignment.CenterHorizontally) {
        Text(title, style = MaterialTheme.typography.titleMedium)
        if (label != null) EdgeButton(label, onClick = action)
    }
}

/** Its words start on the edge of what is over them, and it is as tall as a finger needs. */
@Composable
fun TextLink(label: String, onClick: () -> Unit) =
    Box(Modifier.heightIn(min = 48.dp).clickable(role = Role.Button, onClick = onClick), Alignment.CenterStart) {
        Text(label, textDecoration = TextDecoration.Underline)
    }

/** The person's own settings on this device. */
@Composable
private fun Account(model: AppModel) {
    var allowed by remember { mutableStateOf(model.notifications) }
    var leaving by remember { mutableStateOf(false) }
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { allowed = model.notifications }
    Column(Modifier.padding(start = 24.dp, end = 24.dp, bottom = 32.dp)) {
        Setting("Name") { Text(model.me?.name.orEmpty(), color = colors.muted) }
        HorizontalDivider()
        Setting("Server") { Text(model.api?.server?.name.orEmpty(), color = colors.muted) }
        HorizontalDivider()
        Setting("Notifications") {
            when {
                allowed -> Text("On", color = colors.muted)
                Build.VERSION.SDK_INT >= 33 -> EdgeButton("Turn On") { ask.launch(Manifest.permission.POST_NOTIFICATIONS) }
                else -> Text("Off in system settings", color = colors.muted)
            }
        }
        HorizontalDivider()
        // It asks once, in place.
        Setting(if (leaving) "Sign out of ${model.api?.server?.name.orEmpty()}?" else "Account") {
            EdgeButton("Sign Out", filled = leaving) { if (leaving) model.signOut() else leaving = true }
        }
    }
}

@Composable
private fun Setting(name: String, value: @Composable () -> Unit) {
    Row(Modifier.fillMaxWidth().heightIn(min = 64.dp), Arrangement.SpaceBetween, Alignment.CenterVertically) {
        Text(name)
        value()
    }
}
