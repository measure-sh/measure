//
//  ComputeOnceAttributeProcessorTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 04/09/24.
//

import XCTest
@testable import Measure

final class ComputeOnceAttributeProcessorTests: XCTestCase {
    func testComputeAttributesIsOnlyCalledOnceWhenAppendingAttributes() {
        class TestComputeOnceAttributeProcessor: BaseComputeOnceAttributeProcessor {
            var computeAttributesCalledCount = 0

            override func computeAttributes() {
                computeAttributesCalledCount += 1
            }
            override func updateAttribute(_ attribute: Attributes) {}
        }

        let processor = TestComputeOnceAttributeProcessor()
        let attributes = Attributes()

        processor.appendAttributes(attributes)
        processor.appendAttributes(attributes)
        processor.appendAttributes(attributes)

        XCTAssertEqual(processor.computeAttributesCalledCount, 1)
    }

    func testComputeAttributesIsOnlyCalledOnce_whenAppendedFromManyThreadsAtOnce() {
        final class SlowComputeOnceAttributeProcessor: BaseComputeOnceAttributeProcessor {
            private let countLock = NSLock()
            private var count = 0

            var computeAttributesCalledCount: Int {
                countLock.lock()
                defer { countLock.unlock() }
                return count
            }

            override func computeAttributes() {
                countLock.lock()
                count += 1
                countLock.unlock()
                usleep(50_000)
            }
            override func updateAttribute(_ attribute: Attributes) {}
        }

        let processor = SlowComputeOnceAttributeProcessor()

        DispatchQueue.concurrentPerform(iterations: 8) { _ in
            processor.appendAttributes(Attributes())
        }

        XCTAssertEqual(processor.computeAttributesCalledCount, 1)
    }
}
