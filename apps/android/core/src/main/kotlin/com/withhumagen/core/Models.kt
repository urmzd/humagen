package com.withhumagen.core

import java.time.Instant
import java.time.OffsetDateTime
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.descriptors.PrimitiveKind
import kotlinx.serialization.descriptors.PrimitiveSerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull

// What the apps read of the API's answers, named as api/openapi.yaml names
// them. Each type holds only the fields a screen uses, and a word the server
// adds later never fails a whole answer.

internal val api = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
}

internal object Time : KSerializer<Instant> {
    override val descriptor = PrimitiveSerialDescriptor("Time", PrimitiveKind.STRING)
    override fun deserialize(decoder: Decoder): Instant = OffsetDateTime.parse(decoder.decodeString()).toInstant()
    override fun serialize(encoder: Encoder, value: Instant) = encoder.encodeString(value.toString())
}

@Serializable
data class Me(
    val principal: Principal,
    val handle: String? = null,
    /** Everything they may do, such as `alerts:read`. Absent is nothing at all. */
    val permissions: List<String>? = null,
) {
    @Serializable
    data class Principal(val subject: String, val tenant: String, val name: String? = null)

    fun may(permission: String): Boolean = permission in permissions.orEmpty()

    /** What to call the person. */
    val name: String get() = principal.name ?: handle ?: "You"
}

enum class Status {
    WORKING, WAITING, DONE, FAILED, STOPPED, OTHER;

    val over: Boolean get() = this == DONE || this == FAILED || this == STOPPED

    companion object {
        fun of(word: String): Status = entries.find { it.name.equals(word, ignoreCase = true) } ?: OTHER
    }
}

@Serializable
data class SessionSummary(
    val id: String,
    val agent: String,
    val title: String,
    @SerialName("status") val word: String,
    @SerialName("updated_at") @Serializable(Time::class) val updatedAt: Instant,
    val conversation: Conversation,
) {
    @Serializable
    data class Conversation(
        @SerialName("waiting_kind") val waitingKind: String? = null,
        @SerialName("waiting_on_you") val waitingOnYou: Boolean = false,
    )

    val status: Status get() = Status.of(word)
    val waitsOnYou: Boolean get() = conversation.waitingOnYou
}

@Serializable
data class SessionPage(val sessions: List<SessionSummary>, val next: String = "")

@Serializable
data class Session(
    val id: String,
    val agent: String,
    val title: String,
    @SerialName("status") val word: String,
    val messages: List<Message>,
    /** The cursor for the turns before the ones here. Empty at the start. */
    val next: String = "",
) {
    val status: Status get() = Status.of(word)
}

@Serializable
data class Message(
    val id: String,
    val author: Author,
    @SerialName("status") val word: String,
    val parts: List<Part> = emptyList(),
    @Serializable(Time::class) val at: Instant,
    val run: Run? = null,
    val ask: Ask? = null,
    val message: Posted? = null,
) {
    @Serializable
    data class Author(val kind: String, val name: String, val display: String? = null)

    @Serializable
    data class Part(val type: String, val text: String? = null)

    /** Whether the reader may answer what the run asks. */
    @Serializable
    data class Ask(val question: String, val yours: Boolean)

    /** The person's message, as they posted it. */
    @Serializable
    data class Posted(val attachments: List<Attachment> = emptyList())

    @Serializable
    data class Attachment(val name: String? = null)

    val status: Status get() = Status.of(word)
    val isAgent: Boolean get() = author.kind == "agent"
    val text: String get() = parts.filter { it.type == "text" }.mapNotNull { it.text }.joinToString("\n\n")
}

@Serializable
data class Run(
    val id: String,
    val agent: String,
    val status: String,
    val error: String? = null,
    val question: Question? = null,
    val questions: List<Question> = emptyList(),
) {
    /** Everything the run waits on a person for. */
    val open: List<Question>
        get() = if (status != "parked") emptyList() else questions.ifEmpty { listOfNotNull(question) }
}

@Serializable
data class Question(
    val id: String,
    /** `approval`, `choice`, `reply`, `delegation` or `hold`. */
    val kind: String,
    val prompt: String,
    val options: List<String> = emptyList(),
    val tool: Tool? = null,
) {
    @Serializable
    data class Tool(val name: String, val arguments: JsonObject? = null) {
        /** The arguments in words, short ones first, so a path is read before a file's content. */
        val fields: List<Pair<String, String>>
            get() = arguments.orEmpty().map { (name, value) -> name to words(value) }
                .sortedWith(compareBy({ it.second.length }, { it.first }))
    }

    val asksApproval: Boolean get() = kind == "approval" || kind == "hold" || kind == "delegation"
}

/** JSON of any shape in words. */
internal fun words(value: JsonElement): String = when (value) {
    is JsonNull -> "none"
    is JsonPrimitive -> if (value.isString) value.content else when (value.booleanOrNull) {
        true -> "yes"
        false -> "no"
        null -> value.content
    }
    is JsonArray -> value.joinToString("\n") { words(it) }
    is JsonObject -> value.entries.sortedBy { it.key }.joinToString("\n") { "${it.key}: ${words(it.value)}" }
}

@Serializable
data class Answer(val action: String, val choice: String? = null, val text: String? = null) {
    companion object {
        val APPROVE = Answer("approve")
        val DECLINE = Answer("deny")
        fun choose(choice: String) = Answer("choose", choice = choice)
        fun reply(text: String) = Answer("reply", text = text)
    }
}

@Serializable
data class Alert(
    val id: String,
    val title: String,
    val body: String? = null,
    val priority: String? = null,
    val session: String? = null,
    val kind: String,
) {
    /** It is a question of an agent's, which its session answers. */
    val asks: Boolean get() = kind == "approval" || kind == "clarification"
}

@Serializable
internal data class AlertPage(val alerts: List<Alert>)

/** Updates the person's own settings say to tell them now. */
@Serializable
data class Delivery(val id: String, val items: List<Item>) {
    @Serializable
    data class Item(val kind: String, val subject: String, val thread: String? = null)
}

@Serializable
internal data class DeliveryPage(val notifications: List<Delivery>)

@Serializable
data class Agents(
    val agents: List<Revision>,
    /** Each agent's color, as a hue from 0 to 360. */
    val hues: Map<String, Double> = emptyMap(),
    val looks: Map<String, Look> = emptyMap(),
) {
    @Serializable
    data class Revision(val spec: Spec)

    @Serializable
    data class Spec(val name: String, val description: String? = null)

    @Serializable
    data class Look(@SerialName("display_name") val displayName: String? = null, val character: String? = null)

    val names: List<String> get() = agents.map { it.spec.name }
}

/** A file sent with a message. */
class Upload(val name: String, val data: ByteArray) {
    companion object {
        /** What one message may carry in all. */
        const val LIMIT = 25 shl 20
        const val MOST = 5
    }
}
