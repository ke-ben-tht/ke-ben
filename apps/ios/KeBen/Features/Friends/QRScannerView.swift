import AVFoundation
import CoreImage
import CoreImage.CIFilterBuiltins
import ImageIO
import os
import PhotosUI
import SwiftUI
import UIKit
import Vision

enum QRCodeImageRenderer {
    nonisolated static var sharedCIContext: CIContext {
        EvidenceVaultStore.sharedCIContext
    }

    private nonisolated(unsafe) static let imageCache: NSCache<NSString, UIImage> = {
        let cache = NSCache<NSString, UIImage>()
        cache.countLimit = 16
        cache.totalCostLimit = 8 * 1024 * 1024
        return cache
    }()

    private nonisolated(unsafe) static let memoryWarningObserver: NSObjectProtocol = {
        NotificationCenter.default.addObserver(
            forName: UIApplication.didReceiveMemoryWarningNotification,
            object: nil,
            queue: nil
        ) { _ in
            QRCodeImageRenderer.clearCache()
        }
    }()

    nonisolated static func clearCache() {
        imageCache.removeAllObjects()
    }

    nonisolated static func generate(from payload: String, scale: CGFloat = 10) -> UIImage? {
        _ = memoryWarningObserver
        let trimmed = payload.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, let data = trimmed.data(using: .utf8) else { return nil }
        let clampedScale = max(1, scale)
        let cacheKey = "\(trimmed)|\(Int((clampedScale * 100).rounded()))" as NSString
        if let cached = imageCache.object(forKey: cacheKey) {
            return cached
        }

        let filter = CIFilter.qrCodeGenerator()
        filter.message = data
        filter.correctionLevel = "M"
        guard let outputImage = filter.outputImage else { return nil }
        let moduleExtent = outputImage.extent.integral
        guard moduleExtent.width > 0,
              moduleExtent.height > 0,
              let rawCGImage = sharedCIContext.createCGImage(outputImage, from: moduleExtent) else {
            return nil
        }

        let quietZoneModules: CGFloat = 4
        let qrWidth = Int((moduleExtent.width * clampedScale).rounded())
        let qrHeight = Int((moduleExtent.height * clampedScale).rounded())
        let quietZonePixels = Int((quietZoneModules * clampedScale).rounded())
        let canvasWidth = qrWidth + quietZonePixels * 2
        let canvasHeight = qrHeight + quietZonePixels * 2
        guard canvasWidth > 0, canvasHeight > 0 else { return nil }

        let colorSpace = CGColorSpace(name: CGColorSpace.sRGB) ?? CGColorSpaceCreateDeviceRGB()
        let bitmapInfo = CGImageAlphaInfo.noneSkipLast.rawValue
        guard let context = CGContext(
            data: nil,
            width: canvasWidth,
            height: canvasHeight,
            bitsPerComponent: 8,
            bytesPerRow: 0,
            space: colorSpace,
            bitmapInfo: bitmapInfo
        ) else {
            return nil
        }

        context.setFillColor(red: 1, green: 1, blue: 1, alpha: 1)
        context.fill(CGRect(x: 0, y: 0, width: canvasWidth, height: canvasHeight))
        context.interpolationQuality = .none
        context.setShouldAntialias(false)
        context.draw(
            rawCGImage,
            in: CGRect(
                x: quietZonePixels,
                y: quietZonePixels,
                width: qrWidth,
                height: qrHeight
            )
        )
        guard let finalCGImage = context.makeImage() else { return nil }
        let image = UIImage(cgImage: finalCGImage)
        imageCache.setObject(image, forKey: cacheKey, cost: canvasWidth * canvasHeight * 4)
        return image
    }
}

private final class SharedQRCodeDetector: @unchecked Sendable {
    static let shared = SharedQRCodeDetector()

    func detectPayload(in ciImage: CIImage) -> (validCode: String?, firstPayload: String?) {
        autoreleasepool {
            guard let detector = CIDetector(
                ofType: CIDetectorTypeQRCode,
                context: QRCodeImageRenderer.sharedCIContext,
                options: [CIDetectorAccuracy: CIDetectorAccuracyHigh]
            ) else {
                return (nil, nil)
            }
            let features = detector.features(in: ciImage)
            var firstNonEmptyPayload: String?
            for feature in features {
                guard let qrFeature = feature as? CIQRCodeFeature,
                      let message = qrFeature.messageString?.trimmingCharacters(in: .whitespacesAndNewlines),
                      !message.isEmpty else {
                    continue
                }
                if FriendCodeParser.parseQRPayload(message) != nil {
                    return (message, message)
                }
                if firstNonEmptyPayload == nil {
                    firstNonEmptyPayload = message
                }
            }
            return (nil, firstNonEmptyPayload)
        }
    }
}

enum QRCodeImageDecoder {
    private nonisolated static let fastDecodeDimension = 800
    private nonisolated static let mediumDecodeDimension = 1600
    private nonisolated static let highDecodeDimension = 2400

    nonisolated static func extractPayload(fromFileAt fileURL: URL) -> String? {
        guard !Task.isCancelled else { return nil }
        if let imageSource = CGImageSourceCreateWithURL(fileURL as CFURL, nil) {
            return extractPayload(from: imageSource)
        }
        guard !Task.isCancelled else { return nil }
        let directVisionResult: (validCode: String?, firstPayload: String?) = autoreleasepool {
            detectWithVision(
                handler: VNImageRequestHandler(url: fileURL, options: [:])
            )
        }
        guard !Task.isCancelled else { return nil }
        if let validCode = directVisionResult.validCode {
            return validCode
        }
        let fallbackInvalidPayload = directVisionResult.firstPayload
        let detectorResult: (validCode: String?, firstPayload: String?) = autoreleasepool {
            guard let fullCIImage = CIImage(contentsOf: fileURL, options: [.applyOrientationProperty: true]) else {
                return (nil, nil)
            }
            return SharedQRCodeDetector.shared.detectPayload(in: fullCIImage)
        }
        guard !Task.isCancelled else { return nil }
        return detectorResult.validCode ?? fallbackInvalidPayload ?? detectorResult.firstPayload
    }

    nonisolated static func extractPayload(from imageData: Data) -> String? {
        guard !Task.isCancelled else { return nil }
        if let imageSource = CGImageSourceCreateWithData(imageData as CFData, nil) {
            return extractPayload(from: imageSource)
        }

        var fallbackInvalidPayload: String?
        guard !Task.isCancelled else { return nil }
        let directVisionResult: (validCode: String?, firstPayload: String?) = autoreleasepool {
            detectWithVision(
                handler: VNImageRequestHandler(data: imageData, options: [:])
            )
        }
        guard !Task.isCancelled else { return nil }
        if let validCode = directVisionResult.validCode {
            return validCode
        }
        if fallbackInvalidPayload == nil {
            fallbackInvalidPayload = directVisionResult.firstPayload
        }

        guard !Task.isCancelled else { return nil }
        let detectorResult: (validCode: String?, firstPayload: String?) = autoreleasepool {
            guard let fullCIImage = CIImage(data: imageData, options: [.applyOrientationProperty: true]) else {
                return (nil, nil)
            }
            return SharedQRCodeDetector.shared.detectPayload(in: fullCIImage)
        }
        guard !Task.isCancelled else { return nil }
        if let validCode = detectorResult.validCode {
            return validCode
        }
        if fallbackInvalidPayload == nil {
            fallbackInvalidPayload = detectorResult.firstPayload
        }

        return fallbackInvalidPayload
    }

