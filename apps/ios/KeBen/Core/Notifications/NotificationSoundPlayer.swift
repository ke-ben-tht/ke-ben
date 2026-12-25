import AVFoundation
import Foundation

enum NotificationSoundKind: String, Sendable {
    case inAppNotify = "keben_notify"
    case incomingPop = "keben_pop"
    case outgoingSend = "keben_send"

    var defaultVolume: Float {
        switch self {
        case .inAppNotify: 0.86
        case .incomingPop: 0.72
        case .outgoingSend: 0.46
        }
    }
}

private final class NotificationSoundAudioWorker: @unchecked Sendable {
    private var players: [NotificationSoundKind: [AVAudioPlayer]] = [:]
    private var hasConfiguredCategory = false
    private var hasActivatedSession = false
    private var lastIncomingPlayTime: ContinuousClock.Instant?
    private let minimumIncomingGap: Duration = .milliseconds(180)
    private let maxVoicesPerKind = 2

    func preloadIfNeeded() {
        configureSessionIfNeeded(activate: false)
        for kind in [NotificationSoundKind.inAppNotify, .incomingPop, .outgoingSend] {
            _ = availablePlayer(for: kind)
        }
    }

    func resetAfterMediaServicesReset() {
        players.removeAll()
        hasConfiguredCategory = false
        hasActivatedSession = false
    }

    func play(_ kind: NotificationSoundKind, force: Bool) {
        if !force && (kind == .inAppNotify || kind == .incomingPop) {
            let now = ContinuousClock.now
            if let previous = lastIncomingPlayTime, now - previous < minimumIncomingGap {
                return
            }
            lastIncomingPlayTime = now
        }

        configureSessionIfNeeded(activate: true)
        guard let audioPlayer = availablePlayer(for: kind) else { return }
        audioPlayer.volume = kind.defaultVolume
        audioPlayer.currentTime = 0
        if !audioPlayer.play() {
            hasConfiguredCategory = false
            hasActivatedSession = false
            evictPlayer(audioPlayer, for: kind)
            configureSessionIfNeeded(activate: true)
            guard let retryPlayer = availablePlayer(for: kind) else { return }
            retryPlayer.volume = kind.defaultVolume
            retryPlayer.currentTime = 0
            _ = retryPlayer.play()
        }
    }

    private func evictPlayer(_ stalePlayer: AVAudioPlayer, for kind: NotificationSoundKind) {
        guard var pool = players[kind] else { return }
        pool.removeAll { $0 === stalePlayer }
        if pool.isEmpty {
            players.removeValue(forKey: kind)
        } else {
            players[kind] = pool
        }
    }

    private func configureSessionIfNeeded(activate: Bool) {
        let session = AVAudioSession.sharedInstance()
        if !hasConfiguredCategory {
            if (try? session.setCategory(.ambient, mode: .default, options: [.mixWithOthers])) != nil {
                hasConfiguredCategory = true
            }
        }
        if activate && hasConfiguredCategory && !hasActivatedSession {
            if (try? session.setActive(true)) != nil {
                hasActivatedSession = true
            }
        }
    }

    private func availablePlayer(for kind: NotificationSoundKind) -> AVAudioPlayer? {
        var pool = players[kind] ?? []
        if let idle = pool.first(where: { !$0.isPlaying }) {
            return idle
        }
        if pool.count < maxVoicesPerKind,
           let url = Bundle.main.url(forResource: kind.rawValue, withExtension: "caf"),
           let created = try? AVAudioPlayer(contentsOf: url) {
            created.prepareToPlay()
            pool.append(created)
            players[kind] = pool
            return created
        }
        return pool.first
    }
}

final class NotificationSoundPlayer: @unchecked Sendable {
    static let shared = NotificationSoundPlayer()

    private let audioQueue = DispatchQueue(label: "keben.audio", qos: .utility)
    private let worker = NotificationSoundAudioWorker()
    private var mediaServicesResetObserver: NSObjectProtocol?

    private init() {
        let queue = audioQueue
        let worker = self.worker
        mediaServicesResetObserver = NotificationCenter.default.addObserver(
            forName: AVAudioSession.mediaServicesWereResetNotification,
            object: nil,
            queue: nil
        ) { _ in
            queue.async {
                worker.resetAfterMediaServicesReset()
            }
        }
    }

    deinit {
        if let mediaServicesResetObserver {
            NotificationCenter.default.removeObserver(mediaServicesResetObserver)
        }
    }

    func preloadIfNeeded() {
        let worker = self.worker
        audioQueue.async {
            worker.preloadIfNeeded()
        }
    }

    func play(
        _ kind: NotificationSoundKind,
        respectPreference isSoundEnabled: Bool = true,
        force: Bool = false
    ) {
        guard force || isSoundEnabled else { return }
        let worker = self.worker
        audioQueue.async {
            worker.play(kind, force: force)
        }
    }
}
