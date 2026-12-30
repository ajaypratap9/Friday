package com.ajay.friday.call

import android.content.Context
import com.ajay.friday.sync.HttpCoordinatorTransport

/** Explicit polling-only diagnostic build. No system call control is registered. */
@Suppress("UNUSED_PARAMETER")
object PhoneTelecom {
    fun register(context: Context) = false
    fun offer(app: Context, id: String, api: HttpCoordinatorTransport) = Unit
    fun answered(id: String) = Unit
    fun finish(id: String) = Unit
    fun finishActive() = Unit
}
