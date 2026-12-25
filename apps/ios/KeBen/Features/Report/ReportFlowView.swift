import AVFoundation
import CryptoKit
import ImageIO
import os
import PhotosUI
import SwiftUI
import UIKit
import UniformTypeIdentifiers

final class ManagedPickedFile: Sendable, Equatable {
    let url: URL
    private let released = OSAllocatedUnfairLock(initialState: false)

    init(url: URL) {
        self.url = url
    }

    static func == (lhs: ManagedPickedFile, rhs: ManagedPickedFile) -> Bool {
        lhs.url == rhs.url
    }

    func release() {
        let shouldCleanup = released.withLock { alreadyReleased -> Bool in
            if alreadyReleased {
                return false
            }
            alreadyReleased = true
            return true
        }
        guard shouldCleanup else { return }
        let targetURL = url
        Task.detached(priority: .utility) {
            try? FileManager.default.removeItem(at: targetURL)
            EvidenceVaultStore.unregisterActiveTemporaryArtifact(targetURL)
        }
    }

    deinit {
        release()
    }
}

struct PickedCaseEvidence: Sendable, Equatable {
    var uploadData: Data?
    var uploadFile: ManagedPickedFile?
    var vaultSourceItem: VaultItem?
    let mimeType: String
    let filename: String
    let sha256Hash: String
    let byteCount: Int
    let isFromVault: Bool

    init(
        uploadData: Data?,
        uploadFile: ManagedPickedFile? = nil,
        mimeType: String,
        filename: String,
        sha256Hash: String,
        byteCount: Int,
        isFromVault: Bool = false,
        vaultSourceItem: VaultItem? = nil
    ) {
        self.uploadData = uploadData
        self.uploadFile = uploadFile
        self.vaultSourceItem = vaultSourceItem
        self.mimeType = mimeType
        self.filename = filename
        self.sha256Hash = sha256Hash
        self.byteCount = byteCount
        self.isFromVault = isFromVault
    }

    var hasUploadPayload: Bool {
        uploadData != nil || uploadFile != nil || vaultSourceItem != nil
    }

    mutating func clearUploadPayload() {
        uploadData = nil
        uploadFile = nil
        vaultSourceItem = nil
    }

    var isVideo: Bool {
        mimeType.lowercased().hasPrefix("video/")
    }
}

final class PickedMovieTempFileBox: Sendable {
    let url: URL
    private let ownsCleanup = OSAllocatedUnfairLock(initialState: true)

    init(url: URL) {
        self.url = url
    }

    func detachOwnership() -> URL {
        ownsCleanup.withLock { $0 = false }
        return url
    }

    deinit {
        let shouldClean = ownsCleanup.withLock { owns -> Bool in
            guard owns else { return false }
            owns = false
            return true
        }
        guard shouldClean else { return }
        let targetURL = url
        EvidenceVaultStore.unregisterActiveTemporaryArtifact(targetURL)
        Task.detached(priority: .utility) {
            try? FileManager.default.removeItem(at: targetURL)
        }
    }
}

struct PickedMovieTransfer: Transferable, Sendable {
    private let tempFileBox: PickedMovieTempFileBox
    let sha256Hex: String
    let byteCount: Int

    var fileURL: URL {
        tempFileBox.url
    }

    init(fileURL: URL, sha256Hex: String, byteCount: Int) {
        self.tempFileBox = PickedMovieTempFileBox(url: fileURL)
        self.sha256Hex = sha256Hex
        self.byteCount = byteCount
    }

    func takeFileOwnership() -> URL {
        tempFileBox.detachOwnership()
    }

    static var transferRepresentation: some TransferRepresentation {
        FileRepresentation(contentType: .movie) { movie in
            SentTransferredFile(movie.fileURL)
        } importing: { received in
            let ext = received.file.pathExtension.isEmpty
                ? "mp4"
                : EvidenceVaultStore.sanitizedVideoExtension(received.file.pathExtension)
            let copyURL = FileManager.default.temporaryDirectory
                .appendingPathComponent("keben-picked-\(UUID().uuidString)")
                .appendingPathExtension(ext)
            EvidenceVaultStore.registerActiveTemporaryArtifact(copyURL)
            do {
                let copied = try Self.copyWithCompleteFileProtection(from: received.file, to: copyURL)
                return PickedMovieTransfer(
                    fileURL: copied.fileURL,
                    sha256Hex: copied.sha256Hex,
                    byteCount: copied.byteCount
                )
            } catch {
                EvidenceVaultStore.unregisterActiveTemporaryArtifact(copyURL)
                throw error
            }
        }
    }

    @discardableResult
    static func copyWithCompleteFileProtection(
        from sourceURL: URL,
        to destinationURL: URL
    ) throws -> (fileURL: URL, sha256Hex: String, byteCount: Int) {
        try Task.checkCancellation()
        guard FileManager.default.createFile(
            atPath: destinationURL.path,
            contents: nil,
            attributes: [.protectionKey: FileProtectionType.complete]
        ) else {
            throw CocoaError(.fileWriteUnknown)
        }
        do {
            let sourceHandle = try FileHandle(forReadingFrom: sourceURL)
            defer { try? sourceHandle.close() }
            let destinationHandle = try FileHandle(forWritingTo: destinationURL)
            defer { try? destinationHandle.close() }
            var hasher = SHA256()
            var totalBytes = 0
            while true {
                try Task.checkCancellation()
                let chunk = try autoreleasepool { () -> Data? in
                    try sourceHandle.read(upToCount: 256 * 1024)
                }
                guard let chunk, !chunk.isEmpty else { break }
                hasher.update(data: chunk)
                totalBytes += chunk.count
                try destinationHandle.write(contentsOf: chunk)
            }
            let digest = hasher.finalize()
            let sha256Hex = digest.map { String(format: "%02x", $0) }.joined()
            return (destinationURL, sha256Hex, totalBytes)
        } catch {
            try? FileManager.default.removeItem(at: destinationURL)
            throw error
        }
    }
}

struct PickedImageFileTransfer: Transferable, Sendable {
    private static let allowedImageExtensions: Set<String> = [
        "jpg", "jpeg", "png", "heic", "heif", "webp", "gif", "tiff", "tif", "bmp"
    ]

    private let tempFileBox: PickedMovieTempFileBox
    let sha256Hex: String
    let byteCount: Int

    var fileURL: URL {
        tempFileBox.url
    }

    init(fileURL: URL, sha256Hex: String, byteCount: Int) {
        self.tempFileBox = PickedMovieTempFileBox(url: fileURL)
        self.sha256Hex = sha256Hex
        self.byteCount = byteCount
    }

    func takeFileOwnership() -> URL {
        tempFileBox.detachOwnership()
    }

    static var transferRepresentation: some TransferRepresentation {
        FileRepresentation(importedContentType: .image) { received in
            let rawExt = received.file.pathExtension.lowercased()
            let ext = Self.allowedImageExtensions.contains(rawExt) ? rawExt : "img"
            let copyURL = FileManager.default.temporaryDirectory
                .appendingPathComponent("keben-picked-\(UUID().uuidString)")
                .appendingPathExtension(ext)
            EvidenceVaultStore.registerActiveTemporaryArtifact(copyURL)
            do {
                let copied = try PickedMovieTransfer.copyWithCompleteFileProtection(from: received.file, to: copyURL)
                return PickedImageFileTransfer(
                    fileURL: copied.fileURL,
                    sha256Hex: copied.sha256Hex,
                    byteCount: copied.byteCount
                )
            } catch {
                EvidenceVaultStore.unregisterActiveTemporaryArtifact(copyURL)
                throw error
            }
        }
    }
}

struct PickedMovieDigestTransfer: Transferable, Sendable {
    let sha256Hex: String
    let byteCount: Int
    let pathExtension: String

    static var transferRepresentation: some TransferRepresentation {
        FileRepresentation(importedContentType: .movie) { received in
            let (sha256Hex, byteCount) = try EvidenceVaultStore.sha256Hex(forFileAt: received.file)
            let ext = received.file.pathExtension.isEmpty ? "mp4" : received.file.pathExtension
            return PickedMovieDigestTransfer(
                sha256Hex: sha256Hex,
                byteCount: byteCount,
                pathExtension: ext
            )
        }
    }
}

enum CaseEvidenceError: LocalizedError, Equatable, Sendable {
    case unreadable
    case exceedsMaxSize
    case videoSanitizationFailed

    var errorDescription: String? {
        switch self {
        case .unreadable:
            return "Không thể đọc tệp ảnh hoặc video hợp lệ từ thư viện."
        case .exceedsMaxSize:
            return "Tệp đính kèm vượt quá giới hạn tối đa 5 MB."
        case .videoSanitizationFailed:
            return "Không thể xử lý video để xóa dữ liệu vị trí và thiết bị trước khi gửi."
        }
    }
}

struct SanitizedUploadVideo: Sendable {
    let directoryURL: URL
    let fileURL: URL
    let mimeType: String
    let filename: String
    let sha256Hex: String
    let byteCount: Int

    func cleanup() {
        let targetFile = fileURL
        let targetDir = directoryURL
        EvidenceVaultStore.unregisterActiveTemporaryArtifact(targetFile)
        EvidenceVaultStore.unregisterActiveTemporaryArtifact(targetDir)
        Task.detached(priority: .utility) {
            try? FileManager.default.removeItem(at: targetDir)
        }
    }
}

private final class LegacyVideoExportSessionController: @unchecked Sendable {
    private let lock = NSLock()
    private var session: AVAssetExportSession?
    private var isCancelled = false
    private var hasResumed = false

    init(session: AVAssetExportSession) {
        self.session = session
    }

    func runExport() async throws -> Bool {
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                guard let sessionToStart = takeSessionForStart() else {
                    continuation.resume(throwing: CancellationError())
                    return
                }
                sessionToStart.exportAsynchronously { [self] in
                    let outcome = self.completeExport()
                    guard outcome.shouldResume else { return }
                    if outcome.wasCancelled || outcome.status == .cancelled {
                        continuation.resume(throwing: CancellationError())
                    } else {
                        continuation.resume(returning: outcome.status == .completed)
                    }
                }
            }
        } onCancel: { [self] in
            self.cancelExport()
        }
    }

    private func takeSessionForStart() -> AVAssetExportSession? {
        lock.lock()
        defer { lock.unlock() }
        if isCancelled {
            hasResumed = true
            session = nil
            return nil
        }
        return session
    }

    private func completeExport() -> (shouldResume: Bool, status: AVAssetExportSession.Status, wasCancelled: Bool) {
        lock.lock()
        defer { lock.unlock() }
        if hasResumed {
            return (false, .failed, isCancelled)
        }
        hasResumed = true
        let currentStatus = session?.status ?? .failed
        let cancelled = isCancelled
        session = nil
        return (true, currentStatus, cancelled)
    }

    private func cancelExport() {
        lock.lock()
        isCancelled = true
        let sessionToCancel = session
        lock.unlock()
        sessionToCancel?.cancelExport()
    }
}

enum CaseEvidenceSupport {
    static let maxUploadBytes = 5 * 1024 * 1024
    static let maxRawVideoCompressionBytes = 25 * 1024 * 1024
    nonisolated static let preferredMaxUploadBytes = 1_200_000
    nonisolated static let preferredMaxUploadDimension = 2048
    nonisolated private static let maxGIFFrames = 120
    static let sensitivePrivacyReminder = "Không lưu hay gửi ảnh/video nhạy cảm dưới 18 tuổi — chỉ ghi nhận mô tả và mã xác thực."

    @MainActor
    static func load(
        from item: PhotosPickerItem,
        retainRawData: Bool
    ) async throws -> (evidence: PickedCaseEvidence, preview: UIImage?, blurredPreview: UIImage?) {
        let isMovieOnly = item.supportedContentTypes.contains(where: {
            $0.conforms(to: .movie) || $0.conforms(to: .video)
        }) && !item.supportedContentTypes.contains(where: { $0.conforms(to: .image) })

        if isMovieOnly {
            if !retainRawData {
                guard let digest = try await item.loadTransferable(type: PickedMovieDigestTransfer.self),
                      digest.byteCount > 0 else {
                    throw CaseEvidenceError.unreadable
                }
                try Task.checkCancellation()
                let mime = videoMimeType(forExtension: digest.pathExtension)
                let filename = defaultFilename(for: mime)
                let evidence = PickedCaseEvidence(
                    uploadData: nil,
                    mimeType: mime,
                    filename: filename,
                    sha256Hash: digest.sha256Hex,
                    byteCount: digest.byteCount
                )
                return (evidence, nil, nil)
            }

            guard let transferred = try await item.loadTransferable(type: PickedMovieTransfer.self) else {
                throw CaseEvidenceError.unreadable
            }
            let tempURL = transferred.fileURL
            try Task.checkCancellation()

            let sha256Hex = transferred.sha256Hex
            let byteCount = transferred.byteCount
            guard byteCount > 0 else {
                throw CaseEvidenceError.unreadable
            }
            try Task.checkCancellation()

            let mime = videoMimeType(forExtension: tempURL.pathExtension)
            let filename = defaultFilename(for: mime)
            let preview = await EvidenceVaultStore.videoThumbnail(fromFileAt: tempURL, maxDimension: 640)
            try Task.checkCancellation()
            let blurredPreview: UIImage? = if let preview {
                await EvidenceVaultStore.runDetachedCancellable(priority: .userInitiated) {
                    EvidenceVaultStore.makeBlurredImage(from: preview)
                }
            } else {
                nil
            }
            try Task.checkCancellation()
            let managedUploadFile: ManagedPickedFile?
            if byteCount <= maxRawVideoCompressionBytes {
                managedUploadFile = ManagedPickedFile(url: transferred.takeFileOwnership())
            } else {
                managedUploadFile = nil
            }
            let evidence = PickedCaseEvidence(
                uploadData: nil,
                uploadFile: managedUploadFile,
                mimeType: mime,
                filename: filename,
                sha256Hash: sha256Hex,
                byteCount: byteCount
            )
            return (evidence, preview, blurredPreview)
        }

        guard let transferred = try await item.loadTransferable(type: PickedImageFileTransfer.self),
              transferred.byteCount > 0 else {
            throw CaseEvidenceError.unreadable
        }

        try Task.checkCancellation()
        let suggestedMime = item.supportedContentTypes.first?.preferredMIMEType
        return try await EvidenceVaultStore.runDetachedCancellable(priority: .userInitiated) {
            try Self.inspectImageFile(
                at: transferred.fileURL,
                sha256Hex: transferred.sha256Hex,
                byteCount: transferred.byteCount,
                suggestedMimeType: suggestedMime,
                retainRawData: retainRawData
            )
        }
    }

