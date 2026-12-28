//
//  SpanStoreTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 23/12/26.
//

@testable import Measure
import XCTest

final class SpanStoreTests: XCTestCase {
    private var coreDataManager: MockCoreDataManager!
    private var spanStore: SpanStore!

    override func setUp() {
        super.setUp()
        coreDataManager = MockCoreDataManager()
        spanStore = BaseSpanStore(coreDataManager: coreDataManager, logger: MockLogger())
    }

    override func tearDown() {
        spanStore = nil
        coreDataManager = nil
        super.tearDown()
    }

    private func insertSpan(id: String, sessionId: String = "session1", startTime: Int64 = 1000) {
        spanStore.insertSpan(span: SpanEntity(name: "span-\(id)",
                                              traceId: "trace1",
                                              spanId: id,
                                              parentId: nil,
                                              sessionId: sessionId,
                                              startTime: startTime,
                                              startTimeString: "2026-12-23T00:00:01Z",
                                              endTime: 2000,
                                              endTimeString: "2026-12-23T00:00:02Z",
                                              duration: 1000,
                                              status: 1,
                                              attributes: nil,
                                              userDefinedAttrs: nil,
                                              checkpoints: nil,
                                              hasEnded: true,
                                              isSampled: true,
                                              batchId: nil))
    }

    func testGetSpansCount() {
        XCTAssertEqual(spanStore.getSpansCount(), 0)

        insertSpan(id: "1", sessionId: "session1")
        insertSpan(id: "2", sessionId: "session2")

        XCTAssertEqual(spanStore.getSpansCount(), 2)
    }

    func testGetSpansCountForSession() {
        insertSpan(id: "1", sessionId: "session1")
        insertSpan(id: "2", sessionId: "session1")
        insertSpan(id: "3", sessionId: "session2")

        XCTAssertEqual(spanStore.getSpansCount(sessionId: "session1"), 2)
        XCTAssertEqual(spanStore.getSpansCount(sessionId: "session2"), 1)
        XCTAssertEqual(spanStore.getSpansCount(sessionId: "unknown"), 0)
    }

    func testGetAllSpans() {
        insertSpan(id: "1")
        insertSpan(id: "2")

        let spans = spanStore.getAllSpans()

        XCTAssertEqual(Set(spans.map { $0.spanId }), ["1", "2"])
        XCTAssertEqual(spans.first { $0.spanId == "1" }?.name, "span-1")
    }

    func testReadsReturnEmptyValuesWhenContextIsUnavailable() {
        insertSpan(id: "1")
        coreDataManager.backgroundContext = nil

        XCTAssertEqual(spanStore.getSpansCount(), 0)
        XCTAssertEqual(spanStore.getSpansCount(sessionId: "session1"), 0)
        XCTAssertTrue(spanStore.getAllSpans().isEmpty)
    }

    func testGetSpansByIds() async {
        insertSpan(id: "1")
        insertSpan(id: "2")
        insertSpan(id: "3")

        let spans = await spanStore.getSpans(spanIds: ["1", "3", "unknown"])

        XCTAssertEqual(Set(spans?.map { $0.spanId } ?? []), ["1", "3"])
    }

    func testGetUnBatchedSpansAppliesLimitAndOrder() async {
        insertSpan(id: "1", startTime: 3000)
        insertSpan(id: "2", startTime: 1000)
        insertSpan(id: "3", startTime: 2000)

        let oldest = await spanStore.getUnBatchedSpans(spanCount: 2, ascending: true)
        let newest = await spanStore.getUnBatchedSpans(spanCount: 1, ascending: false)

        XCTAssertEqual(oldest, ["2", "3"])
        XCTAssertEqual(newest, ["1"])
    }

    func testUpdateBatchId() async {
        insertSpan(id: "1")
        insertSpan(id: "2")

        await spanStore.updateBatchId("batch1", for: ["1"])

        let spans = await spanStore.getSpans(spanIds: ["1"])
        let unBatched = await spanStore.getUnBatchedSpans(spanCount: 10, ascending: true)
        XCTAssertEqual(spans?.first?.batchId, "batch1")
        XCTAssertEqual(unBatched, ["2"])
    }

    func testDeleteSpansByIds() async throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent("SpanStoreTests-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: directory) }
        coreDataManager = MockCoreDataManager(sqliteStoreURL: directory.appendingPathComponent("MeasureModel.sqlite"))
        spanStore = BaseSpanStore(coreDataManager: coreDataManager, logger: MockLogger())
        insertSpan(id: "1")
        insertSpan(id: "2")

        await spanStore.deleteSpans(spanIds: ["1", "unknown"])

        XCTAssertEqual(spanStore.getAllSpans().map { $0.spanId }, ["2"])
    }

    func testAsyncReadsReturnEmptyValuesWhenContextIsUnavailable() async {
        insertSpan(id: "1")
        coreDataManager.backgroundContext = nil

        let spans = await spanStore.getSpans(spanIds: ["1"])
        let unBatched = await spanStore.getUnBatchedSpans(spanCount: 10, ascending: true)

        XCTAssertNil(spans)
        XCTAssertTrue(unBatched.isEmpty)
    }
}
