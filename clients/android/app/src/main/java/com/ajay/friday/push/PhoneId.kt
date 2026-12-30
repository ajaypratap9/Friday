package com.ajay.friday.push

import android.content.Context
import com.ajay.friday.BuildConfig
import com.ajay.friday.data.AdminSession
import com.ajay.friday.data.SessionStore

internal fun AdminSession.phoneId(context: Context) =
    SessionStore.stableDeviceId(context, if (BuildConfig.IS_TEAMMATE_APP || role == "teammate") "team" else "admin")