    nonisolated static func videoMimeType(forExtension ext: String) -> String {
        switch ext.lowercased() {
        case "mov": return "video/quicktime"
        case "m4v": return "video/x-m4v"
        case "webm": return "video/webm"
        default: return "video/mp4"
        }
    }

    nonisolated static func sanitizeVideoForUpload(from sourceURL: URL) async throws -> SanitizedUploadVideo {
        try Task.checkCancellation()
        let asset = AVURLAsset(url: sourceURL)
        let videoTracks: [AVAssetTrack]
        do {
            videoTracks = try await asset.loadTracks(withMediaType: .video)
        } catch is CancellationError {
            throw CancellationError()
        } catch {
            throw CaseEvidenceError.videoSanitizationFailed
        }
        guard !videoTracks.isEmpty else {
            throw CaseEvidenceError.videoSanitizationFailed
        }

        let candidatePresets = [
            AVAssetExportPresetPassthrough,
            AVAssetExportPresetMediumQuality,
            AVAssetExportPresetHighestQuality
        ]
        let preferredFileTypes: [(fileType: AVFileType, ext: String, mime: String)] = [
            (.mp4, "mp4", "video/mp4"),
            (.mov, "mov", "video/quicktime")
        ]
        var smallestOversized: SanitizedUploadVideo?

        for preset in candidatePresets {
            if preset == AVAssetExportPresetHighestQuality && smallestOversized != nil {
                break
            }
            for target in preferredFileTypes {
                try Task.checkCancellation()
                let isCompatible = await AVAssetExportSession.compatibility(
                    ofExportPreset: preset,
                    with: asset,
                    outputFileType: target.fileType
                )
                guard isCompatible else { continue }

                let tempDir = FileManager.default.temporaryDirectory
                    .appendingPathComponent("keben-upload-sanitized-\(UUID().uuidString)", isDirectory: true)
                do {
                    try FileManager.default.createDirectory(
                        at: tempDir,
                        withIntermediateDirectories: true,
                        attributes: [.protectionKey: FileProtectionType.complete]
                    )
                } catch {
                    continue
                }
                let outputURL = tempDir.appendingPathComponent("sanitized.\(target.ext)")
                EvidenceVaultStore.registerActiveTemporaryArtifact(tempDir)
                EvidenceVaultStore.registerActiveTemporaryArtifact(outputURL)

                var handedOff = false
                defer {
                    if !handedOff {
                        EvidenceVaultStore.unregisterActiveTemporaryArtifact(outputURL)
                        EvidenceVaultStore.unregisterActiveTemporaryArtifact(tempDir)
                        try? FileManager.default.removeItem(at: tempDir)
                    }
                }

                let didExport = try await exportSanitizedVideo(
                    asset: asset,
                    presetName: preset,
                    outputFileType: target.fileType,
                    outputURL: outputURL
                )
                try Task.checkCancellation()
                guard didExport, FileManager.default.fileExists(atPath: outputURL.path) else {
                    continue
                }
                try? FileManager.default.setAttributes(
                    [.protectionKey: FileProtectionType.complete],
                    ofItemAtPath: outputURL.path
                )
                guard let digest = try? EvidenceVaultStore.sha256Hex(forFileAt: outputURL),
                      digest.byteCount > 0 else {
                    continue
                }
                let candidate = SanitizedUploadVideo(
                    directoryURL: tempDir,
                    fileURL: outputURL,
                    mimeType: target.mime,
                    filename: defaultFilename(for: target.mime),
                    sha256Hex: digest.sha256Hex,
                    byteCount: digest.byteCount
                )
                if digest.byteCount <= maxUploadBytes {
                    smallestOversized?.cleanup()
                    handedOff = true
                    return candidate
                }
                if let existing = smallestOversized {
                    if candidate.byteCount < existing.byteCount {
                        existing.cleanup()
                        handedOff = true
                        smallestOversized = candidate
                    }
                } else {
                    handedOff = true
                    smallestOversized = candidate
                }
            }
        }
        if let smallestOversized {
            return smallestOversized
        }
        throw CaseEvidenceError.videoSanitizationFailed
    }

