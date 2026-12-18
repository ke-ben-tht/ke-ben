package com.keben.app

import android.app.Application
import android.util.Log
import androidx.work.Configuration
import com.keben.app.app.AppContainer

class KeBenApplication : Application(), Configuration.Provider {
    lateinit var container: AppContainer
        private set

    override val workManagerConfiguration: Configuration
        get() = Configuration.Builder()
            .setMinimumLoggingLevel(if (BuildConfig.DEBUG) Log.INFO else Log.ERROR)
            .build()

    override fun onCreate() {
        super.onCreate()
        val appContainer = AppContainer(this)
        container = appContainer
        appContainer.initializeOnLaunch()
    }

    override fun onTrimMemory(level: Int) {
        super.onTrimMemory(level)
        if (::container.isInitialized) {
            container.onTrimMemory(level)
        }
    }
}
