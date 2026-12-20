//
//  ExporterTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 26/01/26.
//

import XCTest
@testable import Measure

final class BaseExporterTests: XCTestCase {
    private var exporter: BaseExporter!
    private var network: MockNetworkClient!
    private var http: MockHttpClient!
    private var eventStore: MockEventStore!
    private var spanStore: MockSpanStore!
    private var batchStore: MockBatchStore!
    private var attachmentStore: MockAttachmentStore!
    private var sessionStore: MockSessionStore!
    private var config: MockConfigProvider!
    private var systemFileManager: MockSystemFileManager!
    private var runner: MockBackgroundTaskRunner!
    private var exportQueue: SerialTaskQueue!
    private var logger: MockLogger!

    override func setUp() {
        super.setUp()
        setUpExporter()
    }

    private func setUpExporter() {
        network = MockNetworkClient()
        http = MockHttpClient()
        eventStore = MockEventStore()
        spanStore = MockSpanStore()
        batchStore = MockBatchStore()
        attachmentStore = MockAttachmentStore()
        sessionStore = MockSessionStore()
        config = MockConfigProvider()
        config.batchExportIntervalMs = 0
        config.attachmentExportIntervalMs = 0
        systemFileManager = MockSystemFileManager()
        runner = MockBackgroundTaskRunner()
        logger = MockLogger()
        exportQueue = SerialTaskQueue()

        exporter = BaseExporter(
            logger: logger,
            idProvider: MockIdProvider(),
            taskQueue: exportQueue,
            timeProvider: MockTimeProvider(),
            networkClient: network,
            httpClient: http,
            eventStore: eventStore,
            spanStore: spanStore,
            batchStore: batchStore,
            attachmentStore: attachmentStore,
            sessionStore: sessionStore,
            configProvider: config,
            systemFileManager: systemFileManager,
            backgroundTaskRunner: runner
        )
    }

    override func tearDown() {
        exporter = nil
        network = nil
        http = nil
        eventStore = nil
        spanStore = nil
        batchStore = nil
        attachmentStore = nil
        sessionStore = nil
        config = nil
        systemFileManager = nil
        runner = nil
        exportQueue = nil
        logger = nil
    }

    /// Runs an export, and any export triggered during it, to completion.
    private func runExport() async {
        exporter.export()
        await drainExports()
    }

    private func drainExports() async {
        var begun: Int
        repeat {
            begun = runner.begunTaskIds.count
            await exportQueue.submit {}.value
        } while runner.begunTaskIds.count != begun || runner.endedTaskIds.count != begun
    }

    private func taskId(_ rawValue: Int) -> UIBackgroundTaskIdentifier {
        UIBackgroundTaskIdentifier(rawValue: rawValue)
    }

    private func makeEvent(id: String, sessionId: String) -> EventEntity {
        EventEntity(
            id: id,
            sessionId: sessionId,
            timestamp: "t",
            type: "custom",
            exception: nil,
            attachments: nil,
            attributes: nil,
            userDefinedAttributes: nil,
            gestureClick: nil,
            gestureLongClick: nil,
            gestureScroll: nil,
            userTriggered: false,
            timestampInMillis: 1,
            batchId: nil,
            lifecycleApp: nil,
            lifecycleViewController: nil,
            lifecycleSwiftUI: nil,
            cpuUsage: nil,
            memoryUsage: nil,
            coldLaunch: nil,
            warmLaunch: nil,
            hotLaunch: nil,
            http: nil,
            networkChange: nil,
            customEvent: nil,
            screenView: nil,
            bugReport: nil,
            sessionStartData: nil,
            log: nil,
            appHang: nil,
            needsReporting: false,
            pendingResolution: false
        )
    }

    private func makeSpan(id: String, sessionId: String) -> SpanEntity {
        let start: Int64 = 1
        let end: Int64 = 2

        return SpanEntity(
            name: "span",
            traceId: "trace",
            spanId: id,
            parentId: nil,
            sessionId: sessionId,
            startTime: start,
            startTimeString: "start",
            endTime: end,
            endTimeString: "end",
            duration: end - start,
            status: nil,
            attributes: nil,
            userDefinedAttrs: nil,
            checkpoints: nil,
            hasEnded: true,
            isSampled: true,
            batchId: nil
        )
    }

