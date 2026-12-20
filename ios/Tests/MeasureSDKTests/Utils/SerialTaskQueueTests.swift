//
//  SerialTaskQueueTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 16/12/26.
//

import XCTest
@testable import Measure

final class SerialTaskQueueTests: XCTestCase {
    private final class Recorder {
        private let lock = NSLock()
        private var _values: [Int] = []

        var values: [Int] {
            lock.lock()
            defer { lock.unlock() }
            return _values
        }

        func append(_ value: Int) {
            lock.lock()
            defer { lock.unlock() }
            _values.append(value)
        }
    }

    func testRunsOperationsOneAtATimeInOrder() async {
        let queue = SerialTaskQueue()
        let recorder = Recorder()

        for index in 0..<50 {
            queue.submit {
                recorder.append(index)
                try? await Task.sleep(nanoseconds: UInt64.random(in: 0...200_000))
                recorder.append(index)
            }
        }
        await queue.submit {}.value

        XCTAssertEqual(recorder.values, (0..<50).flatMap { [$0, $0] })
    }

    func testCancellingOperation_doesNotCancelOthers() async {
        let queue = SerialTaskQueue()
        let recorder = Recorder()

        let cancelled = queue.submit {
            try? await Task.sleep(nanoseconds: 60_000_000_000)
            recorder.append(Task.isCancelled ? 1 : 0)
        }
        let next = queue.submit { recorder.append(Task.isCancelled ? 1 : 0) }
        cancelled.cancel()
        await next.value

        XCTAssertEqual(recorder.values, [1, 0])
    }
}