    nonisolated private static func extractPayload(from imageSource: CGImageSource) -> String? {
        var fallbackInvalidPayload: String?
        let primaryIndex = CGImageSourceGetPrimaryImageIndex(imageSource)
        let imageMetadata = readImageMetadata(from: imageSource, index: primaryIndex)
        let exifOrientation = imageMetadata.orientation
        let maxOriginalDimension = imageMetadata.maxPixelDimension
        let isSmallImage = maxOriginalDimension > 0 && maxOriginalDimension <= fastDecodeDimension
        var didRunDetector = false

        guard !Task.isCancelled else { return nil }
        let fastOutcome: (validCode: String?, firstPayload: String?) = autoreleasepool {
            guard let fastThumbnail = makeThumbnailCGImage(
                from: imageSource,
                index: primaryIndex,
                maxDimension: fastDecodeDimension
            ) else {
                return (nil, nil)
            }
            let visionResult = detectWithVision(
                handler: VNImageRequestHandler(
                    cgImage: fastThumbnail,
                    orientation: exifOrientation,
                    options: [:]
                )
            )
            if visionResult.validCode != nil {
                return visionResult
            }
            if isSmallImage {
                guard !Task.isCancelled else { return (nil, nil) }
                didRunDetector = true
                let orientedCIImage = CIImage(cgImage: fastThumbnail).oriented(exifOrientation)
                let detectorResult = SharedQRCodeDetector.shared.detectPayload(in: orientedCIImage)
                return (
                    detectorResult.validCode,
                    visionResult.firstPayload ?? detectorResult.firstPayload
                )
            }
            return visionResult
        }
        guard !Task.isCancelled else { return nil }
        if let validCode = fastOutcome.validCode {
            return validCode
        }
        if fallbackInvalidPayload == nil {
            fallbackInvalidPayload = fastOutcome.firstPayload
        }

        if !isSmallImage {
            guard !Task.isCancelled else { return nil }
            let mediumOutcome: (validCode: String?, firstPayload: String?) = autoreleasepool {
                guard let mediumThumbnail = makeThumbnailCGImage(
                    from: imageSource,
                    index: primaryIndex,
                    maxDimension: mediumDecodeDimension
                ) else {
                    return (nil, nil)
                }
                let visionResult = detectWithVision(
                    handler: VNImageRequestHandler(
                        cgImage: mediumThumbnail,
                        orientation: exifOrientation,
                        options: [:]
                    )
                )
                if visionResult.validCode != nil {
                    return visionResult
                }
                guard !Task.isCancelled else { return (nil, nil) }
                didRunDetector = true
                let orientedCIImage = CIImage(cgImage: mediumThumbnail).oriented(exifOrientation)
                let detectorResult = SharedQRCodeDetector.shared.detectPayload(in: orientedCIImage)
                return (
                    detectorResult.validCode,
                    visionResult.firstPayload ?? detectorResult.firstPayload
                )
            }
            guard !Task.isCancelled else { return nil }
            if let validCode = mediumOutcome.validCode {
                return validCode
            }
            if fallbackInvalidPayload == nil {
                fallbackInvalidPayload = mediumOutcome.firstPayload
            }
        }

        if maxOriginalDimension == 0 || maxOriginalDimension > mediumDecodeDimension {
            guard !Task.isCancelled else { return nil }
            let highOutcome: (validCode: String?, firstPayload: String?) = autoreleasepool {
                guard let highThumbnail = makeThumbnailCGImage(
                    from: imageSource,
                    index: primaryIndex,
                    maxDimension: highDecodeDimension
                ) else {
                    return (nil, nil)
                }
                let visionResult = detectWithVision(
                    handler: VNImageRequestHandler(
                        cgImage: highThumbnail,
                        orientation: exifOrientation,
                        options: [:]
                    )
                )
                if visionResult.validCode != nil {
                    return visionResult
                }
                if !didRunDetector {
                    guard !Task.isCancelled else { return (nil, nil) }
                    didRunDetector = true
                    let orientedCIImage = CIImage(cgImage: highThumbnail).oriented(exifOrientation)
                    let detectorResult = SharedQRCodeDetector.shared.detectPayload(in: orientedCIImage)
                    return (
                        detectorResult.validCode,
                        visionResult.firstPayload ?? detectorResult.firstPayload
                    )
                }
                return visionResult
            }
            guard !Task.isCancelled else { return nil }
            if let validCode = highOutcome.validCode {
                return validCode
            }
            if fallbackInvalidPayload == nil {
                fallbackInvalidPayload = highOutcome.firstPayload
            }
        }

        return fallbackInvalidPayload
    }

    nonisolated private static func readImageMetadata(
        from imageSource: CGImageSource,
        index: Int
    ) -> (orientation: CGImagePropertyOrientation, maxPixelDimension: Int) {
        guard let properties = CGImageSourceCopyPropertiesAtIndex(imageSource, index, nil) as? [CFString: Any] else {
            return (.up, 0)
        }
        let orientation: CGImagePropertyOrientation
        if let rawOrientation = properties[kCGImagePropertyOrientation] as? UInt32,
           let parsedOrientation = CGImagePropertyOrientation(rawValue: rawOrientation) {
            orientation = parsedOrientation
        } else {
            orientation = .up
        }
        let pixelWidth = (properties[kCGImagePropertyPixelWidth] as? NSNumber)?.intValue ?? 0
        let pixelHeight = (properties[kCGImagePropertyPixelHeight] as? NSNumber)?.intValue ?? 0
        return (orientation, max(pixelWidth, pixelHeight))
    }

    nonisolated private static func makeThumbnailCGImage(
        from imageSource: CGImageSource,
        index: Int,
        maxDimension: Int
    ) -> CGImage? {
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: false,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: maxDimension
        ]
        return CGImageSourceCreateThumbnailAtIndex(imageSource, index, options as CFDictionary)
    }

    nonisolated private static func detectWithVision(
        handler: VNImageRequestHandler
    ) -> (validCode: String?, firstPayload: String?) {
        let barcodeRequest = VNDetectBarcodesRequest()
        barcodeRequest.symbologies = [.qr]
        do {
            try handler.perform([barcodeRequest])
        } catch {
            return (nil, nil)
        }
        guard let observations = barcodeRequest.results else {
            return (nil, nil)
        }
        var firstNonEmptyPayload: String?
        for observation in observations {
            guard let message = observation.payloadStringValue?.trimmingCharacters(in: .whitespacesAndNewlines),
                  !message.isEmpty else {
                continue
            }
            if FriendCodeParser.parseQRPayload(message) != nil {
                return (message, message)
            }
            if firstNonEmptyPayload == nil {
                firstNonEmptyPayload = message
            }
        }
        return (nil, firstNonEmptyPayload)
    }
}