    nonisolated private static func exportSanitizedVideo(
        asset: AVURLAsset,
        presetName: String,
        outputFileType: AVFileType,
        outputURL: URL
    ) async throws -> Bool {
        try Task.checkCancellation()
        guard let session = AVAssetExportSession(asset: asset, presetName: presetName) else {
            return false
        }
        session.metadata = []
        session.metadataItemFilter = AVMetadataItemFilter.forSharing()
        session.shouldOptimizeForNetworkUse = true

        if #available(iOS 18.0, *) {
            do {
                try await session.export(to: outputURL, as: outputFileType)
                return true
            } catch is CancellationError {
                throw CancellationError()
            } catch {
                if Task.isCancelled {
                    throw CancellationError()
                }
                return false
            }
        } else {
            session.outputURL = outputURL
            session.outputFileType = outputFileType
            let controller = LegacyVideoExportSessionController(session: session)
            return try await controller.runExport()
        }
    }

    nonisolated static func previewImage(from source: CGImageSource, maxDimension: Int = 640) -> UIImage? {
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

    nonisolated static func downscaledPreview(from data: Data, maxDimension: Int = 640) -> UIImage? {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil) else {
            return nil
        }
        return previewImage(from: source, maxDimension: maxDimension)
    }

    nonisolated static func prepareVaultImageForUpload(
        data: Data,
        mimeType: String,
        filename: String,
        sha256Hash: String
    ) -> PickedCaseEvidence? {
        let cleanMime = mimeType.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard let source = CGImageSourceCreateWithData(data as CFData, nil),
              CGImageSourceGetCount(source) > 0,
              let sanitized = sanitizedUploadImageData(
                  from: source,
                  detectedMime: cleanMime,
                  preferredMaxBytes: preferredMaxUploadBytes,
                  hardMaxBytes: maxUploadBytes
              ),
              sanitized.data.count <= maxUploadBytes else {
            return nil
        }
        let digest = SHA256.hash(data: sanitized.data)
        let sanitizedSHA256 = digest.map { String(format: "%02x", $0) }.joined()
        return PickedCaseEvidence(
            uploadData: sanitized.data,
            mimeType: sanitized.mimeType,
            filename: defaultFilename(for: sanitized.mimeType),
            sha256Hash: sanitizedSHA256,
            byteCount: sanitized.data.count,
            isFromVault: true
        )
    }

    @MainActor
    private static func uploadMetadataOnly(
        evidence: PickedCaseEvidence,
        toCaseID caseID: String,
        isSensitive: Bool,
        trimmedNote: String,
        using app: AppState
    ) async throws -> CaseAttachment {
        let finalNote: String
        if isSensitive {
            finalNote = trimmedNote.isEmpty
                ? "[Cảnh báo: ảnh/clip nhạy cảm dưới 18 tuổi — không tải tệp gốc lên máy chủ]"
                : EvidenceVaultStore.cappedUnicodeScalars(
                    "[Cảnh báo: ảnh/clip nhạy cảm dưới 18 tuổi] \(trimmedNote)",
                    maxCount: 950
                )
        } else {
            finalNote = trimmedNote.isEmpty
                ? "[Chỉ gửi mã đối chiếu SHA-256 — không kèm tệp gốc]"
                : EvidenceVaultStore.cappedUnicodeScalars(trimmedNote, maxCount: 950)
        }
        return try await app.authorized { auth in
            try await app.api.uploadCaseAttachmentMetadata(
                caseID: caseID,
                mimeType: evidence.mimeType,
                metadataNote: finalNote,
                sha256Hash: evidence.sha256Hash,
                sensitiveUnder18: isSensitive,
                for: auth
            )
        }
    }

    @MainActor
    static func upload(
        evidence: PickedCaseEvidence,
        toCaseID caseID: String,
        caseCategory: CaseCategory,
        sensitiveUnder18Toggle: Bool,
        metadataNote: String,
        using app: AppState,
        vault: EvidenceVaultStore? = nil
    ) async throws -> CaseAttachment {
        let isSensitive = caseCategory == .sensitiveMedia || sensitiveUnder18Toggle
        let trimmedNote = metadataNote.trimmingCharacters(in: .whitespacesAndNewlines)

        if isSensitive || !evidence.hasUploadPayload {
            return try await uploadMetadataOnly(
                evidence: evidence,
                toCaseID: caseID,
                isSensitive: isSensitive,
                trimmedNote: trimmedNote,
                using: app
            )
        }

        if evidence.isFromVault, let vault, !vault.isUnlocked {
            throw VaultError.locked
        }

        if let vaultItem = evidence.vaultSourceItem, evidence.uploadData == nil, evidence.uploadFile == nil {
            guard let vault else {
                throw VaultError.locked
            }
            let estimatedBytes = try await vault.estimatedPlaintextByteCountAsync(for: vaultItem)
            try Task.checkCancellation()
            guard estimatedBytes <= maxUploadBytes else {
                return try await uploadMetadataOnly(
                    evidence: evidence,
                    toCaseID: caseID,
                    isSensitive: false,
                    trimmedNote: trimmedNote,
                    using: app
                )
            }
            let uploadFileURL = try await vault.temporaryUploadFileURLAsync(for: vaultItem)
            defer {
                Task.detached(priority: .utility) {
                    try? FileManager.default.removeItem(at: uploadFileURL)
                    EvidenceVaultStore.unregisterActiveTemporaryArtifact(uploadFileURL)
                }
            }
            let actualBytes = (try? uploadFileURL.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? estimatedBytes
            guard actualBytes > 0 else {
                throw CaseEvidenceError.unreadable
            }
            let maxAllowedVaultBytes = vaultItem.isVideo ? maxRawVideoCompressionBytes : maxUploadBytes
            guard actualBytes <= maxAllowedVaultBytes else {
                return try await uploadMetadataOnly(
                    evidence: evidence,
                    toCaseID: caseID,
                    isSensitive: false,
                    trimmedNote: trimmedNote,
                    using: app
                )
            }
            let safeNote = EvidenceVaultStore.cappedUnicodeScalars(trimmedNote, maxCount: 950)
            if vaultItem.isVideo || evidence.isVideo {
                let sanitized = try await sanitizeVideoForUpload(from: uploadFileURL)
                defer { sanitized.cleanup() }
                try Task.checkCancellation()
                guard sanitized.byteCount <= maxUploadBytes else {
                    return try await uploadMetadataOnly(
                        evidence: evidence,
                        toCaseID: caseID,
                        isSensitive: false,
                        trimmedNote: trimmedNote,
                        using: app
                    )
                }
                return try await app.authorized { auth in
                    try await app.api.uploadCaseAttachmentMultipart(
                        caseID: caseID,
                        fileURL: sanitized.fileURL,
                        filename: sanitized.filename,
                        mimeType: sanitized.mimeType,
                        metadataNote: safeNote,
                        sha256Hash: sanitized.sha256Hex,
                        sensitiveUnder18: false,
                        for: auth
                    )
                }
            }
            return try await app.authorized { auth in
                try await app.api.uploadCaseAttachmentMultipart(
                    caseID: caseID,
                    fileURL: uploadFileURL,
                    filename: evidence.filename,
                    mimeType: evidence.mimeType,
                    metadataNote: safeNote,
                    sha256Hash: evidence.sha256Hash,
                    sensitiveUnder18: false,
                    for: auth
                )
            }
        }

        if let uploadFile = evidence.uploadFile {
            let actualBytes = (try? uploadFile.url.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? evidence.byteCount
            guard actualBytes > 0 else {
                throw CaseEvidenceError.unreadable
            }
            let maxAllowedFileBytes = evidence.isVideo ? maxRawVideoCompressionBytes : maxUploadBytes
            guard actualBytes <= maxAllowedFileBytes else {
                throw CaseEvidenceError.exceedsMaxSize
            }
            let safeNote = EvidenceVaultStore.cappedUnicodeScalars(trimmedNote, maxCount: 950)
            if evidence.isVideo {
                let sanitized = try await sanitizeVideoForUpload(from: uploadFile.url)
                defer { sanitized.cleanup() }
                try Task.checkCancellation()
                guard sanitized.byteCount <= maxUploadBytes else {
                    throw CaseEvidenceError.exceedsMaxSize
                }
                return try await app.authorized { auth in
                    try await app.api.uploadCaseAttachmentMultipart(
                        caseID: caseID,
                        fileURL: sanitized.fileURL,
                        filename: sanitized.filename,
                        mimeType: sanitized.mimeType,
                        metadataNote: safeNote,
                        sha256Hash: sanitized.sha256Hex,
                        sensitiveUnder18: false,
                        for: auth
                    )
                }
            }
            return try await app.authorized { auth in
                try await app.api.uploadCaseAttachmentMultipart(
                    caseID: caseID,
                    fileURL: uploadFile.url,
                    filename: evidence.filename,
                    mimeType: evidence.mimeType,
                    metadataNote: safeNote,
                    sha256Hash: evidence.sha256Hash,
                    sensitiveUnder18: false,
                    for: auth
                )
            }
        }

        guard let rawData = evidence.uploadData, !rawData.isEmpty else {
            throw CaseEvidenceError.unreadable
        }
        guard rawData.count <= maxUploadBytes else {
            throw CaseEvidenceError.exceedsMaxSize
        }

        let safeNote = EvidenceVaultStore.cappedUnicodeScalars(trimmedNote, maxCount: 950)
        return try await app.authorized { auth in
            try await app.api.uploadCaseAttachmentMultipart(
                caseID: caseID,
                fileData: rawData,
                filename: evidence.filename,
                mimeType: evidence.mimeType,
                metadataNote: safeNote,
                sha256Hash: evidence.sha256Hash,
                sensitiveUnder18: false,
                for: auth
            )
        }
    }

    static func shortSHA256(_ hash: String) -> String {
        let clean = hash.trimmingCharacters(in: .whitespacesAndNewlines)
        guard clean.count > 20 else { return clean }
        return "\(clean.prefix(12))…\(clean.suffix(8))"
    }

    @MainActor
    private static let byteCountFormatter: ByteCountFormatter = {
        let formatter = ByteCountFormatter()
        formatter.countStyle = .file
        return formatter
    }()

    @MainActor
    static func formattedByteCount(_ count: Int) -> String {
        byteCountFormatter.string(fromByteCount: Int64(count))
    }

    nonisolated private static let allowedImageMimeTypes: Set<String> = [
        "image/jpeg", "image/png", "image/webp", "image/gif", "image/heic", "image/heif"
    ]

    nonisolated private static func inspectImageFile(
        at fileURL: URL,
        sha256Hex: String,
        byteCount: Int,
        suggestedMimeType: String?,
        retainRawData: Bool
    ) throws -> (evidence: PickedCaseEvidence, preview: UIImage?, blurredPreview: UIImage?) {
        guard let source = CGImageSourceCreateWithURL(fileURL as CFURL, nil),
              CGImageSourceGetCount(source) > 0 else {
            throw CaseEvidenceError.unreadable
        }

        let rawDetectedMime: String
        if let uti = CGImageSourceGetType(source) as String?,
           let utType = UTType(uti),
           let preferred = utType.preferredMIMEType,
           !preferred.isEmpty {
            rawDetectedMime = preferred.lowercased()
        } else if let suggestedMimeType, !suggestedMimeType.isEmpty {
            rawDetectedMime = suggestedMimeType.lowercased()
        } else {
            rawDetectedMime = "image/jpeg"
        }

        let isAllowedMime = allowedImageMimeTypes.contains(rawDetectedMime)
        if !retainRawData {
            let finalMime = isAllowedMime ? rawDetectedMime : "application/octet-stream"
            let evidence = PickedCaseEvidence(
                uploadData: nil,
                mimeType: finalMime,
                filename: defaultFilename(for: finalMime),
                sha256Hash: sha256Hex,
                byteCount: byteCount
            )
            return (evidence, nil, nil)
        }

        let previews: (UIImage?, UIImage?) = autoreleasepool {
            let preview = previewImage(from: source)
            let blurred = preview.flatMap { EvidenceVaultStore.makeBlurredImage(from: $0) }
            return (preview, blurred)
        }

        if let sanitized = sanitizedUploadImageData(
            from: source,
            detectedMime: rawDetectedMime,
            preferredMaxBytes: preferredMaxUploadBytes,
            hardMaxBytes: maxUploadBytes
        ) {
            let sanitizedSHA256 = EvidenceVaultStore.sha256Hex(for: sanitized.data)
            let evidence = PickedCaseEvidence(
                uploadData: sanitized.data,
                mimeType: sanitized.mimeType,
                filename: defaultFilename(for: sanitized.mimeType),
                sha256Hash: sanitizedSHA256,
                byteCount: sanitized.data.count
            )
            return (evidence, previews.0, previews.1)
        }

        let fallbackMime = isAllowedMime ? rawDetectedMime : "application/octet-stream"
        let evidence = PickedCaseEvidence(
            uploadData: nil,
            mimeType: fallbackMime,
            filename: defaultFilename(for: fallbackMime),
            sha256Hash: sha256Hex,
            byteCount: byteCount
        )
        return (evidence, previews.0, previews.1)
    }

    nonisolated private static func inspectImageData(
        _ data: Data,
        suggestedMimeType: String?,
        retainRawData: Bool
    ) throws -> (evidence: PickedCaseEvidence, preview: UIImage?, blurredPreview: UIImage?) {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil),
              CGImageSourceGetCount(source) > 0 else {
            throw CaseEvidenceError.unreadable
        }

        let rawDetectedMime: String
        if let uti = CGImageSourceGetType(source) as String?,
           let utType = UTType(uti),
           let preferred = utType.preferredMIMEType,
           !preferred.isEmpty {
            rawDetectedMime = preferred.lowercased()
        } else if let suggestedMimeType, !suggestedMimeType.isEmpty {
            rawDetectedMime = suggestedMimeType.lowercased()
        } else {
            rawDetectedMime = "image/jpeg"
        }

        let isAllowedMime = allowedImageMimeTypes.contains(rawDetectedMime)
        if !retainRawData {
            let finalMime = isAllowedMime ? rawDetectedMime : "application/octet-stream"
            let digest = SHA256.hash(data: data)
            let sha256Hex = digest.map { String(format: "%02x", $0) }.joined()
            let evidence = PickedCaseEvidence(
                uploadData: nil,
                mimeType: finalMime,
                filename: defaultFilename(for: finalMime),
                sha256Hash: sha256Hex,
                byteCount: data.count
            )
            return (evidence, nil, nil)
        }

        let preview = previewImage(from: source)
        let blurredPreview = preview.flatMap { EvidenceVaultStore.makeBlurredImage(from: $0) }

        if let sanitized = sanitizedUploadImageData(
            from: source,
            detectedMime: rawDetectedMime,
            preferredMaxBytes: preferredMaxUploadBytes,
            hardMaxBytes: maxUploadBytes
        ) {
            let digest = SHA256.hash(data: sanitized.data)
            let sha256Hex = digest.map { String(format: "%02x", $0) }.joined()
            let evidence = PickedCaseEvidence(
                uploadData: sanitized.data,
                mimeType: sanitized.mimeType,
                filename: defaultFilename(for: sanitized.mimeType),
                sha256Hash: sha256Hex,
                byteCount: sanitized.data.count
            )
            return (evidence, preview, blurredPreview)
        }

        let fallbackMime = isAllowedMime ? rawDetectedMime : "application/octet-stream"
        let digest = SHA256.hash(data: data)
        let sha256Hex = digest.map { String(format: "%02x", $0) }.joined()
        let evidence = PickedCaseEvidence(
            uploadData: nil,
            mimeType: fallbackMime,
            filename: defaultFilename(for: fallbackMime),
            sha256Hash: sha256Hex,
            byteCount: data.count
        )
        return (evidence, preview, blurredPreview)
    }

    nonisolated static func sanitizedUploadImageData(
        from source: CGImageSource,
        detectedMime: String,
        preferredMaxBytes: Int,
        hardMaxBytes: Int
    ) -> (data: Data, mimeType: String)? {
        let normalizedMime = detectedMime.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let frameCount = CGImageSourceGetCount(source)
        guard frameCount > 0 else { return nil }

        if normalizedMime == "image/gif",
           frameCount > 1,
           frameCount <= maxGIFFrames,
           longestPixelDimension(of: source) <= preferredMaxUploadDimension,
           let sanitizedGIF = sanitizedAnimatedGIFData(from: source, frameCount: frameCount, hardMaxBytes: hardMaxBytes) {
            return (sanitizedGIF, "image/gif")
        }

        let longestSide = longestPixelDimension(of: source)
        var sanitizedPNG: Data?
        if normalizedMime == "image/png" {
            let targetDimension = longestSide > 0
                ? min(longestSide, preferredMaxUploadDimension)
                : preferredMaxUploadDimension
            sanitizedPNG = autoreleasepool {
                guard let upright = uprightCGImage(from: source, maxDimension: targetDimension),
                      let encoded = encodeSanitizedImage(upright, utType: .png, quality: nil) else {
                    return nil
                }
                let stripped = stripPNGMetadataChunks(from: encoded)
                return stripped.isEmpty ? nil : stripped
            }
            if let png = sanitizedPNG, png.count <= min(preferredMaxBytes, hardMaxBytes) {
                return (png, "image/png")
            }
        }

        if let jpeg = sanitizedJPEGData(
            from: source,
            preferredMaxBytes: preferredMaxBytes,
            hardMaxBytes: hardMaxBytes
        ) {
            if let png = sanitizedPNG, png.count <= hardMaxBytes, png.count <= jpeg.count {
                return (png, "image/png")
            }
            return (jpeg, "image/jpeg")
        }

        if let png = sanitizedPNG, png.count <= hardMaxBytes {
            return (png, "image/png")
        }

        return nil
    }

    nonisolated private static func sanitizedAnimatedGIFData(
        from source: CGImageSource,
        frameCount: Int,
        hardMaxBytes: Int
    ) -> Data? {
        let mutableData = NSMutableData()
        guard let destination = CGImageDestinationCreateWithData(
            mutableData,
            UTType.gif.identifier as CFString,
            frameCount,
            nil
        ) else {
            return nil
        }
        if let containerProps = CGImageSourceCopyProperties(source, nil) as? [CFString: Any],
           let gifContainer = containerProps[kCGImagePropertyGIFDictionary] as? [CFString: Any],
           let loopCount = gifContainer[kCGImagePropertyGIFLoopCount] {
            let cleanContainer: [CFString: Any] = [
                kCGImagePropertyGIFDictionary: [kCGImagePropertyGIFLoopCount: loopCount]
            ]
            CGImageDestinationSetProperties(destination, cleanContainer as CFDictionary)
        }
        for index in 0..<frameCount {
            let added: Bool = autoreleasepool {
                guard let frameImage = CGImageSourceCreateImageAtIndex(source, index, nil) else {
                    return false
                }
                var cleanFrameProps: [CFString: Any]?
                if let rawProps = CGImageSourceCopyPropertiesAtIndex(source, index, nil) as? [CFString: Any],
                   let gifDict = rawProps[kCGImagePropertyGIFDictionary] as? [CFString: Any] {
                    var timing: [CFString: Any] = [:]
                    if let unclamped = gifDict[kCGImagePropertyGIFUnclampedDelayTime] {
                        timing[kCGImagePropertyGIFUnclampedDelayTime] = unclamped
                    }
                    if let delay = gifDict[kCGImagePropertyGIFDelayTime] {
                        timing[kCGImagePropertyGIFDelayTime] = delay
                    }
                    if !timing.isEmpty {
                        cleanFrameProps = [kCGImagePropertyGIFDictionary: timing]
                    }
                }
                CGImageDestinationAddImage(destination, frameImage, cleanFrameProps as CFDictionary?)
                return true
            }
            if !added {
                return nil
            }
        }
        guard CGImageDestinationFinalize(destination) else {
            return nil
        }
        let result = mutableData as Data
        return !result.isEmpty && result.count <= hardMaxBytes ? result : nil
    }

    nonisolated private static func uprightCGImage(from source: CGImageSource, maxDimension: Int) -> CGImage? {
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: max(1, maxDimension)
        ]
        let index = CGImageSourceGetPrimaryImageIndex(source)
        return CGImageSourceCreateThumbnailAtIndex(source, index, options as CFDictionary)
    }

    nonisolated private static func encodeSanitizedImage(
        _ cgImage: CGImage,
        utType: UTType,
        quality: CGFloat?
    ) -> Data? {
        let mutableData = NSMutableData()
        guard let destination = CGImageDestinationCreateWithData(
            mutableData,
            utType.identifier as CFString,
            1,
            nil
        ) else {
            return nil
        }
        let options: CFDictionary?
        if let quality {
            options = [kCGImageDestinationLossyCompressionQuality: quality] as CFDictionary
        } else {
            options = nil
        }
        CGImageDestinationAddImage(destination, cgImage, options)
        guard CGImageDestinationFinalize(destination) else {
            return nil
        }
        let encoded = mutableData as Data
        return encoded.isEmpty ? nil : encoded
    }

    nonisolated private static func sanitizedJPEGData(
        from source: CGImageSource,
        preferredMaxBytes: Int,
        hardMaxBytes: Int
    ) -> Data? {
        let effectivePreferredMax = min(preferredMaxBytes, hardMaxBytes)
        let dimensions = [2048, 1600, 1280]
        let qualities: [CGFloat] = [0.80, 0.70, 0.58]
        var fallback: Data?

        for maxDimension in dimensions {
            let preferredMatch: Data? = autoreleasepool {
                guard let upright = uprightCGImage(from: source, maxDimension: maxDimension) else {
                    return nil
                }
                for quality in qualities {
                    let candidate: Data? = autoreleasepool {
                        guard let encoded = encodeSanitizedImage(upright, utType: .jpeg, quality: quality) else {
                            return nil
                        }
                        let stripped = stripJPEGMetadataSegments(from: encoded)
                        return stripped.isEmpty ? nil : stripped
                    }
                    guard let candidate else { continue }
                    if candidate.count <= effectivePreferredMax {
                        return candidate
                    }
                    if fallback == nil, candidate.count <= hardMaxBytes {
                        fallback = candidate
                    }
                }
                return nil
            }
            if let preferredMatch {
                return preferredMatch
            }
        }
        return fallback
    }

    nonisolated private static let jpegICCPrefix: [UInt8] = [
        0x49, 0x43, 0x43, 0x5F, 0x50, 0x52, 0x4F, 0x46, 0x49, 0x4C, 0x45, 0x00
    ]
    nonisolated private static let pngSignature: [UInt8] = [
        0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A
    ]
    nonisolated private static let pngChunkEXIF: UInt32 = 0x65584966
    nonisolated private static let pngChunkTEXT: UInt32 = 0x74455874
    nonisolated private static let pngChunkITXT: UInt32 = 0x69545874
    nonisolated private static let pngChunkZTXT: UInt32 = 0x7A545874
    nonisolated private static let pngChunkTIME: UInt32 = 0x74494D45
    nonisolated private static let pngChunkIEND: UInt32 = 0x49454E44

    nonisolated static func stripJPEGMetadataSegments(from data: Data) -> Data {
        guard data.count >= 4 else { return data }
        return data.withUnsafeBytes { rawBuffer -> Data in
            guard let base = rawBuffer.bindMemory(to: UInt8.self).baseAddress else {
                return data
            }
            let count = rawBuffer.count
            guard base[0] == 0xFF, base[1] == 0xD8 else {
                return data
            }
            let iccPrefix = jpegICCPrefix
            var output = Data(capacity: count)
            output.append(base, count: 2)
            var offset = 2
            while offset < count {
                guard base[offset] == 0xFF else {
                    output.append(base.advanced(by: offset), count: count - offset)
                    break
                }
                var markerIndex = offset + 1
                while markerIndex < count, base[markerIndex] == 0xFF {
                    markerIndex += 1
                }
                guard markerIndex < count else { break }
                let marker = base[markerIndex]
                if marker == 0xDA || marker == 0xD9 {
                    output.append(base.advanced(by: offset), count: count - offset)
                    break
                }
                if marker == 0x01 || (0xD0...0xD8).contains(marker) {
                    output.append(0xFF)
                    output.append(marker)
                    offset = markerIndex + 1
                    continue
                }
                guard markerIndex + 2 < count else {
                    output.append(base.advanced(by: offset), count: count - offset)
                    break
                }
                let length = (Int(base[markerIndex + 1]) << 8) | Int(base[markerIndex + 2])
                let segmentEnd = markerIndex + 1 + length
                guard length >= 2, segmentEnd <= count else {
                    output.append(base.advanced(by: offset), count: count - offset)
                    break
                }
                let shouldDrop: Bool
                if marker == 0xE1 || marker == 0xFE || (0xE3...0xEF).contains(marker) {
                    shouldDrop = true
                } else if marker == 0xE2 {
                    let payloadStart = markerIndex + 3
                    let payloadLength = segmentEnd - payloadStart
                    var isICCProfile = payloadLength >= iccPrefix.count
                    if isICCProfile {
                        for index in 0..<iccPrefix.count {
                            if base[payloadStart + index] != iccPrefix[index] {
                                isICCProfile = false
                                break
                            }
                        }
                    }
                    shouldDrop = !isICCProfile
                } else {
                    shouldDrop = false
                }
                if !shouldDrop {
                    output.append(0xFF)
                    output.append(marker)
                    output.append(base.advanced(by: markerIndex + 1), count: segmentEnd - (markerIndex + 1))
                }
                offset = segmentEnd
            }
            return output
        }
    }

    nonisolated static func stripPNGMetadataChunks(from data: Data) -> Data {
        let signature = pngSignature
        guard data.count >= signature.count else { return data }
        return data.withUnsafeBytes { rawBuffer -> Data in
            guard let base = rawBuffer.bindMemory(to: UInt8.self).baseAddress else {
                return data
            }
            let count = rawBuffer.count
            for index in 0..<signature.count {
                if base[index] != signature[index] {
                    return data
                }
            }
            var output = Data(capacity: count)
            output.append(base, count: signature.count)
            var offset = signature.count
            while offset + 12 <= count {
                let length = (UInt64(base[offset]) << 24)
                    | (UInt64(base[offset + 1]) << 16)
                    | (UInt64(base[offset + 2]) << 8)
                    | UInt64(base[offset + 3])
                let chunkEnd64 = UInt64(offset) + 12 + length
                guard chunkEnd64 <= UInt64(count) else {
                    output.append(base.advanced(by: offset), count: count - offset)
                    break
                }
                let chunkEnd = Int(chunkEnd64)
                let chunkType = (UInt32(base[offset + 4]) << 24)
                    | (UInt32(base[offset + 5]) << 16)
                    | (UInt32(base[offset + 6]) << 8)
                    | UInt32(base[offset + 7])
                let shouldDrop = chunkType == pngChunkEXIF
                    || chunkType == pngChunkTEXT
                    || chunkType == pngChunkITXT
                    || chunkType == pngChunkZTXT
                    || chunkType == pngChunkTIME
                if !shouldDrop {
                    output.append(base.advanced(by: offset), count: chunkEnd - offset)
                }
                offset = chunkEnd
                if chunkType == pngChunkIEND {
                    break
                }
            }
            return output
        }
    }

    nonisolated private static func longestPixelDimension(of source: CGImageSource) -> Int {
        let index = CGImageSourceGetPrimaryImageIndex(source)
        guard let props = CGImageSourceCopyPropertiesAtIndex(source, index, nil) as? [CFString: Any] else {
            return 0
        }
        let width = (props[kCGImagePropertyPixelWidth] as? NSNumber)?.intValue ?? 0
        let height = (props[kCGImagePropertyPixelHeight] as? NSNumber)?.intValue ?? 0
        return max(width, height)
    }

    nonisolated static func compressedJPEGData(
        from source: CGImageSource,
        preferredMaxBytes: Int,
        hardMaxBytes: Int
    ) -> Data? {
        let effectivePreferredMax = min(preferredMaxBytes, hardMaxBytes)
        let dimensions = [2048, 1600, 1280]
        let qualities: [CGFloat] = [0.80, 0.70, 0.58]
        var fallback: Data?

        for maxDimension in dimensions {
            let preferredMatch: Data? = autoreleasepool {
                guard let scaled = previewImage(from: source, maxDimension: maxDimension) else {
                    return nil
                }
                for quality in qualities {
                    let encodedCandidate: Data? = autoreleasepool {
                        guard let encoded = scaled.jpegData(compressionQuality: quality),
                              !encoded.isEmpty else {
                            return nil
                        }
                        return encoded
                    }
                    guard let encoded = encodedCandidate else {
                        continue
                    }
                    if encoded.count <= effectivePreferredMax {
                        return encoded
                    }
                    if fallback == nil, encoded.count <= hardMaxBytes {
                        fallback = encoded
                    }
                }
                return nil
            }
            if let preferredMatch {
                return preferredMatch
            }
        }
        return fallback
    }

    nonisolated private static func defaultFilename(for mimeType: String) -> String {
        let ext: String
        switch mimeType.lowercased() {
        case "image/png": ext = "png"
        case "image/heic", "image/heif": ext = "heic"
        case "image/gif": ext = "gif"
        case "image/webp": ext = "webp"
        case "video/mp4": ext = "mp4"
        case "video/quicktime": ext = "mov"
        case "video/x-m4v": ext = "m4v"
        case "video/webm": ext = "webm"
        case "application/octet-stream": ext = "bin"
        default: ext = mimeType.lowercased().hasPrefix("video/") ? "mp4" : "jpg"
        }
        return "bang-chung.\(ext)"
    }
}