    private func insertBatch(_ batchId: String, eventId: String) {
        eventStore.insertEvent(event: makeEvent(id: eventId, sessionId: "s1"))
        _ = batchStore.insertBatch(.init(batchId: batchId, eventIds: [eventId], spanIds: [], createdAt: 0))
    }

    private func insertUploadableAttachment(id: String, uploadUrl: String? = nil, headers: Data = Data("{}".utf8)) {
        let attachment = MsrUploadAttachment(
            id: id,
            name: "screenshot.webp",
            type: .screenshot,
            size: 1,
            bytes: Data([1]),
            path: nil,
            uploadUrl: uploadUrl ?? "https://example.com/\(id)",
            expiresAt: nil,
            headers: headers
        )
        attachmentStore.insert(attachment: attachment, sessionId: "s1")
    }

    func testEndsBackgroundTaskWhenExportFinishes() async {
        await runExport()

        XCTAssertEqual(runner.begunTaskIds, [taskId(1)])
        XCTAssertEqual(runner.endedTaskIds, [taskId(1)])
    }

    func testEndsBackgroundTaskOnceWhenItExpiresDuringExport() async {
        insertBatch("b1", eventId: "e1")
        network.onExecute = { self.runner.expire(self.taskId(1)) }

        await runExport()

        XCTAssertEqual(runner.endedTaskIds, [taskId(1)])
    }

    func testExportTriggeredAfterExpiryRunsAfterExpiredExportFinishes() async {
        insertBatch("b1", eventId: "e1")
        network.executeResponse = .error(.serverError(responseCode: 500, body: nil))
        var inFlight = 0
        var maxInFlight = 0
        network.onExecute = {
            inFlight += 1
            maxInFlight = max(maxInFlight, inFlight)
            if self.runner.begunTaskIds.count == 1 {
                self.runner.expire(self.taskId(1))
                self.exporter.export()
            }
            inFlight -= 1
        }

        await runExport()

        XCTAssertEqual(network.executedBatchIds, ["b1", "b1"])
        XCTAssertEqual(maxInFlight, 1)
        XCTAssertEqual(runner.endedTaskIds, [taskId(1), taskId(2)])
    }

    func testExpiry_stopsBeforeNextBatchAndAttachments() async {
        insertBatch("b1", eventId: "e1")
        insertBatch("b2", eventId: "e2")
        insertUploadableAttachment(id: "a1")
        network.onExecute = { self.runner.expire(self.taskId(1)) }

        await runExport()

        XCTAssertEqual(network.executedBatchIds, ["b1"])
        XCTAssertNil(batchStore.getBatch("b1"))
        XCTAssertNotNil(batchStore.getBatch("b2"))
        XCTAssertTrue(http.uploadedUrls.isEmpty)
        XCTAssertEqual(attachmentStore.allAttachments().count, 1)
    }

    func testExpiry_stopsBeforeNextAttachment() async {
        insertUploadableAttachment(id: "a1")
        insertUploadableAttachment(id: "a2")
        http.onUpload = { self.runner.expire(self.taskId(1)) }

        await runExport()

        XCTAssertEqual(http.uploadedUrls.count, 1)
        XCTAssertEqual(attachmentStore.allAttachments().count, 1)
    }

    func testExpiry_doesNotCreateNewBatches() async {
        insertBatch("b1", eventId: "e1")
        eventStore.updateBatchId("b1", for: ["e1"])
        eventStore.insertEvent(event: makeEvent(id: "e2", sessionId: "s1"))
        network.onExecute = { self.runner.expire(self.taskId(1)) }

        await runExport()

        XCTAssertTrue(batchStore.getBatches(10).isEmpty)
        XCTAssertEqual(eventStore.getUnBatchedEvents(eventCount: 10, ascending: true, sessionId: nil), ["e2"])
    }

