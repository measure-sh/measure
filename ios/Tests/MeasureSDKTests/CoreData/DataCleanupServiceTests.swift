//
//  DataCleanupServiceTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 15/01/25.
//

import CoreData
@testable import Measure
import XCTest

final class DataCleanupServiceTests: XCTestCase {
    var coreDataManager: MockCoreDataManager!
    var logger: MockLogger!
    var eventStore: EventStore!
    var spanStore: SpanStore!
    var sessionStore: SessionStore!
    var attachmentStore: MockAttachmentStore!
    var dataCleanupService: BaseDataCleanupService!
    var sessionManager: MockSessionManager!
    var configProvider: MockConfigProvider!
    var systemFileManager: MockSystemFileManager!
    var userDefaultStorage: MockUserDefaultStorage!

    var tempBugReportDir: URL?

    override func setUp() {
        super.setUp()

        coreDataManager = MockCoreDataManager()
        logger = MockLogger()

        eventStore = BaseEventStore(coreDataManager: coreDataManager, logger: logger)
        spanStore = BaseSpanStore(coreDataManager: coreDataManager, logger: logger)
        sessionStore = BaseSessionStore(coreDataManager: coreDataManager, logger: logger)
        systemFileManager = MockSystemFileManager()
        attachmentStore = MockAttachmentStore()

        sessionManager = MockSessionManager(sessionId: "currentSession")
        configProvider = MockConfigProvider()
        userDefaultStorage = MockUserDefaultStorage()

        dataCleanupService = BaseDataCleanupService(
            eventStore: eventStore,
            spanStore: spanStore,
            sessionStore: sessionStore,
            logger: logger,
            sessionManager: sessionManager,
            configProvider: configProvider,
            attachmentStore: attachmentStore,
            systemFileManager: systemFileManager,
            userDefaultsStorage: userDefaultStorage
        )
    }

    override func tearDown() {
        if let dir = tempBugReportDir {
            try? FileManager.default.removeItem(at: dir)
        }

        tempBugReportDir = nil
        coreDataManager = nil
        logger = nil
        eventStore = nil
        spanStore = nil
        sessionStore = nil
        attachmentStore = nil
        configProvider = nil
        sessionManager = nil
        dataCleanupService = nil
        userDefaultStorage = nil

        super.tearDown()
    }

    // MARK: - Helpers

    private func makeSession(_ id: String,
                             createdAt: Int64,
                             needsReporting: Bool) -> SessionEntity {
        SessionEntity(
            sessionId: id,
            pid: 1,
            createdAt: createdAt,
            needsReporting: needsReporting,
            crashed: false
        )
    }

    // MARK: - Basic deletion

    func testDeletesUnsampledEvents_keepsSpansAndSession() {
        let e1 = TestDataGenerator.generateEvents(id: "e1", sessionId: "s1", needsReporting: false)
        let e2 = TestDataGenerator.generateEvents(id: "e2", sessionId: "s1", needsReporting: false)
        let span = TestDataGenerator.generateSpans(name: "span", sessionId: "s1")
        let session = makeSession("s1", createdAt: 1, needsReporting: false)

        eventStore.insertEvent(event: e1)
        eventStore.insertEvent(event: e2)
        spanStore.insertSpan(span: span)
        sessionStore.insertSession(session)

        dataCleanupService.clearStaleData()

        XCTAssertTrue(eventStore.getAllEvents().isEmpty)
        XCTAssertEqual(spanStore.getAllSpans().count, 1)
        XCTAssertEqual(sessionStore.getAllSessions().count, 1)
    }

    func testKeepsSampledEventsOfSessionNotNeedingReporting() {
        let sampled = TestDataGenerator.generateEvents(id: "e1", sessionId: "s1", needsReporting: true)
        let unsampled = TestDataGenerator.generateEvents(id: "e2", sessionId: "s1", needsReporting: false)
        sessionStore.insertSession(makeSession("s1", createdAt: 1, needsReporting: false))

        eventStore.insertEvent(event: sampled)
        eventStore.insertEvent(event: unsampled)

        dataCleanupService.clearStaleData()

        XCTAssertEqual(eventStore.getAllEvents().map { $0.id }, ["e1"])
        XCTAssertEqual(sessionStore.getAllSessions().map { $0.sessionId }, ["s1"])
    }

