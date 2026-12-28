//
//  Exporter.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 17/10/24.
//

import Foundation
import UIKit

protocol Exporter {
    func export()
}

/// The state of a single export. Guarded by the exporter's lock.
private final class ExportRun {
    var task: Task<Void, Never>?
    var backgroundTaskId = UIBackgroundTaskIdentifier.invalid
    var isExpired = false
}

final class BaseExporter: Exporter {
    private let logger: Logger
    private let idProvider: IdProvider
    private let taskQueue: SerialTaskQueue
    private let timeProvider: TimeProvider
    private let networkClient: NetworkClient
    private let httpClient: HttpClient
    private let eventStore: EventStore
    private let spanStore: SpanStore
    private let batchStore: BatchStore
    private let attachmentStore: AttachmentStore
    private let sessionStore: SessionStore
    private let configProvider: ConfigProvider
    private let systemFileManager: SystemFileManager
    private let backgroundTaskRunner: BackgroundTaskRunner
    private let lock = NSLock()
    private var currentRun: ExportRun?
    private static let maxBatchPayloadSizeBytes = 9_000_000
    private static let estimatedEventSizeBytes = 1024

    init(
        logger: Logger,
        idProvider: IdProvider,
        taskQueue: SerialTaskQueue,
        timeProvider: TimeProvider,
        networkClient: NetworkClient,
        httpClient: HttpClient,
        eventStore: EventStore,
        spanStore: SpanStore,
        batchStore: BatchStore,
        attachmentStore: AttachmentStore,
        sessionStore: SessionStore,
        configProvider: ConfigProvider,
        systemFileManager: SystemFileManager,
        backgroundTaskRunner: BackgroundTaskRunner
    ) {
        self.logger = logger
        self.idProvider = idProvider
        self.taskQueue = taskQueue
        self.timeProvider = timeProvider
        self.networkClient = networkClient
        self.httpClient = httpClient
        self.eventStore = eventStore
        self.spanStore = spanStore
        self.batchStore = batchStore
        self.attachmentStore = attachmentStore
        self.sessionStore = sessionStore
        self.configProvider = configProvider
        self.systemFileManager = systemFileManager
        self.backgroundTaskRunner = backgroundTaskRunner
    }

    func export() {
        let run = ExportRun()
        guard begin(run) else {
            logger.internalLog(level: .debug, message: "Exporter: export already in progress, skipping", error: nil, data: nil)
            return
        }

        logger.internalLog(level: .debug, message: "Exporter: starting export", error: nil, data: nil)

        startBackgroundTask(for: run)

        let task = taskQueue.submit { [weak self] in
            guard let self else { return }

            await self.exportEvents()
            await self.exportAttachments()

            self.finish(run)
        }
        setTask(task, for: run)
    }

    private func begin(_ run: ExportRun) -> Bool {
        lock.withLock {
            guard currentRun == nil else { return false }
            currentRun = run
            return true
        }
    }

    private func setTask(_ task: Task<Void, Never>, for run: ExportRun) {
        let isExpired = lock.withLock {
            run.task = task
            return run.isExpired
        }
        if isExpired { task.cancel() }
    }

    private func finish(_ run: ExportRun) {
        clearCurrentRun(run)
        endBackgroundTask(for: run)
        logger.internalLog(level: .debug, message: "Exporter: export finished", error: nil, data: nil)
    }

    private func expire(_ run: ExportRun) {
        logger.internalLog(level: .warning, message: "Exporter: background time expired", error: nil, data: nil)

        let task = lock.withLock {
            run.isExpired = true
            return run.task
        }
        task?.cancel()
        clearCurrentRun(run)
        endBackgroundTask(for: run)
    }

    private func clearCurrentRun(_ run: ExportRun) {
        lock.withLock {
            if currentRun === run { currentRun = nil }
        }
    }

    private func startBackgroundTask(for run: ExportRun) {
        let taskId = backgroundTaskRunner.begin(name: "measure.export") { [weak self] in
            self?.expire(run)
        }
        guard taskId != .invalid else { return }

        let isExpired = lock.withLock {
            run.backgroundTaskId = taskId
            return run.isExpired
        }
        logger.internalLog(level: .debug, message: "Exporter: background task started", error: nil, data: nil)
        if isExpired { endBackgroundTask(for: run) }
    }

    private func endBackgroundTask(for run: ExportRun) {
        let taskId = lock.withLock {
            defer { run.backgroundTaskId = .invalid }
            return run.backgroundTaskId
        }
        guard taskId != .invalid else { return }
        backgroundTaskRunner.end(taskId)
        logger.internalLog(level: .debug, message: "Exporter: background task ended", error: nil, data: nil)
    }

    private func exportEvents() async {
        let batchIds = await getBatchIds()

        if !batchIds.isEmpty {
            if !(await exportBatches(batchIds)) { return }
        }

        guard !Task.isCancelled else { return }
        let created = await createNewBatches()
        guard created > 0 else { return }

        let newBatchIds = await getBatchIds()
        if !newBatchIds.isEmpty { _ = await exportBatches(newBatchIds) }
    }

