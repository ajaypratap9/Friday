package com.ajay.friday.push

import android.content.Context
import com.ajay.friday.data.AdminSession
import com.ajay.friday.call.BackgroundSyncCoordinator

@Suppress("UNUSED_PARAMETER")
object FridayMessagingService {
    fun refresh(context: Context) = BackgroundSyncCoordinator.setSyncError("Polling only · Push not installed")
    fun unregister(context: Context, session: AdminSession) = Unit
}
