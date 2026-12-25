import Foundation
import SwiftUI
import UIKit
import XCTest
@testable import KeBen

final class CaseTriageAndFormatTests: XCTestCase {
    func testReportConfirmationPreservesEmergencySupportEvenForUnexpectedLane() {
        func report(_ lane: CaseLane, _ category: CaseCategory) -> CaseItem {
            CaseItem(
                id: "report", case_code: "KB-1", school_id: "school", reporter_anon_code: "anon",
                is_witness: false, category: category, imminent_danger: false, repeated: false,
                sleep_or_school_fear: false, lane: lane, status: .new, escalated_to_school: false,
                flagged_unreliable: false, created_at: "", updated_at: ""
            )
        }
        XCTAssertTrue(report(.red, .other).needsEmergencySupport)
        XCTAssertTrue(report(.yellow, .selfHarm).needsEmergencySupport)
        XCTAssertFalse(report(.yellow, .other).needsEmergencySupport)
    }

    func testMoodShieldMirrorsTheFiveLevelsAndRestsWithASofterExpression() {
        let poses = (1...5).map { ShieldReaction.mood($0).pose }
        XCTAssertEqual(poses.map(\.smileCurve), [-1, -0.5, 0, 0.5, 1])
        XCTAssertEqual(poses.map(\.bodyTiltDegrees), [-5, -5, 0, 0, 0])
        XCTAssertEqual(ShieldReaction.mood(nil).pose, ShieldReaction.breathe.pose)
    }

    func testMoodSpectrumScaleMapsLevelsCoordinatesAndAccessibilitySteps() {
        XCTAssertEqual((1...5).map(MoodSpectrumScale.progress(forLevel:)), [0, 0.25, 0.5, 0.75, 1])
        XCTAssertEqual(MoodSpectrumScale.level(forProgress: -0.4), 1)
        XCTAssertEqual(MoodSpectrumScale.level(forProgress: 0.12), 1)
        XCTAssertEqual(MoodSpectrumScale.level(forProgress: 0.13), 2)
        XCTAssertEqual(MoodSpectrumScale.level(forProgress: 0.5), 3)
        XCTAssertEqual(MoodSpectrumScale.level(forProgress: 0.88), 5)
        XCTAssertEqual(MoodSpectrumScale.level(forProgress: 1.5), 5)

        let ltrStart = MoodSpectrumScale.centerX(forProgress: 0, width: 300, inset: 26, isRTL: false)
        let ltrEnd = MoodSpectrumScale.centerX(forProgress: 1, width: 300, inset: 26, isRTL: false)
        XCTAssertEqual(ltrStart, 26, accuracy: 0.001)
        XCTAssertEqual(ltrEnd, 274, accuracy: 0.001)
        XCTAssertEqual(MoodSpectrumScale.progress(forX: 26, width: 300, inset: 26, isRTL: false), 0, accuracy: 0.001)
        XCTAssertEqual(MoodSpectrumScale.progress(forX: 26, width: 300, inset: 26, isRTL: true), 1, accuracy: 0.001)
        XCTAssertEqual(MoodSpectrumScale.progress(forX: 150, width: 0, inset: 26, isRTL: false), 0.5, accuracy: 0.001)

        XCTAssertEqual(MoodSpectrumScale.adjustedLevel(from: nil, increment: true), 3)
        XCTAssertEqual(MoodSpectrumScale.adjustedLevel(from: nil, increment: false), 3)
        XCTAssertEqual(MoodSpectrumScale.adjustedLevel(from: 1, increment: false), 1)
        XCTAssertEqual(MoodSpectrumScale.adjustedLevel(from: 5, increment: true), 5)
        XCTAssertEqual(MoodSpectrumScale.adjustedLevel(from: 3, increment: true), 4)
        XCTAssertEqual(MoodSpectrumScale.adjustedLevel(from: 3, increment: false), 2)
        XCTAssertEqual(MoodSpectrumScale.continuousLevel(forProgress: -0.2), 1, accuracy: 0.001)
        XCTAssertEqual(MoodSpectrumScale.continuousLevel(forProgress: 0.5), 3, accuracy: 0.001)
        XCTAssertEqual(MoodSpectrumScale.continuousLevel(forProgress: 1.4), 5, accuracy: 0.001)
    }

    func testMoodWeatherMorphStateMatchesFiveKeyframesAndClampsBounds() {
        let storm = MoodWeatherMorphState(level: 0.2)
        XCTAssertEqual(storm.level, 1.0, accuracy: 0.001)
        XCTAssertEqual(storm.cloudAlpha, 1.0, accuracy: 0.001)
        XCTAssertEqual(storm.boltAlpha, 1.0, accuracy: 0.001)
        XCTAssertEqual(storm.sunAlpha, 0.0, accuracy: 0.001)
        XCTAssertEqual(storm.raindrops[0].opacity, 1.0, accuracy: 0.001)
        XCTAssertEqual(storm.raindrops[1].opacity, 0.0, accuracy: 0.001)
        XCTAssertEqual(storm.raindrops[2].opacity, 1.0, accuracy: 0.001)

        let rain = MoodWeatherMorphState(level: 2.0)
        XCTAssertEqual(rain.cloudAlpha, 1.0, accuracy: 0.001)
        XCTAssertEqual(rain.boltAlpha, 0.0, accuracy: 0.001)
        XCTAssertTrue(rain.raindrops.allSatisfy { $0.opacity > 0.99 })

        let calmCloud = MoodWeatherMorphState(level: 3.0)
        XCTAssertEqual(calmCloud.cloudAlpha, 1.0, accuracy: 0.001)
        XCTAssertEqual(calmCloud.cloudCenterX, 0.5, accuracy: 0.001)
        XCTAssertEqual(calmCloud.sunAlpha, 0.0, accuracy: 0.001)
        XCTAssertTrue(calmCloud.raindrops.allSatisfy { $0.opacity == 0.0 })

        let partlySunny = MoodWeatherMorphState(level: 4.0)
        XCTAssertEqual(partlySunny.cloudAlpha, 1.0, accuracy: 0.001)
        XCTAssertEqual(partlySunny.sunAlpha, 1.0, accuracy: 0.001)
        XCTAssertGreaterThan(partlySunny.rayLength, 0.05)
        XCTAssertEqual(partlySunny.sunCutoutFillAlpha, 1.0, accuracy: 0.001)

        let fullSun = MoodWeatherMorphState(level: 6.5)
        XCTAssertEqual(fullSun.level, 5.0, accuracy: 0.001)
        XCTAssertEqual(fullSun.cloudAlpha, 0.0, accuracy: 0.001)
        XCTAssertEqual(fullSun.sunAlpha, 1.0, accuracy: 0.001)
        XCTAssertEqual(fullSun.sunCenterX, 0.5, accuracy: 0.001)
        XCTAssertEqual(fullSun.sunCenterY, 0.5, accuracy: 0.001)
        XCTAssertEqual(fullSun.sunCutoutFillAlpha, 0.0, accuracy: 0.001)
    }

