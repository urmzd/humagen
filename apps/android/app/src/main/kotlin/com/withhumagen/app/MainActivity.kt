package com.withhumagen.app

import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.provider.OpenableColumns
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.runtime.LaunchedEffect
import androidx.core.content.IntentCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.lifecycleScope
import androidx.lifecycle.repeatOnLifecycle
import com.withhumagen.core.Upload
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

class MainActivity : ComponentActivity() {
    private val model: AppModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (savedInstanceState == null) take(intent)
        setContent {
            HumagenTheme {
                val owner = LocalLifecycleOwner.current
                LaunchedEffect(model.api) { owner.repeatOnLifecycle(Lifecycle.State.STARTED) { model.follow() } }
                if (model.api == null) ConnectScreen(model) else Shell(model)
            }
        }
    }

    override fun onStop() {
        super.onStop()
        (application as HumagenApp).notifier.soon()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        take(intent)
    }

    private fun take(intent: Intent) {
        when (intent.action) {
            Intent.ACTION_VIEW -> intent.dataString?.let { model.open(it) }
            Intent.ACTION_SEND, Intent.ACTION_SEND_MULTIPLE -> lifecycleScope.launch {
                val shared = if (intent.action == Intent.ACTION_SEND) {
                    listOfNotNull(IntentCompat.getParcelableExtra(intent, Intent.EXTRA_STREAM, Uri::class.java))
                } else {
                    IntentCompat.getParcelableArrayListExtra(intent, Intent.EXTRA_STREAM, Uri::class.java).orEmpty()
                }
                model.compose(intent.getStringExtra(Intent.EXTRA_TEXT).orEmpty(), shared.take(Upload.MOST).mapNotNull { read(it) })
            }
        }
    }
}

/** Reads a picked or shared file, or nothing when it cannot be read or is too large to send. */
suspend fun ComponentActivity.read(uri: Uri): Upload? = withContext(Dispatchers.IO) {
    // Only what another app handed over: a path would name this app's own files.
    if (uri.scheme != "content" || uri.authority?.startsWith(packageName) == true) return@withContext null
    runCatching {
        var name = uri.lastPathSegment ?: "file"
        contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use {
            if (it.moveToFirst()) it.getString(0)?.let { said -> name = said }
        }
        val data = contentResolver.openInputStream(uri)?.use { it.readNBytesUpTo(Upload.LIMIT + 1) }
        data?.takeIf { it.size <= Upload.LIMIT }?.let { Upload(name.substringAfterLast('/'), it) }
    }.getOrNull()
}

/** Reads no more than [most] bytes, whatever the other app sends. */
private fun java.io.InputStream.readNBytesUpTo(most: Int): ByteArray {
    val out = java.io.ByteArrayOutputStream()
    val part = ByteArray(64 shl 10)
    while (out.size() < most) {
        val count = read(part, 0, minOf(part.size, most - out.size()))
        if (count < 0) break
        out.write(part, 0, count)
    }
    return out.toByteArray()
}
