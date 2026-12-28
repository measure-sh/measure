//
//  ExporterStoreIntegrationTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 23/12/26.
//

@testable import Measure
import XCTest

final class ExporterStoreIntegrationTests: XCTestCase {
    private var directory: URL!

    override func setUpWithError() throws {
        try super.setUpWithError()
        directory = FileManager.default.temporaryDirectory.appendingPathComponent("ExporterStoreIntegrationTests-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws {
        try FileManager.default.removeItem(at: directory)
        directory = nil
        try super.tearDownWithError()
    }

    func testExportSendsAndDeletesEventsSpansAndAttachments() async {
        let sut = ExporterHarness(storeURL: directory.appendingPathComponent("test.sqlite"), seed: 1)
        sut.insertEvent(id: "e1", sessionId: "s1", needsReporting: true, attachmentIds: ["a1", "a2"])
        sut.insertEvent(id: "e2", sessionId: "s1", needsReporting: true)
        sut.insertEvent(id: "e3", sessionId: "s1", needsReporting: false)
        sut.insertSpan(id: "sp1", sessionId: "s1")

        await sut.runExport()

        XCTAssertEqual(sut.server.deliveredEventIds.sorted(), ["e1", "e2"])
        XCTAssertEqual(sut.server.deliveredSpanIds, ["sp1"])
        XCTAssertEqual(sut.server.uploadedAttachmentIds.sorted(), ["a1", "a2"])
        XCTAssertEqual(sut.eventStore.getAllEvents().map { $0.id }, ["e3"])
        XCTAssertTrue(sut.spanStore.getAllSpans().isEmpty)
        let batches = await sut.batchStore.getBatches(10)
        XCTAssertTrue(batches.isEmpty)
        XCTAssertEqual(sut.attachmentCount(), 0)
    }

    func testFailedBatchIsKeptAndSentWithTheSameContentByTheNextExport() async {
        let sut = ExporterHarness(storeURL: directory.appendingPathComponent("test.sqlite"), seed: 1)
        sut.insertEvent(id: "e1", sessionId: "s1", needsReporting: true)
        sut.insertSpan(id: "sp1", sessionId: "s1")
        sut.server.failureRate = 1

        await sut.runExport()

        let batches = await sut.batchStore.getBatches(10)
        XCTAssertEqual(batches.map { $0.eventIds }, [["e1"]])
        XCTAssertEqual(batches.map { $0.spanIds }, [["sp1"]])
        XCTAssertTrue(sut.server.deliveredEventIds.isEmpty)

        sut.server.failureRate = 0
        await sut.runExport()

        XCTAssertEqual(sut.server.deliveredEventIds, ["e1"])
        XCTAssertEqual(sut.server.deliveredSpanIds, ["sp1"])
    }

    /// Tracks signals, exports and cleans up at the same time, with random request failures and expired
    /// background tasks. Set `EXPORTER_FUZZ_SEED` to rerun one seed.
    func testFuzzConcurrentTrackingExportAndCleanup() async throws {
        let seeds: [UInt64]
        if let seed = ProcessInfo.processInfo.environment["EXPORTER_FUZZ_SEED"].flatMap(UInt64.init) {
            seeds = [seed]
        } else {
            seeds = Array(1...8)
        }
        for seed in seeds {
            await fuzz(seed: seed)
        }
    }

    private func fuzz(seed: UInt64) async {
        let sut = ExporterHarness(storeURL: directory.appendingPathComponent("fuzz-\(seed).sqlite"), seed: seed)
        sut.server.failureRate = 0.3
        sut.server.maxLatencyMs = 3

        let tracking = Task { await sut.trackRandomSignals(count: 200, seed: seed) }
        let exporting = Task { await sut.exportUntilCancelled(seed: seed &+ 1_000) }
        let cleaning = Task { await sut.cleanUpUntilCancelled() }
        let expected = await tracking.value
        await sut.waitForFailedRequest()
        exporting.cancel()
        cleaning.cancel()
        await exporting.value
        await cleaning.value

        sut.server.failureRate = 0
        for _ in 0..<3 { await sut.runExport() }

        let message = "seed \(seed)"
        XCTAssertEqual(sut.server.deliveredEventIds.sorted(), expected.eventIds.sorted(), "\(message): each reportable event is sent once")
        XCTAssertEqual(sut.server.deliveredSpanIds.sorted(), expected.spanIds.sorted(), "\(message): each span is sent once")
        XCTAssertEqual(sut.server.uploadedAttachmentIds.sorted(), expected.attachmentIds.sorted(), "\(message): each attachment is uploaded once")
        XCTAssertTrue(sut.eventStore.getAllEvents().allSatisfy { $0.batchId == nil && !$0.needsReporting }, message)
        XCTAssertTrue(sut.spanStore.getAllSpans().isEmpty, message)
        let batches = await sut.batchStore.getBatches(.max)
        XCTAssertTrue(batches.isEmpty, message)
        XCTAssertGreaterThan(sut.server.failedRequestCount, 0, "\(message): failures must be exercised")
    }
}

private struct ExpectedSignals {
    var eventIds: [String] = []
    var spanIds: [String] = []
    var attachmentIds: [String] = []
}

private final class SilentLogger: Logger {
    let enabled = false
    func log(level: LogLevel, message: String, error: Error?, data: Encodable?) {}
    func internalLog(level: LogLevel, message: String, error: Error?, data: Encodable?) {}
    func setLogCallback(_ callback: ((LogLevel, String, Error?) -> Void)?) {}
}

private final class ExpirableBackgroundTaskRunner: BackgroundTaskRunner {
    private let lock = NSLock()
    private var lastId = 0
    private var expirationHandlers: [UIBackgroundTaskIdentifier: () -> Void] = [:]