struct QRScannerView: View {
    let onScanned: (String) -> Void

    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.verticalSizeClass) private var verticalSizeClass
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    @State private var authorizationStatus = AVCaptureDevice.authorizationStatus(for: .video)
    @State private var isRequestingPermission = false
    @State private var cameraError: String?
    @State private var scanFeedbackMessage: String?
    @State private var feedbackDismissTask: Task<Void, Never>?
    @State private var isReadingPhoto = false
    @State private var showsPhotoPicker = false
    @State private var selectedPhotoItem: PhotosPickerItem?
    @State private var resumeGeneration = 0
    @State private var resumeTask: Task<Void, Never>?
    @State private var hasCompletedScan = false
    @State private var reticleGlobalFrame: CGRect?
    @State private var warningFeedbackTrigger = 0
    @State private var successFeedbackTrigger = 0
    @State private var lastInvalidPayload: String?
    @State private var lastInvalidFeedbackAt: Date = .distantPast
    @State private var hasTorch = false
    @State private var isTorchEnabled = false
    @State private var cameraInterruptionMessage: String?

    private var shouldRunCamera: Bool {
        DeviceCapabilities.supportsQRScanning
            && authorizationStatus == .authorized
            && cameraError == nil
            && scenePhase == .active
            && !hasCompletedScan
            && !showsPhotoPicker
            && !isReadingPhoto
    }

    private var isShowingCamera: Bool {
        DeviceCapabilities.supportsQRScanning
            && authorizationStatus == .authorized
            && cameraError == nil
    }

    var body: some View {
        NavigationStack {
            ZStack {
                if !DeviceCapabilities.supportsQRScanning {
                    desktopUnsupportedContent
                } else if isShowingCamera {
                    cameraScannerContent
                } else {
                    fallbackContent
                }
            }
            .navigationTitle("Quét mã QR")
            .navigationBarTitleDisplayMode(.inline)
            .toolbarColorScheme(isShowingCamera ? .dark : nil, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        dismiss()
                    } label: {
                        Label("Đóng", systemImage: "xmark")
                    }
                }
                if isShowingCamera && hasTorch {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button {
                            isTorchEnabled.toggle()
                        } label: {
                            Image(systemName: isTorchEnabled ? "flashlight.on.fill" : "flashlight.off.fill")
                                .accessibilityLabel(isTorchEnabled ? "Tắt đèn pin" : "Bật đèn pin")
                        }
                        .disabled(!shouldRunCamera || cameraInterruptionMessage != nil)
                    }
                }
            }
        }
        .photosPicker(
            isPresented: $showsPhotoPicker,
            selection: $selectedPhotoItem,
            matching: .images,
            photoLibrary: .shared()
        )
        .sensoryFeedback(.warning, trigger: warningFeedbackTrigger)
        .sensoryFeedback(.success, trigger: successFeedbackTrigger)
        .task {
            await prepareCameraPermission()
        }
        .task(id: selectedPhotoItem) {
            await handlePickedPhoto(selectedPhotoItem)
        }
        .onChange(of: scenePhase) { _, newPhase in
            if newPhase == .active {
                authorizationStatus = AVCaptureDevice.authorizationStatus(for: .video)
                if authorizationStatus == .authorized && cameraError != nil {
                    cameraError = nil
                }
            }
        }
        .onChange(of: shouldRunCamera) { _, running in
            if !running && isTorchEnabled {
                isTorchEnabled = false
            }
        }
        .onDisappear {
            isTorchEnabled = false
            resumeTask?.cancel()
            resumeTask = nil
            feedbackDismissTask?.cancel()
            feedbackDismissTask = nil
        }
    }

    private var cameraScannerContent: some View {
        ZStack {
            QRCameraCaptureView(
                isActive: shouldRunCamera,
                isTorchEnabled: isTorchEnabled && shouldRunCamera,
                resumeGeneration: resumeGeneration,
                reticleGlobalFrame: reticleGlobalFrame,
                onPayloadDetected: { rawPayload in
                    handleDetectedPayload(rawPayload, fromPhoto: false)
                },
                onCameraError: { message in
                    isTorchEnabled = false
                    cameraInterruptionMessage = nil
                    cameraError = message
                },
                onTorchAvailabilityChanged: { available in
                    hasTorch = available
                    if !available {
                        isTorchEnabled = false
                    }
                },
                onTorchStateChanged: { enabled in
                    if isTorchEnabled != enabled {
                        isTorchEnabled = enabled
                    }
                },
                onInterruptionChanged: { message in
                    cameraInterruptionMessage = message
                    if message != nil {
                        isTorchEnabled = false
                    }
                }
            )
            .ignoresSafeArea()
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("Camera đang quét mã QR kết bạn")

            GeometryReader { geo in
                let isCompactHeight = verticalSizeClass == .compact || geo.size.height < 430
                let promptBackdrop = reduceTransparency ? Color.black : Color.black.opacity(0.58)

                if isCompactHeight {
                    let maxReticle: CGFloat = dynamicTypeSize.isAccessibilitySize ? 160 : 200
                    let minReticle: CGFloat = dynamicTypeSize.isAccessibilitySize ? 104 : 120
                    let reticleSize = min(maxReticle, max(minReticle, min(geo.size.height - 36, geo.size.width * 0.38)))

                    HStack(alignment: .center, spacing: 20) {
                        Spacer(minLength: 4)

                        reticleView(size: reticleSize)

                        ScrollView(.vertical, showsIndicators: false) {
                            VStack(spacing: 12) {
                                Spacer(minLength: 0)

                                Text("Đưa mã QR vào khung")
                                    .font(AppTheme.detailSemibold)
                                    .foregroundStyle(.white)
                                    .multilineTextAlignment(.center)
                                    .fixedSize(horizontal: false, vertical: true)
                                    .padding(.horizontal, 14)
                                    .padding(.vertical, 8)
                                    .background(promptBackdrop, in: Capsule())
                                    .allowsHitTesting(false)

                                if let statusMessage = cameraInterruptionMessage ?? scanFeedbackMessage {
                                    NoticeBanner(
                                        symbol: "exclamationmark.triangle.fill",
                                        tint: AppTheme.statusWarning,
                                        text: statusMessage
                                    )
                                    .background(AppTheme.cardBackground, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                                    .allowsHitTesting(false)
                                }

                                photoPickerButton(overCamera: true, isPrimaryFallback: false)

                                Spacer(minLength: 0)
                            }
                            .frame(minHeight: max(0, geo.size.height - 28))
                        }
                        .scrollBounceBehavior(.basedOnSize)
                        .frame(maxWidth: 320)

                        Spacer(minLength: 4)
                    }
                    .padding(.horizontal, AppLayout.pageHorizontal)
                    .padding(.vertical, 14)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    let maxReticle: CGFloat = dynamicTypeSize.isAccessibilitySize ? 184 : 240
                    let minReticle: CGFloat = dynamicTypeSize.isAccessibilitySize ? 124 : 160
                    let heightFactor: CGFloat = dynamicTypeSize.isAccessibilitySize ? 0.30 : 0.42
                    let reticleSize = min(maxReticle, max(minReticle, min(geo.size.width - 64, geo.size.height * heightFactor)))

                    ScrollView(.vertical, showsIndicators: false) {
                        VStack(spacing: 18) {
                            Spacer(minLength: 8)

                            reticleView(size: reticleSize)

                            Text("Đưa mã QR vào khung")
                                .font(AppTheme.detailSemibold)
                                .foregroundStyle(.white)
                                .multilineTextAlignment(.center)
                                .fixedSize(horizontal: false, vertical: true)
                                .padding(.horizontal, 16)
                                .padding(.vertical, 10)
                                .background(promptBackdrop, in: Capsule())
                                .allowsHitTesting(false)

                            if let statusMessage = cameraInterruptionMessage ?? scanFeedbackMessage {
                                NoticeBanner(
                                    symbol: "exclamationmark.triangle.fill",
                                    tint: AppTheme.statusWarning,
                                    text: statusMessage
                                )
                                .background(AppTheme.cardBackground, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                                .padding(.horizontal, AppLayout.pageHorizontal)
                                .allowsHitTesting(false)
                            }

                            Spacer(minLength: 8)

                            photoPickerButton(overCamera: true, isPrimaryFallback: false)
                                .padding(.horizontal, AppLayout.pageHorizontal)
                                .padding(.bottom, 24)
                        }
                        .frame(maxWidth: .infinity, minHeight: geo.size.height)
                    }
                    .scrollBounceBehavior(.basedOnSize)
                }
            }
        }
        .background(Color.black.ignoresSafeArea())
    }

    private func reticleView(size: CGFloat) -> some View {
        RoundedRectangle(cornerRadius: 24, style: .continuous)
            .strokeBorder(Color.white.opacity(0.92), lineWidth: 3)
            .frame(width: size, height: size)
            .background(
                RoundedRectangle(cornerRadius: 24, style: .continuous)
                    .fill(Color.black.opacity(0.06))
            )
            .onGeometryChange(for: CGRect.self) { proxy in
                proxy.frame(in: .global)
            } action: { frame in
                reticleGlobalFrame = frame
            }
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }

    private var desktopUnsupportedContent: some View {
        ScrollView {
            VStack(spacing: 14) {
                Image(systemName: "laptopcomputer")
                    .font(.largeTitle.weight(.medium))
                    .foregroundStyle(AppTheme.accentText)
                    .accessibilityHidden(true)

                Text("Máy tính không quét được QR")
                    .font(AppTheme.title3)
                    .multilineTextAlignment(.center)
                    .accessibilityAddTraits(.isHeader)

                Text("Chỉ hiển thị mã QR cá nhân để bạn bè quét từ điện thoại.")
                    .font(AppTheme.detail)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(24)
            .frame(maxWidth: 460)
            .frame(maxWidth: .infinity)
        }
        .background(AppTheme.canvasBackground.ignoresSafeArea())
    }

    private var fallbackContent: some View {
        ScrollView {
            VStack(spacing: 18) {
                VStack(spacing: 10) {
                    Image(systemName: fallbackSymbol)
                        .font(.largeTitle.weight(.medium))
                        .foregroundStyle(AppTheme.accentText)
                        .accessibilityHidden(true)

                    Text(fallbackTitle)
                        .font(AppTheme.title3)
                        .multilineTextAlignment(.center)
                        .accessibilityAddTraits(.isHeader)

                    Text(fallbackDescription)
                        .font(AppTheme.detail)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .padding(.top, 20)

                if authorizationStatus == .denied {
                    Button {
                        if let settingsURL = URL(string: UIApplication.openSettingsURLString) {
                            openURL(settingsURL)
                        }
                    } label: {
                        Label("Mở Cài đặt", systemImage: "gearshape")
                            .font(AppTheme.action)
                            .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                            .appButtonContentPadding()
                    }
                    .appProminentCapsuleButton(
                        tint: AppTheme.prominentAccentFill,
                        reduceTransparency: reduceTransparency,
                        increasedContrast: contrast == .increased
                    )
                } else if cameraError != nil && authorizationStatus == .authorized {
                    Button {
                        cameraError = nil
                    } label: {
                        Label("Thử lại camera", systemImage: "arrow.clockwise")
                            .font(AppTheme.action)
                            .frame(maxWidth: .infinity, minHeight: AppLayout.primaryButtonMinHeight)
                            .appButtonContentPadding()
                    }
                    .appProminentCapsuleButton(
                        tint: AppTheme.prominentAccentFill,
                        reduceTransparency: reduceTransparency,
                        increasedContrast: contrast == .increased
                    )
                } else if isRequestingPermission {
                    HStack(spacing: 8) {
                        ProgressView()
                            .accessibilityHidden(true)
                        Text("Đang xin quyền camera…")
                            .font(AppTheme.detail)
                            .foregroundStyle(.secondary)
                    }
                }

                if let scanFeedbackMessage {
                    NoticeBanner(
                        symbol: "exclamationmark.triangle.fill",
                        tint: AppTheme.statusWarning,
                        text: scanFeedbackMessage
                    )
                }

                photoPickerButton(overCamera: false, isPrimaryFallback: authorizationStatus == .restricted)
            }
            .padding(.horizontal, AppLayout.pageHorizontal)
            .padding(.vertical, 24)
            .frame(maxWidth: 460)
            .frame(maxWidth: .infinity)
        }
        .background(AppTheme.canvasBackground.ignoresSafeArea())
    }

    private var fallbackSymbol: String {
        if cameraError != nil {
            return "camera.metering.unknown"
        }
        if authorizationStatus == .restricted {
            return "lock.fill"
        }
        if authorizationStatus == .denied {
            return "camera.fill"
        }
        return "qrcode.viewfinder"
    }

    private var fallbackTitle: String {
        if cameraError != nil {
            return "Không thể dùng camera"
        }
        if authorizationStatus == .restricted {
            return "Camera đang bị giới hạn"
        }
        if authorizationStatus == .denied {
            return "Chưa cấp quyền camera"
        }
        return "Chuẩn bị camera quét QR"
    }

    private var fallbackDescription: String {
        if let cameraError {
            return "\(cameraError) Hoặc chọn ảnh QR từ thư viện."
        }
        if authorizationStatus == .restricted {
            return "Camera bị giới hạn. Chọn ảnh có mã QR từ thư viện."
        }
        if authorizationStatus == .denied {
            return "Bật Camera trong Cài đặt hoặc chọn ảnh từ thư viện."
        }
        return "Cấp quyền camera để quét mã QR."
    }

    @ViewBuilder
    private func photoPickerButton(overCamera: Bool, isPrimaryFallback: Bool) -> some View {
        let readingPhoto = isReadingPhoto
        if isPrimaryFallback {
            Button {
                showsPhotoPicker = true
            } label: {
                HStack(spacing: 8) {
                    if readingPhoto {
                        ProgressView()
                            .tint(.white)
                            .accessibilityHidden(true)
                    } else {
                        Image(systemName: "photo.on.rectangle")
                            .font(.body.weight(.semibold))
                            .accessibilityHidden(true)
                    }
                    Text(readingPhoto ? "Đang đọc mã QR…" : "Chọn từ thư viện")
                        .font(AppTheme.action)
                }
                .frame(maxWidth: .infinity, minHeight: 48)
            }
            .appProminentCapsuleButton(
                tint: AppTheme.prominentAccentFill,
                reduceTransparency: reduceTransparency,
                increasedContrast: contrast == .increased
            )
            .disabled(isReadingPhoto || hasCompletedScan)
        } else {
            Button {
                showsPhotoPicker = true
            } label: {
                HStack(spacing: 8) {
                    if readingPhoto {
                        ProgressView()
                            .tint(overCamera ? .white : AppTheme.accentText)
                            .accessibilityHidden(true)
                    } else {
                        Image(systemName: "photo.on.rectangle")
                            .font(.body.weight(.semibold))
                            .accessibilityHidden(true)
                    }
                    Text(readingPhoto ? "Đang đọc mã QR…" : "Chọn từ thư viện")
                        .font(AppTheme.detailSemibold)
                }
                .foregroundStyle(overCamera ? .white : AppTheme.accentText)
                .frame(maxWidth: .infinity, minHeight: 48)
                .background(
                    overCamera
                        ? (reduceTransparency ? Color.black : Color.black.opacity(0.62))
                        : AppTheme.accent.opacity(0.12),
                    in: Capsule()
                )
                .overlay {
                    if overCamera {
                        Capsule()
                            .strokeBorder(Color.white.opacity(0.28), lineWidth: 1)
                            .allowsHitTesting(false)
                    }
                }
            }
            .buttonStyle(CardPressButtonStyle(pressedScale: 0.97))
            .disabled(isReadingPhoto || hasCompletedScan)
        }
    }

    private func prepareCameraPermission() async {
        guard DeviceCapabilities.supportsQRScanning else { return }
        let current = AVCaptureDevice.authorizationStatus(for: .video)
        authorizationStatus = current
        guard current == .notDetermined else { return }
        isRequestingPermission = true
        let granted = await AVCaptureDevice.requestAccess(for: .video)
        guard !Task.isCancelled else {
            isRequestingPermission = false
            return
        }
        isRequestingPermission = false
        authorizationStatus = granted ? .authorized : .denied
    }

    private func showScanFeedback(_ message: String, autoDismiss: Bool = true) {
        feedbackDismissTask?.cancel()
        feedbackDismissTask = nil
        withAnimation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion)) {
            scanFeedbackMessage = message
        }
        AccessibilityNotification.Announcement(message).post()
        guard autoDismiss else { return }
        feedbackDismissTask = Task {
            try? await Task.sleep(for: .seconds(3.2))
            guard !Task.isCancelled else { return }
            withAnimation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion)) {
                scanFeedbackMessage = nil
            }
            feedbackDismissTask = nil
        }
    }

    private func clearScanFeedback() {
        feedbackDismissTask?.cancel()
        feedbackDismissTask = nil
        scanFeedbackMessage = nil
    }

    private func handlePickedPhoto(_ item: PhotosPickerItem?) async {
        guard let item else { return }
        isReadingPhoto = true
        clearScanFeedback()
        defer {
            isReadingPhoto = false
            selectedPhotoItem = nil
        }

        do {
            let transferred = try await item.loadTransferable(type: PickedImageFileTransfer.self)
            guard !Task.isCancelled else { return }
            guard let transferred, transferred.byteCount > 0 else {
                showScanFeedback("Không thể đọc ảnh đã chọn.")
                return
            }
            let decodeTask = Task.detached(priority: .userInitiated) {
                QRCodeImageDecoder.extractPayload(fromFileAt: transferred.fileURL)
            }
            let payload = await withTaskCancellationHandler {
                await decodeTask.value
            } onCancel: {
                decodeTask.cancel()
            }
            guard !Task.isCancelled else { return }
            guard let payload else {
                warningFeedbackTrigger += 1
                showScanFeedback("Không tìm thấy mã QR trong ảnh đã chọn.")
                return
            }
            handleDetectedPayload(payload, fromPhoto: true)
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled else { return }
            warningFeedbackTrigger += 1
            showScanFeedback("Không thể đọc ảnh đã chọn. Vui lòng thử ảnh khác.")
        }
    }

    private func handleDetectedPayload(_ rawPayload: String, fromPhoto: Bool) {
        guard !hasCompletedScan else { return }
        guard let friendCode = FriendCodeParser.parseQRPayload(rawPayload) else {
            let normalizedInvalid = rawPayload.trimmingCharacters(in: .whitespacesAndNewlines)
            let now = Date()
            let isDebouncedDuplicate = !fromPhoto
                && normalizedInvalid == lastInvalidPayload
                && now.timeIntervalSince(lastInvalidFeedbackAt) < 2.5

            if !isDebouncedDuplicate {
                lastInvalidPayload = normalizedInvalid
                lastInvalidFeedbackAt = now
                warningFeedbackTrigger += 1
                showScanFeedback(
                    fromPhoto
                        ? "Ảnh này không chứa mã QR kết bạn Kề Bên hợp lệ."
                        : "Mã QR này không phải mã kết bạn Kề Bên."
                )
            }
            if !fromPhoto {
                resumeTask?.cancel()
                resumeTask = Task {
                    try? await Task.sleep(for: .milliseconds(650))
                    guard !Task.isCancelled, !hasCompletedScan else { return }
                    resumeGeneration += 1
                }
            }
            return
        }

        hasCompletedScan = true
        isTorchEnabled = false
        clearScanFeedback()
        lastInvalidPayload = nil
        lastInvalidFeedbackAt = .distantPast
        resumeTask?.cancel()
        resumeTask = nil
        successFeedbackTrigger += 1
        onScanned(friendCode)
        dismiss()
    }
}

