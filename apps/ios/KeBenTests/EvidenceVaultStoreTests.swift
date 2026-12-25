import CryptoKit
import Foundation
import ImageIO
import LocalAuthentication
import SwiftUI
import UIKit
import UniformTypeIdentifiers
import XCTest
@testable import KeBen

private final class BarrierVaultKeychainBacking: VaultKeychainBacking, @unchecked Sendable {
    private let condition = NSCondition()
    private var storage: [String: Data] = [:]
    private var barrierReleased = true
    private var barrierTargetCount = 0
    private var barrierArrivedCount = 0
    private(set) var masterKeyOverwriteAttempts = 0
    private(set) var masterKeyInsertCount = 0

    func armRendezvousBarrier(count: Int) {
        condition.lock()
        barrierReleased = false
        barrierTargetCount = count
        barrierArrivedCount = 0
        condition.unlock()
    }

    func armManualBarrier() {
        condition.lock()
        barrierReleased = false
        barrierTargetCount = 0
        barrierArrivedCount = 0
        condition.unlock()
    }

    func waitForArrivals(_ target: Int, timeout: TimeInterval = 2.0) -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        condition.lock()
        defer { condition.unlock() }
        while barrierArrivedCount < target {
            if !condition.wait(until: deadline) {
                return barrierArrivedCount >= target
            }
        }
        return true
    }

    func releaseBarrier() {
        condition.lock()
        barrierReleased = true
        condition.broadcast()
        condition.unlock()
    }

    func loadItem(service: String, account: String) throws -> Data? {
        condition.lock()
        if account.hasPrefix("vault.masterkey"), !barrierReleased {
            barrierArrivedCount += 1
            condition.broadcast()
            if barrierTargetCount > 0 && barrierArrivedCount >= barrierTargetCount {
                barrierReleased = true
                condition.broadcast()
            } else {
                let deadline = Date().addingTimeInterval(2.0)
                while !barrierReleased {
                    if !condition.wait(until: deadline) {
                        break
                    }
                }
            }
        }
        let value = storage["\(service)|\(account)"]
        condition.unlock()
        return value
    }

    func saveItem(data: Data, service: String, account: String) throws {
        condition.lock()
        let key = "\(service)|\(account)"
        if account.hasPrefix("vault.masterkey"), storage[key] != nil {
            masterKeyOverwriteAttempts += 1
        }
        storage[key] = data
        condition.unlock()
    }

    func addItemIfAbsent(data: Data, service: String, account: String) throws -> Bool {
        condition.lock()
        defer { condition.unlock() }
        let key = "\(service)|\(account)"
        if storage[key] != nil {
            return false
        }
        if account.hasPrefix("vault.masterkey") {
            masterKeyInsertCount += 1
        }
        storage[key] = data
        return true
    }

    func deleteItem(service: String, account: String) throws {
        condition.lock()
        storage.removeValue(forKey: "\(service)|\(account)")
        condition.unlock()
    }
}

private final class InMemoryVaultKeychainBacking: VaultKeychainBacking, @unchecked Sendable {
    private let lock = NSLock()
    private var storage: [String: Data] = [:]
    private var nextLoadError: VaultError?

    func setNextLoadError(_ error: VaultError?) {
        lock.lock()
        defer { lock.unlock() }
        nextLoadError = error
    }

    func loadItem(service: String, account: String) throws -> Data? {
        lock.lock()
        defer { lock.unlock() }
        if let error = nextLoadError {
            throw error
        }
        return storage["\(service)|\(account)"]
    }

    func saveItem(data: Data, service: String, account: String) throws {
        lock.lock()
        defer { lock.unlock() }
        storage["\(service)|\(account)"] = data
    }

    func addItemIfAbsent(data: Data, service: String, account: String) throws -> Bool {
        lock.lock()
        defer { lock.unlock() }
        let key = "\(service)|\(account)"
        if storage[key] != nil {
            return false
        }
        storage[key] = data
        return true
    }

    func deleteItem(service: String, account: String) throws {
        lock.lock()
        defer { lock.unlock() }
        storage.removeValue(forKey: "\(service)|\(account)")
    }
}

@MainActor
final class EvidenceVaultStoreTests: XCTestCase {
    private var tempRoot: URL!
    private var keychain: InMemoryVaultKeychainBacking!
    private var store: EvidenceVaultStore!

    override func setUp() async throws {
        try await super.setUp()
        tempRoot = FileManager.default.temporaryDirectory
            .appendingPathComponent("KeBenVaultTests-\(UUID().uuidString)", isDirectory: true)
        keychain = InMemoryVaultKeychainBacking()
        store = EvidenceVaultStore(
            rootURL: tempRoot,
            keychain: keychain,
            biometricsAvailable: { false }
        )
    }

    override func tearDown() async throws {
        store = nil
        keychain = nil
        if let tempRoot {
            try? FileManager.default.removeItem(at: tempRoot)
        }
        try await super.tearDown()
    }

    func testSetupPINAndUnlockRejectsInvalidFormatAndWrongPIN() throws {
        XCTAssertFalse(store.hasPIN)
        XCTAssertFalse(store.isUnlocked)

        XCTAssertThrowsError(try store.setupPINAndUnlock("123")) { error in
            XCTAssertEqual(error as? VaultError, .invalidPINFormat)
        }
        XCTAssertThrowsError(try store.setupPINAndUnlock("1234567890123")) { error in
            XCTAssertEqual(error as? VaultError, .invalidPINFormat)
        }
        XCTAssertFalse(store.isUnlocked)

        try store.setupPINAndUnlock("2468")
        XCTAssertTrue(store.hasPIN)
        XCTAssertTrue(store.isUnlocked)

        store.lock()
        XCTAssertFalse(store.isUnlocked)
        XCTAssertTrue(store.items.isEmpty)

        XCTAssertFalse(store.unlockWithPIN("0000"))
        XCTAssertFalse(store.isUnlocked)

        XCTAssertTrue(store.unlockWithPIN("2468"))
        XCTAssertTrue(store.isUnlocked)
    }

    func testPINUsesPBKDF2With210kIterationsAndMigratesLegacyRecord() throws {
        try store.setPIN("1357")
        let storedData = try XCTUnwrap(try keychain.loadItem(service: "com.keben.vault", account: "vault.pin.v1"))
        let record = try JSONDecoder().decode(StoredPINRecord.self, from: storedData)
        XCTAssertEqual(record.algorithm, .pbkdf2SHA256)
        XCTAssertEqual(record.iterations, 210_000)
        XCTAssertEqual(record.digest.count, 32)

        let legacySalt = Data([1, 2, 3, 4, 5, 6, 7, 8])
        let legacyDigest = EvidenceVaultStore.deriveLegacySHA256Loop(
            pin: "9876",
            salt: legacySalt,
            iterations: EvidenceVaultStore.legacyPINHashIterations
        )
        let legacyJSON = try JSONEncoder().encode(
            StoredPINRecord(
                algorithm: nil,
                salt: legacySalt,
                iterations: 10_000,
                digest: legacyDigest
            )
        )
        try keychain.saveItem(data: legacyJSON, service: "com.keben.vault", account: "vault.pin.v1")

        XCTAssertTrue(store.unlockWithPIN("9876"))
        XCTAssertTrue(store.isUnlocked)

        let upgradedData = try XCTUnwrap(try keychain.loadItem(service: "com.keben.vault", account: "vault.pin.v1"))
        let upgraded = try JSONDecoder().decode(StoredPINRecord.self, from: upgradedData)
        XCTAssertEqual(upgraded.algorithm, .pbkdf2SHA256)
        XCTAssertEqual(upgraded.iterations, 210_000)
    }

    func testEncryptedRoundTripAndLockClearsItems() throws {
        try store.setupPINAndUnlock("4321")
        let payload = Data("fake-jpeg-bytes-for-test".utf8)
        let expectedHash = EvidenceVaultStore.sha256Hex(for: payload)

        let result = try store.addEvidence(
            imageData: payload,
            filename: "screen.jpg",
            mimeType: "image/jpeg",
            who: "Bạn A",
            platform: "Zalo",
            occurredNote: "Tin nhắn đe dọa",
            isSensitiveUnder18: false
        )

        guard case .saved(let savedItem) = result else {
            return XCTFail("Expected .saved result")
        }
        XCTAssertEqual(savedItem.sha256Hash, expectedHash)
        XCTAssertEqual(store.items.count, 1)

        store.lock()
        XCTAssertFalse(store.isUnlocked)
        XCTAssertTrue(store.items.isEmpty)

        XCTAssertTrue(store.unlockWithPIN("4321"))
        XCTAssertEqual(store.items.count, 1)
        let decrypted = try store.decryptedImageData(for: savedItem)
        XCTAssertEqual(decrypted, payload)
    }

    func testSensitiveUnder18WritesZeroDiskFilesAndZeroVaultItems() throws {
        try store.setupPINAndUnlock("5555")
        let sensitivePayload = Data("sensitive-explicit-bytes".utf8)
        let expectedHash = EvidenceVaultStore.sha256Hex(for: sensitivePayload)

        let result = try store.addEvidence(
            imageData: sensitivePayload,
            filename: "private.jpg",
            mimeType: "image/jpeg",
            who: "X",
            platform: "Zalo",
            occurredNote: "Cần hỗ trợ",
            isSensitiveUnder18: true
        )

        guard case .blockedSensitiveUnder18(let blockedHash, let note) = result else {
            return XCTFail("Expected .blockedSensitiveUnder18")
        }
        XCTAssertEqual(blockedHash, expectedHash)
        XCTAssertTrue(note.contains("dưới 18 tuổi"))
        XCTAssertTrue(store.items.isEmpty)

        let itemsDir = tempRoot.appendingPathComponent("items", isDirectory: true)
        let files = (try? FileManager.default.contentsOfDirectory(atPath: itemsDir.path)) ?? []
        XCTAssertTrue(files.isEmpty)

        let metaResult = try store.recordSensitiveUnder18Metadata(
            sha256Hash: expectedHash,
            who: "X",
            platform: "Zalo",
            occurredNote: "Không lưu tệp"
        )
        guard case .blockedSensitiveUnder18(let metadataBlockedHash, _) = metaResult else {
            return XCTFail("Expected .blockedSensitiveUnder18 from metadata-only helper")
        }
        XCTAssertEqual(metadataBlockedHash, expectedHash)
        XCTAssertTrue(store.items.isEmpty)
    }

