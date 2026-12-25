package com.keben.app.core.notifications

import android.annotation.SuppressLint
import android.app.AlarmManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.datastore.preferences.core.emptyPreferences
import com.keben.app.MainActivity
import com.keben.app.R
import java.time.Instant
import java.time.ZoneId
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.catch
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

const val DAILY_REMINDER_TITLE: String = "Một phút cho riêng mình"
const val DAILY_REMINDER_BODY: String = "Dành một nhịp thở nhẹ cho hôm nay."
const val DEFAULT_DAILY_REMINDER_HOUR: Int = 20
const val DEFAULT_DAILY_REMINDER_MINUTE: Int = 0
const val DAILY_REMINDER_NOTIFICATION_ID: Int = 2001
const val DAILY_REMINDER_NOTIFICATION_TAG: String = "keben.daily.reminder"

private const val ACTION_DAILY_REMINDER_FIRE: String = "com.keben.app.ACTION_DAILY_REMINDER"
private const val ACTION_OPEN_DAILY_REMINDER: String = "com.keben.app.OPEN_DAILY_REMINDER"
private const val DAILY_REMINDER_ALARM_REQUEST_CODE: Int = 2001
private const val DAILY_REMINDER_CONTENT_REQUEST_CODE: Int = 2002
private const val RECEIVER_TIMEOUT_MS: Long = 10_000L
private const val NEXT_FIRE_BUFFER_MS: Long = 60_000L

object DailyReminderScheduler {
    fun schedule(
        context: Context,
        hour: Int = DEFAULT_DAILY_REMINDER_HOUR,
        minute: Int = DEFAULT_DAILY_REMINDER_MINUTE,
    ) {
        val appContext = context.applicationContext ?: context
        val triggerAtMillis = computeNextTriggerMillis(
            hour = hour,
            minute = minute,
        )
        scheduleAlarmAt(appContext, triggerAtMillis)
    }

    fun scheduleNextDay(
        context: Context,
        hour: Int = DEFAULT_DAILY_REMINDER_HOUR,
        minute: Int = DEFAULT_DAILY_REMINDER_MINUTE,
    ) {
        val appContext = context.applicationContext ?: context
        val triggerAtMillis = computeNextDayTriggerMillis(
            hour = hour,
            minute = minute,
        )
        scheduleAlarmAt(appContext, triggerAtMillis)
    }

    fun cancel(context: Context) {
        val appContext = context.applicationContext ?: context
        val alarmManager = runCatching {
            appContext.getSystemService(AlarmManager::class.java)
        }.getOrNull() ?: return
        val pendingIntent = buildAlarmPendingIntent(appContext, createIfMissing = false) ?: return
        runCatching {
            alarmManager.cancel(pendingIntent)
            pendingIntent.cancel()
        }
    }

    fun cancelNotification(context: Context) {
        val appContext = context.applicationContext ?: context
        runCatching {
            NotificationManagerCompat.from(appContext).cancel(
                DAILY_REMINDER_NOTIFICATION_TAG,
                DAILY_REMINDER_NOTIFICATION_ID,
            )
        }
    }

    fun computeNextTriggerMillis(
        hour: Int,
        minute: Int,
        nowMillis: Long = System.currentTimeMillis(),
        zoneId: ZoneId = ZoneId.systemDefault(),
    ): Long {
        val clampedHour = hour.coerceIn(0, 23)
        val clampedMinute = minute.coerceIn(0, 59)
        val now = Instant.ofEpochMilli(nowMillis).atZone(zoneId)
        var candidate = now.toLocalDate()
            .atTime(clampedHour, clampedMinute, 0, 0)
            .atZone(zoneId)
        if (!candidate.toInstant().isAfter(now.toInstant())) {
            candidate = now.toLocalDate()
                .plusDays(1)
                .atTime(clampedHour, clampedMinute, 0, 0)
                .atZone(zoneId)
        }
        return candidate.toInstant().toEpochMilli()
    }

    fun computeNextDayTriggerMillis(
        hour: Int,
        minute: Int,
        nowMillis: Long = System.currentTimeMillis(),
        zoneId: ZoneId = ZoneId.systemDefault(),
    ): Long {
        return computeNextTriggerMillis(
            hour = hour,
            minute = minute,
            nowMillis = nowMillis + NEXT_FIRE_BUFFER_MS,
            zoneId = zoneId,
        )
    }