    func testKeepsUnsampledEventsPendingResolution() {
        let pending = TestDataGenerator.generateEvents(id: "e1", sessionId: "s1", needsReporting: false, pendingResolution: true)
        sessionStore.insertSession(makeSession("s1", createdAt: 1, needsReporting: false))

        eventStore.insertEvent(event: pending)

        dataCleanupService.clearStaleData()

        XCTAssertEqual(eventStore.getAllEvents().map { $0.id }, ["e1"])
    }

    func testDeletesAttachmentsOfUnsampledEvents() {
        let attachment = MsrAttachment(name: "snapshot", type: .layoutSnapshot, size: 1, id: "a1", bytes: Data("x".utf8), path: nil)
        let unsampled = TestDataGenerator.generateEvents(id: "e1", sessionId: "s1", attachments: [attachment], needsReporting: false)
        sessionStore.insertSession(makeSession("s1", createdAt: 1, needsReporting: false))

        eventStore.insertEvent(event: unsampled)

        dataCleanupService.clearStaleData()

        XCTAssertEqual(attachmentStore.deletedAttachmentIds, ["a1"])
    }

    func testDeleteSessionsAndEvents_onlyWhereNeedsReportingIsFalse() {
        let e1 = TestDataGenerator.generateEvents(id: "e1", sessionId: "s1", needsReporting: false)
        let e2 = TestDataGenerator.generateEvents(id: "e2", sessionId: "s1", needsReporting: false)
        let session = makeSession("s1", createdAt: 1, needsReporting: false)

        eventStore.insertEvent(event: e1)
        eventStore.insertEvent(event: e2)
        sessionStore.insertSession(session)

        dataCleanupService.clearStaleData()

        XCTAssertEqual(eventStore.getAllEvents().count, 0)
        XCTAssertTrue(sessionStore.getAllSessions().isEmpty)
    }

    func testDontDeleteSessionsAndEvents() {
        let e1 = TestDataGenerator.generateEvents(id: "e1", sessionId: "s1", needsReporting: true)
        let span = TestDataGenerator.generateSpans(name: "span", sessionId: "s1")
        let session = makeSession("s1", createdAt: 1, needsReporting: true)

        eventStore.insertEvent(event: e1)
        spanStore.insertSpan(span: span)
        sessionStore.insertSession(session)

        dataCleanupService.clearStaleData()

        XCTAssertEqual(eventStore.getAllEvents().count, 1)
        XCTAssertEqual(spanStore.getAllSpans().count, 1)
        XCTAssertEqual(sessionStore.getAllSessions().count, 1)
    }

    func testDontDeleteCurrentSessionAndEvents() {
        let e1 = TestDataGenerator.generateEvents(id: "e1", sessionId: "currentSession", needsReporting: false)
        let e2 = TestDataGenerator.generateEvents(id: "e2", sessionId: "s1", needsReporting: false)
        let span = TestDataGenerator.generateSpans(name: "span", sessionId: "s1")

        sessionStore.insertSession(makeSession("currentSession", createdAt: 1, needsReporting: false))
        sessionStore.insertSession(makeSession("s1", createdAt: 2, needsReporting: false))

        eventStore.insertEvent(event: e1)
        eventStore.insertEvent(event: e2)
        spanStore.insertSpan(span: span)

        dataCleanupService.clearStaleData()

        let events = eventStore.getAllEvents()
        XCTAssertEqual(events.count, 1)
        XCTAssertEqual(events.first?.sessionId, "currentSession")

        XCTAssertEqual(spanStore.getAllSpans().count, 1)
        XCTAssertEqual(sessionStore.getAllSessions().map { $0.sessionId }.sorted(), ["currentSession", "s1"])
    }

    // MARK: - Disk trimming

