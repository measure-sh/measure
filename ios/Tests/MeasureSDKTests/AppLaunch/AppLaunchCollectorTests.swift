//
//  AppLaunchCollectorTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 03/12/26.
//

import XCTest
@testable import Measure

final class AppLaunchCollectorTests: XCTestCase {
    private var signalProcessor: MockSignalProcessor!
    private var launchCallbacks: LaunchCallbacks!
    private var collector: BaseAppLaunchCollector!

    override func setUp() {
        super.setUp()
        signalProcessor = MockSignalProcessor()
        launchCallbacks = LaunchCallbacks()
        let launchTracker = BaseLaunchTracker(launchCallbacks: launchCallbacks,
                                              timeProvider: MockTimeProvider(),
                                              sysCtl: MockSysCtl(),
                                              logger: MockLogger(),
                                              userDefaultStorage: MockUserDefaultStorage(),
                                              currentAppVersion: "test")
        collector = BaseAppLaunchCollector(logger: MockLogger(),
                                           timeProvider: MockTimeProvider(),
                                           signalProcessor: signalProcessor,
                                           sysCtl: MockSysCtl(),
                                           userDefaultStorage: MockUserDefaultStorage(),
                                           sampler: MockSignalSampler(),
                                           launchTracker: launchTracker,
                                           launchCallback: launchCallbacks)
    }

    override func tearDown() {
        collector = nil
        launchCallbacks = nil
        signalProcessor = nil
        super.tearDown()
    }

    private func triggerHotLaunch() {
        launchCallbacks.onHotLaunchCallback?(HotLaunchData(appVisibleUptime: 1,
                                                           onNextDrawUptime: 2,
                                                           launchedActivity: "",
                                                           hasSavedState: false,
                                                           intentData: nil))
    }

    func testLaunch_tracksEvent_whenEnabled() {
        collector.enable()
        collector.onConfigLoaded()

        triggerHotLaunch()

        XCTAssertEqual(signalProcessor.trackedTypes, [.hotLaunch])
    }

    func testLaunch_doesNotTrackEvent_whenNeverEnabled() {
        collector.onConfigLoaded()

        triggerHotLaunch()

        XCTAssertTrue(signalProcessor.trackedTypes.isEmpty)
    }

    func testLaunch_doesNotTrackEvent_afterDisable() {
        collector.enable()
        collector.onConfigLoaded()
        collector.disable()

        triggerHotLaunch()

        XCTAssertTrue(signalProcessor.trackedTypes.isEmpty)
    }

    func testLaunch_dropsBufferedEvent_whenDisabledBeforeConfigLoaded() {
        collector.enable()
        triggerHotLaunch()
        collector.disable()

        collector.onConfigLoaded()

        XCTAssertTrue(signalProcessor.trackedTypes.isEmpty)
    }

    func testLaunch_tracksEvent_afterReEnable() {
        collector.enable()
        collector.onConfigLoaded()
        collector.disable()
        collector.enable()

        triggerHotLaunch()

        XCTAssertEqual(signalProcessor.trackedTypes, [.hotLaunch])
    }
}