    func testExpiry_endsWaitBetweenBatches() async {
        config.batchExportIntervalMs = 60_000
        insertBatch("b1", eventId: "e1")
        insertBatch("b2", eventId: "e2")
        network.onExecute = {
            let expire = DispatchWorkItem { self.runner.expire(self.taskId(1)) }
            DispatchQueue.global().asyncAfter(deadline: .now() + 0.2, execute: expire)
        }
        let start = Date()

        await runExport()

        XCTAssertLessThan(Date().timeIntervalSince(start), 10)
        XCTAssertEqual(network.executedBatchIds, ["b1"])
    }

    func testExpiry_beforeExportStarts_sendsNothing() async {
        insertBatch("b1", eventId: "e1")
        exportQueue.submit { try? await Task.sleep(nanoseconds: 300_000_000) }

        exporter.export()
        runner.expire(taskId(1))
        await drainExports()

        XCTAssertTrue(network.executedBatchIds.isEmpty)
        XCTAssertEqual(runner.endedTaskIds, [taskId(1)])
    }

    func testExpiredExportFinishing_doesNotLetThirdExportStart() async {
        insertBatch("b1", eventId: "e1")
        network.executeResponse = .error(.serverError(responseCode: 500, body: nil))
        network.onExecute = {
            if self.runner.begunTaskIds.count == 1 { self.runner.expire(self.taskId(1)) }
            // The first call starts a second export. The call from the second export must be skipped.
            self.exporter.export()
        }

        await runExport()

        XCTAssertEqual(runner.begunTaskIds, [taskId(1), taskId(2)])
        XCTAssertEqual(network.executedBatchIds, ["b1", "b1"])
    }

    func testSkipsExportWhenAlreadyRunning() async {
        insertBatch("b1", eventId: "e1")
        network.onExecute = { self.exporter.export() }

        await runExport()

        XCTAssertEqual(network.executedBatchIds, ["b1"])
        XCTAssertEqual(runner.begunTaskIds, [taskId(1)])
    }

    func testCanExportAgainAfterExportFinishes() async {
        await runExport()
        await runExport()

        XCTAssertEqual(runner.begunTaskIds, [taskId(1), taskId(2)])
        XCTAssertEqual(runner.endedTaskIds, [taskId(1), taskId(2)])
    }

    func testStopsSendingBatchesAfterFailure() async {
        insertBatch("b1", eventId: "e1")
        insertBatch("b2", eventId: "e2")
        network.executeResponse = .error(.serverError(responseCode: 500, body: nil))

        await runExport()

        XCTAssertEqual(network.executedBatchIds, ["b1"])
        XCTAssertNotNil(batchStore.getBatch("b1"))
        XCTAssertNotNil(batchStore.getBatch("b2"))
    }

    func testDoesNotCreateNewBatchesWhenExistingBatchFails() async {
        insertBatch("b1", eventId: "e1")
        eventStore.insertEvent(event: makeEvent(id: "e2", sessionId: "s1"))
        // MockEventStore treats events without a batch id as unbatched.
        eventStore.updateBatchId("b1", for: ["e1"])
        network.executeResponse = .error(.serverError(responseCode: 500, body: nil))

        await runExport()

        XCTAssertEqual(batchStore.getBatches(10).map { $0.batchId }, ["b1"])
        XCTAssertEqual(eventStore.getUnBatchedEvents(eventCount: 10, ascending: true, sessionId: nil), ["e2"])
    }

    func testKeepsBatchOnRateLimitAndResendsItWithSameId() async {
        insertBatch("b1", eventId: "e1")
        network.executeResponse = .error(.rateLimitError(body: nil))
        await runExport()
        XCTAssertNotNil(batchStore.getBatch("b1"))

        network.executeResponse = .success(body: nil, eTag: nil, cacheControl: nil)
        await runExport()

        XCTAssertEqual(network.executedBatchIds, ["b1", "b1"])
        XCTAssertNil(batchStore.getBatch("b1"))
    }

    func testEmptyBatchStopsSendingRemainingBatches() async {
        _ = batchStore.insertBatch(.init(batchId: "b1", eventIds: ["missing"], spanIds: [], createdAt: 0))
        insertBatch("b2", eventId: "e2")

        await runExport()

        XCTAssertNil(batchStore.getBatch("b1"))
        XCTAssertNotNil(batchStore.getBatch("b2"))
        XCTAssertTrue(network.executedBatchIds.isEmpty)
    }

