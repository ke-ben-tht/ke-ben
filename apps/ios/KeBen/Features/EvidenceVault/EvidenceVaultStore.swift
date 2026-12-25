import AVFoundation
import CommonCrypto
import CoreImage
import CryptoKit
import Darwin
import Foundation
import ImageIO
import LocalAuthentication
import Observation
import os
import Security
import UIKit
import UniformTypeIdentifiers

struct VaultItem: Codable, Identifiable, Equatable, Sendable {
    let id: UUID
    let createdAt: Date
    let sha256Hash: String
    let mimeType: String
    let filename: String
    let encryptedImageRelPath: String
    var who: String
    var platform: String
    var occurredNote: String

    var isVideo: Bool {
        mimeType.lowercased().hasPrefix("video/")
    }

    var combinedMetadataNote: String {
        var parts: [String] = []
        if !who.isEmpty { parts.append("Liên quan: \(who)") }
        if !platform.isEmpty { parts.append("Nền tảng: \(platform)") }
        if !occurredNote.isEmpty { parts.append("Ghi chú: \(occurredNote)") }
        return EvidenceVaultStore.cappedUnicodeScalars(
            parts.joined(separator: " | "),
            maxCount: EvidenceVaultStore.maxMetadataNoteScalars
        )
    }
}

enum AddEvidenceResult: Equatable, Sendable {
    case saved(VaultItem)
    case blockedSensitiveUnder18(sha256Hash: String, metadataNote: String)
}

enum BiometricUnlockResult: Equatable, Sendable {
    case unlocked
    case cancelled
    case unavailable(String)
    case failed(String)
}

struct BiometricEvaluationOutcome: Equatable, Sendable {
    let result: BiometricUnlockResult
    let domainState: Data?

    init(result: BiometricUnlockResult, domainState: Data? = nil) {
        self.result = result
        self.domainState = domainState
    }
}

enum PINUnlockResult: Equatable, Sendable {
    case unlocked
    case invalidPIN
    case lockedOut(retryAfterSeconds: Int)
    case cancelled
    case failed(String)
}

enum VaultError: LocalizedError, Equatable, Sendable {
    case locked
    case biometricAuthenticationRequired
    case invalidCurrentPIN
    case pinLockedOut(retryAfterSeconds: Int)
    case emptyMedia
    case invalidPINFormat
    case keychainFailure(OSStatus)
    case corruptedData
    case masterKeyMissing
    case invalidPath
    case nothingToExport
    case fileMissing

    var errorDescription: String? {
        switch self {
        case .locked:
            return "Két bằng chứng đang khóa. Vui lòng mở khóa trước."
        case .biometricAuthenticationRequired:
            return "Vui lòng xác thực sinh trắc học hoặc mở khóa Két trước khi đặt mã PIN."
        case .invalidCurrentPIN:
            return "Mã PIN hiện tại chưa đúng."
        case .pinLockedOut(let seconds):
            return "Nhập sai mã PIN quá nhiều lần. Vui lòng thử lại sau \(seconds) giây."
        case .emptyMedia:
            return "Chưa có dữ liệu ảnh hoặc video hợp lệ để lưu."
        case .invalidPINFormat:
            return "Mã PIN cần từ 4 đến 12 chữ số."
        case .keychainFailure(let status):
            return "Không thể truy cập vùng bảo mật thiết bị (mã \(status))."
        case .corruptedData:
            return "Không thể giải mã dữ liệu trong Két."
        case .masterKeyMissing:
            return "Không tìm thấy khóa giải mã của Két bằng chứng trên thiết bị này."
        case .invalidPath:
            return "Đường dẫn tệp không hợp lệ."
        case .nothingToExport:
            return "Chưa có bằng chứng nào để xuất PDF."
        case .fileMissing:
            return "Không tìm thấy tệp bằng chứng trên thiết bị."
        }
    }
}

struct StoredPINThrottleRecord: Codable, Equatable, Sendable {
    let failedAttempts: Int
    let lockedUntil: Date?
    let recordedUptime: TimeInterval?
    let lockedUntilUptime: TimeInterval?
    let bootDate: Date?
    let bootSessionUUID: String?
    let accumulatedElapsedSeconds: TimeInterval?
    let trustedLockedUntil: Date?

    init(
        failedAttempts: Int,
        lockedUntil: Date?,
        recordedUptime: TimeInterval? = nil,
        lockedUntilUptime: TimeInterval? = nil,
        bootDate: Date? = nil,
        bootSessionUUID: String? = nil,
        accumulatedElapsedSeconds: TimeInterval? = nil,
        trustedLockedUntil: Date? = nil
    ) {
        self.failedAttempts = failedAttempts
        self.lockedUntil = lockedUntil
        self.recordedUptime = recordedUptime
        self.lockedUntilUptime = lockedUntilUptime
        self.bootDate = bootDate
        self.bootSessionUUID = bootSessionUUID
        self.accumulatedElapsedSeconds = accumulatedElapsedSeconds
        self.trustedLockedUntil = trustedLockedUntil
    }
}

enum PINHashAlgorithm: String, Codable, Equatable, Sendable {
    case pbkdf2SHA256 = "pbkdf2_hmac_sha256"
    case legacySHA256Loop = "legacy_sha256_loop"
}

struct StoredPINRecord: Codable, Equatable, Sendable {
    let algorithm: PINHashAlgorithm?
    let salt: Data
    let iterations: Int
    let digest: Data

    init(algorithm: PINHashAlgorithm? = .pbkdf2SHA256, salt: Data, iterations: Int, digest: Data) {
        self.algorithm = algorithm
        self.salt = salt
        self.iterations = iterations
        self.digest = digest
    }
}

enum VaultBlobDomain: Sendable, Equatable {
    case manifest
    case item(UUID)
    case thumbnail(UUID)
    case blurredThumbnail(UUID)

    var associatedData: Data {
        var aad = Data("KBV3:".utf8)
        switch self {
        case .manifest:
            aad.append(contentsOf: "manifest".utf8)
        case .item(let itemID):
            aad.append(contentsOf: "item:".utf8)
            withUnsafeBytes(of: itemID.uuid) { aad.append(contentsOf: $0) }
        case .thumbnail(let itemID):
            aad.append(contentsOf: "thumb:".utf8)
            withUnsafeBytes(of: itemID.uuid) { aad.append(contentsOf: $0) }
        case .blurredThumbnail(let itemID):
            aad.append(contentsOf: "blur:".utf8)
            withUnsafeBytes(of: itemID.uuid) { aad.append(contentsOf: $0) }
        }
        return aad
    }
}

struct ExportedPDFUploadPackage: Sendable {
    let fileURL: URL
    let byteCount: Int
    let sha256: String
    let filename: String
}

protocol VaultKeychainBacking: Sendable {
    func loadItem(service: String, account: String) throws -> Data?
    func saveItem(data: Data, service: String, account: String) throws
    func addItemIfAbsent(data: Data, service: String, account: String) throws -> Bool
    func deleteItem(service: String, account: String) throws
}

extension VaultKeychainBacking {
    func addItemIfAbsent(data: Data, service: String, account: String) throws -> Bool {
        if try loadItem(service: service, account: account) != nil {
            return false
        }
        try saveItem(data: data, service: service, account: account)
        return true
    }
}

struct SystemVaultKeychainBacking: VaultKeychainBacking {
    func loadItem(service: String, account: String) throws -> Data? {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecAttrSynchronizable as String: kCFBooleanFalse as Any,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne
        ]
        var item: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &item)
        if status == errSecItemNotFound {
            return nil
        }
        guard status == errSecSuccess, let data = item as? Data else {
            throw VaultError.keychainFailure(status)
        }
        return data
    }

    func saveItem(data: Data, service: String, account: String) throws {
        let baseQuery: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecAttrSynchronizable as String: kCFBooleanFalse as Any
        ]
        let attributes: [String: Any] = [
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        ]

        let addQuery = baseQuery.merging(attributes) { _, new in new }
        let status = SecItemAdd(addQuery as CFDictionary, nil)
        if status == errSecDuplicateItem {
            let updateStatus = SecItemUpdate(baseQuery as CFDictionary, attributes as CFDictionary)
            guard updateStatus == errSecSuccess else {
                throw VaultError.keychainFailure(updateStatus)
            }
            return
        }
        guard status == errSecSuccess else {
            throw VaultError.keychainFailure(status)
        }
    }

    func addItemIfAbsent(data: Data, service: String, account: String) throws -> Bool {
        let addQuery: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecAttrSynchronizable as String: kCFBooleanFalse as Any,
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        ]
        let status = SecItemAdd(addQuery as CFDictionary, nil)
        if status == errSecSuccess {
            return true
        }
        if status == errSecDuplicateItem {
            return false
        }
        throw VaultError.keychainFailure(status)
    }

    func deleteItem(service: String, account: String) throws {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecAttrSynchronizable as String: kCFBooleanFalse as Any
        ]
        let status = SecItemDelete(query as CFDictionary)
        guard status == errSecSuccess || status == errSecItemNotFound else {
            throw VaultError.keychainFailure(status)
        }
    }
}

private actor VaultDecodeLimiter {
    private let maxConcurrent: Int
    private var activeCount = 0
    private var waiters: [(id: UUID, continuation: CheckedContinuation<Void, Error>)] = []

    init(maxConcurrent: Int = 3) {
        self.maxConcurrent = max(1, maxConcurrent)
    }

    func withPermit<Value: Sendable>(_ operation: @Sendable () async throws -> Value) async throws -> Value {
        try await acquire()
        defer { release() }
        try Task.checkCancellation()
        return try await operation()
    }

    private func acquire() async throws {
        try Task.checkCancellation()
        if activeCount < maxConcurrent {
            activeCount += 1
            return
        }
        let waiterID = UUID()
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                waiters.append((waiterID, continuation))
            }
        } onCancel: {
            Task { await self.cancelWaiter(id: waiterID) }
        }
    }

    private func cancelWaiter(id: UUID) {
        if let index = waiters.firstIndex(where: { $0.id == id }) {
            let waiter = waiters.remove(at: index)
            waiter.continuation.resume(throwing: CancellationError())
        }
    }

    private func release() {
        if !waiters.isEmpty {
            let next = waiters.removeFirst()
            next.continuation.resume()
        } else {
            activeCount = max(0, activeCount - 1)
        }
    }
}

struct VerifiedPINRemovalToken: Sendable {
    fileprivate let id: UUID
}

private final class VaultFormattingAndCodec: @unchecked Sendable {
    static let shared = VaultFormattingAndCodec()

    private let dateLock = NSLock()

    private let slugFormatter: DateFormatter = {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "yyyyMMdd-HHmmss"
        return formatter
    }()

    private let pdfDateFormatter: DateFormatter = {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "vi_VN")
        formatter.timeZone = TimeZone(identifier: "Asia/Ho_Chi_Minh") ?? .current
        formatter.dateFormat = "dd/MM/yyyy HH:mm:ss"
        return formatter
    }()

    private let isoDateFormatter = ISO8601DateFormatter()
    private let isoCodec = SharedJSONCodec(
        configureEncoder: { $0.dateEncodingStrategy = .iso8601 },
        configureDecoder: { $0.dateDecodingStrategy = .iso8601 }
    )

    func encodeISO<Value: Encodable & Sendable>(_ value: Value) throws -> Data {
        try isoCodec.encode(value)
    }

    func decodeISO<Value: Decodable & Sendable>(_ type: Value.Type, from data: Data) throws -> Value {
        try isoCodec.decode(type, from: data)
    }

    func formatSlug(_ date: Date) -> String {
        dateLock.lock()
        defer { dateLock.unlock() }
        return slugFormatter.string(from: date)
    }

    func formatPDFDate(_ date: Date) -> String {
        dateLock.lock()
        defer { dateLock.unlock() }
        return pdfDateFormatter.string(from: date)
    }

    func formatISODate(_ date: Date) -> String {
        dateLock.lock()
        defer { dateLock.unlock() }
        return isoDateFormatter.string(from: date)
    }
}

private final class CachedThumbnailBox: NSObject {
    let image: UIImage
    let keyString: String
    let itemID: UUID

    init(image: UIImage, keyString: String, itemID: UUID) {
        self.image = image
        self.keyString = keyString
        self.itemID = itemID
    }
}

private final class ThumbnailCacheEvictionDelegate: NSObject, NSCacheDelegate {
    var onEvict: (@Sendable (UUID, String) -> Void)?

    func cache(_ cache: NSCache<AnyObject, AnyObject>, willEvictObject object: Any) {
        guard let box = object as? CachedThumbnailBox else { return }
        onEvict?(box.itemID, box.keyString)
    }
}

@MainActor
private final class SharedImageLoad {
    let task: Task<UIImage?, Error>
    var waiters: Int
    var shouldCacheClear: Bool

    init(task: Task<UIImage?, Error>, waiters: Int = 1, shouldCacheClear: Bool = true) {
        self.task = task
        self.waiters = waiters
        self.shouldCacheClear = shouldCacheClear
    }
}

@MainActor
private final class SharedMasterKeyLoad {
    let task: Task<SymmetricKey, Error>
    var waiters: Int

    init(task: Task<SymmetricKey, Error>, waiters: Int = 1) {
        self.task = task
        self.waiters = waiters
    }
}

private final class ActiveTemporaryArtifactRegistry: @unchecked Sendable {
    static let shared = ActiveTemporaryArtifactRegistry()

    private let lock = OSAllocatedUnfairLock<Set<String>>(initialState: [])

    func register(_ url: URL) {
        let path = url.standardizedFileURL.path
        lock.withLock { _ = $0.insert(path) }
    }

    func unregister(_ url: URL) {
        let path = url.standardizedFileURL.path
        lock.withLock { _ = $0.remove(path) }
    }

    func contains(_ url: URL) -> Bool {
        let path = url.standardizedFileURL.path
        return lock.withLock { $0.contains(path) }
    }
}

@MainActor
private final class WaiterReleaseFlag {
    private var released = false

    func markReleased() -> Bool {
        guard !released else { return false }
        released = true
        return true
    }
}

@MainActor
@Observable
final class EvidenceVaultStore {
    nonisolated static let maxWhoScalars = 120
    nonisolated static let maxPlatformScalars = 120
    nonisolated static let maxOccurredNoteScalars = 650
    nonisolated static let maxMetadataNoteScalars = 950
    nonisolated static let pinHashIterations = 210_000
    nonisolated static let legacyPINHashIterations = 10_000
    nonisolated static let maxPINFailuresBeforeLockout = 5
    nonisolated static let maxLockoutDuration: TimeInterval = 900
    nonisolated static let persistedThumbnailDimension = 420
    nonisolated static let persistedVideoPosterDimension = 960
    nonisolated private static let blurredThumbnailDimension = 64
    nonisolated private static let blurredThumbnailRadius: CGFloat = 6
    nonisolated static let sharedCIContext = CIContext(
        options: [.useSoftwareRenderer: false, .cacheIntermediates: false]
    )
    nonisolated static let minPBKDF2SaltLength = 16
    nonisolated static let minPBKDF2Iterations = 10_000
    nonisolated static let maxPBKDF2Iterations = 2_000_000
    nonisolated private static let maxTrustedRebootDowntime: TimeInterval = 60
    nonisolated private static let pbkdf2DigestLength = 32
    nonisolated private static let allowedVideoExtensions: Set<String> = [
        "mp4", "mov", "m4v", "webm", "3gp", "mkv"
    ]

    nonisolated static let keychainService = "com.keben.vault"
    private static let masterKeyAccountPrefix = "vault.masterkey.v1"
    private static let pinAccountPrefix = "vault.pin.v1"
    private static let pinThrottleAccountPrefix = "vault.pin.throttle.v1"
    private static let sharedPasscodeAccountPrefix = "vault.sharedpasscode.v1"
    private static let sharedPasscodeThrottleAccountPrefix = "vault.sharedpasscode.throttle.v1"
    private static let pinBiometryDomainAccountPrefix = "vault.biometry.domain.pin.v1"
    private static let sharedPasscodeBiometryDomainAccountPrefix = "vault.biometry.domain.shared.v1"
    nonisolated private static let fallbackMockBiometryDomainState = Data("keben.mock.biometry.domain.v1".utf8)
    nonisolated private static let manifestFilename = "manifest.enc"
    nonisolated private static let itemsSubdir = "items"
    @MainActor private static var hasCompletedLaunchTemporarySweep = false

    private(set) var isUnlocked = false
    private(set) var items: [VaultItem] = []
    private(set) var hasPIN = false
    private(set) var hasSharedPasscode = false
    private(set) var hasExistingVaultData = false
    private(set) var isMasterKeyMissingRecoveryAvailable = false

    @ObservationIgnored private let fileManager: FileManager
    @ObservationIgnored private let userScopeIdentifier: String?
    @ObservationIgnored private let rootURL: URL
    @ObservationIgnored private let keychain: any VaultKeychainBacking
    @ObservationIgnored private let masterKeyAccount: String
    @ObservationIgnored private let pinAccount: String
    @ObservationIgnored private let pinThrottleAccount: String
    @ObservationIgnored private let sharedPasscodeAccount: String
    @ObservationIgnored private let sharedPasscodeThrottleAccount: String
    @ObservationIgnored private let pinBiometryDomainAccount: String
    @ObservationIgnored private let sharedPasscodeBiometryDomainAccount: String
    @ObservationIgnored private let biometricsAvailableProvider: @Sendable () -> Bool
    @ObservationIgnored private let biometricEvaluationHandler: @Sendable (String) async -> BiometricEvaluationOutcome
    @ObservationIgnored private let biometryDomainStateProvider: @Sendable () -> Data?
    @ObservationIgnored private let nowProvider: @Sendable () -> Date
    @ObservationIgnored private let uptimeProvider: @Sendable () -> TimeInterval
    @ObservationIgnored private let bootSessionUUIDProvider: @Sendable () -> String?
    @ObservationIgnored private var trustedServerClockAnchor: (serverDate: Date, uptime: TimeInterval, bootSessionUUID: String?)?
    @ObservationIgnored private var cachedMasterKey: SymmetricKey?
    @ObservationIgnored private var inFlightMasterKeyLoad: SharedMasterKeyLoad?
    @ObservationIgnored private let thumbnailCache: NSCache<NSString, CachedThumbnailBox> = {
        let cache = NSCache<NSString, CachedThumbnailBox>()
        cache.countLimit = 160
        cache.totalCostLimit = 32 * 1024 * 1024
        return cache
    }()
    @ObservationIgnored private let thumbnailCacheDelegate = ThumbnailCacheEvictionDelegate()
    @ObservationIgnored nonisolated(unsafe) private var memoryWarningObserver: NSObjectProtocol?
    @ObservationIgnored private let decodeLimiter = VaultDecodeLimiter(maxConcurrent: 3)
    @ObservationIgnored private var isMutatingManifest = false
    @ObservationIgnored private var manifestMutationWaiters: [CheckedContinuation<Void, Never>] = []
    @ObservationIgnored private var unlockEpoch = 0
    @ObservationIgnored private var verifiedMissingMasterKeyRecoveryEpoch: Int?
    @ObservationIgnored private var inFlightThumbnailTasks: [NSString: SharedImageLoad] = [:]
    @ObservationIgnored private var inFlightBlurredTasks: [NSString: SharedImageLoad] = [:]
    @ObservationIgnored private var cachedKeysByItemID: [UUID: Set<NSString>] = [:]
    @ObservationIgnored private var itemIndexByID: [UUID: Int] = [:]
    @ObservationIgnored private var cleanupTask: Task<Void, Never>?
    @ObservationIgnored private var pendingPINRemovalTokenID: UUID?
    @ObservationIgnored private var isVerifyingPIN = false
    @ObservationIgnored private var pinVerificationWaiters: [CheckedContinuation<Void, Never>] = []
    @ObservationIgnored private var isVerifyingSharedPasscode = false
    @ObservationIgnored private var sharedPasscodeVerificationWaiters: [CheckedContinuation<Void, Never>] = []
    @ObservationIgnored private let sessionPasscodeHMACKey = SymmetricKey(size: .bits256)
    @ObservationIgnored private var syncedSharedPasscodeSessionMAC: Data?
    private var cachedBiometryType: LABiometryType = .none
    private var cachedSystemCanUseBiometrics = false
    @ObservationIgnored private let usesCustomBiometricsProvider: Bool
    @ObservationIgnored private let usesSystemKeychain: Bool
    @ObservationIgnored private let throttleWriteQueue = DispatchQueue(label: "keben.vault.throttle.keychain", qos: .userInitiated)
    @ObservationIgnored private var cachedThrottleRecords: [String: StoredPINThrottleRecord?] = [:]
    @ObservationIgnored private var mutatedThrottleAccounts: Set<String> = []
    @ObservationIgnored private var hasHydratedThrottleRecords = false
    @ObservationIgnored private var hasCompletedInitialProbe = false
    @ObservationIgnored private var pinEpoch = 0
    @ObservationIgnored private var sharedPasscodeEpoch = 0
    @ObservationIgnored private var initialHydrationTask: Task<Void, Never>?

