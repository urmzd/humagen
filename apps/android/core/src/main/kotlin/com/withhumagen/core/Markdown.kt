package com.withhumagen.core

/** An answer's Markdown as blocks, each drawn by one composable, and the marks inside a line. */
object Markdown {
    sealed interface Block {
        data class Heading(val level: Int, val text: String) : Block
        data class Paragraph(val text: String) : Block

        /** `mark` is `•` or the item's number, and `depth` how far it is nested. */
        data class Item(val mark: String, val depth: Int, val text: String) : Block
        data class Code(val text: String) : Block
        data class Quote(val text: String) : Block
        data class Table(val rows: List<List<String>>) : Block
        data object Rule : Block
    }

    /** Words with one look. */
    data class Span(
        val text: String,
        val bold: Boolean = false,
        val italic: Boolean = false,
        val code: Boolean = false,
        val link: String? = null,
    )

    private val HEADING = Regex("(#{1,6})\\s+(.*?)\\s*#*")
    private val RULE = Regex("-{3,}|\\*{3,}|_{3,}")
    private val ITEM = Regex("([-*+]|\\d{1,4}[.)])\\s+(.*)")
    private val DIVIDER = Regex("\\|[|:\\- ]*-[|:\\- ]*")

    fun blocks(text: String): List<Block> {
        val out = mutableListOf<Block>()
        val words = mutableListOf<String>()
        fun flush() {
            if (words.isNotEmpty()) out += Block.Paragraph(words.joinToString("\n"))
            words.clear()
        }
        val lines = ArrayDeque(text.replace("\r\n", "\n").split("\n"))
        while (lines.isNotEmpty()) {
            val line = lines.removeFirst()
            val bare = line.trim()
            val last = out.lastOrNull()
            val heading = HEADING.matchEntire(bare)
            val item = ITEM.matchEntire(bare)
            when {
                bare.startsWith("```") || bare.startsWith("~~~") -> {
                    flush()
                    val fence = bare.take(3)
                    val code = mutableListOf<String>()
                    // A fence still being written runs to the end.
                    while (lines.isNotEmpty()) {
                        val next = lines.removeFirst()
                        if (next.trim().startsWith(fence)) break
                        code += next
                    }
                    out += Block.Code(code.joinToString("\n"))
                }
                bare.isEmpty() -> flush()
                heading != null -> {
                    flush()
                    out += Block.Heading(heading.groupValues[1].length, heading.groupValues[2])
                }
                RULE.matches(bare) -> {
                    flush()
                    out += Block.Rule
                }
                item != null -> {
                    flush()
                    val indent = line.takeWhile { it == ' ' || it == '\t' }.fold(0) { sum, char -> sum + if (char == '\t') 4 else 1 }
                    val mark = item.groupValues[1]
                    val shown = if (mark[0].isDigit()) mark.dropLast(1) + "." else "•"
                    out += Block.Item(shown, (indent / 2).coerceAtMost(4), item.groupValues[2])
                }
                bare.startsWith(">") -> {
                    flush()
                    val said = bare.trimStart('>').trim()
                    if (last is Block.Quote) out[out.lastIndex] = Block.Quote("${last.text}\n$said") else out += Block.Quote(said)
                }
                bare.startsWith("|") && lines.firstOrNull()?.trim()?.let { DIVIDER.matches(it) } == true -> {
                    flush()
                    lines.removeFirst()
                    val rows = mutableListOf(cells(bare))
                    while (lines.firstOrNull()?.trim()?.startsWith("|") == true) rows += cells(lines.removeFirst())
                    out += Block.Table(rows)
                }
                // A list item that goes on over a second line.
                last is Block.Item && words.isEmpty() && line.startsWith(" ") ->
                    out[out.lastIndex] = last.copy(text = "${last.text}\n$bare")
                else -> words += bare
            }
        }
        flush()
        return out
    }

    private fun cells(line: String) = line.trim().trim('|').split("|").map { it.trim() }

    private val INLINE = Regex(
        "`([^`]+)`|\\*\\*(.+?)\\*\\*|__(.+?)__|(?<!\\w)[*_](\\S(?:.*?\\S)?)[*_](?!\\w)|\\[([^\\]]+)]\\((https?://[^)\\s]+)\\)|(https?://[^\\s<>)]+[^\\s<>).,;:!?])",
    )

    /** A line's words by how they look. A mark still being written is read as it is. */
    fun spans(text: String): List<Span> {
        val out = mutableListOf<Span>()
        var at = 0
        for (match in INLINE.findAll(text)) {
            if (match.range.first > at) out += Span(text.substring(at, match.range.first))
            val (code, bold, strong, italic, label, link, bare) = match.destructured
            out += when {
                code.isNotEmpty() -> Span(code, code = true)
                bold.isNotEmpty() -> Span(bold, bold = true)
                strong.isNotEmpty() -> Span(strong, bold = true)
                italic.isNotEmpty() -> Span(italic, italic = true)
                label.isNotEmpty() -> Span(label, link = link)
                else -> Span(bare, link = bare)
            }
            at = match.range.last + 1
        }
        if (at < text.length) out += Span(text.substring(at))
        return out
    }
}
