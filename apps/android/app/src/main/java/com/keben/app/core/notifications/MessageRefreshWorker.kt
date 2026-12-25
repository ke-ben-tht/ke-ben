package com.keben.app.core.notifications

import android.content.Context
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.NetworkType
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.keben.app.core.security.AndroidKeystoreKeyValueStore
import com.keben.app.core.security.SessionLoadResult
import com.keben.app.core.security.SessionStore
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CancellationException

class MessageRefreshWorker(
    appContext: Context,
    params: WorkerParameters,
) : CoroutineWorker(appContext, params) {
    override suspend fun doWork(): Result {
        return try {
            createNotificationChannels(applicationContext)
            val sessionStore = SessionStore(AndroidKeystoreKeyValueStore(applicationContext))
            when (val loadResult = sessionStore.loadWithStatus()) {
                SessionLoadResult.Locked -> Result.success()

                SessionLoadResult.NotFound -> {
                    cancel(applicationContext)
                    Result.success()
                }

                is SessionLoadResult.Loaded -> {
                    val session = loadResult.session
                    if (session.role != STUDENT_ROLE) {
                        cancel(applicationContext)
                        return Result.success()
                    }
                    val center = MessageNotificationCenter.activeInstanceOrCreate(applicationContext)
                    center.bindSession(session)
                    center.ensureHydratedForSession(session.userId)
                    center.refreshPermissionState()
                    if (!center.isEnabled.value) {
                        cancel(applicationContext)
                        return Result.success()
                    }
                    var hitAuthTermination = false
                    val outcome = center.syncNow(
                        session = session,
                        force = true,
                        onAuthError = { apiError ->
                            if (apiError.isAuthTermination) {
                                hitAuthTermination = true
                                cancel(applicationContext)
                            }
                        },
                    )
                    center.flushSnapshotNow()
                    if (hitAuthTermination) {
                        cancel(applicationContext)
                        return Result.failure()
                    }
                    if (outcome.hadAnySuccess) {
                        Result.success()
                    } else {
                        Result.retry()
                    }
                }
            }
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Exception) {
            Result.retry()
        }
    }

    companion object {
        const val UNIQUE_WORK_NAME: String = "com.keben.message-refresh"
        const val REPEAT_INTERVAL_MINUTES: Long = 15L
        private const val STUDENT_ROLE: String = "student"

        fun schedule(context: Context) {
            val appContext = context.applicationContext ?: context
            val constraints = Constraints.Builder()
                .setRequiredNetworkType(NetworkType.CONNECTED)
                .build()
            val request = PeriodicWorkRequestBuilder<MessageRefreshWorker>(
                REPEAT_INTERVAL_MINUTES,
                TimeUnit.MINUTES,
            )
                .setConstraints(constraints)
                .build()
            runCatching {
                WorkManager.getInstance(appContext).enqueueUniquePeriodicWork(
                    UNIQUE_WORK_NAME,
                    ExistingPeriodicWorkPolicy.UPDATE,
                    request,
                )
            }
        }

        fun cancel(context: Context) {
            val appContext = context.applicationContext ?: context
            runCatching {
                WorkManager.getInstance(appContext).cancelUniqueWork(UNIQUE_WORK_NAME)
            }
        }
    }
}
