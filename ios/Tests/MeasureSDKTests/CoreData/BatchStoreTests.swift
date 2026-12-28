//
//  BatchStoreTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 19/10/24.
//

import CoreData
@testable import Measure
import XCTest

final class BatchStoreTests: XCTestCase {
    var batchStore: BatchStore!
    var mockCoreDataManager: MockCoreDataManager!
    var mockLogger: MockLogger!

    override func setUp() {
        super.setUp()
        mockCoreDataManager = MockCoreDataManager()
        mockLogger = MockLogger()
        batchStore = BaseBatchStore(coreDataManager: mockCoreDataManager, logger: mockLogger)
    }

    override func tearDown() {
        batchStore = nil
        mockCoreDataManager = nil
        mockLogger = nil
        super.tearDown()
    }

    func testInsertBatch() async {
        let batch1 = BatchEntity(
            batchId: "batch1",
            eventIds: ["event1", "event2"],
            spanIds: ["span1", "span2"],
            createdAt: 1_000_000
        )

        let batch2 = BatchEntity(
            batchId: "batch2",
            eventIds: ["event3", "event4"],
            spanIds: ["span3", "span4"],
            createdAt: 1_000_000
        )

        let success1 = await batchStore.insertBatch(batch1)
        let success2 = await batchStore.insertBatch(batch2)

        XCTAssertTrue(success1)
        XCTAssertTrue(success2)

        let batches = await batchStore.getBatches(10)
        XCTAssertEqual(batches.count, 2)
    }

    func testGetBatches() async {
        let batch = BatchEntity(
            batchId: "batch1",
            eventIds: ["event1", "event2"],
            spanIds: ["span1", "span2"],
            createdAt: 1_000_000
        )

        let success = await batchStore.insertBatch(batch)
        XCTAssertTrue(success)

        let batches = await batchStore.getBatches(1)

        XCTAssertEqual(batches.count, 1)
        XCTAssertEqual(batches.first?.batchId, "batch1")
    }

    func testGetBatchById() async {
        let batch = BatchEntity(
            batchId: "batch1",
            eventIds: ["event1"],
            spanIds: ["span1"],
            createdAt: 1_000_000
        )

        _ = await batchStore.insertBatch(batch)

        let fetchedBatch = await batchStore.getBatch("batch1")

        XCTAssertNotNil(fetchedBatch)
        XCTAssertEqual(fetchedBatch?.batchId, "batch1")
    }

    func testDeleteBatch() async {
        let batch1 = BatchEntity(
            batchId: "batch1",
            eventIds: ["event1", "event2"],
            spanIds: ["span1", "span2"],
            createdAt: 1_000_000
        )

        let batch2 = BatchEntity(
            batchId: "batch2",
            eventIds: ["event3", "event4"],
            spanIds: ["span3", "span4"],
            createdAt: 1_000_000
        )

        _ = await batchStore.insertBatch(batch1)
        _ = await batchStore.insertBatch(batch2)

        await batchStore.deleteBatch("batch1")
        await batchStore.deleteBatch("batch2")

        let batches = await batchStore.getBatches(10)
        XCTAssertEqual(batches.count, 0)
    }

    func testGetBatchReturnsStoredValues() async {
        _ = await batchStore.insertBatch(BatchEntity(batchId: "batch1", eventIds: ["event1", "event2"], spanIds: ["span1"], createdAt: 1_000_000))

        let batch = await batchStore.getBatch("batch1")

        XCTAssertEqual(batch?.eventIds, ["event1", "event2"])
        XCTAssertEqual(batch?.spanIds, ["span1"])
        XCTAssertEqual(batch?.createdAt, 1_000_000)
    }

    func testGetBatchReturnsNilForUnknownId() async {
        let batch = await batchStore.getBatch("unknown")

        XCTAssertNil(batch)
    }

    func testDeleteBatchKeepsOtherBatches() async {
        _ = await batchStore.insertBatch(BatchEntity(batchId: "batch1", eventIds: ["event1"], spanIds: [], createdAt: 1_000_000))
        _ = await batchStore.insertBatch(BatchEntity(batchId: "batch2", eventIds: ["event2"], spanIds: [], createdAt: 1_000_000))

        await batchStore.deleteBatch("batch1")

        let batches = await batchStore.getBatches(10)
        XCTAssertEqual(batches.map { $0.batchId }, ["batch2"])
    }

    func testReturnsEmptyValuesWhenContextIsUnavailable() async {
        mockCoreDataManager.backgroundContext = nil

        let inserted = await batchStore.insertBatch(BatchEntity(batchId: "batch1", eventIds: ["event1"], spanIds: [], createdAt: 1_000_000))
        let batches = await batchStore.getBatches(10)
        let batch = await batchStore.getBatch("batch1")

        XCTAssertFalse(inserted)
        XCTAssertTrue(batches.isEmpty)
        XCTAssertNil(batch)
    }
}