    func testUploadsAttachmentsWhenBatchFails() async {
        insertBatch("b1", eventId: "e1")
        insertUploadableAttachment(id: "a1")
        network.executeResponse = .error(.serverError(responseCode: 500, body: nil))

        await runExport()

        XCTAssertEqual(http.uploadedUrls.map { $0.absoluteString }, ["https://example.com/a1"])
        XCTAssertEqual(attachmentStore.deletedAttachmentIds, ["a1"])
    }

    /// Stores a batch whose response returns an upload URL for one attachment named after the batch.
    private func insertBatchWithAttachment(_ batchId: String) {
        insertBatch(batchId, eventId: "event-\(batchId)")
        let attachment = MsrUploadAttachment(
            id: batchId, name: "screenshot.webp", type: .screenshot, size: 1, bytes: Data([1]),
            path: nil, uploadUrl: nil, expiresAt: nil, headers: nil
        )
        attachmentStore.insert(attachment: attachment, sessionId: "s1")
    }

    /// Returns the batches and uploads in the order they were sent.
    private func recordRequests() -> () -> [String] {
        var requests: [String] = []
        network.onExecute = {
            let batchId = self.network.lastBatchId ?? ""
            requests.append("batch \(batchId)")
            self.network.executeResponse = .success(body: """
            {"attachments":[{"id":"\(batchId)","type":"screenshot","filename":"screenshot.webp","upload_url":"https://example.com/\(batchId)","expires_at":"x","headers":{}}]}
            """, eTag: nil, cacheControl: nil)
        }
        http.onUpload = { requests.append("upload \(self.http.uploadedUrls.last?.lastPathComponent ?? "")") }
        return { requests }
    }

    func testUploadsAttachmentsAfterEachBatch() async {
        insertBatchWithAttachment("b1")
        insertBatchWithAttachment("b2")
        let requests = recordRequests()

        await runExport()

        XCTAssertEqual(requests(), ["batch b1", "upload b1", "batch b2", "upload b2"])
    }

    func testDeletesBatchBeforeUploadingItsAttachments() async {
        insertBatchWithAttachment("b1")
        _ = recordRequests()
        var batchDuringUpload: BatchEntity?
        var eventsDuringUpload: Int?
        http.onUpload = {
            batchDuringUpload = self.batchStore.getBatch("b1")
            eventsDuringUpload = self.eventStore.getEventsCount()
        }

        await runExport()

        XCTAssertEqual(http.uploadedUrls.count, 1)
        XCTAssertNil(batchDuringUpload)
        XCTAssertEqual(eventsDuringUpload, 0)
    }

    func testFailedUploadDoesNotStopRemainingBatchesAndIsRetried() async {
        insertBatchWithAttachment("b1")
        insertBatch("b2", eventId: "e2")
        let requests = recordRequests()
        http.uploadResponse = .error(.serverError(responseCode: 500, body: nil))

        await runExport()

        // Tried after b1, after b2 and at the end of the export.
        XCTAssertEqual(requests(), ["batch b1", "upload b1", "batch b2", "upload b1", "upload b1"])
        XCTAssertEqual(attachmentStore.allAttachments().map { $0.id }, ["b1"])
    }

    func testResponsesWithoutAttachments_doNotLogDecodingError() async {
        for body in [#"{"attachments":null}"#, #"{"attachments":[]}"#, "{}"] {
            insertBatch("b1", eventId: "e1")
            network.executeResponse = .success(body: body, eTag: nil, cacheControl: nil)

            await runExport()

            XCTAssertNil(batchStore.getBatch("b1"), body)
        }
        XCTAssertFalse(logger.logs.contains { $0.contains("failed to decode attachment metadata") })
    }

    func testDoesNotWaitAfterLastAttachment() async {
        config.attachmentExportIntervalMs = 1_000
        insertUploadableAttachment(id: "a1")
        let start = Date()

        await runExport()

        XCTAssertEqual(http.uploadedUrls.count, 1)
        XCTAssertLessThan(Date().timeIntervalSince(start), 0.9)
    }