private final class QRCameraSessionController: NSObject, AVCaptureMetadataOutputObjectsDelegate, @unchecked Sendable {
    let session = AVCaptureSession()
    private let sessionQueue = DispatchQueue(
        label: "com.keben.qr.camera.session",
        qos: .userInteractive
    )
    private var isConfigured = false
    private var shouldBeRunning = false
    private var hasDetectedCode = false
    private var isUsingCustomFocusPoint = false
    private var activeVideoDevice: AVCaptureDevice?
    private let positionLock = NSLock()
    private var activeCameraPosition: AVCaptureDevice.Position = .back
    private var metadataOutput: AVCaptureMetadataOutput?
    private var subjectAreaObserver: NSObjectProtocol?
    private var sessionObservers: [NSObjectProtocol] = []
    private var onPayloadDetected: (@Sendable (String) -> Void)?
    private var onCameraError: (@Sendable (String) -> Void)?
    private var onSessionRunning: (@Sendable () -> Void)?
    private var onTorchAvailabilityChanged: (@Sendable (Bool) -> Void)?
    private var onTorchStateChanged: (@Sendable (Bool) -> Void)?
    private var onInterruptionChanged: (@Sendable (String?) -> Void)?

    var isFrontCameraActive: Bool {
        positionLock.lock()
        defer { positionLock.unlock() }
        return activeCameraPosition == .front
    }