    func testClassifyLaneMatchesBackendMatrix() {
        for category in CaseCategory.allCases {
            for imminentDanger in [false, true] {
                for repeated in [false, true] {
                    for sleepOrSchoolFear in [false, true] {
                        for isWitness in [false, true] {
                            for saveOnly in [false, true] {
                                let expected: CaseLane
                                if imminentDanger || category == .selfHarm || category == .sensitiveMedia {
                                    expected = .red
                                } else if category == .physicalAssault || (repeated && sleepOrSchoolFear) {
                                    expected = .orange
                                } else if saveOnly {
                                    expected = .green
                                } else if repeated || sleepOrSchoolFear || isWitness ||
                                    category == .cyberbullying || category == .isolation || category == .witness {
                                    expected = .yellow
                                } else {
                                    expected = .green
                                }

                                let actual = CaseTriageClassifier.classifyLane(
                                    category: category,
                                    isWitness: isWitness,
                                    imminentDanger: imminentDanger,
                                    repeated: repeated,
                                    sleepOrSchoolFear: sleepOrSchoolFear,
                                    saveOnly: saveOnly
                                )
                                XCTAssertEqual(
                                    actual,
                                    expected,
                                    "Mismatch for category=\(category.rawValue) imminent=\(imminentDanger) repeated=\(repeated) sleep=\(sleepOrSchoolFear) witness=\(isWitness) saveOnly=\(saveOnly)"
                                )
                            }
                        }
                    }
                }
            }
        }
    }

    func testClassifyLaneSensitiveAttachmentEscalatesToRed() {
        let lane = CaseTriageClassifier.classifyLane(
            category: .other,
            isWitness: false,
            imminentDanger: false,
            repeated: false,
            sleepOrSchoolFear: false,
            saveOnly: true,
            hasSensitiveUnder18Attachment: true
        )
        XCTAssertEqual(lane, .red)
    }

    func testOccurredAtLocalRFC3339PreservesVietnamHourAndParsesInCaseTextFormat() {
        let vietnamTimeZone = TimeZone(secondsFromGMT: 7 * 3600)!
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = vietnamTimeZone

        let reference = calendar.date(from: DateComponents(year: 2026, month: 12, day: 4, hour: 15, minute: 30))!
        let morningDate = OccurredAtFormatter.dateForTimeBucketPreset(hour: 9, referenceDate: reference, timeZone: vietnamTimeZone)
        let morningISO = OccurredAtFormatter.formatLocalRFC3339(morningDate, timeZone: vietnamTimeZone)
        XCTAssertEqual(morningISO, "2026-12-04T09:00:00+07:00")
        XCTAssertNotNil(CaseTextFormat.parseTimestamp(morningISO))

        let eveningDate = OccurredAtFormatter.dateForTimeBucketPreset(hour: 20, referenceDate: reference, timeZone: vietnamTimeZone)
        let eveningISO = OccurredAtFormatter.formatLocalRFC3339(eveningDate, timeZone: vietnamTimeZone)
        XCTAssertEqual(eveningISO, "2026-12-03T20:00:00+07:00")
        XCTAssertNotNil(CaseTextFormat.parseTimestamp(eveningISO))
    }

    func testTimeBucketPresetsDefaultToVietnamTimezone() {
        let vietnamTimeZone = TimeZone(identifier: "Asia/Ho_Chi_Minh")!
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = vietnamTimeZone

        let reference = calendar.date(from: DateComponents(year: 2026, month: 12, day: 4, hour: 15, minute: 30))!
        for (hour, expected) in [
            (9, "2026-12-04T09:00:00+07:00"),
            (14, "2026-12-04T14:00:00+07:00"),
            (20, "2026-12-03T20:00:00+07:00"),
            (23, "2026-12-03T23:00:00+07:00"),
        ] {
            let presetDate = OccurredAtFormatter.dateForTimeBucketPreset(hour: hour, referenceDate: reference)
            let formatted = OccurredAtFormatter.formatLocalRFC3339(presetDate)
            XCTAssertEqual(formatted, expected)
        }
    }

    func testShortTimestampFormatsISOWithFallbackForLegacyNotes() {
        XCTAssertEqual(CaseTextFormat.shortTimestamp("Sáng nay giờ ra chơi"), "Sáng nay giờ ra chơi")
        let formatted = CaseTextFormat.shortTimestamp("2026-12-04T09:00:00+07:00")
        XCTAssertNotEqual(formatted, "2026-12-04T09:00:00+07:00")
        XCTAssertFalse(formatted.isEmpty)
    }

    func testAuthSessionV2FallbackDecoding() throws {
        let legacyJSON = """
        {
          "userID": "usr_1",
          "username": "hs01",
          "name": "Học sinh 01",
          "token": "tok_123",
          "serverHost": "http://localhost:8080"
        }
        """.data(using: .utf8)!

        let session = try JSONDecoder().decode(AuthSession.self, from: legacyJSON)
        XCTAssertEqual(session.role, "student")
        XCTAssertEqual(session.prefs, UserPreferences())
        XCTAssertNil(session.schoolID)
        XCTAssertNil(session.anonCode)
    }