    func testUploadsAllAttachmentsAcrossFetches() async {
        for i in 0..<12 { insertUploadableAttachment(id: "a\(i)") }

        await runExport()

        XCTAssertEqual(Set(http.uploadedUrls).count, 12)
        XCTAssertEqual(http.uploadedUrls.count, 12)
        XCTAssertTrue(attachmentStore.allAttachments().isEmpty)
    }

    func testAttachmentClientErrorDeletesAttachmentAndStops() async {
        insertUploadableAttachment(id: "a1")
        insertUploadableAttachment(id: "a2")
        http.uploadResponse = .error(.clientError(responseCode: 403, body: nil, cacheControl: nil))

        await runExport()

        XCTAssertEqual(http.uploadedUrls.count, 1)
        XCTAssertEqual(attachmentStore.allAttachments().count, 1)
    }

    func testRetryableAttachmentErrorsKeepAttachmentsAndStop() async {
        let errors: [HttpError] = [.rateLimitError(body: nil), .serverError(responseCode: 500, body: nil), .unknownError("offline")]
        insertUploadableAttachment(id: "a1")
        insertUploadableAttachment(id: "a2")

        for (index, error) in errors.enumerated() {
            http.uploadResponse = .error(error)
            await runExport()

            XCTAssertEqual(http.uploadedUrls.count, index + 1, "\(error)")
            XCTAssertEqual(attachmentStore.allAttachments().count, 2, "\(error)")
        }
    }

    func testDeletesInvalidAttachmentsWithoutUploadingAndContinues() async {
        insertUploadableAttachment(id: "noUrl", uploadUrl: "")
        insertUploadableAttachment(id: "badHeaders", headers: Data("nope".utf8))
        insertUploadableAttachment(id: "valid")

        await runExport()

        XCTAssertEqual(http.uploadedUrls.map { $0.absoluteString }, ["https://example.com/valid"])
        XCTAssertEqual(Set(attachmentStore.deletedAttachmentIds), ["noUrl", "badHeaders", "valid"])
    }

    func testWaitsBetweenBatches() async {
        config.batchExportIntervalMs = 200
        insertBatch("b1", eventId: "e1")
        insertBatch("b2", eventId: "e2")
        var sentAt: [Date] = []
        network.onExecute = { sentAt.append(Date()) }

        await runExport()

        XCTAssertEqual(sentAt.count, 2)
        XCTAssertGreaterThanOrEqual(sentAt[1].timeIntervalSince(sentAt[0]), 0.2)
    }

    func testWaitsBetweenAttachments() async {
        config.attachmentExportIntervalMs = 200
        insertUploadableAttachment(id: "a1")
        insertUploadableAttachment(id: "a2")
        var sentAt: [Date] = []
        http.onUpload = { sentAt.append(Date()) }

        await runExport()

        XCTAssertEqual(sentAt.count, 2)
        XCTAssertGreaterThanOrEqual(sentAt[1].timeIntervalSince(sentAt[0]), 0.2)
    }

