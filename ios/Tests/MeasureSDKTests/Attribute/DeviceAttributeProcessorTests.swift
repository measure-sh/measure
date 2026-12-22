//
//  DeviceAttributeProcessorTests.swift
//  MeasureSDKTests
//

import XCTest
@testable import Measure

final class DeviceAttributeProcessorTests: XCTestCase {
    func testAppendsTotalMemoryInKiB() {
        let sysCtl = MockSysCtl()
        sysCtl.mockMaximumAvailableRam = 6 * 1024 * 1024
        let processor = DeviceAttributeProcessor(sysCtl: sysCtl, foldableDetector: MockFoldableDetector())
        let attributes = Attributes()
        processor.appendAttributes(attributes)

        XCTAssertEqual(attributes.deviceTotalMemory, 6 * 1024 * 1024)
    }

    func testAppendsZeroWhenTotalMemoryIsUnknown() {
        let processor = DeviceAttributeProcessor(sysCtl: MockSysCtl(), foldableDetector: MockFoldableDetector())
        let attributes = Attributes()
        processor.appendAttributes(attributes)

        XCTAssertEqual(attributes.deviceTotalMemory, 0)
    }

    func testAppendsDeviceIsFoldableFromDetector() {
        let detector = MockFoldableDetector()
        detector.isFoldable = true
        let processor = DeviceAttributeProcessor(sysCtl: MockSysCtl(), foldableDetector: detector)
        let attributes = Attributes()
        processor.appendAttributes(attributes)

        XCTAssertEqual(attributes.deviceIsFoldable, true)
    }

    func testAppendsDeviceIsFoldableConfirmedAfterFirstEvent() {
        let detector = MockFoldableDetector()
        let processor = DeviceAttributeProcessor(sysCtl: MockSysCtl(), foldableDetector: detector)
        let before = Attributes()
        processor.appendAttributes(before)

        detector.isFoldable = true
        let after = Attributes()
        processor.appendAttributes(after)

        XCTAssertEqual(before.deviceIsFoldable, false)
        XCTAssertEqual(after.deviceIsFoldable, true)
    }
}