    private func setActiveCameraPosition(_ position: AVCaptureDevice.Position) {
        positionLock.lock()
        activeCameraPosition = position
        positionLock.unlock()
    }

    deinit {
        if let subjectAreaObserver {
            NotificationCenter.default.removeObserver(subjectAreaObserver)
        }
        for observer in sessionObservers {
            NotificationCenter.default.removeObserver(observer)
        }
    }

    private let lifecycleLock = OSAllocatedUnfairLock<UInt64>(initialState: 0)

    private func beginLifecycleRun() -> UInt64 {
        lifecycleLock.withLock { token in
            token &+= 1
            return token
        }
    }

    private func isLifecycleRunCurrent(_ token: UInt64) -> Bool {
        lifecycleLock.withLock { $0 == token }
    }

    func start(
        onPayloadDetected: @escaping @Sendable (String) -> Void,
        onCameraError: @escaping @Sendable (String) -> Void,
        onSessionRunning: @escaping @Sendable () -> Void,
        onTorchAvailabilityChanged: @escaping @Sendable (Bool) -> Void,
        onTorchStateChanged: @escaping @Sendable (Bool) -> Void,
        onInterruptionChanged: @escaping @Sendable (String?) -> Void
    ) {
        let startToken = beginLifecycleRun()
        sessionQueue.async { [weak self] in
            guard let self, self.isLifecycleRunCurrent(startToken) else { return }
            self.onPayloadDetected = onPayloadDetected
            self.onCameraError = onCameraError
            self.onSessionRunning = onSessionRunning
            self.onTorchAvailabilityChanged = onTorchAvailabilityChanged
            self.onTorchStateChanged = onTorchStateChanged
            self.onInterruptionChanged = onInterruptionChanged
            self.shouldBeRunning = true
            self.hasDetectedCode = false

            if !self.isConfigured {
                let rollbackSession = {
                    for existingInput in self.session.inputs {
                        self.session.removeInput(existingInput)
                    }
                    for existingOutput in self.session.outputs {
                        self.session.removeOutput(existingOutput)
                    }
                    self.activeVideoDevice = nil
                    self.metadataOutput = nil
                    self.removeSubjectAreaObserver()
                    self.removeSessionObservers()
                    self.session.commitConfiguration()
                }
                self.session.beginConfiguration()
                if self.session.canSetSessionPreset(.hd1280x720) {
                    self.session.sessionPreset = .hd1280x720
                }
                guard let videoDevice = self.selectPreferredVideoDevice() else {
                    rollbackSession()
                    onCameraError("Thiết bị này không có camera để quét mã QR.")
                    return
                }

                do {
                    let input = try AVCaptureDeviceInput(device: videoDevice)
                    guard self.session.canAddInput(input) else {
                        rollbackSession()
                        onCameraError("Không thể kết nối camera.")
                        return
                    }
                    self.session.addInput(input)

                    let createdMetadataOutput = AVCaptureMetadataOutput()
                    guard self.session.canAddOutput(createdMetadataOutput) else {
                        rollbackSession()
                        onCameraError("Không thể khởi tạo bộ quét mã QR.")
                        return
                    }
                    self.session.addOutput(createdMetadataOutput)
                    createdMetadataOutput.setMetadataObjectsDelegate(self, queue: self.sessionQueue)
                    guard createdMetadataOutput.availableMetadataObjectTypes.contains(.qr) else {
                        rollbackSession()
                        onCameraError("Camera không hỗ trợ quét mã QR.")
                        return
                    }
                    createdMetadataOutput.metadataObjectTypes = [.qr]
                    self.session.commitConfiguration()

                    self.activeVideoDevice = videoDevice
                    self.setActiveCameraPosition(videoDevice.position)
                    self.metadataOutput = createdMetadataOutput
                    self.isUsingCustomFocusPoint = false
                    self.configureInitialCameraHardware(on: videoDevice)
                    self.installSubjectAreaObserver(for: videoDevice)
                    self.installSessionObservers()
                    self.isConfigured = true
                } catch {
                    rollbackSession()
                    onCameraError("Không thể mở camera lúc này.")
                    return
                }
            }

            if let videoDevice = self.activeVideoDevice {
                let supportsTorch = videoDevice.hasTorch && videoDevice.isTorchModeSupported(.on)
                self.onTorchAvailabilityChanged?(supportsTorch)
            } else {
                self.onTorchAvailabilityChanged?(false)
            }

            guard self.isLifecycleRunCurrent(startToken) else {
                self.shouldBeRunning = false
                return
            }
            if !self.session.isRunning {
                self.session.startRunning()
            }
            guard self.isLifecycleRunCurrent(startToken) else {
                self.shouldBeRunning = false
                self.setTorchEnabledLocked(false)
                if self.session.isRunning {
                    self.session.stopRunning()
                }
                return
            }
            if self.session.isRunning {
                self.onInterruptionChanged?(nil)
                self.onSessionRunning?()
            } else if self.session.isInterrupted {
                self.onInterruptionChanged?("Camera đang tạm dừng do tác vụ khác.")
            } else {
                self.shouldBeRunning = false
                self.onCameraError?("Không thể khởi động camera lúc này.")
            }
        }
    }

    func resume() {
        let resumeToken = beginLifecycleRun()
        sessionQueue.async { [weak self] in
            guard let self, self.isConfigured, self.isLifecycleRunCurrent(resumeToken) else { return }
            self.shouldBeRunning = true
            self.hasDetectedCode = false
            if !self.session.isRunning {
                self.session.startRunning()
                guard self.isLifecycleRunCurrent(resumeToken) else {
                    self.shouldBeRunning = false
                    self.setTorchEnabledLocked(false)
                    if self.session.isRunning {
                        self.session.stopRunning()
                    }
                    return
                }
                if self.session.isRunning {
                    self.onInterruptionChanged?(nil)
                    self.onSessionRunning?()
                } else if self.session.isInterrupted {
                    self.onInterruptionChanged?("Camera đang tạm dừng do tác vụ khác.")
                } else {
                    self.shouldBeRunning = false
                    self.onCameraError?("Không thể khởi động lại camera lúc này.")
                }
            }
        }
    }