    /// Mixes failures, expiries and repeated export calls. Events may only leave the store after a
    /// success or a client error, requests never overlap, and a batch never changes between attempts.
    func testFuzzExportsNeverLoseEventsOrOverlap() async { // swiftlint:disable:this function_body_length
        for seed in UInt64(1)...50 {
            setUpExporter()
            var random = SeededGenerator(seed: seed)
            config.maxEventsInBatch = Number.random(in: 1...5, using: &random)

            var inserted = Set<String>()
            var settled = Set<String>()
            var eventsByBatch: [String: Set<String>] = [:]
            var inFlight = 0

            network.onExecute = {
                inFlight += 1
                XCTAssertEqual(inFlight, 1, "overlapping requests, seed \(seed)")

                let batchId = self.network.lastBatchId ?? ""
                let eventIds = Set(self.network.lastEvents.map { $0.id })
                XCTAssertEqual(eventsByBatch[batchId] ?? eventIds, eventIds, "batch changed, seed \(seed)")
                XCTAssertTrue(settled.isDisjoint(with: eventIds), "settled event resent, seed \(seed)")
                eventsByBatch[batchId] = eventIds

                switch Int.random(in: 0..<8, using: &random) {
                case 0: self.network.executeResponse = .error(.serverError(responseCode: 500, body: nil))
                case 1: self.network.executeResponse = .error(.rateLimitError(body: nil))
                case 2: self.network.executeResponse = .error(.unknownError("offline"))
                case 3:
                    self.network.executeResponse = .error(.clientError(responseCode: 400, body: nil, cacheControl: nil))
                    settled.formUnion(eventIds)
                default:
                    self.network.executeResponse = .success(body: nil, eTag: nil, cacheControl: nil)
                    settled.formUnion(eventIds)
                }

                if Int.random(in: 0..<4, using: &random) == 0, let current = self.runner.begunTaskIds.last {
                    self.runner.expire(current)
                }
                if Bool.random(using: &random) { self.exporter.export() }
                inFlight -= 1
            }

            for round in 0..<10 {
                for index in 0..<Int.random(in: 0...8, using: &random) {
                    let id = "e\(round)-\(index)"
                    inserted.insert(id)
                    eventStore.insertEvent(event: makeEvent(id: id, sessionId: "s\(index % 3)"))
                }
                await runExport()

                let stored = Set(eventStore.getAllEvents().map { $0.id })
                XCTAssertEqual(stored, inserted.subtracting(settled), "seed \(seed), round \(round)")
                XCTAssertEqual(Set(runner.endedTaskIds), Set(runner.begunTaskIds), "seed \(seed)")
                XCTAssertEqual(runner.endedTaskIds.count, runner.begunTaskIds.count, "seed \(seed)")
            }
        }
    }

    func testExportsExistingBatch() async {
        network.executeResponse = .success(body: nil, eTag: nil, cacheControl: nil)

        let event = makeEvent(id: "e1", sessionId: "s1")
        eventStore.insertEvent(event: event)

        let batch = BatchEntity(batchId: "b1", eventIds: ["e1"], spanIds: [], createdAt: 0)
        _ = batchStore.insertBatch(batch)

        await runExport()

        XCTAssertEqual(network.lastBatchId, "b1")
    }

    func testDeletesBatchOnSuccess() async {
        network.executeResponse = .success(body: nil, eTag: nil, cacheControl: nil)

        let event = makeEvent(id: "e1", sessionId: "s1")
        eventStore.insertEvent(event: event)

        _ = batchStore.insertBatch(
            BatchEntity(batchId: "b1", eventIds: ["e1"], spanIds: [], createdAt: 0)
        )

        await runExport()

        XCTAssertNil(batchStore.getBatch("b1"))
        XCTAssertEqual(eventStore.getEventsCount(), 0)
    }

    func testDoesNotDeleteBatchOnServerError() async {
        network.executeResponse = .error(.serverError(responseCode: 500, body: nil))

        let event = makeEvent(id: "e1", sessionId: "s1")
        eventStore.insertEvent(event: event)

        _ = batchStore.insertBatch(
            BatchEntity(batchId: "b1", eventIds: ["e1"], spanIds: [], createdAt: 0)
        )

        await runExport()

        XCTAssertNotNil(batchStore.getBatch("b1"))
        XCTAssertEqual(eventStore.getEventsCount(), 1)
    }

    func testUploadsAttachmentsAfterExport() async {
        let json = """
        {"attachments":[{"id":"a1","type":"screenshot","filename":"layout_snapshot.png","upload_url":"https://example.com/a1","expires_at":"x","headers":{}}]}
        """

        network.executeResponse = .success(body: json, eTag: nil, cacheControl: nil)
        http.uploadResponse = .success(body: nil, eTag: nil, cacheControl: nil)

        let event = makeEvent(id: "e1", sessionId: "s1")
        eventStore.insertEvent(event: event)

        _ = batchStore.insertBatch(
            BatchEntity(batchId: "b1", eventIds: ["e1"], spanIds: [], createdAt: 0)
        )

        let imageData = Data([1, 2, 3])
        let attachment = MsrUploadAttachment(
            id: "a1",
            name: "layout_snapshot.png",
            type: .screenshot,
            size: Number(imageData.count),
            bytes: imageData,
            path: nil,
            uploadUrl: nil,
            expiresAt: nil,
            headers: nil
        )

        attachmentStore.insert(attachment: attachment, sessionId: "e1")

        await runExport()

        XCTAssertEqual(http.uploadedUrls.first?.absoluteString, "https://example.com/a1")
    }

