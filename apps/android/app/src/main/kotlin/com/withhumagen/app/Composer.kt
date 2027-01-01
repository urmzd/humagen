package com.withhumagen.app

import android.graphics.BitmapFactory
import android.graphics.pdf.PdfRenderer
import android.net.Uri
import android.os.ParcelFileDescriptor
import androidx.activity.ComponentActivity
import androidx.activity.compose.LocalActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.foundation.text.input.insert
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.graphics.createBitmap
import com.withhumagen.core.ApiError
import com.withhumagen.core.Upload
import java.io.File
import java.io.IOException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * The box a person writes in, docked at the foot of the screen. [send] answers
 * why a message was not sent. [stop] stops the work under way, and is absent
 * when there is none.
 */
@Composable
fun Composer(
    app: AppModel,
    text: TextFieldState,
    files: List<Upload>,
    onFiles: (List<Upload>) -> Unit,
    prompt: String,
    atFoot: Boolean = false,
    stop: (() -> Unit)? = null,
    send: suspend (String, List<Upload>) -> String?,
) {
    val scope = rememberCoroutineScope()
    var sending by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    val empty = text.text.isBlank() && files.isEmpty()

    fun go() {
        if (sending || empty) return
        sending = true
        problem = null
        val (said, sent) = text.text.trim().toString() to files
        text.clearText()
        onFiles(emptyList())
        scope.launch {
            send(said, sent)?.let { why ->
                // What was not sent is given back to be sent again.
                text.setTextAndPlaceCursorAtEnd(said)
                onFiles(sent)
                problem = why
            }
            sending = false
        }
    }

    Column(
        Modifier.fillMaxWidth().background(colors.bg)
            // Over the tab bar on Home, which keeps clear of the edge itself.
            .then(if (atFoot) Modifier.navigationBarsPadding().imePadding() else Modifier.imePadding())
            .padding(horizontal = 16.dp, vertical = 8.dp),
        Arrangement.spacedBy(8.dp),
    ) {
        problem?.let { ProblemLine(it) }
        Column(
            Modifier.fillMaxWidth().background(colors.surface, RoundedCornerShape(24.dp))
                .border(1.dp, colors.border, RoundedCornerShape(24.dp)).padding(horizontal = 4.dp),
        ) {
            if (files.isNotEmpty()) {
                Row(Modifier.horizontalScroll(rememberScrollState()).padding(start = 8.dp, top = 12.dp, end = 8.dp), Arrangement.spacedBy(8.dp)) {
                    files.forEachIndexed { index, file -> FileThumb(file) { onFiles(files.filterIndexed { at, _ -> at != index }) } }
                }
            }
            Row(verticalAlignment = Alignment.Bottom) {
                Add(app, onAgent = { text.edit { insert(0, "@$it ") } }) { picked, refused ->
                    val (kept, why) = fit(files, picked)
                    onFiles(kept)
                    problem = why ?: refused
                }
                Box(Modifier.weight(1f).padding(vertical = 12.dp)) {
                    if (text.text.isEmpty()) Text(prompt, color = colors.muted.copy(alpha = 0.7f))
                    BasicTextField(
                        text,
                        Modifier.fillMaxWidth().semantics { contentDescription = prompt },
                        textStyle = LocalTextStyle.current.copy(color = colors.fg),
                        cursorBrush = SolidColor(colors.fg),
                        keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
                        lineLimits = TextFieldLineLimits.MultiLine(maxHeightInLines = 8),
                    )
                }
                if (stop != null && empty) {
                    Round(R.drawable.ic_stop, "Stop", enabled = true, stop)
                } else {
                    Round(R.drawable.ic_send, "Send", enabled = !sending && !empty, ::go)
                }
            }
        }
    }
}

/** The files a message takes, and why it did not take them all. */
private fun fit(files: List<Upload>, picked: List<Upload>): Pair<List<Upload>, String?> {
    val kept = files.toMutableList()
    for (file in picked) {
        if (kept.size >= Upload.MOST) return kept to "A message takes ${Upload.MOST} files."
        if (kept.sumOf { it.data.size } + file.data.size > Upload.LIMIT) return kept to "A message takes 25 MB of files."
        kept += file
    }
    return kept to null
}

@Composable
private fun Round(icon: Int, label: String, enabled: Boolean, onClick: () -> Unit) {
    IconButton(onClick, Modifier.alpha(if (enabled) 1f else 0.3f), enabled) {
        Box(Modifier.size(34.dp).background(colors.primary, CircleShape), Alignment.Center) {
            Glyph(icon, label, size = 20.dp, tint = colors.onPrimary)
        }
    }
}