    func testExportPackagePDFAsyncProducesValidPDFForImageAndVideo() async throws {
        try store.setupPINAndUnlock("7777")
        let imageSaveResult = try store.addEvidence(
            imageData: Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]),
            filename: "clip-note.png",
            mimeType: "image/png",
            who: "Bạn B",
            platform: "Facebook",
            occurredNote: "Ảnh chụp",
            isSensitiveUnder18: false
        )
        let videoSaveResult = try store.addEvidence(
            imageData: Data("synthetic-video-payload".utf8),
            filename: "clip.mp4",
            mimeType: "video/mp4",
            who: "Bạn C",
            platform: "TikTok",
            occurredNote: "Video quay màn hình",
            isSensitiveUnder18: false
        )

        guard case .saved(let savedImageItem) = imageSaveResult,
              case .saved(let savedVideoItem) = videoSaveResult else {
            return XCTFail("Expected saved items")
        }

        let pdfDataTuple = try await store.exportPackagePDFDataAsync(items: [savedImageItem, savedVideoItem])
        XCTAssertTrue(pdfDataTuple.data.starts(with: Data("%PDF-".utf8)))
        XCTAssertEqual(pdfDataTuple.sha256.count, 64)

        let pdfURL = try await store.exportPackagePDFAsync(items: [savedImageItem, savedVideoItem])
        defer { try? FileManager.default.removeItem(at: pdfURL) }
        let fileData = try Data(contentsOf: pdfURL)
        XCTAssertTrue(fileData.starts(with: Data("%PDF-".utf8)))
    }

    func testBiometricVaultRejectsSettingPINWithoutAuthenticationAndAllowsAfterBiometricUnlock() async throws {
        let lockedBioStore = EvidenceVaultStore(
            rootURL: tempRoot,
            keychain: keychain,
            biometricsAvailable: { true },
            biometricEvaluator: { _ in .cancelled }
        )

        XCTAssertTrue(lockedBioStore.canUseBiometrics)
        XCTAssertFalse(lockedBioStore.hasPIN)
        XCTAssertFalse(lockedBioStore.isUnlocked)

        XCTAssertThrowsError(try lockedBioStore.setPIN("1234")) { error in
            XCTAssertEqual(error as? VaultError, .biometricAuthenticationRequired)
        }
        XCTAssertThrowsError(try lockedBioStore.configurePINFromSettings(currentPIN: nil, newPIN: "1234")) { error in
            XCTAssertEqual(error as? VaultError, .biometricAuthenticationRequired)
        }
        XCTAssertThrowsError(try lockedBioStore.setupPINAndUnlock("1234")) { error in
            XCTAssertEqual(error as? VaultError, .biometricAuthenticationRequired)
        }
        XCTAssertFalse(lockedBioStore.hasPIN)
        XCTAssertFalse(lockedBioStore.isUnlocked)

        let cancelledOutcome = await lockedBioStore.unlockWithBiometrics()
        XCTAssertEqual(cancelledOutcome, .cancelled)
        XCTAssertFalse(lockedBioStore.isUnlocked)
        XCTAssertThrowsError(try lockedBioStore.configurePINFromSettings(currentPIN: nil, newPIN: "1234")) { error in
            XCTAssertEqual(error as? VaultError, .biometricAuthenticationRequired)
        }

        let authenticatedBiometricStore = EvidenceVaultStore(
            rootURL: tempRoot,
            keychain: keychain,
            biometricsAvailable: { true },
            biometricEvaluator: { _ in .unlocked }
        )
        let unlockedOutcome = await authenticatedBiometricStore.unlockWithBiometrics()
        XCTAssertEqual(unlockedOutcome, .unlocked)
        XCTAssertTrue(authenticatedBiometricStore.isUnlocked)

        XCTAssertThrowsError(try authenticatedBiometricStore.setupPINAndUnlock("1234")) { error in
            XCTAssertEqual(error as? VaultError, .biometricAuthenticationRequired)
        }

        try authenticatedBiometricStore.configurePINFromSettings(currentPIN: nil, newPIN: "1234")
        XCTAssertTrue(authenticatedBiometricStore.hasPIN)

        authenticatedBiometricStore.lock()
        XCTAssertFalse(authenticatedBiometricStore.isUnlocked)
        XCTAssertTrue(authenticatedBiometricStore.unlockWithPIN("1234"))
        XCTAssertTrue(authenticatedBiometricStore.isUnlocked)
    }

    func testConfigurePINFromSettingsAndRemovePINRequireCurrentPINWhenSet() throws {
        let nonBioStore = EvidenceVaultStore(
            rootURL: tempRoot,
            keychain: keychain,
            biometricsAvailable: { false }
        )
        try nonBioStore.setupPINAndUnlock("1234")
        nonBioStore.lock()

        let bioStore = EvidenceVaultStore(
            rootURL: tempRoot,
            keychain: keychain,
            biometricsAvailable: { true },
            biometricEvaluator: { _ in .unlocked }
        )

        XCTAssertThrowsError(try bioStore.setPIN("5678")) { error in
            XCTAssertEqual(error as? VaultError, .locked)
        }
        XCTAssertThrowsError(try bioStore.configurePINFromSettings(currentPIN: nil, newPIN: "5678")) { error in
            XCTAssertEqual(error as? VaultError, .invalidCurrentPIN)
        }
        XCTAssertThrowsError(try bioStore.configurePINFromSettings(currentPIN: "0000", newPIN: "5678")) { error in
            XCTAssertEqual(error as? VaultError, .invalidCurrentPIN)
        }

        try bioStore.configurePINFromSettings(currentPIN: "1234", newPIN: "5678")
        XCTAssertFalse(bioStore.verifyPIN("1234"))
        XCTAssertTrue(bioStore.verifyPIN("5678"))

        XCTAssertThrowsError(try nonBioStore.removePIN(verifying: "5678")) { error in
            XCTAssertEqual(error as? VaultError, .biometricAuthenticationRequired)
        }
        XCTAssertThrowsError(try bioStore.removePIN(verifying: "0000")) { error in
            XCTAssertEqual(error as? VaultError, .invalidCurrentPIN)
        }
        try bioStore.removePIN(verifying: "5678")
        XCTAssertFalse(bioStore.hasPIN)
    }

    func testLockSweepsStaleTemporaryMediaAndPDFArtifacts() async throws {
        let temporaryDirectory = FileManager.default.temporaryDirectory
        let token = UUID().uuidString
        let staleThumb = temporaryDirectory.appendingPathComponent("keben-vthumb-\(token).jpg")
        let stalePicked = temporaryDirectory.appendingPathComponent("keben-picked-\(token).mp4")
        let stalePDF = temporaryDirectory.appendingPathComponent("KeBen-BangChung-\(token).pdf")
        let freshThumb = temporaryDirectory.appendingPathComponent("keben-vthumb-fresh-\(token).jpg")
        let freshPicked = temporaryDirectory.appendingPathComponent("keben-picked-fresh-\(token).mp4")
        let freshPDF = temporaryDirectory.appendingPathComponent("KeBen-BangChung-fresh-\(token).pdf")
        let unrelated = temporaryDirectory.appendingPathComponent("unrelated-\(token).txt")

        let allFiles = [staleThumb, stalePicked, stalePDF, freshThumb, freshPicked, freshPDF, unrelated]
        defer {
            for url in allFiles {
                try? FileManager.default.removeItem(at: url)
            }
        }

        for url in allFiles {
            try Data("temp".utf8).write(to: url)
        }
        let staleDate = Date().addingTimeInterval(-180)
        for url in [staleThumb, stalePicked, stalePDF] {
            try FileManager.default.setAttributes(
                [.creationDate: staleDate, .modificationDate: staleDate],
                ofItemAtPath: url.path
            )
        }

        store.lock()
        await store.waitForPendingCleanup()

        XCTAssertFalse(FileManager.default.fileExists(atPath: staleThumb.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: stalePicked.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: stalePDF.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: freshThumb.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: freshPicked.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: freshPDF.path))
        XCTAssertTrue(FileManager.default.fileExists(atPath: unrelated.path))
    }

    func testLockIsIdempotentWhenAlreadyLocked() throws {
        XCTAssertFalse(store.isUnlocked)
        XCTAssertTrue(store.items.isEmpty)

        store.lock()
        XCTAssertFalse(store.isUnlocked)
        XCTAssertTrue(store.items.isEmpty)

        try store.setupPINAndUnlock("2580")
        _ = try store.addEvidence(
            imageData: Data("vault-idempotency-bytes".utf8),
            filename: "note.jpg",
            mimeType: "image/jpeg",
            who: "A",
            platform: "Zalo",
            occurredNote: "Test",
            isSensitiveUnder18: false
        )
        XCTAssertTrue(store.isUnlocked)
        XCTAssertEqual(store.items.count, 1)

        store.lock()
        store.lock()
        XCTAssertFalse(store.isUnlocked)
        XCTAssertTrue(store.items.isEmpty)
    }

    func testUpdateItemMetadataPersistsPreservesHashAndEnforcesLimits() throws {
        try store.setupPINAndUnlock("3690")
        let payload = Data("immutable-evidence-bytes".utf8)
        let addResult = try store.addEvidence(
            imageData: payload,
            filename: "chat.jpg",
            mimeType: "image/jpeg",
            who: "Ban dau",
            platform: "Zalo",
            occurredNote: "Ghi chu cu",
            isSensitiveUnder18: false
        )

        guard case .saved(let savedItem) = addResult else {
            return XCTFail("Expected .saved result")
        }

        let oversizedWho = String(repeating: "A", count: EvidenceVaultStore.maxWhoScalars + 20)
        let oversizedPlatform = String(repeating: "P", count: EvidenceVaultStore.maxPlatformScalars + 15)
        let oversizedNote = String(repeating: "N", count: EvidenceVaultStore.maxOccurredNoteScalars + 40)

        let updated = try store.updateItemMetadata(
            id: savedItem.id,
            who: "  \(oversizedWho)  ",
            platform: " \(oversizedPlatform) ",
            occurredNote: " \(oversizedNote) "
        )

        XCTAssertEqual(updated.id, savedItem.id)
        XCTAssertEqual(updated.sha256Hash, savedItem.sha256Hash)
        XCTAssertEqual(updated.encryptedImageRelPath, savedItem.encryptedImageRelPath)
        XCTAssertEqual(updated.who.unicodeScalars.count, EvidenceVaultStore.maxWhoScalars)
        XCTAssertEqual(updated.platform.unicodeScalars.count, EvidenceVaultStore.maxPlatformScalars)
        XCTAssertEqual(updated.occurredNote.unicodeScalars.count, EvidenceVaultStore.maxOccurredNoteScalars)

        let cleanUpdated = try store.updateItemMetadata(
            id: savedItem.id,
            who: "  Nhóm lớp 9B  ",
            platform: "  Facebook  ",
            occurredNote: "  Chụp lúc 21h tối thứ Hai  "
        )
        XCTAssertEqual(cleanUpdated.who, "Nhóm lớp 9B")
        XCTAssertEqual(cleanUpdated.platform, "Facebook")
        XCTAssertEqual(cleanUpdated.occurredNote, "Chụp lúc 21h tối thứ Hai")

        XCTAssertThrowsError(
            try store.updateItemMetadata(id: UUID(), who: "X", platform: "Y", occurredNote: "Z")
        ) { error in
            XCTAssertEqual(error as? VaultError, .fileMissing)
        }

        store.lock()
        XCTAssertThrowsError(
            try store.updateItemMetadata(id: savedItem.id, who: "X", platform: "Y", occurredNote: "Z")
        ) { error in
            XCTAssertEqual(error as? VaultError, .locked)
        }

        XCTAssertTrue(store.unlockWithPIN("3690"))
        let reloaded = try XCTUnwrap(store.items.first(where: { $0.id == savedItem.id }))
        XCTAssertEqual(reloaded.who, "Nhóm lớp 9B")
        XCTAssertEqual(reloaded.platform, "Facebook")
        XCTAssertEqual(reloaded.occurredNote, "Chụp lúc 21h tối thứ Hai")
        XCTAssertEqual(reloaded.sha256Hash, savedItem.sha256Hash)
        XCTAssertEqual(try store.decryptedImageData(for: reloaded), payload)
    }

    func testTemporaryVideoPlaybackURLDecryptsAndSweepsOnLock() async throws {
        try store.setupPINAndUnlock("1470")
        let imagePayload = Data("jpeg-image-bytes".utf8)
        let videoPayload = Data("synthetic-mp4-stream-bytes".utf8)

        let imageResult = try store.addEvidence(
            imageData: imagePayload,
            filename: "still.jpg",
            mimeType: "image/jpeg",
            who: "A",
            platform: "Zalo",
            occurredNote: "",
            isSensitiveUnder18: false
        )
        let videoResult = try store.addEvidence(
            imageData: videoPayload,
            filename: "recording.mp4",
            mimeType: "video/mp4",
            who: "B",
            platform: "TikTok",
            occurredNote: "Quay màn hình",
            isSensitiveUnder18: false
        )

        guard case .saved(let imageItem) = imageResult,
              case .saved(let videoItem) = videoResult else {
            return XCTFail("Expected saved items")
        }

        do {
            _ = try await store.temporaryVideoPlaybackURLAsync(for: imageItem)
            XCTFail("Expected non-video item to throw .emptyMedia")
        } catch let error as VaultError {
            XCTAssertEqual(error, .emptyMedia)
        }

        let playbackURL = try await store.temporaryVideoPlaybackURLAsync(for: videoItem)
        defer { try? FileManager.default.removeItem(at: playbackURL) }

        XCTAssertTrue(playbackURL.lastPathComponent.hasPrefix("keben-vplay-"))
        XCTAssertEqual(playbackURL.pathExtension, "mp4")
        XCTAssertEqual(try Data(contentsOf: playbackURL), videoPayload)

        store.lock()
        await store.waitForPendingCleanup()
        XCTAssertFalse(FileManager.default.fileExists(atPath: playbackURL.path))

        do {
            _ = try await store.temporaryVideoPlaybackURLAsync(for: videoItem)
            XCTFail("Expected locked vault to throw .locked")
        } catch let error as VaultError {
            XCTAssertEqual(error, .locked)
        }
    }

    func testPINLockoutTriggersAfterFiveFailuresAndResetsOnExpiryAndBiometrics() async throws {
        let clockLock = NSLock()
        nonisolated(unsafe) var currentDate = Date(timeIntervalSince1970: 1_700_000_000)
        nonisolated(unsafe) var currentUptime: TimeInterval = 5_000
        let nowProvider: @Sendable () -> Date = {
            clockLock.withLock { currentDate }
        }
        let uptimeProvider: @Sendable () -> TimeInterval = {
            clockLock.withLock { currentUptime }
        }
        let advanceClock: (TimeInterval) -> Void = { delta in
            clockLock.withLock {
                currentDate = currentDate.addingTimeInterval(delta)
                currentUptime += delta
            }
        }

        let customKeychain = InMemoryVaultKeychainBacking()
        let throttledStore = EvidenceVaultStore(
            rootURL: tempRoot,
            keychain: customKeychain,
            biometricsAvailable: { true },
            biometricEvaluator: { _ in .unlocked },
            nowProvider: nowProvider,
            uptimeProvider: uptimeProvider
        )

        let biometricOutcome = await throttledStore.unlockWithBiometrics()
        XCTAssertEqual(biometricOutcome, BiometricUnlockResult.unlocked)
        try throttledStore.setPIN("2468")
        throttledStore.lock()

        for attempt in 1..<EvidenceVaultStore.maxPINFailuresBeforeLockout {
            XCTAssertFalse(throttledStore.unlockWithPIN("0000"), "Wrong attempt \(attempt) must fail")
            XCTAssertEqual(throttledStore.pinLockoutRemainingSeconds, 0)
        }

        XCTAssertFalse(throttledStore.unlockWithPIN("0000"))
        XCTAssertGreaterThan(throttledStore.pinLockoutRemainingSeconds, 0)

        XCTAssertFalse(throttledStore.unlockWithPIN("2468"), "Correct PIN must be blocked during lockout")
        XCTAssertFalse(throttledStore.isUnlocked)

        advanceClock(31)
        XCTAssertEqual(throttledStore.pinLockoutRemainingSeconds, 0)
        XCTAssertTrue(throttledStore.unlockWithPIN("2468"))
        XCTAssertTrue(throttledStore.isUnlocked)
        throttledStore.lock()

        for _ in 0..<EvidenceVaultStore.maxPINFailuresBeforeLockout {
            XCTAssertFalse(throttledStore.unlockWithPIN("9999"))
        }
        XCTAssertGreaterThan(throttledStore.pinLockoutRemainingSeconds, 0)

        let reUnlock = await throttledStore.unlockWithBiometrics()
        XCTAssertEqual(reUnlock, BiometricUnlockResult.unlocked)
        XCTAssertEqual(throttledStore.pinLockoutRemainingSeconds, 0)
    }

    func testSanitizesUnsafeVideoExtensionAndFilename() async throws {
        try store.setupPINAndUnlock("4321")

        XCTAssertEqual(EvidenceVaultStore.sanitizedVideoExtension("MOV"), "mov")
        XCTAssertEqual(EvidenceVaultStore.sanitizedVideoExtension("../sh"), "mp4")
        XCTAssertEqual(EvidenceVaultStore.sanitizedVideoExtension("html"), "mp4")

        let videoPayload = Data([0x00, 0x00, 0x00, 0x18, 0x66, 0x74, 0x79, 0x70])
        let result = try store.addEvidence(
            imageData: videoPayload,
            filename: "../../evil\\clip\n.html",
            mimeType: "video/mp4",
            who: "",
            platform: "",
            occurredNote: "",
            isSensitiveUnder18: false
        )
        guard case .saved(let savedItem) = result else {
            return XCTFail("Expected saved item")
        }
        XCTAssertFalse(savedItem.filename.contains(".."))
        XCTAssertFalse(savedItem.filename.contains("/"))
        XCTAssertFalse(savedItem.filename.contains("\\"))
        XCTAssertFalse(savedItem.filename.contains("\n"))

        let playbackURL = try await store.temporaryVideoPlaybackURLAsync(for: savedItem)
        defer { try? FileManager.default.removeItem(at: playbackURL) }
        XCTAssertEqual(playbackURL.pathExtension, "mp4")
    }

    func testUserScopeIsolatesVaultAndSharedPasscodeIsIndependentFromVaultPIN() async throws {
        let userARoot = tempRoot.appendingPathComponent("userA", isDirectory: true)
        let userBRoot = tempRoot.appendingPathComponent("userB", isDirectory: true)
        let sharedKeychain = InMemoryVaultKeychainBacking()

        let storeA = EvidenceVaultStore(
            userScope: "usr_alice",
            rootURL: userARoot,
            keychain: sharedKeychain,
            biometricsAvailable: { false }
        )
        let storeB = EvidenceVaultStore(
            userScope: "usr_bob",
            rootURL: userBRoot,
            keychain: sharedKeychain,
            biometricsAvailable: { false }
        )

        try storeA.setupPINAndUnlock("123456")
        XCTAssertTrue(storeA.hasPIN)
        XCTAssertFalse(storeA.hasSharedPasscode)
        XCTAssertFalse(storeB.hasPIN)

        try await storeA.syncSharedPasscodeAsync("2468")
        XCTAssertTrue(storeA.hasSharedPasscode)
        XCTAssertFalse(storeB.hasSharedPasscode)
        let matchedA = await storeA.verifySharedPasscodeAsync("2468")
        let matchedB = await storeB.verifySharedPasscodeAsync("2468")
        XCTAssertTrue(matchedA)
        XCTAssertFalse(matchedB)

        storeA.lock()
        XCTAssertFalse(storeA.unlockWithPIN("2468"))
        XCTAssertTrue(storeA.unlockWithPIN("123456"))

        storeA.clearSharedPasscode()
        XCTAssertFalse(storeA.hasSharedPasscode)
        let clearedMatch = await storeA.verifySharedPasscodeAsync("2468")
        XCTAssertFalse(clearedMatch)
    }

    func testExportPackagePDFUsesUniqueFilenamesAndRejectsWhenLocked() async throws {
        try store.setupPINAndUnlock("7777")
        let addResult = try store.addEvidence(
            imageData: Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]),
            filename: "sample.png",
            mimeType: "image/png",
            who: "A",
            platform: "Zalo",
            occurredNote: "Test",
            isSensitiveUnder18: false
        )
        guard case .saved(let savedItem) = addResult else {
            return XCTFail("Expected saved item")
        }

        let firstURL = try await store.exportPackagePDFAsync(items: [savedItem])
        let secondURL = try await store.exportPackagePDFAsync(items: [savedItem])
        defer {
            try? FileManager.default.removeItem(at: firstURL)
            try? FileManager.default.removeItem(at: secondURL)
        }
        XCTAssertNotEqual(firstURL.lastPathComponent, secondURL.lastPathComponent)

        store.lock()
        do {
            _ = try await store.exportPackagePDFAsync(items: [savedItem])
            XCTFail("Expected locked vault to reject PDF export")
        } catch let error as VaultError {
            XCTAssertEqual(error, .locked)
        }
    }

    func testConcurrentPINVerificationSerializesLockout() async throws {
        try store.setupPINAndUnlock("2468")
        store.lock()

        let targetStore = try XCTUnwrap(store)
        let wrongResults = await withTaskGroup(of: Bool.self, returning: [Bool].self) { group in
            for _ in 0..<(EvidenceVaultStore.maxPINFailuresBeforeLockout + 1) {
                group.addTask {
                    await targetStore.verifyPINAsync("0000")
                }
            }
            var outcomes: [Bool] = []
            for await matched in group {
                outcomes.append(matched)
            }
            return outcomes
        }

        XCTAssertTrue(wrongResults.allSatisfy { !$0 })
        XCTAssertGreaterThan(store.pinLockoutRemainingSeconds, 0)
        let blockedCorrect = await store.verifyPINAsync("2468")
        XCTAssertFalse(blockedCorrect)
    }

    func testDeleteItemEvictsArbitraryCachedThumbnailSizes() async throws {
        try store.setupPINAndUnlock("2468")
        let pngBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
        let pngData = try XCTUnwrap(Data(base64Encoded: pngBase64))
        let addResult = try store.addEvidence(
            imageData: pngData,
            filename: "pixel.png",
            mimeType: "image/png",
            who: "A",
            platform: "Zalo",
            occurredNote: "",
            isSensitiveUnder18: false
        )
        guard case .saved(let savedItem) = addResult else {
            return XCTFail("Expected saved item")
        }

        let loaded = try await store.thumbnailImageAsync(for: savedItem, maxDimension: 300)
        XCTAssertNotNil(loaded)
        XCTAssertNotNil(store.cachedThumbnail(for: savedItem.id, maxDimension: 300))

        try store.deleteItem(savedItem)
        XCTAssertNil(store.cachedThumbnail(for: savedItem.id, maxDimension: 300))
    }

    func testExistingVaultRejectsUnauthenticatedPINSetupWhenBiometricsUnavailable() async throws {
        let biometricStore = EvidenceVaultStore(
            rootURL: tempRoot,
            keychain: keychain,
            biometricsAvailable: { true },
            biometricEvaluator: { _ in .unlocked }
        )
        let unlockResult = await biometricStore.unlockWithBiometrics()
        XCTAssertEqual(unlockResult, .unlocked)
        _ = try biometricStore.addEvidence(
            imageData: Data("protected-evidence".utf8),
            filename: "secret.jpg",
            mimeType: "image/jpeg",
            who: "A",
            platform: "Zalo",
            occurredNote: "Test",
            isSensitiveUnder18: false
        )
        biometricStore.lock()

        let lockedOutStore = EvidenceVaultStore(
            rootURL: tempRoot,
            keychain: keychain,
            biometricsAvailable: { false }
        )
        XCTAssertTrue(lockedOutStore.hasExistingVaultData)
        XCTAssertFalse(lockedOutStore.hasPIN)
        XCTAssertFalse(lockedOutStore.isUnlocked)

        XCTAssertThrowsError(try lockedOutStore.setupPINAndUnlock("1234")) { error in
            XCTAssertEqual(error as? VaultError, .biometricAuthenticationRequired)
        }
        do {
            try await lockedOutStore.setupPINAndUnlockAsync("1234")
            XCTFail("Expected biometricAuthenticationRequired")
        } catch let error as VaultError {
            XCTAssertEqual(error, .biometricAuthenticationRequired)
        }
        XCTAssertThrowsError(try lockedOutStore.setPIN("1234")) { error in
            XCTAssertEqual(error as? VaultError, .biometricAuthenticationRequired)
        }
        XCTAssertThrowsError(try lockedOutStore.configurePINFromSettings(currentPIN: nil, newPIN: "1234")) { error in
            XCTAssertEqual(error as? VaultError, .biometricAuthenticationRequired)
        }
        do {
            try await lockedOutStore.configurePINFromSettingsAsync(currentPIN: nil, newPIN: "1234")
            XCTFail("Expected biometricAuthenticationRequired")
        } catch let error as VaultError {
            XCTAssertEqual(error, .biometricAuthenticationRequired)
        }
        XCTAssertFalse(lockedOutStore.hasPIN)
        XCTAssertFalse(lockedOutStore.isUnlocked)

        let manifestOnlyKeychain = InMemoryVaultKeychainBacking()
        let manifestOnlyStore = EvidenceVaultStore(
            rootURL: tempRoot,
            keychain: manifestOnlyKeychain,
            biometricsAvailable: { false }
        )
        XCTAssertTrue(manifestOnlyStore.hasExistingVaultData)
        XCTAssertThrowsError(try manifestOnlyStore.setupPINAndUnlock("5678")) { error in
            XCTAssertEqual(error as? VaultError, .biometricAuthenticationRequired)
        }
        XCTAssertFalse(manifestOnlyStore.isUnlocked)

        let itemsOnlyRoot = tempRoot.appendingPathComponent("items-only", isDirectory: true)
        let itemsOnlyDir = itemsOnlyRoot.appendingPathComponent("items", isDirectory: true)
        try FileManager.default.createDirectory(at: itemsOnlyDir, withIntermediateDirectories: true)
        try Data("encrypted-blob".utf8).write(to: itemsOnlyDir.appendingPathComponent("\(UUID().uuidString).enc"))
        let itemsOnlyStore = EvidenceVaultStore(
            rootURL: itemsOnlyRoot,
            keychain: InMemoryVaultKeychainBacking(),
            biometricsAvailable: { false }
        )
        XCTAssertTrue(itemsOnlyStore.hasExistingVaultData)
        XCTAssertThrowsError(try itemsOnlyStore.setupPINAndUnlock("5678")) { error in
            XCTAssertEqual(error as? VaultError, .biometricAuthenticationRequired)
        }
        XCTAssertFalse(itemsOnlyStore.isUnlocked)

        let reinstallRoot = tempRoot.appendingPathComponent("reinstall-empty", isDirectory: true)
        let reinstalledStore = EvidenceVaultStore(
            rootURL: reinstallRoot,
            keychain: keychain,
            biometricsAvailable: { false }
        )
        XCTAssertFalse(reinstalledStore.hasExistingVaultData)
        XCTAssertFalse(reinstalledStore.hasPIN)
        try reinstalledStore.setupPINAndUnlock("2468")
        XCTAssertTrue(reinstalledStore.hasPIN)
        XCTAssertTrue(reinstalledStore.isUnlocked)
    }

    func testUnlockRespectsConcurrentLockAndDistinguishesStorageFailureFromInvalidPIN() async throws {
        @MainActor
        final class VaultStoreBox {
            weak var store: EvidenceVaultStore?
        }

        let box = VaultStoreBox()
        let raceStore = EvidenceVaultStore(
            rootURL: tempRoot,
            keychain: keychain,
            biometricsAvailable: { true },
            biometricEvaluator: { _ in
                await MainActor.run {
                    box.store?.lock()
                }
                return .unlocked
            }
        )
        box.store = raceStore

        let raceOutcome = await raceStore.unlockWithBiometrics()
        XCTAssertEqual(raceOutcome, .cancelled)
        XCTAssertFalse(raceStore.isUnlocked)

        try store.setupPINAndUnlock("2468")
        _ = try store.addEvidence(
            imageData: Data("evidence-data".utf8),
            filename: "img.jpg",
            mimeType: "image/jpeg",
            who: "",
            platform: "",
            occurredNote: "",
            isSensitiveUnder18: false
        )
        store.lock()

        let wrongPINOutcome = await store.unlockWithPINResultAsync("0000")
        XCTAssertEqual(wrongPINOutcome, .invalidPIN)

        let manifestURL = tempRoot.appendingPathComponent("manifest.enc")
        try Data("corrupted-ciphertext".utf8).write(to: manifestURL, options: .atomic)

        let corruptedOutcome = await store.unlockWithPINResultAsync("2468")
        guard case .failed(let message) = corruptedOutcome else {
            return XCTFail("Expected .failed for corrupted manifest, got \(corruptedOutcome)")
        }
        XCTAssertFalse(message.contains("Mã PIN không đúng"))
        XCTAssertFalse(store.isUnlocked)

        let removalKeychain = InMemoryVaultKeychainBacking()
        let removalStore = EvidenceVaultStore(
            rootURL: tempRoot.appendingPathComponent("removal-check", isDirectory: true),
            keychain: removalKeychain,
            biometricsAvailable: { true },
            biometricEvaluator: { _ in .unlocked }
        )
        _ = await removalStore.unlockWithBiometrics()
        try removalStore.setPIN("2468")
        try removalKeychain.saveItem(
            data: Data("not-valid-json".utf8),
            service: "com.keben.vault",
            account: "vault.pin.v1"
        )
        do {
            _ = try await removalStore.verifyPINForRemovalAsync("2468")
            XCTFail("Expected corruptedData for malformed PIN record")
        } catch let error as VaultError {
            XCTAssertEqual(error, .corruptedData)
        }
    }

    func testDeferredInitialProbeSurvivesBiometryRefreshBeforeHydration() async throws {
        let seedStore = EvidenceVaultStore(
            userScope: "usr_probe",
            rootURL: tempRoot.appendingPathComponent("probe-scope", isDirectory: true),
            keychain: keychain,
            biometricsAvailable: { false }
        )
        try seedStore.setupPINAndUnlock("2468")
        try await seedStore.syncSharedPasscodeAsync("1357")
        seedStore.lock()

        let deferredStore = EvidenceVaultStore(
            userScope: "usr_probe",
            rootURL: tempRoot.appendingPathComponent("probe-scope", isDirectory: true),
            keychain: keychain,
            biometricsAvailable: { false },
            deferInitialProbe: true
        )
        XCTAssertFalse(deferredStore.hasPIN)
        XCTAssertFalse(deferredStore.hasSharedPasscode)

        deferredStore.refreshBiometryState()
        await deferredStore.refreshBiometryStateAsync()
        await deferredStore.hydrateInitialStateIfNeeded()

        XCTAssertTrue(deferredStore.hasPIN)
        XCTAssertTrue(deferredStore.hasSharedPasscode)
    }

    func testMonotonicLockoutResistsWallClockManipulationAndDecodesLegacyRecord() async throws {
        let clockLock = NSLock()
        nonisolated(unsafe) var currentDate = Date(timeIntervalSince1970: 1_700_000_000)
        nonisolated(unsafe) var currentUptime: TimeInterval = 10_000
        let nowProvider: @Sendable () -> Date = {
            clockLock.withLock { currentDate }
        }
        let uptimeProvider: @Sendable () -> TimeInterval = {
            clockLock.withLock { currentUptime }
        }
        let setClocks: (Date, TimeInterval) -> Void = { date, uptime in
            clockLock.withLock {
                currentDate = date
                currentUptime = uptime
            }
        }

        let customKeychain = InMemoryVaultKeychainBacking()
        let monotonicStore = EvidenceVaultStore(
            rootURL: tempRoot.appendingPathComponent("monotonic", isDirectory: true),
            keychain: customKeychain,
            biometricsAvailable: { false },
            nowProvider: nowProvider,
            uptimeProvider: uptimeProvider
        )
        try monotonicStore.setupPINAndUnlock("2468")
        try await monotonicStore.syncSharedPasscodeAsync("1357")
        monotonicStore.lock()

        for _ in 0..<EvidenceVaultStore.maxPINFailuresBeforeLockout {
            XCTAssertFalse(monotonicStore.unlockWithPIN("0000"))
        }
        XCTAssertEqual(monotonicStore.pinLockoutRemainingSeconds, 30)

        setClocks(Date(timeIntervalSince1970: 1_700_007_205), 10_005)
        XCTAssertEqual(monotonicStore.pinLockoutRemainingSeconds, 25)
        XCTAssertFalse(monotonicStore.unlockWithPIN("2468"))

        setClocks(Date(timeIntervalSince1970: 1_699_913_600), 10_005)
        XCTAssertEqual(monotonicStore.pinLockoutRemainingSeconds, 25)
        XCTAssertLessThanOrEqual(monotonicStore.pinLockoutRemainingSeconds, Int(EvidenceVaultStore.maxLockoutDuration))

        setClocks(Date(timeIntervalSince1970: 1_699_913_631), 10_031)
        XCTAssertEqual(monotonicStore.pinLockoutRemainingSeconds, 0)
        XCTAssertTrue(monotonicStore.unlockWithPIN("2468"))
        monotonicStore.lock()

        setClocks(Date(timeIntervalSince1970: 1_700_000_000), 10_000)
        for _ in 0..<EvidenceVaultStore.maxPINFailuresBeforeLockout {
            XCTAssertFalse(monotonicStore.unlockWithPIN("9999"))
        }

        setClocks(Date(timeIntervalSince1970: 1_700_000_010), 5)
        XCTAssertEqual(monotonicStore.pinLockoutRemainingSeconds, 20)

        setClocks(Date(timeIntervalSince1970: 1_699_900_000), 5)
        XCTAssertEqual(monotonicStore.pinLockoutRemainingSeconds, 30)

        let legacyJSON = Data("{\"failedAttempts\":8,\"lockedUntil\":\"2023-11-15T00:00:00Z\"}".utf8)
        try customKeychain.saveItem(
            data: legacyJSON,
            service: "com.keben.vault",
            account: "vault.pin.throttle.v1"
        )
        setClocks(Date(timeIntervalSince1970: 1_699_900_000), 50)
        XCTAssertEqual(monotonicStore.pinLockoutRemainingSeconds, Int(EvidenceVaultStore.maxLockoutDuration))

        setClocks(Date(timeIntervalSince1970: 1_700_000_000), 20_000)
        for _ in 0..<EvidenceVaultStore.maxPINFailuresBeforeLockout {
            let matched = await monotonicStore.verifySharedPasscodeAsync("0000")
            XCTAssertFalse(matched)
        }
        XCTAssertEqual(monotonicStore.sharedPasscodeLockoutRemainingSeconds, 30)

        setClocks(Date(timeIntervalSince1970: 1_700_003_602), 20_002)
        XCTAssertEqual(monotonicStore.sharedPasscodeLockoutRemainingSeconds, 28)
        let bypassed = await monotonicStore.verifySharedPasscodeAsync("1357")
        XCTAssertFalse(bypassed)
    }

    func testBiometricLockoutMapsToPINFallbackFailureWithoutDevicePasscode() {
        let lockoutError = LAError(.biometryLockout)
        let expected = BiometricUnlockResult.failed("Sinh trắc học tạm khóa do thử nhiều lần. Hãy dùng mã PIN hoặc mã khóa.")
        XCTAssertEqual(
            EvidenceVaultStore.biometricErrorResult(for: lockoutError, duringEvaluation: false),
            expected
        )
        XCTAssertEqual(
            EvidenceVaultStore.biometricErrorResult(for: lockoutError, duringEvaluation: true),
            expected
        )
    }

    func testFreshInstallClearsKeychainServicesOnlyWhenProtectedDataAvailableAndNoExistingArtifacts() throws {
        let suiteName = "keben.install.test.\(UUID().uuidString)"
        let testDefaults = UserDefaults(suiteName: suiteName)!
        defer { testDefaults.removePersistentDomain(forName: suiteName) }

        let cleanSandboxDir = tempRoot.appendingPathComponent("clean-app-support", isDirectory: true)
        try FileManager.default.createDirectory(at: cleanSandboxDir, withIntermediateDirectories: true)

        var deletedServices: [String] = []
        let lockedRun = SharedStore.clearKeychainOnFreshInstallIfNeeded(
            isProtectedDataAvailable: false,
            defaults: testDefaults,
            legacySessionDefaults: testDefaults,
            hasExistingInstallArtifacts: { SharedStore.hasExistingSandboxInstallArtifacts(in: cleanSandboxDir) },
            deleteService: { service in
                deletedServices.append(service)
                return true
            }
        )
        XCTAssertFalse(lockedRun)
        XCTAssertTrue(deletedServices.isEmpty)
        XCTAssertFalse(testDefaults.bool(forKey: SharedStore.installInitializedKey))

        let freshRun = SharedStore.clearKeychainOnFreshInstallIfNeeded(
            isProtectedDataAvailable: true,
            defaults: testDefaults,
            legacySessionDefaults: testDefaults,
            hasExistingInstallArtifacts: { SharedStore.hasExistingSandboxInstallArtifacts(in: cleanSandboxDir) },
            deleteService: { service in
                deletedServices.append(service)
                return true
            }
        )
        XCTAssertTrue(freshRun)
        XCTAssertEqual(Set(deletedServices), [SharedStore.keychainService, EvidenceVaultStore.keychainService])
        XCTAssertTrue(testDefaults.bool(forKey: SharedStore.installInitializedKey))

        deletedServices.removeAll()
        let secondRun = SharedStore.clearKeychainOnFreshInstallIfNeeded(
            isProtectedDataAvailable: true,
            defaults: testDefaults,
            legacySessionDefaults: testDefaults,
            hasExistingInstallArtifacts: { SharedStore.hasExistingSandboxInstallArtifacts(in: cleanSandboxDir) },
            deleteService: { service in
                deletedServices.append(service)
                return true
            }
        )
        XCTAssertFalse(secondRun)
        XCTAssertTrue(deletedServices.isEmpty)

        let legacySuiteName = "keben.install.legacy.\(UUID().uuidString)"
        let legacyDefaults = UserDefaults(suiteName: legacySuiteName)!
        defer { legacyDefaults.removePersistentDomain(forName: legacySuiteName) }
        legacyDefaults.set(Data("legacy".utf8), forKey: "keben.session.v2")

        let legacyRun = SharedStore.clearKeychainOnFreshInstallIfNeeded(
            isProtectedDataAvailable: true,
            defaults: legacyDefaults,
            legacySessionDefaults: legacyDefaults,
            hasExistingInstallArtifacts: { false },
            deleteService: { service in
                deletedServices.append(service)
                return true
            }
        )
        XCTAssertFalse(legacyRun)
        XCTAssertTrue(deletedServices.isEmpty)
        XCTAssertTrue(legacyDefaults.bool(forKey: SharedStore.installInitializedKey))
    }

    func testUpgradeWithExistingVaultDirectoryOrKebenDefaultsPreservesKeychain() throws {
        let vaultUpgradeSuiteName = "keben.upgrade.vault.\(UUID().uuidString)"
        let vaultUpgradeDefaults = UserDefaults(suiteName: vaultUpgradeSuiteName)!
        defer { vaultUpgradeDefaults.removePersistentDomain(forName: vaultUpgradeSuiteName) }

        let upgradeSandboxDir = tempRoot.appendingPathComponent("upgrade-app-support", isDirectory: true)
        let existingVaultDir = upgradeSandboxDir.appendingPathComponent("KeBenVault", isDirectory: true)
        try FileManager.default.createDirectory(at: existingVaultDir, withIntermediateDirectories: true)

        var deletedServices: [String] = []
        let vaultUpgradeCleared = SharedStore.clearKeychainOnFreshInstallIfNeeded(
            isProtectedDataAvailable: true,
            defaults: vaultUpgradeDefaults,
            legacySessionDefaults: vaultUpgradeDefaults,
            hasExistingInstallArtifacts: { SharedStore.hasExistingSandboxInstallArtifacts(in: upgradeSandboxDir) },
            deleteService: { service in
                deletedServices.append(service)
                return true
            }
        )
        XCTAssertFalse(vaultUpgradeCleared)
        XCTAssertTrue(deletedServices.isEmpty)
        XCTAssertTrue(vaultUpgradeDefaults.bool(forKey: SharedStore.installInitializedKey))

        let notifUpgradeSuiteName = "keben.upgrade.notif.\(UUID().uuidString)"
        let notifUpgradeDefaults = UserDefaults(suiteName: notifUpgradeSuiteName)!
        defer { notifUpgradeDefaults.removePersistentDomain(forName: notifUpgradeSuiteName) }

        let notifSandboxDir = tempRoot.appendingPathComponent("upgrade-notif-support", isDirectory: true)
        let existingNotifDir = notifSandboxDir.appendingPathComponent("KeBenNotifications", isDirectory: true)
        try FileManager.default.createDirectory(at: existingNotifDir, withIntermediateDirectories: true)

        let notifUpgradeCleared = SharedStore.clearKeychainOnFreshInstallIfNeeded(
            isProtectedDataAvailable: true,
            defaults: notifUpgradeDefaults,
            legacySessionDefaults: notifUpgradeDefaults,
            hasExistingInstallArtifacts: { SharedStore.hasExistingSandboxInstallArtifacts(in: notifSandboxDir) },
            deleteService: { service in
                deletedServices.append(service)
                return true
            }
        )
        XCTAssertFalse(notifUpgradeCleared)
        XCTAssertTrue(deletedServices.isEmpty)
        XCTAssertTrue(notifUpgradeDefaults.bool(forKey: SharedStore.installInitializedKey))

        let defaultsUpgradeSuiteName = "keben.upgrade.defaults.\(UUID().uuidString)"
        let defaultsUpgradeDefaults = UserDefaults(suiteName: defaultsUpgradeSuiteName)!
        defer { defaultsUpgradeDefaults.removePersistentDomain(forName: defaultsUpgradeSuiteName) }
        defaultsUpgradeDefaults.set("dark", forKey: "keben.appearance")

        let defaultsUpgradeCleared = SharedStore.clearKeychainOnFreshInstallIfNeeded(
            isProtectedDataAvailable: true,
            defaults: defaultsUpgradeDefaults,
            legacySessionDefaults: defaultsUpgradeDefaults,
            hasExistingInstallArtifacts: { false },
            deleteService: { service in
                deletedServices.append(service)
                return true
            }
        )
        XCTAssertFalse(defaultsUpgradeCleared)
        XCTAssertTrue(deletedServices.isEmpty)
        XCTAssertTrue(defaultsUpgradeDefaults.bool(forKey: SharedStore.installInitializedKey))
    }

    func testVaultDirectoriesExcludeBackupWhenPreExistingAndPickedMovieCopiesProtected() throws {
        let vaultParent = tempRoot.appendingPathComponent("KeBenVault", isDirectory: true)
        let scopedRoot = vaultParent.appendingPathComponent("usr_backup_check", isDirectory: true)
        try FileManager.default.createDirectory(at: scopedRoot, withIntermediateDirectories: true)

        let scopedStore = EvidenceVaultStore(
            userScope: "usr_backup_check",
            rootURL: scopedRoot,
            keychain: InMemoryVaultKeychainBacking(),
            biometricsAvailable: { false }
        )
        try scopedStore.setupPINAndUnlock("2468")

        let rootValues = try scopedRoot.resourceValues(forKeys: [.isExcludedFromBackupKey])
        let parentValues = try vaultParent.resourceValues(forKeys: [.isExcludedFromBackupKey])
        XCTAssertEqual(rootValues.isExcludedFromBackup, true)
        XCTAssertEqual(parentValues.isExcludedFromBackup, true)

        let sourceURL = tempRoot.appendingPathComponent("source-video.mp4")
        let destURL = tempRoot.appendingPathComponent("dest-video.mp4")
        let payload = Data(repeating: 0xAB, count: 600_000)
        try payload.write(to: sourceURL)

        try PickedMovieTransfer.copyWithCompleteFileProtection(from: sourceURL, to: destURL)
        XCTAssertEqual(try Data(contentsOf: destURL), payload)
    }

    func testChunkedV2AndLegacyV1BackwardCompatibleEncryptionDecryption() async throws {
        let key = SymmetricKey(size: .bits256)
        let itemID = UUID()
        let chunkSize = 64 * 1024
        let payloadCount = chunkSize * 2 + 1337
        let payload = Data((0..<payloadCount).map { UInt8(($0 &* 29 &+ 13) & 0xFF) })

        let encryptedV2 = try EvidenceVaultStore.encryptDataChunked(
            payload,
            using: key,
            itemID: itemID,
            chunkSize: chunkSize
        )
        XCTAssertEqual(encryptedV2.prefix(4), Data("KBV2".utf8))
        let decryptedV2 = try EvidenceVaultStore.decrypt(data: encryptedV2, using: key, itemID: itemID)
        XCTAssertEqual(decryptedV2, payload)

        let sourceFileURL = tempRoot.appendingPathComponent("chunked-source.bin")
        let encryptedFileURL = tempRoot.appendingPathComponent("chunked-v2.enc")
        let decryptedFileURL = tempRoot.appendingPathComponent("chunked-out.bin")
        try FileManager.default.createDirectory(at: tempRoot, withIntermediateDirectories: true)
        try payload.write(to: sourceFileURL)

        try EvidenceVaultStore.encryptFileChunked(
            from: sourceFileURL,
            to: encryptedFileURL,
            using: key,
            itemID: itemID,
            chunkSize: chunkSize
        )
        try EvidenceVaultStore.decryptFileToFile(
            from: encryptedFileURL,
            to: decryptedFileURL,
            using: key,
            itemID: itemID
        )
        XCTAssertEqual(try Data(contentsOf: decryptedFileURL), payload)

        let encryptedV1 = try EvidenceVaultStore.encrypt(data: payload, using: key)
        XCTAssertEqual(
            try EvidenceVaultStore.decrypt(data: encryptedV1, using: key, itemID: itemID),
            payload
        )
        let legacyEncryptedFileURL = tempRoot.appendingPathComponent("legacy-v1.enc")
        let legacyDecryptedFileURL = tempRoot.appendingPathComponent("legacy-out.bin")
        try encryptedV1.write(to: legacyEncryptedFileURL)
        try EvidenceVaultStore.decryptFileToFile(
            from: legacyEncryptedFileURL,
            to: legacyDecryptedFileURL,
            using: key,
            itemID: itemID
        )
        XCTAssertEqual(try Data(contentsOf: legacyDecryptedFileURL), payload)

        try store.setupPINAndUnlock("2468")
        let multiChunkVideoPayload = Data((0..<1_300_000).map { UInt8(($0 &* 17 &+ 3) & 0xFF) })
        let videoSourceURL = tempRoot.appendingPathComponent("multi-chunk.mp4")
        try multiChunkVideoPayload.write(to: videoSourceURL)

        let addResult = try await store.addEvidenceFromFileAsync(
            fileURL: videoSourceURL,
            filename: "multi-chunk.mp4",
            mimeType: "video/mp4",
            who: "Nhân chứng",
            platform: "Zalo",
            occurredNote: "Video dung lượng lớn",
            isSensitiveUnder18: false
        )
        guard case .saved(let savedVideo) = addResult else {
            return XCTFail("Expected .saved result")
        }
        XCTAssertEqual(savedVideo.sha256Hash, EvidenceVaultStore.sha256Hex(for: multiChunkVideoPayload))
        XCTAssertEqual(store.item(withID: savedVideo.id), savedVideo)

        let onDiskURL = tempRoot.appendingPathComponent(savedVideo.encryptedImageRelPath)
        let onDiskPrefix = try Data(contentsOf: onDiskURL).prefix(4)
        XCTAssertEqual(onDiskPrefix, Data("KBV2".utf8))

        let playbackURL = try await store.temporaryVideoPlaybackURLAsync(for: savedVideo)
        defer { try? FileManager.default.removeItem(at: playbackURL) }
        XCTAssertEqual(try Data(contentsOf: playbackURL), multiChunkVideoPayload)
        XCTAssertEqual(try store.decryptedImageData(for: savedVideo), multiChunkVideoPayload)
    }

    func testChunkedV2RejectsTamperingReorderingTruncationAndItemMismatch() throws {
        try FileManager.default.createDirectory(at: tempRoot, withIntermediateDirectories: true)
        let key = SymmetricKey(size: .bits256)
        let itemID = UUID()
        let otherItemID = UUID()
        let chunkSize = 1024
        let payload = Data((0..<2500).map { UInt8(($0 &* 43 &+ 11) & 0xFF) })

        let encrypted = try EvidenceVaultStore.encryptDataChunked(
            payload,
            using: key,
            itemID: itemID,
            chunkSize: chunkSize
        )
        let chunkRecordSize = 4 + chunkSize + 16
        let headerSize = 24
        let chunk0Range = headerSize..<(headerSize + chunkRecordSize)
        let chunk1Range = chunk0Range.upperBound..<(chunk0Range.upperBound + chunkRecordSize)
        let chunk2Range = chunk1Range.upperBound..<encrypted.count

        var tamperedCiphertext = encrypted
        tamperedCiphertext[headerSize + 10] ^= 0xFF
        XCTAssertThrowsError(
            try EvidenceVaultStore.decrypt(data: tamperedCiphertext, using: key, itemID: itemID)
        ) { error in
            XCTAssertEqual(error as? VaultError, .corruptedData)
        }

        let tamperedFileURL = tempRoot.appendingPathComponent("tampered.enc")
        let tamperedOutURL = tempRoot.appendingPathComponent("tampered.out")
        try tamperedCiphertext.write(to: tamperedFileURL)
        XCTAssertThrowsError(
            try EvidenceVaultStore.decryptFileToFile(
                from: tamperedFileURL,
                to: tamperedOutURL,
                using: key,
                itemID: itemID
            )
        ) { error in
            XCTAssertEqual(error as? VaultError, .corruptedData)
        }
        XCTAssertFalse(FileManager.default.fileExists(atPath: tamperedOutURL.path))

        let truncatedDropFinal = Data(encrypted[0..<chunk1Range.upperBound])
        XCTAssertThrowsError(
            try EvidenceVaultStore.decrypt(data: truncatedDropFinal, using: key, itemID: itemID)
        ) { error in
            XCTAssertEqual(error as? VaultError, .corruptedData)
        }

        var truncatedWithForgedCount = truncatedDropFinal
        truncatedWithForgedCount[20] = 0
        truncatedWithForgedCount[21] = 0
        truncatedWithForgedCount[22] = 0
        truncatedWithForgedCount[23] = 2
        XCTAssertThrowsError(
            try EvidenceVaultStore.decrypt(data: truncatedWithForgedCount, using: key, itemID: itemID)
        ) { error in
            XCTAssertEqual(error as? VaultError, .corruptedData)
        }

        var reordered = Data()
        reordered.append(encrypted[0..<headerSize])
        reordered.append(encrypted[chunk1Range])
        reordered.append(encrypted[chunk0Range])
        reordered.append(encrypted[chunk2Range])
        XCTAssertThrowsError(
            try EvidenceVaultStore.decrypt(data: reordered, using: key, itemID: itemID)
        ) { error in
            XCTAssertEqual(error as? VaultError, .corruptedData)
        }

        var trailingAppended = encrypted
        trailingAppended.append(0x00)
        XCTAssertThrowsError(
            try EvidenceVaultStore.decrypt(data: trailingAppended, using: key, itemID: itemID)
        ) { error in
            XCTAssertEqual(error as? VaultError, .corruptedData)
        }

        XCTAssertThrowsError(
            try EvidenceVaultStore.decrypt(data: encrypted, using: key, itemID: otherItemID)
        ) { error in
            XCTAssertEqual(error as? VaultError, .corruptedData)
        }
    }

    func testPickedMovieStreamingCopyComputesEquivalentSHA256AndByteCount() throws {
        try FileManager.default.createDirectory(at: tempRoot, withIntermediateDirectories: true)
        let sourceURL = tempRoot.appendingPathComponent("streaming-source.mp4")
        let destinationURL = tempRoot.appendingPathComponent("streaming-copy.mp4")
        let payload = Data((0..<612_345).map { UInt8(($0 &* 31 &+ 7) & 0xFF) })
        try payload.write(to: sourceURL)

        let copied = try PickedMovieTransfer.copyWithCompleteFileProtection(
            from: sourceURL,
            to: destinationURL
        )
        let separateFileDigest = try EvidenceVaultStore.sha256Hex(forFileAt: destinationURL)

        XCTAssertEqual(copied.fileURL, destinationURL)
        XCTAssertEqual(copied.byteCount, payload.count)
        XCTAssertEqual(copied.sha256Hex, EvidenceVaultStore.sha256Hex(for: payload))
        XCTAssertEqual(copied.sha256Hex, separateFileDigest.sha256Hex)
        XCTAssertEqual(copied.byteCount, separateFileDigest.byteCount)
        XCTAssertEqual(try Data(contentsOf: destinationURL), payload)
    }

    func testConcurrentThumbnailDeduplicationAcrossMasterKeyAwaitAndLockCancellation() async throws {
        let barrierKeychain = BarrierVaultKeychainBacking()
        let raceStore = EvidenceVaultStore(
            rootURL: tempRoot.appendingPathComponent("thumb-dedup", isDirectory: true),
            keychain: barrierKeychain,
            biometricsAvailable: { false }
        )
        try raceStore.setupPINAndUnlock("2468")

        let pngBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
        let pngData = try XCTUnwrap(Data(base64Encoded: pngBase64))
        let addResult = try raceStore.addEvidence(
            imageData: pngData,
            filename: "dedup.png",
            mimeType: "image/png",
            who: "A",
            platform: "Zalo",
            occurredNote: "",
            isSensitiveUnder18: false
        )
        guard case .saved(let savedItem) = addResult else {
            return XCTFail("Expected saved item")
        }

        raceStore.invalidateCachedMasterKey()
        barrierKeychain.armManualBarrier()

        let firstThumbTask = Task { try await raceStore.thumbnailImageAsync(for: savedItem, maxDimension: 300) }
        let secondThumbTask = Task { try await raceStore.thumbnailImageAsync(for: savedItem, maxDimension: 300) }
        let thumbArrived = await Task.detached(priority: .userInitiated) {
            barrierKeychain.waitForArrivals(1, timeout: 2.0)
        }.value
        XCTAssertTrue(thumbArrived)
        await Task.yield()
        barrierKeychain.releaseBarrier()
        let firstImage = try await firstThumbTask.value
        let secondImage = try await secondThumbTask.value

        let unwrappedFirst = try XCTUnwrap(firstImage)
        let unwrappedSecond = try XCTUnwrap(secondImage)
        XCTAssertTrue(unwrappedFirst === unwrappedSecond)
        XCTAssertEqual(raceStore.inFlightThumbnailTaskCount, 0)
        XCTAssertTrue(raceStore.cachedThumbnail(for: savedItem.id, maxDimension: 300) === unwrappedFirst)

        raceStore.invalidateCachedMasterKey()
        barrierKeychain.armManualBarrier()

        let firstBlurTask = Task { try await raceStore.blurredThumbnailImageAsync(for: savedItem, maxDimension: 300) }
        let secondBlurTask = Task { try await raceStore.blurredThumbnailImageAsync(for: savedItem, maxDimension: 300) }
        let blurArrived = await Task.detached(priority: .userInitiated) {
            barrierKeychain.waitForArrivals(1, timeout: 2.0)
        }.value
        XCTAssertTrue(blurArrived)
        await Task.yield()
        barrierKeychain.releaseBarrier()
        let firstBlurredImage = try await firstBlurTask.value
        let secondBlurredImage = try await secondBlurTask.value

        let unwrappedFirstBlur = try XCTUnwrap(firstBlurredImage)
        let unwrappedSecondBlur = try XCTUnwrap(secondBlurredImage)
        XCTAssertTrue(unwrappedFirstBlur === unwrappedSecondBlur)
        XCTAssertEqual(raceStore.inFlightBlurredTaskCount, 0)

        raceStore.lock()
        XCTAssertTrue(raceStore.unlockWithPIN("2468"))
        raceStore.invalidateCachedMasterKey()
        barrierKeychain.armManualBarrier()

        let pendingTask = Task<UIImage?, Error> {
            try await raceStore.thumbnailImageAsync(for: savedItem, maxDimension: 300)
        }
        let arrived = await Task.detached(priority: .userInitiated) {
            barrierKeychain.waitForArrivals(1, timeout: 2.0)
        }.value
        XCTAssertTrue(arrived)

        raceStore.lock()
        barrierKeychain.releaseBarrier()

        let outcome = await pendingTask.result
        switch outcome {
        case .success(let image):
            XCTAssertNil(image)
        case .failure(let error):
            XCTAssertTrue(error is CancellationError || (error as? VaultError) == .locked)
        }
        XCTAssertEqual(raceStore.inFlightThumbnailTaskCount, 0)
        XCTAssertNil(raceStore.cachedThumbnail(for: savedItem.id, maxDimension: 300))
    }

    func testCompressedJPEGDataSinglePassPreferredFallbackAndRejection() throws {
        let width = 400
        let height = 400
        let bytesPerRow = width * 4
        var pixels = [UInt8](repeating: 0, count: bytesPerRow * height)
        var state: UInt32 = 0x1234_5678
        for pixelOffset in stride(from: 0, to: pixels.count, by: 4) {
            state = state &* 1_664_525 &+ 1_013_904_223
            pixels[pixelOffset] = UInt8((state >> 24) & 0xFF)
            pixels[pixelOffset + 1] = UInt8((state >> 16) & 0xFF)
            pixels[pixelOffset + 2] = UInt8((state >> 8) & 0xFF)
            pixels[pixelOffset + 3] = 255
        }

        let colorSpace = CGColorSpaceCreateDeviceRGB()
        let bitmapInfo = CGBitmapInfo(rawValue: CGImageAlphaInfo.premultipliedLast.rawValue)
        let cgImage: CGImage = try pixels.withUnsafeMutableBytes { buffer in
            guard let baseAddress = buffer.baseAddress,
                  let context = CGContext(
                      data: baseAddress,
                      width: width,
                      height: height,
                      bitsPerComponent: 8,
                      bytesPerRow: bytesPerRow,
                      space: colorSpace,
                      bitmapInfo: bitmapInfo.rawValue
                  ),
                  let created = context.makeImage() else {
                throw VaultError.emptyMedia
            }
            return created
        }
        let pngData = try XCTUnwrap(UIImage(cgImage: cgImage).pngData())
        let source = try XCTUnwrap(CGImageSourceCreateWithData(pngData as CFData, nil))

        let scaled = try XCTUnwrap(CaseEvidenceSupport.previewImage(from: source, maxDimension: 2048))
        let highestQualityData = try XCTUnwrap(scaled.jpegData(compressionQuality: 0.80))
        let lowestQualityData = try XCTUnwrap(scaled.jpegData(compressionQuality: 0.58))
        XCTAssertGreaterThan(highestQualityData.count, lowestQualityData.count)

        let preferredHit = try XCTUnwrap(
            CaseEvidenceSupport.compressedJPEGData(
                from: source,
                preferredMaxBytes: highestQualityData.count + 1024,
                hardMaxBytes: highestQualityData.count + 10_000
            )
        )
        XCTAssertEqual(preferredHit.count, highestQualityData.count)

        let midThreshold = (highestQualityData.count + lowestQualityData.count) / 2
        let lowerQualityPreferredHit = try XCTUnwrap(
            CaseEvidenceSupport.compressedJPEGData(
                from: source,
                preferredMaxBytes: midThreshold,
                hardMaxBytes: highestQualityData.count + 1024
            )
        )
        XCTAssertLessThanOrEqual(lowerQualityPreferredHit.count, midThreshold)

        let fallbackHit = try XCTUnwrap(
            CaseEvidenceSupport.compressedJPEGData(
                from: source,
                preferredMaxBytes: max(1, lowestQualityData.count - 1024),
                hardMaxBytes: highestQualityData.count + 1024
            )
        )
        XCTAssertEqual(fallbackHit.count, highestQualityData.count)

        let rejected = CaseEvidenceSupport.compressedJPEGData(
            from: source,
            preferredMaxBytes: 100,
            hardMaxBytes: max(100, lowestQualityData.count - 1024)
        )
        XCTAssertNil(rejected)
    }

    func testConcurrentMasterKeyCreationNeverOverwritesExistingKey() async throws {
        let barrierKeychain = BarrierVaultKeychainBacking()
        let raceStore = EvidenceVaultStore(
            rootURL: tempRoot.appendingPathComponent("master-key-race", isDirectory: true),
            keychain: barrierKeychain,
            biometricsAvailable: { false }
        )
        try raceStore.setupPINAndUnlock("2468")
        try barrierKeychain.deleteItem(service: EvidenceVaultStore.keychainService, account: "vault.masterkey.v1")
        raceStore.invalidateCachedMasterKey()

        barrierKeychain.armManualBarrier()
        let payloadOne = Data("first-concurrent-payload".utf8)
        let payloadTwo = Data("second-concurrent-payload".utf8)

        let firstAdd = Task {
            try await raceStore.addEvidenceAsync(
                imageData: payloadOne,
                filename: "one.jpg",
                mimeType: "image/jpeg",
                who: "A",
                platform: "Zalo",
                occurredNote: "",
                isSensitiveUnder18: false
            )
        }
        let secondAdd = Task {
            try await raceStore.addEvidenceAsync(
                imageData: payloadTwo,
                filename: "two.jpg",
                mimeType: "image/jpeg",
                who: "B",
                platform: "Zalo",
                occurredNote: "",
                isSensitiveUnder18: false
            )
        }

        let arrived = await Task.detached(priority: .userInitiated) {
            barrierKeychain.waitForArrivals(1, timeout: 2.0)
        }.value
        XCTAssertTrue(arrived)
        await Task.yield()
        barrierKeychain.releaseBarrier()

        let resultOne = try await firstAdd.value
        let resultTwo = try await secondAdd.value
        guard case .saved(let itemOne) = resultOne,
              case .saved(let itemTwo) = resultTwo else {
            return XCTFail("Expected both concurrent saves to succeed")
        }

        XCTAssertEqual(barrierKeychain.masterKeyOverwriteAttempts, 0)
        XCTAssertEqual(barrierKeychain.masterKeyInsertCount, 2)

        raceStore.invalidateCachedMasterKey()
        let decryptedOne = try await raceStore.decryptedImageDataAsync(for: itemOne)
        let decryptedTwo = try await raceStore.decryptedImageDataAsync(for: itemTwo)
        XCTAssertEqual(decryptedOne, payloadOne)
        XCTAssertEqual(decryptedTwo, payloadTwo)
    }

    func testDomainSeparatedKBV3RejectsCrossDomainSwapAndBiometryChangeRequiresPIN() async throws {
        let key = SymmetricKey(size: .bits256)
        let itemA = UUID()
        let itemB = UUID()
        let payload = Data("domain-bound-payload".utf8)

        let sealedThumbA = try EvidenceVaultStore.encrypt(data: payload, using: key, domain: .thumbnail(itemA))
        XCTAssertEqual(sealedThumbA.prefix(4), EvidenceVaultStore.sealedBlobMagic)
        XCTAssertEqual(
            try EvidenceVaultStore.decrypt(data: sealedThumbA, using: key, domain: .thumbnail(itemA)),
            payload
        )
        XCTAssertThrowsError(
            try EvidenceVaultStore.decrypt(data: sealedThumbA, using: key, domain: .item(itemA))
        ) { error in
            XCTAssertEqual(error as? VaultError, .corruptedData)
        }
        XCTAssertThrowsError(
            try EvidenceVaultStore.decrypt(data: sealedThumbA, using: key, domain: .item(itemB))
        ) { error in
            XCTAssertEqual(error as? VaultError, .corruptedData)
        }
        XCTAssertThrowsError(
            try EvidenceVaultStore.decrypt(data: sealedThumbA, using: key, domain: .manifest)
        ) { error in
            XCTAssertEqual(error as? VaultError, .corruptedData)
        }

        let legacyV1 = try EvidenceVaultStore.encrypt(data: payload, using: key)
        XCTAssertEqual(
            try EvidenceVaultStore.decrypt(data: legacyV1, using: key, domain: .manifest),
            payload
        )

        let domainLock = NSLock()
        nonisolated(unsafe) var currentDomainState = Data("biometry-enrollment-v1".utf8)
        let bioStore = EvidenceVaultStore(
            rootURL: tempRoot.appendingPathComponent("bio-domain", isDirectory: true),
            keychain: InMemoryVaultKeychainBacking(),
            biometricsAvailable: { true },
            biometricEvaluator: { _ in .unlocked },
            biometryDomainStateProvider: {
                domainLock.withLock { currentDomainState }
            }
        )
        let firstUnlock = await bioStore.unlockWithBiometrics()
        XCTAssertEqual(firstUnlock, .unlocked)
        try bioStore.setPIN("2468")
        bioStore.lock()

        let sameDomainUnlock = await bioStore.unlockWithBiometrics()
        XCTAssertEqual(sameDomainUnlock, .unlocked)
        bioStore.lock()

        domainLock.withLock { currentDomainState = Data("biometry-enrollment-v2".utf8) }
        let changedDomainUnlock = await bioStore.unlockWithBiometrics()
        guard case .failed = changedDomainUnlock else {
            return XCTFail("Expected biometric unlock rejection when enrollment domain state changes")
        }
        XCTAssertFalse(bioStore.isUnlocked)

        XCTAssertTrue(bioStore.unlockWithPIN("2468"))
        bioStore.lock()
        let reauthorizedUnlock = await bioStore.unlockWithBiometrics()
        XCTAssertEqual(reauthorizedUnlock, .unlocked)
    }

    func testPurgeOrphanedTemporaryArtifactsSweepsCrashLeftoversAndKeepsActiveFiles() throws {
        let sweepDir = tempRoot.appendingPathComponent("sweep-tmp", isDirectory: true)
        try FileManager.default.createDirectory(at: sweepDir, withIntermediateDirectories: true)

        let leftoverVideo = sweepDir.appendingPathComponent("keben-vplay-crash.mp4")
        let leftoverPDF = sweepDir.appendingPathComponent("KeBen-BangChung-crash.pdf")
        let leftoverUpload = sweepDir.appendingPathComponent("keben-upload-crash.tmp")
        let activeVideo = sweepDir.appendingPathComponent("keben-vplay-active.mp4")
        let unrelated = sweepDir.appendingPathComponent("notes.txt")

        for url in [leftoverVideo, leftoverPDF, leftoverUpload, activeVideo, unrelated] {
            try Data("payload".utf8).write(to: url)
        }
        EvidenceVaultStore.registerActiveTemporaryArtifact(activeVideo)
        defer { EvidenceVaultStore.unregisterActiveTemporaryArtifact(activeVideo) }

        EvidenceVaultStore.purgeOrphanedTemporaryArtifacts(in: sweepDir)

        XCTAssertFalse(FileManager.default.fileExists(atPath: leftoverVideo.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: leftoverPDF.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: leftoverUpload.path))
        XCTAssertTrue(FileManager.default.fileExists(atPath: activeVideo.path))
        XCTAssertTrue(FileManager.default.fileExists(atPath: unrelated.path))
    }

    func testHydrateInitialStateRetriesAfterInteractionNotAllowed() async throws {
        let lockedKeychain = InMemoryVaultKeychainBacking()
        let seedStore = EvidenceVaultStore(
            userScope: "usr_hydrate_retry",
            rootURL: tempRoot.appendingPathComponent("hydrate-retry", isDirectory: true),
            keychain: lockedKeychain,
            biometricsAvailable: { false }
        )
        try seedStore.setupPINAndUnlock("2468")
        try await seedStore.syncSharedPasscodeAsync("1357")
        seedStore.lock()

        lockedKeychain.setNextLoadError(.keychainFailure(errSecInteractionNotAllowed))
        let deferredStore = EvidenceVaultStore(
            userScope: "usr_hydrate_retry",
            rootURL: tempRoot.appendingPathComponent("hydrate-retry", isDirectory: true),
            keychain: lockedKeychain,
            biometricsAvailable: { false },
            deferInitialProbe: true
        )
        await deferredStore.hydrateInitialStateIfNeeded()
        XCTAssertFalse(deferredStore.hasPIN)
        XCTAssertFalse(deferredStore.hasSharedPasscode)

        lockedKeychain.setNextLoadError(nil)
        await deferredStore.hydrateInitialStateIfNeeded()
        XCTAssertTrue(deferredStore.hasPIN)
        XCTAssertTrue(deferredStore.hasSharedPasscode)
    }

    func testLockoutResistsClockAdvanceRebootPBKDF2ValidationAndSharedPasscodeUpgrade() async throws {
        let clockLock = NSLock()
        nonisolated(unsafe) var currentDate = Date(timeIntervalSince1970: 1_700_000_000)
        nonisolated(unsafe) var currentUptime: TimeInterval = 10_000
        let customKeychain = InMemoryVaultKeychainBacking()
        let hardenedStore = EvidenceVaultStore(
            rootURL: tempRoot.appendingPathComponent("reboot-lockout", isDirectory: true),
            keychain: customKeychain,
            biometricsAvailable: { false },
            nowProvider: { clockLock.withLock { currentDate } },
            uptimeProvider: { clockLock.withLock { currentUptime } }
        )
        try hardenedStore.setupPINAndUnlock("2468")
        hardenedStore.lock()

        for _ in 0..<EvidenceVaultStore.maxPINFailuresBeforeLockout {
            XCTAssertFalse(hardenedStore.unlockWithPIN("0000"))
        }
        XCTAssertEqual(hardenedStore.pinLockoutRemainingSeconds, 30)

        clockLock.withLock {
            currentDate = Date(timeIntervalSince1970: 1_700_003_605)
            currentUptime = 5
        }
        XCTAssertGreaterThan(hardenedStore.pinLockoutRemainingSeconds, 0)
        XCTAssertFalse(hardenedStore.unlockWithPIN("2468"))

        XCTAssertThrowsError(
            try EvidenceVaultStore.derivePBKDF2SHA256(pin: "1234", salt: Data(), iterations: 210_000)
        ) { error in
            XCTAssertEqual(error as? VaultError, .corruptedData)
        }
        XCTAssertThrowsError(
            try EvidenceVaultStore.derivePBKDF2SHA256(pin: "1234", salt: Data(repeating: 1, count: 16), iterations: 0)
        ) { error in
            XCTAssertEqual(error as? VaultError, .corruptedData)
        }
        XCTAssertThrowsError(
            try EvidenceVaultStore.derivePBKDF2SHA256(pin: "1234", salt: Data(repeating: 1, count: 16), iterations: Int.max)
        ) { error in
            XCTAssertEqual(error as? VaultError, .corruptedData)
        }

        let legacySalt = Data(repeating: 9, count: 16)
        let legacyDigest = EvidenceVaultStore.deriveLegacySHA256Loop(
            pin: "1357",
            salt: legacySalt,
            iterations: EvidenceVaultStore.legacyPINHashIterations
        )
        let legacyRecord = StoredPINRecord(
            algorithm: .legacySHA256Loop,
            salt: legacySalt,
            iterations: EvidenceVaultStore.legacyPINHashIterations,
            digest: legacyDigest
        )
        try customKeychain.saveItem(
            data: try JSONEncoder().encode(legacyRecord),
            service: EvidenceVaultStore.keychainService,
            account: "vault.sharedpasscode.v1"
        )
        let verified = await hardenedStore.verifySharedPasscodeAsync("1357")
        XCTAssertTrue(verified)
        let upgradedRaw = try XCTUnwrap(try customKeychain.loadItem(
            service: EvidenceVaultStore.keychainService,
            account: "vault.sharedpasscode.v1"
        ))
        let upgradedRecord = try JSONDecoder().decode(StoredPINRecord.self, from: upgradedRaw)
        XCTAssertEqual(upgradedRecord.algorithm, .pbkdf2SHA256)
        XCTAssertEqual(upgradedRecord.iterations, EvidenceVaultStore.pinHashIterations)
    }

    func testCancelledExportThrowsCancellationErrorAndEstimatedByteCountMatchesPayload() async throws {
        try store.setupPINAndUnlock("2468")
        let videoPayload = Data((0..<120_000).map { UInt8($0 & 0xFF) })
        let videoSource = tempRoot.appendingPathComponent("size-check.mp4")
        try FileManager.default.createDirectory(at: tempRoot, withIntermediateDirectories: true)
        try videoPayload.write(to: videoSource)

        let saved = try await store.addEvidenceFromFileAsync(
            fileURL: videoSource,
            filename: "size-check.mp4",
            mimeType: "video/mp4",
            who: "",
            platform: "",
            occurredNote: "",
            isSensitiveUnder18: false
        )
        guard case .saved(let savedItem) = saved else {
            return XCTFail("Expected saved item")
        }

        let estimatedBytes = try await store.estimatedPlaintextByteCountAsync(for: savedItem)
        XCTAssertEqual(estimatedBytes, videoPayload.count)

        let cancelledTask = Task {
            withUnsafeCurrentTask { $0?.cancel() }
            return try await self.store.exportPackagePDFDataAsync(items: [savedItem])
        }
        do {
            _ = try await cancelledTask.value
            XCTFail("Expected CancellationError")
        } catch is CancellationError {
        } catch {
            XCTFail("Expected CancellationError, got \(error)")
        }
    }

    func testWave5BiometryGuardProtectsSharedPasscodeAndVaultPINThrottle() async throws {
        let domainLock = NSLock()
        nonisolated(unsafe) var currentDomainState = Data("bio-v1".utf8)
        let keychain = InMemoryVaultKeychainBacking()
        let bioStore = EvidenceVaultStore(
            rootURL: tempRoot.appendingPathComponent("wave5-bio-guard", isDirectory: true),
            keychain: keychain,
            biometricsAvailable: { true },
            biometricEvaluator: { _ in .unlocked },
            biometryDomainStateProvider: {
                domainLock.withLock { currentDomainState }
            }
        )
        let initialUnlock = await bioStore.unlockWithBiometrics()
        XCTAssertEqual(initialUnlock, .unlocked)
        try bioStore.setPIN("2468")
        try await bioStore.syncSharedPasscodeAsync("1357")
        bioStore.lock()

        for _ in 0..<(EvidenceVaultStore.maxPINFailuresBeforeLockout - 1) {
            XCTAssertFalse(bioStore.unlockWithPIN("0000"))
        }
        XCTAssertEqual(bioStore.remainingPINAttemptsBeforeLockout, 1)

        let sharedAuthSameDomain = await bioStore.authenticateBiometrics()
        XCTAssertEqual(sharedAuthSameDomain, .unlocked)
        XCTAssertEqual(bioStore.remainingPINAttemptsBeforeLockout, 1)
        XCTAssertFalse(bioStore.unlockWithPIN("0000"))
        XCTAssertGreaterThan(bioStore.pinLockoutRemainingSeconds, 0)

        domainLock.withLock { currentDomainState = Data("bio-v2".utf8) }
        let sharedAuthChangedDomain = await bioStore.authenticateBiometrics()
        guard case .failed = sharedAuthChangedDomain else {
            return XCTFail("Expected authenticateBiometrics rejection after biometry enrollment change")
        }

        let sharedVerified = await bioStore.verifySharedPasscodeAsync("1357")
        XCTAssertTrue(sharedVerified)
        let sharedAuthReauthorized = await bioStore.authenticateBiometrics()
        XCTAssertEqual(sharedAuthReauthorized, .unlocked)

        keychain.setNextLoadError(.keychainFailure(errSecInteractionNotAllowed))
        let sharedAuthKeychainError = await bioStore.authenticateBiometrics()
        keychain.setNextLoadError(nil)
        guard case .failed = sharedAuthKeychainError else {
            return XCTFail("Expected fail-closed rejection when Keychain throws non-notFound error")
        }
    }

    func testWave5ExpiredLockoutDoesNotResurrectAfterReboot() async throws {
        let clockLock = NSLock()
        nonisolated(unsafe) var currentDate = Date(timeIntervalSince1970: 1_700_000_000)
        nonisolated(unsafe) var currentUptime: TimeInterval = 500_000
        let customKeychain = InMemoryVaultKeychainBacking()
        let rebootStore = EvidenceVaultStore(
            rootURL: tempRoot.appendingPathComponent("wave5-reboot-expiry", isDirectory: true),
            keychain: customKeychain,
            biometricsAvailable: { false },
            nowProvider: { clockLock.withLock { currentDate } },
            uptimeProvider: { clockLock.withLock { currentUptime } }
        )
        try rebootStore.setupPINAndUnlock("2468")
        rebootStore.lock()

        for _ in 0..<EvidenceVaultStore.maxPINFailuresBeforeLockout {
            XCTAssertFalse(rebootStore.unlockWithPIN("0000"))
        }
        XCTAssertEqual(rebootStore.pinLockoutRemainingSeconds, 30)

        clockLock.withLock {
            currentDate = currentDate.addingTimeInterval(40)
            currentUptime += 40
        }
        XCTAssertEqual(rebootStore.pinLockoutRemainingSeconds, 0)

        clockLock.withLock {
            currentDate = currentDate.addingTimeInterval(86_400)
            currentUptime = 15
        }
        XCTAssertEqual(rebootStore.pinLockoutRemainingSeconds, 0)
        XCTAssertTrue(rebootStore.unlockWithPIN("2468"))
    }

    func testWave5TempSweepScrubsDottedPlaintextAndLockPreservesActiveUploads() async throws {
        try store.setupPINAndUnlock("2468")
        let sweepDir = tempRoot.appendingPathComponent("wave5-sweep", isDirectory: true)
        try FileManager.default.createDirectory(at: sweepDir, withIntermediateDirectories: true)

        let dottedUpload = sweepDir.appendingPathComponent(".keben-upload-crash.tmp")
        let dottedPDFImg = sweepDir.appendingPathComponent(".keben-pdfimg-crash.tmp")
        try Data("orphan-upload".utf8).write(to: dottedUpload)
        try Data("orphan-pdfimg".utf8).write(to: dottedPDFImg)

        EvidenceVaultStore.purgeOrphanedTemporaryArtifacts(in: sweepDir)
        XCTAssertFalse(FileManager.default.fileExists(atPath: dottedUpload.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: dottedPDFImg.path))

        let activeUploadURL = FileManager.default.temporaryDirectory
            .appendingPathComponent("keben-upload-\(UUID().uuidString).tmp")
        try Data("in-flight-upload".utf8).write(to: activeUploadURL)
        EvidenceVaultStore.registerActiveTemporaryArtifact(activeUploadURL)
        defer {
            EvidenceVaultStore.unregisterActiveTemporaryArtifact(activeUploadURL)
            try? FileManager.default.removeItem(at: activeUploadURL)
        }

        store.lock()
        await store.waitForPendingCleanup()
        XCTAssertTrue(FileManager.default.fileExists(atPath: activeUploadURL.path))
    }

    func testWave5MasterKeyMissingRefusesDecoyKeyForExistingCiphertext() async throws {
        let keychain = InMemoryVaultKeychainBacking()
        let vaultRoot = tempRoot.appendingPathComponent("wave5-missing-key", isDirectory: true)
        let guardedStore = EvidenceVaultStore(
            rootURL: vaultRoot,
            keychain: keychain,
            biometricsAvailable: { false }
        )
        try guardedStore.setupPINAndUnlock("2468")
        _ = try guardedStore.addEvidence(
            imageData: Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]),
            filename: "evidence.png",
            mimeType: "image/png",
            who: "A",
            platform: "Chat",
            occurredNote: "Test",
            isSensitiveUnder18: false
        )
        guardedStore.lock()

        try keychain.deleteItem(service: EvidenceVaultStore.keychainService, account: "vault.masterkey.v1")
        let result = await guardedStore.unlockWithPINResultAsync("2468")
        guard case .failed(let message) = result else {
            return XCTFail("Expected .failed(.masterKeyMissing), got \(result)")
        }
        XCTAssertEqual(message, VaultError.masterKeyMissing.localizedDescription)
        XCTAssertNil(try keychain.loadItem(service: EvidenceVaultStore.keychainService, account: "vault.masterkey.v1"))
    }

    func testWave5PINScenePhaseAndIntroThermalFrameRatePolicies() {
        XCTAssertEqual(
            VaultPINSceneTransitionAction.action(for: .inactive, isAuthenticatingVault: true),
            .preserveBiometricFlow
        )
        XCTAssertEqual(
            VaultPINSceneTransitionAction.action(for: .inactive, isAuthenticatingVault: false),
            .dismissKeyboard
        )
        XCTAssertEqual(
            VaultPINSceneTransitionAction.action(for: .background, isAuthenticatingVault: true),
            .clearAndCancel
        )
        XCTAssertEqual(
            VaultPINSceneTransitionAction.action(for: .active, isAuthenticatingVault: false),
            .refreshLockout
        )

        XCTAssertEqual(
            IntroMotionFrameRatePolicy.preferredRange(
                gentleDrift: false,
                isLowPowerModeEnabled: false,
                thermalState: .nominal
            ).preferred,
            120
        )
        XCTAssertEqual(
            IntroMotionFrameRatePolicy.preferredRange(
                gentleDrift: false,
                isLowPowerModeEnabled: true,
                thermalState: .nominal
            ).preferred,
            60
        )
        XCTAssertEqual(
            IntroMotionFrameRatePolicy.preferredRange(
                gentleDrift: false,
                isLowPowerModeEnabled: false,
                thermalState: .serious
            ).preferred,
            60
        )
        XCTAssertEqual(
            IntroMotionFrameRatePolicy.preferredRange(
                gentleDrift: false,
                isLowPowerModeEnabled: false,
                thermalState: .critical
            ).preferred,
            30
        )
    }

    func testWave7SeparateBiometryDomainsFailClosedNilAndNoSilentTOFU() async throws {
        let domainLock = NSLock()
        nonisolated(unsafe) var currentDomainState: Data? = Data("bio-domain-v1".utf8)
        let keychain = InMemoryVaultKeychainBacking()
        let vaultRoot = tempRoot.appendingPathComponent("wave7-bio-split", isDirectory: true)
        let bioStore = EvidenceVaultStore(
            rootURL: vaultRoot,
            keychain: keychain,
            biometricsAvailable: { true },
            biometricEvaluator: { _ in .unlocked },
            biometryDomainStateProvider: {
                domainLock.withLock { currentDomainState }
            }
        )

        let firstUnlock = await bioStore.unlockWithBiometrics()
        XCTAssertEqual(firstUnlock, .unlocked)
        try bioStore.setPIN("2468")
        try await bioStore.syncSharedPasscodeAsync("1357")
        bioStore.lock()

        domainLock.withLock { currentDomainState = Data("bio-domain-v2".utf8) }
        guard case .failed = await bioStore.unlockWithBiometrics() else {
            return XCTFail("Expected vault biometric unlock rejection on domain change")
        }
        guard case .failed = await bioStore.authenticateBiometrics() else {
            return XCTFail("Expected shared passcode biometric rejection on domain change")
        }

        let sharedVerified = await bioStore.verifySharedPasscodeAsync("1357")
        XCTAssertTrue(sharedVerified)
        let sharedReauth = await bioStore.authenticateBiometrics()
        XCTAssertEqual(sharedReauth, .unlocked)

        guard case .failed = await bioStore.unlockWithBiometrics() else {
            return XCTFail("Shared 4-digit passcode verification must never re-authorize Evidence Vault Face ID")
        }
        XCTAssertFalse(bioStore.isUnlocked)

        XCTAssertTrue(bioStore.unlockWithPIN("2468"))
        bioStore.lock()
        let vaultReauth = await bioStore.unlockWithBiometrics()
        XCTAssertEqual(vaultReauth, .unlocked)
        bioStore.lock()

        domainLock.withLock { currentDomainState = nil }
        guard case .failed = await bioStore.unlockWithBiometrics() else {
            return XCTFail("Expected fail-closed rejection when biometry domain state is nil")
        }
        guard case .failed = await bioStore.authenticateBiometrics() else {
            return XCTFail("Expected fail-closed rejection on authenticateBiometrics when domain state is nil")
        }

        domainLock.withLock { currentDomainState = Data("bio-domain-v2".utf8) }
        try keychain.deleteItem(service: EvidenceVaultStore.keychainService, account: "vault.biometry.domain.pin.v1")
        guard case .failed = await bioStore.unlockWithBiometrics() else {
            return XCTFail("Expected fail-closed rejection with no silent TOFU when Vault PIN is configured")
        }
        try keychain.deleteItem(service: EvidenceVaultStore.keychainService, account: "vault.biometry.domain.shared.v1")
        guard case .failed = await bioStore.authenticateBiometrics() else {
            return XCTFail("Expected fail-closed rejection with no silent TOFU when shared passcode is configured")
        }

        let bioOnlyKeychain = InMemoryVaultKeychainBacking()
        let bioOnlyStore = EvidenceVaultStore(
            rootURL: tempRoot.appendingPathComponent("wave7-bio-only", isDirectory: true),
            keychain: bioOnlyKeychain,
            biometricsAvailable: { true },
            biometricEvaluator: { _ in .unlocked },
            biometryDomainStateProvider: {
                domainLock.withLock { currentDomainState }
            }
        )
        let bioOnlyInitial = await bioOnlyStore.unlockWithBiometrics()
        XCTAssertEqual(bioOnlyInitial, .unlocked)
        bioOnlyStore.lock()

        domainLock.withLock { currentDomainState = Data("bio-domain-v3".utf8) }
        guard case .failed = await bioOnlyStore.unlockWithBiometrics() else {
            return XCTFail("Expected biometric-only vault to reject changed enrollment domain state")
        }
    }

    func testWave7LockoutBootSessionUUIDMultiRebootConvergenceAndTrustedServerExpiry() async throws {
        let clockLock = NSLock()
        nonisolated(unsafe) var currentDate = Date(timeIntervalSince1970: 1_700_000_000)
        nonisolated(unsafe) var currentUptime: TimeInterval = 50_000
        nonisolated(unsafe) var currentBootUUID = "boot-session-1"
        let customKeychain = InMemoryVaultKeychainBacking()
        let rebootStore = EvidenceVaultStore(
            rootURL: tempRoot.appendingPathComponent("wave7-reboot-convergence", isDirectory: true),
            keychain: customKeychain,
            biometricsAvailable: { false },
            nowProvider: { clockLock.withLock { currentDate } },
            uptimeProvider: { clockLock.withLock { currentUptime } },
            bootSessionUUIDProvider: { clockLock.withLock { currentBootUUID } }
        )
        try rebootStore.setupPINAndUnlock("2468")
        rebootStore.lock()

        for _ in 0..<(EvidenceVaultStore.maxPINFailuresBeforeLockout + 3) {
            clockLock.withLock {
                currentDate = currentDate.addingTimeInterval(1000)
                currentUptime += 1000
            }
            _ = rebootStore.unlockWithPIN("0000")
        }
        XCTAssertEqual(rebootStore.pinLockoutRemainingSeconds, 900)

        clockLock.withLock {
            currentBootUUID = "boot-session-2"
            currentUptime = 400
            currentDate = currentDate.addingTimeInterval(400)
        }
        XCTAssertEqual(rebootStore.pinLockoutRemainingSeconds, 500)

        clockLock.withLock {
            currentBootUUID = "boot-session-3"
            currentUptime = 300
            currentDate = currentDate.addingTimeInterval(300)
        }
        XCTAssertEqual(rebootStore.pinLockoutRemainingSeconds, 200)

        clockLock.withLock {
            currentBootUUID = "boot-session-4"
            currentUptime = 205
            currentDate = currentDate.addingTimeInterval(205)
        }
        XCTAssertEqual(rebootStore.pinLockoutRemainingSeconds, 0)
        XCTAssertTrue(rebootStore.unlockWithPIN("2468"))
        rebootStore.lock()

        let serverOrigin = Date(timeIntervalSince1970: 1_750_000_000)
        clockLock.withLock {
            currentBootUUID = "boot-session-5"
            currentUptime = 10_000
            currentDate = Date(timeIntervalSince1970: 1_577_836_800)
        }
        rebootStore.reconcileTrustedServerDate(serverOrigin)

        for _ in 0..<EvidenceVaultStore.maxPINFailuresBeforeLockout {
            XCTAssertFalse(rebootStore.unlockWithPIN("0000"))
        }
        XCTAssertEqual(rebootStore.pinLockoutRemainingSeconds, 30)

        rebootStore.reconcileTrustedServerDate(serverOrigin.addingTimeInterval(10))
        XCTAssertGreaterThan(rebootStore.pinLockoutRemainingSeconds, 0)

        clockLock.withLock {
            currentBootUUID = "boot-session-6"
            currentUptime = 15
            currentDate = serverOrigin.addingTimeInterval(172_800)
        }
        rebootStore.reconcileTrustedServerDate(serverOrigin.addingTimeInterval(172_800))
        XCTAssertEqual(rebootStore.pinLockoutRemainingSeconds, 0)
        XCTAssertTrue(rebootStore.unlockWithPIN("2468"))
    }

    func testWave7EXIFAndGPSStrippedBeforeUploadSHA256AndMasterKeyMissingReset() async throws {
        let colorSpace = CGColorSpaceCreateDeviceRGB()
        let context = try XCTUnwrap(
            CGContext(
                data: nil,
                width: 64,
                height: 48,
                bitsPerComponent: 8,
                bytesPerRow: 0,
                space: colorSpace,
                bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue
            )
        )
        context.setFillColor(red: 0.15, green: 0.45, blue: 0.75, alpha: 1.0)
        context.fill(CGRect(x: 0, y: 0, width: 64, height: 48))
        let cgImage = try XCTUnwrap(context.makeImage())

        let dirtyMutable = NSMutableData()
        let destination = try XCTUnwrap(
            CGImageDestinationCreateWithData(dirtyMutable, UTType.jpeg.identifier as CFString, 1, nil)
        )
        let dirtyProps: [CFString: Any] = [
            kCGImagePropertyOrientation: 6,
            kCGImagePropertyGPSDictionary: [
                kCGImagePropertyGPSLatitude: 21.0285,
                kCGImagePropertyGPSLongitude: 105.8542
            ],
            kCGImagePropertyExifDictionary: [
                kCGImagePropertyExifDateTimeOriginal: "2026:12:19 10:00:00",
                kCGImagePropertyExifUserComment: "student-home-address"
            ],
            kCGImagePropertyTIFFDictionary: [
                kCGImagePropertyTIFFMake: "Apple",
                kCGImagePropertyTIFFModel: "iPhone 16 Pro"
            ]
        ]
        CGImageDestinationAddImage(destination, cgImage, dirtyProps as CFDictionary)
        XCTAssertTrue(CGImageDestinationFinalize(destination))
        let dirtyData = dirtyMutable as Data
        let dirtySHA256 = EvidenceVaultStore.sha256Hex(for: dirtyData)

        let prepared = try XCTUnwrap(
            CaseEvidenceSupport.prepareVaultImageForUpload(
                data: dirtyData,
                mimeType: "image/jpeg",
                filename: "photo.jpg",
                sha256Hash: dirtySHA256
            )
        )
        let uploadData = try XCTUnwrap(prepared.uploadData)
        XCTAssertEqual(prepared.sha256Hash, EvidenceVaultStore.sha256Hex(for: uploadData))
        XCTAssertNotEqual(prepared.sha256Hash, dirtySHA256)

        let cleanSource = try XCTUnwrap(CGImageSourceCreateWithData(uploadData as CFData, nil))
        let cleanProps = try XCTUnwrap(CGImageSourceCopyPropertiesAtIndex(cleanSource, 0, nil) as? [CFString: Any])
        XCTAssertNil(cleanProps[kCGImagePropertyGPSDictionary])
        XCTAssertNil(cleanProps[kCGImagePropertyTIFFDictionary])
        XCTAssertNil(cleanProps[kCGImagePropertyIPTCDictionary])
        XCTAssertEqual((cleanProps[kCGImagePropertyPixelWidth] as? NSNumber)?.intValue, 48)
        XCTAssertEqual((cleanProps[kCGImagePropertyPixelHeight] as? NSNumber)?.intValue, 64)
        let cleanASCII = String(decoding: uploadData, as: UTF8.self)
        XCTAssertFalse(cleanASCII.contains("iPhone 16 Pro"))
        XCTAssertFalse(cleanASCII.contains("student-home-address"))
        XCTAssertFalse(cleanASCII.contains("Exif"))

        let resetKeychain = InMemoryVaultKeychainBacking()
        let resetRoot = tempRoot.appendingPathComponent("wave7-masterkey-reset", isDirectory: true)
        let resetStore = EvidenceVaultStore(
            rootURL: resetRoot,
            keychain: resetKeychain,
            biometricsAvailable: { false }
        )
        try resetStore.setupPINAndUnlock("2468")
        _ = try resetStore.addEvidence(
            imageData: uploadData,
            filename: "clean.jpg",
            mimeType: "image/jpeg",
            who: "A",
            platform: "Chat",
            occurredNote: "Note",
            isSensitiveUnder18: false
        )
        resetStore.lock()

        do {
            try await resetStore.resetOrphanedVaultAfterMissingMasterKeyAsync()
            XCTFail("Expected reset refusal before missing master key authentication")
        } catch let error as VaultError {
            XCTAssertEqual(error, .locked)
        }

        try resetKeychain.deleteItem(service: EvidenceVaultStore.keychainService, account: "vault.masterkey.v1")
        let unlockResult = await resetStore.unlockWithPINResultAsync("2468")
        guard case .failed(let message) = unlockResult else {
            return XCTFail("Expected .failed(masterKeyMissing)")
        }
        XCTAssertEqual(message, VaultError.masterKeyMissing.localizedDescription)
        XCTAssertTrue(resetStore.isMasterKeyMissingRecoveryAvailable)

        try await resetStore.resetOrphanedVaultAfterMissingMasterKeyAsync()
        XCTAssertTrue(resetStore.isUnlocked)
        XCTAssertFalse(resetStore.isMasterKeyMissingRecoveryAvailable)
        XCTAssertTrue(resetStore.items.isEmpty)
        XCTAssertNotNil(try resetKeychain.loadItem(service: EvidenceVaultStore.keychainService, account: "vault.masterkey.v1"))
    }

    func testWave7FuzzVaultCryptoFramingEstimatedByteCountAndLockoutStateMachine() throws {
        struct SeededPRNG {
            var state: UInt64

            mutating func nextUInt64() -> UInt64 {
                state &+= 0x9E37_79B9_7F4A_7C15
                var value = state
                value = (value ^ (value >> 30)) &* 0xBF58_476D_1CE4_E5B9
                value = (value ^ (value >> 27)) &* 0x94D0_49BB_1331_11EB
                return value ^ (value >> 31)
            }

            mutating func nextInt(_ upperBound: Int) -> Int {
                Int(nextUInt64() % UInt64(max(1, upperBound)))
            }
        }

        var rng = SeededPRNG(state: 0x5EED_C0DE_2026_0001)
        let fuzzDir = tempRoot.appendingPathComponent("wave7-crypto-fuzz", isDirectory: true)
        try FileManager.default.createDirectory(at: fuzzDir, withIntermediateDirectories: true)
        let key = SymmetricKey(size: .bits256)
        let itemID = UUID()
        let otherItemID = UUID()

        let basePlaintext = Data((0..<4096).map { UInt8($0 & 0xFF) })
        let validKBV3 = try EvidenceVaultStore.encrypt(data: basePlaintext, using: key, domain: .item(itemID))
        let sourceURL = fuzzDir.appendingPathComponent("plain.bin")
        let encryptedURL = fuzzDir.appendingPathComponent("valid.kbv2")
        try basePlaintext.write(to: sourceURL)
        try EvidenceVaultStore.encryptFileChunked(
            from: sourceURL,
            to: encryptedURL,
            using: key,
            itemID: itemID,
            chunkSize: 1024
        )
        let validKBV2 = try Data(contentsOf: encryptedURL)
        XCTAssertEqual(try EvidenceVaultStore.estimatedPlaintextByteCount(at: encryptedURL), basePlaintext.count)

        let badChunkCounts: [UInt32] = [0, 5, 1000, 0x7FFF_FFFF, UInt32.max]
        for badCount in badChunkCounts {
            var corrupted = validKBV2
            var countBytes = badCount.bigEndian
            withUnsafeBytes(of: &countBytes) { raw in
                corrupted.replaceSubrange(20..<24, with: raw)
            }
            let corruptedURL = fuzzDir.appendingPathComponent("bad-count-\(badCount).kbv2")
            try corrupted.write(to: corruptedURL)
            XCTAssertThrowsError(try EvidenceVaultStore.estimatedPlaintextByteCount(at: corruptedURL)) { error in
                XCTAssertEqual(error as? VaultError, .corruptedData)
            }
        }

        for iteration in 0..<80 {
            let mutateKBV2 = (iteration & 1) == 0
            var blob = mutateKBV2 ? validKBV2 : validKBV3
            let mode = rng.nextInt(5)
            switch mode {
            case 0:
                let cut = rng.nextInt(max(1, blob.count))
                blob = Data(blob.prefix(cut))
            case 1:
                let bitIndex = rng.nextInt(blob.count)
                blob[bitIndex] ^= UInt8(1 << rng.nextInt(8))
            case 2:
                blob.append(UInt8(rng.nextInt(256)))
            case 3:
                if blob.count >= 24 {
                    let offset = rng.nextInt(24)
                    blob[offset] ^= 0xFF
                }
            default:
                let length = rng.nextInt(96)
                blob = Data((0..<length).map { _ in UInt8(rng.nextInt(256)) })
            }
            let targetDomain: VaultBlobDomain = (iteration % 7 == 0) ? .item(otherItemID) : .item(itemID)
            XCTAssertThrowsError(try EvidenceVaultStore.decrypt(data: blob, using: key, domain: targetDomain)) { error in
                XCTAssertEqual(error as? VaultError, .corruptedData)
            }
            let candidateURL = fuzzDir.appendingPathComponent("fuzz-\(iteration).enc")
            let outURL = fuzzDir.appendingPathComponent("fuzz-\(iteration).out")
            try blob.write(to: candidateURL)
            XCTAssertThrowsError(
                try EvidenceVaultStore.decryptFileToFile(from: candidateURL, to: outURL, using: key, itemID: otherItemID)
            )
            _ = try? EvidenceVaultStore.estimatedPlaintextByteCount(at: candidateURL)
        }

        let clockLock = NSLock()
        nonisolated(unsafe) var fuzzDate = Date(timeIntervalSince1970: 1_700_000_000)
        nonisolated(unsafe) var fuzzUptime: TimeInterval = 5000
        nonisolated(unsafe) var fuzzBoot = "fuzz-boot-0"
        let fuzzStore = EvidenceVaultStore(
            rootURL: fuzzDir.appendingPathComponent("lockout-fuzz", isDirectory: true),
            keychain: InMemoryVaultKeychainBacking(),
            biometricsAvailable: { false },
            nowProvider: { clockLock.withLock { fuzzDate } },
            uptimeProvider: { clockLock.withLock { fuzzUptime } },
            bootSessionUUIDProvider: { clockLock.withLock { fuzzBoot } }
        )
        try fuzzStore.setupPINAndUnlock("2468")
        fuzzStore.lock()

        for _ in 0..<EvidenceVaultStore.maxPINFailuresBeforeLockout {
            _ = fuzzStore.unlockWithPIN("0000")
        }
        var previousRemaining = fuzzStore.pinLockoutRemainingSeconds
        XCTAssertGreaterThan(previousRemaining, 0)
        XCTAssertLessThanOrEqual(previousRemaining, Int(EvidenceVaultStore.maxLockoutDuration))

        for step in 0..<60 {
            let action = rng.nextInt(4)
            switch action {
            case 0:
                let wallJump = TimeInterval(rng.nextInt(100_000) - 50_000)
                clockLock.withLock {
                    fuzzDate = fuzzDate.addingTimeInterval(wallJump)
                }
            case 1:
                let delta = TimeInterval(rng.nextInt(5) + 1)
                clockLock.withLock {
                    fuzzUptime += delta
                    fuzzDate = fuzzDate.addingTimeInterval(delta)
                }
            case 2:
                let postBootUptime = TimeInterval(rng.nextInt(4) + 1)
                clockLock.withLock {
                    fuzzBoot = "fuzz-boot-\(step + 1)"
                    fuzzUptime = postBootUptime
                    fuzzDate = fuzzDate.addingTimeInterval(TimeInterval(rng.nextInt(86_400)))
                }
            default:
                _ = fuzzStore.unlockWithPIN("0000")
            }
            let currentRemaining = fuzzStore.pinLockoutRemainingSeconds
            XCTAssertGreaterThanOrEqual(currentRemaining, 0)
            XCTAssertLessThanOrEqual(currentRemaining, Int(EvidenceVaultStore.maxLockoutDuration))
            if action != 3 {
                XCTAssertLessThanOrEqual(currentRemaining, previousRemaining)
            }
            previousRemaining = currentRemaining
            if currentRemaining == 0 {
                break
            }
        }
    }

    func testAuthenticateBiometricsRefusesUnlockWithoutLocalSharedPasscodeOrTOFU() async throws {
        let evaluatorInvoked = NSLock()
        nonisolated(unsafe) var evaluationCount = 0
        let localKeychain = InMemoryVaultKeychainBacking()
        let bioStore = EvidenceVaultStore(
            rootURL: tempRoot.appendingPathComponent("ios01-no-tofu", isDirectory: true),
            keychain: localKeychain,
            biometricsAvailable: { true },
            biometricEvaluator: { _ in
                evaluatorInvoked.withLock { evaluationCount += 1 }
                return .unlocked
            },
            biometryDomainStateProvider: { Data("bio-tofu-v1".utf8) }
        )

        XCTAssertFalse(bioStore.hasSharedPasscode)
        let firstAttempt = await bioStore.authenticateBiometrics()
        guard case .failed = firstAttempt else {
            return XCTFail("Expected fail-closed rejection without local shared passcode, got \(firstAttempt)")
        }
        XCTAssertEqual(evaluatorInvoked.withLock { evaluationCount }, 0)
        XCTAssertNil(
            try localKeychain.loadItem(
                service: EvidenceVaultStore.keychainService,
                account: "vault.biometry.domain.shared.v1"
            )
        )

        try localKeychain.saveItem(
            data: Data("bio-tofu-v1".utf8),
            service: EvidenceVaultStore.keychainService,
            account: "vault.biometry.domain.shared.v1"
        )
        let strayDomainAttempt = await bioStore.authenticateBiometrics()
        guard case .failed = strayDomainAttempt else {
            return XCTFail("Expected fail-closed rejection even with stray domain state when local passcode is absent")
        }
        XCTAssertEqual(evaluatorInvoked.withLock { evaluationCount }, 0)

        try await bioStore.syncSharedPasscodeAsync("1357")
        XCTAssertTrue(bioStore.hasSharedPasscode)
        let enrolledAttempt = await bioStore.authenticateBiometrics()
        XCTAssertEqual(enrolledAttempt, .unlocked)
        XCTAssertEqual(evaluatorInvoked.withLock { evaluationCount }, 1)
    }

    func testPickedMovieTransferRAIIAndDeferredSetupPINHydration() async throws {
        let unownedURL = FileManager.default.temporaryDirectory
            .appendingPathComponent("keben-picked-raii-drop-\(UUID().uuidString).mp4")
        try Data("video-bytes".utf8).write(to: unownedURL)
        EvidenceVaultStore.registerActiveTemporaryArtifact(unownedURL)
        do {
            let transfer = PickedMovieTransfer(fileURL: unownedURL, sha256Hex: "abc", byteCount: 11)
            XCTAssertEqual(transfer.fileURL, unownedURL)
        }
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertFalse(FileManager.default.fileExists(atPath: unownedURL.path))

        let ownedURL = FileManager.default.temporaryDirectory
            .appendingPathComponent("keben-picked-raii-keep-\(UUID().uuidString).mp4")
        try Data("video-bytes".utf8).write(to: ownedURL)
        EvidenceVaultStore.registerActiveTemporaryArtifact(ownedURL)
        defer {
            EvidenceVaultStore.unregisterActiveTemporaryArtifact(ownedURL)
            try? FileManager.default.removeItem(at: ownedURL)
        }
        let takenURL: URL
        do {
            let transfer = PickedMovieTransfer(fileURL: ownedURL, sha256Hex: "abc", byteCount: 11)
            takenURL = transfer.takeFileOwnership()
        }
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(takenURL, ownedURL)
        XCTAssertTrue(FileManager.default.fileExists(atPath: ownedURL.path))

        let sourceURL = tempRoot.appendingPathComponent("cancel-src.mp4")
        let destURL = tempRoot.appendingPathComponent("cancel-dst.mp4")
        try FileManager.default.createDirectory(at: tempRoot, withIntermediateDirectories: true)
        try Data(repeating: 0x41, count: 64).write(to: sourceURL)
        let cancelledTask = Task { () throws -> Void in
            try Task.checkCancellation()
            try PickedMovieTransfer.copyWithCompleteFileProtection(from: sourceURL, to: destURL)
        }
        cancelledTask.cancel()
        do {
            try await cancelledTask.value
            XCTFail("Expected CancellationError")
        } catch is CancellationError {
            XCTAssertFalse(FileManager.default.fileExists(atPath: destURL.path))
        }

        let sharedKeychain = InMemoryVaultKeychainBacking()
        let deferredRoot = tempRoot.appendingPathComponent("ios10-deferred-pin", isDirectory: true)
        let seedStore = EvidenceVaultStore(
            rootURL: deferredRoot,
            keychain: sharedKeychain,
            biometricsAvailable: { false }
        )
        try seedStore.setupPINAndUnlock("2468")
        seedStore.lock()

        let deferredStore = EvidenceVaultStore(
            rootURL: deferredRoot,
            keychain: sharedKeychain,
            biometricsAvailable: { false },
            deferInitialProbe: true
        )
        XCTAssertFalse(deferredStore.hasPIN)
        do {
            try await deferredStore.setupPINAndUnlockAsync("9999")
            XCTFail("Expected locked error after deferred hydration discovers existing PIN")
        } catch let error as VaultError {
            XCTAssertEqual(error, .locked)
        }
        XCTAssertTrue(deferredStore.hasPIN)
        XCTAssertTrue(deferredStore.unlockWithPIN("2468"))
        XCTAssertFalse(deferredStore.unlockWithPIN("9999"))
    }
}