    func begin(name: String, onExpiration: @escaping () -> Void) -> UIBackgroundTaskIdentifier {
        lock.withLock {
            lastId += 1
            let taskId = UIBackgroundTaskIdentifier(rawValue: lastId)
            expirationHandlers[taskId] = onExpiration
            return taskId
        }
    }

    func end(_ taskId: UIBackgroundTaskIdentifier) {
        lock.withLock { _ = expirationHandlers.removeValue(forKey: taskId) }
    }

    func expireAll() {
        let handlers = lock.withLock { Array(expirationHandlers.values) }
        handlers.forEach { $0() }
    }
}

private final class FakeServer: NetworkClient, HttpClient, @unchecked Sendable {
    private let lock = NSLock()
    private var generator: SeededGenerator
    private var eventIds: [String] = []
    private var spanIds: [String] = []
    private var attachmentIds: [String] = []
    private var failures = 0
    private var failureRateValue = 0.0
    private var maxLatencyMsValue: UInt64 = 0

    init(seed: UInt64) {
        generator = SeededGenerator(seed: seed)
    }

    var deliveredEventIds: [String] { lock.withLock { eventIds } }
    var deliveredSpanIds: [String] { lock.withLock { spanIds } }
    var uploadedAttachmentIds: [String] { lock.withLock { attachmentIds } }
    var failedRequestCount: Int { lock.withLock { failures } }
    var failureRate: Double {
        get { lock.withLock { failureRateValue } }
        set { lock.withLock { failureRateValue = newValue } }
    }
    var maxLatencyMs: UInt64 {
        get { lock.withLock { maxLatencyMsValue } }
        set { lock.withLock { maxLatencyMsValue = newValue } }
    }

    func execute(batchId: String, events: [EventEntity], spans: [SpanEntity]) async -> HttpResponse {
        guard await acceptsRequest() else { return .error(.serverError(responseCode: 500, body: nil)) }

        lock.withLock {
            eventIds += events.map { $0.id }
            spanIds += spans.map { $0.spanId }
        }
        let attachments = events.flatMap { $0.attachments ?? [] }.map {
            """
            {"id":"\($0.id)","type":"screenshot","filename":"\($0.name)","upload_url":"https://example.com/\($0.id)",
            "expires_at":"2999-01-01T00:00:00.000Z","headers":{}}
            """
        }
        return .success(body: "{\"attachments\":[\(attachments.joined(separator: ","))]}", eTag: nil, cacheControl: nil)
    }

    func getConfig(eTag: String?) async -> ConfigResponse {
        .notModified(cacheControl: 0)
    }

    func sendJsonRequest(url: URL, method: HttpMethod, headers: [String: String], jsonBody: Data) async -> HttpResponse {
        .success(body: nil, eTag: nil, cacheControl: nil)
    }

