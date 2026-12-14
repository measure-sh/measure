//
//  AppHangCollector.swift
//  Measure
//
//  Created by Adwin Ross on 21/09/26.
//

import Foundation

protocol AppHangCollector {
    func enable()
    func disable()

    func onConfigLoaded()
}

final class BaseAppHangCollector: AppHangCollector, AppHangCallbacks {
    private let logger: Logger
    private let detector: AppHangDetector
    private let signalProcessor: SignalProcessor
    private let signalSampler: SignalSampler
    private let eventStore: EventStore
    private let sessionStore: SessionStore
    private let configProvider: ConfigProvider
    private let crashDataPersistence: CrashDataPersistence
    private let sysCtl: SysCtl
    private let exporter: Exporter

    private var isEnabled = AtomicBool(false)

    private struct PendingHang {
        let eventId: String
        var event: AppHang
        let timestamp: Number
        let needsReporting: Bool
    }

    private var pendingHang: PendingHang?
    private let pendingLock = NSLock()

    init(logger: Logger,
         detector: AppHangDetector,
         signalProcessor: SignalProcessor,
         signalSampler: SignalSampler,
         eventStore: EventStore,
         sessionStore: SessionStore,
         configProvider: ConfigProvider,
         crashDataPersistence: CrashDataPersistence,
         sysCtl: SysCtl,
         exporter: Exporter) {
        self.logger = logger
        self.detector = detector
        self.signalProcessor = signalProcessor
        self.signalSampler = signalSampler
        self.eventStore = eventStore
        self.sessionStore = sessionStore
        self.configProvider = configProvider
        self.crashDataPersistence = crashDataPersistence
        self.sysCtl = sysCtl
        self.exporter = exporter
        self.detector.callbacks = self
    }

    convenience init(logger: Logger,
                     signalProcessor: SignalProcessor,
                     signalSampler: SignalSampler,
                     eventStore: EventStore,
                     sessionStore: SessionStore,
                     configProvider: ConfigProvider,
                     crashDataPersistence: CrashDataPersistence,
                     sysCtl: SysCtl,
                     timeProvider: TimeProvider,
                     exporter: Exporter) {
        self.init(logger: logger,
                  detector: PingAppHangDetector(logger: logger,
                                                configProvider: configProvider,
                                                stackCapture: BaseAppHangStackCapture(logger: logger),
                                                timeProvider: timeProvider),
                  signalProcessor: signalProcessor,
                  signalSampler: signalSampler,
                  eventStore: eventStore,
                  sessionStore: sessionStore,
                  configProvider: configProvider,
                  crashDataPersistence: crashDataPersistence,
                  sysCtl: sysCtl,
                  exporter: exporter)
    }

    func enable() {
        isEnabled.setTrueIfFalse {
            detector.enable()
        }
    }

    func disable() {
        var didDisable = false
        isEnabled.setFalseIfTrue {
            detector.disable()
            didDisable = true
        }

        if didDisable {
            discardPendingHang(reason: "detection was disabled before the hang resolved")
        }
    }

    func onAppHangStarted(stack: AppHangStack?, thresholdMs: Number, timestamp: Number) {
        guard isEnabled.get() else { return }

        guard let stack, !stack.frames.isEmpty else {
            logger.log(level: .debug,
                       message: "AppHang: discarding a hang, the stack capture returned no frames.",
                       error: nil,
                       data: nil)
            return
        }

        let appHang = AppHang(exceptions: [makeDetail(stack: stack)],
                              duration: thresholdMs,
                              state: .killed,
                              framework: Framework.apple,
                              foreground: crashDataPersistence.isForeground,
                              binaryImages: stack.binaryImages)

        let needsReporting = signalSampler.shouldSampleAppHang()

        let eventId = signalProcessor.trackAppHang(appHang,
                                                   timestamp: timestamp,
                                                   attributes: nil,
                                                   sessionId: crashDataPersistence.sessionId,
                                                   needsReporting: needsReporting)

        let isStale = withPendingLock { () -> Bool in
            guard isEnabled.get() else { return true }
            pendingHang = PendingHang(eventId: eventId,
                                      event: appHang,
                                      timestamp: timestamp,
                                      needsReporting: needsReporting)
            return false
        }

        if isStale {
            eventStore.deleteEvents(eventIds: [eventId])
        }
    }

