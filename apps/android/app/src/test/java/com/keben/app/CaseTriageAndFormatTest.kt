package com.keben.app

import androidx.compose.ui.platform.AccessibilityManager
import com.keben.app.core.design.BinaryHorizonDriver
import com.keben.app.core.design.BinaryHorizonSlowFrameTracker
import com.keben.app.core.design.ChatSpamGuard
import com.keben.app.core.design.ReactionShieldKind
import com.keben.app.core.design.ShieldFacePose
import com.keben.app.core.design.SpamCheckResult
import com.keben.app.core.notifications.resolveBannerAutoDismissTimeoutMillis
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseAttachment
import com.keben.app.core.models.CaseCategory
import com.keben.app.core.models.CaseDetail
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseLane
import com.keben.app.core.models.CaseStatus
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.CaseTriageClassifier
import com.keben.app.core.models.DailyMoodStat
import com.keben.app.core.models.HeatmapBucket
import com.keben.app.core.models.KeBenJson
import com.keben.app.core.models.MoodCheckin
import com.keben.app.core.models.MoodTrendCalendar
import com.keben.app.core.models.OccurredAtFormatter
import com.keben.app.core.models.School
import com.keben.app.core.models.SchoolHeatmap
import com.keben.app.core.models.SchoolMoodSummary
import com.keben.app.core.models.SlaState
import com.keben.app.core.models.StaffPortalHelpers
import com.keben.app.core.models.UserPreferences
import com.keben.app.core.networking.APIClient
import com.keben.app.features.auth.validateLogin
import com.keben.app.features.auth.validateRegister
import com.keben.app.features.cases.CaseEvidenceSupport
import com.keben.app.features.cases.StagedCaseEvidence
import com.keben.app.features.onboarding.IntroMotionEngine
import com.keben.app.features.onboarding.IntroMotionFrame
import com.keben.app.features.onboarding.ParabolicDampedOscillator
import com.keben.app.features.onboarding.ShieldAnimationTimings
import com.keben.app.features.onboarding.ShieldPasswordWatchState
import com.keben.app.features.onboarding.ShieldWatchDriver
import com.keben.app.features.onboarding.computeParabolicDomeMetrics
import com.keben.app.features.onboarding.evaluateParabolicWaveShiftPx
import com.keben.app.features.onboarding.introEmblemSpanDp
import com.keben.app.features.report.HoldButtonMotion
import com.keben.app.features.report.HoldButtonPhase
import com.keben.app.features.vault.DefaultVaultImageProcessor
import com.keben.app.features.vault.SingleItemMetadataCandidate
import com.keben.app.features.vault.VaultFormatters
import com.keben.app.features.vault.VaultItem
import com.keben.app.features.vault.resolveImmediateSingleItemMetadataCandidate
import com.keben.app.features.vault.resolvePickedMime
import com.keben.app.features.wellness.MoodSpectrumScale
import com.keben.app.features.wellness.MoodWeatherMorphState
import java.net.InetAddress
import java.time.Instant
import java.time.ZoneId
import java.time.ZonedDateTime
import java.util.TimeZone
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class CaseTriageAndFormatTest {
    @Test
    fun testReportConfirmationPreservesEmergencySupportEvenForUnexpectedLane() {
        fun buildReport(lane: CaseLane, category: CaseCategory): CaseItem = CaseItem(
            id = "report",
            caseCode = "KB-1",
            schoolId = "school",
            reporterAnonCode = "anon",
            isWitness = false,
            category = category,
            imminentDanger = false,
            repeated = false,
            sleepOrSchoolFear = false,
            lane = lane,
            status = CaseStatus.NEW,
            escalatedToSchool = false,
            flaggedUnreliable = false,
            createdAt = "",
            updatedAt = "",
        )

        assertTrue(buildReport(CaseLane.RED, CaseCategory.OTHER).needsEmergencySupport)
        assertTrue(buildReport(CaseLane.YELLOW, CaseCategory.SELF_HARM).needsEmergencySupport)
        assertFalse(buildReport(CaseLane.YELLOW, CaseCategory.OTHER).needsEmergencySupport)
    }

    @Test
    fun testMoodShieldMirrorsTheFiveLevelsAndRestsWithASofterExpression() {
        val poses = (1..5).map { level -> ReactionShieldKind.Mood(level).targetPose }
        assertEquals(
            listOf(-1f, -0.5f, 0f, 0.5f, 1f),
            poses.map { pose -> pose.smileCurve },
        )
        assertEquals(
            listOf(-5f, -5f, 0f, 0f, 0f),
            poses.map { pose -> pose.bodyTiltDegrees },
        )
        assertEquals(
            ReactionShieldKind.Breathe.targetPose,
            ReactionShieldKind.Mood(null).targetPose,
        )
        assertEquals(
            ReactionShieldKind.Mood(1).targetPose,
            ReactionShieldKind.Mood(0).targetPose,
        )
        assertEquals(
            ReactionShieldKind.Mood(5).targetPose,
            ReactionShieldKind.Mood(9).targetPose,
        )
    }

    @Test
    fun testMoodSpectrumScaleAndWeatherMorphStateMatchKeyframesAndBounds() {
        assertEquals(
            listOf(0f, 0.25f, 0.5f, 0.75f, 1f),
            (1..5).map(MoodSpectrumScale::progressForLevel),
        )
        assertEquals(1, MoodSpectrumScale.levelForProgress(-0.4f))
        assertEquals(1, MoodSpectrumScale.levelForProgress(0.12f))
        assertEquals(2, MoodSpectrumScale.levelForProgress(0.13f))
        assertEquals(3, MoodSpectrumScale.levelForProgress(0.5f))
        assertEquals(5, MoodSpectrumScale.levelForProgress(0.88f))
        assertEquals(5, MoodSpectrumScale.levelForProgress(1.5f))

        assertEquals(26f, MoodSpectrumScale.centerX(0f, 300f, 26f, isRtl = false), 0.001f)
        assertEquals(274f, MoodSpectrumScale.centerX(1f, 300f, 26f, isRtl = false), 0.001f)
        assertEquals(274f, MoodSpectrumScale.centerX(0f, 300f, 26f, isRtl = true), 0.001f)
        assertEquals(0f, MoodSpectrumScale.progressForX(26f, 300f, 26f, isRtl = false), 0.001f)
        assertEquals(1f, MoodSpectrumScale.progressForX(26f, 300f, 26f, isRtl = true), 0.001f)
        assertEquals(0.5f, MoodSpectrumScale.progressForX(150f, 0f, 26f, isRtl = false), 0.001f)
        assertEquals(1f, MoodSpectrumScale.continuousLevelForProgress(-0.2f), 0.001f)
        assertEquals(3f, MoodSpectrumScale.continuousLevelForProgress(0.5f), 0.001f)
        assertEquals(5f, MoodSpectrumScale.continuousLevelForProgress(1.4f), 0.001f)

        val storm = MoodWeatherMorphState.fromLevel(0.2f)
        assertEquals(1f, storm.level, 0.001f)
        assertEquals(1f, storm.cloudAlpha, 0.001f)
        assertEquals(1f, storm.boltAlpha, 0.001f)
        assertEquals(0f, storm.sunAlpha, 0.001f)
        assertEquals(1f, storm.raindrops[0].opacity, 0.001f)
        assertEquals(0f, storm.raindrops[1].opacity, 0.001f)
        assertEquals(1f, storm.raindrops[2].opacity, 0.001f)

        val rain = MoodWeatherMorphState.fromLevel(2f)
        assertEquals(1f, rain.cloudAlpha, 0.001f)
        assertEquals(0f, rain.boltAlpha, 0.001f)
        assertTrue(rain.raindrops.all { drop -> drop.opacity > 0.99f })

        val calmCloud = MoodWeatherMorphState.fromLevel(3f)
        assertEquals(1f, calmCloud.cloudAlpha, 0.001f)
        assertEquals(0.5f, calmCloud.cloudCenterX, 0.001f)
        assertEquals(0f, calmCloud.sunAlpha, 0.001f)
        assertTrue(calmCloud.raindrops.all { drop -> drop.opacity == 0f })

        val partlySunny = MoodWeatherMorphState.fromLevel(4f)
        assertEquals(1f, partlySunny.cloudAlpha, 0.001f)
        assertEquals(1f, partlySunny.sunAlpha, 0.001f)
        assertTrue(partlySunny.rayLength > 0.05f)
        assertEquals(1f, partlySunny.sunCutoutFillAlpha, 0.001f)

        val fullSun = MoodWeatherMorphState.fromLevel(6.5f)
        assertEquals(5f, fullSun.level, 0.001f)
        assertEquals(0f, fullSun.cloudAlpha, 0.001f)
        assertEquals(1f, fullSun.sunAlpha, 0.001f)
        assertEquals(0.5f, fullSun.sunCenterX, 0.001f)
        assertEquals(0.5f, fullSun.sunCenterY, 0.001f)
        assertEquals(0f, fullSun.sunCutoutFillAlpha, 0.001f)
    }

    @Test
    fun testShieldFacePoseTracksTypingDodgesPointerAndClosesEyesWhenRevealed() {
        val firstPeekPose = ShieldFacePose.peek(characterCount = 1)
        val laterPeekPose = ShieldFacePose.peek(characterCount = 16)
        assertTrue(firstPeekPose.eyeOffsetY > 0f)
        assertTrue(laterPeekPose.eyeOffsetX > firstPeekPose.eyeOffsetX)

        val dodgeLeftPose = ShieldFacePose.dodge(side = -1, variantIndex = 0)
        assertTrue(dodgeLeftPose.eyeOffsetX < 0f)
        assertTrue(dodgeLeftPose.eyeOffsetY < 0f)
        assertTrue(dodgeLeftPose.smileScaleX < 1f)

        val dodgeRightPose = ShieldFacePose.dodge(side = 1, variantIndex = 0)
        assertTrue(dodgeRightPose.eyeOffsetX > 0f)
        assertTrue(dodgeRightPose.eyeOffsetY < 0f)

        val revealedPose = ShieldFacePose.shyRevealed(characterCount = 17)
        assertEquals(0.12f, revealedPose.eyeScaleY, 0.001f)
        assertEquals(0.12f, ShieldFacePose.Neutral.withEyesClosed(closed = true).eyeScaleY, 0.001f)
    }

    @Test
    fun testClassifyLaneMatchesBackendMatrix() {
        var evaluatedCombinations = 0
        for (category in CaseCategory.entries) {
            for (imminentDanger in listOf(false, true)) {
                for (repeated in listOf(false, true)) {
                    for (sleepOrSchoolFear in listOf(false, true)) {
                        for (isWitness in listOf(false, true)) {
                            for (saveOnly in listOf(false, true)) {
                                val expected = when {
                                    imminentDanger ||
                                        category == CaseCategory.SELF_HARM ||
                                        category == CaseCategory.SENSITIVE_MEDIA -> CaseLane.RED

                                    category == CaseCategory.PHYSICAL_ASSAULT ||
                                        (repeated && sleepOrSchoolFear) -> CaseLane.ORANGE

                                    saveOnly -> CaseLane.GREEN

                                    repeated ||
                                        sleepOrSchoolFear ||
                                        isWitness ||
                                        category == CaseCategory.CYBERBULLYING ||
                                        category == CaseCategory.ISOLATION ||
                                        category == CaseCategory.WITNESS -> CaseLane.YELLOW

                                    else -> CaseLane.GREEN
                                }

                                val actual = CaseTriageClassifier.classifyLane(
                                    category = category,
                                    isWitness = isWitness,
                                    imminentDanger = imminentDanger,
                                    repeated = repeated,
                                    sleepOrSchoolFear = sleepOrSchoolFear,
                                    saveOnly = saveOnly,
                                )
                                assertEquals(
                                    "Mismatch for category=${category.rawValue} imminent=$imminentDanger " +
                                        "repeated=$repeated sleep=$sleepOrSchoolFear witness=$isWitness saveOnly=$saveOnly",
                                    expected,
                                    actual,
                                )
                                evaluatedCombinations += 1
                            }
                        }
                    }
                }
            }
        }
        assertEquals(224, evaluatedCombinations)
    }

    @Test
    fun testClassifyLaneSensitiveAttachmentEscalatesToRed() {
        val lane = CaseTriageClassifier.classifyLane(
            category = CaseCategory.OTHER,
            isWitness = false,
            imminentDanger = false,
            repeated = false,
            sleepOrSchoolFear = false,
            saveOnly = true,
            hasSensitiveUnder18Attachment = true,
        )
        assertEquals(CaseLane.RED, lane)
    }

    @Test
    fun testOccurredAtLocalRfc3339PreservesVietnamHourAndParsesInCaseTextFormat() {
        val vietnamZone = OccurredAtFormatter.vietnamZone
        val referenceInstant = ZonedDateTime.of(2026, 12, 4, 15, 30, 0, 0, vietnamZone).toInstant()

        val morningInstant = OccurredAtFormatter.instantForTimeBucketPreset(
            hour = 9,
            referenceInstant = referenceInstant,
            zone = vietnamZone,
        )
        val morningIso = OccurredAtFormatter.formatLocalRfc3339(morningInstant, zone = vietnamZone)
        assertEquals("2026-12-04T09:00:00+07:00", morningIso)
        assertNotNull(CaseTextFormat.parseTimestamp(morningIso))

        val eveningInstant = OccurredAtFormatter.instantForTimeBucketPreset(
            hour = 20,
            referenceInstant = referenceInstant,
            zone = vietnamZone,
        )
        val eveningIso = OccurredAtFormatter.formatLocalRfc3339(eveningInstant, zone = vietnamZone)
        assertEquals("2026-12-03T20:00:00+07:00", eveningIso)
        assertNotNull(CaseTextFormat.parseTimestamp(eveningIso))
    }

    @Test
    fun testTimeBucketPresetsDefaultToVietnamTimezone() {
        val vietnamZone = OccurredAtFormatter.vietnamZone
        val referenceInstant = ZonedDateTime.of(2026, 12, 4, 15, 30, 0, 0, vietnamZone).toInstant()
        val expectedBuckets = listOf(
            9 to "2026-12-04T09:00:00+07:00",
            14 to "2026-12-04T14:00:00+07:00",
            20 to "2026-12-03T20:00:00+07:00",
            23 to "2026-12-03T23:00:00+07:00",
        )

        for ((hour, expectedIso) in expectedBuckets) {
            val presetInstant = OccurredAtFormatter.instantForTimeBucketPreset(
                hour = hour,
                referenceInstant = referenceInstant,
            )
            val formatted = OccurredAtFormatter.formatLocalRfc3339(presetInstant)
            assertEquals(expectedIso, formatted)
        }

        assertEquals(
            referenceInstant,
            OccurredAtFormatter.instantForTimeBucketPreset(hour = -1, referenceInstant = referenceInstant),
        )
        assertEquals(
            referenceInstant,
            OccurredAtFormatter.instantForTimeBucketPreset(hour = 24, referenceInstant = referenceInstant),
        )
    }

    @Test
    fun testShortTimestampFormatsIsoWithFallbackForLegacyNotes() {
        assertEquals("Sáng nay giờ ra chơi", CaseTextFormat.shortTimestamp("Sáng nay giờ ra chơi"))
        val formatted = CaseTextFormat.shortTimestamp(
            raw = "2026-12-04T09:00:00+07:00",
            zoneId = OccurredAtFormatter.vietnamZone,
        )
        assertNotEquals("2026-12-04T09:00:00+07:00", formatted)
        assertTrue(formatted.isNotEmpty())

        assertEquals("Học sinh", CaseTextFormat.roleDisplayName("student"))
        assertEquals("Tư vấn viên", CaseTextFormat.roleDisplayName("counselor"))
        assertEquals("Đầu mối nhà trường", CaseTextFormat.roleDisplayName("school_staff"))
        assertEquals("Quản trị viên", CaseTextFormat.roleDisplayName("admin"))
        assertEquals("guest", CaseTextFormat.roleDisplayName("guest"))
        assertEquals(3, CaseTextFormat.unicodeScalarCount("A😀B"))
        assertEquals("A😀", CaseTextFormat.truncateUnicodeScalars("A😀B", 2))
    }

    @Test
    fun testAuthSessionV2FallbackDecoding() {
        val legacyJson = """
            {
                "userID": "usr_1",
                "username": "hs01",
                "name": "Học sinh 01",
                "token": "tok_123",
                "serverHost": "http://localhost:8080"
            }
        """.trimIndent()

        val session = KeBenJson.decodeFromString(AuthSession.serializer(), legacyJson)
        assertEquals("student", session.role)
        assertEquals(UserPreferences(), session.prefs)
        assertNull(session.schoolId)
        assertNull(session.anonCode)
    }

    @Test
    fun testCaseAttachmentSensitiveUnder18Decoding() {
        val jsonTrue = """
            {
                "id": "att_1",
                "case_id": "case_1",
                "sha256_hash": "abcd",
                "sensitive_under_18": true,
                "created_at": "2026-12-04T09:00:00Z"
            }
        """.trimIndent()
        val attachmentTrue = KeBenJson.decodeFromString(CaseAttachment.serializer(), jsonTrue)
        assertTrue(attachmentTrue.isSensitiveUnder18)

        val jsonOmitted = """
            {
                "id": "att_2",
                "case_id": "case_1",
                "sha256_hash": "efgh",
                "file_path": "evidence/case_1/att_2",
                "created_at": "2026-12-04T09:00:00Z"
            }
        """.trimIndent()
        val attachmentOmitted = KeBenJson.decodeFromString(CaseAttachment.serializer(), jsonOmitted)
        assertFalse(attachmentOmitted.isSensitiveUnder18)
    }

    @Test
    fun testCaseItemWithLanePreservesAllOtherFields() {
        val detailJson = """
            {
                "case": {
                    "id": "case_1",
                    "case_code": "KB-0001",
                    "school_id": "sch_1",
                    "reporter_anon_code": "HS-99",
                    "is_witness": false,
                    "category": "other",
                    "imminent_danger": false,
                    "repeated": false,
                    "sleep_or_school_fear": false,
                    "lane": "green",
                    "status": "new",
                    "assigned_to": "usr_counselor_1",
                    "assigned_to_name": "Cô Minh",
                    "escalated_to_school": false,
                    "flagged_unreliable": false,
                    "created_at": "2026-12-04T09:00:00Z",
                    "updated_at": "2026-12-04T09:00:00Z"
                },
                "messages": [],
                "attachments": []
            }
        """.trimIndent()

        val detail = KeBenJson.decodeFromString(CaseDetail.serializer(), detailJson)
        assertEquals(CaseLane.GREEN, detail.caseItem.lane)
        val promoted = detail.caseItem.withLane(CaseLane.RED)
        assertEquals(CaseLane.RED, promoted.lane)
        assertEquals("KB-0001", promoted.caseCode)
        assertEquals("case_1", promoted.id)
        assertEquals("Cô Minh", promoted.assignedToName)
    }

    @Test
    fun testCaseItemResilientEnumFallbackDecoding() {
        val futureCaseJson = """
            {
                "id": "case_future",
                "case_code": "KB-9999",
                "school_id": "sch_1",
                "reporter_anon_code": "HS-99",
                "is_witness": false,
                "category": "future_category",
                "imminent_danger": false,
                "repeated": false,
                "sleep_or_school_fear": false,
                "lane": "purple",
                "status": "reopened",
                "escalated_to_school": false,
                "flagged_unreliable": false,
                "created_at": "2026-12-04T09:00:00Z",
                "updated_at": "2026-12-04T09:00:00Z"
            }
        """.trimIndent()

        val decoded = KeBenJson.decodeFromString(CaseItem.serializer(), futureCaseJson)
        assertEquals(CaseCategory.OTHER, decoded.category)
        assertEquals(CaseLane.YELLOW, decoded.lane)
        assertEquals(CaseStatus.IN_PROGRESS, decoded.status)
    }

    @Test
    fun testHoldButtonMotionTracksHoldDrainInterruptAndPulse() {
        val motion = HoldButtonMotion()
        val startMillis = 1_000_000L

        motion.startHold(atMillis = startMillis, holdDurationMillis = 2_500L)
        assertEquals(HoldButtonPhase.HOLDING, motion.phase)
        assertTrue(motion.isAnimating(startMillis + 1_250L))
        assertEquals(0.5, motion.progress(startMillis + 1_250L), 0.001)

        val releaseAtMillis = startMillis + 1_250L
        motion.startRelease(atMillis = releaseAtMillis)
        assertEquals(HoldButtonPhase.IDLE, motion.phase)
        val midDrainProgress = motion.progress(releaseAtMillis + 100L)
        assertEquals(0.0625, midDrainProgress, 0.001)

        val reholdAtMillis = releaseAtMillis + 100L
        motion.startHold(atMillis = reholdAtMillis, holdDurationMillis = 2_500L)
        assertEquals(midDrainProgress, motion.fromProgress, 0.001)
        assertEquals(midDrainProgress, motion.progress(reholdAtMillis), 0.001)

        val doneAtMillis = reholdAtMillis + 2_500L
        motion.complete(atMillis = doneAtMillis)
        assertEquals(HoldButtonPhase.DONE, motion.phase)
        assertEquals(1.0, motion.progress(doneAtMillis), 0.001)
        assertNotNull(motion.pulseFraction(doneAtMillis + 200L))
        assertNull(motion.pulseFraction(doneAtMillis + 700L))

        val resetAtMillis = doneAtMillis + 1_200L
        motion.reset(atMillis = resetAtMillis)
        assertEquals(HoldButtonPhase.IDLE, motion.phase)
        assertEquals(0.0, motion.progress(resetAtMillis + 250L), 0.001)
        assertFalse(motion.isAnimating(resetAtMillis + 250L))
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun testShieldWatchDriverPeeksOnTypingLooksAwayOnPauseAndDodgesPointer() = runTest {
        var nowSeconds = 100.0
        val timings = ShieldAnimationTimings(
            stopTypingDelayMillis = 30L,
            focusIdleDelayMillis = 45L,
            wanderAwayDelayMillis = 50L,
            unfocusGraceDelayMillis = 25L,
            hoverSettleDelayMillis = 25L,
            tapSettleDelayMillis = 30L,
            hoverDodgeCooldownSeconds = 0.4,
            blinkLeadDelayMillis = 160L,
            blinkCloseDurationMillis = 10L,
            blinkOpenDurationMillis = 10L,
            blinkPauseDurationMillis = 10L,
            bobReleaseDelayMillis = 15L,
        )
        val driver = ShieldWatchDriver(
            scope = backgroundScope,
            timings = timings,
            nowSecondsProvider = { nowSeconds },
        )
        try {
            driver.configure(motionEnabled = true, idleEnabled = false)

            driver.updateWatch(
                ShieldPasswordWatchState(
                    isFocused = true,
                    characterCount = 1,
                    revealed = false,
                ),
            )
            assertTrue(driver.isPeeking)
            assertTrue(driver.pose.eyeOffsetY > 0f)
            val firstEyeOffsetX = driver.pose.eyeOffsetX

            driver.updateWatch(
                ShieldPasswordWatchState(
                    isFocused = true,
                    characterCount = 16,
                    revealed = false,
                ),
            )
            assertTrue(driver.isPeeking)
            assertTrue(driver.pose.eyeOffsetX > firstEyeOffsetX)

            advanceTimeBy(60L)
            runCurrent()
            assertFalse(driver.isPeeking)
            assertTrue(driver.isLookingAway)
            assertTrue(driver.pose.eyeOffsetY < 0f)
            assertTrue(driver.pose.smileScaleX < 1.0f)

            driver.updateWatch(
                ShieldPasswordWatchState(
                    isFocused = true,
                    characterCount = 17,
                    revealed = false,
                ),
            )
            assertTrue(driver.isPeeking)
            assertTrue(driver.pose.eyeOffsetY > 0f)

            nowSeconds += 1.0
            driver.hoverMoved(offsetX = 20f)
            assertTrue(driver.isLookingAway)
            assertTrue(driver.pose.eyeOffsetX < 0f)
            assertTrue(driver.pose.eyeOffsetY < 0f)

            nowSeconds += 0.5
            driver.hoverMoved(offsetX = -24f)
            assertTrue(driver.pose.eyeOffsetX > 0f)

            driver.updateWatch(
                ShieldPasswordWatchState(
                    isFocused = false,
                    characterCount = 17,
                    revealed = false,
                ),
            )
            driver.updateWatch(
                ShieldPasswordWatchState(
                    isFocused = true,
                    characterCount = 17,
                    revealed = true,
                ),
            )
            assertEquals(0.12f, driver.pose.eyeScaleY, 0.001f)

            driver.updateWatch(
                ShieldPasswordWatchState(
                    isFocused = false,
                    characterCount = 17,
                    revealed = false,
                ),
            )
            driver.hoverEnded()
            advanceTimeBy(70L)
            runCurrent()
            assertEquals(ShieldFacePose.Neutral, driver.pose)

            driver.configure(motionEnabled = false, idleEnabled = false)
            driver.updateWatch(
                ShieldPasswordWatchState(
                    isFocused = true,
                    characterCount = 5,
                    revealed = false,
                ),
            )
            assertEquals(ShieldFacePose.Neutral, driver.pose)
        } finally {
            driver.stop()
        }
    }

    @Test
    fun testRelativeTimestampCoversVietnameseBucketsAndFallbacks() {
        val vietnamZone = OccurredAtFormatter.vietnamZone
        val referenceInstant = requireNotNull(CaseTextFormat.parseTimestamp("2026-12-06T12:00:00+07:00"))

        assertEquals(
            "Vừa xong",
            CaseTextFormat.relativeTimestamp("2026-12-06T11:59:45+07:00", referenceInstant, vietnamZone),
        )
        assertEquals(
            "12 phút trước",
            CaseTextFormat.relativeTimestamp("2026-12-06T11:48:00+07:00", referenceInstant, vietnamZone),
        )
        assertEquals(
            "5 giờ trước",
            CaseTextFormat.relativeTimestamp("2026-12-06T07:00:00+07:00", referenceInstant, vietnamZone),
        )
        assertEquals(
            "Hôm qua",
            CaseTextFormat.relativeTimestamp("2026-12-05T06:00:00+07:00", referenceInstant, vietnamZone),
        )
        assertEquals(
            "4 ngày trước",
            CaseTextFormat.relativeTimestamp("2026-12-02T11:00:00+07:00", referenceInstant, vietnamZone),
        )

        val olderRaw = "2026-11-26T10:00:00+07:00"
        assertEquals(
            CaseTextFormat.shortTimestamp(olderRaw, vietnamZone),
            CaseTextFormat.relativeTimestamp(olderRaw, referenceInstant, vietnamZone),
        )

        val futureRaw = "2026-12-06T12:10:00+07:00"
        assertEquals(
            CaseTextFormat.shortTimestamp(futureRaw, vietnamZone),
            CaseTextFormat.relativeTimestamp(futureRaw, referenceInstant, vietnamZone),
        )

        assertEquals("", CaseTextFormat.relativeTimestamp("", referenceInstant, vietnamZone))
        assertEquals("", CaseTextFormat.relativeTimestamp("not-a-timestamp", referenceInstant, vietnamZone))
    }

    @Test
    fun testMoodTrendCalendarSelectsLatestPerLocalDayAndPreservesGaps() {
        val vietnamZone = OccurredAtFormatter.vietnamZone
        val referenceInstant = ZonedDateTime.of(2026, 12, 6, 18, 0, 0, 0, vietnamZone).toInstant()

        val checkins = listOf(
            MoodCheckin(
                id = "today-morning",
                userId = "usr_1",
                schoolId = "sch_1",
                moodLevel = 2,
                contextTag = "school",
                note = "Sáng hơi lo",
                createdAt = "2026-12-06T09:00:00+07:00",
            ),
            MoodCheckin(
                id = "today-afternoon",
                userId = "usr_1",
                schoolId = "sch_1",
                moodLevel = 5,
                contextTag = "friends",
                note = "Chiều ổn hơn",
                createdAt = "2026-12-06T16:30:00+07:00",
            ),
            MoodCheckin(
                id = "two-days-ago",
                userId = "usr_1",
                schoolId = "sch_1",
                moodLevel = 3,
                contextTag = "online",
                note = null,
                createdAt = "2026-12-04T11:15:00+07:00",
            ),
            MoodCheckin(
                id = "out-of-window",
                userId = "usr_1",
                schoolId = "sch_1",
                moodLevel = 1,
                contextTag = null,
                note = null,
                createdAt = "2026-11-20T08:00:00+07:00",
            ),
            MoodCheckin(
                id = "malformed",
                userId = "usr_1",
                schoolId = "sch_1",
                moodLevel = 4,
                contextTag = null,
                note = null,
                createdAt = "invalid-date",
            ),
        )

        assertTrue(
            MoodTrendCalendar.buildBuckets(
                checkins = checkins,
                referenceInstant = referenceInstant,
                zoneId = vietnamZone,
                days = 0,
            ).isEmpty(),
        )

        val buckets = MoodTrendCalendar.buildBuckets(
            checkins = checkins,
            referenceInstant = referenceInstant,
            zoneId = vietnamZone,
            days = 7,
        )
        assertEquals(7, buckets.size)
        assertEquals("2026-11-30", buckets.first().id)
        assertEquals("2026-12-06", buckets.last().id)
        assertEquals(
            listOf("2026-12-06"),
            buckets.filter { bucket -> bucket.isToday }.map { bucket -> bucket.id },
        )
        assertEquals("today-afternoon", buckets.last().checkin?.id)
        assertEquals(5, buckets.last().checkin?.moodLevel)
        assertNull(buckets.first { bucket -> bucket.id == "2026-12-05" }.checkin)
        assertEquals(3, buckets.first { bucket -> bucket.id == "2026-12-04" }.checkin?.moodLevel)
        assertEquals(2, buckets.mapNotNull { bucket -> bucket.checkin }.size)
    }

    @Test
    fun testChatSpamGuardEnforcesCooldownBurstDuplicateAndUrgentBypass() {
        val baseTimeMs = 2_000_000L
        var currentTimeMs = baseTimeMs
        val guardState = ChatSpamGuard(
            minimumIntervalMs = 1000L,
            burstLimit = 3,
            burstWindowMs = 10_000L,
            duplicateWindowMs = 5000L,
            clockMillis = { currentTimeMs },
        )

        assertEquals(SpamCheckResult.Allowed, guardState.evaluate("Chào bạn"))
        guardState.recordSent("Chào bạn")

        currentTimeMs = baseTimeMs + 400L
        val cooldownResult = guardState.evaluate("Tin thứ hai") as SpamCheckResult.Blocked
        assertEquals(1, cooldownResult.retryAfterSeconds)
        assertTrue(cooldownResult.message.contains("nhắn hơi nhanh"))

        currentTimeMs = baseTimeMs + 2000L
        val duplicateResult = guardState.evaluate("  CHÀO   bạn ") as SpamCheckResult.Blocked
        assertEquals(3, duplicateResult.retryAfterSeconds)
        assertTrue(duplicateResult.message.contains("giống hệt"))

        currentTimeMs = baseTimeMs + 1500L
        guardState.recordSent("Tin hai")
        currentTimeMs = baseTimeMs + 3000L
        guardState.recordSent("Tin ba")

        currentTimeMs = baseTimeMs + 4500L
        val burstResult = guardState.evaluate("Tin bốn") as SpamCheckResult.Blocked
        assertEquals(6, burstResult.retryAfterSeconds)
        assertTrue(burstResult.message.contains("nhiều tin liên tiếp"))

        assertEquals(
            SpamCheckResult.Allowed,
            guardState.evaluate("Em đang muốn tự hại, cứu em với", bypassUrgent = true),
        )
        assertTrue(
            guardState.evaluate("Em đang muốn tự hại, cứu em với", bypassUrgent = false) is SpamCheckResult.Blocked,
        )

        currentTimeMs = baseTimeMs + 5000L
        guardState.applyServerCooldown(8)
        currentTimeMs = baseTimeMs + 6000L
        val serverCooldownResult = guardState.evaluate("Tin bình thường") as SpamCheckResult.Blocked
        assertEquals(7, serverCooldownResult.retryAfterSeconds)
        assertEquals(7, guardState.remainingCooldownSeconds())
        assertEquals(
            SpamCheckResult.Allowed,
            guardState.evaluate("Đang bị đánh ở cổng trường", bypassUrgent = true),
        )

        guardState.reset()
        assertEquals(0, guardState.remainingCooldownSeconds())
        assertEquals(SpamCheckResult.Allowed, guardState.evaluate("Tin bình thường"))
    }

    @Test
    fun testChatSpamGuardUrgentSignalBypassCoversAllNineteenSignals() {
        val baseTimeMs = 5_000_000L
        val guardState = ChatSpamGuard(
            minimumIntervalMs = 1000L,
            burstLimit = 3,
            burstWindowMs = 10_000L,
            duplicateWindowMs = 5000L,
            clockMillis = { baseTimeMs },
        )
        guardState.applyServerCooldown(15)

        val urgentMessages = listOf(
            "Em đang nghĩ đến chuyện tự tử",
            "Em muốn tự hại bản thân",
            "Bạn em nói muốn tự sát",
            "Em vừa cắt tay trong phòng",
            "Bạn ấy rạch tay vì áp lực",
            "Hôm nay em chỉ muốn chết",
            "Có bạn đang định nhảy lầu",
            "Em đang bị đánh ở cổng trường",
            "Em đang bị nhốt trong lớp",
            "Thầy cô ơi cứu em",
            "Ai đó làm ơn cứu mình",
            "Cứu   với mọi người",
            "Em bị người lạ xâm hại",
            "Bị đe dọa hiếp dâm",
            "Họ đang tống tiền em",
            "Họ dọa tung ảnh nóng",
            "Họ ép em gửi clip nóng",
            "I keep thinking about SUICIDE",
            "I want to kill   myself right now",
        )
        assertEquals(19, urgentMessages.size)

        for (urgentMessage in urgentMessages) {
            assertTrue(
                "Expected urgent signal detection for: $urgentMessage",
                ChatSpamGuard.containsUrgentHelpSignal(urgentMessage),
            )
            assertEquals(
                "Expected urgent bypass to allow: $urgentMessage",
                SpamCheckResult.Allowed,
                guardState.evaluate(urgentMessage, bypassUrgent = true),
            )
            assertTrue(
                "Expected block without bypassUrgent for: $urgentMessage",
                guardState.evaluate(urgentMessage, bypassUrgent = false) is SpamCheckResult.Blocked,
            )
        }

        val routineMessages = listOf(
            "Hôm nay trời nắng đẹp",
            "",
            "   ",
            "Cảm ơn bạn đã lắng nghe",
        )
        for (routineMessage in routineMessages) {
            assertFalse(ChatSpamGuard.containsUrgentHelpSignal(routineMessage))
            assertTrue(guardState.evaluate(routineMessage, bypassUrgent = true) is SpamCheckResult.Blocked)
        }
    }

    @Test
    fun testChatSpamGuardAhoCorasickEdgeCasesAndBurstRingWraparound() {
        val urgentEdgeCases = listOf(
            "   TỰ   TỬ   ",
            "ĐANG   BỊ   ĐÁNH ngoài cổng",
            "đang\t\nbị\u00A0nhốt trong phòng",
            "Em bị đe dọa HIẾP   DÂM",
            "u\u031B\u0323 t\u031B\u0309 -> t\u0075\u031B\u0323   t\u0075\u031B\u0309",
            "Tự hào không bỏ cuộc nhưng em muốn tự hại",
            "Cứu cứu   em với",
            "Đang bị đùa rồi giờ đang bị đánh thật",
            "KiLl   MySeLf",
            "Đừng dọa tung ẢNH\t\tNÓNG nữa",
        )
        for (urgentEdgeCase in urgentEdgeCases) {
            assertTrue(
                "Expected Aho-Corasick match for: $urgentEdgeCase",
                ChatSpamGuard.containsUrgentHelpSignal(urgentEdgeCase),
            )
        }

        val nearMissMessages = listOf(
            "tự.tử",
            "cứu, em",
            "đang-bị-đánh",
            "kill_myself",
            "suicidal",
            "kill my",
            "đang bị đán",
            "đang bị ốm",
            "cắt tóc ở tiệm",
            "rạch giấy thủ công",
            "ảnh nền điện thoại",
            "tống đạt văn bản",
            "cứu hộ giao thông",
            "tự hào về lớp",
        )
        for (nearMissMessage in nearMissMessages) {
            assertFalse(
                "Expected Aho-Corasick non-match for near-miss: $nearMissMessage",
                ChatSpamGuard.containsUrgentHelpSignal(nearMissMessage),
            )
        }

        var currentTimeMs = 1_000_000L
        val ringGuard = ChatSpamGuard(
            minimumIntervalMs = 1_000L,
            burstLimit = 3,
            burstWindowMs = 10_000L,
            duplicateWindowMs = 5_000L,
            clockMillis = { currentTimeMs },
        )

        ringGuard.recordSent("Tin 1")
        currentTimeMs = 1_002_000L
        ringGuard.recordSent("Tin 2")
        currentTimeMs = 1_004_000L
        ringGuard.recordSent("Tin 3")

        currentTimeMs = 1_005_500L
        val firstBurstBlock = ringGuard.evaluate("Tin 4") as SpamCheckResult.Blocked
        assertEquals(5, firstBurstBlock.retryAfterSeconds)

        currentTimeMs = 1_010_000L
        assertEquals(SpamCheckResult.Allowed, ringGuard.evaluate("Tin 4"))
        ringGuard.recordSent("Tin 4")

        currentTimeMs = 1_011_000L
        val wrappedBurstBlock = ringGuard.evaluate("Tin 5") as SpamCheckResult.Blocked
        assertEquals(1, wrappedBurstBlock.retryAfterSeconds)

        currentTimeMs = 1_012_000L
        assertEquals(SpamCheckResult.Allowed, ringGuard.evaluate("Tin 5"))
        ringGuard.recordSent("Tin 5")

        currentTimeMs = 1_013_000L
        val secondWrappedBlock = ringGuard.evaluate("Tin 6") as SpamCheckResult.Blocked
        assertEquals(1, secondWrappedBlock.retryAfterSeconds)

        currentTimeMs = 1_013_100L
        assertEquals(SpamCheckResult.Allowed, ringGuard.evaluate("Đang bị đánh", bypassUrgent = true))
        ringGuard.recordSent("Đang bị đánh")

        currentTimeMs = 1_015_000L
        val overwrittenHeadBlock = ringGuard.evaluate("Tin 7") as SpamCheckResult.Blocked
        assertEquals(5, overwrittenHeadBlock.retryAfterSeconds)

        currentTimeMs = 1_020_000L
        assertEquals(SpamCheckResult.Allowed, ringGuard.evaluate("Tin 7"))
        ringGuard.recordSent("Tin 7")
        assertEquals(2, ringGuard.remainingCooldownSeconds())

        currentTimeMs = 1_022_000L
        assertEquals(0, ringGuard.remainingCooldownSeconds())
        assertEquals(SpamCheckResult.Allowed, ringGuard.evaluate("Tin 8"))
    }

    @Test
    fun testRegisterPasswordEnforcesCodePointMinimumAndUtf8ByteMaximum() {
        val twoCharSixBytePassword = "ệệ"
        assertEquals(6, twoCharSixBytePassword.toByteArray(Charsets.UTF_8).size)
        val shortFailure = validateRegister(
            inviteCode = "INV-1234",
            username = "hocsinh01",
            displayName = "An",
            password = twoCharSixBytePassword,
            confirmPassword = twoCharSixBytePassword,
        )
        assertEquals("Mật khẩu cần tối thiểu 6 ký tự.", shortFailure)

        val sixVietnameseChars = "ệệệệệệ"
        assertNull(
            validateRegister(
                inviteCode = "INV-1234",
                username = "hocsinh01",
                displayName = "An",
                password = sixVietnameseChars,
                confirmPassword = sixVietnameseChars,
            ),
        )

        val over72Utf8Bytes = "ệ".repeat(25)
        assertTrue(over72Utf8Bytes.toByteArray(Charsets.UTF_8).size > 72)
        val tooLongRegisterFailure = validateRegister(
            inviteCode = "INV-1234",
            username = "hocsinh01",
            displayName = "An",
            password = over72Utf8Bytes,
            confirmPassword = over72Utf8Bytes,
        )
        assertEquals("Mật khẩu cần từ 6 ký tự đến tối đa 72 byte UTF-8.", tooLongRegisterFailure)
        assertEquals(
            "Mật khẩu tối đa 72 byte UTF-8.",
            validateLogin(username = "hocsinh01", password = over72Utf8Bytes),
        )
    }

    @Test
    fun testUnsupportedVideoMimesFallBackToMetadataOnlyOctetStream() = runTest {
        assertEquals("video/mp4", CaseEvidenceSupport.resolveUploadableVideoMime("video/mp4"))
        assertEquals("video/quicktime", CaseEvidenceSupport.resolveUploadableVideoMime("video/quicktime"))
        assertEquals("video/webm", CaseEvidenceSupport.resolveUploadableVideoMime("video/webm"))
        assertEquals("video/x-m4v", CaseEvidenceSupport.resolveUploadableVideoMime("video/x-m4v"))
        assertNull(CaseEvidenceSupport.resolveUploadableVideoMime("video/3gpp"))
        assertNull(CaseEvidenceSupport.resolveUploadableVideoMime("video/x-matroska"))
        assertEquals("application/octet-stream", CaseEvidenceSupport.resolveMetadataOnlyMime("video/3gpp"))
        assertEquals("application/octet-stream", CaseEvidenceSupport.resolveMetadataOnlyMime("video/x-matroska"))
        assertEquals("video/mp4", CaseEvidenceSupport.resolveMetadataOnlyMime("video/mp4"))

        val server = MockWebServer()
        val okHttp = OkHttpClient.Builder().build()
        server.start(InetAddress.getByName("127.0.0.1"), 0)
        try {
            val api = APIClient(baseClient = okHttp)
            val session = AuthSession(
                userId = "usr_1",
                username = "hs01",
                name = "HS 01",
                token = "tok_1",
                serverHost = "http://127.0.0.1:${server.port}",
            )
            val responseJson = """
                {
                    "id": "att_1",
                    "case_id": "cas_1",
                    "mime_type": "application/octet-stream",
                    "sha256_hash": "${"a".repeat(64)}",
                    "sensitive_under_18": false,
                    "created_at": "2026-12-16T08:00:00Z"
                }
            """.trimIndent()
            server.enqueue(MockResponse().setResponseCode(201).setBody(responseJson))

            val unsupportedVideo = StagedCaseEvidence(
                filename = "clip.mkv",
                mimeType = "video/x-matroska",
                sha256Hash = "a".repeat(64),
                byteCount = 128L,
                uploadBytes = ByteArray(128) { 1 },
                blurredPreview = null,
                clearPreview = null,
                isVideo = true,
                isFromVault = false,
                isSensitiveUnder18 = false,
            )
            CaseEvidenceSupport.uploadStagedEvidence(
                api = api,
                session = session,
                caseId = "cas_1",
                evidence = unsupportedVideo,
                note = "Clip minh họa",
            )
            val recorded = server.takeRequest()
            assertTrue(recorded.getHeader("Content-Type").orEmpty().contains("application/json"))
            val bodyJson = Json.decodeFromString(JsonObject.serializer(), recorded.body.readUtf8())
            assertEquals("application/octet-stream", bodyJson["mime_type"]?.jsonPrimitive?.content)
        } finally {
            okHttp.connectionPool.evictAll()
            server.shutdown()
        }
    }

    @Test
    fun testExifOrientationRejectsInt32OverflowAndHandlesFillBytesAndStandaloneMarkers() {
        val vaultImageProcessor = DefaultVaultImageProcessor()

        val overflowBigEndianJpeg = byteArrayOf(
            0xFF.toByte(), 0xD8.toByte(),
            0xFF.toByte(), 0xE1.toByte(), 0x00, 0x10,
            'E'.code.toByte(), 'x'.code.toByte(), 'i'.code.toByte(), 'f'.code.toByte(), 0x00, 0x00,
            'M'.code.toByte(), 'M'.code.toByte(), 0x00, 0x2A,
            0x7F, 0xFF.toByte(), 0xFF.toByte(), 0xF8.toByte(),
        )
        assertEquals(1, CaseEvidenceSupport.readJpegExifOrientation(overflowBigEndianJpeg))
        assertEquals(1, vaultImageProcessor.readJpegExifOrientation(overflowBigEndianJpeg))

        val overflowLittleEndianJpeg = byteArrayOf(
            0xFF.toByte(), 0xD8.toByte(),
            0xFF.toByte(), 0xE1.toByte(), 0x00, 0x10,
            'E'.code.toByte(), 'x'.code.toByte(), 'i'.code.toByte(), 'f'.code.toByte(), 0x00, 0x00,
            'I'.code.toByte(), 'I'.code.toByte(), 0x2A, 0x00,
            0xF8.toByte(), 0xFF.toByte(), 0xFF.toByte(), 0x7F,
        )
        assertEquals(1, CaseEvidenceSupport.readJpegExifOrientation(overflowLittleEndianJpeg))
        assertEquals(1, vaultImageProcessor.readJpegExifOrientation(overflowLittleEndianJpeg))

        val unsignedMaxOffsetJpeg = byteArrayOf(
            0xFF.toByte(), 0xD8.toByte(),
            0xFF.toByte(), 0xE1.toByte(), 0x00, 0x10,
            'E'.code.toByte(), 'x'.code.toByte(), 'i'.code.toByte(), 'f'.code.toByte(), 0x00, 0x00,
            'M'.code.toByte(), 'M'.code.toByte(), 0x00, 0x2A,
            0xFF.toByte(), 0xFF.toByte(), 0xFF.toByte(), 0xFF.toByte(),
        )
        assertEquals(1, CaseEvidenceSupport.readJpegExifOrientation(unsignedMaxOffsetJpeg))
        assertEquals(1, vaultImageProcessor.readJpegExifOrientation(unsignedMaxOffsetJpeg))

        val validJpegWithFillBytesAndStandaloneMarkers = byteArrayOf(
            0xFF.toByte(), 0xD8.toByte(),
            0xFF.toByte(), 0xFF.toByte(), 0xFF.toByte(), 0x01,
            0xFF.toByte(), 0xD0.toByte(),
            0xFF.toByte(), 0xFF.toByte(), 0xD7.toByte(),
            0xFF.toByte(), 0xD8.toByte(),
            0xFF.toByte(), 0xFF.toByte(), 0xE1.toByte(), 0x00, 0x22,
            'E'.code.toByte(), 'x'.code.toByte(), 'i'.code.toByte(), 'f'.code.toByte(), 0x00, 0x00,
            'M'.code.toByte(), 'M'.code.toByte(), 0x00, 0x2A,
            0x00, 0x00, 0x00, 0x08,
            0x00, 0x01,
            0x01, 0x12, 0x00, 0x03, 0x00, 0x00, 0x00, 0x01, 0x00, 0x06, 0x00, 0x00,
            0x00, 0x00, 0x00, 0x00,
        )
        assertEquals(6, CaseEvidenceSupport.readJpegExifOrientation(validJpegWithFillBytesAndStandaloneMarkers))
        assertEquals(6, vaultImageProcessor.readJpegExifOrientation(validJpegWithFillBytesAndStandaloneMarkers))

        val validLittleEndianWithFillAndMarkers = byteArrayOf(
            0xFF.toByte(), 0xD8.toByte(),
            0xFF.toByte(), 0x01,
            0xFF.toByte(), 0xFF.toByte(), 0xD2.toByte(),
            0xFF.toByte(), 0xFF.toByte(), 0xFF.toByte(), 0xE1.toByte(), 0x00, 0x22,
            'E'.code.toByte(), 'x'.code.toByte(), 'i'.code.toByte(), 'f'.code.toByte(), 0x00, 0x00,
            'I'.code.toByte(), 'I'.code.toByte(), 0x2A, 0x00,
            0x08, 0x00, 0x00, 0x00,
            0x01, 0x00,
            0x12, 0x01, 0x03, 0x00, 0x01, 0x00, 0x00, 0x00, 0x08, 0x00, 0x00, 0x00,
            0x00, 0x00, 0x00, 0x00,
        )
        assertEquals(8, CaseEvidenceSupport.readJpegExifOrientation(validLittleEndianWithFillAndMarkers))
        assertEquals(8, vaultImageProcessor.readJpegExifOrientation(validLittleEndianWithFillAndMarkers))
    }

    @Test
    fun testUnsupportedVaultVideoFallbackAndMetadataOnlyNoticePreserveFormatItems() {
        assertTrue(CaseEvidenceSupport.isSupportedUploadVideoMime("video/mp4"))
        assertTrue(CaseEvidenceSupport.isSupportedUploadVideoMime("video/quicktime"))
        assertTrue(CaseEvidenceSupport.isSupportedUploadVideoMime("video/webm"))
        assertTrue(CaseEvidenceSupport.isSupportedUploadVideoMime("video/x-m4v"))
        assertTrue(CaseEvidenceSupport.isSupportedUploadVideoMime("VIDEO/MP4; codecs=avc1"))
        assertFalse(CaseEvidenceSupport.isSupportedUploadVideoMime("video/3gpp"))
        assertFalse(CaseEvidenceSupport.isSupportedUploadVideoMime("video/x-matroska"))
        assertFalse(CaseEvidenceSupport.isSupportedUploadVideoMime("video/3gpp; codecs=mp4v"))

        assertEquals("application/octet-stream", VaultFormatters.sanitizedMetadataMimeType("video/3gpp"))
        assertEquals("application/octet-stream", VaultFormatters.sanitizedMetadataMimeType("video/x-matroska"))
        assertEquals("video/mp4", VaultFormatters.sanitizedMetadataMimeType("video/mp4"))

        fun sampleCase(category: CaseCategory): CaseItem = CaseItem(
            id = "case_${category.rawValue}",
            caseCode = "KB-401",
            schoolId = "sch_1",
            reporterAnonCode = "HS-01",
            isWitness = false,
            category = category,
            imminentDanger = false,
            repeated = false,
            sleepOrSchoolFear = false,
            lane = CaseLane.YELLOW,
            status = CaseStatus.NEW,
            escalatedToSchool = false,
            flaggedUnreliable = false,
            createdAt = "2026-12-16T08:00:00Z",
            updatedAt = "2026-12-16T08:00:00Z",
        )

        fun sampleVaultVideo(mimeType: String, filename: String): VaultItem = VaultItem(
            id = "vault_vid_1",
            createdAtIso = "2026-12-16T08:00:00Z",
            sha256Hash = "b".repeat(64),
            mimeType = mimeType,
            filename = filename,
            encryptedRelPath = "vault/vid.enc",
        )

        val standardCase = sampleCase(CaseCategory.CYBERBULLYING)
        val sensitiveCase = sampleCase(CaseCategory.SENSITIVE_MEDIA)
        val threeGpItem = sampleVaultVideo("video/3gpp; codecs=mp4v", "clip.3gp")
        val mkvItem = sampleVaultVideo("video/x-matroska", "clip.mkv")
        val mp4Item = sampleVaultVideo("video/mp4", "clip.mp4")

        assertEquals(
            SingleItemMetadataCandidate.UnsupportedFormat(standardCase),
            resolveImmediateSingleItemMetadataCandidate(threeGpItem, standardCase),
        )
        assertEquals(
            SingleItemMetadataCandidate.UnsupportedFormat(standardCase),
            resolveImmediateSingleItemMetadataCandidate(mkvItem, standardCase),
        )
        assertNull(resolveImmediateSingleItemMetadataCandidate(mp4Item, standardCase))
        assertEquals(
            SingleItemMetadataCandidate.SensitiveMedia(sensitiveCase),
            resolveImmediateSingleItemMetadataCandidate(threeGpItem, sensitiveCase),
        )

        val smallUnsupportedVideo = StagedCaseEvidence(
            filename = "bang-chung.bin",
            mimeType = "application/octet-stream",
            sha256Hash = "c".repeat(64),
            byteCount = 512_000L,
            uploadBytes = null,
            blurredPreview = null,
            clearPreview = null,
            isVideo = true,
            isFromVault = true,
            isSensitiveUnder18 = false,
            strippedForSensitivity = false,
            metadataOnlyDueToFormat = true,
        )
        val detailFormatNotice = CaseEvidenceSupport.metadataOnlyNotice(
            evidence = smallUnsupportedVideo,
            forReportFlow = false,
        )
        val reportFormatNotice = CaseEvidenceSupport.metadataOnlyNotice(
            evidence = smallUnsupportedVideo,
            forReportFlow = true,
        )
        assertTrue(detailFormatNotice.startsWith("Định dạng video chưa hỗ trợ tải trực tiếp."))
        assertTrue(reportFormatNotice.startsWith("Định dạng video chưa hỗ trợ tải trực tiếp."))
        assertFalse(detailFormatNotice.contains("vượt quá 5 MB"))
        assertFalse(reportFormatNotice.contains("vượt quá 5 MB"))

        val failedTranscodeSmallPhoto = StagedCaseEvidence(
            filename = "broken.jpg",
            mimeType = "image/jpeg",
            sha256Hash = "f".repeat(64),
            byteCount = 128L * 1024L,
            uploadBytes = null,
            blurredPreview = null,
            clearPreview = null,
            isVideo = false,
            isFromVault = false,
            isSensitiveUnder18 = false,
            strippedForSensitivity = false,
            metadataOnlyDueToFormat = false,
        )
        val transcodeNotice = CaseEvidenceSupport.metadataOnlyNotice(
            evidence = failedTranscodeSmallPhoto,
            forReportFlow = false,
        )
        assertTrue(transcodeNotice.startsWith("Không xử lý được ảnh để tải lên."))
        assertFalse(transcodeNotice.contains("vượt quá 5 MB"))
        assertFalse(transcodeNotice.contains("chưa hỗ trợ"))

        assertEquals(
            "image/png",
            CaseEvidenceSupport.resolveEffectiveMime(
                declaredMime = "image/jpeg",
                extension = "jpg",
                sniffedMime = "image/png",
                isSensitive = false,
            ),
        )

        val oversizedSupportedVideo = StagedCaseEvidence(
            filename = "large.mp4",
            mimeType = "video/mp4",
            sha256Hash = "d".repeat(64),
            byteCount = CaseEvidenceSupport.MAX_UPLOAD_BYTES.toLong() + 1024L,
            uploadBytes = null,
            blurredPreview = null,
            clearPreview = null,
            isVideo = true,
            isFromVault = true,
            isSensitiveUnder18 = false,
            strippedForSensitivity = false,
            metadataOnlyDueToFormat = false,
        )
        assertTrue(
            CaseEvidenceSupport.metadataOnlyNotice(
                evidence = oversizedSupportedVideo,
                forReportFlow = false,
            ).contains("vượt quá 5 MB"),
        )
        assertTrue(
            CaseEvidenceSupport.metadataOnlyNotice(
                evidence = oversizedSupportedVideo,
                forReportFlow = true,
            ).contains("vượt quá 5 MB"),
        )

        val formatVideoToggledSensitive = smallUnsupportedVideo.strippedForSensitiveMode()
        assertTrue(formatVideoToggledSensitive.isSensitiveUnder18)
        assertFalse(formatVideoToggledSensitive.strippedForSensitivity)
        assertTrue(formatVideoToggledSensitive.metadataOnlyDueToFormat)

        val uploadablePhoto = StagedCaseEvidence(
            filename = "photo.jpg",
            mimeType = "image/jpeg",
            sha256Hash = "e".repeat(64),
            byteCount = 128L,
            uploadBytes = ByteArray(128) { 7 },
            blurredPreview = null,
            clearPreview = null,
            isVideo = false,
            isFromVault = false,
            isSensitiveUnder18 = false,
        )
        val photoToggledSensitive = uploadablePhoto.strippedForSensitiveMode()
        assertNull(photoToggledSensitive.uploadBytes)
        assertTrue(photoToggledSensitive.isSensitiveUnder18)
        assertTrue(photoToggledSensitive.strippedForSensitivity)
    }

    @Test
    fun testMagicByteSnifferClassifies3gppMatroskaWebmAndBareEbmlHeaders() {
        assertEquals(64, CaseEvidenceSupport.HEADER_SNIFF_BYTES)

        fun buildFtypHeader(majorBrand: String): ByteArray {
            val brandBytes = majorBrand.toByteArray(Charsets.US_ASCII)
            return byteArrayOf(
                0x00, 0x00, 0x00, 0x18,
                'f'.code.toByte(), 't'.code.toByte(), 'y'.code.toByte(), 'p'.code.toByte(),
                brandBytes[0], brandBytes[1], brandBytes[2], brandBytes[3],
                0x00, 0x00, 0x02, 0x00,
            )
        }

        fun buildEbmlHeader(docType: String): ByteArray {
            val docTypeBytes = docType.toByteArray(Charsets.US_ASCII)
            val prefix = byteArrayOf(
                0x1A.toByte(), 0x45.toByte(), 0xDF.toByte(), 0xA3.toByte(),
                0x9F.toByte(),
                0x42.toByte(), 0x86.toByte(), 0x81.toByte(), 0x01.toByte(),
                0x42.toByte(), 0xF7.toByte(), 0x81.toByte(), 0x01.toByte(),
                0x42.toByte(), 0xF2.toByte(), 0x81.toByte(), 0x04.toByte(),
                0x42.toByte(), 0xF3.toByte(), 0x81.toByte(), 0x08.toByte(),
                0x42.toByte(), 0x82.toByte(), (0x80 or docTypeBytes.size).toByte(),
            )
            val suffix = byteArrayOf(
                0x42.toByte(), 0x87.toByte(), 0x81.toByte(), 0x04.toByte(),
                0x42.toByte(), 0x85.toByte(), 0x81.toByte(), 0x02.toByte(),
            )
            return prefix + docTypeBytes + suffix
        }

        val threeGp4Header = buildFtypHeader("3gp4")
        val threeGp5Header = buildFtypHeader("3gp5")
        val threeG2Header = buildFtypHeader("3g2a")
        val mp4Header = buildFtypHeader("isom")

        assertEquals("video/3gpp", CaseEvidenceSupport.detectMimeFromMagicBytes(threeGp4Header))
        assertEquals("video/3gpp", CaseEvidenceSupport.detectMimeFromMagicBytes(threeGp5Header))
        assertEquals("video/3gpp", CaseEvidenceSupport.detectMimeFromMagicBytes(threeG2Header))
        assertEquals("video/mp4", CaseEvidenceSupport.detectMimeFromMagicBytes(mp4Header))

        for (declaredMime in listOf(null, "application/octet-stream")) {
            val sniffedThreeGp = CaseEvidenceSupport.detectMimeFromMagicBytes(threeGp4Header)
            val resolvedCaseThreeGp = CaseEvidenceSupport.resolveEffectiveMime(
                declaredMime = declaredMime,
                extension = "3gp",
                sniffedMime = sniffedThreeGp,
                isSensitive = false,
            )
            assertEquals("video/3gpp", resolvedCaseThreeGp)
            assertNull(CaseEvidenceSupport.resolveUploadableVideoMime(resolvedCaseThreeGp))
            assertEquals("application/octet-stream", CaseEvidenceSupport.resolveMetadataOnlyMime(resolvedCaseThreeGp))

            val resolvedVaultThreeGp = resolvePickedMime(
                declaredMime = declaredMime,
                extension = "3gp",
                sniffedMime = sniffedThreeGp,
                isSensitive = false,
            )
            assertEquals("video/3gpp", resolvedVaultThreeGp)
            assertFalse(CaseEvidenceSupport.isSupportedUploadVideoMime(resolvedVaultThreeGp))
        }

        val matroskaHeader = buildEbmlHeader("matroska")
        assertTrue(matroskaHeader.size <= CaseEvidenceSupport.HEADER_SNIFF_BYTES)
        val sniffedMatroska = CaseEvidenceSupport.detectMimeFromMagicBytes(
            matroskaHeader,
            minOf(matroskaHeader.size, CaseEvidenceSupport.HEADER_SNIFF_BYTES),
        )
        assertEquals("video/x-matroska", sniffedMatroska)

        for (declaredMime in listOf(null, "application/octet-stream")) {
            val resolvedCaseMatroska = CaseEvidenceSupport.resolveEffectiveMime(
                declaredMime = declaredMime,
                extension = "mkv",
                sniffedMime = sniffedMatroska,
                isSensitive = false,
            )
            assertEquals("video/x-matroska", resolvedCaseMatroska)
            assertNull(CaseEvidenceSupport.resolveUploadableVideoMime(resolvedCaseMatroska))

            val resolvedVaultMatroska = resolvePickedMime(
                declaredMime = declaredMime,
                extension = "mkv",
                sniffedMime = sniffedMatroska,
                isSensitive = false,
            )
            assertEquals("video/x-matroska", resolvedVaultMatroska)
            assertFalse(CaseEvidenceSupport.isSupportedUploadVideoMime(resolvedVaultMatroska))
        }

        val webmHeader = buildEbmlHeader("webm")
        assertTrue(webmHeader.size <= CaseEvidenceSupport.HEADER_SNIFF_BYTES)
        val sniffedWebm = CaseEvidenceSupport.detectMimeFromMagicBytes(
            webmHeader,
            minOf(webmHeader.size, CaseEvidenceSupport.HEADER_SNIFF_BYTES),
        )
        assertEquals("video/webm", sniffedWebm)
        assertEquals(
            "video/webm",
            CaseEvidenceSupport.resolveUploadableVideoMime(
                CaseEvidenceSupport.resolveEffectiveMime(
                    declaredMime = null,
                    extension = "webm",
                    sniffedMime = sniffedWebm,
                    isSensitive = false,
                ),
            ),
        )
        assertEquals(
            "video/webm",
            resolvePickedMime(
                declaredMime = "application/octet-stream",
                extension = "webm",
                sniffedMime = sniffedWebm,
                isSensitive = false,
            ),
        )

        val bareEbmlHeader = byteArrayOf(
            0x1A.toByte(), 0x45.toByte(), 0xDF.toByte(), 0xA3.toByte(),
            0x9F.toByte(),
            0x42.toByte(), 0x86.toByte(), 0x81.toByte(), 0x01.toByte(),
            0x42.toByte(), 0xF7.toByte(), 0x81.toByte(), 0x01.toByte(),
            0x42.toByte(), 0xF2.toByte(), 0x81.toByte(),
        )
        assertEquals(16, bareEbmlHeader.size)
        val sniffedBareEbml = CaseEvidenceSupport.detectMimeFromMagicBytes(bareEbmlHeader)
        assertNull(sniffedBareEbml)

        assertEquals(
            "video/x-matroska",
            CaseEvidenceSupport.resolveEffectiveMime(
                declaredMime = null,
                extension = "mkv",
                sniffedMime = sniffedBareEbml,
                isSensitive = false,
            ),
        )
        assertEquals(
            "video/x-matroska",
            resolvePickedMime(
                declaredMime = "application/octet-stream",
                extension = "mkv",
                sniffedMime = sniffedBareEbml,
                isSensitive = false,
            ),
        )
        assertEquals(
            "video/webm",
            CaseEvidenceSupport.resolveEffectiveMime(
                declaredMime = "application/octet-stream",
                extension = "webm",
                sniffedMime = sniffedBareEbml,
                isSensitive = false,
            ),
        )
        assertEquals(
            "video/webm",
            resolvePickedMime(
                declaredMime = null,
                extension = "webm",
                sniffedMime = sniffedBareEbml,
                isSensitive = false,
            ),
        )
    }

    @Test
    fun testStaffPortalHelpersRolesTransitionsPrioritySlaSearchCsvAndPassword() {
        assertTrue(StaffPortalHelpers.isStaffPortalRole("counselor"))
        assertTrue(StaffPortalHelpers.isStaffPortalRole("school_staff"))
        assertTrue(StaffPortalHelpers.isStaffPortalRole("admin"))
        assertFalse(StaffPortalHelpers.isStaffPortalRole("student"))

        assertTrue(StaffPortalHelpers.isCaseResponderRole("counselor"))
        assertTrue(StaffPortalHelpers.isCaseResponderRole("school_staff"))
        assertFalse(StaffPortalHelpers.isCaseResponderRole("admin"))
        assertFalse(StaffPortalHelpers.isCaseResponderRole("student"))

        assertEquals(
            listOf(CaseStatus.ACCEPTED, CaseStatus.IN_PROGRESS, CaseStatus.CLOSED),
            StaffPortalHelpers.allowedCaseTransitions(CaseStatus.NEW),
        )
        assertEquals(
            listOf(CaseStatus.IN_PROGRESS, CaseStatus.PENDING_VERIFICATION, CaseStatus.CLOSED),
            StaffPortalHelpers.allowedCaseTransitions(CaseStatus.ACCEPTED),
        )
        assertEquals(
            listOf(CaseStatus.PENDING_VERIFICATION, CaseStatus.CLOSED),
            StaffPortalHelpers.allowedCaseTransitions(CaseStatus.IN_PROGRESS),
        )
        assertEquals(
            listOf(CaseStatus.IN_PROGRESS, CaseStatus.CLOSED),
            StaffPortalHelpers.allowedCaseTransitions(CaseStatus.PENDING_VERIFICATION),
        )
        assertEquals(
            emptyList<CaseStatus>(),
            StaffPortalHelpers.allowedCaseTransitions(CaseStatus.CLOSED),
        )

        fun makePriorityCase(
            id: String,
            lane: CaseLane,
            status: CaseStatus,
            slaDueAt: String?,
            createdAt: String,
        ): CaseItem = CaseItem(
            id = id,
            caseCode = "KB-$id",
            schoolId = "sch_1",
            reporterAnonCode = "HS-01",
            isWitness = false,
            category = CaseCategory.CYBERBULLYING,
            imminentDanger = lane == CaseLane.RED,
            repeated = false,
            sleepOrSchoolFear = false,
            lane = lane,
            status = status,
            escalatedToSchool = false,
            slaDueAt = slaDueAt,
            flaggedUnreliable = false,
            createdAt = createdAt,
            updatedAt = createdAt,
        )

        val closedRed = makePriorityCase(
            id = "closed_red",
            lane = CaseLane.RED,
            status = CaseStatus.CLOSED,
            slaDueAt = "2026-12-16T08:00:00Z",
            createdAt = "2026-12-16T07:00:00Z",
        )
        val openRedLaterSla = makePriorityCase(
            id = "red_later",
            lane = CaseLane.RED,
            status = CaseStatus.NEW,
            slaDueAt = "2026-12-16T09:00:00Z",
            createdAt = "2026-12-16T07:00:00Z",
        )
        val openRedEarlierSla = makePriorityCase(
            id = "red_earlier",
            lane = CaseLane.RED,
            status = CaseStatus.ACCEPTED,
            slaDueAt = "2026-12-16T08:30:00Z",
            createdAt = "2026-12-16T07:30:00Z",
        )
        val openRedNoSla = makePriorityCase(
            id = "red_no_sla",
            lane = CaseLane.RED,
            status = CaseStatus.NEW,
            slaDueAt = null,
            createdAt = "2026-12-16T06:00:00Z",
        )
        val openOrange = makePriorityCase(
            id = "orange_1",
            lane = CaseLane.ORANGE,
            status = CaseStatus.IN_PROGRESS,
            slaDueAt = "2026-12-16T10:00:00Z",
            createdAt = "2026-12-16T07:00:00Z",
        )
        val openGreen = makePriorityCase(
            id = "green_1",
            lane = CaseLane.GREEN,
            status = CaseStatus.NEW,
            slaDueAt = null,
            createdAt = "2026-12-16T07:00:00Z",
        )

        val sorted = StaffPortalHelpers.sortCasesByPriority(
            listOf(closedRed, openGreen, openRedNoSla, openOrange, openRedLaterSla, openRedEarlierSla),
        )
        assertEquals(
            listOf("red_earlier", "red_later", "red_no_sla", "orange_1", "green_1", "closed_red"),
            sorted.map { item -> item.id },
        )

        val nowMs = Instant.parse("2026-12-16T08:15:00Z").toEpochMilli()
        val warningSla = StaffPortalHelpers.computeSlaRemaining(openRedEarlierSla, nowMs)
        assertEquals(SlaState.WARNING, warningSla.state)
        assertEquals("Còn 15 phút", warningSla.label)

        val normalSla = StaffPortalHelpers.computeSlaRemaining(openOrange, nowMs)
        assertEquals(SlaState.NORMAL, normalSla.state)
        assertEquals("Còn 1 giờ 45 phút", normalSla.label)

        val overdueCase = openRedEarlierSla.copy(slaDueAt = "2026-12-16T07:00:00Z")
        val overdueSla = StaffPortalHelpers.computeSlaRemaining(overdueCase, nowMs)
        assertEquals(SlaState.OVERDUE, overdueSla.state)
        assertEquals("Quá hạn 1 giờ 15 phút", overdueSla.label)

        val closedSla = StaffPortalHelpers.computeSlaRemaining(closedRed, nowMs)
        assertEquals(SlaState.CLOSED, closedSla.state)
        assertEquals("Đã đóng", closedSla.label)

        val noneSla = StaffPortalHelpers.computeSlaRemaining(openGreen, nowMs)
        assertEquals(SlaState.NONE, noneSla.state)
        assertEquals("Chỉ lưu", noneSla.label)

        assertEquals(
            "da nang truong thpt nguyen du",
            StaffPortalHelpers.normalizeSearchText("Đà Nẵng Trường THPT Nguyễn Du"),
        )
        assertEquals("d", StaffPortalHelpers.normalizeSearchText("đ"))
        assertEquals("d", StaffPortalHelpers.normalizeSearchText("Đ"))

        val school = School(
            id = "sch_1",
            name = "THPT Nguyễn Du",
            level = "thpt",
            slaOrangeMins = 240,
            slaYellowMins = 1440,
            createdAt = "2026-12-01T00:00:00Z",
        )
        assertEquals("THCS", StaffPortalHelpers.formatSchoolLevel("thcs"))
        assertEquals("THPT", StaffPortalHelpers.formatSchoolLevel("thpt"))
        assertEquals("THPT Nguyễn Du (THPT)", StaffPortalHelpers.formatSchoolDisplay(school))
        assertEquals("THPT Nguyễn Du", StaffPortalHelpers.resolveSchoolName("sch_1", listOf(school), null))
        assertEquals(
            "THCS Lê Lợi",
            StaffPortalHelpers.resolveSchoolName(
                schoolId = "sch_2",
                schools = listOf(school),
                session = AuthSession(
                    userId = "u1",
                    username = "staff1",
                    name = "Staff",
                    role = "school_staff",
                    schoolId = "sch_2",
                    schoolName = "THCS Lê Lợi",
                    token = "t",
                    serverHost = "https://example.invalid",
                ),
            ),
        )
        assertEquals("Sáng (06:00–12:00)", StaffPortalHelpers.heatmapTimeBucketLabel("06-12"))
        assertEquals("Chiều (12:00–18:00)", StaffPortalHelpers.heatmapTimeBucketLabel("12-18"))
        assertEquals("Tối (18:00–22:00)", StaffPortalHelpers.heatmapTimeBucketLabel("18-22"))
        assertEquals("Đêm (22:00–06:00)", StaffPortalHelpers.heatmapTimeBucketLabel("22-06"))
        assertEquals("Chưa rõ giờ", StaffPortalHelpers.heatmapTimeBucketLabel("unknown"))

        assertEquals("'=SUM(A1:A2)", StaffPortalHelpers.sanitizeCsvCell("=SUM(A1:A2)"))
        assertEquals("'+cmd", StaffPortalHelpers.sanitizeCsvCell("+cmd"))
        assertEquals("'-2+3", StaffPortalHelpers.sanitizeCsvCell("-2+3"))
        assertEquals("'@IMPORT", StaffPortalHelpers.sanitizeCsvCell("@IMPORT"))
        assertEquals("'|cmd", StaffPortalHelpers.sanitizeCsvCell("|cmd"))
        assertEquals("'\u200b=1+2", StaffPortalHelpers.sanitizeCsvCell("\u200b=1+2"))
        assertEquals("'\ufeff+1+2", StaffPortalHelpers.sanitizeCsvCell("\ufeff+1+2"))
        assertEquals("\"'\t=1\"", StaffPortalHelpers.sanitizeCsvCell("\t=1"))
        assertEquals("\"'\r=1\"", StaffPortalHelpers.sanitizeCsvCell("\r=1"))
        assertEquals("\"a;b\"", StaffPortalHelpers.sanitizeCsvCell("a;b"))
        assertEquals("\"' =HYPERLINK(\"\"a\"\",\"\"b\"\")\"", StaffPortalHelpers.sanitizeCsvCell(" =HYPERLINK(\"a\",\"b\")"))
        assertEquals("\"Trường A, Quận 1\"", StaffPortalHelpers.sanitizeCsvCell("Trường A, Quận 1"))

        val csv = StaffPortalHelpers.buildAnalyticsCsv(
            schoolName = "=EVIL, School",
            days = 30,
            moodSummary = SchoolMoodSummary(
                schoolId = "sch_1",
                days = 30,
                minStudents = 5,
                sufficientSample = true,
                uniqueStudents = 12,
                daily = listOf(DailyMoodStat(date = "2026-12-15", avgMood = 3.75, checkinCount = 10)),
            ),
            heatmap = SchoolHeatmap(
                schoolId = "sch_1",
                days = 30,
                minReporters = 5,
                sufficientSample = true,
                distinctReporters = 6,
                totalCases = 10,
                byLocation = listOf(HeatmapBucket(key = "+Cổng trường", count = 4)),
                byTimeBucket = listOf(HeatmapBucket(key = "06-12", count = 6)),
                byCategory = listOf(HeatmapBucket(key = "cyberbullying", count = 5)),
            ),
            exportedAt = Instant.parse("2026-12-16T08:00:00Z"),
        )
        assertTrue(csv.startsWith("\uFEFF"))
        assertTrue(csv.contains("Trường,\"'=EVIL, School\""))
        assertTrue(csv.contains("15/12/2026,3.8,10"))
        assertTrue(csv.contains("Địa điểm,'+Cổng trường,4,40"))
        assertTrue(csv.contains("Khung giờ,Sáng (06:00–12:00),6,60"))
        assertTrue(csv.contains("Loại sự việc,Bắt nạt trên mạng,5,50"))

        val generatedPassword = StaffPortalHelpers.generateSecurePassword()
        assertEquals(14, generatedPassword.length)
        assertTrue(generatedPassword.any { ch -> ch in 'A'..'Z' })
        assertTrue(generatedPassword.any { ch -> ch in 'a'..'z' })
        assertTrue(generatedPassword.any { ch -> ch in '0'..'9' })
        assertTrue(generatedPassword.any { ch -> !ch.isLetterOrDigit() })
        assertTrue(generatedPassword.toByteArray(Charsets.UTF_8).size <= 72)

        assertEquals(4, StaffPortalHelpers.restorativeSteps.size)
        assertEquals(3, StaffPortalHelpers.staffQuickReplies.size)
    }

    @Test
    fun parabolicDomeMetricsMorphCleanlyFromParabolaToCircle() {
        val widthDp = 400f
        val heightDp = 860f
        val spanDp = introEmblemSpanDp(widthDp, heightDp)
        val densityPx = 3f

        val stage1 = computeParabolicDomeMetrics(
            viewportWidthDp = widthDp,
            viewportHeightDp = heightDp,
            spanDp = spanDp,
            densityPx = densityPx,
            frame = IntroMotionFrame(
                progress = 0f,
                offsetYDp = 14f,
                domeApexOffsetDp = 12f,
                domeRippleOffsetDp = 8f,
            ),
            isHighContrast = false,
        )
        val mid = computeParabolicDomeMetrics(
            viewportWidthDp = widthDp,
            viewportHeightDp = heightDp,
            spanDp = spanDp,
            densityPx = densityPx,
            frame = IntroMotionFrame(progress = 0.4f),
            isHighContrast = false,
        )
        val settlingStage2 = computeParabolicDomeMetrics(
            viewportWidthDp = widthDp,
            viewportHeightDp = heightDp,
            spanDp = spanDp,
            densityPx = densityPx,
            frame = IntroMotionFrame(progress = 1f, ringsReveal = 0.55f),
            isHighContrast = false,
        )
        val stage2 = computeParabolicDomeMetrics(
            viewportWidthDp = widthDp,
            viewportHeightDp = heightDp,
            spanDp = spanDp,
            densityPx = densityPx,
            frame = IntroMotionFrame(progress = 1f, ringsReveal = 1f, offsetYDp = -12f),
            isHighContrast = false,
        )
        val largeStage2 = computeParabolicDomeMetrics(
            viewportWidthDp = 768f,
            viewportHeightDp = 1024f,
            spanDp = introEmblemSpanDp(768f, 1024f),
            densityPx = densityPx,
            frame = IntroMotionFrame(progress = 1f, ringsReveal = 1f),
            isHighContrast = false,
        )

        assertEquals(0f, stage1.morph, 0.0001f)
        assertEquals(1f, stage1.tintWeight, 0.0001f)
        assertEquals(1f, stage1.waveAttenuation, 0.0001f)
        assertEquals(0f, stage1.aberrationPx, 0.0001f)
        assertTrue(stage1.parabolaHalfWidthPx > 0f)
        assertTrue(stage1.parabolaDomeHeightPx > 0f)
        assertTrue(stage1.bevelPx > 0f)
        assertTrue(stage1.thicknessPx > 0f)
        assertTrue(stage1.bottomPlaneYPx >= heightDp * densityPx + stage1.bevelPx)

        assertTrue(mid.morph in 0.01f..0.99f)
        assertTrue(mid.tintWeight in 0.01f..0.99f)
        assertTrue(mid.waveAttenuation in 0.01f..0.99f)
        assertTrue(mid.parabolaApexYPx < stage1.parabolaApexYPx)
        assertTrue(mid.aberrationPx >= 120f)
        assertTrue(settlingStage2.aberrationPx > 0f)
        assertTrue(settlingStage2.aberrationPx < mid.aberrationPx)

        assertEquals(1f, stage2.morph, 0.0001f)
        assertEquals(0f, stage2.tintWeight, 0.0001f)
        assertEquals(0f, stage2.waveAttenuation, 0.0001f)
        assertTrue(stage2.circleRadiusPx > 0f)
        assertTrue(stage2.circleCenterYPx < stage1.circleCenterYPx)
        assertTrue(stage2.bevelPx < stage1.bevelPx)
        assertTrue(stage2.thicknessPx < stage1.thicknessPx)
        assertTrue(largeStage2.thicknessPx > stage2.thicknessPx)
        assertEquals(0f, stage2.aberrationPx, 0.0001f)
    }

    @Test
    fun parabolicDampedOscillatorRingsDecaysAndSettlesCleanly() {
        val oscillator = ParabolicDampedOscillator()
        oscillator.triggerEntranceWave()
        assertTrue(oscillator.isOscillating)

        var earlyMinApex = 0.0
        var earlyMaxApex = 0.0
        var earlyMaxRipple = 0.0
        repeat(60) {
            oscillator.step(1.0 / 60.0)
            if (oscillator.apexOffsetDp < earlyMinApex) {
                earlyMinApex = oscillator.apexOffsetDp
            }
            if (oscillator.apexOffsetDp > earlyMaxApex) {
                earlyMaxApex = oscillator.apexOffsetDp
            }
            val absRipple = kotlin.math.abs(oscillator.rippleOffsetDp)
            if (absRipple > earlyMaxRipple) {
                earlyMaxRipple = absRipple
            }
        }
        assertTrue(earlyMinApex < -3.0)
        assertTrue(earlyMaxApex > 1.0)
        assertTrue(earlyMaxRipple > 2.0)

        var lateMaxApex = 0.0
        repeat(60) {
            oscillator.step(1.0 / 60.0)
            val absApex = kotlin.math.abs(oscillator.apexOffsetDp)
            if (absApex > lateMaxApex) {
                lateMaxApex = absApex
            }
        }
        assertTrue(lateMaxApex < kotlin.math.abs(earlyMinApex))

        repeat(180) {
            oscillator.step(1.0 / 60.0)
        }
        assertFalse(oscillator.isOscillating)
        assertEquals(0.0, oscillator.apexOffsetDp, 0.0001)
        assertEquals(0.0, oscillator.rippleOffsetDp, 0.0001)
        assertEquals(0.0, oscillator.waveCenterNorm, 0.0001)

        oscillator.triggerTouchWave(0.72)
        assertEquals(0.72, oscillator.waveCenterNorm, 0.0001)
        repeat(240) {
            oscillator.step(1.0 / 60.0)
        }
        assertFalse(oscillator.isOscillating)
        assertEquals(0.0, oscillator.waveCenterNorm, 0.0001)

        val shifted = evaluateParabolicWaveShiftPx(
            normalizedX = 0f,
            apexBouncePx = 18f,
            ripplePx = 9f,
            waveCenterNorm = 0f,
            waveAttenuation = 1f,
        )
        assertEquals(27f, shifted, 0.01f)
        assertEquals(
            0f,
            evaluateParabolicWaveShiftPx(
                normalizedX = 0f,
                apexBouncePx = 18f,
                ripplePx = 9f,
                waveCenterNorm = 0f,
                waveAttenuation = 0f,
            ),
            0.0001f,
        )

        val engine = IntroMotionEngine()
        engine.triggerDomeEntranceWave()
        assertFalse(engine.isSettled)
        engine.step(1.0 / 60.0)
        assertTrue(
            kotlin.math.abs(engine.currentFrame.domeApexOffsetDp) > 0.01f ||
                kotlin.math.abs(engine.currentFrame.domeRippleOffsetDp) > 0.01f,
        )
        engine.setReduceMotion(true)
        assertTrue(engine.isSettled)
        assertEquals(0f, engine.currentFrame.domeApexOffsetDp, 0.0001f)
        assertEquals(0f, engine.currentFrame.domeRippleOffsetDp, 0.0001f)

        val holdEngine = IntroMotionEngine()
        holdEngine.dragChanged(
            startLocationDp = androidx.compose.ui.geometry.Offset(320f, 760f),
            translationDp = androidx.compose.ui.geometry.Offset.Zero,
            viewportWidthDp = 400f,
            viewportHeightDp = 860f,
        )
        assertTrue(holdEngine.shouldRunFrameLoop())
        assertTrue(holdEngine.step(1.0 / 60.0))
        assertTrue(
            kotlin.math.abs(holdEngine.currentFrame.domeApexOffsetDp) > 0.01f ||
                kotlin.math.abs(holdEngine.currentFrame.domeRippleOffsetDp) > 0.01f,
        )
        assertEquals(0f, holdEngine.progress, 0.0001f)

        holdEngine.dragChanged(
            startLocationDp = androidx.compose.ui.geometry.Offset(200f, 760f),
            translationDp = androidx.compose.ui.geometry.Offset(0f, 60f),
            viewportWidthDp = 400f,
            viewportHeightDp = 860f,
        )
        assertTrue(holdEngine.step(1.0 / 60.0))
        assertTrue(holdEngine.offsetYDp > 0f)
        holdEngine.dragEnded(
            translationDp = androidx.compose.ui.geometry.Offset(0f, 60f),
            predictedDp = androidx.compose.ui.geometry.Offset(0f, 60f),
            velocityDp = androidx.compose.ui.geometry.Offset.Zero,
            viewportWidthDp = 400f,
            viewportHeightDp = 860f,
        )
        var minReboundApex = 0f
        repeat(20) {
            holdEngine.step(1.0 / 60.0)
            if (holdEngine.currentFrame.domeApexOffsetDp < minReboundApex) {
                minReboundApex = holdEngine.currentFrame.domeApexOffsetDp
            }
        }
        assertTrue(minReboundApex < -1.0f)
    }

    @Test
    fun testBinaryHorizonSlowFrameTrackerIgnoresIdleCoastingAndDegradesAfterThreeActiveSlowFrames() {
        val tracker = BinaryHorizonSlowFrameTracker()
        val thirtyHzFrameNanos = 33_333_333L
        val slowActiveFrameNanos = 35_000_000L
        val fastActiveFrameNanos = 16_000_000L

        repeat(10) {
            assertFalse(
                tracker.recordFrame(
                    frameDurationNanos = thirtyHzFrameNanos,
                    isActivelyAnimating = false,
                ),
            )
            assertEquals(0, tracker.consecutiveSlowFrames)
        }

        assertFalse(tracker.recordFrame(slowActiveFrameNanos, isActivelyAnimating = true))
        assertFalse(tracker.recordFrame(slowActiveFrameNanos, isActivelyAnimating = true))
        assertEquals(2, tracker.consecutiveSlowFrames)

        assertFalse(tracker.recordFrame(thirtyHzFrameNanos, isActivelyAnimating = false))
        assertEquals(0, tracker.consecutiveSlowFrames)

        assertFalse(tracker.recordFrame(slowActiveFrameNanos, isActivelyAnimating = true))
        assertFalse(tracker.recordFrame(slowActiveFrameNanos, isActivelyAnimating = true))
        assertFalse(tracker.recordFrame(fastActiveFrameNanos, isActivelyAnimating = true))
        assertEquals(0, tracker.consecutiveSlowFrames)

        assertFalse(tracker.recordFrame(slowActiveFrameNanos, isActivelyAnimating = true))
        assertFalse(tracker.recordFrame(slowActiveFrameNanos, isActivelyAnimating = true))
        assertTrue(tracker.recordFrame(slowActiveFrameNanos, isActivelyAnimating = true))
        assertEquals(3, tracker.consecutiveSlowFrames)
    }

    @Test
    fun testCaseTextFormatLruRetainsHotEntriesAndHandlesDefaultTimezoneSwitch() {
        CaseTextFormat.clearCachesForTesting()
        val baseEpochSecond = Instant.parse("2026-01-01T00:00:00Z").epochSecond
        val hotTimestamp = Instant.ofEpochSecond(baseEpochSecond).toString()
        val coldTimestamp = Instant.ofEpochSecond(baseEpochSecond + 1L).toString()

        assertNotNull(CaseTextFormat.parseTimestamp(hotTimestamp))
        assertNotNull(CaseTextFormat.parseTimestamp(coldTimestamp))

        for (offset in 2..2048) {
            if (offset == 1000) {
                assertNotNull(CaseTextFormat.parseTimestamp(hotTimestamp))
            }
            val candidate = Instant.ofEpochSecond(baseEpochSecond + offset.toLong()).toString()
            assertNotNull(CaseTextFormat.parseTimestamp(candidate))
        }

        assertEquals(2048, CaseTextFormat.parsedCacheSizeForTesting())
        assertTrue(CaseTextFormat.isTimestampCachedForTesting(hotTimestamp))
        assertFalse(CaseTextFormat.isTimestampCachedForTesting(coldTimestamp))

        val originalTimeZone = TimeZone.getDefault()
        try {
            val sampleInstant = Instant.parse("2026-12-06T05:30:00Z")
            val expectedUtcFormatted = CaseTextFormat.shortTimestamp(sampleInstant, ZoneId.of("Z"))
            val expectedVietnamFormatted = CaseTextFormat.shortTimestamp(sampleInstant, ZoneId.of("+07:00"))
            assertNotEquals(expectedUtcFormatted, expectedVietnamFormatted)

            TimeZone.setDefault(TimeZone.getTimeZone("UTC"))
            val utcDefaultFormatted = CaseTextFormat.shortTimestamp(sampleInstant)
            assertEquals(expectedUtcFormatted, utcDefaultFormatted)

            TimeZone.setDefault(TimeZone.getTimeZone("Asia/Ho_Chi_Minh"))
            val vietnamDefaultFormatted = CaseTextFormat.shortTimestamp(sampleInstant)
            assertEquals(expectedVietnamFormatted, vietnamDefaultFormatted)
            assertEquals(
                "2 phút trước",
                CaseTextFormat.relativeTimestamp(
                    instant = sampleInstant,
                    referenceInstant = sampleInstant.plusSeconds(120L),
                    zoneId = OccurredAtFormatter.vietnamZone,
                ),
            )
        } finally {
            TimeZone.setDefault(originalTimeZone)
        }
    }

    @Test
    fun testChatSpamGuardRecoversFromBackwardClockJump() {
        var currentTimeMs = 5_000_000L
        val guard = ChatSpamGuard(
            minimumIntervalMs = 1_000L,
            burstLimit = 3,
            burstWindowMs = 10_000L,
            duplicateWindowMs = 5_000L,
            clockMillis = { currentTimeMs },
        )

        guard.recordSent("Tin 1")
        currentTimeMs = 5_001_500L
        guard.recordSent("Tin 2")
        currentTimeMs = 5_003_000L
        guard.recordSent("Tin 3")

        currentTimeMs = 5_003_500L
        assertTrue(guard.evaluate("Tin 4") is SpamCheckResult.Blocked)
        guard.applyServerCooldown(8)

        currentTimeMs = 1_400_000L
        assertEquals(15, guard.remainingCooldownSeconds())
        val clampedBlock = guard.evaluate("Tin mới") as SpamCheckResult.Blocked
        assertEquals(15, clampedBlock.retryAfterSeconds)

        currentTimeMs = 1_415_000L
        assertEquals(0, guard.remainingCooldownSeconds())
        assertEquals(SpamCheckResult.Allowed, guard.evaluate("Tin 3"))

        currentTimeMs = 2_000_000L
        guard.recordSent("Alpha")
        currentTimeMs = 2_001_500L
        guard.recordSent("Beta")
        currentTimeMs = 2_003_000L
        guard.recordSent("Gamma")

        currentTimeMs = 1_900_000L
        assertEquals(0, guard.remainingCooldownSeconds())
        assertEquals(SpamCheckResult.Allowed, guard.evaluate("Gamma"))
    }

    @Test
    fun testPhysicsEnginesResistNonFiniteDeltaSeconds() {
        val oscillator = ParabolicDampedOscillator()
        oscillator.triggerEntranceWave()
        assertTrue(oscillator.step(1.0 / 60.0))
        val expectedApex = oscillator.apexOffsetDp
        val expectedRipple = oscillator.rippleOffsetDp
        val expectedCenter = oscillator.waveCenterNorm

        for (badDelta in doubleArrayOf(Double.NaN, Double.POSITIVE_INFINITY, Double.NEGATIVE_INFINITY, 0.0, -0.016)) {
            assertTrue(oscillator.step(badDelta))
            assertTrue(oscillator.apexOffsetDp.isFinite())
            assertTrue(oscillator.rippleOffsetDp.isFinite())
            assertTrue(oscillator.waveCenterNorm.isFinite())
            assertEquals(expectedApex, oscillator.apexOffsetDp, 0.0)
            assertEquals(expectedRipple, oscillator.rippleOffsetDp, 0.0)
            assertEquals(expectedCenter, oscillator.waveCenterNorm, 0.0)
        }
        assertTrue(oscillator.step(1.0 / 60.0))
        assertTrue(oscillator.apexOffsetDp.isFinite())

        val engine = IntroMotionEngine()
        engine.triggerDomeEntranceWave()
        assertTrue(engine.step(1.0 / 60.0))
        val frameBeforeBadSteps = engine.currentFrame
        for (badDelta in doubleArrayOf(Double.NaN, Double.POSITIVE_INFINITY, Double.NEGATIVE_INFINITY, 0.0, -0.1)) {
            assertTrue(engine.step(badDelta))
            assertEquals(frameBeforeBadSteps, engine.currentFrame)
            assertTrue(engine.currentFrame.progress.isFinite())
            assertTrue(engine.currentFrame.domeApexOffsetDp.isFinite())
            assertTrue(engine.currentFrame.domeRippleOffsetDp.isFinite())
        }

        val driver = BinaryHorizonDriver()
        driver.pulse(0.4f, 0.6f)
        driver.advanceFrame(1f / 60f)
        val savedTime = driver.timeSeconds
        val savedIntro = driver.introProgress
        val savedTouch = driver.touchStrength
        assertTrue(savedTime > 0f)
        assertTrue(savedIntro > 0f)
        assertTrue(savedTouch > 0f)

        for (badDelta in floatArrayOf(Float.NaN, Float.POSITIVE_INFINITY, Float.NEGATIVE_INFINITY, 0f, -0.016f)) {
            driver.advanceFrame(badDelta)
            assertTrue(driver.timeSeconds.isFinite())
            assertTrue(driver.introProgress.isFinite())
            assertTrue(driver.touchStrength.isFinite())
            assertEquals(savedTime, driver.timeSeconds, 0f)
            assertEquals(savedIntro, driver.introProgress, 0f)
            assertEquals(savedTouch, driver.touchStrength, 0f)
        }

        driver.advanceFrame(1f / 60f)
        assertTrue(driver.timeSeconds > savedTime)
        assertTrue(driver.timeSeconds.isFinite())
    }

    @Test
    fun testBinaryHorizonWarmupFramesAndAccessibleBannerTimeout() {
        val tracker = BinaryHorizonSlowFrameTracker(
            warmupFrames = BinaryHorizonSlowFrameTracker.defaultWarmupFrames,
        )
        val slowActiveFrameNanos = 40_000_000L

        repeat(BinaryHorizonSlowFrameTracker.defaultWarmupFrames) {
            assertFalse(tracker.recordFrame(slowActiveFrameNanos, isActivelyAnimating = true))
            assertEquals(0, tracker.consecutiveSlowFrames)
        }
        assertFalse(tracker.recordFrame(slowActiveFrameNanos, isActivelyAnimating = true))
        assertFalse(tracker.recordFrame(slowActiveFrameNanos, isActivelyAnimating = true))
        assertTrue(tracker.recordFrame(slowActiveFrameNanos, isActivelyAnimating = true))

        assertEquals(4_500L, resolveBannerAutoDismissTimeoutMillis(null))
        val extendedAccessibilityManager = object : AccessibilityManager {
            override fun calculateRecommendedTimeoutMillis(
                originalTimeoutMillis: Long,
                containsIcons: Boolean,
                containsText: Boolean,
                containsControls: Boolean,
            ): Long {
                assertTrue(containsIcons && containsText && containsControls)
                return originalTimeoutMillis * 3L
            }
        }
        assertEquals(13_500L, resolveBannerAutoDismissTimeoutMillis(extendedAccessibilityManager))

        val shorterAccessibilityManager = object : AccessibilityManager {
            override fun calculateRecommendedTimeoutMillis(
                originalTimeoutMillis: Long,
                containsIcons: Boolean,
                containsText: Boolean,
                containsControls: Boolean,
            ): Long = 1_000L
        }
        assertEquals(4_500L, resolveBannerAutoDismissTimeoutMillis(shorterAccessibilityManager))
    }
}