    // swiftlint:disable:next function_parameter_count
    func uploadFile(url: URL, method: HttpMethod, contentType: String, contentEncoding: String?,
                    headers: [String: String], fileData: Data) async -> HttpResponse {
        guard await acceptsRequest() else { return .error(.serverError(responseCode: 500, body: nil)) }

        lock.withLock { attachmentIds.append(url.lastPathComponent) }
        return .success(body: nil, eTag: nil, cacheControl: nil)
    }

    private func acceptsRequest() async -> Bool {
        let (isAccepted, latencyMs) = lock.withLock { () -> (Bool, UInt64) in
            let isFirstFailure = failureRateValue > 0 && failures == 0
            let isAccepted = Double.random(in: 0..<1, using: &generator) >= failureRateValue && !isFirstFailure
            if !isAccepted { failures += 1 }
            return (isAccepted, UInt64.random(in: 0...maxLatencyMsValue, using: &generator))
        }
        if latencyMs > 0 { try? await Task.sleep(nanoseconds: latencyMs * 1_000_000) }
        return isAccepted
    }
}

private final class ExporterHarness: @unchecked Sendable {
    let eventStore: EventStore
    let spanStore: SpanStore
    let batchStore: BatchStore
    let server: FakeServer
    private let coreDataManager: MockCoreDataManager
    private let exporter: BaseExporter
    private let cleanupService: BaseDataCleanupService
    /// At the default background priority, exports may not start until tracking has finished.
    private let exportQueue = SerialTaskQueue(priority: .userInitiated)
    private let runner = ExpirableBackgroundTaskRunner()
    private let trackingQueue = DispatchQueue(label: "exporter-integration-tracking")
    private static let currentSessionId = "current"

    init(storeURL: URL, seed: UInt64) {
        let logger = SilentLogger()
        let config = MockConfigProvider()
        config.batchExportIntervalMs = 0
        config.attachmentExportIntervalMs = 0
        config.maxEventsInBatch = 7

        coreDataManager = MockCoreDataManager(sqliteStoreURL: storeURL)
        server = FakeServer(seed: seed)
        eventStore = BaseEventStore(coreDataManager: coreDataManager, logger: logger)
        spanStore = BaseSpanStore(coreDataManager: coreDataManager, logger: logger)
        batchStore = BaseBatchStore(coreDataManager: coreDataManager, logger: logger)
        let sessionStore = BaseSessionStore(coreDataManager: coreDataManager, logger: logger)
        let fileManager = MockSystemFileManager()
        let attachmentStore = BaseAttachmentStore(coreDataManager: coreDataManager, systemFileManager: fileManager, logger: logger)
        exporter = BaseExporter(logger: logger,
                                idProvider: MockIdProvider(),
                                taskQueue: exportQueue,
                                timeProvider: MockTimeProvider(),
                                networkClient: server,
                                httpClient: server,
                                eventStore: eventStore,
                                spanStore: spanStore,
                                batchStore: batchStore,
                                attachmentStore: attachmentStore,
                                sessionStore: sessionStore,
                                configProvider: config,
                                systemFileManager: fileManager,
                                backgroundTaskRunner: runner)
        cleanupService = BaseDataCleanupService(eventStore: eventStore,
                                                spanStore: spanStore,
                                                sessionStore: sessionStore,
                                                logger: logger,
                                                sessionManager: MockSessionManager(sessionId: Self.currentSessionId),
                                                configProvider: config,
                                                attachmentStore: attachmentStore,
                                                systemFileManager: fileManager,
                                                userDefaultsStorage: MockUserDefaultStorage())
        for (index, sessionId) in [Self.currentSessionId, "previous-1", "previous-2"].enumerated() {
            sessionStore.insertSession(SessionEntity(sessionId: sessionId, pid: 1, createdAt: Number(index), needsReporting: index == 1, crashed: false))
        }
    }

    func insertEvent(id: String, sessionId: String, needsReporting: Bool, attachmentIds: [String] = [], timestamp: Number = 1, pendingResolution: Bool = false) {
        let attachments = attachmentIds.map {
            MsrAttachment(name: "\($0).webp", type: .screenshot, size: 1, id: $0, bytes: Data([1]), path: nil)
        }
        eventStore.insertEvent(event: TestDataGenerator.generateEvents(id: id,
                                                                       sessionId: sessionId,
                                                                       type: pendingResolution ? "app_hang" : "custom",
                                                                       attachments: attachments,
                                                                       timestampInMillis: timestamp,
                                                                       needsReporting: needsReporting,
                                                                       pendingResolution: pendingResolution))
    }

