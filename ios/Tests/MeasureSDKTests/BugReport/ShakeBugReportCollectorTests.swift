//
//  ShakeBugReportCollectorTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 22/05/25.
//

import XCTest
@testable import Measure

final class ShakeBugReportCollectorTests: XCTestCase {
    private var shakeDetector: MockShakeDetector!
    private var collector: ShakeBugReportCollector!

    override func setUp() {
        super.setUp()
        shakeDetector = MockShakeDetector()
        collector = ShakeBugReportCollector(shakeDetector: shakeDetector)
    }

    override func tearDown() {
        collector = nil
        shakeDetector = nil
        super.tearDown()
    }

    func test_onShake_invokesHandler() {
        var didCall = false
        collector.setShakeHandler { didCall = true }
        collector.enable()

        shakeDetector.simulateShake()

        XCTAssertTrue(didCall)
    }

    func test_setShakeHandler_doesNotStartDetector_whenNotEnabled() {
        collector.setShakeHandler {}

        XCTAssertFalse(shakeDetector.didStart)
        XCTAssertNil(shakeDetector.getShakeListener())
    }

    func test_enable_startsDetector_whenHandlerWasSetBefore() {
        collector.setShakeHandler {}

        collector.enable()

        XCTAssertTrue(shakeDetector.didStart)
        XCTAssertNotNil(shakeDetector.getShakeListener())
    }

    func test_setShakeHandler_startsDetector_whenEnabled() {
        collector.enable()

        collector.setShakeHandler {}

        XCTAssertTrue(shakeDetector.didStart)
        XCTAssertNotNil(shakeDetector.getShakeListener())
    }

    func test_enable_doesNotStartDetector_whenNoHandlerIsSet() {
        collector.enable()

        XCTAssertFalse(shakeDetector.didStart)
    }

    func test_setShakeHandler_nil_stopsDetector() {
        collector.setShakeHandler {}
        collector.enable()
        shakeDetector.didStop = false

        collector.setShakeHandler(nil)

        XCTAssertTrue(shakeDetector.didStop)
        XCTAssertNil(shakeDetector.getShakeListener())
    }

    func test_disable_stopsDetector() {
        collector.setShakeHandler {}
        collector.enable()
        shakeDetector.didStop = false

        collector.disable()

        XCTAssertTrue(shakeDetector.didStop)
        XCTAssertNil(shakeDetector.getShakeListener())
    }

    func test_enable_restartsDetector_afterDisable() {
        collector.setShakeHandler {}
        collector.enable()
        collector.disable()
        shakeDetector.didStart = false

        collector.enable()

        XCTAssertTrue(shakeDetector.didStart)
    }
}