@Composable
private fun Add(app: AppModel, onAgent: (String) -> Unit, onFiles: (List<Upload>, String?) -> Unit) {
    var open by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val activity = LocalActivity.current as? ComponentActivity

    fun take(uris: List<Uri>) {
        scope.launch {
            val read = uris.take(Upload.MOST).mapNotNull { activity?.read(it) }
            onFiles(read, if (read.size < uris.size) "Some files could not be added." else null)
        }
    }
    val photos = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(Upload.MOST)) { take(it) }
    val documents = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { take(it) }
    Box {
        IconButton({ open = true }) { Glyph(R.drawable.ic_add, "Add") }
        DropdownMenu(open, { open = false }, containerColor = colors.surface) {
            DropdownMenuItem({ Text("Photos") }, {
                open = false
                photos.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
            })
            DropdownMenuItem({ Text("Files") }, {
                open = false
                documents.launch(arrayOf("*/*"))
            })
            val agents = app.agents?.names.orEmpty()
            if (agents.isNotEmpty()) {
                HorizontalDivider()
                Text("Ask an agent", Modifier.padding(horizontal = 12.dp, vertical = 8.dp), colors.muted, style = MaterialTheme.typography.bodyMedium)
            }
            for (agent in agents) {
                DropdownMenuItem({ Text(app.name(agent)) }, {
                    open = false
                    onAgent(agent)
                })
            }
        }
    }
}

/** A file in the conversation: its picture, once it is read. */
@Composable
fun SentFile(app: AppModel, name: String, index: Int, message: String, session: String) {
    val data by produceState(ByteArray(0), index, message, session) {
        try {
            app.api?.let { value = it.file(index, message, session) }
        } catch (_: ApiError) {
            // Its name and kind stay. The transcript says when the server is gone.
        }
    }
    FileThumb(Upload(name, data), onRemove = null)
}

/** A file as what it looks like, over its name: the picture, or its first lines. */
@Composable
private fun FileThumb(file: Upload, onRemove: (() -> Unit)?) {
    val picture by produceState<ImageBitmap?>(null, file.data) { value = withContext(Dispatchers.IO) { page(file) ?: picture(file) } }
    val words by produceState<String?>(null, file.data) { value = withContext(Dispatchers.Default) { firstLines(file) } }
    Column(Modifier.width(112.dp), Arrangement.spacedBy(4.dp)) {
        Box(
            Modifier.size(112.dp, 76.dp).clip(RoundedCornerShape(10.dp)).background(colors.subtle)
                .border(1.dp, colors.border, RoundedCornerShape(10.dp)),
            Alignment.Center,
        ) {
            val shown = picture
            val said = words
            when {
                shown != null -> Image(shown, null, Modifier.fillMaxSize(), alignment = Alignment.TopCenter, contentScale = ContentScale.Crop)
                said != null -> Text(
                    said,
                    Modifier.fillMaxSize().padding(6.dp),
                    fontFamily = FontFamily.Monospace,
                    fontSize = 7.sp,
                    lineHeight = 9.sp,
                    overflow = TextOverflow.Clip,
                )
                else -> Glyph(R.drawable.ic_file, null, tint = colors.muted)
            }
            if (onRemove != null) {
                IconButton(onRemove, Modifier.align(Alignment.TopEnd)) {
                    Box(Modifier.size(22.dp).background(colors.primary, CircleShape), Alignment.Center) {
                        Glyph(R.drawable.ic_close, "Remove ${file.name}", size = 14.dp, tint = colors.onPrimary)
                    }
                }
            }
        }
        Text(file.name, style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.MiddleEllipsis)
    }
}

/** A PDF's first page. The system draws only a file it can seek in, so it is put down for as long as that takes. */
private fun page(file: Upload): ImageBitmap? {
    if (file.data.size < 5 || file.data.copyOf(5).decodeToString() != "%PDF-") return null
    val kept = File.createTempFile("page", ".pdf")
    return try {
        kept.writeBytes(file.data)
        PdfRenderer(ParcelFileDescriptor.open(kept, ParcelFileDescriptor.MODE_READ_ONLY)).use { document ->
            document.openPage(0).use { page ->
                val picture = createBitmap(336, (336L * page.height / page.width).toInt().coerceIn(1, 1000))
                picture.eraseColor(android.graphics.Color.WHITE)
                page.render(picture, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                picture.asImageBitmap()
            }
        }
    } catch (_: IOException) {
        null
    } catch (_: SecurityException) {
        // It has a password.
        null
    } finally {
        kept.delete()
    }
}

/** A picture no larger than its card needs, so a photo does not fill the memory. */
private fun picture(file: Upload): ImageBitmap? {
    val size = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeByteArray(file.data, 0, file.data.size, size)
    if (size.outWidth <= 0) return null
    var sample = 1
    while (size.outWidth / (sample * 2) >= 400 && size.outHeight / (sample * 2) >= 300) sample *= 2
    val options = BitmapFactory.Options().apply { inSampleSize = sample }
    return BitmapFactory.decodeByteArray(file.data, 0, file.data.size, options)?.asImageBitmap()
}

private fun firstLines(file: Upload): String? {
    val start = file.data.copyOf(minOf(file.data.size, 600))
    if (start.isEmpty() || start.any { it == 0.toByte() }) return null
    val text = start.decodeToString()
    return text.takeIf { '\uFFFD' !in it.dropLast(3) }?.lines()?.take(8)?.joinToString("\n")
}
