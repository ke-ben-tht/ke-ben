package com.keben.app.core.notifications

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import androidx.core.app.RemoteInput
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

class NotificationActionReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        val action = intent?.action ?: return
        if (action != ACTION_REPLY && action != ACTION_MARK_READ) {
            return
        }
        val route = parseNotificationRoute(intent) ?: return
        val serverTimestamp = intent.getStringExtra(MessageNotificationRoute.serverTimestampKey)
        val messageId = intent.getStringExtra(MessageNotificationRoute.messageIdKey)
        val notificationTag = intent.getStringExtra(EXTRA_NOTIFICATION_TAG)
            ?: route.thread.notificationIdentifier
        val notificationId = intent.getIntExtra(EXTRA_NOTIFICATION_ID, MESSAGE_NOTIFICATION_ID)
        val replyText = if (action == ACTION_REPLY) {
            RemoteInput.getResultsFromIntent(intent)
                ?.getCharSequence(REMOTE_INPUT_KEY_REPLY)
                ?.toString()
                .orEmpty()
        } else {
            ""
        }

        val appContext = context.applicationContext ?: context
        val pendingResult = goAsync()
        val receiverScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

        receiverScope.launch {
            try {
                withTimeoutOrNull(ACTION_EXECUTION_TIMEOUT_MS) {
                    createNotificationChannels(appContext)
                    val center = MessageNotificationCenter.activeInstanceOrCreate(appContext)
                    when (action) {
                        ACTION_REPLY -> center.handleQuickReplyAction(
                            route = route,
                            text = replyText,
                            notificationTag = notificationTag,
                            notificationId = notificationId,
                        )

                        ACTION_MARK_READ -> center.handleMarkReadAction(
                            route = route,
                            serverTimestamp = serverTimestamp,
                            messageId = messageId,
                            notificationTag = notificationTag,
                            notificationId = notificationId,
                        )
                    }
                }
            } finally {
                receiverScope.cancel()
                pendingResult.finish()
            }
        }
    }

    companion object {
        const val ACTION_REPLY: String = MessageNotificationPayload.replyActionIdentifier
        const val ACTION_MARK_READ: String = MessageNotificationPayload.markReadActionIdentifier
        const val REMOTE_INPUT_KEY_REPLY: String = "keben_reply_text"
        private const val ACTION_EXECUTION_TIMEOUT_MS: Long = 25_000L
    }
}