    func testCaseAttachmentSensitiveUnder18Decoding() throws {
        let jsonTrue = """
        {
          "id": "att_1",
          "case_id": "case_1",
          "sha256_hash": "abcd",
          "sensitive_under_18": true,
          "created_at": "2026-12-04T09:00:00Z"
        }
        """.data(using: .utf8)!
        let attachmentWithSensitiveTrue = try JSONDecoder().decode(CaseAttachment.self, from: jsonTrue)
        XCTAssertTrue(attachmentWithSensitiveTrue.isSensitiveUnder18)

        let jsonOmitted = """
        {
          "id": "att_2",
          "case_id": "case_1",
          "sha256_hash": "efgh",
          "file_path": "evidence/case_1/att_2",
          "created_at": "2026-12-04T09:00:00Z"
        }
        """.data(using: .utf8)!
        let attachmentWithSensitiveOmitted = try JSONDecoder().decode(CaseAttachment.self, from: jsonOmitted)
        XCTAssertFalse(attachmentWithSensitiveOmitted.isSensitiveUnder18)
    }

    func testCaseItemWithLanePreservesAllOtherFields() throws {
        let detailJSON = """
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
        """.data(using: .utf8)!

        let detail = try JSONDecoder().decode(CaseDetail.self, from: detailJSON)
        XCTAssertEqual(detail.caseItem.lane, .green)
        let promoted = detail.caseItem.withLane(.red)
        XCTAssertEqual(promoted.lane, .red)
        XCTAssertEqual(promoted.case_code, "KB-0001")
        XCTAssertEqual(promoted.id, "case_1")
        XCTAssertEqual(promoted.assigned_to_name, "Cô Minh")
    }

    func testCaseItemResilientEnumFallbackDecoding() throws {
        let futureCaseJSON = """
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
        """.data(using: .utf8)!

        let decoded = try JSONDecoder().decode(CaseItem.self, from: futureCaseJSON)
        XCTAssertEqual(decoded.category, .other)
        XCTAssertEqual(decoded.lane, .yellow)
        XCTAssertEqual(decoded.status, .inProgress)
    }

    func testHoldButtonMotionTracksHoldDrainInterruptAndPulse() {
        var motion = HoldButtonMotion()
        let start = Date(timeIntervalSinceReferenceDate: 1000)

        motion.startHold(at: start, holdDuration: 2.5)
        XCTAssertEqual(motion.phase, .holding)
        XCTAssertEqual(motion.progress(at: start.addingTimeInterval(1.25)), 0.5, accuracy: 0.001)

        let releaseAt = start.addingTimeInterval(1.25)
        motion.startRelease(at: releaseAt)
        XCTAssertEqual(motion.phase, .idle)
        let midDrain = motion.progress(at: releaseAt.addingTimeInterval(0.1))
        XCTAssertEqual(midDrain, 0.0625, accuracy: 0.001)

        let reholdAt = releaseAt.addingTimeInterval(0.1)
        motion.startHold(at: reholdAt, holdDuration: 2.5)
        XCTAssertEqual(motion.fromProgress, midDrain, accuracy: 0.001)
        XCTAssertEqual(motion.progress(at: reholdAt), midDrain, accuracy: 0.001)

        let doneAt = reholdAt.addingTimeInterval(2.5)
        motion.complete(at: doneAt)
        XCTAssertEqual(motion.phase, .done)
        XCTAssertEqual(motion.progress(at: doneAt), 1.0, accuracy: 0.001)
        XCTAssertNotNil(motion.pulseFraction(at: doneAt.addingTimeInterval(0.2)))
        XCTAssertNil(motion.pulseFraction(at: doneAt.addingTimeInterval(0.7)))

        let resetAt = doneAt.addingTimeInterval(1.2)
        motion.reset(at: resetAt)
        XCTAssertEqual(motion.phase, .idle)
        XCTAssertEqual(motion.progress(at: resetAt.addingTimeInterval(0.25)), 0.0, accuracy: 0.001)
    }

    @MainActor
    func testShieldWatchDriverPeeksOnTypingLooksAwayOnPauseAndDodgesPointer() async throws {
        var now: TimeInterval = 100.0
        let timings = ShieldAnimationTimings(
            stopTypingDelay: .milliseconds(30),
            focusIdleDelay: .milliseconds(45),
            wanderAwayDelay: .milliseconds(50),
            unfocusGraceDelay: .milliseconds(25),
            hoverSettleDelay: .milliseconds(25),
            tapSettleDelay: .milliseconds(30),
            hoverDodgeCooldown: 0.4,
            blinkCloseDuration: .milliseconds(10),
            blinkOpenDuration: .milliseconds(10),
            blinkPauseDuration: .milliseconds(10),
            bobReleaseDelay: .milliseconds(15)
        )
        let driver = ShieldWatchDriver(timings: timings, nowProvider: { now })
        driver.configure(motionEnabled: true, idleEnabled: false)

        driver.updateWatch(ShieldPasswordWatchState(isFocused: true, characterCount: 1, revealed: false))
        XCTAssertTrue(driver.isPeeking)
        XCTAssertGreaterThan(driver.pose.eyeOffset.height, 0)
        let firstEyeX = driver.pose.eyeOffset.width

        driver.updateWatch(ShieldPasswordWatchState(isFocused: true, characterCount: 16, revealed: false))
        XCTAssertTrue(driver.isPeeking)
        XCTAssertGreaterThan(driver.pose.eyeOffset.width, firstEyeX)

        try await Task.sleep(for: .milliseconds(200))
        XCTAssertFalse(driver.isPeeking)
        XCTAssertTrue(driver.isLookingAway)
        XCTAssertLessThan(driver.pose.eyeOffset.height, 0)
        XCTAssertLessThan(driver.pose.smileScaleX, 1.0)

        driver.updateWatch(ShieldPasswordWatchState(isFocused: true, characterCount: 17, revealed: false))
        XCTAssertTrue(driver.isPeeking)
        XCTAssertGreaterThan(driver.pose.eyeOffset.height, 0)

        now += 1.0
        driver.hoverMoved(offsetX: 20)
        XCTAssertTrue(driver.isLookingAway)
        XCTAssertLessThan(driver.pose.eyeOffset.width, 0)
        XCTAssertLessThan(driver.pose.eyeOffset.height, 0)

        now += 0.5
        driver.hoverMoved(offsetX: -24)
        XCTAssertGreaterThan(driver.pose.eyeOffset.width, 0)

        driver.updateWatch(ShieldPasswordWatchState(isFocused: false, characterCount: 17, revealed: false))
        driver.updateWatch(ShieldPasswordWatchState(isFocused: true, characterCount: 17, revealed: true))
        XCTAssertEqual(driver.pose.eyeScaleY, 0.12, accuracy: 0.001)

        driver.updateWatch(ShieldPasswordWatchState(isFocused: false, characterCount: 17, revealed: false))
        driver.hoverEnded()
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(driver.pose, .neutral)

        driver.configure(motionEnabled: false, idleEnabled: false)
        driver.updateWatch(ShieldPasswordWatchState(isFocused: true, characterCount: 5, revealed: false))
        XCTAssertEqual(driver.pose, .neutral)
        driver.stop()
    }

