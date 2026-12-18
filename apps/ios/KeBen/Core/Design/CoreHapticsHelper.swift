import CoreHaptics
import Foundation

@MainActor
final class UrgentHaptics {
    private var engine: CHHapticEngine?
    private var activePlayer: CHHapticPatternPlayer?
    private var cachedConfirmationPattern: CHHapticPattern?
    private var isEngineStarted = false
    private var isEngineStarting = false
    private var pendingConfirmation = false
    private var startGeneration = 0

    init() {}

    func prepare(silentMode: Bool) {
        guard !silentMode, CHHapticEngine.capabilitiesForHardware().supportsHaptics else {
            stop()
            return
        }

        do {
            let activeEngine = try ensureEngine()
            guard !isEngineStarted, !isEngineStarting else { return }
            startEngineAsync(activeEngine, playConfirmationOnReady: false)
        } catch {
            tearDownEngine()
        }
    }

    func playThreePulseConfirmation(silentMode: Bool) {
        guard !silentMode, CHHapticEngine.capabilitiesForHardware().supportsHaptics else {
            stop()
            return
        }

        do {
            let activeEngine = try ensureEngine()
            if isEngineStarted {
                triggerThreePulsePattern(on: activeEngine)
            } else if isEngineStarting {
                pendingConfirmation = true
            } else {
                startEngineAsync(activeEngine, playConfirmationOnReady: true)
            }
        } catch {
            tearDownEngine()
        }
    }

    func stop() {
        startGeneration += 1
        activePlayer = nil
        isEngineStarted = false
        isEngineStarting = false
        pendingConfirmation = false
        guard let currentEngine = engine else { return }
        engine = nil
        currentEngine.stop(completionHandler: { _ in })
    }

    private func startEngineAsync(_ activeEngine: CHHapticEngine, playConfirmationOnReady: Bool) {
        startGeneration += 1
        let generation = startGeneration
        let engineID = ObjectIdentifier(activeEngine)
        isEngineStarting = true
        if playConfirmationOnReady {
            pendingConfirmation = true
        }

        activeEngine.start { [weak self] error in
            Task { @MainActor [weak self] in
                guard let self,
                      self.startGeneration == generation,
                      let currentEngine = self.engine,
                      ObjectIdentifier(currentEngine) == engineID else {
                    return
                }
                self.isEngineStarting = false
                if error != nil {
                    self.tearDownEngine()
                    return
                }
                self.isEngineStarted = true
                if self.pendingConfirmation {
                    self.pendingConfirmation = false
                    self.triggerThreePulsePattern(on: currentEngine)
                }
            }
        }
    }

    private func triggerThreePulsePattern(on activeEngine: CHHapticEngine) {
        do {
            let pattern = try confirmationPattern()
            let player = try activeEngine.makePlayer(with: pattern)
            activePlayer = player
            try player.start(atTime: CHHapticTimeImmediate)
        } catch {
            tearDownEngine()
        }
    }

    private func confirmationPattern() throws -> CHHapticPattern {
        if let cachedConfirmationPattern {
            return cachedConfirmationPattern
        }
        let pulseOffsets: [TimeInterval] = [0.0, 0.14, 0.28]
        let events = pulseOffsets.map { offset in
            CHHapticEvent(
                eventType: .hapticTransient,
                parameters: [
                    CHHapticEventParameter(parameterID: .hapticIntensity, value: 0.95),
                    CHHapticEventParameter(parameterID: .hapticSharpness, value: 0.75)
                ],
                relativeTime: offset
            )
        }
        let pattern = try CHHapticPattern(events: events, parameters: [])
        cachedConfirmationPattern = pattern
        return pattern
    }

    private func ensureEngine() throws -> CHHapticEngine {
        if let engine {
            return engine
        }
        let created = try CHHapticEngine()
        let engineID = ObjectIdentifier(created)
        created.isAutoShutdownEnabled = true
        created.resetHandler = { [weak self] in
            Task { @MainActor [weak self] in
                guard let self,
                      let activeEngine = self.engine,
                      ObjectIdentifier(activeEngine) == engineID else {
                    return
                }
                self.handleEngineReset()
            }
        }
        created.stoppedHandler = { [weak self] _ in
            Task { @MainActor [weak self] in
                guard let self,
                      self.engine.map(ObjectIdentifier.init) == engineID else {
                    return
                }
                self.tearDownEngine()
            }
        }
        engine = created
        return created
    }

    private func handleEngineReset() {
        tearDownEngine()
    }

    private func tearDownEngine() {
        startGeneration += 1
        activePlayer = nil
        engine = nil
        isEngineStarted = false
        isEngineStarting = false
        pendingConfirmation = false
    }
}