    init(
        userScope: String? = nil,
        fileManager: FileManager = .default,
        rootURL: URL? = nil,
        keychain: any VaultKeychainBacking = SystemVaultKeychainBacking(),
        biometricsAvailable: (@Sendable () -> Bool)? = nil,
        biometricEvaluator: (@Sendable (String) async -> BiometricUnlockResult)? = nil,
        biometricOutcomeEvaluator: (@Sendable (String) async -> BiometricEvaluationOutcome)? = nil,
        nowProvider: @escaping @Sendable () -> Date = { Date() },
        uptimeProvider: @escaping @Sendable () -> TimeInterval = EvidenceVaultStore.defaultMonotonicUptime,
        bootSessionUUIDProvider: @escaping @Sendable () -> String? = EvidenceVaultStore.defaultBootSessionUUID,
        deferInitialProbe: Bool = false,
        biometryDomainStateProvider: (@Sendable () -> Data?)? = nil
    ) {
        self.fileManager = fileManager
        self.keychain = keychain
        self.usesSystemKeychain = keychain is SystemVaultKeychainBacking
        self.usesCustomBiometricsProvider = biometricsAvailable != nil
        let resolvedBiometricsAvailable = biometricsAvailable ?? EvidenceVaultStore.defaultCanUseBiometrics
        self.biometricsAvailableProvider = resolvedBiometricsAvailable
        let resolvedDomainProvider: @Sendable () -> Data?
        if let biometryDomainStateProvider {
            resolvedDomainProvider = biometryDomainStateProvider
        } else if biometricsAvailable == nil {
            resolvedDomainProvider = EvidenceVaultStore.currentBiometryDomainState
        } else {
            resolvedDomainProvider = {
                resolvedBiometricsAvailable() ? EvidenceVaultStore.fallbackMockBiometryDomainState : nil
            }
        }
        self.biometryDomainStateProvider = resolvedDomainProvider
        if let biometricOutcomeEvaluator {
            self.biometricEvaluationHandler = biometricOutcomeEvaluator
        } else if let biometricEvaluator {
            self.biometricEvaluationHandler = { reason in
                let result = await biometricEvaluator(reason)
                let state = result == .unlocked ? resolvedDomainProvider() : nil
                return BiometricEvaluationOutcome(result: result, domainState: state)
            }
        } else if biometryDomainStateProvider != nil || biometricsAvailable != nil {
            self.biometricEvaluationHandler = { reason in
                let outcome = await EvidenceVaultStore.evaluateBiometricPolicyWithDomainState(reason: reason)
                let state = outcome.result == .unlocked ? resolvedDomainProvider() : nil
                return BiometricEvaluationOutcome(result: outcome.result, domainState: state)
            }
        } else {
            self.biometricEvaluationHandler = EvidenceVaultStore.evaluateBiometricPolicyWithDomainState
        }
        self.nowProvider = nowProvider
        self.uptimeProvider = uptimeProvider
        self.bootSessionUUIDProvider = bootSessionUUIDProvider

        let cleanScope = Self.sanitizedScope(userScope)
        self.userScopeIdentifier = cleanScope
        if let cleanScope {
            self.masterKeyAccount = "\(Self.masterKeyAccountPrefix).\(cleanScope)"
            self.pinAccount = "\(Self.pinAccountPrefix).\(cleanScope)"
            self.pinThrottleAccount = "\(Self.pinThrottleAccountPrefix).\(cleanScope)"
            self.sharedPasscodeAccount = "\(Self.sharedPasscodeAccountPrefix).\(cleanScope)"
            self.sharedPasscodeThrottleAccount = "\(Self.sharedPasscodeThrottleAccountPrefix).\(cleanScope)"
            self.pinBiometryDomainAccount = "\(Self.pinBiometryDomainAccountPrefix).\(cleanScope)"
            self.sharedPasscodeBiometryDomainAccount = "\(Self.sharedPasscodeBiometryDomainAccountPrefix).\(cleanScope)"
        } else {
            self.masterKeyAccount = Self.masterKeyAccountPrefix
            self.pinAccount = Self.pinAccountPrefix
            self.pinThrottleAccount = Self.pinThrottleAccountPrefix
            self.sharedPasscodeAccount = Self.sharedPasscodeAccountPrefix
            self.sharedPasscodeThrottleAccount = Self.sharedPasscodeThrottleAccountPrefix
            self.pinBiometryDomainAccount = Self.pinBiometryDomainAccountPrefix
            self.sharedPasscodeBiometryDomainAccount = Self.sharedPasscodeBiometryDomainAccountPrefix
        }

        if let rootURL {
            self.rootURL = rootURL
        } else {
            let appSupport = fileManager.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
                ?? fileManager.temporaryDirectory
            let baseDir = appSupport.appendingPathComponent("KeBenVault", isDirectory: true)
            if let cleanScope {
                self.rootURL = baseDir.appendingPathComponent(cleanScope, isDirectory: true)
            } else {
                self.rootURL = baseDir
            }
        }
        var initialProbeHitInteractionNotAllowed = false
        if !deferInitialProbe {
            do {
                self.hasPIN = try loadPINRecord(account: self.pinAccount) != nil
            } catch VaultError.keychainFailure(let status) where status == errSecInteractionNotAllowed {
                initialProbeHitInteractionNotAllowed = true
            } catch {
                self.hasPIN = false
            }
            do {
                self.hasSharedPasscode = try loadPINRecord(account: self.sharedPasscodeAccount) != nil
            } catch VaultError.keychainFailure(let status) where status == errSecInteractionNotAllowed {
                initialProbeHitInteractionNotAllowed = true
            } catch {
                self.hasSharedPasscode = false
            }
            self.hasExistingVaultData = Self.hasExistingProtectedVaultData(at: self.rootURL, using: fileManager)
        }
        self.thumbnailCacheDelegate.onEvict = { [weak self] itemID, keyString in
            Task { @MainActor [weak self] in
                self?.handleThumbnailEvicted(itemID: itemID, key: keyString as NSString)
            }
        }
        self.thumbnailCache.delegate = self.thumbnailCacheDelegate
        self.memoryWarningObserver = NotificationCenter.default.addObserver(
            forName: UIApplication.didReceiveMemoryWarningNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.handleMemoryWarning()
            }
        }
        if !deferInitialProbe {
            self.hasCompletedInitialProbe = !initialProbeHitInteractionNotAllowed
            refreshBiometryState()
        }
    }

    deinit {
        if let memoryWarningObserver {
            NotificationCenter.default.removeObserver(memoryWarningObserver)
        }
    }

    nonisolated static func runDetachedCancellable<T: Sendable>(
        priority: TaskPriority = .userInitiated,
        operation: @escaping @Sendable () async throws -> T
    ) async throws -> T {
        try Task.checkCancellation()
        let task = Task.detached(priority: priority) {
            try await operation()
        }
        return try await withTaskCancellationHandler {
            try await task.value
        } onCancel: {
            task.cancel()
        }
    }

    nonisolated static func runDetachedCancellable<T: Sendable>(
        priority: TaskPriority = .userInitiated,
        operation: @escaping @Sendable () async -> T
    ) async -> T {
        let task = Task.detached(priority: priority) {
            await operation()
        }
        return await withTaskCancellationHandler {
            await task.value
        } onCancel: {
            task.cancel()
        }
    }

    private func replaceItems(_ updatedItems: [VaultItem]) {
        items = updatedItems
        var indexByID: [UUID: Int] = [:]
        indexByID.reserveCapacity(updatedItems.count)
        for (index, item) in updatedItems.enumerated() {
            indexByID[item.id] = index
        }
        itemIndexByID = indexByID
    }

    func item(withID id: UUID) -> VaultItem? {
        let currentItems = items
        guard let index = itemIndexByID[id], currentItems.indices.contains(index) else {
            return nil
        }
        return currentItems[index]
    }

    private func containsItem(id: UUID) -> Bool {
        itemIndexByID[id] != nil
    }

    var inFlightThumbnailTaskCount: Int {
        inFlightThumbnailTasks.count
    }

    var inFlightBlurredTaskCount: Int {
        inFlightBlurredTasks.count
    }

    func invalidateCachedMasterKey() {
        cachedMasterKey = nil
    }

    private func clearThumbnailCache() {
        thumbnailCache.delegate = nil
        thumbnailCache.removeAllObjects()
        thumbnailCache.delegate = thumbnailCacheDelegate
        cachedKeysByItemID.removeAll()
    }

    private func handleThumbnailEvicted(itemID: UUID, key: NSString) {
        guard thumbnailCache.object(forKey: key) == nil else { return }
        guard var keys = cachedKeysByItemID[itemID] else { return }
        keys.remove(key)
        if keys.isEmpty {
            cachedKeysByItemID.removeValue(forKey: itemID)
        } else {
            cachedKeysByItemID[itemID] = keys
        }
    }

    private func handleMemoryWarning() {
        clearThumbnailCache()
        Task.detached(priority: .utility) {
            Self.sharedCIContext.clearCaches()
        }
    }

    nonisolated private static func sanitizedScope(_ raw: String?) -> String? {
        guard let raw else { return nil }
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        let safe = String(trimmed.unicodeScalars.map { scalar in
            if CharacterSet.alphanumerics.contains(scalar) || scalar == "_" || scalar == "-" {
                return Character(scalar)
            }
            return "_"
        })
        return safe.isEmpty ? nil : safe
    }

    nonisolated private static func canEvaluateBiometrics(in context: LAContext = LAContext()) -> Bool {
        var error: NSError?
        if context.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: &error) {
            return true
        }
        if let laError = error as? LAError, laError.code == .biometryLockout {
            return true
        }
        return false
    }

    nonisolated static func defaultCanUseBiometrics() -> Bool {
        canEvaluateBiometrics()
    }

    nonisolated static func defaultMonotonicUptime() -> TimeInterval {
        let nanos = clock_gettime_nsec_np(CLOCK_MONOTONIC_RAW)
        if nanos > 0 {
            return TimeInterval(nanos) / 1_000_000_000.0
        }
        return ProcessInfo.processInfo.systemUptime
    }

    func matchesUserScope(_ userID: String?) -> Bool {
        userScopeIdentifier == Self.sanitizedScope(userID)
    }

    func hydrateInitialStateIfNeeded() async {
        if hasCompletedInitialProbe {
            return
        }
        if let existingTask = initialHydrationTask {
            await existingTask.value
            return
        }
        let targetKeychain = keychain
        let targetPinAccount = pinAccount
        let targetSharedAccount = sharedPasscodeAccount
        let targetPinThrottleAccount = pinThrottleAccount
        let targetSharedThrottleAccount = sharedPasscodeThrottleAccount
        let targetRootURL = rootURL
        let customBio = usesCustomBiometricsProvider
        let bioProvider = biometricsAvailableProvider
        let shouldHydrateThrottle = usesSystemKeychain
        let pinEpochAtStart = pinEpoch
        let sharedEpochAtStart = sharedPasscodeEpoch

        let task = Task<Void, Never> { [weak self] in
            let probed = await Task.detached(priority: .userInitiated) {
                var interactionNotAllowed = false
                var pinPresent = false
                do {
                    if let rawPIN = try targetKeychain.loadItem(service: Self.keychainService, account: targetPinAccount),
                       (try? SharedJSONCodec.persistence.decode(StoredPINRecord.self, from: rawPIN)) != nil {
                        pinPresent = true
                    }
                } catch VaultError.keychainFailure(let status) where status == errSecInteractionNotAllowed {
                    interactionNotAllowed = true
                } catch {
                }

                var sharedPresent = false
                do {
                    if let rawShared = try targetKeychain.loadItem(service: Self.keychainService, account: targetSharedAccount),
                       (try? SharedJSONCodec.persistence.decode(StoredPINRecord.self, from: rawShared)) != nil {
                        sharedPresent = true
                    }
                } catch VaultError.keychainFailure(let status) where status == errSecInteractionNotAllowed {
                    interactionNotAllowed = true
                } catch {
                }

                var hydratedPinThrottle: StoredPINThrottleRecord?
                var hydratedSharedThrottle: StoredPINThrottleRecord?
                if shouldHydrateThrottle {
                    do {
                        if let rawPinThrottle = try targetKeychain.loadItem(
                            service: Self.keychainService,
                            account: targetPinThrottleAccount
                        ) {
                            hydratedPinThrottle = try? VaultFormattingAndCodec.shared.decodeISO(
                                StoredPINThrottleRecord.self,
                                from: rawPinThrottle
                            )
                        }
                    } catch VaultError.keychainFailure(let status) where status == errSecInteractionNotAllowed {
                        interactionNotAllowed = true
                    } catch {
                    }
                    do {
                        if let rawSharedThrottle = try targetKeychain.loadItem(
                            service: Self.keychainService,
                            account: targetSharedThrottleAccount
                        ) {
                            hydratedSharedThrottle = try? VaultFormattingAndCodec.shared.decodeISO(
                                StoredPINThrottleRecord.self,
                                from: rawSharedThrottle
                            )
                        }
                    } catch VaultError.keychainFailure(let status) where status == errSecInteractionNotAllowed {
                        interactionNotAllowed = true
                    } catch {
                    }
                }

                let vaultDataPresent = Self.hasExistingProtectedVaultData(at: targetRootURL)
                let canUseBio: Bool
                let bioType: LABiometryType
                if customBio {
                    canUseBio = bioProvider()
                    bioType = .none
                } else {
                    let context = LAContext()
                    canUseBio = Self.canEvaluateBiometrics(in: context)
                    bioType = context.biometryType
                }
                return (
                    pinPresent,
                    sharedPresent,
                    interactionNotAllowed,
                    vaultDataPresent,
                    canUseBio,
                    bioType,
                    hydratedPinThrottle,
                    hydratedSharedThrottle
                )
            }.value

            guard let self else { return }
            if !self.hasCompletedInitialProbe {
                if self.pinEpoch == pinEpochAtStart {
                    self.hasPIN = self.hasPIN || probed.0
                }
                if self.sharedPasscodeEpoch == sharedEpochAtStart {
                    self.hasSharedPasscode = self.hasSharedPasscode || probed.1
                }
                if shouldHydrateThrottle && !probed.2 {
                    if !self.mutatedThrottleAccounts.contains(targetPinThrottleAccount) {
                        self.cachedThrottleRecords[targetPinThrottleAccount] = probed.6
                    }
                    if !self.mutatedThrottleAccounts.contains(targetSharedThrottleAccount) {
                        self.cachedThrottleRecords[targetSharedThrottleAccount] = probed.7
                    }
                    self.hasHydratedThrottleRecords = true
                }
                self.hasExistingVaultData = self.hasExistingVaultData || probed.3
                self.cachedSystemCanUseBiometrics = probed.4
                self.cachedBiometryType = probed.5
                if !probed.2 {
                    self.hasCompletedInitialProbe = true
                }
            }
            self.initialHydrationTask = nil
        }
        initialHydrationTask = task
        await task.value
    }

    func refreshBiometryStateAsync() async {
        let customBio = usesCustomBiometricsProvider
        let bioProvider = biometricsAvailableProvider
        let targetRootURL = rootURL
        let probed = await Task.detached(priority: .userInitiated) {
            let canUseBio: Bool
            let bioType: LABiometryType
            if customBio {
                canUseBio = bioProvider()
                bioType = .none
            } else {
                let context = LAContext()
                canUseBio = Self.canEvaluateBiometrics(in: context)
                bioType = context.biometryType
            }
            let existingData = Self.hasExistingProtectedVaultData(at: targetRootURL)
            return (canUseBio, bioType, existingData)
        }.value

        if cachedSystemCanUseBiometrics != probed.0 {
            cachedSystemCanUseBiometrics = probed.0
        }
        if cachedBiometryType != probed.1 {
            cachedBiometryType = probed.1
        }
        if hasExistingVaultData != probed.2 {
            hasExistingVaultData = probed.2
        }
    }

    func refreshBiometryState() {
        let nextCanUse: Bool
        let nextBiometryType: LABiometryType
        if usesCustomBiometricsProvider {
            nextCanUse = biometricsAvailableProvider()
            nextBiometryType = .none
        } else {
            let context = LAContext()
            nextCanUse = Self.canEvaluateBiometrics(in: context)
            nextBiometryType = context.biometryType
        }
        if cachedSystemCanUseBiometrics != nextCanUse {
            cachedSystemCanUseBiometrics = nextCanUse
        }
        if cachedBiometryType != nextBiometryType {
            cachedBiometryType = nextBiometryType
        }
        let existingData = hasExistingProtectedVaultData()
        if hasExistingVaultData != existingData {
            hasExistingVaultData = existingData
        }
    }

    nonisolated private static func hasExistingProtectedVaultData(
        at rootURL: URL,
        using fileManager: FileManager = .default
    ) -> Bool {
        let manifestURL = rootURL.appendingPathComponent(manifestFilename)
        if fileManager.fileExists(atPath: manifestURL.path) {
            return true
        }
        let itemsDir = rootURL.appendingPathComponent(itemsSubdir, isDirectory: true)
        guard fileManager.fileExists(atPath: itemsDir.path) else {
            return false
        }
        do {
            let entries = try fileManager.contentsOfDirectory(atPath: itemsDir.path)
            return entries.contains { filename in
                !filename.hasPrefix(".") && filename.lowercased().hasSuffix(".enc")
            }
        } catch {
            return true
        }
    }

    private func hasExistingProtectedVaultData() -> Bool {
        Self.hasExistingProtectedVaultData(at: rootURL, using: fileManager)
    }

    var canUseBiometrics: Bool {
        usesCustomBiometricsProvider ? biometricsAvailableProvider() : cachedSystemCanUseBiometrics
    }

    var biometryLabel: String {
        switch cachedBiometryType {
        case .faceID:
            return "Face ID"
        case .touchID:
            return "Touch ID"
        case .opticID:
            return "Optic ID"
        case .none:
            return "Sinh trắc học"
        @unknown default:
            return "Sinh trắc học"
        }
    }

    var biometrySymbol: String {
        switch cachedBiometryType {
        case .faceID:
            return "faceid"
        case .touchID:
            return "touchid"
        case .opticID:
            return "opticid"
        case .none:
            return "lock.shield"
        @unknown default:
            return "lock.shield"
        }
    }

    func lock() {
        unlockEpoch &+= 1
        verifiedMissingMasterKeyRecoveryEpoch = nil
        isMasterKeyMissingRecoveryAvailable = false
        isUnlocked = false
        replaceItems([])
        cachedMasterKey = nil
        inFlightMasterKeyLoad?.task.cancel()
        inFlightMasterKeyLoad = nil
        pendingPINRemovalTokenID = nil
        for shared in inFlightThumbnailTasks.values {
            shared.task.cancel()
        }
        inFlightThumbnailTasks.removeAll()
        for shared in inFlightBlurredTasks.values {
            shared.task.cancel()
        }
        inFlightBlurredTasks.removeAll()
        clearThumbnailCache()
        Task.detached(priority: .utility) {
            Self.sharedCIContext.clearCaches()
        }
        cleanupTemporaryFiles(
            olderThan: 0,
            includeMediaTemps: true,
            includeActive: false,
            includeActiveVideoPlayback: true
        )
    }

    func purgeAllTemporaryArtifacts() {
        cleanupTemporaryFiles(
            olderThan: 0,
            includeMediaTemps: true,
            includeActive: true,
            includeActiveVideoPlayback: true
        )
    }

    nonisolated static func purgeOrphanedTemporaryArtifacts(
        in directory: URL = FileManager.default.temporaryDirectory
    ) {
        performCleanupTemporaryFiles(
            in: directory,
            olderThan: 0,
            includeMediaTemps: true,
            includeActive: false,
            includeActiveVideoPlayback: false
        )
    }

    @MainActor
    static func purgeOrphanedTemporaryArtifactsOnLaunchIfNeeded(
        isProtectedDataAvailable: Bool = UIApplication.shared.isProtectedDataAvailable
    ) {
        guard !hasCompletedLaunchTemporarySweep, isProtectedDataAvailable else { return }
        hasCompletedLaunchTemporarySweep = true
        let directory = FileManager.default.temporaryDirectory
        Task.detached(priority: .utility) {
            Self.purgeOrphanedTemporaryArtifacts(in: directory)
        }
    }

    nonisolated static func registerActiveTemporaryArtifact(_ url: URL) {
        ActiveTemporaryArtifactRegistry.shared.register(url)
    }

    nonisolated static func unregisterActiveTemporaryArtifact(_ url: URL) {
        ActiveTemporaryArtifactRegistry.shared.unregister(url)
    }

    func waitForPendingCleanup() async {
        await cleanupTask?.value
    }

    var pinLockoutRemainingSeconds: Int {
        lockoutRemainingSeconds(account: pinThrottleAccount)
    }

    var remainingPINAttemptsBeforeLockout: Int {
        let failed = (try? loadPINThrottleRecord(account: pinThrottleAccount))?.failedAttempts ?? 0
        return max(0, Self.maxPINFailuresBeforeLockout - failed)
    }

    var sharedPasscodeLockoutRemainingSeconds: Int {
        lockoutRemainingSeconds(account: sharedPasscodeThrottleAccount)
    }

    func reconcileTrustedServerDate(_ serverDate: Date) {
        let rawUptime = uptimeProvider()
        let safeUptime = rawUptime.isFinite ? max(0, rawUptime) : 0
        let currentBootUUID = bootSessionUUIDProvider()
        if let existing = trustedServerClockAnchor,
           existing.serverDate > serverDate,
           existing.bootSessionUUID == currentBootUUID,
           safeUptime >= existing.uptime {
            return
        }
        trustedServerClockAnchor = (serverDate: serverDate, uptime: safeUptime, bootSessionUUID: currentBootUUID)
        expireTrustedLockoutIfNeeded(account: pinThrottleAccount, trustedNow: serverDate)
        expireTrustedLockoutIfNeeded(account: sharedPasscodeThrottleAccount, trustedNow: serverDate)
    }

    private func currentTrustedServerDate(uptime: TimeInterval, bootSessionUUID: String?) -> Date? {
        guard let anchor = trustedServerClockAnchor else { return nil }
        if let anchorBoot = anchor.bootSessionUUID,
           let currentBoot = bootSessionUUID,
           !anchorBoot.isEmpty,
           !currentBoot.isEmpty {
            guard anchorBoot == currentBoot, uptime >= anchor.uptime else {
                return nil
            }
            return anchor.serverDate.addingTimeInterval(max(0, uptime - anchor.uptime))
        }
        guard uptime >= anchor.uptime else { return nil }
        return anchor.serverDate.addingTimeInterval(max(0, uptime - anchor.uptime))
    }

    private func expireTrustedLockoutIfNeeded(account: String, trustedNow: Date) {
        guard let throttle = try? loadPINThrottleRecord(account: account),
              throttle.lockedUntil != nil || throttle.lockedUntilUptime != nil || throttle.trustedLockedUntil != nil,
              let trustedLockedUntil = throttle.trustedLockedUntil,
              trustedNow >= trustedLockedUntil else {
            return
        }
        clearExpiredLockout(account: account, preservingFailedAttempts: throttle.failedAttempts)
    }

    private func lockoutRemainingSeconds(account: String) -> Int {
        guard let throttle = try? loadPINThrottleRecord(account: account),
              throttle.lockedUntil != nil || throttle.lockedUntilUptime != nil || throttle.trustedLockedUntil != nil else {
            return 0
        }
        let now = nowProvider()
        let rawUptime = uptimeProvider()
        let uptime = rawUptime.isFinite ? max(0, rawUptime) : 0
        let currentBootUUID = bootSessionUUIDProvider()
        let maxDuration = min(
            Self.lockoutDuration(forFailures: throttle.failedAttempts) ?? Self.maxLockoutDuration,
            Self.maxLockoutDuration
        )

        if let trustedNow = currentTrustedServerDate(uptime: uptime, bootSessionUUID: currentBootUUID),
           let trustedLockedUntil = throttle.trustedLockedUntil,
           trustedNow >= trustedLockedUntil {
            clearExpiredLockout(account: account, preservingFailedAttempts: throttle.failedAttempts)
            return 0
        }

        let remaining: TimeInterval
        var updatedCheckpoint: StoredPINThrottleRecord?

        if let lockedUntilUptime = throttle.lockedUntilUptime {
            let priorAccumulated = min(maxDuration, max(0, throttle.accumulatedElapsedSeconds ?? 0))
            let recordedUptime = max(0, throttle.recordedUptime ?? max(0, lockedUntilUptime - maxDuration))
            let didReboot: Bool
            if let storedBootUUID = throttle.bootSessionUUID,
               let currentBootUUID,
               !storedBootUUID.isEmpty,
               !currentBootUUID.isEmpty {
                didReboot = (storedBootUUID != currentBootUUID) || (uptime < recordedUptime)
            } else {
                didReboot = uptime < recordedUptime
            }

            let totalElapsed: TimeInterval
            if didReboot {
                totalElapsed = min(maxDuration, priorAccumulated + uptime)
            } else {
                let delta = max(0, uptime - recordedUptime)
                totalElapsed = min(maxDuration, priorAccumulated + delta)
            }
            remaining = min(max(0, maxDuration - totalElapsed), maxDuration)

            if remaining > 0 && (didReboot || totalElapsed - priorAccumulated >= 1) {
                updatedCheckpoint = StoredPINThrottleRecord(
                    failedAttempts: throttle.failedAttempts,
                    lockedUntil: throttle.lockedUntil,
                    recordedUptime: uptime,
                    lockedUntilUptime: uptime + remaining,
                    bootDate: nil,
                    bootSessionUUID: currentBootUUID ?? throttle.bootSessionUUID,
                    accumulatedElapsedSeconds: totalElapsed,
                    trustedLockedUntil: throttle.trustedLockedUntil
                )
            }
        } else if let lockedUntil = throttle.lockedUntil {
            let wallDelta = lockedUntil.timeIntervalSince(now)
            remaining = wallDelta.isFinite ? min(max(0, wallDelta), maxDuration) : maxDuration
        } else {
            remaining = 0
        }

        if remaining > 0 {
            if let updatedCheckpoint {
                savePINThrottleRecord(updatedCheckpoint, account: account)
            }
            return Int(ceil(remaining))
        }
        clearExpiredLockout(account: account, preservingFailedAttempts: throttle.failedAttempts)
        return 0
    }

    private func clearExpiredLockout(account: String, preservingFailedAttempts failedAttempts: Int) {
        let clearedRecord = StoredPINThrottleRecord(
            failedAttempts: failedAttempts,
            lockedUntil: nil,
            recordedUptime: nil,
            lockedUntilUptime: nil,
            bootDate: nil,
            bootSessionUUID: nil,
            accumulatedElapsedSeconds: nil,
            trustedLockedUntil: nil
        )
        savePINThrottleRecord(clearedRecord, account: account)
    }

    func authenticateBiometrics(
        reason: String = "Xác thực để xem thông tin riêng tư trên thiết bị."
    ) async -> BiometricUnlockResult {
        guard hasSharedPasscode else {
            return .failed("Vui lòng nhập mã khóa để xác nhận trên thiết bị này.")
        }
        let epochAtStart = sharedPasscodeEpoch
        let evaluation = await biometricEvaluationHandler(reason)
        guard hasSharedPasscode, sharedPasscodeEpoch == epochAtStart else {
            return .failed("Vui lòng nhập mã khóa để xác nhận trên thiết bị này.")
        }
        switch evaluation.result {
        case .unlocked:
            guard await verifyBiometryDomainStateAsync(
                forAccount: sharedPasscodeBiometryDomainAccount,
                evaluatedState: evaluation.domainState,
                requiresExistingEnrollment: true
            ) else {
                return .failed("Sinh trắc học trên thiết bị đã thay đổi. Vui lòng nhập mã khóa để xác nhận lại.")
            }
            guard hasSharedPasscode, sharedPasscodeEpoch == epochAtStart else {
                return .failed("Vui lòng nhập mã khóa để xác nhận trên thiết bị này.")
            }
            resetPINThrottle(account: sharedPasscodeThrottleAccount)
            return .unlocked
        case .cancelled, .unavailable, .failed:
            return evaluation.result
        }
    }

    private func sessionPasscodeMAC(for cleanPasscode: String) -> Data {
        Data(HMAC<SHA256>.authenticationCode(for: Data(cleanPasscode.utf8), using: sessionPasscodeHMACKey))
    }

    func syncSharedPasscodeAsync(_ passcode: String) async throws {
        let clean = passcode.trimmingCharacters(in: .whitespacesAndNewlines)
        guard clean.count == 4, clean.unicodeScalars.allSatisfy({ $0.value >= 48 && $0.value <= 57 }) else {
            throw VaultError.invalidPINFormat
        }
        try await persistRecordAsync(
            pin: clean,
            account: sharedPasscodeAccount,
            throttleAccount: sharedPasscodeThrottleAccount
        )
        await recordCurrentBiometryDomainStateAsync(forAccount: sharedPasscodeBiometryDomainAccount)
        syncedSharedPasscodeSessionMAC = sessionPasscodeMAC(for: clean)
        sharedPasscodeEpoch &+= 1
        hasSharedPasscode = true
    }

    func syncSharedPasscodeIfNeededAsync(_ passcode: String) async throws {
        let clean = passcode.trimmingCharacters(in: .whitespacesAndNewlines)
        guard clean.count == 4, clean.unicodeScalars.allSatisfy({ $0.value >= 48 && $0.value <= 57 }) else {
            throw VaultError.invalidPINFormat
        }
        let candidateMAC = sessionPasscodeMAC(for: clean)
        if hasSharedPasscode,
           let syncedMAC = syncedSharedPasscodeSessionMAC,
           Self.constantTimeEqual(syncedMAC, candidateMAC) {
            await recordCurrentBiometryDomainStateAsync(forAccount: sharedPasscodeBiometryDomainAccount)
            return
        }
        if let existingRecord = try? loadPINRecord(account: sharedPasscodeAccount) {
            let epochAtStart = sharedPasscodeEpoch
            let verification = await Self.runDetachedCancellable(priority: .userInitiated) { () -> (matched: Bool, needsUpgrade: Bool) in
                (try? Self.verifyPINRecord(existingRecord, against: clean)) ?? (false, false)
            }
            guard !Task.isCancelled, sharedPasscodeEpoch == epochAtStart else { return }
            if verification.matched {
                if verification.needsUpgrade {
                    try await syncSharedPasscodeAsync(clean)
                    return
                }
                resetPINThrottle(account: sharedPasscodeThrottleAccount)
                await recordCurrentBiometryDomainStateAsync(forAccount: sharedPasscodeBiometryDomainAccount)
                syncedSharedPasscodeSessionMAC = candidateMAC
                sharedPasscodeEpoch &+= 1
                hasSharedPasscode = true
                return
            }
        }
        try await syncSharedPasscodeAsync(clean)
    }

    func clearSharedPasscode() {
        try? keychain.deleteItem(service: Self.keychainService, account: sharedPasscodeAccount)
        try? keychain.deleteItem(service: Self.keychainService, account: sharedPasscodeBiometryDomainAccount)
        resetPINThrottle(account: sharedPasscodeThrottleAccount)
        syncedSharedPasscodeSessionMAC = nil
        sharedPasscodeEpoch &+= 1
        hasSharedPasscode = false
    }

    func verifySharedPasscodeAsync(_ passcode: String) async -> Bool {
        await acquireSharedPasscodeVerificationSlot()
        defer { releaseSharedPasscodeVerificationSlot() }
        guard !Task.isCancelled, sharedPasscodeLockoutRemainingSeconds == 0 else {
            return false
        }
        let clean = passcode.trimmingCharacters(in: .whitespacesAndNewlines)
        guard clean.count == 4, let record = try? loadPINRecord(account: sharedPasscodeAccount) else {
            return false
        }
        let epochAtStart = sharedPasscodeEpoch
        let verification = await Self.runDetachedCancellable(priority: .userInitiated) { () -> (matched: Bool, needsUpgrade: Bool) in
            (try? Self.verifyPINRecord(record, against: clean)) ?? (false, false)
        }
        guard !Task.isCancelled, sharedPasscodeEpoch == epochAtStart else {
            return false
        }
        guard verification.matched else {
            recordFailedPINAttempt(account: sharedPasscodeThrottleAccount)
            return false
        }
        resetPINThrottle(account: sharedPasscodeThrottleAccount)
        if verification.needsUpgrade {
            if let encodedUpgrade = try? await Self.deriveEncodedPINRecordAsync(pin: clean) {
                if !Task.isCancelled && sharedPasscodeEpoch == epochAtStart {
                    try? keychain.saveItem(
                        data: encodedUpgrade,
                        service: Self.keychainService,
                        account: sharedPasscodeAccount
                    )
                    resetPINThrottle(account: sharedPasscodeThrottleAccount)
                }
            }
            guard !Task.isCancelled, sharedPasscodeEpoch == epochAtStart else {
                return false
            }
        }
        syncedSharedPasscodeSessionMAC = sessionPasscodeMAC(for: clean)
        await recordCurrentBiometryDomainStateAsync(forAccount: sharedPasscodeBiometryDomainAccount)
        return true
    }

    private func acquirePINVerificationSlot() async {
        if !isVerifyingPIN {
            isVerifyingPIN = true
            return
        }
        await withCheckedContinuation { continuation in
            pinVerificationWaiters.append(continuation)
        }
    }

    private func releasePINVerificationSlot() {
        if !pinVerificationWaiters.isEmpty {
            let next = pinVerificationWaiters.removeFirst()
            next.resume()
        } else {
            isVerifyingPIN = false
        }
    }

    private func acquireSharedPasscodeVerificationSlot() async {
        if !isVerifyingSharedPasscode {
            isVerifyingSharedPasscode = true
            return
        }
        await withCheckedContinuation { continuation in
            sharedPasscodeVerificationWaiters.append(continuation)
        }
    }

    private func releaseSharedPasscodeVerificationSlot() {
        if !sharedPasscodeVerificationWaiters.isEmpty {
            let next = sharedPasscodeVerificationWaiters.removeFirst()
            next.resume()
        } else {
            isVerifyingSharedPasscode = false
        }
    }

    private func acquireManifestMutationSlot() async {
        if !isMutatingManifest {
            isMutatingManifest = true
            return
        }
        await withCheckedContinuation { continuation in
            manifestMutationWaiters.append(continuation)
        }
    }

    private func releaseManifestMutationSlot() {
        if !manifestMutationWaiters.isEmpty {
            let next = manifestMutationWaiters.removeFirst()
            next.resume()
        } else {
            isMutatingManifest = false
        }
    }

    private func recordCurrentBiometryDomainState(forAccount account: String) {
        guard let state = biometryDomainStateProvider(), !state.isEmpty else { return }
        try? keychain.saveItem(data: state, service: Self.keychainService, account: account)
    }

    private func recordCurrentBiometryDomainStateAsync(forAccount account: String) async {
        let domainProvider = biometryDomainStateProvider
        let targetKeychain = keychain
        await Self.runDetachedCancellable(priority: .userInitiated) {
            guard let state = domainProvider(), !state.isEmpty else { return }
            try? targetKeychain.saveItem(data: state, service: Self.keychainService, account: account)
        }
    }

    private func hasExistingProtectedVaultDataAsync() async -> Bool {
        let targetRootURL = rootURL
        let exists = await Self.runDetachedCancellable(priority: .userInitiated) {
            Self.hasExistingProtectedVaultData(at: targetRootURL)
        }
        hasExistingVaultData = exists
        return exists
    }

    private func verifyBiometryDomainStateAsync(
        forAccount account: String,
        evaluatedState: Data?,
        requiresExistingEnrollment: Bool
    ) async -> Bool {
        guard let currentState = evaluatedState, !currentState.isEmpty else {
            return false
        }
        let targetKeychain = keychain
        return await Self.runDetachedCancellable(priority: .userInitiated) {
            do {
                if let storedState = try targetKeychain.loadItem(service: Self.keychainService, account: account) {
                    return Self.constantTimeEqual(storedState, currentState)
                }
                guard !requiresExistingEnrollment else {
                    return false
                }
                try targetKeychain.saveItem(data: currentState, service: Self.keychainService, account: account)
                return true
            } catch {
                return false
            }
        }
    }

    private func verifyBiometryDomainState(
        forAccount account: String,
        evaluatedState: Data?,
        requiresExistingEnrollment: Bool
    ) -> Bool {
        guard let currentState = evaluatedState, !currentState.isEmpty else {
            return false
        }
        do {
            if let storedState = try keychain.loadItem(service: Self.keychainService, account: account) {
                return Self.constantTimeEqual(storedState, currentState)
            }
            guard !requiresExistingEnrollment else {
                return false
            }
            try keychain.saveItem(data: currentState, service: Self.keychainService, account: account)
            return true
        } catch {
            return false
        }
    }

    func unlockWithBiometrics(reason: String = "Mở khóa Két bằng chứng riêng tư trên thiết bị.") async -> BiometricUnlockResult {
        let epochAtStart = unlockEpoch
        let evaluation = await biometricEvaluationHandler(reason)
        guard unlockEpoch == epochAtStart else {
            return .cancelled
        }
        switch evaluation.result {
        case .unlocked:
            let hasProtectedData = hasPIN ? true : await hasExistingProtectedVaultDataAsync()
            guard unlockEpoch == epochAtStart else {
                return .cancelled
            }
            let requiresEnrollment = hasPIN || hasProtectedData
            guard await verifyBiometryDomainStateAsync(
                forAccount: pinBiometryDomainAccount,
                evaluatedState: evaluation.domainState,
                requiresExistingEnrollment: requiresEnrollment
            ) else {
                return .failed("Sinh trắc học trên thiết bị đã thay đổi. Vui lòng mở khóa bằng mã PIN để xác nhận lại.")
            }
            guard unlockEpoch == epochAtStart else {
                return .cancelled
            }
            do {
                try await completeUnlockAsync(expectedEpoch: epochAtStart)
                resetPINThrottle()
                return .unlocked
            } catch VaultError.locked {
                return .cancelled
            } catch {
                return .failed(error.localizedDescription)
            }
        case .cancelled, .unavailable, .failed:
            return evaluation.result
        }
    }

    @discardableResult
    func unlockWithPIN(_ pin: String) -> Bool {
        guard verifyPIN(pin) else { return false }
        do {
            try completeUnlock()
            recordCurrentBiometryDomainState(forAccount: pinBiometryDomainAccount)
            return true
        } catch {
            return false
        }
    }

    func unlockWithPINResultAsync(_ pin: String) async -> PINUnlockResult {
        let epochAtStart = unlockEpoch
        let verification = await verifyPINOutcomeAsync(pin)
        guard unlockEpoch == epochAtStart else {
            return .cancelled
        }
        switch verification {
        case .matched:
            do {
                try await completeUnlockAsync(expectedEpoch: epochAtStart)
                await recordCurrentBiometryDomainStateAsync(forAccount: pinBiometryDomainAccount)
                return .unlocked
            } catch VaultError.locked {
                return .cancelled
            } catch {
                return .failed(error.localizedDescription)
            }
        case .mismatch:
            return .invalidPIN
        case .lockedOut(let retryAfterSeconds):
            return .lockedOut(retryAfterSeconds: retryAfterSeconds)
        case .cancelled:
            return .cancelled
        case .failure(let error):
            return .failed(error.localizedDescription)
        }
    }

    func unlockWithPINAsync(_ pin: String) async -> Bool {
        await unlockWithPINResultAsync(pin) == .unlocked
    }

    func setupPINAndUnlock(_ pin: String) throws {
        guard !hasPIN, !canUseBiometrics else {
            throw canUseBiometrics ? VaultError.biometricAuthenticationRequired : VaultError.locked
        }
        guard isUnlocked || !hasExistingProtectedVaultData() else {
            throw VaultError.biometricAuthenticationRequired
        }
        try persistPIN(pin)
        try completeUnlock()
    }

    func setupPINAndUnlockAsync(_ pin: String) async throws {
        let epochAtStart = unlockEpoch
        await hydrateInitialStateIfNeeded()
        try Task.checkCancellation()
        guard hasCompletedInitialProbe, unlockEpoch == epochAtStart else {
            throw VaultError.locked
        }
        guard !hasPIN, !canUseBiometrics else {
            throw canUseBiometrics ? VaultError.biometricAuthenticationRequired : VaultError.locked
        }
        if !isUnlocked {
            let hasProtectedData = await hasExistingProtectedVaultDataAsync()
            try Task.checkCancellation()
            guard unlockEpoch == epochAtStart else {
                throw VaultError.locked
            }
            guard !hasProtectedData else {
                throw VaultError.biometricAuthenticationRequired
            }
        }
        try await persistPINAsync(pin)
        guard unlockEpoch == epochAtStart else {
            throw VaultError.locked
        }
        try await completeUnlockAsync(expectedEpoch: epochAtStart)
    }

    func setPIN(_ pin: String) throws {
        if !isUnlocked {
            if hasPIN {
                throw VaultError.locked
            }
            if canUseBiometrics || hasExistingProtectedVaultData() {
                throw VaultError.biometricAuthenticationRequired
            }
        }
        try persistPIN(pin)
    }

    func configurePINFromSettings(currentPIN: String?, newPIN: String) throws {
        if hasPIN {
            let remaining = pinLockoutRemainingSeconds
            if remaining > 0 {
                throw VaultError.pinLockedOut(retryAfterSeconds: remaining)
            }
            guard let currentPIN, verifyPIN(currentPIN) else {
                let updatedRemaining = pinLockoutRemainingSeconds
                if updatedRemaining > 0 {
                    throw VaultError.pinLockedOut(retryAfterSeconds: updatedRemaining)
                }
                throw VaultError.invalidCurrentPIN
            }
        } else if !isUnlocked && (canUseBiometrics || hasExistingProtectedVaultData()) {
            throw VaultError.biometricAuthenticationRequired
        }
        try persistPIN(newPIN)
    }

    func configurePINFromSettingsAsync(currentPIN: String?, newPIN: String) async throws {
        if hasPIN {
            let remaining = pinLockoutRemainingSeconds
            if remaining > 0 {
                throw VaultError.pinLockedOut(retryAfterSeconds: remaining)
            }
            guard let currentPIN else {
                throw VaultError.invalidCurrentPIN
            }
            switch await verifyPINOutcomeAsync(currentPIN) {
            case .matched:
                break
            case .lockedOut(let retryAfterSeconds):
                throw VaultError.pinLockedOut(retryAfterSeconds: retryAfterSeconds)
            case .mismatch:
                throw VaultError.invalidCurrentPIN
            case .cancelled:
                throw CancellationError()
            case .failure(let error):
                throw error
            }
        } else if !isUnlocked {
            if canUseBiometrics {
                throw VaultError.biometricAuthenticationRequired
            }
            if await hasExistingProtectedVaultDataAsync() {
                throw VaultError.biometricAuthenticationRequired
            }
        }
        try await persistPINAsync(newPIN)
    }

    private func persistPIN(_ pin: String) throws {
        let clean = pin.trimmingCharacters(in: .whitespacesAndNewlines)
        guard clean.count >= 4,
              clean.count <= 12,
              clean.unicodeScalars.allSatisfy({ $0.value >= 48 && $0.value <= 57 }) else {
            throw VaultError.invalidPINFormat
        }
        let salt = try Self.randomBytes(count: 16)
        let digest = try Self.derivePBKDF2SHA256(pin: clean, salt: salt, iterations: Self.pinHashIterations)
        let record = StoredPINRecord(
            algorithm: .pbkdf2SHA256,
            salt: salt,
            iterations: Self.pinHashIterations,
            digest: digest
        )
        let encoded = try SharedJSONCodec.encodeOnMainActor(record)
        try keychain.saveItem(data: encoded, service: Self.keychainService, account: pinAccount)
        resetPINThrottle(account: pinThrottleAccount)
        recordCurrentBiometryDomainState(forAccount: pinBiometryDomainAccount)
        pendingPINRemovalTokenID = nil
        pinEpoch &+= 1
        hasPIN = true
    }

    private func persistPINAsync(_ pin: String) async throws {
        try await persistRecordAsync(pin: pin, account: pinAccount, throttleAccount: pinThrottleAccount)
        await recordCurrentBiometryDomainStateAsync(forAccount: pinBiometryDomainAccount)
        pendingPINRemovalTokenID = nil
        pinEpoch &+= 1
        hasPIN = true
    }

    private static func deriveEncodedPINRecordAsync(pin: String) async throws -> Data {
        let salt = try randomBytes(count: 16)
        let iterations = pinHashIterations
        return try await runDetachedCancellable(priority: .userInitiated) {
            let digest = try derivePBKDF2SHA256(pin: pin, salt: salt, iterations: iterations)
            let record = StoredPINRecord(
                algorithm: .pbkdf2SHA256,
                salt: salt,
                iterations: iterations,
                digest: digest
            )
            return try SharedJSONCodec.persistence.encode(record)
        }
    }

    private func persistRecordAsync(pin: String, account: String, throttleAccount: String) async throws {
        let clean = pin.trimmingCharacters(in: .whitespacesAndNewlines)
        guard clean.count >= 4,
              clean.count <= 12,
              clean.unicodeScalars.allSatisfy({ $0.value >= 48 && $0.value <= 57 }) else {
            throw VaultError.invalidPINFormat
        }
        let encoded = try await Self.deriveEncodedPINRecordAsync(pin: clean)
        try Task.checkCancellation()
        try keychain.saveItem(data: encoded, service: Self.keychainService, account: account)
        resetPINThrottle(account: throttleAccount)
    }

    func verifyPIN(_ pin: String) -> Bool {
        guard !isVerifyingPIN, pinLockoutRemainingSeconds == 0 else {
            return false
        }
        let clean = pin.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty, let record = try? loadPINRecord() else {
            return false
        }
        guard let verification = try? Self.verifyPINRecord(record, against: clean) else {
            return false
        }
        guard verification.matched else {
            recordFailedPINAttempt()
            return false
        }
        resetPINThrottle()
        if verification.needsUpgrade {
            try? persistPIN(clean)
        }
        return true
    }

    private enum PINVerificationOutcome {
        case matched
        case mismatch
        case lockedOut(Int)
        case cancelled
        case failure(Error)
    }

    private func verifyPINOutcomeAsync(_ pin: String) async -> PINVerificationOutcome {
        await acquirePINVerificationSlot()
        defer { releasePINVerificationSlot() }
        guard !Task.isCancelled else {
            return .cancelled
        }
        let remaining = pinLockoutRemainingSeconds
        if remaining > 0 {
            return .lockedOut(remaining)
        }
        let clean = pin.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else {
            return .mismatch
        }
        let record: StoredPINRecord
        do {
            guard let loaded = try loadPINRecord() else {
                return .failure(VaultError.corruptedData)
            }
            record = loaded
        } catch let vaultError as VaultError {
            return .failure(vaultError)
        } catch {
            return .failure(VaultError.corruptedData)
        }
        let pinEpochAtStart = pinEpoch
        let derivationResult = await Self.runDetachedCancellable(priority: .userInitiated) { () -> Result<(matched: Bool, needsUpgrade: Bool), Error> in
            do {
                return .success(try Self.verifyPINRecord(record, against: clean))
            } catch {
                return .failure(error)
            }
        }
        guard !Task.isCancelled else {
            return .cancelled
        }
        switch derivationResult {
        case .failure(let error):
            return .failure(error)
        case .success(let outcome):
            guard outcome.matched else {
                recordFailedPINAttempt()
                let updatedRemaining = pinLockoutRemainingSeconds
                if updatedRemaining > 0 {
                    return .lockedOut(updatedRemaining)
                }
                return .mismatch
            }
            resetPINThrottle()
            if outcome.needsUpgrade {
                if let encodedUpgrade = try? await Self.deriveEncodedPINRecordAsync(pin: clean) {
                    if !Task.isCancelled && pinEpoch == pinEpochAtStart {
                        try? keychain.saveItem(
                            data: encodedUpgrade,
                            service: Self.keychainService,
                            account: pinAccount
                        )
                        resetPINThrottle(account: pinThrottleAccount)
                    }
                }
            }
            return .matched
        }
    }

    func verifyPINAsync(_ pin: String) async -> Bool {
        if case .matched = await verifyPINOutcomeAsync(pin) {
            return true
        }
        return false
    }

    func removePIN(verifying currentPIN: String) throws {
        guard canUseBiometrics else {
            throw VaultError.biometricAuthenticationRequired
        }
        let remaining = pinLockoutRemainingSeconds
        if remaining > 0 {
            throw VaultError.pinLockedOut(retryAfterSeconds: remaining)
        }
        guard verifyPIN(currentPIN) else {
            let updatedRemaining = pinLockoutRemainingSeconds
            if updatedRemaining > 0 {
                throw VaultError.pinLockedOut(retryAfterSeconds: updatedRemaining)
            }
            throw VaultError.invalidCurrentPIN
        }
        try keychain.deleteItem(service: Self.keychainService, account: pinAccount)
        resetPINThrottle(account: pinThrottleAccount)
        pendingPINRemovalTokenID = nil
        pinEpoch &+= 1
        hasPIN = false
    }

    func removePINAsync(verifying currentPIN: String) async throws {
        let token = try await verifyPINForRemovalAsync(currentPIN)
        try completePINRemoval(using: token)
    }

    func verifyPINForRemovalAsync(_ currentPIN: String) async throws -> VerifiedPINRemovalToken {
        guard canUseBiometrics else {
            throw VaultError.biometricAuthenticationRequired
        }
        let remaining = pinLockoutRemainingSeconds
        if remaining > 0 {
            throw VaultError.pinLockedOut(retryAfterSeconds: remaining)
        }
        let epochAtStart = unlockEpoch
        switch await verifyPINOutcomeAsync(currentPIN) {
        case .matched:
            break
        case .lockedOut(let retryAfterSeconds):
            throw VaultError.pinLockedOut(retryAfterSeconds: retryAfterSeconds)
        case .mismatch:
            throw VaultError.invalidCurrentPIN
        case .cancelled:
            throw CancellationError()
        case .failure(let error):
            throw error
        }
        guard unlockEpoch == epochAtStart else {
            throw CancellationError()
        }
        guard canUseBiometrics else {
            throw VaultError.biometricAuthenticationRequired
        }
        let token = VerifiedPINRemovalToken(id: UUID())
        pendingPINRemovalTokenID = token.id
        return token
    }

    func completePINRemoval(using token: VerifiedPINRemovalToken) throws {
        guard canUseBiometrics else {
            pendingPINRemovalTokenID = nil
            throw VaultError.biometricAuthenticationRequired
        }
        guard pendingPINRemovalTokenID == token.id else {
            throw VaultError.invalidCurrentPIN
        }
        pendingPINRemovalTokenID = nil
        try keychain.deleteItem(service: Self.keychainService, account: pinAccount)
        resetPINThrottle(account: pinThrottleAccount)
        recordCurrentBiometryDomainState(forAccount: pinBiometryDomainAccount)
        pinEpoch &+= 1
        hasPIN = false
    }

    func invalidatePendingPINRemoval() {
        pendingPINRemovalTokenID = nil
    }

    private static func lockoutDuration(forFailures count: Int) -> TimeInterval? {
        guard count >= maxPINFailuresBeforeLockout else { return nil }
        switch count - maxPINFailuresBeforeLockout {
        case 0: return 30
        case 1: return 60
        case 2: return 300
        default: return maxLockoutDuration
        }
    }

    private func loadPINThrottleRecord(account: String? = nil) throws -> StoredPINThrottleRecord? {
        let targetAccount = account ?? pinThrottleAccount
        if usesSystemKeychain {
            if let cached = cachedThrottleRecords[targetAccount] {
                return cached
            }
            if hasHydratedThrottleRecords {
                return nil
            }
            guard let data = try keychain.loadItem(service: Self.keychainService, account: targetAccount) else {
                cachedThrottleRecords[targetAccount] = .some(nil)
                return nil
            }
            let decoded = try? VaultFormattingAndCodec.shared.decodeISO(StoredPINThrottleRecord.self, from: data)
            cachedThrottleRecords[targetAccount] = decoded
            return decoded
        }
        guard let data = try keychain.loadItem(service: Self.keychainService, account: targetAccount) else {
            return nil
        }
        return try? VaultFormattingAndCodec.shared.decodeISO(StoredPINThrottleRecord.self, from: data)
    }

    private func savePINThrottleRecord(_ record: StoredPINThrottleRecord, account: String) {
        if usesSystemKeychain {
            mutatedThrottleAccounts.insert(account)
            cachedThrottleRecords[account] = record
            let targetKeychain = keychain
            throttleWriteQueue.async {
                if let encoded = try? VaultFormattingAndCodec.shared.encodeISO(record) {
                    try? targetKeychain.saveItem(data: encoded, service: Self.keychainService, account: account)
                }
            }
            return
        }
        if let encoded = try? VaultFormattingAndCodec.shared.encodeISO(record) {
            try? keychain.saveItem(data: encoded, service: Self.keychainService, account: account)
        }
    }

    private func recordFailedPINAttempt(account: String? = nil) {
        let targetAccount = account ?? pinThrottleAccount
        let current = (try? loadPINThrottleRecord(account: targetAccount))?.failedAttempts ?? 0
        let nextAttempts = current + 1
        let now = nowProvider()
        let rawUptime = uptimeProvider()
        let uptime = rawUptime.isFinite ? max(0, rawUptime) : 0
        let currentBootUUID = bootSessionUUIDProvider()
        let duration = Self.lockoutDuration(forFailures: nextAttempts)
        let lockedUntil = duration.map { now.addingTimeInterval($0) }
        let recordedUptime = duration != nil ? uptime : nil
        let lockedUntilUptime = duration.map { uptime + $0 }
        let bootSessionUUID = duration != nil ? currentBootUUID : nil
        let accumulatedElapsedSeconds: TimeInterval? = duration != nil ? 0 : nil
        let trustedLockedUntil = duration.flatMap { lockoutSeconds in
            currentTrustedServerDate(uptime: uptime, bootSessionUUID: currentBootUUID)?
                .addingTimeInterval(lockoutSeconds)
        }
        let record = StoredPINThrottleRecord(
            failedAttempts: nextAttempts,
            lockedUntil: lockedUntil,
            recordedUptime: recordedUptime,
            lockedUntilUptime: lockedUntilUptime,
            bootDate: nil,
            bootSessionUUID: bootSessionUUID,
            accumulatedElapsedSeconds: accumulatedElapsedSeconds,
            trustedLockedUntil: trustedLockedUntil
        )
        savePINThrottleRecord(record, account: targetAccount)
    }

    private func resetPINThrottle(account: String? = nil) {
        let targetAccount = account ?? pinThrottleAccount
        if usesSystemKeychain {
            mutatedThrottleAccounts.insert(targetAccount)
            cachedThrottleRecords[targetAccount] = .some(nil)
            let targetKeychain = keychain
            throttleWriteQueue.async {
                try? targetKeychain.deleteItem(service: Self.keychainService, account: targetAccount)
            }
            return
        }
        try? keychain.deleteItem(service: Self.keychainService, account: targetAccount)
    }

    func recordSensitiveUnder18Metadata(
        sha256Hash: String,
        who: String,
        platform: String,
        occurredNote: String
    ) throws -> AddEvidenceResult {
        guard isUnlocked else { throw VaultError.locked }
        let cleanHash = sha256Hash.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard cleanHash.count == 64, cleanHash.allSatisfy(\.isHexDigit) else {
            throw VaultError.emptyMedia
        }

        let cleanWho = Self.cappedUnicodeScalars(
            who.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxWhoScalars
        )
        let cleanPlatform = Self.cappedUnicodeScalars(
            platform.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxPlatformScalars
        )
        let cleanNote = Self.cappedUnicodeScalars(
            occurredNote.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxOccurredNoteScalars
        )
        let metadataNote = Self.buildSensitiveMetadataNote(
            who: cleanWho,
            platform: cleanPlatform,
            occurredNote: cleanNote
        )
        return .blockedSensitiveUnder18(sha256Hash: cleanHash, metadataNote: metadataNote)
    }

    func addEvidence(
        imageData: Data,
        filename: String,
        mimeType: String,
        who: String,
        platform: String,
        occurredNote: String,
        isSensitiveUnder18: Bool
    ) throws -> AddEvidenceResult {
        guard isUnlocked else { throw VaultError.locked }
        guard !imageData.isEmpty else { throw VaultError.emptyMedia }

        let sha256Hex = Self.sha256Hex(for: imageData)
        let cleanWho = Self.cappedUnicodeScalars(
            who.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxWhoScalars
        )
        let cleanPlatform = Self.cappedUnicodeScalars(
            platform.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxPlatformScalars
        )
        let cleanNote = Self.cappedUnicodeScalars(
            occurredNote.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxOccurredNoteScalars
        )

        if isSensitiveUnder18 {
            let metadataNote = Self.buildSensitiveMetadataNote(
                who: cleanWho,
                platform: cleanPlatform,
                occurredNote: cleanNote
            )
            return .blockedSensitiveUnder18(sha256Hash: sha256Hex, metadataNote: metadataNote)
        }

        try ensureVaultDirectories()
        let key = try loadOrCreateMasterKey()
        let itemID = UUID()
        let relPath = "\(Self.itemsSubdir)/\(itemID.uuidString).enc"
        let destinationURL = try resolvedURL(forRelativePath: relPath)
        let thumbRelPath = Self.thumbnailRelativePath(for: itemID)
        let thumbURL = try resolvedURL(forRelativePath: thumbRelPath)
        let blurRelPath = Self.blurredThumbnailRelativePath(for: itemID)
        let blurURL = try resolvedURL(forRelativePath: blurRelPath)

        let cleanMime = mimeType.trimmingCharacters(in: .whitespacesAndNewlines)
        let effectiveMime = cleanMime.isEmpty ? "image/jpeg" : cleanMime
        let cleanFilename = Self.sanitizedFilename(filename, fallbackID: itemID, mimeType: cleanMime)
        let isVideo = effectiveMime.lowercased().hasPrefix("video/")

        do {
            if isVideo || imageData.count > Self.defaultChunkedBlobSize {
                try Self.encryptDataChunked(
                    imageData,
                    to: destinationURL,
                    using: key,
                    itemID: itemID
                )
            } else {
                let encryptedBlob = try Self.encrypt(data: imageData, using: key, domain: .item(itemID))
                try encryptedBlob.write(to: destinationURL, options: [.atomic, .completeFileProtection])
            }

            if !isVideo,
               let thumbnailImage = Self.downscaledThumbnail(from: imageData, maxDimension: Self.persistedThumbnailDimension) {
                if let thumbnailJPEG = thumbnailImage.jpegData(compressionQuality: 0.78),
                   let encryptedThumb = try? Self.encrypt(data: thumbnailJPEG, using: key, domain: .thumbnail(itemID)) {
                    try? encryptedThumb.write(to: thumbURL, options: [.atomic, .completeFileProtection])
                }
                if let blurredImage = Self.makeBlurredImage(from: thumbnailImage),
                   let blurredJPEG = blurredImage.jpegData(compressionQuality: 0.72),
                   let encryptedBlur = try? Self.encrypt(data: blurredJPEG, using: key, domain: .blurredThumbnail(itemID)) {
                    try? encryptedBlur.write(to: blurURL, options: [.atomic, .completeFileProtection])
                }
            }
        } catch {
            try? fileManager.removeItem(at: destinationURL)
            try? fileManager.removeItem(at: thumbURL)
            try? fileManager.removeItem(at: blurURL)
            throw error
        }

        let item = VaultItem(
            id: itemID,
            createdAt: Date(),
            sha256Hash: sha256Hex,
            mimeType: effectiveMime,
            filename: cleanFilename,
            encryptedImageRelPath: relPath,
            who: cleanWho,
            platform: cleanPlatform,
            occurredNote: cleanNote
        )

        var updatedItems = items
        updatedItems.insert(item, at: 0)
        do {
            try saveManifest(updatedItems, using: key)
            replaceItems(updatedItems)
            hasExistingVaultData = true
        } catch {
            try? fileManager.removeItem(at: destinationURL)
            try? fileManager.removeItem(at: thumbURL)
            try? fileManager.removeItem(at: blurURL)
            throw error
        }

        return .saved(item)
    }

    func addEvidenceAsync(
        imageData: Data,
        filename: String,
        mimeType: String,
        who: String,
        platform: String,
        occurredNote: String,
        isSensitiveUnder18: Bool,
        precomputedSHA256: String? = nil,
        precomputedThumbnail: UIImage? = nil
    ) async throws -> AddEvidenceResult {
        guard isUnlocked else { throw VaultError.locked }
        guard !imageData.isEmpty else { throw VaultError.emptyMedia }

        let cleanWho = Self.cappedUnicodeScalars(
            who.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxWhoScalars
        )
        let cleanPlatform = Self.cappedUnicodeScalars(
            platform.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxPlatformScalars
        )
        let cleanNote = Self.cappedUnicodeScalars(
            occurredNote.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxOccurredNoteScalars
        )

        let sha256Hex: String
        if let precomputedSHA256,
           precomputedSHA256.count == 64,
           precomputedSHA256.allSatisfy(\.isHexDigit) {
            sha256Hex = precomputedSHA256.lowercased()
        } else {
            sha256Hex = await Self.runDetachedCancellable(priority: .userInitiated) {
                Self.sha256Hex(for: imageData)
            }
            try Task.checkCancellation()
        }

        guard isUnlocked else { throw VaultError.locked }

        if isSensitiveUnder18 {
            let metadataNote = Self.buildSensitiveMetadataNote(
                who: cleanWho,
                platform: cleanPlatform,
                occurredNote: cleanNote
            )
            return .blockedSensitiveUnder18(sha256Hash: sha256Hex, metadataNote: metadataNote)
        }

        let itemID = UUID()
        let relPath = "\(Self.itemsSubdir)/\(itemID.uuidString).enc"
        let destinationURL = try resolvedURL(forRelativePath: relPath)
        let thumbRelPath = Self.thumbnailRelativePath(for: itemID)
        let thumbURL = try resolvedURL(forRelativePath: thumbRelPath)
        let blurRelPath = Self.blurredThumbnailRelativePath(for: itemID)
        let blurURL = try resolvedURL(forRelativePath: blurRelPath)

        let cleanMime = mimeType.trimmingCharacters(in: .whitespacesAndNewlines)
        let effectiveMime = cleanMime.isEmpty ? "image/jpeg" : cleanMime
        let cleanFilename = Self.sanitizedFilename(filename, fallbackID: itemID, mimeType: cleanMime)
        let isVideo = effectiveMime.lowercased().hasPrefix("video/")
        let fileExtension = URL(fileURLWithPath: cleanFilename).pathExtension

        let epochAtStart = unlockEpoch
        let vaultRoot = rootURL
        let key = try await loadOrCreateMasterKeyAsync()
        try Task.checkCancellation()
        guard isUnlocked, unlockEpoch == epochAtStart else { throw VaultError.locked }

        let blurredImage: UIImage?
        do {
            blurredImage = try await Self.runDetachedCancellable(priority: .userInitiated) {
                do {
                    try Task.checkCancellation()
                    try Self.ensureVaultDirectoriesOffMain(at: vaultRoot)
                    if isVideo || imageData.count > Self.defaultChunkedBlobSize {
                        try Self.encryptDataChunked(
                            imageData,
                            to: destinationURL,
                            using: key,
                            itemID: itemID
                        )
                    } else {
                        let encryptedBlob = try Self.encrypt(data: imageData, using: key, domain: .item(itemID))
                        try encryptedBlob.write(to: destinationURL, options: [.atomic, .completeFileProtection])
                    }
                    try Task.checkCancellation()

                    let thumbnailImage: UIImage?
                    if isVideo {
                        if let precomputedThumbnail {
                            thumbnailImage = precomputedThumbnail
                        } else {
                            thumbnailImage = await Self.videoThumbnail(
                                fromData: imageData,
                                fileExtension: fileExtension,
                                maxDimension: Self.persistedVideoPosterDimension
                            )
                        }
                    } else {
                        thumbnailImage = Self.downscaledThumbnail(
                            from: imageData,
                            maxDimension: Self.persistedThumbnailDimension
                        )
                    }
                    try Task.checkCancellation()

                    if let thumbnailImage,
                       let thumbnailJPEG = thumbnailImage.jpegData(compressionQuality: 0.78),
                       let encryptedThumb = try? Self.encrypt(data: thumbnailJPEG, using: key, domain: .thumbnail(itemID)) {
                        try? encryptedThumb.write(to: thumbURL, options: [.atomic, .completeFileProtection])
                    }
                    let blurred = thumbnailImage.flatMap { Self.makeBlurredImage(from: $0) }
                    if let blurred,
                       let blurredJPEG = blurred.jpegData(compressionQuality: 0.72),
                       let encryptedBlur = try? Self.encrypt(data: blurredJPEG, using: key, domain: .blurredThumbnail(itemID)) {
                        try? encryptedBlur.write(to: blurURL, options: [.atomic, .completeFileProtection])
                    }
                    try Task.checkCancellation()
                    return blurred
                } catch {
                    try? FileManager.default.removeItem(at: destinationURL)
                    try? FileManager.default.removeItem(at: thumbURL)
                    try? FileManager.default.removeItem(at: blurURL)
                    throw error
                }
            }
        } catch {
            Task.detached(priority: .utility) {
                try? FileManager.default.removeItem(at: destinationURL)
                try? FileManager.default.removeItem(at: thumbURL)
                try? FileManager.default.removeItem(at: blurURL)
            }
            throw error
        }

        guard isUnlocked, unlockEpoch == epochAtStart else {
            await Task.detached(priority: .utility) {
                try? FileManager.default.removeItem(at: destinationURL)
                try? FileManager.default.removeItem(at: thumbURL)
                try? FileManager.default.removeItem(at: blurURL)
            }.value
            throw VaultError.locked
        }

        let item = VaultItem(
            id: itemID,
            createdAt: Date(),
            sha256Hash: sha256Hex,
            mimeType: effectiveMime,
            filename: cleanFilename,
            encryptedImageRelPath: relPath,
            who: cleanWho,
            platform: cleanPlatform,
            occurredNote: cleanNote
        )

        return try await commitAddedItemAsync(
            item: item,
            key: key,
            blurredImage: blurredImage,
            epochAtStart: epochAtStart,
            vaultRoot: vaultRoot,
            destinationURL: destinationURL,
            thumbURL: thumbURL,
            blurURL: blurURL
        )
    }

    func addEvidenceFromFileAsync(
        fileURL: URL,
        filename: String,
        mimeType: String,
        who: String,
        platform: String,
        occurredNote: String,
        isSensitiveUnder18: Bool,
        precomputedSHA256: String? = nil,
        precomputedThumbnail: UIImage? = nil
    ) async throws -> AddEvidenceResult {
        guard isUnlocked else { throw VaultError.locked }

        let cleanWho = Self.cappedUnicodeScalars(
            who.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxWhoScalars
        )
        let cleanPlatform = Self.cappedUnicodeScalars(
            platform.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxPlatformScalars
        )
        let cleanNote = Self.cappedUnicodeScalars(
            occurredNote.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxOccurredNoteScalars
        )

        let sha256Hex: String
        if let precomputedSHA256,
           precomputedSHA256.count == 64,
           precomputedSHA256.allSatisfy(\.isHexDigit) {
            let byteCount = try await Self.runDetachedCancellable(priority: .userInitiated) {
                guard FileManager.default.fileExists(atPath: fileURL.path) else {
                    throw VaultError.fileMissing
                }
                let values = try fileURL.resourceValues(forKeys: [.fileSizeKey])
                return values.fileSize ?? 0
            }
            try Task.checkCancellation()
            guard byteCount > 0 else { throw VaultError.emptyMedia }
            sha256Hex = precomputedSHA256.lowercased()
        } else {
            let hashed = try await Self.runDetachedCancellable(priority: .userInitiated) {
                guard FileManager.default.fileExists(atPath: fileURL.path) else {
                    throw VaultError.fileMissing
                }
                return try Self.sha256Hex(forFileAt: fileURL)
            }
            try Task.checkCancellation()
            guard hashed.byteCount > 0 else { throw VaultError.emptyMedia }
            sha256Hex = hashed.sha256Hex
        }

        guard isUnlocked else { throw VaultError.locked }

        if isSensitiveUnder18 {
            let metadataNote = Self.buildSensitiveMetadataNote(
                who: cleanWho,
                platform: cleanPlatform,
                occurredNote: cleanNote
            )
            return .blockedSensitiveUnder18(sha256Hash: sha256Hex, metadataNote: metadataNote)
        }

        let itemID = UUID()
        let relPath = "\(Self.itemsSubdir)/\(itemID.uuidString).enc"
        let destinationURL = try resolvedURL(forRelativePath: relPath)
        let thumbRelPath = Self.thumbnailRelativePath(for: itemID)
        let thumbURL = try resolvedURL(forRelativePath: thumbRelPath)
        let blurRelPath = Self.blurredThumbnailRelativePath(for: itemID)
        let blurURL = try resolvedURL(forRelativePath: blurRelPath)

        let cleanMime = mimeType.trimmingCharacters(in: .whitespacesAndNewlines)
        let effectiveMime = cleanMime.isEmpty ? "image/jpeg" : cleanMime
        let cleanFilename = Self.sanitizedFilename(filename, fallbackID: itemID, mimeType: cleanMime)
        let isVideo = effectiveMime.lowercased().hasPrefix("video/")

        let epochAtStart = unlockEpoch
        let vaultRoot = rootURL
        let key = try await loadOrCreateMasterKeyAsync()
        try Task.checkCancellation()
        guard isUnlocked, unlockEpoch == epochAtStart else { throw VaultError.locked }

        let blurredImage: UIImage?
        do {
            blurredImage = try await Self.runDetachedCancellable(priority: .userInitiated) {
                do {
                    try Task.checkCancellation()
                    try Self.ensureVaultDirectoriesOffMain(at: vaultRoot)
                    try Self.encryptFileChunked(
                        from: fileURL,
                        to: destinationURL,
                        using: key,
                        itemID: itemID
                    )
                    try Task.checkCancellation()

                    let thumbnailImage: UIImage?
                    if let precomputedThumbnail {
                        thumbnailImage = precomputedThumbnail
                    } else if isVideo {
                        thumbnailImage = await Self.videoThumbnail(
                            fromFileAt: fileURL,
                            maxDimension: Self.persistedVideoPosterDimension
                        )
                    } else {
                        thumbnailImage = Self.downscaledThumbnail(
                            fromFileAt: fileURL,
                            maxDimension: Self.persistedThumbnailDimension
                        )
                    }
                    try Task.checkCancellation()

                    if let thumbnailImage,
                       let thumbnailJPEG = thumbnailImage.jpegData(compressionQuality: 0.78),
                       let encryptedThumb = try? Self.encrypt(data: thumbnailJPEG, using: key, domain: .thumbnail(itemID)) {
                        try? encryptedThumb.write(to: thumbURL, options: [.atomic, .completeFileProtection])
                    }
                    let blurred = thumbnailImage.flatMap { Self.makeBlurredImage(from: $0) }
                    if let blurred,
                       let blurredJPEG = blurred.jpegData(compressionQuality: 0.72),
                       let encryptedBlur = try? Self.encrypt(data: blurredJPEG, using: key, domain: .blurredThumbnail(itemID)) {
                        try? encryptedBlur.write(to: blurURL, options: [.atomic, .completeFileProtection])
                    }
                    try Task.checkCancellation()
                    return blurred
                } catch {
                    try? FileManager.default.removeItem(at: destinationURL)
                    try? FileManager.default.removeItem(at: thumbURL)
                    try? FileManager.default.removeItem(at: blurURL)
                    throw error
                }
            }
        } catch {
            Task.detached(priority: .utility) {
                try? FileManager.default.removeItem(at: destinationURL)
                try? FileManager.default.removeItem(at: thumbURL)
                try? FileManager.default.removeItem(at: blurURL)
            }
            throw error
        }

        guard isUnlocked, unlockEpoch == epochAtStart else {
            await Task.detached(priority: .utility) {
                try? FileManager.default.removeItem(at: destinationURL)
                try? FileManager.default.removeItem(at: thumbURL)
                try? FileManager.default.removeItem(at: blurURL)
            }.value
            throw VaultError.locked
        }

        let item = VaultItem(
            id: itemID,
            createdAt: Date(),
            sha256Hash: sha256Hex,
            mimeType: effectiveMime,
            filename: cleanFilename,
            encryptedImageRelPath: relPath,
            who: cleanWho,
            platform: cleanPlatform,
            occurredNote: cleanNote
        )

        return try await commitAddedItemAsync(
            item: item,
            key: key,
            blurredImage: blurredImage,
            epochAtStart: epochAtStart,
            vaultRoot: vaultRoot,
            destinationURL: destinationURL,
            thumbURL: thumbURL,
            blurURL: blurURL
        )
    }

    private func commitAddedItemAsync(
        item: VaultItem,
        key: SymmetricKey,
        blurredImage: UIImage?,
        epochAtStart: Int,
        vaultRoot: URL,
        destinationURL: URL,
        thumbURL: URL,
        blurURL: URL
    ) async throws -> AddEvidenceResult {
        await acquireManifestMutationSlot()
        do {
            defer { releaseManifestMutationSlot() }
            guard isUnlocked, unlockEpoch == epochAtStart else {
                await Task.detached(priority: .utility) {
                    try? FileManager.default.removeItem(at: destinationURL)
                    try? FileManager.default.removeItem(at: thumbURL)
                    try? FileManager.default.removeItem(at: blurURL)
                }.value
                throw VaultError.locked
            }
            var updatedItems = items
            updatedItems.insert(item, at: 0)
            let manifestSnapshot = updatedItems
            var manifestPersisted = false
            do {
                try await Self.runDetachedCancellable(priority: .userInitiated) {
                    try Self.saveManifestOffMain(manifestSnapshot, rootURL: vaultRoot, key: key)
                }
                manifestPersisted = true
                hasExistingVaultData = true
                guard isUnlocked, unlockEpoch == epochAtStart else {
                    throw VaultError.locked
                }
                cachedMasterKey = key
                replaceItems(manifestSnapshot)
            } catch {
                if !manifestPersisted {
                    await Task.detached(priority: .utility) {
                        try? FileManager.default.removeItem(at: destinationURL)
                        try? FileManager.default.removeItem(at: thumbURL)
                        try? FileManager.default.removeItem(at: blurURL)
                    }.value
                }
                throw error
            }
        }

        if let blurredImage {
            let blurKey420 = Self.blurredThumbnailCacheKey(itemID: item.id, maxDimension: Self.persistedThumbnailDimension)
            storeCachedImage(blurredImage, forKey: blurKey420, itemID: item.id)
        }

        return .saved(item)
    }

    func decryptedImageData(for item: VaultItem) throws -> Data {
        guard isUnlocked else { throw VaultError.locked }
        let fileURL = try resolvedURL(forRelativePath: item.encryptedImageRelPath)
        guard fileManager.fileExists(atPath: fileURL.path) else {
            throw VaultError.fileMissing
        }
        let encrypted = try Data(contentsOf: fileURL)
        let key = try loadOrCreateMasterKey()
        return try Self.decrypt(data: encrypted, using: key, itemID: item.id)
    }

    func decryptedImageDataAsync(for item: VaultItem) async throws -> Data {
        guard isUnlocked else { throw VaultError.locked }
        let fileURL = try resolvedURL(forRelativePath: item.encryptedImageRelPath)
        let key = try await loadOrCreateMasterKeyAsync()
        try Task.checkCancellation()
        guard isUnlocked else { throw VaultError.locked }
        let itemID = item.id
        return try await Self.runDetachedCancellable(priority: .userInitiated) {
            try Task.checkCancellation()
            guard FileManager.default.fileExists(atPath: fileURL.path) else {
                throw VaultError.fileMissing
            }
            let encrypted = try Data(contentsOf: fileURL)
            try Task.checkCancellation()
            return try Self.decrypt(data: encrypted, using: key, itemID: itemID)
        }
    }

    func estimatedPlaintextByteCountAsync(for item: VaultItem) async throws -> Int {
        guard isUnlocked else { throw VaultError.locked }
        let fileURL = try resolvedURL(forRelativePath: item.encryptedImageRelPath)
        return try await Self.runDetachedCancellable(priority: .userInitiated) {
            try Task.checkCancellation()
            guard FileManager.default.fileExists(atPath: fileURL.path) else {
                throw VaultError.fileMissing
            }
            return try Self.estimatedPlaintextByteCount(at: fileURL)
        }
    }

    func temporaryUploadFileURLAsync(for item: VaultItem) async throws -> URL {
        guard isUnlocked else { throw VaultError.locked }
        let sourceURL = try resolvedURL(forRelativePath: item.encryptedImageRelPath)
        let key = try await loadOrCreateMasterKeyAsync()
        try Task.checkCancellation()
        guard isUnlocked else { throw VaultError.locked }
        let tempURL = fileManager.temporaryDirectory
            .appendingPathComponent("keben-upload-\(UUID().uuidString).bin")
        Self.registerActiveTemporaryArtifact(tempURL)
        let itemID = item.id
        do {
            try await Self.runDetachedCancellable(priority: .userInitiated) {
                try Task.checkCancellation()
                guard FileManager.default.fileExists(atPath: sourceURL.path) else {
                    throw VaultError.fileMissing
                }
                try Self.decryptFileToFile(
                    from: sourceURL,
                    to: tempURL,
                    using: key,
                    itemID: itemID
                )
            }
        } catch {
            Self.unregisterActiveTemporaryArtifact(tempURL)
            Task.detached(priority: .utility) {
                try? FileManager.default.removeItem(at: tempURL)
            }
            throw error
        }
        if Task.isCancelled || !isUnlocked {
            let cancelled = Task.isCancelled
            Self.unregisterActiveTemporaryArtifact(tempURL)
            await Task.detached(priority: .utility) {
                try? FileManager.default.removeItem(at: tempURL)
            }.value
            throw cancelled ? CancellationError() : VaultError.locked
        }
        return tempURL
    }

    nonisolated static func estimatedPlaintextByteCount(at encryptedFileURL: URL) throws -> Int {
        let values = try encryptedFileURL.resourceValues(forKeys: [.fileSizeKey])
        guard let fileSize = values.fileSize, fileSize > 0 else {
            return 0
        }
        let handle = try FileHandle(forReadingFrom: encryptedFileURL)
        defer { try? handle.close() }
        guard let header = try handle.read(upToCount: chunkedHeaderLength) else {
            return 0
        }
        if header.count >= chunkedHeaderLength, header.prefix(chunkedBlobMagic.count) == chunkedBlobMagic {
            var cursor = header.index(header.startIndex, offsetBy: chunkedBlobMagic.count + chunkedNonceLength)
            let chunkSize = try readUInt32BigEndian(from: header, at: &cursor)
            let chunkCount = try readUInt32BigEndian(from: header, at: &cursor)
            let minChunkRecordSize = UInt64(4 + 1 + chunkedTagLength)
            let payloadRegion = UInt64(fileSize - chunkedHeaderLength)
            let maxPossibleChunks = payloadRegion / minChunkRecordSize
            guard chunkSize > 0,
                  Int(chunkSize) <= maxChunkedBlobSize,
                  chunkCount > 0,
                  UInt64(chunkCount) <= maxPossibleChunks else {
                throw VaultError.corruptedData
            }
            let perChunkOverhead = UInt64(4 + chunkedTagLength)
            let (chunksOverhead, mulOverflow) = UInt64(chunkCount).multipliedReportingOverflow(by: perChunkOverhead)
            let (totalOverhead, addOverflow) = UInt64(chunkedHeaderLength).addingReportingOverflow(chunksOverhead)
            guard !mulOverflow, !addOverflow, totalOverhead <= UInt64(fileSize) else {
                throw VaultError.corruptedData
            }
            return Int(UInt64(fileSize) - totalOverhead)
        }
        if header.count >= sealedBlobMagic.count, header.prefix(sealedBlobMagic.count) == sealedBlobMagic {
            let minSize = sealedBlobMagic.count + chunkedNonceLength + chunkedTagLength
            guard fileSize >= minSize else {
                throw VaultError.corruptedData
            }
            return fileSize - minSize
        }
        let minLegacySize = chunkedNonceLength + chunkedTagLength
        guard fileSize >= minLegacySize else {
            throw VaultError.corruptedData
        }
        return fileSize - minLegacySize
    }

    func cachedThumbnail(for itemID: UUID, maxDimension: Int) -> UIImage? {
        guard isUnlocked else { return nil }
        if let exact = thumbnailCache.object(forKey: Self.thumbnailCacheKey(itemID: itemID, maxDimension: maxDimension)) {
            return exact.image
        }
        if maxDimension < Self.persistedThumbnailDimension,
           let persisted = thumbnailCache.object(
               forKey: Self.thumbnailCacheKey(itemID: itemID, maxDimension: Self.persistedThumbnailDimension)
           ) {
            return persisted.image
        }
        if maxDimension <= Self.persistedVideoPosterDimension,
           maxDimension != Self.persistedVideoPosterDimension,
           let poster = thumbnailCache.object(
               forKey: Self.thumbnailCacheKey(itemID: itemID, maxDimension: Self.persistedVideoPosterDimension)
           ) {
            return poster.image
        }
        return nil
    }

    func cachedBlurredThumbnail(for itemID: UUID, maxDimension: Int) -> UIImage? {
        guard isUnlocked else { return nil }
        if let exact = thumbnailCache.object(forKey: Self.blurredThumbnailCacheKey(itemID: itemID, maxDimension: maxDimension)) {
            return exact.image
        }
        if maxDimension < Self.persistedThumbnailDimension,
           let persisted = thumbnailCache.object(
               forKey: Self.blurredThumbnailCacheKey(itemID: itemID, maxDimension: Self.persistedThumbnailDimension)
           ) {
            return persisted.image
        }
        return nil
    }

    private func awaitSharedImageLoad(
        _ shared: SharedImageLoad,
        forKey key: NSString,
        isBlurred: Bool
    ) async throws -> UIImage? {
        let waiterFlag = WaiterReleaseFlag()
        let releaseWaiter: @MainActor () -> Void = { [weak self] in
            guard waiterFlag.markReleased() else { return }
            shared.waiters = max(0, shared.waiters - 1)
            if shared.waiters == 0 {
                shared.task.cancel()
                guard let self else { return }
                if isBlurred {
                    if self.inFlightBlurredTasks[key] === shared {
                        self.inFlightBlurredTasks.removeValue(forKey: key)
                    }
                } else {
                    if self.inFlightThumbnailTasks[key] === shared {
                        self.inFlightThumbnailTasks.removeValue(forKey: key)
                    }
                }
            }
        }
        defer { releaseWaiter() }
        return try await withTaskCancellationHandler {
            try await shared.task.value
        } onCancel: {
            Task { @MainActor in
                releaseWaiter()
            }
        }
    }

    private func existingThumbnailOrInFlight(
        for itemID: UUID,
        maxDimension: Int,
        cacheKey: NSString,
        cacheClearImage: Bool,
        expectedEpoch: Int
    ) async throws -> (resolved: Bool, image: UIImage?) {
        if let cached = cachedThumbnail(for: itemID, maxDimension: maxDimension) {
            return (true, cached)
        }
        if let existingShared = inFlightThumbnailTasks[cacheKey] {
            existingShared.waiters += 1
            if cacheClearImage {
                existingShared.shouldCacheClear = true
            }
            let result = try await awaitSharedImageLoad(existingShared, forKey: cacheKey, isBlurred: false)
            guard !Task.isCancelled, isUnlocked, unlockEpoch == expectedEpoch, containsItem(id: itemID) else {
                return (true, nil)
            }
            if let result, cacheClearImage || existingShared.shouldCacheClear {
                storeCachedImage(result, forKey: cacheKey, itemID: itemID)
            }
            return (true, result)
        }
        if maxDimension < Self.persistedThumbnailDimension {
            let persistedKey = Self.thumbnailCacheKey(itemID: itemID, maxDimension: Self.persistedThumbnailDimension)
            if let existingPersisted = inFlightThumbnailTasks[persistedKey] {
                existingPersisted.waiters += 1
                if cacheClearImage {
                    existingPersisted.shouldCacheClear = true
                }
                let result = try await awaitSharedImageLoad(existingPersisted, forKey: persistedKey, isBlurred: false)
                guard !Task.isCancelled, isUnlocked, unlockEpoch == expectedEpoch, containsItem(id: itemID) else {
                    return (true, nil)
                }
                if let result, cacheClearImage || existingPersisted.shouldCacheClear {
                    storeCachedImage(result, forKey: persistedKey, itemID: itemID)
                }
                return (true, result)
            }
        }
        return (false, nil)
    }

    private func existingBlurredOrInFlight(
        for itemID: UUID,
        maxDimension: Int,
        blurCacheKey: NSString,
        expectedEpoch: Int
    ) async throws -> (resolved: Bool, image: UIImage?) {
        if let cached = cachedBlurredThumbnail(for: itemID, maxDimension: maxDimension) {
            return (true, cached)
        }
        if let existingShared = inFlightBlurredTasks[blurCacheKey] {
            existingShared.waiters += 1
            let result = try await awaitSharedImageLoad(existingShared, forKey: blurCacheKey, isBlurred: true)
            guard !Task.isCancelled, isUnlocked, unlockEpoch == expectedEpoch, containsItem(id: itemID) else {
                return (true, nil)
            }
            if let result {
                storeCachedImage(result, forKey: blurCacheKey, itemID: itemID)
            }
            return (true, result)
        }
        if maxDimension < Self.persistedThumbnailDimension {
            let persistedBlurKey = Self.blurredThumbnailCacheKey(
                itemID: itemID,
                maxDimension: Self.persistedThumbnailDimension
            )
            if let existingPersisted = inFlightBlurredTasks[persistedBlurKey] {
                existingPersisted.waiters += 1
                let result = try await awaitSharedImageLoad(existingPersisted, forKey: persistedBlurKey, isBlurred: true)
                guard !Task.isCancelled, isUnlocked, unlockEpoch == expectedEpoch, containsItem(id: itemID) else {
                    return (true, nil)
                }
                if let result {
                    storeCachedImage(result, forKey: persistedBlurKey, itemID: itemID)
                }
                return (true, result)
            }
        }
        return (false, nil)
    }

    func thumbnailImageAsync(
        for item: VaultItem,
        maxDimension: Int,
        cacheClearImage: Bool = true
    ) async throws -> UIImage? {
        guard isUnlocked else { throw VaultError.locked }
        let epochAtStart = unlockEpoch
        let cacheKey = Self.thumbnailCacheKey(itemID: item.id, maxDimension: maxDimension)
        let preKeyLookup = try await existingThumbnailOrInFlight(
            for: item.id,
            maxDimension: maxDimension,
            cacheKey: cacheKey,
            cacheClearImage: cacheClearImage,
            expectedEpoch: epochAtStart
        )
        if preKeyLookup.resolved {
            return preKeyLookup.image
        }

        let fileURL = try resolvedURL(forRelativePath: item.encryptedImageRelPath)
        let thumbURL = try? resolvedURL(forRelativePath: Self.thumbnailRelativePath(for: item.id))
        let key = try await loadOrCreateMasterKeyAsync()
        guard !Task.isCancelled, isUnlocked, unlockEpoch == epochAtStart, containsItem(id: item.id) else {
            return nil
        }

        let postKeyLookup = try await existingThumbnailOrInFlight(
            for: item.id,
            maxDimension: maxDimension,
            cacheKey: cacheKey,
            cacheClearImage: cacheClearImage,
            expectedEpoch: epochAtStart
        )
        if postKeyLookup.resolved {
            return postKeyLookup.image
        }

        let limiter = decodeLimiter
        let maxPersistedDimension = item.isVideo
            ? Self.persistedVideoPosterDimension
            : Self.persistedThumbnailDimension
        let usePersistedThumb = maxDimension <= maxPersistedDimension
        let itemID = item.id
        let isVideo = item.isVideo
        let filename = item.filename

        let loadTask = Task<UIImage?, Error>.detached(priority: .userInitiated) {
            try await limiter.withPermit {
                try Task.checkCancellation()
                if usePersistedThumb,
                   let thumbURL,
                   FileManager.default.fileExists(atPath: thumbURL.path) {
                    let decodedThumb: UIImage? = autoreleasepool {
                        guard let encryptedThumb = try? Data(contentsOf: thumbURL),
                              let decryptedThumb = try? Self.decrypt(data: encryptedThumb, using: key, domain: .thumbnail(itemID)) else {
                            return nil
                        }
                        return Self.downscaledThumbnail(from: decryptedThumb, maxDimension: maxDimension)
                    }
                    if let decodedThumb {
                        return decodedThumb
                    }
                }

                try Task.checkCancellation()
                guard FileManager.default.fileExists(atPath: fileURL.path) else {
                    throw VaultError.fileMissing
                }
                if isVideo {
                    let ext = Self.sanitizedVideoExtension(URL(fileURLWithPath: filename).pathExtension)
                    let tempURL = FileManager.default.temporaryDirectory
                        .appendingPathComponent("keben-vthumb-\(UUID().uuidString)")
                        .appendingPathExtension(ext)
                    Self.registerActiveTemporaryArtifact(tempURL)
                    defer {
                        Self.unregisterActiveTemporaryArtifact(tempURL)
                        try? FileManager.default.removeItem(at: tempURL)
                    }
                    try Self.decryptFileToFile(
                        from: fileURL,
                        to: tempURL,
                        using: key,
                        itemID: itemID
                    )
                    try Task.checkCancellation()
                    return await Self.videoThumbnail(fromFileAt: tempURL, maxDimension: maxDimension)
                }
                let encryptedSize = (try? fileURL.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0
                if encryptedSize > 2 * 1_048_576 {
                    let tempURL = FileManager.default.temporaryDirectory
                        .appendingPathComponent("keben-vthumb-\(UUID().uuidString).img")
                    Self.registerActiveTemporaryArtifact(tempURL)
                    defer {
                        Self.unregisterActiveTemporaryArtifact(tempURL)
                        try? FileManager.default.removeItem(at: tempURL)
                    }
                    try Self.decryptFileToFile(
                        from: fileURL,
                        to: tempURL,
                        using: key,
                        itemID: itemID
                    )
                    try Task.checkCancellation()
                    return autoreleasepool {
                        Self.downscaledThumbnail(fromFileAt: tempURL, maxDimension: maxDimension)
                    }
                }
                return try autoreleasepool {
                    let encrypted = try Data(contentsOf: fileURL)
                    try Task.checkCancellation()
                    let decrypted = try Self.decrypt(data: encrypted, using: key, itemID: itemID)
                    try Task.checkCancellation()
                    return Self.downscaledThumbnail(from: decrypted, maxDimension: maxDimension)
                }
            }
        }
        let sharedLoad = SharedImageLoad(task: loadTask, waiters: 1, shouldCacheClear: cacheClearImage)
        inFlightThumbnailTasks[cacheKey] = sharedLoad

        let decoded = try await awaitSharedImageLoad(sharedLoad, forKey: cacheKey, isBlurred: false)
        guard !Task.isCancelled, isUnlocked, unlockEpoch == epochAtStart, containsItem(id: item.id) else {
            return nil
        }
        if let decoded, cacheClearImage || sharedLoad.shouldCacheClear {
            storeCachedImage(decoded, forKey: cacheKey, itemID: item.id)
        }
        return decoded
    }

    func blurredThumbnailImageAsync(for item: VaultItem, maxDimension: Int) async throws -> UIImage? {
        guard isUnlocked else { throw VaultError.locked }
        let epochAtStart = unlockEpoch
        let blurCacheKey = Self.blurredThumbnailCacheKey(itemID: item.id, maxDimension: maxDimension)
        let preKeyLookup = try await existingBlurredOrInFlight(
            for: item.id,
            maxDimension: maxDimension,
            blurCacheKey: blurCacheKey,
            expectedEpoch: epochAtStart
        )
        if preKeyLookup.resolved {
            return preKeyLookup.image
        }

        let blurURL = try? resolvedURL(forRelativePath: Self.blurredThumbnailRelativePath(for: item.id))
        let key = try await loadOrCreateMasterKeyAsync()
        guard !Task.isCancelled, isUnlocked, unlockEpoch == epochAtStart, containsItem(id: item.id) else {
            return nil
        }

        let postKeyLookup = try await existingBlurredOrInFlight(
            for: item.id,
            maxDimension: maxDimension,
            blurCacheKey: blurCacheKey,
            expectedEpoch: epochAtStart
        )
        if postKeyLookup.resolved {
            return postKeyLookup.image
        }

        let itemID = item.id
        let blurTask = Task<UIImage?, Error> { [weak self] in
            if let blurURL {
                let persistedBlurred: UIImage? = try await Self.runDetachedCancellable(priority: .userInitiated) {
                    try Task.checkCancellation()
                    guard FileManager.default.fileExists(atPath: blurURL.path),
                          let encrypted = try? Data(contentsOf: blurURL),
                          let decrypted = try? Self.decrypt(data: encrypted, using: key, domain: .blurredThumbnail(itemID)),
                          let decoded = UIImage(data: decrypted) else {
                        return nil
                    }
                    return decoded
                }
                if let persistedBlurred {
                    return persistedBlurred
                }
            }

            try Task.checkCancellation()
            guard let self, self.isUnlocked, self.unlockEpoch == epochAtStart, self.containsItem(id: item.id) else {
                return nil
            }
            guard let baseImage = try await self.thumbnailImageAsync(
                for: item,
                maxDimension: maxDimension,
                cacheClearImage: false
            ) else {
                return nil
            }
            try Task.checkCancellation()
            return try await Self.runDetachedCancellable(priority: .userInitiated) {
                try Task.checkCancellation()
                guard let blurred = Self.makeBlurredImage(from: baseImage) else {
                    return nil
                }
                if let blurURL,
                   let blurredJPEG = blurred.jpegData(compressionQuality: 0.72),
                   let encryptedBlur = try? Self.encrypt(data: blurredJPEG, using: key, domain: .blurredThumbnail(itemID)) {
                    try? encryptedBlur.write(to: blurURL, options: [.atomic, .completeFileProtection])
                }
                return blurred
            }
        }
        let sharedBlur = SharedImageLoad(task: blurTask, waiters: 1, shouldCacheClear: false)
        inFlightBlurredTasks[blurCacheKey] = sharedBlur

        let blurred = try await awaitSharedImageLoad(sharedBlur, forKey: blurCacheKey, isBlurred: true)
        guard !Task.isCancelled, isUnlocked, unlockEpoch == epochAtStart, containsItem(id: item.id) else {
            return nil
        }
        if let blurred {
            storeCachedImage(blurred, forKey: blurCacheKey, itemID: item.id)
        }
        return blurred
    }

    nonisolated private static func thumbnailRelativePath(for itemID: UUID) -> String {
        "\(itemsSubdir)/\(itemID.uuidString).thumb.enc"
    }

    nonisolated private static func blurredThumbnailRelativePath(for itemID: UUID) -> String {
        "\(itemsSubdir)/\(itemID.uuidString).blur.enc"
    }

    private static func thumbnailCacheKey(itemID: UUID, maxDimension: Int) -> NSString {
        "\(itemID.uuidString)-\(maxDimension)" as NSString
    }

    private static func blurredThumbnailCacheKey(itemID: UUID, maxDimension: Int) -> NSString {
        "\(itemID.uuidString)-blur-\(maxDimension)" as NSString
    }

    nonisolated static func makeBlurredImage(
        from image: UIImage,
        maxDimension: Int = blurredThumbnailDimension,
        blurRadius: CGFloat = blurredThumbnailRadius
    ) -> UIImage? {
        let sourceCIImage: CIImage
        if let cgImage = image.cgImage {
            sourceCIImage = CIImage(cgImage: cgImage)
        } else if let converted = CIImage(image: image) {
            sourceCIImage = converted
        } else {
            return nil
        }

        let extent = sourceCIImage.extent
        let longestSide = max(extent.width, extent.height)
        guard longestSide > 0 else { return nil }

        let scale = min(1.0, CGFloat(maxDimension) / longestSide)
        let scaledImage = scale < 1.0
            ? sourceCIImage.transformed(by: CGAffineTransform(scaleX: scale, y: scale))
            : sourceCIImage
        let targetExtent = scaledImage.extent.integral
        guard targetExtent.width > 0, targetExtent.height > 0 else { return nil }

        let blurredOutput = scaledImage
            .clampedToExtent()
            .applyingFilter("CIGaussianBlur", parameters: [kCIInputRadiusKey: blurRadius])
            .cropped(to: targetExtent)

        guard let cgImage = sharedCIContext.createCGImage(blurredOutput, from: targetExtent) else {
            return nil
        }
        return UIImage(cgImage: cgImage)
    }

    private static func estimatedImageMemoryCost(_ image: UIImage) -> Int {
        if let cgImage = image.cgImage {
            return max(1, cgImage.bytesPerRow * cgImage.height)
        }
        return max(1, Int(image.size.width * image.size.height * image.scale * image.scale * 4))
    }

    private func storeCachedImage(_ image: UIImage, forKey key: NSString, itemID: UUID) {
        let cost = Self.estimatedImageMemoryCost(image)
        let box = CachedThumbnailBox(image: image, keyString: key as String, itemID: itemID)
        thumbnailCache.setObject(box, forKey: key, cost: cost)
        cachedKeysByItemID[itemID, default: []].insert(key)
    }

    func deleteItem(_ item: VaultItem) throws {
        guard isUnlocked else { throw VaultError.locked }
        let key = try loadOrCreateMasterKey()
        let remaining = items.filter { $0.id != item.id }
        try saveManifest(remaining, using: key)
        replaceItems(remaining)
        evictCachedMedia(for: item.id)

        if let targetURL = try? resolvedURL(forRelativePath: item.encryptedImageRelPath),
           fileManager.fileExists(atPath: targetURL.path) {
            try? fileManager.removeItem(at: targetURL)
        }
        if let thumbURL = try? resolvedURL(forRelativePath: Self.thumbnailRelativePath(for: item.id)),
           fileManager.fileExists(atPath: thumbURL.path) {
            try? fileManager.removeItem(at: thumbURL)
        }
        if let blurURL = try? resolvedURL(forRelativePath: Self.blurredThumbnailRelativePath(for: item.id)),
           fileManager.fileExists(atPath: blurURL.path) {
            try? fileManager.removeItem(at: blurURL)
        }
    }

    func deleteItemAsync(_ item: VaultItem) async throws {
        guard isUnlocked else { throw VaultError.locked }
        let epochAtStart = unlockEpoch
        let vaultRoot = rootURL
        let targetURL = try? resolvedURL(forRelativePath: item.encryptedImageRelPath)
        let thumbURL = try? resolvedURL(forRelativePath: Self.thumbnailRelativePath(for: item.id))
        let blurURL = try? resolvedURL(forRelativePath: Self.blurredThumbnailRelativePath(for: item.id))
        await acquireManifestMutationSlot()
        defer { releaseManifestMutationSlot() }
        guard isUnlocked, unlockEpoch == epochAtStart else { throw VaultError.locked }
        let key = try await loadOrCreateMasterKeyAsync()
        guard isUnlocked, unlockEpoch == epochAtStart else { throw VaultError.locked }
        let remaining = items.filter { $0.id != item.id }
        try await Self.runDetachedCancellable(priority: .userInitiated) {
            try Self.saveManifestOffMain(remaining, rootURL: vaultRoot, key: key)
            let manager = FileManager.default
            if let targetURL, manager.fileExists(atPath: targetURL.path) {
                try? manager.removeItem(at: targetURL)
            }
            if let thumbURL, manager.fileExists(atPath: thumbURL.path) {
                try? manager.removeItem(at: thumbURL)
            }
            if let blurURL, manager.fileExists(atPath: blurURL.path) {
                try? manager.removeItem(at: blurURL)
            }
        }
        guard isUnlocked, unlockEpoch == epochAtStart else { throw VaultError.locked }
        replaceItems(remaining)
        evictCachedMedia(for: item.id)
    }

    private func evictCachedMedia(for itemID: UUID) {
        let prefix = "\(itemID.uuidString)-"
        var keysToEvict = cachedKeysByItemID.removeValue(forKey: itemID) ?? []
        for activeKey in inFlightThumbnailTasks.keys where (activeKey as String).hasPrefix(prefix) {
            keysToEvict.insert(activeKey)
        }
        for activeKey in inFlightBlurredTasks.keys where (activeKey as String).hasPrefix(prefix) {
            keysToEvict.insert(activeKey)
        }
        thumbnailCache.delegate = nil
        for cacheKey in keysToEvict {
            inFlightThumbnailTasks.removeValue(forKey: cacheKey)?.task.cancel()
            inFlightBlurredTasks.removeValue(forKey: cacheKey)?.task.cancel()
            thumbnailCache.removeObject(forKey: cacheKey)
        }
        thumbnailCache.delegate = thumbnailCacheDelegate
    }

    @discardableResult
    func updateItemMetadata(
        id: UUID,
        who: String,
        platform: String,
        occurredNote: String
    ) throws -> VaultItem {
        guard isUnlocked else { throw VaultError.locked }
        guard let index = itemIndexByID[id], items.indices.contains(index) else {
            throw VaultError.fileMissing
        }
        let key = try loadOrCreateMasterKey()
        var updatedItem = items[index]
        updatedItem.who = Self.cappedUnicodeScalars(
            who.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxWhoScalars
        )
        updatedItem.platform = Self.cappedUnicodeScalars(
            platform.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxPlatformScalars
        )
        updatedItem.occurredNote = Self.cappedUnicodeScalars(
            occurredNote.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxOccurredNoteScalars
        )

        var updatedItems = items
        updatedItems[index] = updatedItem
        try saveManifest(updatedItems, using: key)
        items = updatedItems
        return updatedItem
    }

    @discardableResult
    func updateItemMetadataAsync(
        id: UUID,
        who: String,
        platform: String,
        occurredNote: String
    ) async throws -> VaultItem {
        guard isUnlocked else { throw VaultError.locked }
        let epochAtStart = unlockEpoch
        let vaultRoot = rootURL
        let cleanWho = Self.cappedUnicodeScalars(
            who.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxWhoScalars
        )
        let cleanPlatform = Self.cappedUnicodeScalars(
            platform.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxPlatformScalars
        )
        let cleanNote = Self.cappedUnicodeScalars(
            occurredNote.trimmingCharacters(in: .whitespacesAndNewlines),
            maxCount: Self.maxOccurredNoteScalars
        )
        await acquireManifestMutationSlot()
        defer { releaseManifestMutationSlot() }
        guard isUnlocked, unlockEpoch == epochAtStart else { throw VaultError.locked }
        guard let initialIndex = itemIndexByID[id], items.indices.contains(initialIndex) else {
            throw VaultError.fileMissing
        }
        let key = try await loadOrCreateMasterKeyAsync()
        guard isUnlocked, unlockEpoch == epochAtStart else { throw VaultError.locked }
        guard let index = itemIndexByID[id], items.indices.contains(index) else {
            throw VaultError.fileMissing
        }
        var updatedItem = items[index]
        updatedItem.who = cleanWho
        updatedItem.platform = cleanPlatform
        updatedItem.occurredNote = cleanNote

        var updatedItems = items
        updatedItems[index] = updatedItem
        let manifestSnapshot = updatedItems
        try await Self.runDetachedCancellable(priority: .userInitiated) {
            try Self.saveManifestOffMain(manifestSnapshot, rootURL: vaultRoot, key: key)
        }
        guard isUnlocked, unlockEpoch == epochAtStart else { throw VaultError.locked }
        items = manifestSnapshot
        return updatedItem
    }

    func temporaryVideoPlaybackURLAsync(for item: VaultItem) async throws -> URL {
        guard isUnlocked else { throw VaultError.locked }
        guard item.isVideo else { throw VaultError.emptyMedia }
        let sourceURL = try resolvedURL(forRelativePath: item.encryptedImageRelPath)
        let key = try await loadOrCreateMasterKeyAsync()
        try Task.checkCancellation()
        guard isUnlocked else { throw VaultError.locked }
        let rawExt = URL(fileURLWithPath: item.filename).pathExtension
        let ext = Self.sanitizedVideoExtension(rawExt)
        let tempURL = fileManager.temporaryDirectory
            .appendingPathComponent("keben-vplay-\(UUID().uuidString)")
            .appendingPathExtension(ext)
        Self.registerActiveTemporaryArtifact(tempURL)
        let itemID = item.id
        do {
            try await Self.runDetachedCancellable(priority: .userInitiated) {
                try Task.checkCancellation()
                guard FileManager.default.fileExists(atPath: sourceURL.path) else {
                    throw VaultError.fileMissing
                }
                try Self.decryptFileToFile(
                    from: sourceURL,
                    to: tempURL,
                    using: key,
                    itemID: itemID
                )
            }
        } catch {
            Self.unregisterActiveTemporaryArtifact(tempURL)
            Task.detached(priority: .utility) {
                try? FileManager.default.removeItem(at: tempURL)
            }
            throw error
        }
        if Task.isCancelled || !isUnlocked {
            let cancelled = Task.isCancelled
            Self.unregisterActiveTemporaryArtifact(tempURL)
            await Task.detached(priority: .utility) {
                try? FileManager.default.removeItem(at: tempURL)
            }.value
            throw cancelled ? CancellationError() : VaultError.locked
        }
        return tempURL
    }

    func exportPackagePDFAsync(items selectedItems: [VaultItem]) async throws -> URL {
        guard isUnlocked else { throw VaultError.locked }
        guard !selectedItems.isEmpty else { throw VaultError.nothingToExport }

        let key = try await loadOrCreateMasterKeyAsync()
        try Task.checkCancellation()
        guard isUnlocked else { throw VaultError.locked }
        let vaultRoot = rootURL
        let tempDir = fileManager.temporaryDirectory
        await Task.detached(priority: .utility) {
            Self.performCleanupTemporaryFiles(
                in: tempDir,
                olderThan: 0,
                includeMediaTemps: false,
                includeActive: false
            )
        }.value
        try Task.checkCancellation()
        guard isUnlocked else { throw VaultError.locked }
        let exportDate = Date()
        let uniqueSuffix = String(UUID().uuidString.prefix(8)).lowercased()
        let filename = "KeBen-BangChung-\(VaultFormattingAndCodec.shared.formatSlug(exportDate))-\(uniqueSuffix).pdf"
        let outURL = tempDir.appendingPathComponent(filename)
        Self.registerActiveTemporaryArtifact(outURL)

        do {
            try await Self.writePackagePDFAsync(
                to: outURL,
                items: selectedItems,
                exportDate: exportDate,
                rootURL: vaultRoot,
                masterKey: key
            )
        } catch {
            Self.unregisterActiveTemporaryArtifact(outURL)
            Task.detached(priority: .utility) {
                try? FileManager.default.removeItem(at: outURL)
            }
            throw error
        }
        if Task.isCancelled || !isUnlocked {
            let cancelled = Task.isCancelled
            Self.unregisterActiveTemporaryArtifact(outURL)
            await Task.detached(priority: .utility) {
                try? FileManager.default.removeItem(at: outURL)
            }.value
            throw cancelled ? CancellationError() : VaultError.locked
        }
        return outURL
    }

    func exportPackagePDFFileForUploadAsync(items selectedItems: [VaultItem]) async throws -> ExportedPDFUploadPackage {
        guard isUnlocked else { throw VaultError.locked }
        guard !selectedItems.isEmpty else { throw VaultError.nothingToExport }

        let key = try await loadOrCreateMasterKeyAsync()
        try Task.checkCancellation()
        guard isUnlocked else { throw VaultError.locked }
        let vaultRoot = rootURL
        let tempDir = fileManager.temporaryDirectory
        let exportDate = Date()
        let uniqueSuffix = String(UUID().uuidString.prefix(8)).lowercased()
        let filename = "KeBen-BangChung-\(VaultFormattingAndCodec.shared.formatSlug(exportDate))-\(uniqueSuffix).pdf"
        let outURL = tempDir.appendingPathComponent(".\(filename)")
        Self.registerActiveTemporaryArtifact(outURL)

        do {
            try await Self.writePackagePDFAsync(
                to: outURL,
                items: selectedItems,
                exportDate: exportDate,
                rootURL: vaultRoot,
                masterKey: key
            )
            try Task.checkCancellation()
            guard isUnlocked else { throw VaultError.locked }
            let digestResult = try await Self.runDetachedCancellable(priority: .userInitiated) {
                try Task.checkCancellation()
                return try Self.sha256Hex(forFileAt: outURL)
            }
            try Task.checkCancellation()
            guard isUnlocked else { throw VaultError.locked }
            return ExportedPDFUploadPackage(
                fileURL: outURL,
                byteCount: digestResult.byteCount,
                sha256: digestResult.sha256Hex,
                filename: filename
            )
        } catch {
            Self.unregisterActiveTemporaryArtifact(outURL)
            Task.detached(priority: .utility) {
                try? FileManager.default.removeItem(at: outURL)
            }
            throw error
        }
    }

    func exportPackagePDFDataAsync(items selectedItems: [VaultItem]) async throws -> (data: Data, sha256: String, filename: String) {
        let package = try await exportPackagePDFFileForUploadAsync(items: selectedItems)
        defer {
            Self.unregisterActiveTemporaryArtifact(package.fileURL)
            Task.detached(priority: .utility) {
                try? FileManager.default.removeItem(at: package.fileURL)
            }
        }
        let pdfData = try await Self.runDetachedCancellable(priority: .userInitiated) {
            try Task.checkCancellation()
            return try Data(contentsOf: package.fileURL)
        }
        try Task.checkCancellation()
        guard isUnlocked else { throw VaultError.locked }
        return (pdfData, package.sha256, package.filename)
    }

    nonisolated private static func preparedPDFJPEGData(
        from source: CGImageSource,
        rawData: Data?,
        mimeType: String,
        maxDimension: Int = 1200
    ) -> Data? {
        let primaryIndex = CGImageSourceGetPrimaryImageIndex(source)
        let isJPEGSource = mimeType.lowercased() == "image/jpeg" ||
            (CGImageSourceGetType(source) as String?) == UTType.jpeg.identifier
        if isJPEGSource,
           let rawData,
           rawData.count <= 1_500_000,
           let properties = CGImageSourceCopyPropertiesAtIndex(source, primaryIndex, nil) as? [CFString: Any] {
            let width = (properties[kCGImagePropertyPixelWidth] as? NSNumber)?.intValue ?? 0
            let height = (properties[kCGImagePropertyPixelHeight] as? NSNumber)?.intValue ?? 0
            let orientation = (properties[kCGImagePropertyOrientation] as? NSNumber)?.intValue ?? 1
            if orientation == 1 && width > 0 && height > 0 && max(width, height) <= maxDimension {
                return rawData
            }
        }
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: false,
            kCGImageSourceThumbnailMaxPixelSize: maxDimension
        ]
        guard let thumbnail = CGImageSourceCreateThumbnailAtIndex(source, primaryIndex, options as CFDictionary) else {
            return nil
        }
        return UIImage(cgImage: thumbnail).jpegData(compressionQuality: 0.78)
    }

    nonisolated private static func preparedPDFJPEGData(
        from imageData: Data,
        mimeType: String,
        maxDimension: Int = 1200
    ) -> Data? {
        guard let source = CGImageSourceCreateWithData(imageData as CFData, nil) else { return nil }
        return preparedPDFJPEGData(
            from: source,
            rawData: imageData,
            mimeType: mimeType,
            maxDimension: maxDimension
        )
    }

    nonisolated private static func preparedPDFJPEGData(
        fromFileAt fileURL: URL,
        mimeType: String,
        maxDimension: Int = 1200
    ) -> Data? {
        guard let source = CGImageSourceCreateWithURL(fileURL as CFURL, nil) else { return nil }
        return preparedPDFJPEGData(
            from: source,
            rawData: nil,
            mimeType: mimeType,
            maxDimension: maxDimension
        )
    }

    nonisolated private static func collectFallbackVideoPosterURLs(
        items selectedItems: [VaultItem],
        rootURL: URL,
        masterKey: SymmetricKey
    ) async -> [UUID: URL] {
        var posterURLs: [UUID: URL] = [:]
        for item in selectedItems where item.isVideo {
            if Task.isCancelled {
                break
            }
            if let thumbURL = try? resolvedURL(forRelativePath: thumbnailRelativePath(for: item.id), rootURL: rootURL),
               FileManager.default.fileExists(atPath: thumbURL.path) {
                continue
            }
            guard let sourceURL = try? resolvedURL(forRelativePath: item.encryptedImageRelPath, rootURL: rootURL),
                  FileManager.default.fileExists(atPath: sourceURL.path) else {
                continue
            }
            let ext = sanitizedVideoExtension(URL(fileURLWithPath: item.filename).pathExtension)
            let tempURL = FileManager.default.temporaryDirectory
                .appendingPathComponent("keben-vthumb-\(UUID().uuidString)")
                .appendingPathExtension(ext)
            registerActiveTemporaryArtifact(tempURL)
            defer {
                unregisterActiveTemporaryArtifact(tempURL)
                try? FileManager.default.removeItem(at: tempURL)
            }
            do {
                try decryptFileToFile(from: sourceURL, to: tempURL, using: masterKey, itemID: item.id)
                if let thumb = await videoThumbnail(fromFileAt: tempURL, maxDimension: persistedVideoPosterDimension),
                   let jpegData = thumb.jpegData(compressionQuality: 0.78) {
                    let posterURL = FileManager.default.temporaryDirectory
                        .appendingPathComponent("keben-vthumb-\(UUID().uuidString).jpg")
                    registerActiveTemporaryArtifact(posterURL)
                    do {
                        try jpegData.write(to: posterURL, options: [.atomic, .completeFileProtection])
                        posterURLs[item.id] = posterURL
                    } catch {
                        unregisterActiveTemporaryArtifact(posterURL)
                        try? FileManager.default.removeItem(at: posterURL)
                    }
                }
            } catch {
                continue
            }
        }
        return posterURLs
    }

    nonisolated private static func cleanupFallbackPosterURLs(_ posterURLs: [UUID: URL]) {
        for posterURL in posterURLs.values {
            unregisterActiveTemporaryArtifact(posterURL)
            try? FileManager.default.removeItem(at: posterURL)
        }
    }

    nonisolated private static func loadLazyPDFImageData(
        for item: VaultItem,
        rootURL: URL,
        masterKey: SymmetricKey,
        fallbackVideoPosterURLs: [UUID: URL]
    ) -> Data? {
        if item.isVideo {
            if let thumbURL = try? resolvedURL(forRelativePath: thumbnailRelativePath(for: item.id), rootURL: rootURL),
               FileManager.default.fileExists(atPath: thumbURL.path),
               let encryptedThumb = try? Data(contentsOf: thumbURL),
               let decryptedThumb = try? decrypt(data: encryptedThumb, using: masterKey, domain: .thumbnail(item.id)),
               let persistedJPEG = preparedPDFJPEGData(
                   from: decryptedThumb,
                   mimeType: "image/jpeg",
                   maxDimension: persistedVideoPosterDimension
               ) {
                return persistedJPEG
            }
            if let posterURL = fallbackVideoPosterURLs[item.id] {
                return try? Data(contentsOf: posterURL)
            }
            return nil
        }

        guard let fileURL = try? resolvedURL(forRelativePath: item.encryptedImageRelPath, rootURL: rootURL) else {
            return nil
        }
        let fileSize = (try? fileURL.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0
        if fileSize > 2 * 1_048_576 {
            let tempImageURL = FileManager.default.temporaryDirectory
                .appendingPathComponent("keben-pdfimg-\(UUID().uuidString).tmp")
            registerActiveTemporaryArtifact(tempImageURL)
            defer {
                unregisterActiveTemporaryArtifact(tempImageURL)
                try? FileManager.default.removeItem(at: tempImageURL)
            }
            do {
                try decryptFileToFile(from: fileURL, to: tempImageURL, using: masterKey, itemID: item.id)
                return preparedPDFJPEGData(fromFileAt: tempImageURL, mimeType: item.mimeType, maxDimension: 1200)
            } catch {
                return nil
            }
        }
        return autoreleasepool {
            guard let imageData = try? decryptItemData(item: item, rootURL: rootURL, masterKey: masterKey) else {
                return nil
            }
            return preparedPDFJPEGData(from: imageData, mimeType: item.mimeType, maxDimension: 1200)
        }
    }

    nonisolated private static func writePackagePDFAsync(
        to outURL: URL,
        items selectedItems: [VaultItem],
        exportDate: Date,
        rootURL: URL,
        masterKey: SymmetricKey
    ) async throws {
        let fallbackVideoPosterURLs = await collectFallbackVideoPosterURLs(
            items: selectedItems,
            rootURL: rootURL,
            masterKey: masterKey
        )
        defer {
            cleanupFallbackPosterURLs(fallbackVideoPosterURLs)
        }
        try Task.checkCancellation()
        try await runDetachedCancellable(priority: .userInitiated) {
            try Task.checkCancellation()
            let manager = FileManager.default
            let stagingDir = outURL
                .deletingLastPathComponent()
                .appendingPathComponent(".KeBen-BangChung-staging-\(UUID().uuidString)", isDirectory: true)
            try manager.createDirectory(
                at: stagingDir,
                withIntermediateDirectories: true,
                attributes: [.protectionKey: FileProtectionType.complete]
            )
            let stagingURL = stagingDir.appendingPathComponent(outURL.lastPathComponent)
            registerActiveTemporaryArtifact(stagingDir)
            registerActiveTemporaryArtifact(stagingURL)
            defer {
                unregisterActiveTemporaryArtifact(stagingURL)
                unregisterActiveTemporaryArtifact(stagingDir)
                try? manager.removeItem(at: stagingDir)
            }
            guard manager.createFile(
                atPath: stagingURL.path,
                contents: nil,
                attributes: [.protectionKey: FileProtectionType.complete]
            ) else {
                throw CocoaError(.fileWriteUnknown)
            }
            let pageBounds = CGRect(x: 0, y: 0, width: 595.2, height: 841.8)
            let renderer = UIGraphicsPDFRenderer(bounds: pageBounds)
            var wasCancelled = false
            try renderer.writePDF(to: stagingURL) { ctx in
                wasCancelled = drawPackagePDF(
                    context: ctx,
                    pageBounds: pageBounds,
                    items: selectedItems,
                    exportDate: exportDate,
                    rootURL: rootURL,
                    masterKey: masterKey,
                    fallbackVideoPosterURLs: fallbackVideoPosterURLs
                )
            }
            if wasCancelled || Task.isCancelled {
                throw CancellationError()
            }
            try? manager.setAttributes([.protectionKey: FileProtectionType.complete], ofItemAtPath: stagingURL.path)
            if manager.fileExists(atPath: outURL.path) {
                _ = try manager.replaceItemAt(outURL, withItemAt: stagingURL)
            } else {
                try manager.moveItem(at: stagingURL, to: outURL)
            }
            try? manager.setAttributes([.protectionKey: FileProtectionType.complete], ofItemAtPath: outURL.path)
        }
    }

    nonisolated private static func decryptItemData(
        item: VaultItem,
        rootURL: URL,
        masterKey: SymmetricKey
    ) throws -> Data {
        let fileURL = try resolvedURL(forRelativePath: item.encryptedImageRelPath, rootURL: rootURL)
        let encrypted = try Data(contentsOf: fileURL)
        return try decrypt(data: encrypted, using: masterKey, itemID: item.id)
    }

    @discardableResult
    nonisolated private static func drawPackagePDF(
        context ctx: UIGraphicsPDFRendererContext,
        pageBounds: CGRect,
        items selectedItems: [VaultItem],
        exportDate: Date,
        rootURL: URL,
        masterKey: SymmetricKey,
        fallbackVideoPosterURLs: [UUID: URL]
    ) -> Bool {
        let margin: CGFloat = 40
        let contentWidth = pageBounds.width - margin * 2
        let bottomLimit = pageBounds.height - margin

        let titleColor = UIColor(red: 0.08, green: 0.08, blue: 0.10, alpha: 1)
        let bodyColor = UIColor(red: 0.15, green: 0.16, blue: 0.18, alpha: 1)
        let secondaryColor = UIColor(red: 0.36, green: 0.38, blue: 0.42, alpha: 1)
        let dividerColor = UIColor(red: 0.82, green: 0.83, blue: 0.86, alpha: 1)

        var cursorY: CGFloat = margin

        func startNewPage() {
            ctx.beginPage()
            cursorY = margin
        }

        func ensureSpace(_ needed: CGFloat) {
            if cursorY + needed > bottomLimit {
                startNewPage()
            }
        }

        @discardableResult
        func drawText(
            _ text: String,
            font: UIFont,
            color: UIColor = bodyColor,
            spacingAfter: CGFloat = 6
        ) -> CGFloat {
            let paragraph = NSMutableParagraphStyle()
            paragraph.lineBreakMode = .byWordWrapping
            paragraph.lineSpacing = 2
            let attrs: [NSAttributedString.Key: Any] = [
                .font: font,
                .foregroundColor: color,
                .paragraphStyle: paragraph
            ]
            let bounding = (text as NSString).boundingRect(
                with: CGSize(width: contentWidth, height: .greatestFiniteMagnitude),
                options: [.usesLineFragmentOrigin, .usesFontLeading],
                attributes: attrs,
                context: nil
            )
            let height = ceil(bounding.height)
            ensureSpace(height + spacingAfter)
            (text as NSString).draw(
                in: CGRect(x: margin, y: cursorY, width: contentWidth, height: height),
                withAttributes: attrs
            )
            cursorY += height + spacingAfter
            return height
        }

        func drawDivider(spacingAfter: CGFloat = 12) {
            ensureSpace(spacingAfter + 2)
            let cg = ctx.cgContext
            cg.saveGState()
            cg.setStrokeColor(dividerColor.cgColor)
            cg.setLineWidth(0.75)
            cg.move(to: CGPoint(x: margin, y: cursorY))
            cg.addLine(to: CGPoint(x: margin + contentWidth, y: cursorY))
            cg.strokePath()
            cg.restoreGState()
            cursorY += spacingAfter
        }

        startNewPage()

        let titleFont = AppTheme.fixedUIFont(size: 20, weight: .bold)
        let sectionFont = AppTheme.fixedUIFont(size: 14, weight: .semibold)
        let bodyFont = AppTheme.fixedUIFont(size: 11.5, weight: .regular)
        let boldBodyFont = AppTheme.fixedUIFont(size: 11.5, weight: .semibold)
        let hashFont = AppTheme.fixedUIFont(size: 9.5, weight: .regular)

        let codec = VaultFormattingAndCodec.shared
        drawText("GÓI BẰNG CHỨNG KỀ BÊN", font: titleFont, color: titleColor, spacingAfter: 4)
        drawText(
            "Thời điểm xuất: \(codec.formatPDFDate(exportDate)) (\(codec.formatISODate(exportDate)))",
            font: bodyFont,
            color: secondaryColor,
            spacingAfter: 2
        )
        drawText(
            "Số lượng mục: \(selectedItems.count) · Mã băm SHA-256 dùng để đối chiếu tính toàn vẹn của tệp gốc.",
            font: bodyFont,
            color: secondaryColor,
            spacingAfter: 12
        )
        drawDivider(spacingAfter: 14)

        drawText("DANH SÁCH MÃ BĂM SHA-256", font: sectionFont, color: titleColor, spacingAfter: 8)
        for (index, item) in selectedItems.enumerated() {
            if Task.isCancelled {
                return true
            }
            let summaryLine = "\(index + 1). \(item.filename) · \(codec.formatPDFDate(item.createdAt))"
            drawText(summaryLine, font: boldBodyFont, color: titleColor, spacingAfter: 2)
            drawText("SHA-256: \(item.sha256Hash)", font: hashFont, color: secondaryColor, spacingAfter: 8)
        }

        drawDivider(spacingAfter: 14)
        drawText("CHI TIẾT BẰNG CHỨNG", font: sectionFont, color: titleColor, spacingAfter: 10)

        for (index, item) in selectedItems.enumerated() {
            if Task.isCancelled {
                return true
            }
            autoreleasepool {
                ensureSpace(120)
                drawText("Mục #\(index + 1): \(item.filename)", font: sectionFont, color: titleColor, spacingAfter: 4)
                drawText("Thời gian lưu: \(codec.formatPDFDate(item.createdAt))", font: bodyFont, color: secondaryColor, spacingAfter: 2)
                drawText("Định dạng: \(item.mimeType)", font: bodyFont, color: secondaryColor, spacingAfter: 2)
                if !item.who.isEmpty {
                    drawText("Đối tượng liên quan: \(item.who)", font: bodyFont, color: bodyColor, spacingAfter: 2)
                }
                if !item.platform.isEmpty {
                    drawText("Nền tảng: \(item.platform)", font: bodyFont, color: bodyColor, spacingAfter: 2)
                }
                if !item.occurredNote.isEmpty {
                    drawText("Ghi chú diễn biến: \(item.occurredNote)", font: bodyFont, color: bodyColor, spacingAfter: 4)
                }
                drawText("SHA-256: \(item.sha256Hash)", font: hashFont, color: secondaryColor, spacingAfter: 8)

                if item.isVideo {
                    drawText(
                        "Tệp video (\(item.mimeType)) · Đối chiếu toàn vẹn qua mã băm SHA-256.",
                        font: bodyFont,
                        color: secondaryColor,
                        spacingAfter: 6
                    )
                    if let thumbData = loadLazyPDFImageData(
                        for: item,
                        rootURL: rootURL,
                        masterKey: masterKey,
                        fallbackVideoPosterURLs: fallbackVideoPosterURLs
                    ),
                       let thumb = UIImage(data: thumbData),
                       thumb.size.width > 0,
                       thumb.size.height > 0 {
                        let maxImageHeight: CGFloat = 240
                        let aspect = thumb.size.height / thumb.size.width
                        var targetWidth = min(contentWidth, 380)
                        var targetHeight = targetWidth * aspect
                        if targetHeight > maxImageHeight {
                            targetHeight = maxImageHeight
                            targetWidth = targetHeight / aspect
                        }
                        ensureSpace(targetHeight + 14)
                        let imageRect = CGRect(x: margin, y: cursorY, width: targetWidth, height: targetHeight)
                        thumb.draw(in: imageRect)
                        cursorY += targetHeight + 12
                    }
                } else if let jpegData = loadLazyPDFImageData(
                    for: item,
                    rootURL: rootURL,
                    masterKey: masterKey,
                    fallbackVideoPosterURLs: fallbackVideoPosterURLs
                ),
                          let image = UIImage(data: jpegData),
                          image.size.width > 0,
                          image.size.height > 0 {
                    let maxImageHeight: CGFloat = 280
                    let aspect = image.size.height / image.size.width
                    var targetWidth = min(contentWidth, 420)
                    var targetHeight = targetWidth * aspect
                    if targetHeight > maxImageHeight {
                        targetHeight = maxImageHeight
                        targetWidth = targetHeight / aspect
                    }
                    ensureSpace(targetHeight + 14)
                    let imageRect = CGRect(x: margin, y: cursorY, width: targetWidth, height: targetHeight)
                    image.draw(in: imageRect)
                    cursorY += targetHeight + 12
                }

                if index < selectedItems.count - 1 {
                    drawDivider(spacingAfter: 14)
                }
            }
        }
        return false
    }

    nonisolated static func sha256Hex(for data: Data) -> String {
        let digest = SHA256.hash(data: data)
        return digest.map { String(format: "%02x", $0) }.joined()
    }

    nonisolated static func sha256Hex(forFileAt url: URL, chunkSize: Int = 256 * 1024) throws -> (sha256Hex: String, byteCount: Int) {
        let handle = try FileHandle(forReadingFrom: url)
        defer { try? handle.close() }
        var hasher = SHA256()
        var totalBytes = 0
        while true {
            let chunk = try autoreleasepool { () -> Data? in
                let data = try handle.read(upToCount: chunkSize)
                return data
            }
            guard let chunk, !chunk.isEmpty else { break }
            totalBytes += chunk.count
            hasher.update(data: chunk)
        }
        let digest = hasher.finalize()
        let hex = digest.map { String(format: "%02x", $0) }.joined()
        return (hex, totalBytes)
    }

    nonisolated static func downscaledThumbnail(from data: Data, maxDimension: Int = 640) -> UIImage? {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil) else { return nil }
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: maxDimension
        ]
        let index = CGImageSourceGetPrimaryImageIndex(source)
        guard let thumbnail = CGImageSourceCreateThumbnailAtIndex(source, index, options as CFDictionary) else {
            return nil
        }
        return UIImage(cgImage: thumbnail)
    }

    nonisolated static func downscaledThumbnail(fromFileAt url: URL, maxDimension: Int = 640) -> UIImage? {
        guard let source = CGImageSourceCreateWithURL(url as CFURL, nil) else { return nil }
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: maxDimension
        ]
        let index = CGImageSourceGetPrimaryImageIndex(source)
        guard let thumbnail = CGImageSourceCreateThumbnailAtIndex(source, index, options as CFDictionary) else {
            return nil
        }
        return UIImage(cgImage: thumbnail)
    }

    nonisolated static func videoThumbnail(fromFileAt url: URL, maxDimension: Int = 640) async -> UIImage? {
        let asset = AVURLAsset(url: url)
        let generator = AVAssetImageGenerator(asset: asset)
        generator.appliesPreferredTrackTransform = true
        generator.maximumSize = CGSize(width: maxDimension, height: maxDimension)
        guard let result = try? await generator.image(at: .zero) else {
            return nil
        }
        return UIImage(cgImage: result.image)
    }

    nonisolated static func videoThumbnail(fromData data: Data, fileExtension: String, maxDimension: Int = 640) async -> UIImage? {
        let ext = sanitizedVideoExtension(fileExtension)
        let tempURL = FileManager.default.temporaryDirectory
            .appendingPathComponent("keben-vthumb-\(UUID().uuidString)")
            .appendingPathExtension(ext)
        registerActiveTemporaryArtifact(tempURL)
        defer {
            unregisterActiveTemporaryArtifact(tempURL)
            try? FileManager.default.removeItem(at: tempURL)
        }
        do {
            try data.write(to: tempURL, options: [.atomic, .completeFileProtection])
        } catch {
            return nil
        }
        return await videoThumbnail(fromFileAt: tempURL, maxDimension: maxDimension)
    }

    nonisolated static func cappedUnicodeScalars(_ text: String, maxCount: Int) -> String {
        guard maxCount > 0 else { return "" }
        guard text.utf8.count > maxCount else { return text }
        let scalars = text.unicodeScalars
        guard scalars.count > maxCount else { return text }
        return String(scalars.prefix(maxCount))
    }

    private func completeUnlock() throws {
        try ensureVaultDirectories()
        let key: SymmetricKey
        do {
            key = try loadOrCreateMasterKey()
        } catch VaultError.masterKeyMissing {
            verifiedMissingMasterKeyRecoveryEpoch = unlockEpoch
            isMasterKeyMissingRecoveryAvailable = true
            throw VaultError.masterKeyMissing
        }
        let loaded = try loadManifest(using: key)
        replaceItems(loaded.sorted { $0.createdAt > $1.createdAt })
        hasExistingVaultData = hasExistingProtectedVaultData()
        verifiedMissingMasterKeyRecoveryEpoch = nil
        isMasterKeyMissingRecoveryAvailable = false
        isUnlocked = true
    }

    private func completeUnlockAsync(expectedEpoch: Int? = nil) async throws {
        let epochAtStart = expectedEpoch ?? unlockEpoch
        await acquireManifestMutationSlot()
        defer { releaseManifestMutationSlot() }
        guard unlockEpoch == epochAtStart else {
            throw VaultError.locked
        }
        let key: SymmetricKey
        do {
            key = try await loadOrCreateMasterKeyAsync()
        } catch VaultError.masterKeyMissing {
            if unlockEpoch == epochAtStart {
                verifiedMissingMasterKeyRecoveryEpoch = epochAtStart
                isMasterKeyMissingRecoveryAvailable = true
            }
            throw VaultError.masterKeyMissing
        }
        guard unlockEpoch == epochAtStart else {
            throw VaultError.locked
        }
        let vaultRoot = rootURL
        let unlockResult: (items: [VaultItem], hasExistingData: Bool) = try await Self.runDetachedCancellable(priority: .userInitiated) {
            try Self.ensureVaultDirectoriesOffMain(at: vaultRoot)
            let loaded = try Self.loadManifestOffMain(rootURL: vaultRoot, key: key)
            Self.pruneOrphanedItemFilesOffMain(at: vaultRoot, referencedItems: loaded)
            let sorted = loaded.sorted { $0.createdAt > $1.createdAt }
            let existingData = Self.hasExistingProtectedVaultData(at: vaultRoot)
            return (sorted, existingData)
        }
        guard unlockEpoch == epochAtStart else {
            throw VaultError.locked
        }
        cachedMasterKey = key
        replaceItems(unlockResult.items)
        hasExistingVaultData = unlockResult.hasExistingData
        verifiedMissingMasterKeyRecoveryEpoch = nil
        isMasterKeyMissingRecoveryAvailable = false
        isUnlocked = true
    }

    func resetOrphanedVaultAfterMissingMasterKeyAsync() async throws {
        guard isMasterKeyMissingRecoveryAvailable,
              verifiedMissingMasterKeyRecoveryEpoch == unlockEpoch else {
            throw VaultError.locked
        }
        let epochAtStart = unlockEpoch
        await acquireManifestMutationSlot()
        defer { releaseManifestMutationSlot() }
        guard isMasterKeyMissingRecoveryAvailable,
              verifiedMissingMasterKeyRecoveryEpoch == epochAtStart,
              unlockEpoch == epochAtStart else {
            throw VaultError.locked
        }
        let keychainBacking = keychain
        let service = Self.keychainService
        let account = masterKeyAccount
        let vaultRoot = rootURL
        let freshKey: SymmetricKey = try await Self.runDetachedCancellable(priority: .userInitiated) {
            if try keychainBacking.loadItem(service: service, account: account) != nil {
                throw VaultError.locked
            }
            let manager = FileManager.default
            if manager.fileExists(atPath: vaultRoot.path) {
                try manager.removeItem(at: vaultRoot)
            }
            try Self.ensureVaultDirectoriesOffMain(at: vaultRoot, using: manager)
            return try Self.loadOrCreateMasterKeyOffMain(
                cached: nil,
                keychain: keychainBacking,
                service: service,
                account: account,
                rootURL: vaultRoot,
                fileManager: manager
            )
        }
        guard unlockEpoch == epochAtStart else {
            throw VaultError.locked
        }
        cachedMasterKey = freshKey
        replaceItems([])
        clearThumbnailCache()
        hasExistingVaultData = false
        verifiedMissingMasterKeyRecoveryEpoch = nil
        isMasterKeyMissingRecoveryAvailable = false
        isUnlocked = true
    }

    nonisolated private static func pruneOrphanedItemFilesOffMain(
        at rootURL: URL,
        referencedItems: [VaultItem],
        using manager: FileManager = .default
    ) {
        let itemsDir = rootURL.appendingPathComponent(Self.itemsSubdir, isDirectory: true)
        guard let entries = try? manager.contentsOfDirectory(atPath: itemsDir.path) else {
            return
        }
        let manifestExists = manager.fileExists(atPath: rootURL.appendingPathComponent(Self.manifestFilename).path)
        var referencedFilenames: Set<String> = []
        if manifestExists {
            referencedFilenames.reserveCapacity(referencedItems.count * 3)
            for item in referencedItems {
                let itemIDString = item.id.uuidString
                referencedFilenames.insert("\(itemIDString).enc")
                referencedFilenames.insert("\(itemIDString).thumb.enc")
                referencedFilenames.insert("\(itemIDString).blur.enc")
                let relFilename = URL(fileURLWithPath: item.encryptedImageRelPath).lastPathComponent
                if !relFilename.isEmpty {
                    referencedFilenames.insert(relFilename)
                }
            }
        }
        for filename in entries {
            let fileURL = itemsDir.appendingPathComponent(filename)
            if filename.hasPrefix(".") && filename.lowercased().hasSuffix(".tmp") {
                try? manager.removeItem(at: fileURL)
                continue
            }
            if manifestExists,
               !filename.hasPrefix("."),
               filename.lowercased().hasSuffix(".enc"),
               !referencedFilenames.contains(filename) {
                try? manager.removeItem(at: fileURL)
            }
        }
    }

    private func ensureVaultDirectories() throws {
        try Self.ensureVaultDirectoriesOffMain(at: rootURL, using: fileManager)
    }

    nonisolated private static func ensureVaultDirectoriesOffMain(
        at rootURL: URL,
        using manager: FileManager = .default
    ) throws {
        let dirAttributes: [FileAttributeKey: Any] = [
            .protectionKey: FileProtectionType.complete
        ]
        var isDirectory: ObjCBool = false
        if !manager.fileExists(atPath: rootURL.path, isDirectory: &isDirectory) {
            try manager.createDirectory(
                at: rootURL,
                withIntermediateDirectories: true,
                attributes: dirAttributes
            )
        }
        try? manager.setAttributes(dirAttributes, ofItemAtPath: rootURL.path)

        var backupValues = URLResourceValues()
        backupValues.isExcludedFromBackup = true
        var mutableRoot = rootURL
        try? mutableRoot.setResourceValues(backupValues)

        let parentURL = rootURL.deletingLastPathComponent()
        if parentURL.lastPathComponent == "KeBenVault",
           manager.fileExists(atPath: parentURL.path) {
            try? manager.setAttributes(dirAttributes, ofItemAtPath: parentURL.path)
            var mutableParent = parentURL
            try? mutableParent.setResourceValues(backupValues)
        }

        let itemsDir = rootURL.appendingPathComponent(Self.itemsSubdir, isDirectory: true)
        if !manager.fileExists(atPath: itemsDir.path) {
            try manager.createDirectory(
                at: itemsDir,
                withIntermediateDirectories: true,
                attributes: dirAttributes
            )
        }
        try? manager.setAttributes(dirAttributes, ofItemAtPath: itemsDir.path)
        var mutableItemsDir = itemsDir
        try? mutableItemsDir.setResourceValues(backupValues)
    }

    private func resolvedURL(forRelativePath relPath: String) throws -> URL {
        try Self.resolvedURL(forRelativePath: relPath, rootURL: rootURL)
    }

    nonisolated private static func resolvedURL(forRelativePath relPath: String, rootURL: URL) throws -> URL {
        let clean = relPath.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty, !clean.hasPrefix("/"), !clean.contains("..") else {
            throw VaultError.invalidPath
        }
        let resolved = rootURL.appendingPathComponent(clean).standardizedFileURL
        let basePath = rootURL.standardizedFileURL.path
        guard resolved.path.hasPrefix(basePath + "/") else {
            throw VaultError.invalidPath
        }
        return resolved
    }

    private func loadManifest(using key: SymmetricKey) throws -> [VaultItem] {
        try Self.loadManifestOffMain(rootURL: rootURL, key: key, using: fileManager)
    }

    nonisolated private static func loadManifestOffMain(
        rootURL: URL,
        key: SymmetricKey,
        using manager: FileManager = .default
    ) throws -> [VaultItem] {
        let manifestURL = rootURL.appendingPathComponent(Self.manifestFilename)
        guard manager.fileExists(atPath: manifestURL.path) else {
            return []
        }
        let encrypted = try Data(contentsOf: manifestURL)
        let plaintext = try Self.decrypt(data: encrypted, using: key, domain: .manifest)
        guard let decoded = try? VaultFormattingAndCodec.shared.decodeISO([VaultItem].self, from: plaintext) else {
            throw VaultError.corruptedData
        }
        return decoded
    }

    private func saveManifest(_ manifestItems: [VaultItem], using key: SymmetricKey) throws {
        try Self.saveManifestOffMain(manifestItems, rootURL: rootURL, key: key)
    }

    nonisolated private static func saveManifestOffMain(
        _ manifestItems: [VaultItem],
        rootURL: URL,
        key: SymmetricKey
    ) throws {
        let plaintext = try VaultFormattingAndCodec.shared.encodeISO(manifestItems)
        let encrypted = try Self.encrypt(data: plaintext, using: key, domain: .manifest)
        let manifestURL = rootURL.appendingPathComponent(Self.manifestFilename)
        try encrypted.write(to: manifestURL, options: [.atomic, .completeFileProtection])
    }

    private func loadOrCreateMasterKey() throws -> SymmetricKey {
        let key = try Self.loadOrCreateMasterKeyOffMain(
            cached: cachedMasterKey,
            keychain: keychain,
            service: Self.keychainService,
            account: masterKeyAccount,
            rootURL: rootURL,
            fileManager: fileManager
        )
        cachedMasterKey = key
        return key
    }

    private func loadOrCreateMasterKeyAsync() async throws -> SymmetricKey {
        try Task.checkCancellation()
        if let cachedMasterKey {
            return cachedMasterKey
        }
        let epochAtStart = unlockEpoch
        let shared: SharedMasterKeyLoad
        if let existing = inFlightMasterKeyLoad {
            existing.waiters += 1
            shared = existing
        } else {
            let keychainBacking = keychain
            let keyAccount = masterKeyAccount
            let targetRootURL = rootURL
            let loadTask = Task<SymmetricKey, Error>.detached(priority: .userInitiated) {
                try Task.checkCancellation()
                return try Self.loadOrCreateMasterKeyOffMain(
                    cached: nil,
                    keychain: keychainBacking,
                    service: Self.keychainService,
                    account: keyAccount,
                    rootURL: targetRootURL
                )
            }
            let created = SharedMasterKeyLoad(task: loadTask, waiters: 1)
            inFlightMasterKeyLoad = created
            shared = created
        }

        let waiterFlag = WaiterReleaseFlag()
        let releaseWaiter: @MainActor () -> Void = { [weak self] in
            guard waiterFlag.markReleased() else { return }
            shared.waiters = max(0, shared.waiters - 1)
            if shared.waiters == 0 {
                shared.task.cancel()
                if let self, self.inFlightMasterKeyLoad === shared {
                    self.inFlightMasterKeyLoad = nil
                }
            }
        }
        defer { releaseWaiter() }

        let key: SymmetricKey
        do {
            key = try await withTaskCancellationHandler {
                try await shared.task.value
            } onCancel: {
                Task { @MainActor in
                    releaseWaiter()
                }
            }
        } catch {
            if inFlightMasterKeyLoad === shared {
                inFlightMasterKeyLoad = nil
            }
            throw error
        }
        if inFlightMasterKeyLoad === shared {
            inFlightMasterKeyLoad = nil
        }
        try Task.checkCancellation()
        if isUnlocked && unlockEpoch == epochAtStart {
            cachedMasterKey = key
        }
        return key
    }

    nonisolated private static func loadOrCreateMasterKeyOffMain(
        cached: SymmetricKey?,
        keychain: any VaultKeychainBacking,
        service: String,
        account: String,
        rootURL: URL,
        fileManager: FileManager = .default
    ) throws -> SymmetricKey {
        if let cached {
            return cached
        }
        if let existing = try keychain.loadItem(service: service, account: account) {
            guard existing.count == 32 else { throw VaultError.corruptedData }
            return SymmetricKey(data: existing)
        }
        if hasExistingProtectedVaultData(at: rootURL, using: fileManager) {
            throw VaultError.masterKeyMissing
        }
        let freshKey = SymmetricKey(size: .bits256)
        let raw = freshKey.withUnsafeBytes { Data($0) }
        let inserted = try keychain.addItemIfAbsent(data: raw, service: service, account: account)
        if inserted {
            return freshKey
        }
        guard let winning = try keychain.loadItem(service: service, account: account),
              winning.count == 32 else {
            throw VaultError.corruptedData
        }
        return SymmetricKey(data: winning)
    }

    private func cleanupTemporaryFiles(
        olderThan age: TimeInterval,
        includeMediaTemps: Bool,
        includeActive: Bool = false,
        includeActiveVideoPlayback: Bool = false
    ) {
        let directory = fileManager.temporaryDirectory
        let previousCleanup = cleanupTask
        cleanupTask = Task.detached(priority: .utility) {
            await previousCleanup?.value
            Self.performCleanupTemporaryFiles(
                in: directory,
                olderThan: age,
                includeMediaTemps: includeMediaTemps,
                includeActive: includeActive,
                includeActiveVideoPlayback: includeActiveVideoPlayback
            )
        }
    }

    nonisolated private static func performCleanupTemporaryFiles(
        in directory: URL,
        olderThan age: TimeInterval,
        includeMediaTemps: Bool,
        includeActive: Bool = true,
        includeActiveVideoPlayback: Bool = true
    ) {
        let manager = FileManager.default
        guard let files = try? manager.contentsOfDirectory(
            at: directory,
            includingPropertiesForKeys: [.creationDateKey, .contentModificationDateKey]
        ) else {
            return
        }
        let cutoff = Date().addingTimeInterval(-age)
        for file in files {
            let name = file.lastPathComponent
            let isExportedPDF = (name.hasPrefix("KeBen-BangChung-") && file.pathExtension == "pdf")
                || name.hasPrefix(".KeBen-BangChung-")
            let isVideoPlaybackTemp = includeMediaTemps && (
                name.hasPrefix("keben-vplay-")
                    || name.hasPrefix(".keben-vplay-")
            )
            let isMediaTemp = includeMediaTemps && (
                name.hasPrefix("keben-vthumb-")
                    || name.hasPrefix(".keben-vthumb-")
                    || name.hasPrefix("keben-picked-")
                    || name.hasPrefix("keben-pdfimg-")
                    || name.hasPrefix(".keben-pdfimg-")
                    || name.hasPrefix("keben-upload-")
                    || name.hasPrefix(".keben-upload-")
            )
            guard isExportedPDF || isVideoPlaybackTemp || isMediaTemp else { continue }

            let canDeleteActive = includeActive || (includeActiveVideoPlayback && isVideoPlaybackTemp)
            if !canDeleteActive && ActiveTemporaryArtifactRegistry.shared.contains(file) {
                continue
            }

            if age > 0 && !isVideoPlaybackTemp {
                let values = try? file.resourceValues(forKeys: [.creationDateKey, .contentModificationDateKey])
                let timestamp = values?.creationDate ?? values?.contentModificationDate
                if let timestamp, timestamp > cutoff {
                    continue
                }
            }
            try? manager.removeItem(at: file)
            if canDeleteActive {
                ActiveTemporaryArtifactRegistry.shared.unregister(file)
            }
        }
    }

    nonisolated static let chunkedBlobMagic = Data([0x4B, 0x42, 0x56, 0x32])
    nonisolated static let sealedBlobMagic = Data([0x4B, 0x42, 0x56, 0x33])
    nonisolated static let defaultChunkedBlobSize = 1_048_576
    nonisolated private static let maxChunkedBlobSize = 4 * 1_048_576
    nonisolated private static let chunkedNonceLength = 12
    nonisolated private static let chunkedTagLength = 16
    nonisolated private static let chunkedHeaderLength = 24
    nonisolated private static let chunkedChunkCountOffset = 20

    nonisolated static func encrypt(data: Data, using key: SymmetricKey) throws -> Data {
        let sealed = try AES.GCM.seal(data, using: key)
        guard let combined = sealed.combined else {
            throw VaultError.corruptedData
        }
        return combined
    }

    nonisolated static func encrypt(
        data: Data,
        using key: SymmetricKey,
        domain: VaultBlobDomain
    ) throws -> Data {
        let sealed = try AES.GCM.seal(data, using: key, authenticating: domain.associatedData)
        guard let combined = sealed.combined else {
            throw VaultError.corruptedData
        }
        var output = Data(capacity: sealedBlobMagic.count + combined.count)
        output.append(sealedBlobMagic)
        output.append(combined)
        return output
    }

    nonisolated private static func decryptV1(data: Data, using key: SymmetricKey) throws -> Data {
        do {
            let box = try AES.GCM.SealedBox(combined: data)
            return try AES.GCM.open(box, using: key)
        } catch {
            throw VaultError.corruptedData
        }
    }

    nonisolated private static func decryptDomainSealed(
        data: Data,
        using key: SymmetricKey,
        domain: VaultBlobDomain
    ) throws -> Data {
        guard data.count > sealedBlobMagic.count,
              data.prefix(sealedBlobMagic.count) == sealedBlobMagic else {
            throw VaultError.corruptedData
        }
        do {
            let payload = data.dropFirst(sealedBlobMagic.count)
            let box = try AES.GCM.SealedBox(combined: payload)
            return try AES.GCM.open(box, using: key, authenticating: domain.associatedData)
        } catch {
            throw VaultError.corruptedData
        }
    }

    nonisolated static func decrypt(
        data: Data,
        using key: SymmetricKey,
        domain: VaultBlobDomain
    ) throws -> Data {
        if case .item(let itemID) = domain,
           data.count >= chunkedHeaderLength,
           data.prefix(chunkedBlobMagic.count) == chunkedBlobMagic {
            do {
                return try decryptChunked(data: data, using: key, itemID: itemID)
            } catch is CancellationError {
                throw CancellationError()
            } catch {
                if let legacyPlaintext = try? decryptV1(data: data, using: key) {
                    return legacyPlaintext
                }
                throw VaultError.corruptedData
            }
        }
        if data.count > sealedBlobMagic.count,
           data.prefix(sealedBlobMagic.count) == sealedBlobMagic {
            do {
                return try decryptDomainSealed(data: data, using: key, domain: domain)
            } catch {
                if let legacyPlaintext = try? decryptV1(data: data, using: key) {
                    return legacyPlaintext
                }
                throw VaultError.corruptedData
            }
        }
        return try decryptV1(data: data, using: key)
    }

    nonisolated static func decrypt(data: Data, using key: SymmetricKey, itemID: UUID? = nil) throws -> Data {
        if let itemID {
            return try decrypt(data: data, using: key, domain: .item(itemID))
        }
        return try decryptV1(data: data, using: key)
    }

    nonisolated private static func chunkNonce(baseNonce: Data, chunkIndex: UInt32) throws -> AES.GCM.Nonce {
        guard baseNonce.count == chunkedNonceLength else {
            throw VaultError.corruptedData
        }
        var nonceBytes = [UInt8](baseNonce)
        nonceBytes[8] ^= UInt8((chunkIndex >> 24) & 0xFF)
        nonceBytes[9] ^= UInt8((chunkIndex >> 16) & 0xFF)
        nonceBytes[10] ^= UInt8((chunkIndex >> 8) & 0xFF)
        nonceBytes[11] ^= UInt8(chunkIndex & 0xFF)
        return try AES.GCM.Nonce(data: nonceBytes)
    }

    nonisolated private static func chunkAAD(
        itemID: UUID,
        chunkSize: UInt32,
        chunkIndex: UInt32,
        isFinal: Bool
    ) -> Data {
        var aad = Data()
        aad.reserveCapacity(chunkedBlobMagic.count + 16 + 4 + 4 + 1)
        aad.append(chunkedBlobMagic)
        withUnsafeBytes(of: itemID.uuid) { uuidBytes in
            aad.append(contentsOf: uuidBytes)
        }
        withUnsafeBytes(of: chunkSize.bigEndian) { sizeBytes in
            aad.append(contentsOf: sizeBytes)
        }
        withUnsafeBytes(of: chunkIndex.bigEndian) { indexBytes in
            aad.append(contentsOf: indexBytes)
        }
        aad.append(isFinal ? 1 : 0)
        return aad
    }

    nonisolated private static func readUInt32BigEndian(from data: Data, at cursor: inout Data.Index) throws -> UInt32 {
        guard data.distance(from: cursor, to: data.endIndex) >= 4 else {
            throw VaultError.corruptedData
        }
        let byte0 = UInt32(data[cursor])
        let byte1 = UInt32(data[data.index(cursor, offsetBy: 1)])
        let byte2 = UInt32(data[data.index(cursor, offsetBy: 2)])
        let byte3 = UInt32(data[data.index(cursor, offsetBy: 3)])
        cursor = data.index(cursor, offsetBy: 4)
        return (byte0 << 24) | (byte1 << 16) | (byte2 << 8) | byte3
    }

    nonisolated private static func readExact(from handle: FileHandle, count: Int) throws -> Data? {
        guard count > 0 else { return Data() }
        var collected = Data()
        collected.reserveCapacity(count)
        while collected.count < count {
            let remaining = count - collected.count
            guard let piece = try handle.read(upToCount: remaining), !piece.isEmpty else {
                return nil
            }
            collected.append(piece)
        }
        return collected
    }

    nonisolated static func encryptDataChunked(
        _ data: Data,
        using key: SymmetricKey,
        itemID: UUID,
        chunkSize: Int = defaultChunkedBlobSize
    ) throws -> Data {
        guard !data.isEmpty else { throw VaultError.emptyMedia }
        guard chunkSize > 0, chunkSize <= maxChunkedBlobSize else {
            throw VaultError.corruptedData
        }
        let totalChunksInt = (data.count + chunkSize - 1) / chunkSize
        guard totalChunksInt <= Int(UInt32.max) else {
            throw VaultError.corruptedData
        }
        let chunkCount = UInt32(totalChunksInt)
        let chunkSizeU32 = UInt32(chunkSize)
        let baseNonce = Data(AES.GCM.Nonce())

        var output = Data()
        output.reserveCapacity(chunkedHeaderLength + data.count + totalChunksInt * (4 + chunkedTagLength))
        output.append(chunkedBlobMagic)
        output.append(baseNonce)
        withUnsafeBytes(of: chunkSizeU32.bigEndian) { output.append(contentsOf: $0) }
        withUnsafeBytes(of: chunkCount.bigEndian) { output.append(contentsOf: $0) }

        var offset = 0
        for indexInt in 0..<totalChunksInt {
            let chunkIndex = UInt32(indexInt)
            let isFinal = (indexInt == totalChunksInt - 1)
            let sliceStart = data.index(data.startIndex, offsetBy: offset)
            let remaining = data.count - offset
            let currentLength = min(chunkSize, remaining)
            let sliceEnd = data.index(sliceStart, offsetBy: currentLength)
            offset += currentLength

            let nonce = try chunkNonce(baseNonce: baseNonce, chunkIndex: chunkIndex)
            let aad = chunkAAD(
                itemID: itemID,
                chunkSize: chunkSizeU32,
                chunkIndex: chunkIndex,
                isFinal: isFinal
            )
            let sealed = try AES.GCM.seal(
                data[sliceStart..<sliceEnd],
                using: key,
                nonce: nonce,
                authenticating: aad
            )
            withUnsafeBytes(of: UInt32(sealed.ciphertext.count).bigEndian) { output.append(contentsOf: $0) }
            output.append(sealed.ciphertext)
            output.append(sealed.tag)
        }
        return output
    }

    nonisolated static func encryptDataChunked(
        _ data: Data,
        to destinationURL: URL,
        using key: SymmetricKey,
        itemID: UUID,
        chunkSize: Int = defaultChunkedBlobSize
    ) throws {
        guard !data.isEmpty else { throw VaultError.emptyMedia }
        guard chunkSize > 0, chunkSize <= maxChunkedBlobSize else {
            throw VaultError.corruptedData
        }
        let totalChunksInt = (data.count + chunkSize - 1) / chunkSize
        guard totalChunksInt <= Int(UInt32.max) else {
            throw VaultError.corruptedData
        }
        let chunkCount = UInt32(totalChunksInt)
        let chunkSizeU32 = UInt32(chunkSize)
        let baseNonce = Data(AES.GCM.Nonce())

        let manager = FileManager.default
        let stagingURL = destinationURL
            .deletingLastPathComponent()
            .appendingPathComponent(".\(destinationURL.lastPathComponent).\(UUID().uuidString).tmp")
        registerActiveTemporaryArtifact(stagingURL)
        defer { unregisterActiveTemporaryArtifact(stagingURL) }
        guard manager.createFile(
            atPath: stagingURL.path,
            contents: nil,
            attributes: [.protectionKey: FileProtectionType.complete]
        ) else {
            throw CocoaError(.fileWriteUnknown)
        }

        do {
            let destinationHandle = try FileHandle(forWritingTo: stagingURL)
            var isDestinationClosed = false
            defer {
                if !isDestinationClosed {
                    try? destinationHandle.close()
                }
            }

            var header = Data()
            header.reserveCapacity(chunkedHeaderLength)
            header.append(chunkedBlobMagic)
            header.append(baseNonce)
            withUnsafeBytes(of: chunkSizeU32.bigEndian) { header.append(contentsOf: $0) }
            withUnsafeBytes(of: chunkCount.bigEndian) { header.append(contentsOf: $0) }
            try destinationHandle.write(contentsOf: header)

            var offset = 0
            for indexInt in 0..<totalChunksInt {
                try Task.checkCancellation()
                let chunkIndex = UInt32(indexInt)
                let isFinal = (indexInt == totalChunksInt - 1)
                let sliceStart = data.index(data.startIndex, offsetBy: offset)
                let remaining = data.count - offset
                let currentLength = min(chunkSize, remaining)
                let sliceEnd = data.index(sliceStart, offsetBy: currentLength)
                offset += currentLength

                try autoreleasepool {
                    let nonce = try chunkNonce(baseNonce: baseNonce, chunkIndex: chunkIndex)
                    let aad = chunkAAD(
                        itemID: itemID,
                        chunkSize: chunkSizeU32,
                        chunkIndex: chunkIndex,
                        isFinal: isFinal
                    )
                    let sealed = try AES.GCM.seal(
                        data[sliceStart..<sliceEnd],
                        using: key,
                        nonce: nonce,
                        authenticating: aad
                    )
                    var lengthData = Data(capacity: 4)
                    withUnsafeBytes(of: UInt32(sealed.ciphertext.count).bigEndian) { lengthData.append(contentsOf: $0) }
                    try destinationHandle.write(contentsOf: lengthData)
                    try destinationHandle.write(contentsOf: sealed.ciphertext)
                    try destinationHandle.write(contentsOf: sealed.tag)
                }
            }

            try destinationHandle.synchronize()
            try destinationHandle.close()
            isDestinationClosed = true

            if manager.fileExists(atPath: destinationURL.path) {
                _ = try manager.replaceItemAt(destinationURL, withItemAt: stagingURL)
            } else {
                try manager.moveItem(at: stagingURL, to: destinationURL)
            }
            try? manager.setAttributes([.protectionKey: FileProtectionType.complete], ofItemAtPath: destinationURL.path)
        } catch {
            try? manager.removeItem(at: stagingURL)
            throw error
        }
    }

    nonisolated static func encryptFileChunked(
        from sourceURL: URL,
        to destinationURL: URL,
        using key: SymmetricKey,
        itemID: UUID,
        chunkSize: Int = defaultChunkedBlobSize
    ) throws {
        guard chunkSize > 0, chunkSize <= maxChunkedBlobSize else {
            throw VaultError.corruptedData
        }
        let manager = FileManager.default
        let sourceHandle = try FileHandle(forReadingFrom: sourceURL)
        defer { try? sourceHandle.close() }

        let stagingURL = destinationURL
            .deletingLastPathComponent()
            .appendingPathComponent(".\(destinationURL.lastPathComponent).\(UUID().uuidString).tmp")
        registerActiveTemporaryArtifact(stagingURL)
        defer { unregisterActiveTemporaryArtifact(stagingURL) }
        guard manager.createFile(
            atPath: stagingURL.path,
            contents: nil,
            attributes: [.protectionKey: FileProtectionType.complete]
        ) else {
            throw CocoaError(.fileWriteUnknown)
        }

        do {
            let destinationHandle = try FileHandle(forWritingTo: stagingURL)
            var isDestinationClosed = false
            defer {
                if !isDestinationClosed {
                    try? destinationHandle.close()
                }
            }

            let baseNonce = Data(AES.GCM.Nonce())
            let chunkSizeU32 = UInt32(chunkSize)
            var header = Data()
            header.reserveCapacity(chunkedHeaderLength)
            header.append(chunkedBlobMagic)
            header.append(baseNonce)
            withUnsafeBytes(of: chunkSizeU32.bigEndian) { header.append(contentsOf: $0) }
            withUnsafeBytes(of: UInt32(0).bigEndian) { header.append(contentsOf: $0) }
            try destinationHandle.write(contentsOf: header)

            var pendingByte: Data?
            var totalChunks: UInt32 = 0

            while true {
                try Task.checkCancellation()
                let readResult: (chunk: Data, nextByte: Data?) = try autoreleasepool {
                    var buffer = Data()
                    if let carry = pendingByte {
                        buffer.append(carry)
                    }
                    while buffer.count < chunkSize + 1 {
                        let remaining = (chunkSize + 1) - buffer.count
                        guard let piece = try sourceHandle.read(upToCount: remaining), !piece.isEmpty else {
                            break
                        }
                        buffer.append(piece)
                    }
                    if buffer.count > chunkSize {
                        return (Data(buffer.prefix(chunkSize)), Data(buffer.dropFirst(chunkSize)))
                    }
                    return (buffer, nil)
                }

                if readResult.chunk.isEmpty {
                    break
                }

                guard totalChunks < UInt32.max else {
                    throw VaultError.corruptedData
                }
                let chunkIndex = totalChunks
                pendingByte = readResult.nextByte
                let isFinal = pendingByte == nil

                try autoreleasepool {
                    let nonce = try chunkNonce(baseNonce: baseNonce, chunkIndex: chunkIndex)
                    let aad = chunkAAD(
                        itemID: itemID,
                        chunkSize: chunkSizeU32,
                        chunkIndex: chunkIndex,
                        isFinal: isFinal
                    )
                    let sealed = try AES.GCM.seal(
                        readResult.chunk,
                        using: key,
                        nonce: nonce,
                        authenticating: aad
                    )
                    var lengthData = Data(capacity: 4)
                    withUnsafeBytes(of: UInt32(sealed.ciphertext.count).bigEndian) { lengthData.append(contentsOf: $0) }
                    try destinationHandle.write(contentsOf: lengthData)
                    try destinationHandle.write(contentsOf: sealed.ciphertext)
                    try destinationHandle.write(contentsOf: sealed.tag)
                }

                totalChunks += 1
                if isFinal {
                    break
                }
            }

            guard totalChunks > 0 else {
                throw VaultError.emptyMedia
            }

            try destinationHandle.seek(toOffset: UInt64(chunkedChunkCountOffset))
            var countData = Data(capacity: 4)
            withUnsafeBytes(of: totalChunks.bigEndian) { countData.append(contentsOf: $0) }
            try destinationHandle.write(contentsOf: countData)
            try destinationHandle.synchronize()
            try destinationHandle.close()
            isDestinationClosed = true

            if manager.fileExists(atPath: destinationURL.path) {
                _ = try manager.replaceItemAt(destinationURL, withItemAt: stagingURL)
            } else {
                try manager.moveItem(at: stagingURL, to: destinationURL)
            }
            try? manager.setAttributes([.protectionKey: FileProtectionType.complete], ofItemAtPath: destinationURL.path)
        } catch {
            try? manager.removeItem(at: stagingURL)
            throw error
        }
    }

    nonisolated private static func decryptChunked(
        data: Data,
        using key: SymmetricKey,
        itemID: UUID
    ) throws -> Data {
        guard data.count >= chunkedHeaderLength else {
            throw VaultError.corruptedData
        }
        var cursor = data.startIndex
        let magicEnd = data.index(cursor, offsetBy: chunkedBlobMagic.count)
        guard data[cursor..<magicEnd] == chunkedBlobMagic else {
            throw VaultError.corruptedData
        }
        cursor = magicEnd

        let baseNonceEnd = data.index(cursor, offsetBy: chunkedNonceLength)
        let baseNonce = Data(data[cursor..<baseNonceEnd])
        cursor = baseNonceEnd

        let chunkSize = try readUInt32BigEndian(from: data, at: &cursor)
        let chunkCount = try readUInt32BigEndian(from: data, at: &cursor)
        let minChunkRecordSize = 4 + 1 + chunkedTagLength
        let maxPossibleChunks = (data.count - chunkedHeaderLength) / minChunkRecordSize
        guard chunkSize > 0,
              Int(chunkSize) <= maxChunkedBlobSize,
              chunkCount > 0,
              UInt64(chunkCount) <= UInt64(maxPossibleChunks) else {
            throw VaultError.corruptedData
        }

        var plaintext = Data()
        let estimatedOverhead = chunkedHeaderLength + Int(chunkCount) * (4 + chunkedTagLength)
        if data.count > estimatedOverhead {
            plaintext.reserveCapacity(data.count - estimatedOverhead)
        }

        for chunkIndex in 0..<chunkCount {
            try Task.checkCancellation()
            let ciphertextLength = try readUInt32BigEndian(from: data, at: &cursor)
            guard ciphertextLength > 0, ciphertextLength <= chunkSize else {
                throw VaultError.corruptedData
            }
            let needed = Int(ciphertextLength) + chunkedTagLength
            guard data.distance(from: cursor, to: data.endIndex) >= needed else {
                throw VaultError.corruptedData
            }
            let ciphertextEnd = data.index(cursor, offsetBy: Int(ciphertextLength))
            let ciphertext = data[cursor..<ciphertextEnd]
            let tagEnd = data.index(ciphertextEnd, offsetBy: chunkedTagLength)
            let tag = data[ciphertextEnd..<tagEnd]
            cursor = tagEnd

            let isFinal = (chunkIndex == chunkCount - 1)
            let nonce = try chunkNonce(baseNonce: baseNonce, chunkIndex: chunkIndex)
            let aad = chunkAAD(
                itemID: itemID,
                chunkSize: chunkSize,
                chunkIndex: chunkIndex,
                isFinal: isFinal
            )
            do {
                let box = try AES.GCM.SealedBox(nonce: nonce, ciphertext: ciphertext, tag: tag)
                let decryptedChunk = try AES.GCM.open(box, using: key, authenticating: aad)
                plaintext.append(decryptedChunk)
            } catch {
                throw VaultError.corruptedData
            }
        }

        guard cursor == data.endIndex else {
            throw VaultError.corruptedData
        }
        return plaintext
    }

    nonisolated static func decryptFileToFile(
        from sourceURL: URL,
        to destinationURL: URL,
        using key: SymmetricKey,
        itemID: UUID,
        synchronizeDestination: Bool = false
    ) throws {
        let manager = FileManager.default
        let sourceHandle = try FileHandle(forReadingFrom: sourceURL)
        var isSourceClosed = false
        defer {
            if !isSourceClosed {
                try? sourceHandle.close()
            }
        }

        guard let prefix = try readExact(from: sourceHandle, count: chunkedBlobMagic.count) else {
            throw VaultError.corruptedData
        }

        if prefix != chunkedBlobMagic {
            try sourceHandle.close()
            isSourceClosed = true
            let encrypted = try Data(contentsOf: sourceURL)
            try Task.checkCancellation()
            let plaintext = try decrypt(data: encrypted, using: key, domain: .item(itemID))
            try Task.checkCancellation()
            try plaintext.write(to: destinationURL, options: [.atomic, .completeFileProtection])
            return
        }

        guard let headerRemainder = try readExact(
            from: sourceHandle,
            count: chunkedHeaderLength - chunkedBlobMagic.count
        ) else {
            throw VaultError.corruptedData
        }

        var headerCursor = headerRemainder.startIndex
        let baseNonceEnd = headerRemainder.index(headerCursor, offsetBy: chunkedNonceLength)
        let baseNonce = Data(headerRemainder[headerCursor..<baseNonceEnd])
        headerCursor = baseNonceEnd
        let chunkSize = try readUInt32BigEndian(from: headerRemainder, at: &headerCursor)
        let chunkCount = try readUInt32BigEndian(from: headerRemainder, at: &headerCursor)

        let fileSize = (try? sourceURL.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0
        let minChunkRecordSize = UInt64(4 + 1 + chunkedTagLength)
        let maxPossibleChunks = fileSize >= chunkedHeaderLength
            ? UInt64(fileSize - chunkedHeaderLength) / minChunkRecordSize
            : 0
        guard chunkSize > 0,
              Int(chunkSize) <= maxChunkedBlobSize,
              chunkCount > 0,
              UInt64(chunkCount) <= maxPossibleChunks else {
            throw VaultError.corruptedData
        }

        let stagingURL = destinationURL
            .deletingLastPathComponent()
            .appendingPathComponent(".\(destinationURL.lastPathComponent).\(UUID().uuidString).tmp")
        registerActiveTemporaryArtifact(stagingURL)
        defer { unregisterActiveTemporaryArtifact(stagingURL) }
        guard manager.createFile(
            atPath: stagingURL.path,
            contents: nil,
            attributes: [.protectionKey: FileProtectionType.complete]
        ) else {
            throw CocoaError(.fileWriteUnknown)
        }

        do {
            let destinationHandle = try FileHandle(forWritingTo: stagingURL)
            var isDestinationClosed = false
            defer {
                if !isDestinationClosed {
                    try? destinationHandle.close()
                }
            }

            for chunkIndex in 0..<chunkCount {
                try Task.checkCancellation()
                try autoreleasepool {
                    guard let lengthBytes = try readExact(from: sourceHandle, count: 4) else {
                        throw VaultError.corruptedData
                    }
                    var lengthCursor = lengthBytes.startIndex
                    let ciphertextLength = try readUInt32BigEndian(from: lengthBytes, at: &lengthCursor)
                    guard ciphertextLength > 0, ciphertextLength <= chunkSize else {
                        throw VaultError.corruptedData
                    }
                    guard let ciphertext = try readExact(from: sourceHandle, count: Int(ciphertextLength)),
                          let tag = try readExact(from: sourceHandle, count: chunkedTagLength) else {
                        throw VaultError.corruptedData
                    }
                    let isFinal = (chunkIndex == chunkCount - 1)
                    let nonce = try chunkNonce(baseNonce: baseNonce, chunkIndex: chunkIndex)
                    let aad = chunkAAD(
                        itemID: itemID,
                        chunkSize: chunkSize,
                        chunkIndex: chunkIndex,
                        isFinal: isFinal
                    )
                    let decryptedChunk: Data
                    do {
                        let box = try AES.GCM.SealedBox(nonce: nonce, ciphertext: ciphertext, tag: tag)
                        decryptedChunk = try AES.GCM.open(box, using: key, authenticating: aad)
                    } catch {
                        throw VaultError.corruptedData
                    }
                    try destinationHandle.write(contentsOf: decryptedChunk)
                }
            }

            if let trailing = try sourceHandle.read(upToCount: 1), !trailing.isEmpty {
                throw VaultError.corruptedData
            }

            if synchronizeDestination {
                try destinationHandle.synchronize()
            }
            try destinationHandle.close()
            isDestinationClosed = true

            if manager.fileExists(atPath: destinationURL.path) {
                _ = try manager.replaceItemAt(destinationURL, withItemAt: stagingURL)
            } else {
                try manager.moveItem(at: stagingURL, to: destinationURL)
            }
            try? manager.setAttributes([.protectionKey: FileProtectionType.complete], ofItemAtPath: destinationURL.path)
        } catch {
            try? manager.removeItem(at: stagingURL)
            throw error
        }
    }

    private func loadPINRecord(account: String? = nil) throws -> StoredPINRecord? {
        let targetAccount = account ?? pinAccount
        guard let data = try keychain.loadItem(service: Self.keychainService, account: targetAccount) else { return nil }
        return try SharedJSONCodec.decodeOnMainActor(StoredPINRecord.self, from: data)
    }

    private static func randomBytes(count: Int) throws -> Data {
        var bytes = Data(count: count)
        let status = bytes.withUnsafeMutableBytes { rawBuffer in
            guard let base = rawBuffer.baseAddress else { return errSecParam }
            return SecRandomCopyBytes(kSecRandomDefault, count, base)
        }
        guard status == errSecSuccess else {
            throw VaultError.keychainFailure(status)
        }
        return bytes
    }

    nonisolated private static func verifyPINRecord(
        _ record: StoredPINRecord,
        against cleanPIN: String
    ) throws -> (matched: Bool, needsUpgrade: Bool) {
        guard record.digest.count == pbkdf2DigestLength else {
            throw VaultError.corruptedData
        }
        switch record.algorithm {
        case .pbkdf2SHA256:
            let candidate = try derivePBKDF2SHA256(
                pin: cleanPIN,
                salt: record.salt,
                iterations: record.iterations
            )
            let matched = constantTimeEqual(candidate, record.digest)
            return (matched, matched && record.iterations < pinHashIterations)
        case .legacySHA256Loop, nil:
            guard !record.salt.isEmpty,
                  record.iterations >= 1,
                  record.iterations <= maxPBKDF2Iterations else {
                throw VaultError.corruptedData
            }
            let candidate = deriveLegacySHA256Loop(
                pin: cleanPIN,
                salt: record.salt,
                iterations: record.iterations
            )
            let matched = constantTimeEqual(candidate, record.digest)
            return (matched, matched)
        }
    }

    nonisolated static func derivePBKDF2SHA256(pin: String, salt: Data, iterations: Int) throws -> Data {
        guard salt.count >= minPBKDF2SaltLength,
              iterations >= minPBKDF2Iterations,
              iterations <= maxPBKDF2Iterations,
              let iterationCount = UInt32(exactly: iterations) else {
            throw VaultError.corruptedData
        }
        let passwordData = Data(pin.utf8)
        var derived = Data(count: pbkdf2DigestLength)
        let status: Int32 = derived.withUnsafeMutableBytes { derivedBytes in
            salt.withUnsafeBytes { saltBytes in
                passwordData.withUnsafeBytes { passwordBytes in
                    let passwordPointer = passwordBytes.bindMemory(to: Int8.self).baseAddress
                    let saltPointer = saltBytes.bindMemory(to: UInt8.self).baseAddress
                    let outputPointer = derivedBytes.bindMemory(to: UInt8.self).baseAddress
                    guard let saltPointer, let outputPointer else { return Int32(kCCParamError) }
                    return CCKeyDerivationPBKDF(
                        CCPBKDFAlgorithm(kCCPBKDF2),
                        passwordPointer,
                        passwordData.count,
                        saltPointer,
                        salt.count,
                        CCPseudoRandomAlgorithm(kCCPRFHmacAlgSHA256),
                        iterationCount,
                        outputPointer,
                        pbkdf2DigestLength
                    )
                }
            }
        }
        guard status == kCCSuccess else {
            throw VaultError.corruptedData
        }
        return derived
    }

    nonisolated static func deriveLegacySHA256Loop(pin: String, salt: Data, iterations: Int) -> Data {
        var current = Data(SHA256.hash(data: salt + Data(pin.utf8)))
        if iterations > 1 {
            for _ in 1..<iterations {
                var input = Data()
                input.reserveCapacity(salt.count + current.count)
                input.append(salt)
                input.append(current)
                current = Data(SHA256.hash(data: input))
            }
        }
        return current
    }

    nonisolated private static func constantTimeEqual(_ lhs: Data, _ rhs: Data) -> Bool {
        guard lhs.count == rhs.count else { return false }
        var diff: UInt8 = 0
        for (leftByte, rightByte) in zip(lhs, rhs) {
            diff |= leftByte ^ rightByte
        }
        return diff == 0
    }

    private static func buildSensitiveMetadataNote(
        who: String,
        platform: String,
        occurredNote: String
    ) -> String {
        var parts = ["[Cảnh báo: tệp nhạy cảm dưới 18 tuổi, không lưu tệp gốc]"]
        if !platform.isEmpty { parts.append("Nền tảng: \(platform)") }
        if !who.isEmpty { parts.append("Liên quan: \(who)") }
        if !occurredNote.isEmpty { parts.append("Ghi chú: \(occurredNote)") }
        let joined = parts.joined(separator: " | ")
        return cappedUnicodeScalars(joined, maxCount: maxMetadataNoteScalars)
    }

    nonisolated static func sanitizedVideoExtension(_ raw: String) -> String {
        let normalized = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard allowedVideoExtensions.contains(normalized) else {
            return "mp4"
        }
        return normalized
    }

    private static func sanitizedFilename(_ raw: String, fallbackID: UUID, mimeType: String) -> String {
        let withoutControls = String(
            raw.unicodeScalars.filter { !CharacterSet.controlCharacters.contains($0) }
        )
        let cleaned = withoutControls
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "\\", with: "_")
            .replacingOccurrences(of: "..", with: "_")
            .trimmingCharacters(in: CharacterSet(charactersIn: "."))
        if !cleaned.isEmpty {
            return String(cleaned.prefix(80))
        }
        let ext: String
        switch mimeType.lowercased() {
        case "image/png": ext = "png"
        case "image/heic": ext = "heic"
        case "video/mp4": ext = "mp4"
        case "video/quicktime": ext = "mov"
        case "video/x-m4v": ext = "m4v"
        default: ext = mimeType.lowercased().hasPrefix("video/") ? "mp4" : "jpg"
        }
        return "bang-chung-\(fallbackID.uuidString.prefix(8).lowercased()).\(ext)"
    }

    nonisolated static func biometricErrorResult(
        for error: Error?,
        duringEvaluation: Bool
    ) -> BiometricUnlockResult {
        if let laError = error as? LAError {
            switch laError.code {
            case .biometryLockout:
                return .failed("Sinh trắc học tạm khóa do thử nhiều lần. Hãy dùng mã PIN hoặc mã khóa.")
            case .userCancel where duringEvaluation,
                 .systemCancel where duringEvaluation,
                 .appCancel where duringEvaluation:
                return .cancelled
            case .biometryNotEnrolled:
                return .unavailable(
                    duringEvaluation
                        ? "Sinh trắc học chưa sẵn sàng trên thiết bị này."
                        : "Bạn chưa thiết lập sinh trắc học trong Cài đặt thiết bị."
                )
            case .biometryNotAvailable:
                return .unavailable(
                    duringEvaluation
                        ? "Sinh trắc học chưa sẵn sàng trên thiết bị này."
                        : "Thiết bị này không hỗ trợ hoặc đã tắt quyền sinh trắc học."
                )
            case .passcodeNotSet where !duringEvaluation:
                return .unavailable("Thiết bị chưa đặt mật mã màn hình để dùng sinh trắc học.")
            default:
                return duringEvaluation
                    ? .failed("Xác thực sinh trắc học chưa thành công.")
                    : .unavailable("Thiết bị chưa sẵn sàng xác thực sinh trắc học.")
            }
        }
        return duringEvaluation
            ? .failed("Xác thực chưa thành công.")
            : .unavailable("Thiết bị chưa bật sinh trắc học.")
    }

    nonisolated private static let cachedBootSessionUUID: String? = {
        var size = 0
        guard sysctlbyname("kern.bootsessionuuid", nil, &size, nil, 0) == 0, size > 1 else {
            return nil
        }
        var buffer = [CChar](repeating: 0, count: size)
        guard sysctlbyname("kern.bootsessionuuid", &buffer, &size, nil, 0) == 0 else {
            return nil
        }
        let bytes = buffer.prefix { $0 != 0 }.map { UInt8(bitPattern: $0) }
        let value = String(decoding: bytes, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
        return value.isEmpty ? nil : value
    }()

    nonisolated static func defaultBootSessionUUID() -> String? {
        cachedBootSessionUUID
    }

    nonisolated static func currentBiometryDomainState() -> Data? {
        let context = LAContext()
        var authError: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: &authError) else {
            return nil
        }
        return context.evaluatedPolicyDomainState
    }

    private struct UncheckedLAContextBox: @unchecked Sendable {
        let context: LAContext
    }

    nonisolated static func evaluateBiometricPolicyWithDomainState(reason: String) async -> BiometricEvaluationOutcome {
        let context = LAContext()
        var authError: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: &authError) else {
            return BiometricEvaluationOutcome(
                result: biometricErrorResult(for: authError, duringEvaluation: false),
                domainState: nil
            )
        }

        let contextBox = UncheckedLAContextBox(context: context)
        return await withCheckedContinuation { continuation in
            contextBox.context.evaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, localizedReason: reason) { success, error in
                if success {
                    continuation.resume(
                        returning: BiometricEvaluationOutcome(
                            result: .unlocked,
                            domainState: contextBox.context.evaluatedPolicyDomainState
                        )
                    )
                    return
                }
                continuation.resume(
                    returning: BiometricEvaluationOutcome(
                        result: biometricErrorResult(for: error, duringEvaluation: true),
                        domainState: nil
                    )
                )
            }
        }
    }

    nonisolated static func evaluateBiometricPolicy(reason: String) async -> BiometricUnlockResult {
        await evaluateBiometricPolicyWithDomainState(reason: reason).result
    }
}
