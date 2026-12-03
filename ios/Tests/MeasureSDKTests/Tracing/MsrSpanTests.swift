//
//  MsrSpanTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 13/04/25.
//

import XCTest
@testable import Measure

// swiftlint:disable force_cast
final class MsrSpanTests: XCTestCase { // swiftlint:disable:this type_body_length
    private var logger: MockLogger!
    private var timeProvider: MockTimeProvider!
    private var idProvider: MockIdProvider!
    private var spanProcessor: MockSpanProcessor!
    private var sessionManager: MockSessionManager!
    private var signalSampler: MockSignalSampler!

    override func setUp() {
        super.setUp()
        logger = MockLogger()
        timeProvider = MockTimeProvider()
        idProvider = MockIdProvider()
        spanProcessor = MockSpanProcessor()
        sessionManager = MockSessionManager(sessionId: "session-id")
        signalSampler = MockSignalSampler()
    }

    override func tearDown() {
        logger = nil
        timeProvider = nil
        idProvider = nil
        spanProcessor = nil
        sessionManager = nil
        signalSampler = nil
        super.tearDown()
    }

    func test_startSpan_setsParentSpanIfProvided() {
        let parentSpan = MsrSpan(logger: logger,
                                 timeProvider: timeProvider,
                                 isSampled: signalSampler.shouldTrackTrace(),
                                 name: "parent-span",
                                 spanId: "span-id",
                                 traceId: "trace-id",
                                 parentId: nil,
                                 sessionId: sessionManager.sessionId,
                                 startTime: 1000,
                                 spanProcessor: spanProcessor)
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: parentSpan,
                                     spanProcessor: spanProcessor)