    func testExportsExistingBatchesInOrder() async {
        network.executeResponse = .success(body: nil, eTag: nil, cacheControl: nil)
        
        eventStore.insertEvent(event: makeEvent(id: "e1", sessionId: "s1"))
        _ = batchStore.insertBatch(.init(batchId: "b1", eventIds: ["e1"], spanIds: [], createdAt: 0))
        
        eventStore.insertEvent(event: makeEvent(id: "e2", sessionId: "s2"))
        _ = batchStore.insertBatch(.init(batchId: "b2", eventIds: ["e2"], spanIds: [], createdAt: 0))
        
        await runExport()

        XCTAssertEqual(network.executedBatchIds, ["b1", "b2"])
    }
    
    func testExportsBatchWithEventsAndSpans() async {
        network.executeResponse = .success(body: nil, eTag: nil, cacheControl: nil)
        
        eventStore.insertEvent(event: makeEvent(id: "e1", sessionId: "s1"))
        spanStore.insertSpan(span: makeSpan(id: "sp1", sessionId: "s1"))
        
        _ = batchStore.insertBatch(.init(batchId: "b1", eventIds: ["e1"], spanIds: ["sp1"], createdAt: 0))
        
        await runExport()

        XCTAssertEqual(network.lastEvents.count, 1)
        XCTAssertEqual(network.lastSpans.count, 1)
    }
    
    func testDeletesInvalidEmptyBatch() async {
        _ = batchStore.insertBatch(.init(batchId: "b1", eventIds: [], spanIds: [], createdAt: 0))
        
        await runExport()

        XCTAssertNil(batchStore.getBatch("b1"))
    }
    
    func testDeletesInvalidBatchWhenPacketsMissing() async {
        _ = batchStore.insertBatch(.init(batchId: "b1", eventIds: ["ghost"], spanIds: ["ghost"], createdAt: 0))
        
        await runExport()

        XCTAssertNil(batchStore.getBatch("b1"))
    }
    
    func testHandlesNilResponseBodyGracefully() async {
        network.executeResponse = .success(body: nil, eTag: nil, cacheControl: nil)
        
        eventStore.insertEvent(event: makeEvent(id: "e1", sessionId: "s1"))
        _ = batchStore.insertBatch(.init(batchId: "b1", eventIds: ["e1"], spanIds: [], createdAt: 0))
        
        await runExport()

        XCTAssertNil(batchStore.getBatch("b1"))
    }
    
    func testHandlesMalformedResponseBody() async {
        network.executeResponse = .success(body: "nope", eTag: nil, cacheControl: nil)
        
        eventStore.insertEvent(event: makeEvent(id: "e1", sessionId: "s1"))
        _ = batchStore.insertBatch(.init(batchId: "b1", eventIds: ["e1"], spanIds: [], createdAt: 0))
        
        await runExport()

        XCTAssertNil(batchStore.getBatch("b1"))
    }
    
    func testDeletesBatchOnClientError() async {
        network.executeResponse = .error(.clientError(responseCode: 400, body: nil, cacheControl: nil))
        
        eventStore.insertEvent(event: makeEvent(id: "e1", sessionId: "s1"))
        _ = batchStore.insertBatch(.init(batchId: "b1", eventIds: ["e1"], spanIds: [], createdAt: 0))
        
        await runExport()

        XCTAssertNil(batchStore.getBatch("b1"))
    }
    
    func testDoesNotDeleteBatchOnUnknownError() async {
        network.executeResponse = .error(.unknownError("DummyError"))
        
        eventStore.insertEvent(event: makeEvent(id: "e1", sessionId: "s1"))
        _ = batchStore.insertBatch(.init(batchId: "b1", eventIds: ["e1"], spanIds: [], createdAt: 0))
        
        await runExport()

        XCTAssertNotNil(batchStore.getBatch("b1"))
    }

