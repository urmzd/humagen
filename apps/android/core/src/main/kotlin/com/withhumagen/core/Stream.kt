package com.withhumagen.core

import java.time.Instant
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull

/** One event of a run, as the session's stream sends it. */
@Serializable
data class RunEvent(
    val type: String,
    val run: String,
    val agent: String? = null,
    /** The session the run belongs to: this one, or a child of it. */
    val session: String? = null,
    @Serializable(Time::class) val time: Instant,
    val seq: Long,
    val data: JsonElement? = null,
) {
    private fun field(name: String) = ((data as? JsonObject)?.get(name) as? JsonPrimitive)
    fun string(name: String): String? = field(name)?.takeIf { it.isString }?.contentOrNull
    fun flag(name: String): Boolean = field(name)?.booleanOrNull ?: false
}

sealed interface SessionUpdate {
    /** The session as it stands. With [reset], in place of every event before it. */
    data class Snapshot(val session: Session, val reset: Boolean) : SessionUpdate
    data class Event(val event: RunEvent) : SessionUpdate

    /** The stream dropped and is being opened again. */
    data object Reconnecting : SessionUpdate

    companion object {
        internal fun of(event: EventParser.Event): SessionUpdate? = when (event.name) {
            "session", "session-reset" ->
                Snapshot(api.decodeFromString<Session>(event.data), reset = event.name == "session-reset")
            "run" -> Event(api.decodeFromString<RunEvent>(event.data))
            else -> null
        }
    }
}

/** Server-sent events from lines. */
internal class EventParser {
    data class Event(val id: String?, val name: String, val data: String)

    private var id: String? = null
    private var name = "message"
    private val data = mutableListOf<String>()

    fun take(line: String): Event? {
        if (line.isEmpty()) {
            val event = if (data.isEmpty()) null else Event(id, name, data.joinToString("\n"))
            id = null
            name = "message"
            data.clear()
            return event
        }
        val value = line.substringAfter(':', "").removePrefix(" ")
        when (line.substringBefore(':')) {
            "id" -> id = value
            "event" -> name = value
            "data" -> data += value
        }
        return null
    }
}

/**
 * A conversation as it is read: the session the server last sent, with what
 * its runs have said since. It is a value, and [with] gives the next one.
 */
data class Transcript(
    val session: Session? = null,
    private val earlier: List<Message> = emptyList(),
    val next: String = "",
    private val live: Map<String, Live> = emptyMap(),
) {
    /** What a run that is not over has said on the stream. */
    data class Live(
        val text: String = "",
        /** The tool it is using now. */
        val tool: String? = null,
        internal val seq: Long = 0,
        /** Whose run it is, once an event of this session has said. */
        internal val agent: String? = null,
        internal val began: Instant = Instant.MIN,
        /** How its own last event says it ended. */
        internal val ended: Status? = null,
    )

    private val settled: List<Message> get() = earlier + session?.messages.orEmpty()

    /** Runs the server has told of by what they do and not yet in a snapshot: it sends none when a run starts. */
    private val begun: List<Message>
        get() {
            val here = settled.mapNotNull { it.run?.id }.toSet()
            return live.filter { (id, run) -> id !in here && run.agent != null }.entries
                .sortedWith(compareBy({ it.value.began }, { it.key }))
                .map { (id, run) ->
                    Message(
                        id = id,
                        author = Message.Author("agent", run.agent.orEmpty()),
                        word = (run.ended ?: Status.WORKING).name,
                        at = run.began,
                        run = Run(id, run.agent.orEmpty(), "running"),
                    )
                }
        }

    val messages: List<Message>
        get() = settled.map { message ->
            val ended = if (message.status == Status.WORKING) live(message)?.ended else null
            if (ended == null) message else message.copy(word = ended.name)
        } + begun

    /**
     * Where the conversation stands. The server reads a session and its turns
     * one after the other, so for a moment it can call a session done whose
     * last turn still works. What a turn says of itself comes first.
     */
    val status: Status? get() = if (messages.any { it.status == Status.WORKING }) Status.WORKING else session?.status

    /** Something is working that a person may stop. */
    val working: Boolean get() = status == Status.WORKING

    fun live(message: Message): Live? = message.run?.let { live[it.id] }

    /** The words of a message, as they stand. */
    fun text(message: Message): String = message.text.ifEmpty { live(message)?.text.orEmpty() }

    fun with(update: SessionUpdate): Transcript = when (update) {
        is SessionUpdate.Snapshot -> settle(update.session, update.reset)
        is SessionUpdate.Event -> take(update.event)
        SessionUpdate.Reconnecting -> this
    }

    /** Puts an earlier page before what is here. */
    fun before(page: Session): Transcript {
        val here = messages.map { it.id }.toSet()
        return copy(earlier = page.messages.filter { it.id !in here } + earlier, next = page.next)
    }

    private fun settle(new: Session, reset: Boolean): Transcript {
        // A longer conversation pushes its first turns out of the newest page.
        // They are kept, so nothing a person was reading goes away.
        val here = (new.messages + earlier).map { it.id }.toSet()
        val over = new.messages.filter { it.status.over }.mapNotNull { it.run?.id }.toSet()
        return copy(
            session = new,
            earlier = earlier + session?.messages.orEmpty().filter { it.id !in here },
            next = if (session == null) new.next else next,
            live = if (reset) emptyMap() else live - over,
        )
    }

    private fun take(event: RunEvent): Transcript {
        // The ledger says when a run is over. A stream opened late tells an
        // ended run's events again, and they say nothing new.
        if (settled.any { it.run?.id == event.run && it.status.over }) return this
        val run = live[event.run] ?: Live()
        if (event.seq <= run.seq) return this
        val ours = run.agent == null && event.session == session?.id
        val terminal = event.flag("terminal")
        val known = run.copy(
            seq = event.seq,
            agent = if (ours) event.agent else run.agent,
            began = if (ours) event.time else run.began,
            ended = when (event.type) {
                "run.completed.v1" -> Status.DONE
                "run.stopped.v1" -> Status.STOPPED
                "run.failed.v1" -> if (terminal) Status.FAILED else null
                else -> null
            },
        )
        val now = when (event.type) {
            "run.accepted.v1" -> known.copy(text = "", tool = null)
            "run.delta.text.v1" -> known.copy(text = known.text + event.string("text").orEmpty(), tool = null)
            "run.delta.tool.call.v1" -> known.copy(tool = event.string("name"))
            "run.delta.tool.done.v1", "run.parked.v1" -> known.copy(tool = null)
            "run.completed.v1" -> known.copy(text = event.string("text") ?: known.text, tool = null)
            // The next try starts its answer over.
            "run.failed.v1" -> known.copy(text = if (terminal) known.text else "", tool = null)
            else -> known
        }
        return copy(live = live + (event.run to now))
    }
}