        XCTAssertEqual(span.parentId, parentSpan.spanId)
    }

    func test_startSpan_setsCurrentTimestamp() {
        timeProvider.current = 1000
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor) as! MsrSpan
        XCTAssertEqual(span.startTime, 1000)
    }

    func test_startSpan_setsTimestampIfProvided() {
        let timestamp: Int64 = 10000
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor,
                                     timestamp: timestamp) as! MsrSpan
        XCTAssertEqual(span.startTime, timestamp)
    }

    func test_startSpan_triggersSpanProcessorOnStart() {
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor) as! MsrSpan
        spanProcessor.verifyOnStartCalled(with: span)
    }

    func test_defaultSpanStatus_isUnset() {
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor) as! MsrSpan
        XCTAssertEqual(span.getStatus(), .unset)
    }

    func test_setStatus_updatesSpanStatus() {
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor) as! MsrSpan
        span.setStatus(.ok)
        XCTAssertEqual(span.getStatus(), .ok)
    }

    func test_setName_updatesSpanName() {
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor) as! MsrSpan
        span.setName("updated-span-name")
        XCTAssertEqual(span.name, "updated-span-name")
    }

    func test_hasEnded_forActiveSpan_isFalse() {
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor) as! MsrSpan
        XCTAssertFalse(span.hasEnded())
    }

    func test_hasEnded_forEndedSpan_isTrue() {
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor) as! MsrSpan
        span.end()
        XCTAssertTrue(span.hasEnded())
    }

    func test_end_updatesSpanDuration() {
        timeProvider.current = 1000
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor) as! MsrSpan
        timeProvider.current = 2000
        let duration = span.end().getDuration()
        XCTAssertEqual(duration, 1000)
    }

    func test_setCheckpoint_addsCheckpoint() {
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor) as! MsrSpan
        span.setCheckpoint("checkpoint")
        XCTAssertEqual(span.checkpoints.count, 1)
        XCTAssertEqual(span.checkpoints.first?.name, "checkpoint")
    }

    func test_setCheckpoint_onEndedSpan_doesNotAdd() {
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor).end() as! MsrSpan
        span.setCheckpoint("event-id")
        XCTAssertEqual(span.checkpoints.count, 0)
    }

    func test_setAttribute_addsKeyValuePair() {
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor) as! MsrSpan
        span.setAttribute("key", value: "value")
        XCTAssertEqual(span.getUserDefinedAttrs()["key"]?.value as! String, "value")
    }

    func test_setAttribute_onEndedSpan_doesNothing() {
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor).end() as! MsrSpan
        span.setAttribute("key", value: "value")
        XCTAssertEqual(span.getUserDefinedAttrs().count, 0)
    }

    func test_removeAttribute_removesKey() {
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor) as! MsrSpan
        span.setAttribute("key", value: "value")
        span.removeAttribute("key")
        XCTAssertEqual(span.getUserDefinedAttrs().count, 0)
    }

    func test_duration_isZeroForActiveSpan() {
        timeProvider.current = 1000
        let span = MsrSpan.startSpan(name: "span-name",
                                     logger: logger,
                                     timeProvider: timeProvider,
                                     sessionManager: sessionManager,
                                     idProvider: idProvider,
                                     signalSampler: signalSampler,
                                     parentSpan: nil,
                                     spanProcessor: spanProcessor) as! MsrSpan
        timeProvider.current = 2000
        XCTAssertEqual(span.getDuration(), 0)
    }

    func test_samplingState_rootSpan() {
        signalSampler.shouldSampleTraceReturnValue = true
        let sampledSpan = MsrSpan.startSpan(name: "sampled",
                                            logger: logger,
                                            timeProvider: timeProvider,
                                            sessionManager: sessionManager,
                                            idProvider: idProvider,
                                            signalSampler: signalSampler,
                                            parentSpan: nil,
                                            spanProcessor: spanProcessor)
        XCTAssertTrue(sampledSpan.isSampled)

        signalSampler.shouldSampleTraceReturnValue = false
        let unsampledSpan = MsrSpan.startSpan(name: "unsampled",
                                              logger: logger,
                                              timeProvider: timeProvider,
                                              sessionManager: sessionManager,
                                              idProvider: idProvider,
                                              signalSampler: signalSampler,
                                              parentSpan: nil,
                                              spanProcessor: spanProcessor)
        XCTAssertFalse(unsampledSpan.isSampled)
    }

    func test_samplingState_childSpanInheritsFromParent() {
        signalSampler.shouldSampleTraceReturnValue = true
        let parentSpan = MsrSpan.startSpan(name: "parent",
                                           logger: logger,
                                           timeProvider: timeProvider,
                                           sessionManager: sessionManager,
                                           idProvider: idProvider,
                                           signalSampler: signalSampler,
                                           parentSpan: nil,
                                           spanProcessor: spanProcessor)

        signalSampler.shouldSampleTraceReturnValue = false
        let childSpan = MsrSpan.startSpan(name: "child",
                                          logger: logger,
                                          timeProvider: timeProvider,
                                          sessionManager: sessionManager,
                                          idProvider: idProvider,
                                          signalSampler: signalSampler,
                                          parentSpan: parentSpan,
                                          spanProcessor: spanProcessor)
        XCTAssertTrue(childSpan.isSampled)

        signalSampler.shouldTrackTraceReturnValue = false
        let unsampledParent = MsrSpan.startSpan(name: "unsampled-parent",
                                                logger: logger,
                                                timeProvider: timeProvider,
                                                sessionManager: sessionManager,
                                                idProvider: idProvider,
                                                signalSampler: signalSampler,
                                                parentSpan: nil,
                                                spanProcessor: spanProcessor)
        signalSampler.shouldTrackTraceReturnValue = true
        let unsampledChild = MsrSpan.startSpan(name: "child",
                                               logger: logger,
                                               timeProvider: timeProvider,
                                               sessionManager: sessionManager,
                                               idProvider: idProvider,
                                               signalSampler: signalSampler,
                                               parentSpan: unsampledParent,
                                               spanProcessor: spanProcessor)
        XCTAssertFalse(unsampledChild.isSampled)
    }

    func test_parentAndTraceId_areCorrectlyInherited() {
        let parent = MsrSpan.startSpan(name: "parent",
                                       logger: logger,
                                       timeProvider: timeProvider,
                                       sessionManager: sessionManager,
                                       idProvider: idProvider,
                                       signalSampler: signalSampler,
                                       parentSpan: nil,
                                       spanProcessor: spanProcessor)
        let child = MsrSpan.startSpan(name: "child",
                                      logger: logger,
                                      timeProvider: timeProvider,
                                      sessionManager: sessionManager,
                                      idProvider: idProvider,
                                      signalSampler: signalSampler,
                                      parentSpan: parent,
                                      spanProcessor: spanProcessor)
        XCTAssertEqual(child.traceId, parent.traceId)
        XCTAssertEqual(child.parentId, parent.spanId)
    }

    func test_setParent_assignsTraceAndParentId() {
        let parent = MsrSpan.startSpan(name: "parent",
                                       logger: logger,
                                       timeProvider: timeProvider,
                                       sessionManager: sessionManager,
                                       idProvider: idProvider,
                                       signalSampler: signalSampler,
                                       parentSpan: nil,
                                       spanProcessor: spanProcessor)
        let child = MsrSpan.startSpan(name: "child",
                                      logger: logger,
                                      timeProvider: timeProvider,
                                      sessionManager: sessionManager,
                                      idProvider: idProvider,
                                      signalSampler: signalSampler,
                                      parentSpan: nil,
                                      spanProcessor: spanProcessor)
        child.setParent(parent)
        XCTAssertEqual(child.traceId, parent.traceId)
        XCTAssertEqual(child.parentId, parent.spanId)
    }

    /// A `SpanProcessor` that counts how many times each callback fires, for
    /// asserting exactly-once invocation under concurrent access.
    private final class CountingSpanProcessor: SpanProcessor {
        private let lock = NSLock()
        private var _onStartCount = 0
        private var _onEndingCount = 0
        private var _onEndedCount = 0

        var onStartCount: Int { lock.lock(); defer { lock.unlock() }; return _onStartCount }
        var onEndingCount: Int { lock.lock(); defer { lock.unlock() }; return _onEndingCount }
        var onEndedCount: Int { lock.lock(); defer { lock.unlock() }; return _onEndedCount }

        func onStart(_ span: InternalSpan) {
            lock.lock(); _onStartCount += 1; lock.unlock()
        }
        func onEnding(_ span: InternalSpan) {
            lock.lock(); _onEndingCount += 1; lock.unlock()
        }
        func onEnded(_ span: InternalSpan) {
            lock.lock(); _onEndedCount += 1; lock.unlock()
        }
        func onConfigLoaded() {}
        func enable() {}
        func disable() {}
    }

    func test_end_calledTwice_onlyInvokesProcessorCallbacksOnce() {
        let processor = CountingSpanProcessor()
        let span = MsrSpan(logger: logger,
                           timeProvider: timeProvider,
                           isSampled: true,
                           name: "span-name",
                           spanId: "span-id",
                           traceId: "trace-id",
                           parentId: nil,
                           sessionId: sessionManager.sessionId,
                           startTime: 1000,
                           spanProcessor: processor)

        span.end(timestamp: 2000)
        span.end(timestamp: 3000)

        XCTAssertEqual(processor.onEndingCount, 1)
        XCTAssertEqual(processor.onEndedCount, 1)
        XCTAssertEqual(span.getDuration(), 1000, "The second end() call must not overwrite endTime")
    }

    func test_end_calledConcurrently_invokesProcessorCallbacksExactlyOnce() {
        for trial in 0..<15 {
            let processor = CountingSpanProcessor()
            let span = MsrSpan(logger: logger,
                               timeProvider: timeProvider,
                               isSampled: true,
                               name: "span-name",
                               spanId: "span-id-\(trial)",
                               traceId: "trace-id-\(trial)",
                               parentId: nil,
                               sessionId: sessionManager.sessionId,
                               startTime: 1000,
                               spanProcessor: processor)

            let callerCount = 10
            let startLock = NSLock()
            var startedCount = 0
            let startGate = DispatchSemaphore(value: 0)
            let allReturned = expectation(description: "trial \(trial): all end() calls returned")
            allReturned.expectedFulfillmentCount = callerCount

            for i in 0..<callerCount {
                Thread.detachNewThread {
                    startLock.lock(); startedCount += 1; startLock.unlock()
                    startGate.wait()
                    _ = span.end(timestamp: Number(2000 + i))
                    allReturned.fulfill()
                }
            }

            let deadline = Date().addingTimeInterval(5)
            while true {
                startLock.lock(); let started = startedCount; startLock.unlock()
                if started >= callerCount || Date() > deadline { break }
                usleep(1000)
            }
            for _ in 0..<callerCount { startGate.signal() }

            wait(for: [allReturned], timeout: 5)

            XCTAssertEqual(processor.onEndingCount, 1, "trial \(trial): onEnding must fire exactly once regardless of concurrent end() calls")
            XCTAssertEqual(processor.onEndedCount, 1, "trial \(trial): onEnded must fire exactly once regardless of concurrent end() calls")
            XCTAssertTrue(span.hasEnded(), "trial \(trial): span should be ended")
        }
    }
}
// swiftlint:enable force_cast
