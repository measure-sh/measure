//
//  PatchAttributeProcessorTests.swift
//  MeasureSDKTests
//

import XCTest
@testable import Measure

final class PatchAttributeProcessorTests: XCTestCase {
    private var patchAttributeProcessor: PatchAttributeProcessor!
    private var attributes: Attributes!

    override func setUp() {
        super.setUp()
        patchAttributeProcessor = PatchAttributeProcessor()
        attributes = Attributes()
    }

    override func tearDown() {
        patchAttributeProcessor = nil
        attributes = nil
        super.tearDown()
    }

    func testDoesNotAppendPatchAttributesWhenPatchIsNotSet() {
        patchAttributeProcessor.appendAttributes(attributes)

        XCTAssertNil(attributes.patchId)
        XCTAssertNil(attributes.patchVersion)
    }

    func testAppendsPatchIdAndVersionToAttributesOnceSet() {
        patchAttributeProcessor.setPatch("patch-id", patchVersion: "v1.0.3-hotfix")

        patchAttributeProcessor.appendAttributes(attributes)

        XCTAssertEqual("patch-id", attributes.patchId)
        XCTAssertEqual("v1.0.3-hotfix", attributes.patchVersion)
    }

    func testAppendsPatchIdWithoutVersionWhenVersionIsNotSet() {
        patchAttributeProcessor.setPatch("patch-id", patchVersion: nil)

        patchAttributeProcessor.appendAttributes(attributes)

        XCTAssertEqual("patch-id", attributes.patchId)
        XCTAssertNil(attributes.patchVersion)
    }

    func testSetPatchWhileAppendingAttributes_doesNotCrash() {
        let iterations = 100_000
        let processor = patchAttributeProcessor!
        let setterDone = expectation(description: "setter thread finished")
        let readerDone = expectation(description: "reader thread finished")

        Thread.detachNewThread {
            for i in 0..<iterations {
                processor.setPatch("patch-id-long-enough-for-heap-storage-\(i)",
                                   patchVersion: "patch-version-long-enough-for-heap-\(i)")
            }
            setterDone.fulfill()
        }
        Thread.detachNewThread {
            for _ in 0..<iterations {
                processor.appendAttributes(Attributes())
            }
            readerDone.fulfill()
        }

        wait(for: [setterDone, readerDone], timeout: 60)
    }
}