    func testRelativeTimestampCoversVietnameseBucketsAndFallbacks() throws {
        let reference = try XCTUnwrap(CaseTextFormat.parseTimestamp("2026-12-06T12:00:00+07:00"))

        XCTAssertEqual(
            CaseTextFormat.relativeTimestamp("2026-12-06T11:59:45+07:00", relativeTo: reference),
            "Vừa xong"
        )
        XCTAssertEqual(
            CaseTextFormat.relativeTimestamp("2026-12-06T11:48:00+07:00", relativeTo: reference),
            "12 phút trước"
        )
        XCTAssertEqual(
            CaseTextFormat.relativeTimestamp("2026-12-06T07:00:00+07:00", relativeTo: reference),
            "5 giờ trước"
        )
        XCTAssertEqual(
            CaseTextFormat.relativeTimestamp("2026-12-05T06:00:00+07:00", relativeTo: reference),
            "Hôm qua"
        )
        XCTAssertEqual(
            CaseTextFormat.relativeTimestamp("2026-12-02T11:00:00+07:00", relativeTo: reference),
            "4 ngày trước"
        )

        let olderRaw = "2026-11-26T10:00:00+07:00"
        XCTAssertEqual(
            CaseTextFormat.relativeTimestamp(olderRaw, relativeTo: reference),
            CaseTextFormat.shortTimestamp(olderRaw)
        )

        let futureRaw = "2026-12-06T12:10:00+07:00"
        XCTAssertEqual(
            CaseTextFormat.relativeTimestamp(futureRaw, relativeTo: reference),
            CaseTextFormat.shortTimestamp(futureRaw)
        )

        XCTAssertEqual(CaseTextFormat.relativeTimestamp("", relativeTo: reference), "")
        XCTAssertEqual(CaseTextFormat.relativeTimestamp("not-a-timestamp", relativeTo: reference), "")
    }

    func testMoodTrendCalendarSelectsLatestPerLocalDayAndPreservesGaps() throws {
        let vietnamTimeZone = try XCTUnwrap(TimeZone(identifier: "Asia/Ho_Chi_Minh"))
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = vietnamTimeZone

        let reference = try XCTUnwrap(
            calendar.date(from: DateComponents(year: 2026, month: 12, day: 6, hour: 18, minute: 0))
        )

        let checkins: [MoodCheckin] = [
            MoodCheckin(
                id: "today-morning",
                user_id: "usr_1",
                school_id: "sch_1",
                mood_level: 2,
                context_tag: "school",
                note: "Sáng hơi lo",
                created_at: "2026-12-06T09:00:00+07:00"
            ),
            MoodCheckin(
                id: "today-afternoon",
                user_id: "usr_1",
                school_id: "sch_1",
                mood_level: 5,
                context_tag: "friends",
                note: "Chiều ổn hơn",
                created_at: "2026-12-06T16:30:00+07:00"
            ),
            MoodCheckin(
                id: "two-days-ago",
                user_id: "usr_1",
                school_id: "sch_1",
                mood_level: 3,
                context_tag: "online",
                note: nil,
                created_at: "2026-12-04T11:15:00+07:00"
            ),
            MoodCheckin(
                id: "out-of-window",
                user_id: "usr_1",
                school_id: "sch_1",
                mood_level: 1,
                context_tag: nil,
                note: nil,
                created_at: "2026-11-20T08:00:00+07:00"
            ),
            MoodCheckin(
                id: "malformed",
                user_id: "usr_1",
                school_id: "sch_1",
                mood_level: 4,
                context_tag: nil,
                note: nil,
                created_at: "invalid-date"
            )
        ]

        XCTAssertTrue(
            MoodTrendCalendar.buildBuckets(from: checkins, days: 0, referenceDate: reference, calendar: calendar).isEmpty
        )

        let buckets = MoodTrendCalendar.buildBuckets(
            from: checkins,
            days: 7,
            referenceDate: reference,
            calendar: calendar
        )
        XCTAssertEqual(buckets.count, 7)
        XCTAssertEqual(buckets.first?.id, "2026-11-30")
        XCTAssertEqual(buckets.last?.id, "2026-12-06")
        XCTAssertEqual(buckets.filter(\.isToday).map(\.id), ["2026-12-06"])

        XCTAssertEqual(buckets.last?.checkin?.id, "today-afternoon")
        XCTAssertEqual(buckets.last?.checkin?.mood_level, 5)
        XCTAssertNil(buckets.first(where: { $0.id == "2026-12-05" })?.checkin)
        XCTAssertEqual(buckets.first(where: { $0.id == "2026-12-04" })?.checkin?.mood_level, 3)
        XCTAssertEqual(buckets.compactMap(\.checkin).count, 2)
    }

