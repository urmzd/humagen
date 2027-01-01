package com.withhumagen.app

import android.annotation.SuppressLint
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.net.toUri
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.withhumagen.core.ApiError
import com.withhumagen.core.Delivery
import com.withhumagen.core.Words
import java.util.concurrent.TimeUnit

/**
 * Tells the person what waits on them, as their own notification settings on
 * the server say. The app reads those updates itself: a push from Google needs
 * an app registered there.
 */
class Notifier(private val context: Context, private val keep: Keep) {
    private val manager = NotificationManagerCompat.from(context)

    fun prepare() {
        manager.createNotificationChannel(
            NotificationChannel(CHANNEL, context.getString(R.string.updates), NotificationManager.IMPORTANCE_DEFAULT),
        )
        // The system gives a turn about every 15 minutes, which is the least it allows.
        WorkManager.getInstance(context).enqueueUniquePeriodicWork(
            "updates",
            ExistingPeriodicWorkPolicy.KEEP,
            PeriodicWorkRequestBuilder<Updates>(15, TimeUnit.MINUTES)
                .setConstraints(Constraints(requiredNetworkType = NetworkType.CONNECTED))
                .build(),
        )
    }

    /** Reads once more shortly after the person leaves: an agent often asks for an approval within seconds. */
    fun soon() {
        if (!allowed || keep.server == null) return
        WorkManager.getInstance(context).enqueueUniqueWork(
            "soon",
            ExistingWorkPolicy.REPLACE,
            OneTimeWorkRequestBuilder<Updates>().setInitialDelay(20, TimeUnit.SECONDS).build(),
        )
    }

    val allowed: Boolean get() = manager.areNotificationsEnabled()

    /** Shows what has not been shown. What is already on screen is not said twice. */
    @SuppressLint("MissingPermission") // `allowed` is false without it.
    fun show(deliveries: List<Delivery>, quiet: Boolean) {
        if (!allowed) return
        val told = keep.told
        val fresh = deliveries.filter { it.id !in told }
        if (fresh.isEmpty()) return
        keep.told = told + fresh.map { it.id }
        if (quiet) return
        for (delivery in fresh) {
            // A lock screen is read by anyone near it, so it says what kind of
            // update came and nothing of what is in it.
            val title = delivery.items.singleOrNull()?.let { Words.update(it.kind) } ?: "${delivery.items.size} updates"
            val link = delivery.items.firstNotNullOfOrNull { it.thread }?.let { "humagen://session/$it" } ?: "humagen://alerts"
            val open = Intent(Intent.ACTION_VIEW, link.toUri(), context, MainActivity::class.java)
            manager.notify(
                delivery.id,
                0,
                NotificationCompat.Builder(context, CHANNEL)
                    .setSmallIcon(R.drawable.ic_mark)
                    .setContentTitle(title)
                    .setContentIntent(PendingIntent.getActivity(context, 0, open, PendingIntent.FLAG_IMMUTABLE))
                    .setAutoCancel(true)
                    .build(),
            )
        }
    }

    fun clear() = manager.cancelAll()

    private companion object {
        const val CHANNEL = "updates"
    }
}

/** Reads the person's updates while the app is away. */
class Updates(context: Context, parameters: WorkerParameters) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        val app = applicationContext as HumagenApp
        val api = app.keep.api() ?: return Result.success()
        return try {
            app.notifier.show(api.deliveries(), quiet = false)
            Result.success()
        } catch (_: ApiError.Unreachable) {
            Result.retry()
        } catch (_: ApiError) {
            // The sign-in ended, or the server said no. The person sees it in the app.
            Result.success()
        }
    }
}