    func testDeletesOldestSessionIfDiskLimitBreached() {
        configProvider.maxDiskUsageInMb = 25
        configProvider.estimatedEventSizeInKb = 25_000

        sessionStore.insertSession(makeSession("s1", createdAt: 1, needsReporting: true))
        sessionStore.insertSession(makeSession("s2", createdAt: 2, needsReporting: true))
        sessionStore.insertSession(makeSession("currentSession", createdAt: 3, needsReporting: true))

        let e1 = TestDataGenerator.generateEvents(id: "e1", sessionId: "s1", needsReporting: false)
        let span = TestDataGenerator.generateSpans(name: "span", sessionId: "s2")

        eventStore.insertEvent(event: e1)
        spanStore.insertSpan(span: span)

        dataCleanupService.clearStaleData()

        let remaining = sessionStore.getAllSessions().map { $0.sessionId }
        XCTAssertEqual(remaining.sorted(), ["currentSession", "s2"])
    }

    func testTrimDoesNothingWhenUnderLimit() {
        configProvider.maxDiskUsageInMb = 50
        configProvider.estimatedEventSizeInKb = 15

        for i in 0..<100 {
            let e = TestDataGenerator.generateEvents(id: "e\(i)", sessionId: "s1", needsReporting: true)
            eventStore.insertEvent(event: e)
        }

        sessionStore.insertSession(makeSession("s1", createdAt: 1, needsReporting: true))

        dataCleanupService.clearStaleData()

        XCTAssertEqual(sessionStore.getAllSessions().count, 1)
    }

    func testTrimDoesNotDeleteCurrentSessionEvenIfOldest() {
        configProvider.maxDiskUsageInMb = 1
        configProvider.estimatedEventSizeInKb = 1000

        sessionStore.insertSession(makeSession("currentSession", createdAt: 1, needsReporting: true))

        let e = TestDataGenerator.generateEvents(id: "e1", sessionId: "currentSession", needsReporting: true)
        eventStore.insertEvent(event: e)

        dataCleanupService.clearStaleData()

        XCTAssertEqual(sessionStore.getAllSessions().count, 1)
    }

    // MARK: - trimSdkDebugLogs

    func testTrimSdkDebugLogs_doesNothingWhenDirectoryIsNil() {
        systemFileManager.sdkDebugLogsDirectory = nil

        dataCleanupService.clearStaleData()

        XCTAssertTrue(systemFileManager.deletedPaths.isEmpty)
    }

    func testTrimSdkDebugLogs_doesNothingWhenFileCountIsBelowLimit() {
        systemFileManager.sdkDebugLogsDirectory = URL(fileURLWithPath: "/mock/logs")
        systemFileManager.sdkDebugLogFiles = makeLogFileURLs(count: 3)

        dataCleanupService.clearStaleData()

        XCTAssertTrue(systemFileManager.deletedPaths.isEmpty)
    }

    func testTrimSdkDebugLogs_keepsNewestFiles() {
        systemFileManager.sdkDebugLogsDirectory = URL(fileURLWithPath: "/mock/logs")
        systemFileManager.sdkDebugLogFiles = (1...7).map {
            URL(fileURLWithPath: "/mock/logs/\($0).log")
        }

        dataCleanupService.clearStaleData()

        let remainingFiles = systemFileManager.sdkDebugLogFiles.map { $0.lastPathComponent }.sorted()
        XCTAssertEqual(remainingFiles, ["3.log", "4.log", "5.log", "6.log", "7.log"])
    }

    func testTrimSdkDebugLogs_deletesAllButFiveWhenManyFilesExist() {
        systemFileManager.sdkDebugLogsDirectory = URL(fileURLWithPath: "/mock/logs")
        systemFileManager.sdkDebugLogFiles = makeLogFileURLs(count: 10)

        dataCleanupService.clearStaleData()

        XCTAssertEqual(systemFileManager.deletedPaths.count, 5)
    }

    func testTrimSdkDebugLogs_runsEvenWhenNoSessionsToDelete() {
        systemFileManager.sdkDebugLogsDirectory = URL(fileURLWithPath: "/mock/logs")
        systemFileManager.sdkDebugLogFiles = makeLogFileURLs(count: 7)
        // No sessions inserted

        dataCleanupService.clearStaleData()

        XCTAssertEqual(systemFileManager.deletedPaths.count, 2)
    }

    private func makeLogFileURLs(count: Int) -> [URL] {
        (1...count).map { URL(fileURLWithPath: "/mock/logs/\($0).log") }
    }
}