    private func exportBatches(_ batchIds: [String]) async -> Bool {
        for (index, batchId) in batchIds.enumerated() {
            guard !Task.isCancelled else { return false }

            guard let batch = await batchStore.getBatch(batchId) else {
                logger.internalLog(level: .error, message: "Exporter: failed to fetch batch \(batchId)", error: nil, data: nil)
                return false
            }

            logger.internalLog(level: .debug, message: "Exporter: exporting batch \(batchId)", error: nil, data: nil)

            let success = await exportBatch(batch)
            if !success {
                logger.internalLog(level: .debug, message: "Exporter: batch \(batchId) failed", error: nil, data: nil)
                return false
            }

            if index < batchIds.count - 1 {
                await sleep(milliseconds: configProvider.batchExportIntervalMs)
            }
        }
        return true
    }

    private func exportBatch(_ batch: BatchEntity) async -> Bool {
        let events = await eventStore.getEvents(eventIds: batch.eventIds) ?? []
        let spans = await spanStore.getSpans(spanIds: batch.spanIds) ?? []

        guard !events.isEmpty || !spans.isEmpty else {
            logger.internalLog(level: .error, message: "Exporter: batch \(batch.batchId) is empty, deleting", error: nil, data: nil)
            await deleteBatch(batch)
            return false
        }

        logger.internalLog(level: .debug, message: "Exporter: batch \(batch.batchId) has \(events.count) events, \(spans.count) spans", error: nil, data: nil)

        let response = await networkClient.execute(batchId: batch.batchId, events: events, spans: spans)
        await handleBatchResponse(response: response, batch: batch, events: events, spans: spans)

        if case .success = response {
            return true
        }
        return false
    }

    private func handleBatchResponse(response: HttpResponse, batch: BatchEntity, events: [EventEntity], spans: [SpanEntity]) async {
        switch response {
        case .success(let body, _, _):
            logger.internalLog(level: .debug, message: "Exporter: batch \(batch.batchId) sent successfully", error: nil, data: nil)
            let hasAttachments = await parseAndSaveAttachmentMetadata(responseBody: body)
            await deleteEventsAndSpans(batch, events: events, spans: spans)
            if hasAttachments { await exportAttachments() }

        case .error(let errorType):
            logger.internalLog(level: .error, message: "Exporter: batch \(batch.batchId) failed with \(errorType)", error: nil, data: nil)
            if case .clientError = errorType { await deleteEventsAndSpans(batch, events: events, spans: spans) }
        }
    }

    private func exportAttachments() async {
        uploadLoop: while !Task.isCancelled {
            let attachments = await attachmentStore.getAttachmentsForUpload(batchSize: 5)
            guard !attachments.isEmpty else {
                logger.internalLog(level: .debug, message: "Exporter: no attachments to upload", error: nil, data: nil)
                break
            }

            logger.internalLog(level: .debug, message: "Exporter: uploading \(attachments.count) attachments", error: nil, data: nil)

            for (index, attachment) in attachments.enumerated() {
                guard !Task.isCancelled else { break uploadLoop }

                logger.internalLog(level: .debug, message: "Exporter: uploading attachment \(attachment.id)", error: nil, data: nil)
                let success = await uploadAttachment(attachment)
                if !success {
                    logger.internalLog(level: .debug, message: "Exporter: attachment \(attachment.id) upload failed", error: nil, data: nil)
                    break uploadLoop
                }
                if index < attachments.count - 1 {
                    await sleep(milliseconds: configProvider.attachmentExportIntervalMs)
                }
            }
        }
    }

    private func sleep(milliseconds: Number) async {
        try? await Task.sleep(nanoseconds: UInt64(milliseconds) * 1_000_000)
    }

    private func uploadAttachment(_ attachment: MsrUploadAttachment) async -> Bool {
        var bytes: Data?
        if let path = attachment.path {
            bytes = systemFileManager.retrieveFile(atPath: path)
        }
        guard
            let bytes = bytes ?? attachment.bytes,
            let uploadUrlString = attachment.uploadUrl,
            let uploadUrl = URL(string: uploadUrlString),
            let headersData = attachment.headers,
            let headers = deserializeHeaders(headersData)
        else {
            logger.log(level: .info, message: "Exporter: Deleting attachment as it is invalid: \(attachment.id)", error: nil, data: nil)
            await attachmentStore.deleteAttachments(attachmentIds: [attachment.id])
            return true
        }

        let response = await httpClient.uploadFile(
            url: uploadUrl, method: .put, contentType: attachment.contentType,
            contentEncoding: attachment.contentEncoding, headers: headers, fileData: bytes)

        logger.log(level: .info, message: "Exporter: attachement response: \(response)", error: nil, data: nil)
        switch response {
        case .success:
            await attachmentStore.deleteAttachments(attachmentIds: [attachment.id])
            return true
        case .error(let errorType):
            if case .clientError = errorType { await attachmentStore.deleteAttachments(attachmentIds: [attachment.id]) }
            return false
        }
    }

