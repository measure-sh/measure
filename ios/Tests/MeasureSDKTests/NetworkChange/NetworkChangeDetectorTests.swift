//
//  NetworkChangeDetectorTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 02/12/26.
//

import Network
import XCTest
@testable import Measure

final class NetworkChangeDetectorTests: XCTestCase {
    private var monitors: [NWPathMonitor] = []
    private var detector: BaseNetworkChangeDetector!

    override func setUp() {
        super.setUp()
        monitors = []
        detector = BaseNetworkChangeDetector(networkChangeCallback: NetworkChangeCallback()) { [unowned self] in
            let monitor = NWPathMonitor()
            self.monitors.append(monitor)
            return monitor
        }
    }

    override func tearDown() {
        detector.stop()
        detector = nil
        monitors = []
        super.tearDown()
    }

    func testStart_startsMonitor() {
        detector.start()

        XCTAssertEqual(monitors.count, 1)
        XCTAssertNotNil(monitors[0].queue)
    }

    func testStart_afterStop_startsNewMonitor() {
        detector.start()
        detector.stop()
        detector.start()

        XCTAssertEqual(monitors.count, 2)
        XCTAssertFalse(monitors[0] === monitors[1])
        XCTAssertNotNil(monitors[1].queue)
    }
}