    func stop() {
        _ = beginLifecycleRun()
        sessionQueue.async { [weak self] in
            guard let self else { return }
            self.shouldBeRunning = false
            self.setTorchEnabledLocked(false)
            if self.session.isRunning {
                self.session.stopRunning()
            }
        }
    }

    func setTorchEnabled(_ enabled: Bool) {
        sessionQueue.async { [weak self] in
            guard let self else { return }
            if enabled && (!self.isConfigured || !self.session.isRunning) {
                self.onTorchStateChanged?(false)
                return
            }
            self.setTorchEnabledLocked(enabled)
        }
    }

    private func setTorchEnabledLocked(_ enabled: Bool) {
        guard let videoDevice = activeVideoDevice, videoDevice.hasTorch else {
            onTorchStateChanged?(false)
            return
        }
        let targetMode: AVCaptureDevice.TorchMode = enabled ? .on : .off
        guard videoDevice.isTorchModeSupported(targetMode) else {
            onTorchStateChanged?(videoDevice.torchMode == .on)
            return
        }
        do {
            try videoDevice.lockForConfiguration()
            defer { videoDevice.unlockForConfiguration() }
            if enabled {
                try videoDevice.setTorchModeOn(level: AVCaptureDevice.maxAvailableTorchLevel)
            } else if videoDevice.torchMode != .off {
                videoDevice.torchMode = .off
            }
            onTorchStateChanged?(videoDevice.torchMode == .on)
        } catch {
            onTorchStateChanged?(videoDevice.torchMode == .on)
        }
    }

    func updateRectOfInterest(_ rectOfInterest: CGRect) {
        sessionQueue.async { [weak self] in
            guard let self,
                  self.isConfigured,
                  self.session.isRunning,
                  let metadataOutput = self.metadataOutput else {
                return
            }
            if metadataOutput.rectOfInterest != rectOfInterest {
                metadataOutput.rectOfInterest = rectOfInterest
            }
        }
    }

    func focusAndExpose(at devicePoint: CGPoint) {
        guard !devicePoint.x.isNaN, !devicePoint.y.isNaN else { return }
        let clampedPoint = CGPoint(
            x: min(max(devicePoint.x, 0), 1),
            y: min(max(devicePoint.y, 0), 1)
        )
        sessionQueue.async { [weak self] in
            guard let self,
                  self.isConfigured,
                  self.session.isRunning,
                  let videoDevice = self.activeVideoDevice else {
                return
            }
            self.isUsingCustomFocusPoint = true
            self.applyFocusAndExposure(
                on: videoDevice,
                pointOfInterest: clampedPoint,
                preferOneShotLock: true
            )
        }
    }

    func resetFocusAndExposureToCenter() {
        sessionQueue.async { [weak self] in
            guard let self,
                  self.isConfigured,
                  let videoDevice = self.activeVideoDevice else {
                return
            }
            let needsCenterReset = self.isUsingCustomFocusPoint
                || (videoDevice.isFocusModeSupported(.continuousAutoFocus) && videoDevice.focusMode != .continuousAutoFocus)
                || (videoDevice.isExposureModeSupported(.continuousAutoExposure) && videoDevice.exposureMode != .continuousAutoExposure)
            guard needsCenterReset else { return }
            self.isUsingCustomFocusPoint = false
            self.applyFocusAndExposure(
                on: videoDevice,
                pointOfInterest: CGPoint(x: 0.5, y: 0.5),
                preferOneShotLock: false
            )
        }
    }

    private func selectPreferredVideoDevice() -> AVCaptureDevice? {
        let preferredDeviceTypes: [AVCaptureDevice.DeviceType] = [
            .builtInTripleCamera,
            .builtInDualWideCamera,
            .builtInDualCamera,
            .builtInWideAngleCamera
        ]
        let discoverySession = AVCaptureDevice.DiscoverySession(
            deviceTypes: preferredDeviceTypes,
            mediaType: .video,
            position: .back
        )
        for deviceType in preferredDeviceTypes {
            if let matchedDevice = discoverySession.devices.first(where: { $0.deviceType == deviceType }) {
                return matchedDevice
            }
        }
        return discoverySession.devices.first
            ?? AVCaptureDevice.default(.builtInWideAngleCamera, for: .video, position: .back)
            ?? AVCaptureDevice.default(for: .video)
    }

    private func configureInitialCameraHardware(on videoDevice: AVCaptureDevice) {
        applyFocusAndExposure(
            on: videoDevice,
            pointOfInterest: CGPoint(x: 0.5, y: 0.5),
            preferOneShotLock: false
        )
    }

    private func applyFocusAndExposure(
        on videoDevice: AVCaptureDevice,
        pointOfInterest: CGPoint,
        preferOneShotLock: Bool
    ) {
        do {
            try videoDevice.lockForConfiguration()
            defer { videoDevice.unlockForConfiguration() }

            if videoDevice.isAutoFocusRangeRestrictionSupported {
                videoDevice.autoFocusRangeRestriction = .near
            }
            if videoDevice.isSmoothAutoFocusSupported {
                videoDevice.isSmoothAutoFocusEnabled = false
            }
            if videoDevice.isFocusPointOfInterestSupported {
                videoDevice.focusPointOfInterest = pointOfInterest
            }
            if preferOneShotLock && videoDevice.isFocusModeSupported(.autoFocus) {
                videoDevice.focusMode = .autoFocus
            } else if videoDevice.isFocusModeSupported(.continuousAutoFocus) {
                videoDevice.focusMode = .continuousAutoFocus
            }

            if videoDevice.isExposurePointOfInterestSupported {
                videoDevice.exposurePointOfInterest = pointOfInterest
            }
            if preferOneShotLock && videoDevice.isExposureModeSupported(.autoExpose) {
                videoDevice.exposureMode = .autoExpose
            } else if videoDevice.isExposureModeSupported(.continuousAutoExposure) {
                videoDevice.exposureMode = .continuousAutoExposure
            }

            let supports30FPS = videoDevice.activeFormat.videoSupportedFrameRateRanges.contains { range in
                range.minFrameRate <= 30.0 && range.maxFrameRate >= 30.0
            }
            if supports30FPS {
                videoDevice.activeVideoMinFrameDuration = CMTime(value: 1, timescale: 30)
            }

            videoDevice.isSubjectAreaChangeMonitoringEnabled = true
        } catch {
            return
        }
    }

    private func installSubjectAreaObserver(for videoDevice: AVCaptureDevice) {
        removeSubjectAreaObserver()
        subjectAreaObserver = NotificationCenter.default.addObserver(
            forName: AVCaptureDevice.subjectAreaDidChangeNotification,
            object: videoDevice,
            queue: nil
        ) { [weak self] _ in
            self?.resetFocusAndExposureToCenter()
        }
    }

    private func removeSubjectAreaObserver() {
        if let existingObserver = subjectAreaObserver {
            NotificationCenter.default.removeObserver(existingObserver)
            subjectAreaObserver = nil
        }
    }

