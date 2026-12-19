package com.keben.app

import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.getValue
import androidx.core.splashscreen.SplashScreen.Companion.installSplashScreen
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.app.AppContainer
import com.keben.app.app.IncomingDeepLink
import com.keben.app.app.KeBenAppRoot
import com.keben.app.core.security.PrivateClipboard
import kotlinx.coroutines.flow.MutableStateFlow

class MainActivity : FragmentActivity() {
    private val pendingDeepLink = MutableStateFlow<IncomingDeepLink?>(null)
    private var nextDeepLinkId: Long = 0L

    override fun onCreate(savedInstanceState: Bundle?) {
        val splashScreen = installSplashScreen()
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()

        val container = (application as KeBenApplication).container
        splashScreen.setKeepOnScreenCondition { !container.appState.isInitialSessionLoaded.value }
        if (savedInstanceState == null) {
            handleIncomingIntent(intent = intent, container = container)
        }

        setContent {
            val incomingDeepLink by pendingDeepLink.collectAsStateWithLifecycle()
            KeBenAppRoot(
                container = container,
                incomingDeepLink = incomingDeepLink,
                onConsumeDeepLink = { consumedId ->
                    if (pendingDeepLink.value?.id == consumedId) {
                        pendingDeepLink.value = null
                    }
                },
            )
        }
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        PrivateClipboard.onWindowFocusChanged(this, hasFocus)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        val container = (application as KeBenApplication).container
        handleIncomingIntent(intent = intent, container = container)
    }

    private fun handleIncomingIntent(
        intent: Intent?,
        container: AppContainer,
    ) {
        if (intent == null) {
            return
        }
        container.notifications.handleNotificationIntent(intent)
        val dataUri = intent.data ?: return
        if (dataUri.scheme.equals(KEBEN_URI_SCHEME, ignoreCase = true)) {
            nextDeepLinkId += 1L
            pendingDeepLink.value = IncomingDeepLink(
                id = nextDeepLinkId,
                uri = dataUri,
            )
        }
    }

    companion object {
        private const val KEBEN_URI_SCHEME: String = "keben"
    }
}