private enum OccurredTimePreset: String, CaseIterable, Identifiable {
    case morning
    case afternoon
    case evening
    case night

    var id: String { rawValue }

    var shortLabel: String {
        switch self {
        case .morning: "Sáng"
        case .afternoon: "Chiều"
        case .evening: "Tối"
        case .night: "Đêm"
        }
    }

    var timeRangeLabel: String {
        switch self {
        case .morning: "6–12h"
        case .afternoon: "12–18h"
        case .evening: "18–22h"
        case .night: "22–6h"
        }
    }

    var symbolName: String {
        switch self {
        case .morning: "sunrise.fill"
        case .afternoon: "sun.max.fill"
        case .evening: "sunset.fill"
        case .night: "moon.stars.fill"
        }
    }

    var hour: Int {
        switch self {
        case .morning: 9
        case .afternoon: 14
        case .evening: 20
        case .night: 23
        }
    }
}

private enum OccurredAtMode: Equatable {
    case unspecified
    case preset(OccurredTimePreset)
    case custom
}

private enum ReportStep: Int, CaseIterable {
    case category = 0
    case triage = 1
    case details = 2

    var shortTitle: String {
        switch self {
        case .category: "Sự việc"
        case .triage: "Mức độ"
        case .details: "Chi tiết"
        }
    }

    var headingTitle: String {
        switch self {
        case .category: "Chuyện gì xảy ra?"
        case .triage: "Mức độ"
        case .details: "Chi tiết"
        }
    }
}