    func insertSpan(id: String, sessionId: String) {
        spanStore.insertSpan(span: TestDataGenerator.generateSpans(spanId: id, sessionId: sessionId))
    }

    func attachmentCount() -> Int {
        guard let context = coreDataManager.backgroundContext else { return 0 }
        return context.performAndWait { (try? context.count(for: AttachmentOb.fetchRequest())) ?? 0 }
    }

    func runExport() async {
        exporter.export()
        await exportQueue.submit {}.value
    }

    func waitForFailedRequest() async {
        for _ in 0..<1_000 where server.failedRequestCount == 0 {
            try? await Task.sleep(nanoseconds: 5_000_000)
        }
    }

    func exportUntilCancelled(seed: UInt64) async {
        var generator = SeededGenerator(seed: seed)
        while !Task.isCancelled {
            exporter.export()
            try? await Task.sleep(nanoseconds: UInt64.random(in: 0...8_000_000, using: &generator))
            if Int.random(in: 0..<4, using: &generator) == 0 { runner.expireAll() }
        }
        await exportQueue.submit {}.value
    }

    /// Cleanup runs on the main thread, as it does when the app goes to the background.
    @MainActor
    func cleanUpUntilCancelled() async {
        while !Task.isCancelled {
            cleanupService.clearStaleData()
            try? await Task.sleep(nanoseconds: 8_000_000)
        }
    }

    /// Tracks on a serial queue, like the SDK does. Returns the signals that must reach the server.
    func trackRandomSignals(count: Int, seed: UInt64) async -> ExpectedSignals {
        await withCheckedContinuation { continuation in
            trackingQueue.async {
                continuation.resume(returning: self.trackRandomSignalsSynchronously(count: count, seed: seed))
            }
        }
    }

    private func trackRandomSignalsSynchronously(count: Int, seed: UInt64) -> ExpectedSignals {
        var generator = SeededGenerator(seed: seed)
        var expected = ExpectedSignals()
        var unsampledInCurrentSession: [(eventId: String, attachmentIds: [String])] = []

        for index in 0..<count {
            let sessionId = [Self.currentSessionId, "previous-1", "previous-2"].randomElement(using: &generator)!
            let timestamp = Number(index)
            if index.isMultiple(of: 10) { Thread.sleep(forTimeInterval: 0.005) }
            switch Int.random(in: 0..<100, using: &generator) {
            case 0..<65:
                let needsReporting = Bool.random(using: &generator)
                let attachmentIds = Int.random(in: 0..<4, using: &generator) == 0 ? ["a\(index)"] : []
                insertEvent(id: "e\(index)", sessionId: sessionId, needsReporting: needsReporting, attachmentIds: attachmentIds, timestamp: timestamp)
                if needsReporting {
                    expected.eventIds.append("e\(index)")
                    expected.attachmentIds += attachmentIds
                } else if sessionId == Self.currentSessionId {
                    unsampledInCurrentSession.append(("e\(index)", attachmentIds))
                }
            case 65..<85:
                insertSpan(id: "sp\(index)", sessionId: sessionId)
                expected.spanIds.append("sp\(index)")
            case 85..<95:
                insertEvent(id: "h\(index)", sessionId: sessionId, needsReporting: true, timestamp: timestamp, pendingResolution: true)
                if Bool.random(using: &generator) {
                    eventStore.resolveAppHang(eventId: "h\(index)", payload: Data("{}".utf8))
                    expected.eventIds.append("h\(index)")
                } else {
                    eventStore.deleteEvents(eventIds: ["h\(index)"])
                }
            default:
                eventStore.markTimelineForReporting(eventTimestampMillis: timestamp, durationSeconds: 300, sessionId: Self.currentSessionId)
                expected.eventIds += unsampledInCurrentSession.map { $0.eventId }
                expected.attachmentIds += unsampledInCurrentSession.flatMap { $0.attachmentIds }
                unsampledInCurrentSession.removeAll()
            }
        }
        return expected
    }
}
