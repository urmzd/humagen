package com.withhumagen.app

import android.app.Application

/** What the app knows outlives any one screen, and the background work reads it too. */
class HumagenApp : Application() {
    val keep by lazy { Keep(this) }
    val notifier by lazy { Notifier(this, keep) }

    override fun onCreate() {
        super.onCreate()
        notifier.prepare()
    }
}