struct ReportFlowView: View {
    var app: AppState
    var vault: EvidenceVaultStore = EvidenceVaultStore()
    var initialCategory: CaseCategory? = nil
    var initialIsWitness: Bool = false
    var initialImminentDanger: Bool = false
    var initialDescription: String = ""
    var initialVaultItem: VaultItem? = nil
    var onCaseCreated: (CaseItem) -> Void = { _ in }
    var onOpenCase: (CaseItem) -> Void = { _ in }

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dismiss) private var dismiss
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase
    @FocusState private var focusedField: Field?

    @State private var currentStep: ReportStep
    @State private var isEmergencyFlow: Bool
    @State private var isWitness: Bool
    @State private var selectedCategory: CaseCategory?
    @State private var imminentDanger: Bool
    @State private var repeated = false
    @State private var sleepOrSchoolFear = false
    @State private var saveOnly = false
    @State private var description: String
    @State private var incidentLocation: String
    @State private var occurredAtMode: OccurredAtMode = .unspecified
    @State private var customOccurredDate = Date()
    @State private var maxOccurredDate = Date()
    @State private var occurredContextNote = ""

    @State private var selectedPhotoItem: PhotosPickerItem?
    @State private var showsVaultPicker = false
    @State private var pickedEvidence: PickedCaseEvidence?
    @State private var previewImage: UIImage?
    @State private var blurredPreviewImage: UIImage?
    @State private var revealDraftPreview = false
    @State private var attachmentNote = ""
    @State private var sensitiveUnder18: Bool
    @State private var isLoadingPhoto = false
    @State private var mediaLoadGeneration = 0
    @State private var photoErrorMessage: String?
    @State private var vaultLoadTask: Task<Void, Never>?

    @State private var isSubmitting = false
    @State private var submitTask: Task<Void, Never>?
    @State private var submitErrorMessage: String?
    @State private var submitErrorPulse = 0
    @State private var createdCasePendingAttachment: CaseItem?
    @State private var redInterventionCase: CaseItem?
    @State private var redAttachmentFailureMessage: String?
    @State private var showsDialFallbackAlert = false
    @State private var showsDiscardConfirm = false

    private let quickLocationChips: [String] = [
        "Lớp học",
        "Hành lang",
        "Cổng trường",
        "Zalo",
        "Facebook",
        "TikTok"
    ]

    private enum Field: Hashable {
        case description
        case incidentLocation
        case occurredContextNote
        case attachmentNote
    }

    init(
        app: AppState,
        vault: EvidenceVaultStore = EvidenceVaultStore(),
        initialCategory: CaseCategory? = nil,
        initialIsWitness: Bool = false,
        initialImminentDanger: Bool = false,
        initialDescription: String = "",
        initialVaultItem: VaultItem? = nil,
        onCaseCreated: @escaping (CaseItem) -> Void = { _ in },
        onOpenCase: @escaping (CaseItem) -> Void = { _ in }
    ) {
        self.app = app
        self.vault = vault
        self.initialCategory = initialCategory
        self.initialIsWitness = initialIsWitness
        self.initialImminentDanger = initialImminentDanger
        self.initialDescription = initialDescription
        self.initialVaultItem = initialVaultItem
        self.onCaseCreated = onCaseCreated
        self.onOpenCase = onOpenCase

        let resolvedInitialCategory = initialCategory ?? (initialIsWitness ? .witness : nil)
        _isEmergencyFlow = State(initialValue: initialImminentDanger)
        _isWitness = State(initialValue: initialIsWitness)
        _selectedCategory = State(initialValue: resolvedInitialCategory)
        _imminentDanger = State(initialValue: initialImminentDanger)
        _description = State(initialValue: initialDescription)
        _incidentLocation = State(initialValue: initialVaultItem?.platform ?? "")
        _sensitiveUnder18 = State(initialValue: resolvedInitialCategory == .sensitiveMedia)
        let initialStep: ReportStep
        if resolvedInitialCategory != nil && initialVaultItem == nil {
            initialStep = initialImminentDanger ? .details : .triage
        } else {
            initialStep = .category
        }
        _currentStep = State(initialValue: initialStep)
    }

    private var category: CaseCategory {
        selectedCategory ?? .other
    }

    private var isSensitiveCategory: Bool {
        selectedCategory == .sensitiveMedia
    }

    private var effectiveSensitiveUnder18: Bool {
        isSensitiveCategory || sensitiveUnder18
    }

    private var forcesRedLaneBySelection: Bool {
        imminentDanger || selectedCategory == .selfHarm || selectedCategory == .sensitiveMedia
    }

    private var willTriggerRedLane: Bool {
        forcesRedLaneBySelection || effectiveSensitiveUnder18
    }

    private var forcesOrangeLane: Bool {
        category == .physicalAssault || (repeated && sleepOrSchoolFear)
    }

    private var disablesSaveOnly: Bool {
        willTriggerRedLane || forcesOrangeLane
    }

    private var visibleSteps: [ReportStep] {
        isEmergencyFlow ? [.category, .details] : ReportStep.allCases
    }

    private var hasUnsavedDraft: Bool {
        guard redInterventionCase == nil else { return false }
        if createdCasePendingAttachment != nil {
            return true
        }
        let resolvedInitialCategory = initialCategory ?? (initialIsWitness ? .witness : nil)
        let resolvedInitialLocation = initialVaultItem?.platform ?? ""
        let resolvedInitialAttachmentNote = initialVaultItem?.combinedMetadataNote ?? ""
        let categoryChanged = selectedCategory != resolvedInitialCategory
        let textChanged = description.trimmingCharacters(in: .whitespacesAndNewlines)
            != initialDescription.trimmingCharacters(in: .whitespacesAndNewlines)
        let locationChanged = incidentLocation.trimmingCharacters(in: .whitespacesAndNewlines)
            != resolvedInitialLocation.trimmingCharacters(in: .whitespacesAndNewlines)
        let timeChanged = occurredAtMode != .unspecified
            || !occurredContextNote.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        let triageChanged = repeated
            || sleepOrSchoolFear
            || saveOnly
            || (imminentDanger != initialImminentDanger)
            || (isWitness != initialIsWitness)
        let evidenceChanged = (pickedEvidence?.sha256Hash != initialVaultItem?.sha256Hash)
            || (attachmentNote.trimmingCharacters(in: .whitespacesAndNewlines)
                != resolvedInitialAttachmentNote.trimmingCharacters(in: .whitespacesAndNewlines))
        return categoryChanged || textChanged || locationChanged || timeChanged || triageChanged || evidenceChanged
    }

    private var predictedLane: CaseLane {
        CaseTriageClassifier.classifyLane(
            category: category,
            isWitness: isWitness,
            imminentDanger: imminentDanger,
            repeated: repeated,
            sleepOrSchoolFear: sleepOrSchoolFear,
            saveOnly: saveOnly,
            hasSensitiveUnder18Attachment: effectiveSensitiveUnder18
        )
    }

    var body: some View {
        NavigationStack {
            Group {
                if let redCase = redInterventionCase {
                    RedLaneInterventionView(
                        caseItem: redCase,
                        isSensitiveUnder18: effectiveSensitiveUnder18,
                        attachmentFailureMessage: redAttachmentFailureMessage,
                        onOpenCase: {
                            onOpenCase(redCase)
                            dismiss()
                        }
                    )
                } else {
                    reportFormScrollView
                }
            }
            .background(AppTheme.canvasBackground.ignoresSafeArea())
            .navigationTitle(redInterventionCase != nil ? "Hỗ trợ khẩn cấp" : (isEmergencyFlow ? "Báo khẩn cấp" : "Gửi báo cáo"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        if hasUnsavedDraft {
                            showsDiscardConfirm = true
                        } else {
                            dismiss()
                        }
                    } label: {
                        Label("Đóng", systemImage: "xmark")
                    }
                    .disabled(isSubmitting)
                }
            }
        }
        .interactiveDismissDisabled(isSubmitting || hasUnsavedDraft)
        .hotlineFallbackAlert(isPresented: $showsDialFallbackAlert)
        .confirmationDialog(
            createdCasePendingAttachment != nil ? "Đóng khi chưa tải xong bằng chứng?" : "Bỏ bản nháp báo cáo?",
            isPresented: $showsDiscardConfirm,
            titleVisibility: .visible
        ) {
            if let pendingCase = createdCasePendingAttachment {
                Button("Mở hồ sơ \(pendingCase.case_code)") {
                    onOpenCase(pendingCase)
                    dismiss()
                }
                Button("Đóng ngay", role: .destructive) {
                    dismiss()
                }
                Button("Tiếp tục", role: .cancel) {}
            } else {
                Button("Bỏ bản nháp", role: .destructive) {
                    dismiss()
                }
                Button("Tiếp tục viết", role: .cancel) {}
            }
        } message: {
            if let pendingCase = createdCasePendingAttachment {
                Text("Hồ sơ \(pendingCase.case_code) đã tạo nhưng tệp chưa gửi được. Bạn có thể gửi lại hoặc bổ sung sau.")
            } else {
                Text("Nội dung đang viết sẽ bị xóa.")
            }
        }
        .presentationDragIndicator(.visible)
        .sensoryFeedback(.selection, trigger: selectedCategory) { _, _ in
            !(app.session?.prefs.isSilentVibrateEnabled ?? false)
        }
        .sensoryFeedback(.error, trigger: submitErrorPulse) { _, _ in
            !(app.session?.prefs.isSilentVibrateEnabled ?? false)
        }
        .onChange(of: submitErrorMessage) { _, message in
            if let message, !message.isEmpty {
                submitErrorPulse += 1
                AccessibilityNotification.Announcement(message).post()
            }
        }
        .task {
            maxOccurredDate = Date()
            if let initialVaultItem, pickedEvidence == nil {
                await loadPickedVaultItem(initialVaultItem)
            }
        }
        .onChange(of: selectedCategory) { oldCategory, newCategory in
            submitErrorMessage = nil
            if newCategory == .sensitiveMedia {
                sensitiveUnder18 = true
                saveOnly = false
                pickedEvidence?.clearUploadPayload()
                previewImage = nil
                blurredPreviewImage = nil
                revealDraftPreview = false
            } else if oldCategory == .sensitiveMedia {
                sensitiveUnder18 = false
                if let evidence = pickedEvidence,
                   !evidence.hasUploadPayload,
                   evidence.byteCount <= CaseEvidenceSupport.maxUploadBytes {
                    pickedEvidence = nil
                    selectedPhotoItem = nil
                    previewImage = nil
                    blurredPreviewImage = nil
                    revealDraftPreview = false
                    photoErrorMessage = "Tệp cũ không giữ dữ liệu gốc để bảo vệ quyền riêng tư; hãy chọn lại nếu bạn muốn đính kèm tệp."
                }
            }
            if disablesSaveOnly {
                saveOnly = false
            }
        }
        .onChange(of: imminentDanger) { _, _ in
            if disablesSaveOnly {
                saveOnly = false
            }
        }
        .onChange(of: repeated) { _, _ in
            if disablesSaveOnly {
                saveOnly = false
            }
        }
        .onChange(of: sleepOrSchoolFear) { _, _ in
            if disablesSaveOnly {
                saveOnly = false
            }
        }
        .onChange(of: sensitiveUnder18) { _, newValue in
            if newValue {
                pickedEvidence?.clearUploadPayload()
                previewImage = nil
                blurredPreviewImage = nil
                revealDraftPreview = false
                saveOnly = false
            } else if !isSensitiveCategory,
                      let evidence = pickedEvidence,
                      !evidence.hasUploadPayload,
                      evidence.byteCount <= CaseEvidenceSupport.maxUploadBytes {
                pickedEvidence = nil
                selectedPhotoItem = nil
                previewImage = nil
                blurredPreviewImage = nil
                revealDraftPreview = false
                photoErrorMessage = "Tệp cũ không giữ dữ liệu gốc để bảo vệ quyền riêng tư; hãy chọn lại nếu bạn muốn đính kèm tệp."
            }
        }
        .task(id: selectedPhotoItem) {
            await loadPickedPhoto(selectedPhotoItem)
        }
        .onChange(of: scenePhase) { _, newPhase in
            if newPhase != .active {
                revealDraftPreview = false
                if effectiveSensitiveUnder18 {
                    pickedEvidence?.clearUploadPayload()
                    previewImage = nil
                    blurredPreviewImage = nil
                }
            }
        }
        .onChange(of: vault.isUnlocked) { _, unlocked in
            if !unlocked {
                wipeVaultPickedMedia()
            }
        }
        .onDisappear {
            vaultLoadTask?.cancel()
            vaultLoadTask = nil
            submitTask?.cancel()
            submitTask = nil
            clearPickedMedia(clearNote: true)
        }
        .sheet(isPresented: $showsVaultPicker) {
            VaultEvidencePickerSheet(vault: vault) { item in
                vaultLoadTask?.cancel()
                vaultLoadTask = Task { await loadPickedVaultItem(item) }
            }
        }
    }

    private var reportFormScrollView: some View {
        ScrollViewReader { scrollProxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    stepIndicatorBar
                        .id("report-top")
                    stepHeader

                    if isEmergencyFlow && currentStep == .category {
                        honestRedLaneNotice
                    }

                    Group {
                        switch currentStep {
                        case .category:
                            categorySection
                            Divider()
                            witnessSection
                        case .triage:
                            predictedLanePreviewCard
                            if willTriggerRedLane {
                                honestRedLaneNotice
                                    .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                            }
                            Divider()
                            triageSection
                            Divider()
                            saveOnlySection
                        case .details:
                            predictedLanePreviewCard
                            if willTriggerRedLane {
                                honestRedLaneNotice
                                    .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                            }
                            Divider()
                            detailsSection
                            Divider()
                            attachmentSection
                        }
                    }
                    .animation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion), value: willTriggerRedLane)
                }
                .padding(.horizontal, AppLayout.pageHorizontal)
                .padding(.vertical, 20)
                .frame(maxWidth: AppLayout.readingMaxWidth)
                .frame(maxWidth: .infinity)
                .contentShape(Rectangle())
                .onTapGesture {
                    if focusedField != nil {
                        focusedField = nil
                        AppTheme.dismissKeyboard()
                    }
                }
            }
            .onChange(of: currentStep) { _, _ in
                scrollProxy.scrollTo("report-top", anchor: .top)
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .safeAreaInset(edge: .bottom) {
            stickyActionBar
        }
    }

    private var stepHeader: some View {
        let currentIndex = visibleSteps.firstIndex(of: currentStep) ?? 0
        return HStack(alignment: .firstTextBaseline) {
            Text(currentStep.headingTitle)
                .font(AppTheme.title2)
                .foregroundStyle(.primary)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)

            Spacer(minLength: 8)

            Text("\(currentIndex + 1)/\(visibleSteps.count)")
                .font(AppTheme.captionSemibold.monospacedDigit())
                .foregroundStyle(.secondary)
                .accessibilityLabel("Bước \(currentIndex + 1) trên \(visibleSteps.count)")
        }
    }

    private var stepIndicatorBar: some View {
        let currentIndex = visibleSteps.firstIndex(of: currentStep) ?? 0

        return HStack(spacing: 8) {
            ForEach(visibleSteps, id: \.rawValue) { step in
                let index = visibleSteps.firstIndex(of: step) ?? 0
                let isReached = index <= currentIndex
                let canJump = createdCasePendingAttachment == nil &&
                    (step == .category || selectedCategory != nil)

                Button {
                    guard canJump else { return }
                    setStep(step)
                } label: {
                    Capsule()
                        .fill(isReached ? AppTheme.accentText : AppTheme.pillTrackBackground)
                        .frame(height: 5)
                        .frame(maxWidth: .infinity, minHeight: AppLayout.minTouchTarget)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(!canJump || isSubmitting)
                .accessibilityLabel("Bước \(index + 1): \(step.shortTitle)")
                .accessibilityValue(step == currentStep ? "Đang chọn" : (isReached ? "Đã qua" : "Chưa mở"))
                .accessibilityAddTraits(step == currentStep ? .isSelected : [])
            }
        }
        .animation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion), value: currentStep)
    }

    private func setStep(_ next: ReportStep) {
        submitErrorMessage = nil
        withAnimation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion)) {
            currentStep = next
        }
    }

    private var stickyActionBar: some View {
        VStack(spacing: 10) {
            if let submitErrorMessage {
                NoticeBanner(
                    symbol: "exclamationmark.triangle.fill",
                    tint: AppTheme.statusCritical,
                    text: submitErrorMessage,
                    onDismiss: {
                        self.submitErrorMessage = nil
                    }
                )
            }

            if let pendingCase = createdCasePendingAttachment {
                Button {
                    startSubmit()
                } label: {
                    HStack(spacing: 8) {
                        if isSubmitting {
                            ProgressView()
                                .tint(.white)
                                .accessibilityHidden(true)
                        } else {
                            Image(systemName: pickedEvidence == nil ? "arrow.right.circle.fill" : "arrow.clockwise")
                                .accessibilityHidden(true)
                        }
                        Text(pickedEvidence == nil ? "Mở hồ sơ \(pendingCase.case_code)" : "Gửi lại bằng chứng")
                            .font(AppTheme.action)
                    }
                    .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                    .appButtonContentPadding()
                }
                .appProminentCapsuleButton(
                    reduceTransparency: reduceTransparency,
                    increasedContrast: contrast == .increased
                )
                .disabled(isSubmitting || isLoadingPhoto)

                Button {
                    onOpenCase(pendingCase)
                    dismiss()
                } label: {
                    Text("Mở hồ sơ \(pendingCase.case_code) (bỏ qua tệp)")
                        .font(AppTheme.detailSemibold)
                        .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                        .appButtonContentPadding()
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)
                .disabled(isSubmitting)
            } else {
                switch currentStep {
                case .category:
                    if isEmergencyFlow {
                        Button {
                            startSubmit()
                        } label: {
                            HStack(spacing: 8) {
                                if isSubmitting {
                                    ProgressView()
                                        .tint(.white)
                                        .accessibilityHidden(true)
                                } else {
                                    Image(systemName: "exclamationmark.octagon.fill")
                                        .accessibilityHidden(true)
                                }
                                Text(isSubmitting ? "Đang gửi…" : "Gửi khẩn cấp")
                                    .font(AppTheme.action)
                            }
                            .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                            .appButtonContentPadding()
                        }
                        .appProminentCapsuleButton(
                            tint: AppTheme.prominentRedFill,
                            reduceTransparency: reduceTransparency,
                            increasedContrast: contrast == .increased
                        )
                        .disabled(selectedCategory == nil || isSubmitting || isLoadingPhoto)

                        Button {
                            setStep(.details)
                        } label: {
                            Label("Thêm chi tiết", systemImage: "photo.badge.plus")
                                .font(AppTheme.detailSemibold)
                                .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                                .appButtonContentPadding()
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.capsule)
                        .disabled(selectedCategory == nil || isSubmitting)
                    } else {
                        Button {
                            setStep(.triage)
                        } label: {
                            HStack(spacing: 8) {
                                Text("Tiếp tục")
                                    .font(AppTheme.action)
                                Image(systemName: "arrow.right")
                                    .font(.body.weight(.semibold))
                                    .accessibilityHidden(true)
                            }
                            .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                            .appButtonContentPadding()
                        }
                        .appProminentCapsuleButton(
                            reduceTransparency: reduceTransparency,
                            increasedContrast: contrast == .increased
                        )
                        .disabled(selectedCategory == nil)
                    }

                case .triage:
                    Button {
                        startSubmit()
                    } label: {
                        HStack(spacing: 8) {
                            if isSubmitting {
                                ProgressView()
                                    .tint(.white)
                                    .accessibilityHidden(true)
                            } else {
                                Image(systemName: willTriggerRedLane ? "exclamationmark.octagon.fill" : "paperplane.fill")
                                    .accessibilityHidden(true)
                            }
                            Text(isSubmitting ? "Đang gửi…" : (willTriggerRedLane ? "Gửi khẩn cấp" : "Gửi báo cáo"))
                                .font(AppTheme.action)
                        }
                        .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                        .appButtonContentPadding()
                    }
                    .appProminentCapsuleButton(
                        tint: willTriggerRedLane ? AppTheme.prominentRedFill : AppTheme.prominentAccentFill,
                        reduceTransparency: reduceTransparency,
                        increasedContrast: contrast == .increased
                    )
                    .disabled(isSubmitting || isLoadingPhoto)

                    HStack(spacing: 10) {
                        Button {
                            setStep(.category)
                        } label: {
                            Image(systemName: "chevron.left")
                                .font(.body.weight(.semibold))
                                .frame(width: 50, height: 50)
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.circle)
                        .disabled(isSubmitting)
                        .accessibilityLabel("Quay lại bước Sự việc")

                        Button {
                            setStep(.details)
                        } label: {
                            Label("Thêm chi tiết", systemImage: "photo.badge.plus")
                                .font(AppTheme.detailSemibold)
                                .frame(maxWidth: .infinity, minHeight: AppLayout.secondaryButtonMinHeight)
                                .appButtonContentPadding()
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.capsule)
                        .disabled(isSubmitting)
                    }

                case .details:
                    HStack(spacing: 10) {
                        Button {
                            setStep(isEmergencyFlow ? .category : .triage)
                        } label: {
                            Image(systemName: "chevron.left")
                                .font(.body.weight(.semibold))
                                .frame(width: 50, height: 50)
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.circle)
                        .disabled(isSubmitting)
                        .accessibilityLabel("Quay lại bước trước")

                        Button {
                            startSubmit()
                        } label: {
                            HStack(spacing: 8) {
                                if isSubmitting {
                                    ProgressView()
                                        .tint(.white)
                                        .accessibilityHidden(true)
                                } else {
                                    Image(systemName: willTriggerRedLane ? "exclamationmark.octagon.fill" : "paperplane.fill")
                                        .accessibilityHidden(true)
                                }
                                Text(isSubmitting ? "Đang gửi…" : submitButtonTitle)
                                    .font(AppTheme.action)
                            }
                            .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                            .appButtonContentPadding()
                        }
                        .appProminentCapsuleButton(
                            tint: willTriggerRedLane ? AppTheme.prominentRedFill : AppTheme.prominentAccentFill,
                            reduceTransparency: reduceTransparency,
                            increasedContrast: contrast == .increased
                        )
                        .disabled(selectedCategory == nil || isSubmitting || isLoadingPhoto)
                    }
                }
            }
        }
        .frame(maxWidth: AppLayout.readingMaxWidth)
        .frame(maxWidth: .infinity)
        .padding(.horizontal, AppLayout.pageHorizontal)
        .padding(.top, 12)
        .padding(.bottom, 14)
        .background(.bar)
        .overlay(alignment: .top) {
            Divider()
        }
    }

    private var witnessSection: some View {
        Toggle("Báo hộ bạn", isOn: $isWitness)
            .font(AppTheme.bodyMedium)
            .tint(AppTheme.accent)
            .disabled(createdCasePendingAttachment != nil)
            .padding(.vertical, 6)
    }

    private var categorySection: some View {
        let categories = CaseCategory.allCases
        let lastCategoryID = categories.last?.id

        return VStack(spacing: 0) {
            ForEach(categories) { option in
                categorySelectionRow(option)

                if option.id != lastCategoryID {
                    Divider()
                        .padding(.leading, 52)
                }
            }
        }
    }

    private func categorySelectionRow(_ option: CaseCategory) -> some View {
        let isSelected = selectedCategory == option
        let highlightTint = option.accentColor

        return Button {
            withAnimation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion)) {
                if isSelected {
                    selectedCategory = nil
                } else {
                    selectedCategory = option
                    if option == .witness {
                        isWitness = true
                    }
                }
            }
        } label: {
            HStack(spacing: 14) {
                IconBadge(
                    symbol: option.symbolName,
                    tint: highlightTint,
                    size: 38,
                    cornerRadius: 10
                )

                Text(option.label)
                    .font(AppTheme.font(.body, weight: isSelected ? .semibold : .medium))
                    .foregroundStyle(.primary)
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)

                Spacer(minLength: 8)

                if isSelected {
                    Image(systemName: "checkmark")
                        .font(.body.weight(.semibold))
                        .foregroundStyle(highlightTint)
                        .accessibilityHidden(true)
                }
            }
            .padding(.vertical, 13)
            .frame(maxWidth: .infinity, minHeight: 58, alignment: .leading)
            .background {
                if isSelected {
                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                        .fill(highlightTint.opacity(0.08))
                        .padding(.horizontal, -10)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(createdCasePendingAttachment != nil)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }

    private var triageSection: some View {
        VStack(spacing: 0) {
            triageQuestionRow(
                question: "Đang gặp nguy hiểm lúc này?",
                selection: $imminentDanger,
                yesTint: AppTheme.laneRed
            )

            Divider()

            triageQuestionRow(
                question: "Xảy ra lặp lại nhiều ngày?",
                selection: $repeated,
                yesTint: AppTheme.laneOrange
            )

            Divider()

            triageQuestionRow(
                question: "Mất ngủ hoặc sợ đến trường?",
                selection: $sleepOrSchoolFear,
                yesTint: AppTheme.laneOrange
            )
        }
    }

    private func triageQuestionRow(
        question: String,
        selection: Binding<Bool>,
        yesTint: Color
    ) -> some View {
        Toggle(isOn: selection) {
            Text(question)
                .font(AppTheme.body)
                .fixedSize(horizontal: false, vertical: true)
        }
        .tint(yesTint)
        .padding(.vertical, 12)
        .disabled(createdCasePendingAttachment != nil)
    }

    private var predictedLanePreviewCard: some View {
        let orderedLanes: [(lane: CaseLane, shortName: String)] = [
            (.green, "Lưu"),
            (.yellow, "Theo dõi"),
            (.orange, "Ưu tiên"),
            (.red, "Khẩn cấp")
        ]

        return VStack(alignment: .leading, spacing: 10) {
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    predictedLaneTitleLabel
                    Spacer(minLength: 8)
                    predictedLaneSLALabel
                }

                VStack(alignment: .leading, spacing: 4) {
                    predictedLaneTitleLabel
                    predictedLaneSLALabel
                }
            }

            HStack(spacing: 6) {
                ForEach(orderedLanes, id: \.lane) { entry in
                    let isReached = entry.lane.severityLevel <= predictedLane.severityLevel
                    let isActive = entry.lane == predictedLane

                    VStack(spacing: 5) {
                        Capsule()
                            .fill(isReached ? entry.lane.color : AppTheme.pillTrackBackground)
                            .frame(height: 5)
                            .frame(maxWidth: .infinity)
                        if dynamicTypeSize < .xxLarge {
                            Text(entry.shortName)
                                .font(AppTheme.font(.caption, weight: isActive ? .semibold : .regular))
                                .foregroundStyle(isActive ? entry.lane.color : .secondary)
                                .lineLimit(1)
                                .minimumScaleFactor(0.8)
                        }
                    }
                    .frame(maxWidth: .infinity)
                }
            }
            .accessibilityHidden(true)
        }
        .padding(.vertical, 4)
        .animation(AppTheme.motion(AppTheme.snappySpring, reduceMotion: reduceMotion), value: predictedLane)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Mức ưu tiên dự kiến: \(predictedLane.label), \(predictedLane.slaExpectationText)")
    }

    private var predictedLaneTitleLabel: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: predictedLane.symbolName)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(predictedLane.color)
                .accessibilityHidden(true)

            Text(predictedLane.label)
                .font(AppTheme.action)
                .foregroundStyle(predictedLane.color)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private var predictedLaneSLALabel: some View {
        Text(predictedLane.slaExpectationText)
            .font(AppTheme.caption)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }

    private var honestRedLaneNotice: some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)

        return VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: "exclamationmark.octagon.fill")
                    .foregroundStyle(AppTheme.laneRed)
                    .accessibilityHidden(true)
                Text("Báo cáo khẩn cấp")
                    .font(AppTheme.action)
                    .foregroundStyle(AppTheme.laneRed)
                    .accessibilityAddTraits(.isHeader)
            }

            Text("Báo tư vấn viên trực ngay. Mã vẫn ẩn danh với trường.")
                .font(AppTheme.detail)
                .foregroundStyle(.primary)
                .fixedSize(horizontal: false, vertical: true)

            let callButton = Button {
                if let url = URL(string: "tel://111") {
                    openURL(url) { accepted in
                        if !accepted {
                            showsDialFallbackAlert = true
                        }
                    }
                } else {
                    showsDialFallbackAlert = true
                }
            } label: {
                Label("Gọi 111", systemImage: "phone.fill")
                    .font(AppTheme.detailSemibold.monospacedDigit())
                    .frame(maxWidth: .infinity, minHeight: 44)
            }
            .buttonStyle(.borderedProminent)
            .buttonBorderShape(.capsule)
            .tint(AppTheme.prominentRedFill)
            .accessibilityLabel("Gọi Tổng đài 111 miễn phí 24/7")

            let normalButton = Button {
                withAnimation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion)) {
                    isEmergencyFlow = false
                    imminentDanger = false
                }
            } label: {
                Text("Báo thường")
                    .font(AppTheme.detailSemibold)
                    .foregroundStyle(AppTheme.accentText)
                    .padding(.horizontal, 14)
                    .frame(maxWidth: dynamicTypeSize.isAccessibilitySize ? .infinity : nil, minHeight: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(isSubmitting)

            if dynamicTypeSize.isAccessibilitySize {
                VStack(spacing: 8) {
                    callButton
                    if isEmergencyFlow && createdCasePendingAttachment == nil {
                        normalButton
                    }
                }
            } else {
                HStack(spacing: 10) {
                    callButton
                    if isEmergencyFlow && createdCasePendingAttachment == nil {
                        normalButton
                    }
                }
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(AppTheme.urgentSurfaceBackground, in: shape)
        .overlay {
            if contrast == .increased {
                shape
                    .strokeBorder(AppTheme.laneRed.opacity(0.55), lineWidth: 1)
                    .allowsHitTesting(false)
            }
        }
    }

    private var saveOnlySection: some View {
        let saveOnlyBinding = Binding<Bool>(
            get: { disablesSaveOnly ? false : saveOnly },
            set: { newValue in
                if !disablesSaveOnly {
                    saveOnly = newValue
                }
            }
        )

        return Toggle(isOn: saveOnlyBinding) {
            VStack(alignment: .leading, spacing: 2) {
                Text("Chỉ lưu hồ sơ")
                    .font(AppTheme.bodyMedium)
                Text(disablesSaveOnly ? "Không dùng với mức này" : "Chưa cần can thiệp ngay")
                    .font(AppTheme.caption)
                    .foregroundStyle(.secondary)
            }
        }
        .tint(AppTheme.laneGreen)
        .disabled(disablesSaveOnly || createdCasePendingAttachment != nil)
        .padding(.vertical, 6)
    }

    private var detailsSection: some View {
        VStack(alignment: .leading, spacing: 18) {
            VStack(alignment: .leading, spacing: 8) {
                Text("Mô tả")
                    .font(AppTheme.detailSemibold)
                    .foregroundStyle(.secondary)

                TextField(
                    "Kể ngắn gọn chuyện đã xảy ra…",
                    text: $description,
                    axis: .vertical
                )
                .lineLimit(3...6)
                .focused($focusedField, equals: .description)
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .appInputField(isFocused: focusedField == .description, cornerRadius: 14)
                .disabled(createdCasePendingAttachment != nil)
                .onChange(of: description) { _, newValue in
                    let capped = EvidenceVaultStore.cappedUnicodeScalars(newValue, maxCount: 8000)
                    if capped != newValue {
                        description = capped
                    }
                }
            }

            VStack(alignment: .leading, spacing: 8) {
                Text("Địa điểm")
                    .font(AppTheme.detailSemibold)
                    .foregroundStyle(.secondary)

                let locationColumns = if dynamicTypeSize >= .accessibility2 {
                    [GridItem(.flexible(), spacing: 8)]
                } else if dynamicTypeSize >= .xLarge {
                    [GridItem(.flexible(), spacing: 8), GridItem(.flexible(), spacing: 8)]
                } else {
                    Array(repeating: GridItem(.flexible(), spacing: 8), count: 3)
                }

                LazyVGrid(columns: locationColumns, spacing: 8) {
                    ForEach(quickLocationChips, id: \.self) { chipName in
                        let isSelected = incidentLocation.trimmingCharacters(in: .whitespacesAndNewlines) == chipName
                        Button {
                            incidentLocation = isSelected ? "" : chipName
                        } label: {
                            Text(chipName)
                                .font(AppTheme.captionMedium)
                                .multilineTextAlignment(.center)
                                .fixedSize(horizontal: false, vertical: true)
                                .frame(maxWidth: .infinity, minHeight: 44)
                                .padding(.horizontal, 10)
                                .padding(.vertical, 8)
                                .background(
                                    isSelected ? AppTheme.accent.opacity(0.14) : Color(.secondarySystemFill),
                                    in: Capsule()
                                )
                                .foregroundStyle(isSelected ? AppTheme.accentText : .primary)
                        }
                        .buttonStyle(CardPressButtonStyle())
                        .disabled(createdCasePendingAttachment != nil)
                        .accessibilityAddTraits(isSelected ? .isSelected : [])
                    }
                }

                TextField(
                    "Lớp học, hành lang, Zalo…",
                    text: $incidentLocation
                )
                .submitLabel(.next)
                .onSubmit {
                    focusedField = .occurredContextNote
                }
                .focused($focusedField, equals: .incidentLocation)
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .appInputField(isFocused: focusedField == .incidentLocation, cornerRadius: 14)
                .disabled(createdCasePendingAttachment != nil)
                .onChange(of: incidentLocation) { _, newValue in
                    if submitErrorMessage != nil {
                        submitErrorMessage = nil
                    }
                    let capped = EvidenceVaultStore.cappedUnicodeScalars(newValue, maxCount: 500)
                    if capped != newValue {
                        incidentLocation = capped
                    }
                }
            }

            VStack(alignment: .leading, spacing: 8) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text("Thời điểm")
                        .font(AppTheme.detailSemibold)
                        .foregroundStyle(.secondary)

                    Spacer(minLength: 8)

                    Button {
                        if occurredAtMode == .custom {
                            occurredAtMode = .unspecified
                        } else {
                            maxOccurredDate = Date()
                            if customOccurredDate > maxOccurredDate {
                                customOccurredDate = maxOccurredDate
                            }
                            occurredAtMode = .custom
                        }
                    } label: {
                        Text(occurredAtMode == .custom ? "Bỏ giờ cụ thể" : "Giờ cụ thể")
                            .font(AppTheme.captionSemibold)
                            .foregroundStyle(occurredAtMode == .custom ? .secondary : AppTheme.accentText)
                            .frame(minHeight: AppLayout.minTouchTarget)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(createdCasePendingAttachment != nil)
                }

                let timeColumns = if dynamicTypeSize.isAccessibilitySize {
                    [GridItem(.flexible(), spacing: 8), GridItem(.flexible(), spacing: 8)]
                } else {
                    Array(repeating: GridItem(.flexible(), spacing: 8), count: 4)
                }

                LazyVGrid(columns: timeColumns, spacing: 8) {
                    ForEach(OccurredTimePreset.allCases) { preset in
                        let isSelected = occurredAtMode == .preset(preset)
                        Button {
                            occurredAtMode = isSelected ? .unspecified : .preset(preset)
                        } label: {
                            Text(preset.shortLabel)
                                .font(AppTheme.captionMedium)
                                .frame(maxWidth: .infinity, minHeight: 44)
                                .padding(.horizontal, 8)
                                .background(
                                    isSelected ? AppTheme.accent.opacity(0.14) : Color(.secondarySystemFill),
                                    in: Capsule()
                                )
                                .foregroundStyle(isSelected ? AppTheme.accentText : .primary)
                        }
                        .buttonStyle(CardPressButtonStyle())
                        .accessibilityLabel("\(preset.shortLabel), \(preset.timeRangeLabel)")
                        .accessibilityAddTraits(isSelected ? .isSelected : [])
                    }
                }
                .disabled(createdCasePendingAttachment != nil)

                if case .preset(let preset) = occurredAtMode {
                    Text(resolvedPresetCaption(for: preset))
                        .font(AppTheme.caption.monospacedDigit())
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                        .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                } else if occurredAtMode == .custom {
                    DatePicker(
                        "Ngày và giờ",
                        selection: $customOccurredDate,
                        in: ...maxOccurredDate,
                        displayedComponents: [.date, .hourAndMinute]
                    )
                    .environment(\.locale, Locale(identifier: "vi_VN"))
                    .disabled(createdCasePendingAttachment != nil)
                    .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                }

                TextField(
                    "Ghi chú thời điểm (tùy chọn)",
                    text: $occurredContextNote
                )
                .submitLabel(pickedEvidence != nil ? .next : .done)
                .onSubmit {
                    focusedField = pickedEvidence != nil ? .attachmentNote : nil
                }
                .focused($focusedField, equals: .occurredContextNote)
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .appInputField(isFocused: focusedField == .occurredContextNote, cornerRadius: 14)
                .disabled(createdCasePendingAttachment != nil)
                .onChange(of: occurredContextNote) { _, newValue in
                    if submitErrorMessage != nil {
                        submitErrorMessage = nil
                    }
                    let capped = EvidenceVaultStore.cappedUnicodeScalars(newValue, maxCount: 128)
                    if capped != newValue {
                        occurredContextNote = capped
                    }
                }
            }
            .animation(AppTheme.motion(AppTheme.gentleSpring, reduceMotion: reduceMotion), value: occurredAtMode)
        }
    }

    private var attachmentSection: some View {
        let sensitiveBinding = Binding<Bool>(
            get: { effectiveSensitiveUnder18 },
            set: { newValue in
                if !isSensitiveCategory {
                    sensitiveUnder18 = newValue
                }
            }
        )

        return VStack(alignment: .leading, spacing: 12) {
            Text("Bằng chứng")
                .font(AppTheme.action)
                .accessibilityAddTraits(.isHeader)

            Toggle(isOn: sensitiveBinding) {
                Text("Ảnh/clip nhạy cảm dưới 18 tuổi")
                    .font(AppTheme.bodyMedium)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .tint(AppTheme.laneRed)
            .disabled(isSensitiveCategory || isSubmitting || isLoadingPhoto)

            if effectiveSensitiveUnder18 {
                NoticeBanner(
                    symbol: "hand.raised.fill",
                    tint: AppTheme.laneRed,
                    text: CaseEvidenceSupport.sensitivePrivacyReminder
                )
                if !isSensitiveCategory {
                    Text("Tự chuyển sang mức Khẩn cấp.")
                        .font(AppTheme.caption)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }

            let pickerTitle = pickedEvidence == nil ? "Từ thư viện" : "Đổi tệp"
            let pickerButtonFont = AppTheme.detailSemibold
            let pickerLayout = dynamicTypeSize.isAccessibilitySize
                ? AnyLayout(VStackLayout(spacing: 8))
                : AnyLayout(HStackLayout(spacing: 8))
            pickerLayout {
                PhotosPicker(
                    selection: $selectedPhotoItem,
                    matching: .any(of: [.images, .videos]),
                    photoLibrary: .shared()
                ) {
                    Label(
                        pickerTitle,
                        systemImage: "photo.on.rectangle.angled"
                    )
                    .font(pickerButtonFont)
                    .frame(maxWidth: .infinity, minHeight: 46)
                    .appButtonContentPadding(vertical: 4, horizontal: 6)
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)
                .disabled(isLoadingPhoto || isSubmitting)

                Button {
                    showsVaultPicker = true
                } label: {
                    Label("Từ Két", systemImage: "lock.doc.fill")
                        .font(AppTheme.detailSemibold)
                        .frame(maxWidth: .infinity, minHeight: 46)
                        .appButtonContentPadding(vertical: 4, horizontal: 6)
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)
                .disabled(isLoadingPhoto || isSubmitting)
            }

            if isLoadingPhoto {
                HStack(spacing: 8) {
                    ProgressView()
                        .accessibilityHidden(true)
                    Text("Đang kiểm tra tệp…")
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                }
            }

            if let photoErrorMessage {
                NoticeBanner(
                    symbol: "exclamationmark.triangle.fill",
                    tint: AppTheme.statusWarning,
                    text: photoErrorMessage
                )
            }

            if let evidence = pickedEvidence {
                Divider()

                VStack(alignment: .leading, spacing: 10) {
                    if !effectiveSensitiveUnder18, let previewImage {
                        ZStack(alignment: .topTrailing) {
                            ProtectedEvidenceImage(
                                image: previewImage,
                                isRevealed: revealDraftPreview,
                                blurredImage: blurredPreviewImage,
                                blurRadius: 24,
                                blurredHeight: 180,
                                maxRevealedHeight: 180,
                                cornerRadius: 12
                            )
                            .accessibilityElement(children: .ignore)
                            .accessibilityLabel(
                                revealDraftPreview
                                    ? (evidence.isVideo ? "Hình thu nhỏ video bằng chứng đã chọn" : "Ảnh bằng chứng đã chọn")
                                    : (evidence.isVideo ? "Hình thu nhỏ video đang được làm mờ để bảo vệ bạn" : "Ảnh bằng chứng đang được làm mờ để bảo vệ bạn")
                            )

                            Button {
                                revealDraftPreview.toggle()
                            } label: {
                                Image(systemName: revealDraftPreview ? "eye.slash.fill" : "eye.fill")
                                    .font(.callout.weight(.semibold))
                                    .foregroundStyle(.white)
                                    .frame(width: 44, height: 44)
                                    .background(Color.black.opacity(0.62), in: Circle())
                                    .overlay {
                                        Circle()
                                            .strokeBorder(Color.white.opacity(0.24), lineWidth: 1)
                                            .allowsHitTesting(false)
                                    }
                            }
                            .buttonStyle(.plain)
                            .padding(8)
                            .accessibilityLabel(
                                revealDraftPreview
                                    ? (evidence.isVideo ? "Làm mờ hình thu nhỏ video lại" : "Làm mờ ảnh lại")
                                    : (evidence.isVideo ? "Hiện hình thu nhỏ video tạm thời" : "Hiện ảnh tạm thời")
                            )
                        }
                        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                    }

                    let mediaKindLabel = evidence.isVideo ? "Video" : "Ảnh"
                    let mediaSymbol = evidence.isVideo ? "video.fill" : "photo.fill"
                    let metadataSuffix = (!effectiveSensitiveUnder18 && !evidence.hasUploadPayload)
                        ? " · Không gửi tệp gốc"
                        : ""

                    HStack(spacing: 8) {
                        Label(
                            "\(mediaKindLabel) · \(CaseEvidenceSupport.formattedByteCount(evidence.byteCount))\(metadataSuffix)",
                            systemImage: mediaSymbol
                        )
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 8)
                        removePickedPhotoButton
                    }

                    TextField(
                        "Ghi chú bằng chứng",
                        text: $attachmentNote
                    )
                    .submitLabel(.done)
                    .onSubmit {
                        focusedField = nil
                    }
                    .focused($focusedField, equals: .attachmentNote)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 12)
                    .appInputField(isFocused: focusedField == .attachmentNote, cornerRadius: 14)
                    .onChange(of: attachmentNote) { _, newValue in
                        if submitErrorMessage != nil {
                            submitErrorMessage = nil
                        }
                        let capped = EvidenceVaultStore.cappedUnicodeScalars(newValue, maxCount: 950)
                        if capped != newValue {
                            attachmentNote = capped
                        }
                    }
                }
            }
        }
    }

    private var submitButtonTitle: String {
        if let pendingCase = createdCasePendingAttachment {
            return pickedEvidence == nil ? "Mở hồ sơ \(pendingCase.case_code)" : "Gửi lại bằng chứng"
        }
        return willTriggerRedLane ? "Gửi khẩn cấp" : "Gửi báo cáo"
    }

    private func resolvedPresetCaption(for preset: OccurredTimePreset) -> String {
        let now = Date()
        let resolved = OccurredAtFormatter.dateForTimeBucketPreset(
            hour: preset.hour,
            referenceDate: now,
            timeZone: OccurredAtFormatter.vietnamTimeZone
        )
        let calendar = OccurredAtFormatter.vietnamCalendar
        let dayLabel: String
        if calendar.isDate(resolved, inSameDayAs: now) {
            dayLabel = "Hôm nay"
        } else if let yesterday = calendar.date(byAdding: .day, value: -1, to: now),
                  calendar.isDate(resolved, inSameDayAs: yesterday) {
            dayLabel = "Hôm qua"
        } else {
            let day = calendar.component(.day, from: resolved)
            let month = calendar.component(.month, from: resolved)
            dayLabel = String(format: "%02d/%02d", day, month)
        }
        let hourText = String(format: "%02d:00", preset.hour)
        return "\(dayLabel) · khoảng \(hourText)"
    }

    private var removePickedPhotoButton: some View {
        Button(role: .destructive) {
            clearPickedMedia(clearNote: false)
        } label: {
            Image(systemName: "trash")
                .font(.callout.weight(.semibold))
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .disabled(isSubmitting)
        .accessibilityLabel("Bỏ tệp đã chọn")
    }

    private func loadPickedPhoto(_ item: PhotosPickerItem?) async {
        guard let item else { return }
        vaultLoadTask?.cancel()
        vaultLoadTask = nil
        mediaLoadGeneration += 1
        let generation = mediaLoadGeneration
        isLoadingPhoto = true
        photoErrorMessage = nil
        defer {
            if mediaLoadGeneration == generation {
                isLoadingPhoto = false
            }
            if selectedPhotoItem == item {
                selectedPhotoItem = nil
            }
        }

        do {
            let retainBytes = !effectiveSensitiveUnder18
            let (loaded, preview, blurred) = try await CaseEvidenceSupport.load(from: item, retainRawData: retainBytes)
            guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background else { return }
            if !retainBytes && !effectiveSensitiveUnder18 {
                pickedEvidence = nil
                previewImage = nil
                blurredPreviewImage = nil
                revealDraftPreview = false
                photoErrorMessage = "Tệp cũ không giữ dữ liệu gốc để bảo vệ quyền riêng tư; hãy chọn lại nếu bạn muốn đính kèm tệp."
                return
            }

            var finalized = loaded
            if effectiveSensitiveUnder18 {
                finalized.clearUploadPayload()
            }
            pickedEvidence = finalized
            revealDraftPreview = false
            previewImage = effectiveSensitiveUnder18 ? nil : preview
            blurredPreviewImage = effectiveSensitiveUnder18 ? nil : blurred
            if effectiveSensitiveUnder18 {
                saveOnly = false
            }
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background else { return }
            pickedEvidence = nil
            previewImage = nil
            blurredPreviewImage = nil
            photoErrorMessage = error.localizedDescription
        }
    }

    private func clearPickedMedia(clearNote: Bool = false) {
        mediaLoadGeneration += 1
        vaultLoadTask?.cancel()
        vaultLoadTask = nil
        isLoadingPhoto = false
        selectedPhotoItem = nil
        pickedEvidence = nil
        previewImage = nil
        blurredPreviewImage = nil
        revealDraftPreview = false
        if clearNote {
            attachmentNote = ""
        }
        photoErrorMessage = nil
    }

    private func wipeVaultPickedMedia() {
        let hadVaultTask = vaultLoadTask != nil
        if hadVaultTask {
            mediaLoadGeneration += 1
            vaultLoadTask?.cancel()
            vaultLoadTask = nil
            isLoadingPhoto = false
        }
        guard pickedEvidence?.isFromVault == true else { return }
        mediaLoadGeneration += 1
        pickedEvidence?.clearUploadPayload()
        pickedEvidence = nil
        previewImage = nil
        blurredPreviewImage = nil
        revealDraftPreview = false
        photoErrorMessage = nil
    }

    private func applyVaultItemMetadataIfEmpty(from item: VaultItem) {
        if incidentLocation.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
           !item.platform.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            incidentLocation = item.platform
        }
        if attachmentNote.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            attachmentNote = item.combinedMetadataNote
        }
    }

    private func loadPickedVaultItem(_ item: VaultItem) async {
        guard vault.isUnlocked else { return }
        mediaLoadGeneration += 1
        let generation = mediaLoadGeneration
        photoErrorMessage = nil
        selectedPhotoItem = nil

        if effectiveSensitiveUnder18 {
            isLoadingPhoto = false
            applyVaultItemMetadataIfEmpty(from: item)
            pickedEvidence = PickedCaseEvidence(
                uploadData: nil,
                mimeType: item.mimeType,
                filename: item.filename,
                sha256Hash: item.sha256Hash,
                byteCount: 0,
                isFromVault: true
            )
            previewImage = nil
            blurredPreviewImage = nil
            revealDraftPreview = false
            saveOnly = false
            return
        }

        isLoadingPhoto = true
        defer {
            if mediaLoadGeneration == generation {
                isLoadingPhoto = false
            }
        }

        do {
            let preparedEvidence: PickedCaseEvidence
            if item.isVideo {
                let estimatedBytes = try await vault.estimatedPlaintextByteCountAsync(for: item)
                guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background, vault.isUnlocked else { return }
                if estimatedBytes > CaseEvidenceSupport.maxRawVideoCompressionBytes {
                    applyVaultItemMetadataIfEmpty(from: item)
                    pickedEvidence = PickedCaseEvidence(
                        uploadData: nil,
                        mimeType: item.mimeType,
                        filename: item.filename,
                        sha256Hash: item.sha256Hash,
                        byteCount: estimatedBytes,
                        isFromVault: true
                    )
                    previewImage = nil
                    blurredPreviewImage = nil
                    photoErrorMessage = "Tệp trong Két vượt quá 5 MB; khi gửi báo cáo sẽ chỉ đính kèm ghi chú và mã đối chiếu SHA-256."
                    return
                }
                preparedEvidence = PickedCaseEvidence(
                    uploadData: nil,
                    mimeType: item.mimeType,
                    filename: item.filename,
                    sha256Hash: item.sha256Hash,
                    byteCount: estimatedBytes,
                    isFromVault: true,
                    vaultSourceItem: item
                )
            } else {
                let preparedOutcome: (evidence: PickedCaseEvidence?, originalByteCount: Int) = try await {
                    let data = try await vault.decryptedImageDataAsync(for: item)
                    guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background, vault.isUnlocked else {
                        throw CancellationError()
                    }
                    let originalCount = data.count
                    let preparedImage = await EvidenceVaultStore.runDetachedCancellable(priority: .userInitiated) {
                        CaseEvidenceSupport.prepareVaultImageForUpload(
                            data: data,
                            mimeType: item.mimeType,
                            filename: item.filename,
                            sha256Hash: item.sha256Hash
                        )
                    }
                    return (preparedImage, originalCount)
                }()
                guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background, vault.isUnlocked else { return }
                guard let preparedImage = preparedOutcome.evidence else {
                    applyVaultItemMetadataIfEmpty(from: item)
                    pickedEvidence = PickedCaseEvidence(
                        uploadData: nil,
                        mimeType: item.mimeType,
                        filename: item.filename,
                        sha256Hash: item.sha256Hash,
                        byteCount: preparedOutcome.originalByteCount,
                        isFromVault: true
                    )
                    previewImage = nil
                    blurredPreviewImage = nil
                    photoErrorMessage = "Tệp trong Két vượt quá 5 MB; khi gửi báo cáo sẽ chỉ đính kèm ghi chú và mã đối chiếu SHA-256."
                    return
                }
                preparedEvidence = preparedImage
            }

            let cachedBlurred = vault.cachedBlurredThumbnail(for: item.id, maxDimension: 420)
            let preview: UIImage?
            let blurred: UIImage?
            if item.isVideo {
                if let cachedPoster = vault.cachedThumbnail(for: item.id, maxDimension: EvidenceVaultStore.persistedVideoPosterDimension) {
                    preview = cachedPoster
                } else {
                    preview = try? await vault.thumbnailImageAsync(
                        for: item,
                        maxDimension: EvidenceVaultStore.persistedVideoPosterDimension
                    )
                }
                if let cachedBlurred {
                    blurred = cachedBlurred
                } else if let preview {
                    blurred = await EvidenceVaultStore.runDetachedCancellable(priority: .userInitiated) {
                        EvidenceVaultStore.makeBlurredImage(from: preview)
                    }
                } else {
                    blurred = nil
                }
            } else if let previewSource = preparedEvidence.uploadData {
                let generated: (UIImage?, UIImage?) = await EvidenceVaultStore.runDetachedCancellable(priority: .userInitiated) {
                    let downscaled = CaseEvidenceSupport.downscaledPreview(from: previewSource)
                    let computedBlur = cachedBlurred ?? downscaled.flatMap { EvidenceVaultStore.makeBlurredImage(from: $0) }
                    return (downscaled, computedBlur)
                }
                preview = generated.0
                blurred = generated.1
            } else {
                preview = nil
                blurred = nil
            }
            guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background, vault.isUnlocked else { return }

            applyVaultItemMetadataIfEmpty(from: item)
            if effectiveSensitiveUnder18 {
                pickedEvidence = PickedCaseEvidence(
                    uploadData: nil,
                    mimeType: item.mimeType,
                    filename: item.filename,
                    sha256Hash: item.sha256Hash,
                    byteCount: 0,
                    isFromVault: true
                )
                previewImage = nil
                blurredPreviewImage = nil
                saveOnly = false
            } else {
                pickedEvidence = preparedEvidence
                previewImage = preview
                blurredPreviewImage = blurred
            }
            revealDraftPreview = false
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled, mediaLoadGeneration == generation, scenePhase != .background, vault.isUnlocked else { return }
            photoErrorMessage = error.localizedDescription
        }
    }

    private func startSubmit() {
        guard !isSubmitting else { return }
        submitTask?.cancel()
        submitTask = Task {
            await submit()
        }
    }

    private func submit() async {
        guard !isSubmitting, createdCasePendingAttachment != nil || selectedCategory != nil else { return }
        let expectedUserID = app.session?.userID
        focusedField = nil
        submitErrorMessage = nil

        let rawDescription = description.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanContextNote = occurredContextNote.trimmingCharacters(in: .whitespacesAndNewlines)
        let combinedDescription: String
        if cleanContextNote.isEmpty {
            combinedDescription = rawDescription
        } else if rawDescription.isEmpty {
            combinedDescription = "Thời điểm ghi chú: \(cleanContextNote)"
        } else {
            combinedDescription = "\(rawDescription)\nThời điểm ghi chú: \(cleanContextNote)"
        }
        let cleanDescription = combinedDescription
        let cleanLocation = incidentLocation.trimmingCharacters(in: .whitespacesAndNewlines)

        let cleanOccurredAt: String
        switch occurredAtMode {
        case .unspecified:
            cleanOccurredAt = ""
        case .preset(let preset):
            let presetDate = OccurredAtFormatter.dateForTimeBucketPreset(
                hour: preset.hour,
                timeZone: OccurredAtFormatter.vietnamTimeZone
            )
            cleanOccurredAt = OccurredAtFormatter.formatLocalRFC3339(
                presetDate,
                timeZone: OccurredAtFormatter.vietnamTimeZone
            )
        case .custom:
            cleanOccurredAt = OccurredAtFormatter.formatLocalRFC3339(customOccurredDate, timeZone: .current)
        }

        guard cleanDescription.unicodeScalars.count <= 8000 else {
            submitErrorMessage = "Mô tả tối đa 8.000 ký tự."
            return
        }
        guard cleanLocation.unicodeScalars.count <= 500 else {
            submitErrorMessage = "Địa điểm tối đa 500 ký tự."
            return
        }

        isSubmitting = true
        defer {
            isSubmitting = false
            submitTask = nil
        }

        do {
            let submittedCategory = category
            let submittedEvidence = pickedEvidence
            let submittedSensitive = effectiveSensitiveUnder18
            let submittedAttachmentNote = attachmentNote
            let targetCase: CaseItem
            if let existing = createdCasePendingAttachment {
                targetCase = existing
            } else {
                let request = CreateCaseRequest(
                    is_witness: isWitness,
                    category: submittedCategory,
                    imminent_danger: imminentDanger || submittedSensitive,
                    repeated: repeated,
                    sleep_or_school_fear: sleepOrSchoolFear,
                    save_only: disablesSaveOnly ? false : saveOnly,
                    description: cleanDescription,
                    incident_location: cleanLocation,
                    occurred_at: cleanOccurredAt
                )
                let created = try await app.authorized { auth in
                    try await app.api.createCase(request, for: auth)
                }
                guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
                app.invalidateCasesCache()
                createdCasePendingAttachment = created
                onCaseCreated(created)
                targetCase = created
            }

            if let evidence = submittedEvidence {
                let uploadedSensitive = submittedSensitive || effectiveSensitiveUnder18
                do {
                    _ = try await CaseEvidenceSupport.upload(
                        evidence: evidence,
                        toCaseID: targetCase.id,
                        caseCategory: submittedCategory,
                        sensitiveUnder18Toggle: uploadedSensitive,
                        metadataNote: submittedAttachmentNote,
                        using: app,
                        vault: vault
                    )
                    guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
                    app.invalidateCasesCache()
                    let refreshedCase: CaseItem
                    if targetCase.lane != .red && uploadedSensitive {
                        let detail = try? await app.authorized { auth in
                            try await app.api.caseDetail(id: targetCase.id, for: auth)
                        }
                        guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
                        let resolved = detail?.caseItem ?? targetCase
                        refreshedCase = resolved.lane == .red ? resolved : resolved.withLane(.red)
                    } else {
                        refreshedCase = targetCase
                    }
                    onCaseCreated(refreshedCase)
                    clearPickedMedia(clearNote: true)
                    createdCasePendingAttachment = nil
                    finishSubmission(with: refreshedCase)
                } catch is CancellationError {
                    return
                } catch {
                    guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
                    if targetCase.needsEmergencySupport {
                        redAttachmentFailureMessage = error.localizedDescription
                        clearPickedMedia(clearNote: true)
                        createdCasePendingAttachment = nil
                        redInterventionCase = targetCase
                    } else {
                        currentStep = .details
                        submitErrorMessage = "Đã tạo hồ sơ \(targetCase.case_code), nhưng chưa gửi được tệp đính kèm: \(error.localizedDescription)"
                    }
                }
            } else {
                createdCasePendingAttachment = nil
                finishSubmission(with: targetCase)
            }
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled, app.session?.userID == expectedUserID else { return }
            submitErrorMessage = error.localizedDescription
        }
    }

    private func finishSubmission(with created: CaseItem) {
        if created.needsEmergencySupport {
            redInterventionCase = created
        } else {
            app.pendingReportConfirmation = (created.id, created.lane == .green)
            onOpenCase(created)
            dismiss()
        }
    }
}