    private func installSessionObservers() {
        removeSessionObservers()
        let center = NotificationCenter.default

        let interruptedObserver = center.addObserver(
            forName: AVCaptureSession.wasInterruptedNotification,
            object: session,
            queue: nil
        ) { [weak self] notification in
            let reasonValue = (notification.userInfo?[AVCaptureSessionInterruptionReasonKey] as? NSNumber)?.intValue
            self?.sessionQueue.async { [weak self] in
                guard let self else { return }
                self.setTorchEnabledLocked(false)
                let message: String
                if let reasonValue,
                   let reason = AVCaptureSession.InterruptionReason(rawValue: reasonValue) {
                    switch reason {
                    case .videoDeviceNotAvailableWithMultipleForegroundApps:
                        message = "Camera tạm dừng khi dùng đa nhiệm. Hãy mở toàn màn hình để tiếp tục."
                    case .videoDeviceInUseByAnotherClient, .audioDeviceInUseByAnotherClient:
                        message = "Camera đang được ứng dụng hoặc cuộc gọi khác sử dụng."
                    case .videoDeviceNotAvailableDueToSystemPressure:
                        message = "Camera tạm dừng do thiết bị quá nóng hoặc tải cao."
                    default:
                        message = "Camera đang tạm dừng do tác vụ khác."
                    }
                } else {
                    message = "Camera đang tạm dừng do tác vụ khác."
                }
                self.onInterruptionChanged?(message)
            }
        }

        let interruptionEndedObserver = center.addObserver(
            forName: AVCaptureSession.interruptionEndedNotification,
            object: session,
            queue: nil
        ) { [weak self] _ in
            self?.sessionQueue.async { [weak self] in
                guard let self else { return }
                self.onInterruptionChanged?(nil)
                guard self.isConfigured, self.shouldBeRunning, !self.hasDetectedCode else { return }
                if !self.session.isRunning {
                    self.session.startRunning()
                }
                if self.session.isRunning {
                    self.onSessionRunning?()
                }
            }
        }

        let runtimeErrorObserver = center.addObserver(
            forName: AVCaptureSession.runtimeErrorNotification,
            object: session,
            queue: nil
        ) { [weak self] notification in
            let errorCode = (notification.userInfo?[AVCaptureSessionErrorKey] as? AVError)?.code
            self?.sessionQueue.async { [weak self] in
                guard let self else { return }
                self.setTorchEnabledLocked(false)
                if errorCode == .mediaServicesWereReset,
                   self.isConfigured,
                   self.shouldBeRunning,
                   !self.hasDetectedCode {
                    if !self.session.isRunning {
                        self.session.startRunning()
                    }
                    if self.session.isRunning {
                        self.onInterruptionChanged?(nil)
                        self.onSessionRunning?()
                        return
                    }
                }
                if !self.session.isRunning {
                    self.shouldBeRunning = false
                    self.onCameraError?("Camera gặp sự cố tạm thời. Vui lòng thử lại.")
                }
            }
        }

        sessionObservers = [interruptedObserver, interruptionEndedObserver, runtimeErrorObserver]
    }

    private func removeSessionObservers() {
        for observer in sessionObservers {
            NotificationCenter.default.removeObserver(observer)
        }
        sessionObservers.removeAll()
    }

    func metadataOutput(
        _ output: AVCaptureMetadataOutput,
        didOutput metadataObjects: [AVMetadataObject],
        from connection: AVCaptureConnection
    ) {
        guard !hasDetectedCode else { return }

        var firstInvalidPayload: String?
        for metadataObject in metadataObjects {
            guard let readableCode = metadataObject as? AVMetadataMachineReadableCodeObject,
                  readableCode.type == .qr,
                  let value = readableCode.stringValue?.trimmingCharacters(in: .whitespacesAndNewlines),
                  !value.isEmpty else {
                continue
            }
            if FriendCodeParser.parseQRPayload(value) != nil {
                hasDetectedCode = true
                shouldBeRunning = false
                let callback = onPayloadDetected
                callback?(value)
                sessionQueue.async { [weak self] in
                    guard let self else { return }
                    self.setTorchEnabledLocked(false)
                    if self.session.isRunning {
                        self.session.stopRunning()
                    }
                }
                return
            }
            if firstInvalidPayload == nil {
                firstInvalidPayload = value
            }
        }

        if let invalidPayload = firstInvalidPayload {
            hasDetectedCode = true
            let callback = onPayloadDetected
            callback?(invalidPayload)
        }
    }
}

private final class QRCameraPreviewViewController: UIViewController {
    let controller = QRCameraSessionController()
    var onPayloadDetected: (@MainActor (String) -> Void)?
    var onCameraError: (@MainActor (String) -> Void)?
    var onTorchAvailabilityChanged: (@MainActor (Bool) -> Void)?
    var onTorchStateChanged: (@MainActor (Bool) -> Void)?
    var onInterruptionChanged: (@MainActor (String?) -> Void)?
    var isScanningActive = false
    var isTorchEnabled = false
    var lastResumeGeneration = 0
    var reticleGlobalFrame: CGRect?

    private var previewLayer: AVCaptureVideoPreviewLayer?
    private var isSessionStartRequested = false
    private var isSessionRunningOnMain = false
    private var lastAppliedPreviewBounds: CGRect = .zero
    private var lastAppliedSafeAreaFrame: CGRect = .zero
    private var lastAppliedReticleGlobalFrame: CGRect?
    private var lastAppliedRotationAngle: CGFloat?
    nonisolated(unsafe) private var orientationObserver: NSObjectProtocol?
    nonisolated(unsafe) private var isGeneratingOrientationNotifications = false

    deinit {
        if let existingObserver = orientationObserver {
            NotificationCenter.default.removeObserver(existingObserver)
        }
        if isGeneratingOrientationNotifications {
            if Thread.isMainThread {
                MainActor.assumeIsolated {
                    UIDevice.current.endGeneratingDeviceOrientationNotifications()
                }
            } else {
                DispatchQueue.main.async {
                    UIDevice.current.endGeneratingDeviceOrientationNotifications()
                }
            }
        }
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .black
        let layer = AVCaptureVideoPreviewLayer(session: controller.session)
        layer.videoGravity = .resizeAspectFill
        layer.frame = view.bounds
        view.layer.addSublayer(layer)
        previewLayer = layer

        let tapGestureRecognizer = UITapGestureRecognizer(
            target: self,
            action: #selector(handlePreviewTap(_:))
        )
        tapGestureRecognizer.cancelsTouchesInView = false
        view.addGestureRecognizer(tapGestureRecognizer)

        if isScanningActive {
            startSession()
        }
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        previewLayer?.frame = view.bounds
        let didRotationChange = updatePreviewRotation()
        syncMetadataRectOfInterest(force: didRotationChange)
    }

    override func viewSafeAreaInsetsDidChange() {
        super.viewSafeAreaInsetsDidChange()
        syncMetadataRectOfInterest(force: false)
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        installOrientationObserver()
        let didRotationChange = updatePreviewRotation()
        if isScanningActive {
            startSession()
            if didRotationChange {
                syncMetadataRectOfInterest(force: true)
            }
        }
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        removeOrientationObserver()
        stopSession()
    }

    override func viewWillTransition(
        to size: CGSize,
        with coordinator: any UIViewControllerTransitionCoordinator
    ) {
        super.viewWillTransition(to: size, with: coordinator)
        coordinator.animate(alongsideTransition: { [weak self] _ in
            self?.syncPreviewOrientationIfNeeded()
        }, completion: { [weak self] _ in
            self?.syncPreviewOrientationIfNeeded()
        })
    }