    private func parseAndSaveAttachmentMetadata(responseBody: String?) async -> Bool {
        guard let responseBody, let data = responseBody.data(using: .utf8) else { return false }

        do {
            let response = try JSONDecoder().decode(EventsResponse.self, from: data)
            guard let attachments = response.attachments, !attachments.isEmpty else { return false }

            for attachment in attachments {
                let headersData = attachment.headers.flatMap { try? JSONSerialization.data(withJSONObject: $0) }
                await attachmentStore.updateUploadDetails(for: attachment.id, uploadUrl: attachment.upload_url, headers: headersData, expiresAt: attachment.expires_at)
            }
            return true
        } catch {
            logger.internalLog(level: .error, message: "Exporter: failed to decode attachment metadata", error: error, data: nil)
            return false
        }
    }

    private func deserializeHeaders(_ data: Data) -> [String: String]? {
        try? JSONSerialization.jsonObject(with: data) as? [String: String]
    }

    private func createNewBatches() async -> Int {
        let sessionIds = await eventStore.getSessionIdsWithUnBatchedEvents()
        let unbatchedSpans = await spanStore.getUnBatchedSpans(spanCount: Int64.max, ascending: true)
        guard !sessionIds.isEmpty || !unbatchedSpans.isEmpty else { return 0 }

        let prioritySessionIds = await sessionStore.getPrioritySessionIds()
        let orderedSessionIds = prioritySessionIds.filter(sessionIds.contains) + sessionIds.filter { !prioritySessionIds.contains($0) }

        let payloadBasedLimit = Self.maxBatchPayloadSizeBytes / Self.estimatedEventSizeBytes
        let maxBatchSize = min(Int(configProvider.maxEventsInBatch), payloadBasedLimit)
        var inserted = 0

        func flushBatch(eventIds: inout Set<String>, spanIds: inout Set<String>) async {
            guard !eventIds.isEmpty || !spanIds.isEmpty else { return }

            let batchId = idProvider.uuid()
            let batch = BatchEntity(batchId: batchId, eventIds: Array(eventIds), spanIds: Array(spanIds), createdAt: timeProvider.now())
            if await batchStore.insertBatch(batch) {
                inserted += 1
                await eventStore.updateBatchId(batchId, for: Array(eventIds))
                await spanStore.updateBatchId(batchId, for: Array(spanIds))
            } else {
                logger.internalLog(level: .error, message: "Exporter: Failed to insert batch \(batchId)", error: nil, data: nil)
            }

            eventIds.removeAll()
            spanIds.removeAll()
        }

        var currentEventIds = Set<String>()
        var currentSpanIds = Set<String>()

        // Process all sessions
        for sessionId in orderedSessionIds {
            let events = await eventStore.getUnBatchedEvents(eventCount: Number.max, ascending: true, sessionId: sessionId)

            for eventId in events {
                currentEventIds.insert(eventId)

                if currentEventIds.count + currentSpanIds.count >= maxBatchSize {
                    await flushBatch(eventIds: &currentEventIds, spanIds: &currentSpanIds)
                }
            }
        }

        // Process all spans
        for spanId in unbatchedSpans {
            currentSpanIds.insert(spanId)

            if currentEventIds.count + currentSpanIds.count >= maxBatchSize {
                await flushBatch(eventIds: &currentEventIds, spanIds: &currentSpanIds)
            }
        }

        await flushBatch(eventIds: &currentEventIds, spanIds: &currentSpanIds)

        logger.internalLog(level: .debug, message: "Exporter: total batches inserted: \(inserted)", error: nil, data: nil)
        return inserted
    }
}

private extension BaseExporter {
    func deleteEventsAndSpans(_ batch: BatchEntity, events: [EventEntity], spans: [SpanEntity]) async {
        await eventStore.deleteEvents(eventIds: events.map { $0.id })
        await spanStore.deleteSpans(spanIds: spans.map { $0.spanId })
        await batchStore.deleteBatch(batch.batchId)
    }

    func deleteBatch(_ batch: BatchEntity) async {
        await batchStore.deleteBatch(batch.batchId)
        await eventStore.deleteEvents(eventIds: batch.eventIds)
        await spanStore.deleteSpans(spanIds: batch.spanIds)
    }

    func getBatchIds() async -> [String] {
        await batchStore.getBatches(Int.max).map { $0.batchId }
    }
}

private struct EventsResponse: Codable {
    let attachments: [ResponseAttachment]?
}

// swiftlint:disable identifier_name - property names must match the server's JSON keys
private struct ResponseAttachment: Codable {
    let id: String
    let type: String
    let filename: String
    let upload_url: String
    let expires_at: String
    let headers: [String: String]?
}
// swiftlint:enable identifier_name