extension CaseItem {
    var needsEmergencySupport: Bool {
        lane == .red || category == .selfHarm
    }
}

private struct RedLaneInterventionView: View {
    let caseItem: CaseItem
    let isSensitiveUnder18: Bool
    let attachmentFailureMessage: String?
    let onOpenCase: () -> Void

    @Environment(\.openURL) private var openURL
    @AccessibilityFocusState(for: .voiceOver) private var confirmationFocused: Bool
    @State private var showsDialFallbackAlert = false

    private var checklistSteps: [(symbol: String, title: String, detail: String)] {
        var steps: [(symbol: String, title: String, detail: String)] = [
            (
                "figure.walk",
                "Tìm nơi an toàn",
                "Đến phòng y tế, giáo vụ hoặc nơi có người lớn tin cậy."
            ),
            (
                "phone.bubble.left.fill",
                "Gọi người tin cậy",
                "Nhắn hoặc gọi người thân, thầy cô để có người ở bên."
            )
        ]
        if isSensitiveUnder18 || caseItem.category == .sensitiveMedia {
            steps.append((
                "hand.raised.fill",
                "Không chuyển tiếp tệp nhạy cảm",
                "Chỉ dùng mô tả và mã xác thực khi báo cáo."
            ))
        }
        return steps
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                HStack(spacing: 12) {
                    ReactionShield(reaction: .breathe, size: 60)
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Đã có người nhận được")
                            .font(AppTheme.title3)
                            .fixedSize(horizontal: false, vertical: true)
                            .accessibilityAddTraits(.isHeader)
                            .accessibilityFocused($confirmationFocused)
                            .task {
                                AccessibilityNotification.ScreenChanged(nil).post()
                                try? await Task.sleep(for: .milliseconds(120))
                                guard !Task.isCancelled else { return }
                                confirmationFocused = true
                            }
                        Text("Hít thở chậm lại nhé.")
                            .font(AppTheme.detail)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }

                VStack(alignment: .leading, spacing: 4) {
                    Text("Mã hồ sơ \(caseItem.case_code)")
                        .font(AppTheme.detailSemibold.monospacedDigit())
                    Text("Đã báo tư vấn viên trực.")
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }

                if let attachmentFailureMessage {
                    NoticeBanner(
                        symbol: "exclamationmark.triangle.fill",
                        tint: AppTheme.statusWarning,
                        text: "Chưa gửi được tệp (\(attachmentFailureMessage)). Có thể bổ sung trong hồ sơ."
                    )
                }

                Button {
                    if let url = URL(string: "tel://111") {
                        openURL(url) { accepted in
                            if !accepted {
                                showsDialFallbackAlert = true
                            }
                        }
                    } else {
                        showsDialFallbackAlert = true
                    }
                } label: {
                    Label("Gọi 111", systemImage: "phone.fill")
                        .font(AppTheme.action)
                        .frame(maxWidth: .infinity, minHeight: 54)
                        .appButtonContentPadding()
                }
                .buttonStyle(.borderedProminent)
                .buttonBorderShape(.capsule)
                .tint(AppTheme.prominentRedFill)
                .accessibilityLabel("Gọi Tổng đài 111 miễn phí 24/7")

                Button(action: onOpenCase) {
                    Label("Nhắn tư vấn viên", systemImage: "bubble.left.and.text.bubble.right.fill")
                        .font(AppTheme.action)
                        .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                        .appButtonContentPadding()
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)

                Divider()

                VStack(alignment: .leading, spacing: 14) {
                    Text("Làm ngay lúc này")
                        .font(AppTheme.action)
                        .accessibilityAddTraits(.isHeader)

                    ForEach(checklistSteps, id: \.title) { step in
                        HStack(alignment: .top, spacing: 14) {
                            IconBadge(symbol: step.symbol, tint: AppTheme.laneRed, size: 34)

                            VStack(alignment: .leading, spacing: 4) {
                                Text(step.title)
                                    .font(AppTheme.bodySemibold)
                                Text(step.detail)
                                    .font(AppTheme.detail)
                                    .foregroundStyle(.secondary)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                        }
                        .accessibilityElement(children: .combine)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.horizontal, AppLayout.pageHorizontal)
            .padding(.vertical, 20)
            .frame(maxWidth: AppLayout.readingMaxWidth)
            .frame(maxWidth: .infinity)
        }
        .hotlineFallbackAlert(isPresented: $showsDialFallbackAlert)
    }
}