    func testChatSpamGuardEnforcesCooldownBurstDuplicateAndUrgentBypass() {
        var guardState = ChatSpamGuard(
            minimumInterval: 1.0,
            burstLimit: 3,
            burstWindow: 10.0,
            duplicateWindow: 5.0
        )
        let start = Date(timeIntervalSinceReferenceDate: 2000)

        XCTAssertNil(guardState.evaluate(text: "Chào bạn", now: start))
        guardState.recordSent(text: "Chào bạn", now: start)

        XCTAssertEqual(
            guardState.evaluate(text: "Tin thứ hai", now: start.addingTimeInterval(0.4)),
            .cooldown(seconds: 1)
        )
        XCTAssertEqual(
            guardState.evaluate(text: "  CHÀO   bạn ", now: start.addingTimeInterval(2.0)),
            .duplicate(seconds: 3)
        )

        guardState.recordSent(text: "Tin hai", now: start.addingTimeInterval(1.5))
        guardState.recordSent(text: "Tin ba", now: start.addingTimeInterval(3.0))
        XCTAssertEqual(
            guardState.evaluate(text: "Tin bốn", now: start.addingTimeInterval(4.5)),
            .burst(seconds: 6)
        )

        XCTAssertNil(
            guardState.evaluate(
                text: "Em đang muốn tự hại, cứu em với",
                now: start.addingTimeInterval(4.5),
                bypassUrgent: true
            )
        )

        _ = guardState.applyServerCooldown(seconds: 8, now: start.addingTimeInterval(5.0))
        XCTAssertEqual(
            guardState.evaluate(text: "Tin bình thường", now: start.addingTimeInterval(6.0)),
            .burst(seconds: 7)
        )
        XCTAssertNil(
            guardState.evaluate(
                text: "Đang bị đánh ở cổng trường",
                now: start.addingTimeInterval(6.0),
                bypassUrgent: true
            )
        )

        XCTAssertTrue(ChatSpamGuard.containsUrgentHelpSignal("Em đang bị nhốt trong lớp"))
        XCTAssertFalse(ChatSpamGuard.containsUrgentHelpSignal("Hôm nay trời nắng đẹp"))
    }