    func testCreatesMultipleBatchesWhenEventsExceedConfigLimit() async {
        config.maxEventsInBatch = 5
        network.executeResponse = .success(body: nil, eTag: nil, cacheControl: nil)

        for i in 0..<11 {
            eventStore.insertEvent(event: makeEvent(id: "e\(i)", sessionId: "s1"))
        }

        await runExport()

        XCTAssertEqual(network.executedEventCounts.count, 3)
        XCTAssertTrue(network.executedEventCounts.allSatisfy { $0 <= 5 })
        XCTAssertEqual(network.executedEventCounts.reduce(0, +), 11)
    }

    func testSpansAreSplitIntoMultipleBatches() async {
        config.maxEventsInBatch = 3
        network.executeResponse = .success(body: nil, eTag: nil, cacheControl: nil)

        for i in 0..<7 {
            spanStore.insertSpan(span: makeSpan(id: "sp\(i)", sessionId: "s1"))
        }

        await runExport()

        XCTAssertEqual(network.executedSpanCounts.count, 3)
        XCTAssertTrue(network.executedSpanCounts.allSatisfy { $0 <= 3 })
        XCTAssertEqual(network.executedSpanCounts.reduce(0, +), 7)
    }

    func testPayloadLimitSplitsBatchWhenConfigLimitIsLarger() async {
        // payload limit: 9 MB / 1 KB = 8_789 events per batch
        config.maxEventsInBatch = 20_000
        network.executeResponse = .success(body: nil, eTag: nil, cacheControl: nil)

        for i in 0..<8_790 {
            eventStore.insertEvent(event: makeEvent(id: "e\(i)", sessionId: "s1"))
        }

        await runExport()

        XCTAssertEqual(network.executedEventCounts.count, 2)
        XCTAssertEqual(network.executedEventCounts[0], 8_789)
        XCTAssertEqual(network.executedEventCounts[1], 1)
    }

    func testUsesConfigLimitWhenSmallerThanPayloadLimit() async {
        // config limit (5) < payload limit (8_789), so config wins
        config.maxEventsInBatch = 5
        network.executeResponse = .success(body: nil, eTag: nil, cacheControl: nil)

        for i in 0..<6 {
            eventStore.insertEvent(event: makeEvent(id: "e\(i)", sessionId: "s1"))
        }

        await runExport()

        XCTAssertEqual(network.executedEventCounts.count, 2)
        XCTAssertEqual(network.executedEventCounts[0], 5)
        XCTAssertEqual(network.executedEventCounts[1], 1)
    }

    func testMixedEventsAndSpansRespectPayloadLimit() async {
        config.maxEventsInBatch = 5
        network.executeResponse = .success(body: nil, eTag: nil, cacheControl: nil)

        for i in 0..<4 {
            eventStore.insertEvent(event: makeEvent(id: "e\(i)", sessionId: "s1"))
        }
        for i in 0..<4 {
            spanStore.insertSpan(span: makeSpan(id: "sp\(i)", sessionId: "s1"))
        }

        await runExport()

        let totalItems = zip(network.executedEventCounts, network.executedSpanCounts)
            .map { $0 + $1 }
        XCTAssertTrue(totalItems.allSatisfy { $0 <= 5 })
        XCTAssertEqual(network.executedEventCounts.reduce(0, +), 4)
        XCTAssertEqual(network.executedSpanCounts.reduce(0, +), 4)
    }

    func testEncodingForScreenshot() {
        let attachment = makeAttachment(type: .screenshot, filename: "test.webp")
        XCTAssertEqual(attachment.contentType, screenshotContentTypeWebp)
    }

    func testEncodingForImages() {
        let attachment = makeAttachment(type: .screenshot, filename: "test.png")
        XCTAssertEqual(attachment.contentType, screenshotContentTypePng)
    }

    func testContentTypeAndEncodingForLayoutSnapshotJson() {
        let attachment = makeAttachment(type: .layoutSnapshotJson, filename: "test")
        XCTAssertEqual(attachment.contentType, layoutSnapshotJsonContentType)
        XCTAssertEqual(attachment.contentEncoding, layoutSnapshotJsonContentEncoding)
    }

    private func makeAttachment(type: AttachmentType, filename: String) -> MsrUploadAttachment {
        MsrUploadAttachment(
            id: "test",
            name: filename,
            type: type,
            size: 0,
            bytes: nil,
            path: nil,
            uploadUrl: nil,
            expiresAt: nil,
            headers: nil
        )
    }
}