    func onAppHangHeartbeat(elapsedMs: Number) {
        let pending = withPendingLock { () -> PendingHang? in
            pendingHang?.event.duration = elapsedMs
            return pendingHang
        }

        guard let pending, let payload = encode(pending.event) else { return }

        eventStore.updateAppHangPayload(eventId: pending.eventId, payload: payload)
    }

    func onAppHangEnded(durationMs: Number) {
        guard var pending = takePendingHang() else { return }

        pending.event.duration = durationMs
        pending.event.state = .recovered

        guard let payload = encode(pending.event) else {
            deleteHang(eventId: pending.eventId, reason: "the resolved payload could not be encoded")
            return
        }

        eventStore.resolveAppHang(eventId: pending.eventId, payload: payload)

        // A hang that is not being reported must not drag a replay window into an export with it.
        if pending.needsReporting && configProvider.appHangReplayEnabled {
            eventStore.markTimelineForReporting(eventTimestampMillis: pending.timestamp,
                                                durationSeconds: configProvider.appHangTimelineDurationSeconds,
                                                sessionId: crashDataPersistence.sessionId ?? "")
        }

        logger.log(level: .debug, message: "AppHang: recorded a recovered hang of \(durationMs)ms.", error: nil, data: nil)

        if pending.needsReporting {
            exporter.export()
        }
    }

    func onAppHangDiscarded(reason: String) {
        discardPendingHang(reason: reason)
    }

    private func makeDetail(stack: AppHangStack) -> AppHangDetail {
        AppHangDetail(threadName: "com.apple.main-thread",
                      threadSequence: 0,
                      osBuildNumber: sysCtl.getOsBuildNumber(),
                      frames: stack.frames)
    }

    private func discardPendingHang(reason: String) {
        guard let pending = takePendingHang() else { return }

        deleteHang(eventId: pending.eventId, reason: reason)
    }

    private func deleteHang(eventId: String, reason: String) {
        eventStore.deleteEvents(eventIds: [eventId])
        logger.log(level: .debug, message: "AppHang: discarded an unresolved hang, \(reason).", error: nil, data: nil)
    }

    private func takePendingHang() -> PendingHang? {
        withPendingLock {
            defer { pendingHang = nil }
            return pendingHang
        }
    }

    private func withPendingLock<T>(_ body: () -> T) -> T {
        pendingLock.lock()
        defer { pendingLock.unlock() }
        return body()
    }

    func onConfigLoaded() {
        let currentSessionId = crashDataPersistence.sessionId
        let pendingEventId = withPendingLock { pendingHang?.eventId }
        let unresolved = eventStore.getUnresolvedAppHangs()
            .filter { $0.sessionId != currentSessionId && $0.id != pendingEventId }

        for event in unresolved {
            resolve(event)
        }
    }

    private func resolve(_ event: EventEntity) {
        guard let payload = event.appHang,
              let appHang = try? JSONDecoder().decode(AppHang.self, from: payload) else {
            eventStore.deleteEvents(eventIds: [event.id])
            return
        }

        guard Double(appHang.duration) < AppHangConstants.falsePositiveCeilingMs else {
            eventStore.deleteEvents(eventIds: [event.id])
            logger.log(level: .debug,
                       message: "AppHang: discarding a fatal hang of \(appHang.duration)ms, at or above the ceiling.",
                       error: nil,
                       data: nil)
            return
        }

        eventStore.resolveAppHang(eventId: event.id, payload: payload)

        guard event.needsReporting else {
            logger.log(level: .debug, message: "AppHang: a fatal hang from a previous launch was sampled out.", error: nil, data: nil)
            return
        }

        sessionStore.updateNeedsReporting(sessionId: event.sessionId, needsReporting: true)

        if configProvider.appHangReplayEnabled {
            eventStore.markTimelineForReporting(eventTimestampMillis: event.timestampInMillis,
                                                durationSeconds: configProvider.appHangTimelineDurationSeconds,
                                                sessionId: event.sessionId)
        }

        logger.log(level: .warning, message: "AppHang: reported a fatal hang of \(appHang.duration)ms from a previous launch.", error: nil, data: nil)
    }

    private func encode(_ appHang: AppHang) -> Data? {
        do {
            return try JSONEncoder().encode(appHang)
        } catch {
            logger.internalLog(level: .error, message: "AppHang: failed to encode the resolved payload.", error: error, data: nil)
            return nil
        }
    }
}
