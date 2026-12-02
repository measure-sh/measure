//
//  DataCleanupService.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 14/01/25.
//

import Foundation

protocol DataCleanupService {
    func clearStaleData()
}

final class BaseDataCleanupService: DataCleanupService {
    private let eventStore: EventStore
    private let spanStore: SpanStore
    private let sessionStore: SessionStore
    private let logger: Logger
    private let sessionManager: SessionManager
    private let configProvider: ConfigProvider
    private let attachmentStore: AttachmentStore
    private let systemFileManager: SystemFileManager
    private let userDefaultsStorage: UserDefaultStorage
    private let maxSdkDebugLogFiles = 5

    init(eventStore: EventStore,
         spanStore: SpanStore,
         sessionStore: SessionStore,
         logger: Logger,
         sessionManager: SessionManager,
         configProvider: ConfigProvider,
         attachmentStore: AttachmentStore,
         systemFileManager: SystemFileManager,
         userDefaultsStorage: UserDefaultStorage) {
        self.eventStore = eventStore
        self.spanStore = spanStore
        self.sessionStore = sessionStore
        self.logger = logger
        self.sessionManager = sessionManager
        self.configProvider = configProvider
        self.attachmentStore = attachmentStore
        self.systemFileManager = systemFileManager
        self.userDefaultsStorage = userDefaultsStorage
    }

    func clearStaleData() {
        let currentSessionId = sessionManager.sessionId
        trimIfDiskLimitExceeded(currentSessionId: currentSessionId)
        attachmentStore.deleteExpiredAttachments()
        trimSdkDebugLogs()
        deleteUnsampledEvents(currentSessionId: currentSessionId)
        deleteEmptySessions(currentSessionId: currentSessionId)
    }

    private func deleteUnsampledEvents(currentSessionId: String) {
        let attachmentIds = eventStore.deleteUnsampledEvents(excludingSessionId: currentSessionId)
        attachmentStore.deleteAttachments(attachmentIds: attachmentIds)
    }

    private func deleteEmptySessions(currentSessionId: String) {
        guard let sessionIds = sessionStore.getSessionsToDelete() else { return }

        let sessionsToDelete = sessionIds.filter { sessionId in
            sessionId != currentSessionId &&
                eventStore.getEventCount(forSessionId: sessionId) == 0 &&
                spanStore.getSpansCount(sessionId: sessionId) == 0
        }

        guard !sessionsToDelete.isEmpty else { return }

        sessionStore.deleteSessions(sessionsToDelete)
        logger.internalLog(
            level: .debug,
            message: "DataCleanupService: Deleted \(sessionsToDelete.count) empty sessions",
            error: nil,
            data: ["sessionIds": sessionsToDelete]
        )
    }

    func trimIfDiskLimitExceeded(currentSessionId: String) {
        let eventsCount = eventStore.getEventsCount()
        let spansCount = spanStore.getSpansCount()

        let minDiskLimitMb = 20
        let maxDiskLimitMb = 1500

        let totalSignals = eventsCount + spansCount
        let estimatedSizeInMb =
            (totalSignals * Int(configProvider.estimatedEventSizeInKb)) / 1024

        let maxDiskMb = min(
            max(Int(configProvider.maxDiskUsageInMb), minDiskLimitMb),
            maxDiskLimitMb
        )

        guard estimatedSizeInMb > maxDiskMb else { return }

        deleteOldestSession(excluding: currentSessionId)
    }

    private func deleteOldestSession(excluding sessionId: String) {
        guard let oldestSessionId = sessionStore.getOldestSession() else { return }

        guard oldestSessionId != sessionId else {
            logger.internalLog(
                level: .debug,
                message: "DataCleanupService: Skipping deletion: oldest session is current session \(sessionId)",
                error: nil,
                data: nil
            )
            return
        }

        deleteSessionData(sessionIds: [oldestSessionId])
        logger.internalLog(
            level: .info,
            message: "DataCleanupService: Deleted oldest session: \(oldestSessionId)",
            error: nil,
            data: nil
        )
    }

    private func deleteSessionData(sessionIds: [String]) {
        sessionStore.deleteSessions(sessionIds)
        eventStore.deleteEvents(sessionIds: sessionIds)
        spanStore.deleteSpans(sessionIds: sessionIds)
        attachmentStore.deleteAttachments(forSessionIds: sessionIds)
    }

    private func trimSdkDebugLogs() {
        guard systemFileManager.getSdkDebugLogsDirectory() != nil else { return }

        let files = systemFileManager.getContentsOfDebugLogsDirectory()
        guard files.count > maxSdkDebugLogFiles else { return }

        let filesToDelete = files
            .sorted { $0.lastPathComponent < $1.lastPathComponent }
            .dropLast(maxSdkDebugLogFiles)

        logger.log(
            level: .debug,
            message: "Cleanup: Deleting \(filesToDelete.count) old SDK debug log files",
            error: nil,
            data: nil
        )

        filesToDelete.forEach { systemFileManager.deleteFile(atPath: $0.path) }
    }
}