    @MainActor
    func testFriendChatInitialLoadAnchorsAtBottom() async throws {
        final class FriendChatScrollMockProtocol: URLProtocol, @unchecked Sendable {
            override class func canInit(with request: URLRequest) -> Bool { true }
            override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

            override func startLoading() {
                let requestURL = request.url ?? URL(string: "https://example.invalid")!
                DispatchQueue.global().asyncAfter(deadline: .now() + .milliseconds(80)) {
                    let count = 100
                    let baseTime = Date().addingTimeInterval(TimeInterval(-count * 60))
                    let formatter = ISO8601DateFormatter()
                    var messages: [[String: Any]] = []
                    messages.reserveCapacity(count)
                    for index in 1...count {
                        let createdAt = formatter.string(from: baseTime.addingTimeInterval(TimeInterval(index * 60)))
                        messages.append([
                            "id": "fmsg_\(index)",
                            "friendship_id": "frd_scroll_test",
                            "is_mine": index % 2 == 0,
                            "sender_name": index % 2 == 0 ? "Bạn" : "Minh",
                            "body": index % 5 == 0
                                ? "Tin nhắn số \(index) nội dung dài hơn một chút để xuống dòng"
                                : "Tin nhắn số \(index)",
                            "created_at": createdAt,
                            "recalled": false,
                            "reactions": []
                        ])
                    }
                    let latestTimestamp = formatter.string(from: baseTime.addingTimeInterval(TimeInterval(count * 60)))
                    let payload: [String: Any] = [
                        "friendship": [
                            "friendship_id": "frd_scroll_test",
                            "friend_code": "KB-TEST01",
                            "display_name": "Minh",
                            "status": "accepted",
                            "direction": "incoming",
                            "last_message_body": "Tin nhắn số \(count)",
                            "last_message_at": latestTimestamp,
                            "created_at": latestTimestamp,
                            "updated_at": latestTimestamp
                        ],
                        "messages": messages,
                        "has_more": true
                    ]
                    let data = (try? JSONSerialization.data(withJSONObject: payload)) ?? Data()
                    let response = HTTPURLResponse(
                        url: requestURL,
                        statusCode: 200,
                        httpVersion: nil,
                        headerFields: ["Content-Type": "application/json"]
                    )!
                    self.client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
                    self.client?.urlProtocol(self, didLoad: data)
                    self.client?.urlProtocolDidFinishLoading(self)
                }
            }

            override func stopLoading() {}
        }

        struct FriendChatPushHost: View {
            let app: AppState
            @State private var path: [String] = []

            var body: some View {
                NavigationStack(path: $path) {
                    Color.clear
                        .navigationTitle("Bạn bè")
                        .navigationBarTitleDisplayMode(.large)
                        .navigationDestination(for: String.self) { friendshipID in
                            FriendChatView(
                                app: app,
                                friendshipID: friendshipID,
                                initialFriend: FriendEntry(
                                    friendship_id: friendshipID,
                                    friend_code: "KB-TEST01",
                                    display_name: "Minh",
                                    status: "accepted",
                                    direction: "incoming",
                                    last_message_body: "Tin nhắn số 100",
                                    last_message_at: nil,
                                    last_message_recalled: nil,
                                    created_at: "",
                                    updated_at: ""
                                ),
                                initialDraft: "",
                                isTabVisible: true
                            )
                            .id(friendshipID)
                        }
                }
                .task {
                    try? await Task.sleep(for: .milliseconds(50))
                    path = ["frd_scroll_test"]
                }
            }
        }

        func findTranscriptScrollView(in view: UIView) -> UIScrollView? {
            if let scrollView = view as? UIScrollView,
               scrollView.bounds.height > 150,
               scrollView.bounds.width > 200 {
                return scrollView
            }
            for subview in view.subviews {
                if let match = findTranscriptScrollView(in: subview) {
                    return match
                }
            }
            return nil
        }

        guard let scene = UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }).first else {
            throw XCTSkip("No active window scene available")
        }

        let suiteName = "keben.tests.friendChatScroll.\(UUID().uuidString)"
        let isolatedDefaults = UserDefaults(suiteName: suiteName)!
        isolatedDefaults.set(true, forKey: "keben.msg.prompted.usr_scroll_test")
        defer { isolatedDefaults.removePersistentDomain(forName: suiteName) }

        let sessionConfig = URLSessionConfiguration.ephemeral
        sessionConfig.protocolClasses = [FriendChatScrollMockProtocol.self]
        let mockClient = APIClient(configuration: sessionConfig)
        let testSession = AuthSession(
            userID: "usr_scroll_test",
            username: "scrolltester",
            name: "Scroll Tester",
            token: "test-token",
            serverHost: "https://example.invalid"
        )
        let appState = AppState(
            api: mockClient,
            notifications: MessageNotificationCenter(defaults: isolatedDefaults),
            friendRealtime: FriendRealtimeHub(),
            initialSession: testSession
        )

        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIHostingController(rootView: FriendChatPushHost(app: appState))
        window.makeKeyAndVisible()
        defer {
            window.isHidden = true
            window.rootViewController = nil
        }

        var transcriptScrollView: UIScrollView?
        for _ in 0..<25 {
            try? await Task.sleep(for: .milliseconds(80))
            if let candidate = findTranscriptScrollView(in: window), candidate.contentSize.height > candidate.bounds.height {
                transcriptScrollView = candidate
                break
            }
        }

        let scrollView = try XCTUnwrap(transcriptScrollView)
        try? await Task.sleep(for: .milliseconds(250))

        let minOffsetY = -scrollView.adjustedContentInset.top
        let maxOffsetY = max(minOffsetY, scrollView.contentSize.height - scrollView.bounds.height + scrollView.adjustedContentInset.bottom)
        let distanceFromBottom = maxOffsetY - scrollView.contentOffset.y

        XCTAssertGreaterThan(maxOffsetY, 500)
        XCTAssertLessThanOrEqual(abs(distanceFromBottom), 2.0)
    }

    func testParabolicDampedOscillatorAndDomeMetrics() {
        var oscillator = ParabolicDampedOscillator()
        oscillator.triggerEntranceWave()
        XCTAssertTrue(oscillator.isOscillating)

        var earlyMinApex = 0.0
        var earlyMaxApex = 0.0
        var earlyMaxRipple = 0.0
        for _ in 0..<60 {
            oscillator.step(deltaSeconds: 1.0 / 60.0)
            earlyMinApex = min(earlyMinApex, oscillator.apexOffsetPt)
            earlyMaxApex = max(earlyMaxApex, oscillator.apexOffsetPt)
            earlyMaxRipple = max(earlyMaxRipple, abs(oscillator.rippleOffsetPt))
        }
        XCTAssertLessThan(earlyMinApex, -3.0)
        XCTAssertGreaterThan(earlyMaxApex, 1.0)
        XCTAssertGreaterThan(earlyMaxRipple, 2.0)

        var lateMaxApex = 0.0
        for _ in 0..<60 {
            oscillator.step(deltaSeconds: 1.0 / 60.0)
            lateMaxApex = max(lateMaxApex, abs(oscillator.apexOffsetPt))
        }
        XCTAssertLessThan(lateMaxApex, abs(earlyMinApex))

        for _ in 0..<180 {
            oscillator.step(deltaSeconds: 1.0 / 60.0)
        }
        XCTAssertFalse(oscillator.isOscillating)
        XCTAssertEqual(oscillator.apexOffsetPt, 0.0, accuracy: 0.0001)
        XCTAssertEqual(oscillator.rippleOffsetPt, 0.0, accuracy: 0.0001)
        XCTAssertEqual(oscillator.waveCenterNorm, 0.0, accuracy: 0.0001)

        oscillator.triggerTouchWave(centerNorm: 0.72)
        XCTAssertEqual(oscillator.waveCenterNorm, 0.72, accuracy: 0.0001)
        for _ in 0..<240 {
            oscillator.step(deltaSeconds: 1.0 / 60.0)
        }
        XCTAssertFalse(oscillator.isOscillating)
        XCTAssertEqual(oscillator.waveCenterNorm, 0.0, accuracy: 0.0001)

        let domeMetrics = computeParabolicDomeMetrics(
            viewportWidthPt: 400,
            viewportHeightPt: 860,
            spanPt: min(400, 860 * 0.56),
            scalePx: 3,
            input: ParabolicDomeInput(
                enabled: true,
                progress: 0,
                offsetY: 14,
                apexBounce: 12,
                rippleOffset: 8
            ),
            isHighContrast: false
        )
        let midMorphMetrics = computeParabolicDomeMetrics(
            viewportWidthPt: 400,
            viewportHeightPt: 860,
            spanPt: min(400, 860 * 0.56),
            scalePx: 3,
            input: ParabolicDomeInput(enabled: true, progress: 0.4),
            isHighContrast: false
        )
        let settlingCircleMetrics = computeParabolicDomeMetrics(
            viewportWidthPt: 400,
            viewportHeightPt: 860,
            spanPt: min(400, 860 * 0.56),
            scalePx: 3,
            input: ParabolicDomeInput(enabled: true, progress: 1, ringsReveal: 0.55),
            isHighContrast: false
        )
        let circleMetrics = computeParabolicDomeMetrics(
            viewportWidthPt: 400,
            viewportHeightPt: 860,
            spanPt: min(400, 860 * 0.56),
            scalePx: 3,
            input: ParabolicDomeInput(enabled: true, progress: 1, ringsReveal: 1, offsetY: -12),
            isHighContrast: false
        )
        let largeCircleMetrics = computeParabolicDomeMetrics(
            viewportWidthPt: 768,
            viewportHeightPt: 1024,
            spanPt: min(768, 1024 * 0.56),
            scalePx: 3,
            input: ParabolicDomeInput(enabled: true, progress: 1, ringsReveal: 1),
            isHighContrast: false
        )
        XCTAssertEqual(domeMetrics.morph, 0, accuracy: 0.0001)
        XCTAssertEqual(domeMetrics.tintWeight, 1, accuracy: 0.0001)
        XCTAssertEqual(domeMetrics.waveAttenuation, 1, accuracy: 0.0001)
        XCTAssertEqual(domeMetrics.aberrationPx, 0, accuracy: 0.0001)
        XCTAssertGreaterThanOrEqual(domeMetrics.bottomPlaneYPx, 860 * 3 + domeMetrics.bevelPx)
        XCTAssertGreaterThanOrEqual(midMorphMetrics.aberrationPx, 120)
        XCTAssertGreaterThan(settlingCircleMetrics.aberrationPx, 0)
        XCTAssertLessThan(settlingCircleMetrics.aberrationPx, midMorphMetrics.aberrationPx)
        XCTAssertEqual(circleMetrics.morph, 1, accuracy: 0.0001)
        XCTAssertEqual(circleMetrics.tintWeight, 0, accuracy: 0.0001)
        XCTAssertEqual(circleMetrics.waveAttenuation, 0, accuracy: 0.0001)
        XCTAssertLessThan(circleMetrics.circleCenterYPx, domeMetrics.circleCenterYPx)
        XCTAssertLessThan(circleMetrics.bevelPx, domeMetrics.bevelPx)
        XCTAssertLessThan(circleMetrics.thicknessPx, domeMetrics.thicknessPx)
        XCTAssertGreaterThan(largeCircleMetrics.thicknessPx, circleMetrics.thicknessPx)
        XCTAssertEqual(circleMetrics.aberrationPx, 0, accuracy: 0.0001)
    }

    func testFriendMessageChronologicalInsertionHandlesAppendAndOutOfOrder() {
        func makeMessage(id: String, createdAt: String) -> FriendMessage {
            FriendMessage(
                id: id,
                friendship_id: "frd_order",
                is_mine: false,
                sender_name: "An",
                body: "Body \(id)",
                created_at: createdAt
            )
        }

        var messages: [FriendMessage] = []
        XCTAssertEqual(
            FriendChatView.insertMessageChronologically(
                makeMessage(id: "m2", createdAt: "2026-12-06T10:02:00Z"),
                into: &messages
            ),
            0
        )
        XCTAssertEqual(
            FriendChatView.insertMessageChronologically(
                makeMessage(id: "m4", createdAt: "2026-12-06T10:04:00Z"),
                into: &messages
            ),
            1
        )
        XCTAssertEqual(
            FriendChatView.insertMessageChronologically(
                makeMessage(id: "m1", createdAt: "2026-12-06T10:01:00Z"),
                into: &messages
            ),
            0
        )
        XCTAssertEqual(
            FriendChatView.insertMessageChronologically(
                makeMessage(id: "m3b", createdAt: "2026-12-06T10:03:00Z"),
                into: &messages
            ),
            2
        )
        XCTAssertEqual(
            FriendChatView.insertMessageChronologically(
                makeMessage(id: "m3a", createdAt: "2026-12-06T10:03:00Z"),
                into: &messages
            ),
            2
        )
        XCTAssertEqual(
            FriendChatView.insertMessageChronologically(
                makeMessage(id: "m3c", createdAt: "2026-12-06T10:03:00Z"),
                into: &messages
            ),
            4
        )
        XCTAssertEqual(
            FriendChatView.insertMessageChronologically(
                makeMessage(id: "m4z", createdAt: "2026-12-06T10:04:00Z"),
                into: &messages
            ),
            6
        )

        XCTAssertEqual(messages.map(\.id), ["m1", "m2", "m3a", "m3b", "m3c", "m4", "m4z"])
        XCTAssertEqual(messages, FriendChatView.sortMessages(Array(messages.reversed())))
    }

    func testFriendsRealtimeBatchAppliesMutationsOnceAndRejectsStaleUpdates() {
        func makeFriend(
            id: String,
            name: String,
            status: String = "accepted",
            lastMessageBody: String? = nil,
            lastMessageAt: String? = nil,
            updatedAt: String
        ) -> FriendEntry {
            FriendEntry(
                friendship_id: id,
                friend_code: "KB-\(id.uppercased())",
                display_name: name,
                status: status,
                direction: "incoming",
                last_message_body: lastMessageBody,
                last_message_at: lastMessageAt,
                last_message_recalled: nil,
                created_at: "2026-12-01T08:00:00Z",
                updated_at: updatedAt
            )
        }

        let friendA = makeFriend(
            id: "frd_a",
            name: "An",
            lastMessageBody: "Cũ",
            lastMessageAt: "2026-12-06T10:00:00Z",
            updatedAt: "2026-12-06T10:00:00Z"
        )
        let friendB = makeFriend(
            id: "frd_b",
            name: "Bình",
            lastMessageBody: "Chào",
            lastMessageAt: "2026-12-06T09:00:00Z",
            updatedAt: "2026-12-06T09:00:00Z"
        )
        let friendC = makeFriend(
            id: "frd_c",
            name: "Chi",
            updatedAt: "2026-12-06T10:05:00Z"
        )

        let batchEvents: [FriendSSEEvent] = [
            FriendSSEEvent(type: "friendship_updated", friendship_id: "frd_c", friendship: friendC),
            FriendSSEEvent(
                type: "friend_message",
                friendship_id: "frd_c",
                message: FriendMessage(
                    id: "msg_c1",
                    friendship_id: "frd_c",
                    is_mine: false,
                    sender_name: "Chi",
                    body: "Xin chào",
                    created_at: "2026-12-06T10:06:00Z"
                )
            ),
            FriendSSEEvent(
                type: "friend_message",
                friendship_id: "frd_a",
                message: FriendMessage(
                    id: "msg_a_stale",
                    friendship_id: "frd_a",
                    is_mine: false,
                    sender_name: "An",
                    body: "Tin cũ hơn",
                    created_at: "2026-12-06T09:50:00Z"
                )
            ),
            FriendSSEEvent(
                type: "friend_message",
                friendship_id: "frd_a",
                message: FriendMessage(
                    id: "msg_a_new",
                    friendship_id: "frd_a",
                    is_mine: false,
                    sender_name: "An",
                    body: "Mới nhất",
                    created_at: "2026-12-06T10:10:00Z"
                )
            ),
            FriendSSEEvent(
                type: "friend_message_recalled",
                friendship_id: "frd_a",
                is_latest_message: true,
                recalled_at: "2026-12-06T10:11:00Z"
            ),
            FriendSSEEvent(type: "friendship_updated", friendship_id: "frd_b", action: "removed"),
            FriendSSEEvent(type: "resync")
        ]

        var friends = [friendA, friendB]
        var dateCache: [String: Date] = [:]
        var mutationEpoch = 0
        var upsertedEpochs: [String: Int] = [:]
        var removedEpochs: [String: Int] = [:]

        let outcome = FriendsView.applyRealtimeEventBatch(
            batchEvents,
            to: &friends,
            dateCache: &dateCache,
            mutationEpoch: &mutationEpoch,
            upsertedEpochByFriendshipID: &upsertedEpochs,
            removedEpochByFriendshipID: &removedEpochs
        )

        XCTAssertTrue(outcome.didMutateFriends)
        XCTAssertTrue(outcome.needsReload)
        XCTAssertEqual(outcome.lastSyncEvent, FriendSyncEvent(id: mutationEpoch, kind: .removed("frd_b")))
        XCTAssertEqual(friends.map(\.friendship_id), ["frd_c", "frd_a"])

        let updatedC = friends.first(where: { $0.friendship_id == "frd_c" })
        XCTAssertEqual(updatedC?.last_message_body, "Xin chào")
        XCTAssertEqual(updatedC?.last_message_at, "2026-12-06T10:06:00Z")

        let updatedA = friends.first(where: { $0.friendship_id == "frd_a" })
        XCTAssertEqual(updatedA?.last_message_body, "")
        XCTAssertEqual(updatedA?.last_message_recalled, true)
        XCTAssertEqual(updatedA?.updated_at, "2026-12-06T10:11:00Z")

        XCTAssertNotNil(upsertedEpochs["frd_a"])
        XCTAssertNotNil(upsertedEpochs["frd_c"])
        XCTAssertNil(upsertedEpochs["frd_b"])
        XCTAssertEqual(removedEpochs["frd_b"], mutationEpoch)
        XCTAssertFalse(dateCache.isEmpty)

        let boundedCache = FriendsView.compactedDateCache(dateCache, retaining: friends, maxEntries: 2)
        XCTAssertLessThanOrEqual(boundedCache.count, 2)
    }

    @MainActor
    func testWellnessDatesBoundedFIFOEvictionAndISOCompatibility() {
        WellnessDates.clearCache()
        defer { WellnessDates.clearCache() }

        let plainPair = WellnessDates.formatPair("2026-12-06T10:30:00Z")
        let fractionalPair = WellnessDates.formatPair("2026-12-06T10:30:00.250Z")
        XCTAssertEqual(plainPair.shortDay, fractionalPair.shortDay)
        XCTAssertEqual(plainPair.fullDate, fractionalPair.fullDate)
        XCTAssertFalse(plainPair.shortDay.isEmpty)
        XCTAssertFalse(plainPair.fullDate.isEmpty)

        let malformedPair = WellnessDates.formatPair("not-an-iso-timestamp")
        XCTAssertEqual(malformedPair.shortDay, "")
        XCTAssertEqual(malformedPair.fullDate, "not-an-iso-timestamp")

        WellnessDates.clearCache()
        let totalKeys = WellnessDates.maxCacheEntries + 1
        var timestampKeys: [String] = []
        timestampKeys.reserveCapacity(totalKeys)
        for index in 0..<totalKeys {
            let day = 1 + (index / 144)
            let minuteOfDay = index % 144
            let hour = minuteOfDay / 6
            let minute = (minuteOfDay % 6) * 10
            let key = String(format: "2026-01-%02dT%02d:%02d:00Z", day, hour, minute)
            timestampKeys.append(key)
        }

        for index in 0..<WellnessDates.maxCacheEntries {
            _ = WellnessDates.formatPair(timestampKeys[index])
        }
        XCTAssertEqual(WellnessDates.cachedEntryCount, WellnessDates.maxCacheEntries)

        let newestKey = timestampKeys[WellnessDates.maxCacheEntries]
        _ = WellnessDates.formatPair(newestKey)
        let expectedCountAfterEviction = WellnessDates.maxCacheEntries - WellnessDates.evictionBatchSize + 1
        XCTAssertEqual(WellnessDates.cachedEntryCount, expectedCountAfterEviction)

        for evictedIndex in 0..<WellnessDates.evictionBatchSize {
            XCTAssertFalse(WellnessDates.containsCachedKey(timestampKeys[evictedIndex]))
        }
        for retainedIndex in WellnessDates.evictionBatchSize...WellnessDates.maxCacheEntries {
            XCTAssertTrue(WellnessDates.containsCachedKey(timestampKeys[retainedIndex]))
        }
    }

    func testMoodWeatherMorphStateInlineRaindropsMatchComputedArrayAndTransitions() {
        let sampleLevels: [Double] = [0.0, 1.0, 1.5, 1.7, 2.0, 2.4, 3.0, 3.6, 4.0, 4.5, 5.0, 6.0]
        for level in sampleLevels {
            let state = MoodWeatherMorphState(level: level)
            XCTAssertEqual([state.drop0, state.drop1, state.drop2], state.raindrops)
            XCTAssertEqual(state, MoodWeatherMorphState(level: level))
            for drop in state.raindrops {
                XCTAssertGreaterThanOrEqual(drop.opacity, 0.0)
                XCTAssertLessThanOrEqual(drop.opacity, 1.0)
                XCTAssertGreaterThanOrEqual(drop.length, 0.0)
            }
        }

        let emergingRain = MoodWeatherMorphState(level: 1.7)
        XCTAssertEqual(emergingRain.drop0.opacity, 1.0, accuracy: 0.001)
        XCTAssertGreaterThan(emergingRain.drop1.opacity, 0.0)
        XCTAssertLessThan(emergingRain.drop1.opacity, 1.0)
        XCTAssertEqual(emergingRain.drop2.opacity, 1.0, accuracy: 0.001)

        let fullRain = MoodWeatherMorphState(level: 2.0)
        let fadingRain = MoodWeatherMorphState(level: 2.4)
        XCTAssertGreaterThan(fadingRain.drop0.opacity, 0.0)
        XCTAssertLessThan(fadingRain.drop0.opacity, 1.0)
        XCTAssertGreaterThan(fadingRain.drop1.opacity, 0.0)
        XCTAssertLessThan(fadingRain.drop1.opacity, 1.0)
        XCTAssertGreaterThan(fadingRain.drop2.opacity, 0.0)
        XCTAssertLessThan(fadingRain.drop2.opacity, 1.0)
        XCTAssertLessThan(fadingRain.drop0.length, fullRain.drop0.length)
        XCTAssertLessThan(fadingRain.drop1.length, fullRain.drop1.length)
        XCTAssertLessThan(fadingRain.drop2.length, fullRain.drop2.length)
    }
}
