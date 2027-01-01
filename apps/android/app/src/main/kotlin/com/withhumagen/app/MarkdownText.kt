package com.withhumagen.app

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.withhumagen.core.Markdown

/** An answer, one composable for each of its blocks. */
@Composable
fun MarkdownText(text: String) {
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        for (block in Markdown.blocks(text)) {
            when (block) {
                is Markdown.Block.Heading -> Text(
                    inline(block.text),
                    Modifier.semantics { heading() },
                    style = if (block.level < 3) MaterialTheme.typography.titleLarge else MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                )
                is Markdown.Block.Paragraph -> Text(inline(block.text))
                is Markdown.Block.Item -> Row(Modifier.padding(start = (block.depth * 20).dp), Arrangement.spacedBy(8.dp)) {
                    Text(block.mark, Modifier.widthIn(min = 20.dp), colors.muted, textAlign = TextAlign.End)
                    Text(inline(block.text), Modifier.weight(1f))
                }
                is Markdown.Block.Code -> Text(
                    block.text,
                    Modifier.background(colors.subtle, RoundedCornerShape(10.dp)).horizontalScroll(rememberScrollState()).padding(12.dp),
                    style = MaterialTheme.typography.bodyMedium,
                    fontFamily = FontFamily.Monospace,
                )
                is Markdown.Block.Quote -> Row(Modifier.height(IntrinsicSize.Min)) {
                    Spacer(Modifier.width(2.dp).fillMaxHeight().background(colors.border))
                    Text(inline(block.text), Modifier.padding(start = 12.dp), colors.muted)
                }
                is Markdown.Block.Table -> Table(block.rows)
                Markdown.Block.Rule -> HorizontalDivider()
            }
        }
    }
}

/** Each column as wide as its widest cell, and the table scrolled when that is wider than the screen. */
@Composable
private fun Table(rows: List<List<String>>) {
    Row(Modifier.horizontalScroll(rememberScrollState()).height(IntrinsicSize.Min)) {
        for (column in 0 until (rows.maxOfOrNull { it.size } ?: 0)) {
            Column(Modifier.width(IntrinsicSize.Max)) {
                rows.forEachIndexed { row, cells ->
                    Text(
                        inline(cells.getOrElse(column) { "" }),
                        Modifier.padding(end = 20.dp, top = 8.dp, bottom = 8.dp),
                        maxLines = 1,
                        fontWeight = if (row == 0) FontWeight.SemiBold else null,
                    )
                    if (row < rows.lastIndex) HorizontalDivider(Modifier.fillMaxWidth())
                }
            }
        }
    }
}

@Composable
private fun inline(text: String): AnnotatedString {
    val code = SpanStyle(fontFamily = FontFamily.Monospace, background = colors.subtle)
    return buildAnnotatedString {
        for (span in Markdown.spans(text)) {
            val link = span.link
            val style = when {
                span.code -> code
                span.bold -> SpanStyle(fontWeight = FontWeight.SemiBold)
                span.italic -> SpanStyle(fontStyle = FontStyle.Italic)
                else -> SpanStyle()
            }
            if (link == null) {
                withStyle(style) { append(span.text) }
            } else {
                withLink(LinkAnnotation.Url(link, TextLinkStyles(SpanStyle(textDecoration = TextDecoration.Underline)))) {
                    append(span.text)
                }
            }
        }
    }
}