    @SuppressLint("MissingPermission")
    internal fun postReminderNotification(context: Context) {
        val appContext = context.applicationContext ?: context
        createNotificationChannels(appContext)
        if (!canPostSystemNotifications(appContext)) {
            return
        }

        val launchIntent = Intent(appContext, MainActivity::class.java).apply {
            action = ACTION_OPEN_DAILY_REMINDER
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val contentIntent = PendingIntent.getActivity(
            appContext,
            DAILY_REMINDER_CONTENT_REQUEST_CODE,
            launchIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )

        val publicNotification = NotificationCompat.Builder(appContext, CHANNEL_DAILY_REMINDER)
            .setSmallIcon(R.drawable.ic_notification_shield)
            .setContentTitle(DAILY_REMINDER_TITLE)
            .setContentText(DAILY_REMINDER_BODY)
            .build()

        val notification = NotificationCompat.Builder(appContext, CHANNEL_DAILY_REMINDER)
            .setSmallIcon(R.drawable.ic_notification_shield)
            .setContentTitle(DAILY_REMINDER_TITLE)
            .setContentText(DAILY_REMINDER_BODY)
            .setStyle(NotificationCompat.BigTextStyle().bigText(DAILY_REMINDER_BODY))
            .setCategory(NotificationCompat.CATEGORY_REMINDER)
            .setPriority(NotificationCompat.PRIORITY_DEFAULT)
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
            .setPublicVersion(publicNotification)
            .setAutoCancel(true)
            .setContentIntent(contentIntent)
            .build()

        runCatching {
            NotificationManagerCompat.from(appContext).notify(
                DAILY_REMINDER_NOTIFICATION_TAG,
                DAILY_REMINDER_NOTIFICATION_ID,
                notification,
            )
        }
    }

    private fun scheduleAlarmAt(context: Context, triggerAtMillis: Long) {
        val alarmManager = runCatching {
            context.getSystemService(AlarmManager::class.java)
        }.getOrNull() ?: return
        val pendingIntent = buildAlarmPendingIntent(context, createIfMissing = true) ?: return
        runCatching {
            alarmManager.cancel(pendingIntent)
            alarmManager.setAndAllowWhileIdle(
                AlarmManager.RTC_WAKEUP,
                triggerAtMillis,
                pendingIntent,
            )
        }
    }

    private fun buildAlarmPendingIntent(
        context: Context,
        createIfMissing: Boolean,
    ): PendingIntent? {
        val intent = Intent(context, DailyReminderReceiver::class.java).apply {
            action = ACTION_DAILY_REMINDER_FIRE
        }
        val flags = if (createIfMissing) {
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        } else {
            PendingIntent.FLAG_NO_CREATE or PendingIntent.FLAG_IMMUTABLE
        }
        return PendingIntent.getBroadcast(
            context,
            DAILY_REMINDER_ALARM_REQUEST_CODE,
            intent,
            flags,
        )
    }
}

class DailyReminderReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        val appContext = context.applicationContext ?: context
        val pendingResult = goAsync()
        val receiverScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

        receiverScope.launch {
            try {
                withTimeoutOrNull(RECEIVER_TIMEOUT_MS) {
                    val preferences = runCatching {
                        appContext.notificationPreferencesDataStore.data
                            .catch { emit(emptyPreferences()) }
                            .first()
                    }.getOrNull() ?: return@withTimeoutOrNull

                    val enabled = preferences[KEY_DAILY_REMINDER_ENABLED] == true
                    if (!enabled) {
                        DailyReminderScheduler.cancel(appContext)
                        return@withTimeoutOrNull
                    }

                    val hour = (preferences[KEY_DAILY_REMINDER_HOUR] ?: DEFAULT_DAILY_REMINDER_HOUR)
                        .coerceIn(0, 23)
                    val minute = (preferences[KEY_DAILY_REMINDER_MINUTE] ?: DEFAULT_DAILY_REMINDER_MINUTE)
                        .coerceIn(0, 59)

                    DailyReminderScheduler.postReminderNotification(appContext)
                    DailyReminderScheduler.scheduleNextDay(
                        context = appContext,
                        hour = hour,
                        minute = minute,
                    )
                }
            } finally {
                receiverScope.cancel()
                pendingResult.finish()
            }
        }
    }
}

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        val action = intent?.action ?: return
        val isSupportedAction = action == Intent.ACTION_BOOT_COMPLETED ||
            action == Intent.ACTION_TIMEZONE_CHANGED ||
            action == Intent.ACTION_TIME_CHANGED
        if (!isSupportedAction) {
            return
        }

        val appContext = context.applicationContext ?: context
        val pendingResult = goAsync()
        val receiverScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

        receiverScope.launch {
            try {
                withTimeoutOrNull(RECEIVER_TIMEOUT_MS) {
                    val preferences = runCatching {
                        appContext.notificationPreferencesDataStore.data
                            .catch { emit(emptyPreferences()) }
                            .first()
                    }.getOrNull() ?: return@withTimeoutOrNull

                    val enabled = preferences[KEY_DAILY_REMINDER_ENABLED] == true
                    if (!enabled) {
                        DailyReminderScheduler.cancel(appContext)
                        return@withTimeoutOrNull
                    }

                    val hour = (preferences[KEY_DAILY_REMINDER_HOUR] ?: DEFAULT_DAILY_REMINDER_HOUR)
                        .coerceIn(0, 23)
                    val minute = (preferences[KEY_DAILY_REMINDER_MINUTE] ?: DEFAULT_DAILY_REMINDER_MINUTE)
                        .coerceIn(0, 59)

                    createNotificationChannels(appContext)
                    DailyReminderScheduler.schedule(
                        context = appContext,
                        hour = hour,
                        minute = minute,
                    )
                }
            } finally {
                receiverScope.cancel()
                pendingResult.finish()
            }
        }
    }
}