    private func installOrientationObserver() {
        guard orientationObserver == nil else { return }
        UIDevice.current.beginGeneratingDeviceOrientationNotifications()
        isGeneratingOrientationNotifications = true
        orientationObserver = NotificationCenter.default.addObserver(
            forName: UIDevice.orientationDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.syncPreviewOrientationIfNeeded()
            }
        }
    }

    func removeOrientationObserver() {
        if let existingObserver = orientationObserver {
            NotificationCenter.default.removeObserver(existingObserver)
            orientationObserver = nil
        }
        if isGeneratingOrientationNotifications {
            UIDevice.current.endGeneratingDeviceOrientationNotifications()
            isGeneratingOrientationNotifications = false
        }
    }

    private func syncPreviewOrientationIfNeeded() {
        previewLayer?.frame = view.bounds
        if updatePreviewRotation() {
            syncMetadataRectOfInterest(force: true)
        }
    }

    func startSession() {
        guard !isSessionStartRequested else { return }
        isSessionStartRequested = true
        controller.start(
            onPayloadDetected: { [weak self] payload in
                Task(priority: .userInitiated) { @MainActor [weak self] in
                    self?.onPayloadDetected?(payload)
                }
            },
            onCameraError: { [weak self] message in
                Task(priority: .userInitiated) { @MainActor [weak self] in
                    self?.isSessionStartRequested = false
                    self?.isSessionRunningOnMain = false
                    self?.onCameraError?(message)
                }
            },
            onSessionRunning: { [weak self] in
                Task(priority: .userInitiated) { @MainActor [weak self] in
                    guard let self, self.isSessionStartRequested, self.isScanningActive else { return }
                    self.isSessionRunningOnMain = true
                    _ = self.updatePreviewRotation()
                    self.syncMetadataRectOfInterest(force: true)
                    if self.isTorchEnabled {
                        self.controller.setTorchEnabled(true)
                    }
                }
            },
            onTorchAvailabilityChanged: { [weak self] available in
                Task(priority: .userInitiated) { @MainActor [weak self] in
                    self?.onTorchAvailabilityChanged?(available)
                }
            },
            onTorchStateChanged: { [weak self] enabled in
                Task(priority: .userInitiated) { @MainActor [weak self] in
                    self?.isTorchEnabled = enabled
                    self?.onTorchStateChanged?(enabled)
                }
            },
            onInterruptionChanged: { [weak self] message in
                Task(priority: .userInitiated) { @MainActor [weak self] in
                    self?.onInterruptionChanged?(message)
                }
            }
        )
    }

    func updateTorch(enabled: Bool) {
        guard isTorchEnabled != enabled else { return }
        isTorchEnabled = enabled
        controller.setTorchEnabled(enabled)
    }

    func stopSession() {
        isSessionStartRequested = false
        isSessionRunningOnMain = false
        isTorchEnabled = false
        lastAppliedPreviewBounds = .zero
        lastAppliedSafeAreaFrame = .zero
        lastAppliedReticleGlobalFrame = nil
        controller.stop()
    }

    func updateReticleGlobalFrame(_ frame: CGRect?) {
        guard reticleGlobalFrame != frame else { return }
        reticleGlobalFrame = frame
        syncMetadataRectOfInterest(force: false)
    }

    func resumeSession() {
        controller.resume()
    }

    @objc private func handlePreviewTap(_ recognizer: UITapGestureRecognizer) {
        guard isScanningActive,
              isSessionRunningOnMain,
              let previewLayer,
              previewLayer.bounds.width > 0,
              previewLayer.bounds.height > 0 else {
            return
        }
        let tapLocation = recognizer.location(in: view)
        let layerPoint = previewLayer.convert(tapLocation, from: view.layer)
        let devicePoint = previewLayer.captureDevicePointConverted(fromLayerPoint: layerPoint)
        controller.focusAndExpose(at: devicePoint)
    }

    private func syncMetadataRectOfInterest(force: Bool) {
        guard isSessionRunningOnMain,
              let previewLayer,
              previewLayer.bounds.width > 0,
              previewLayer.bounds.height > 0 else {
            return
        }
        let previewBounds = previewLayer.bounds
        let safeAreaFrame = view.safeAreaLayoutGuide.layoutFrame
        if !force
            && previewBounds == lastAppliedPreviewBounds
            && safeAreaFrame == lastAppliedSafeAreaFrame
            && reticleGlobalFrame == lastAppliedReticleGlobalFrame {
            return
        }

        let scanMargin: CGFloat = 44
        let rawScanRect: CGRect
        if let reticleGlobalFrame,
           reticleGlobalFrame.width > 40,
           reticleGlobalFrame.height > 40,
           view.window != nil {
            let localReticleRect = view.convert(reticleGlobalFrame, from: nil)
            let layerReticleRect = previewLayer.convert(localReticleRect, from: view.layer)
            rawScanRect = layerReticleRect.insetBy(dx: -scanMargin, dy: -scanMargin)
        } else {
            let effectiveSafeFrame = (safeAreaFrame.width > 0 && safeAreaFrame.height > 0)
                ? safeAreaFrame
                : previewBounds
            let isLandscape = effectiveSafeFrame.width > effectiveSafeFrame.height
            let reticleSize = isLandscape
                ? min(200, max(120, min(effectiveSafeFrame.height - 36, effectiveSafeFrame.width * 0.40)))
                : min(240, max(160, min(effectiveSafeFrame.width - 64, effectiveSafeFrame.height * 0.42)))
            let scanSide = reticleSize + scanMargin * 2
            let centerX = isLandscape
                ? effectiveSafeFrame.minX + effectiveSafeFrame.width * 0.30
                : previewBounds.midX
            let centerY = isLandscape
                ? effectiveSafeFrame.midY
                : effectiveSafeFrame.minY + max(reticleSize / 2, (effectiveSafeFrame.height - 120) / 2)
            rawScanRect = CGRect(
                x: centerX - scanSide / 2,
                y: centerY - scanSide / 2,
                width: scanSide,
                height: scanSide
            )
        }
        let clampedScanRect = rawScanRect.intersection(previewBounds)
        let defaultFullFrameRect = CGRect(x: 0, y: 0, width: 1, height: 1)

        guard !clampedScanRect.isNull,
              clampedScanRect.width > 0,
              clampedScanRect.height > 0 else {
            controller.updateRectOfInterest(defaultFullFrameRect)
            return
        }

        let convertedRect = previewLayer
            .metadataOutputRectConverted(fromLayerRect: clampedScanRect)
            .intersection(defaultFullFrameRect)
        let isValidConvertedRect = !convertedRect.isNull
            && !convertedRect.isInfinite
            && convertedRect.width > 0.05
            && convertedRect.height > 0.05

        if isValidConvertedRect {
            lastAppliedPreviewBounds = previewBounds
            lastAppliedSafeAreaFrame = safeAreaFrame
            lastAppliedReticleGlobalFrame = reticleGlobalFrame
            controller.updateRectOfInterest(convertedRect)
        } else {
            controller.updateRectOfInterest(defaultFullFrameRect)
        }
    }

    @discardableResult
    private func updatePreviewRotation() -> Bool {
        guard let connection = previewLayer?.connection,
              let orientation = view.window?.windowScene?.interfaceOrientation else {
            return false
        }
        let isFrontCamera = controller.isFrontCameraActive
        let rotationAngle: CGFloat = switch orientation {
        case .portrait: 90
        case .portraitUpsideDown: 270
        case .landscapeLeft: isFrontCamera ? 0 : 180
        case .landscapeRight: isFrontCamera ? 180 : 0
        default: 90
        }
        guard connection.isVideoRotationAngleSupported(rotationAngle) else {
            return false
        }
        let didChange = lastAppliedRotationAngle != rotationAngle
            || connection.videoRotationAngle != rotationAngle
        if didChange {
            connection.videoRotationAngle = rotationAngle
            lastAppliedRotationAngle = rotationAngle
        }
        return didChange
    }
}

private struct QRCameraCaptureView: UIViewControllerRepresentable {
    let isActive: Bool
    let isTorchEnabled: Bool
    let resumeGeneration: Int
    let reticleGlobalFrame: CGRect?
    let onPayloadDetected: @MainActor (String) -> Void
    let onCameraError: @MainActor (String) -> Void
    let onTorchAvailabilityChanged: @MainActor (Bool) -> Void
    let onTorchStateChanged: @MainActor (Bool) -> Void
    let onInterruptionChanged: @MainActor (String?) -> Void

    func makeUIViewController(context: Context) -> QRCameraPreviewViewController {
        let viewController = QRCameraPreviewViewController()
        viewController.onPayloadDetected = onPayloadDetected
        viewController.onCameraError = onCameraError
        viewController.onTorchAvailabilityChanged = onTorchAvailabilityChanged
        viewController.onTorchStateChanged = onTorchStateChanged
        viewController.onInterruptionChanged = onInterruptionChanged
        viewController.isScanningActive = isActive
        viewController.isTorchEnabled = isTorchEnabled
        viewController.lastResumeGeneration = resumeGeneration
        viewController.reticleGlobalFrame = reticleGlobalFrame
        return viewController
    }

    func updateUIViewController(_ uiViewController: QRCameraPreviewViewController, context: Context) {
        uiViewController.onPayloadDetected = onPayloadDetected
        uiViewController.onCameraError = onCameraError
        uiViewController.onTorchAvailabilityChanged = onTorchAvailabilityChanged
        uiViewController.onTorchStateChanged = onTorchStateChanged
        uiViewController.onInterruptionChanged = onInterruptionChanged
        uiViewController.updateReticleGlobalFrame(reticleGlobalFrame)
        let wasActive = uiViewController.isScanningActive
        uiViewController.isScanningActive = isActive

        if isActive && !wasActive {
            uiViewController.lastResumeGeneration = resumeGeneration
            uiViewController.isTorchEnabled = isTorchEnabled
            uiViewController.startSession()
        } else if !isActive && wasActive {
            uiViewController.stopSession()
        } else if isActive && uiViewController.lastResumeGeneration != resumeGeneration {
            uiViewController.lastResumeGeneration = resumeGeneration
            uiViewController.resumeSession()
        }
        if isActive {
            uiViewController.updateTorch(enabled: isTorchEnabled)
        }
    }

    static func dismantleUIViewController(_ uiViewController: QRCameraPreviewViewController, coordinator: ()) {
        uiViewController.removeOrientationObserver()
        uiViewController.stopSession()
    }
}
