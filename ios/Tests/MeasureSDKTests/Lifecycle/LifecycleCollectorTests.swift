//
//  LifecycleCollectorTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 24/04/25.
//

import XCTest
import UIKit
import SwiftUI
@testable import Measure

class MockViewController: UIViewController {}

/// Nested as a generic argument to produce a view controller class name longer than 256 characters.
struct LifecycleNestedTypeWithALongDescriptiveName<T> {}
final class LongNamedGenericViewController<T>: UIViewController {}

final class LifecycleCollectorTests: XCTestCase {
    private var lifecycleCollector: BaseLifecycleCollector!
    private var mockSignalProcessor: MockSignalProcessor!
    private var mockTimeProvider: MockTimeProvider!
    private var mockTracer: MockTracer!
    private var mockConfigProvider: MockConfigProvider!
    private var mockLogger: MockLogger!
    private var mockViewController: MockViewController!
    private var mockSessionManager: MockSessionManager!
    private var mockLayoutSnapshotCollector: MockLayoutSnapshotCollector!

    override func setUp() {
        super.setUp()
        mockSignalProcessor = MockSignalProcessor()
        mockTimeProvider = MockTimeProvider()
        mockTracer = MockTracer()
        mockConfigProvider = MockConfigProvider()
        mockLogger = MockLogger()
        mockViewController = MockViewController()
        mockSessionManager = MockSessionManager()
        mockLayoutSnapshotCollector = MockLayoutSnapshotCollector()

        lifecycleCollector = BaseLifecycleCollector(
            signalProcessor: mockSignalProcessor,
            timeProvider: mockTimeProvider,
            tracer: mockTracer,
            configProvider: mockConfigProvider,
            sessionManager: mockSessionManager,
            logger: mockLogger,
            layoutSnapshotCollector: mockLayoutSnapshotCollector
        )
    }

    override func tearDown() {
        lifecycleCollector = nil
        mockSignalProcessor = nil
        mockTimeProvider = nil
        mockTracer = nil
        mockConfigProvider = nil
        mockLogger = nil
        mockViewController = nil
        mockSessionManager = nil
        mockLayoutSnapshotCollector = nil
        super.tearDown()
    }

    func testEnable() {
        lifecycleCollector.enable()
        XCTAssertTrue(mockLogger.logs.contains("LifecycleCollector enabled."))
    }

    func testDisable() {
        lifecycleCollector.enable()
        lifecycleCollector.disable()
        XCTAssertTrue(mockLogger.logs.contains("LifecycleCollector disabled."))
    }

    func testEnable_isIdempotent() {
        lifecycleCollector.enable()
        lifecycleCollector.enable()
        let enableLogs = mockLogger.logs.filter { $0 == "LifecycleCollector enabled." }
        XCTAssertEqual(enableLogs.count, 1, "enable() should only log once even if called multiple times")
    }

    func testDisable_whenNotEnabled_doesNothing() {
        lifecycleCollector.disable()
        XCTAssertFalse(mockLogger.logs.contains("LifecycleCollector disabled."))
    }

    func testApplicationDidLaunch_tracksForegroundEvent() {
        lifecycleCollector.enable()
        lifecycleCollector.applicationDidLaunch()

        XCTAssertNotNil(mockSignalProcessor.data)
        if let lifecycleData = mockSignalProcessor.data as? ApplicationLifecycleData {
            XCTAssertEqual(lifecycleData.type, .foreground)
        } else {
            XCTFail("Data should be of type ApplicationLifecycleData")
        }
        XCTAssertEqual(mockSignalProcessor.type, .lifecycleApp)
    }

    func testApplicationDidLaunch_calledTwice_tracksOnlyOnce() {
        lifecycleCollector.enable()
        lifecycleCollector.applicationDidLaunch()
        let countAfterFirst = mockSignalProcessor.trackEventCallCount

        lifecycleCollector.applicationDidLaunch()
        let countAfterSecond = mockSignalProcessor.trackEventCallCount

        XCTAssertEqual(countAfterFirst, countAfterSecond, "applicationDidLaunch should only track once regardless of how many times it is called")
    }

    func testApplicationWillEnterForeground_beforeApplicationDidLaunch_doesNotTrack() {
        lifecycleCollector.applicationWillEnterForeground()

        XCTAssertNil(mockSignalProcessor.data, "applicationWillEnterForeground should not track before applicationDidLaunch is called")
    }

    func testApplicationWillEnterForeground_afterApplicationDidLaunch_tracksForegroundEvent() {
        lifecycleCollector.enable()
        lifecycleCollector.applicationDidLaunch()

        lifecycleCollector.applicationWillEnterForeground()

        XCTAssertNotNil(mockSignalProcessor.data)
        if let lifecycleData = mockSignalProcessor.data as? ApplicationLifecycleData {
            XCTAssertEqual(lifecycleData.type, .foreground)
        } else {
            XCTFail("Data should be of type ApplicationLifecycleData")
        }
        XCTAssertEqual(mockSignalProcessor.type, .lifecycleApp)
    }

    func testApplicationDidLaunch_whenDisabled_doesNotTrack() {
        lifecycleCollector.applicationDidLaunch()

        XCTAssertNil(mockSignalProcessor.data)
    }

    func testApplicationWillEnterForeground_afterApplicationDidLaunchWhileDisabled_tracksForegroundEvent() {
        lifecycleCollector.applicationDidLaunch()
        lifecycleCollector.enable()

        lifecycleCollector.applicationWillEnterForeground()

        XCTAssertEqual((mockSignalProcessor.data as? ApplicationLifecycleData)?.type, .foreground)
        XCTAssertEqual(mockSignalProcessor.trackEventCallCount, 1)
    }

    func testApplicationDidEnterBackground() {
        lifecycleCollector.enable()
        lifecycleCollector.applicationDidEnterBackground()

        XCTAssertNotNil(mockSignalProcessor.data)
        if let lifecycleData = mockSignalProcessor.data as? ApplicationLifecycleData {
            XCTAssertEqual(lifecycleData.type, .background)
        } else {
            XCTFail("Data should be of type ApplicationLifecycleData")
        }
        XCTAssertEqual(mockSignalProcessor.type, .lifecycleApp)
    }

    func testApplicationDidEnterBackground_skipsLayoutSnapshot_whenScreenViewSnapshotsDisabled() {
        lifecycleCollector.enable()
        mockConfigProvider.layoutSnapshotScreenViewEnabled = false

        lifecycleCollector.applicationDidEnterBackground()

        XCTAssertEqual(mockLayoutSnapshotCollector.captureCallCount, 0)
        XCTAssertEqual(mockSignalProcessor.type, .lifecycleApp)
    }

    func testApplicationWillTerminate() {
        lifecycleCollector.enable()
        lifecycleCollector.applicationWillTerminate()

        XCTAssertNotNil(mockSignalProcessor.data)
        if let lifecycleData = mockSignalProcessor.data as? ApplicationLifecycleData {
            XCTAssertEqual(lifecycleData.type, .terminated)
        } else {
            XCTFail("Data should be of type ApplicationLifecycleData")
        }
        XCTAssertEqual(mockSignalProcessor.type, .lifecycleApp)
    }

    func testApplicationWillEnterForeground_whenDisabled_doesNotTrack() {
        lifecycleCollector.enable()
        lifecycleCollector.applicationDidLaunch()
        lifecycleCollector.disable()
        let countBefore = mockSignalProcessor.trackEventCallCount

        lifecycleCollector.applicationWillEnterForeground()

        XCTAssertEqual(mockSignalProcessor.trackEventCallCount, countBefore)
    }

    func testApplicationDidEnterBackground_whenDisabled_doesNotTrack() {
        lifecycleCollector.applicationDidEnterBackground()

        XCTAssertNil(mockSignalProcessor.data)
        XCTAssertEqual(mockLayoutSnapshotCollector.captureCallCount, 0)
    }

    func testApplicationWillTerminate_whenDisabled_doesNotTrack() {
        lifecycleCollector.applicationWillTerminate()

        XCTAssertNil(mockSignalProcessor.data)
    }

    func testProcessControllerLifecycleEvent_LoadView() {
        lifecycleCollector.enable()
        lifecycleCollector.processControllerLifecycleEvent(.loadView, for: mockViewController)

        XCTAssertNotNil(mockSignalProcessor.data)
        if let lifecycleData = mockSignalProcessor.data as? VCLifecycleData {
            XCTAssertEqual(lifecycleData.type, "loadView")
            XCTAssertTrue(lifecycleData.className.contains("MockViewController"))
        } else {
            XCTFail("Data should be of type VCLifecycleData")
        }
        XCTAssertEqual(mockSignalProcessor.type, .lifecycleViewController)
    }

    func testProcessControllerLifecycleEvent_ViewDidLoad() {
        lifecycleCollector.enable()
        lifecycleCollector.processControllerLifecycleEvent(.viewDidLoad, for: mockViewController)

        XCTAssertNotNil(mockSignalProcessor.data)
        if let lifecycleData = mockSignalProcessor.data as? VCLifecycleData {
            XCTAssertEqual(lifecycleData.type, "viewDidLoad")
            XCTAssertTrue(lifecycleData.className.contains("MockViewController"))
        } else {
            XCTFail("Data should be of type VCLifecycleData")
        }
        XCTAssertEqual(mockSignalProcessor.type, .lifecycleViewController)
    }

    func testProcessControllerLifecycleEvent_ViewWillAppear() {
        lifecycleCollector.enable()
        lifecycleCollector.processControllerLifecycleEvent(.viewWillAppear, for: mockViewController)

        XCTAssertNotNil(mockSignalProcessor.data)
        if let lifecycleData = mockSignalProcessor.data as? VCLifecycleData {
            XCTAssertEqual(lifecycleData.type, "viewWillAppear")
            XCTAssertTrue(lifecycleData.className.contains("MockViewController"))
        } else {
            XCTFail("Data should be of type VCLifecycleData")
        }
        XCTAssertEqual(mockSignalProcessor.type, .lifecycleViewController)
    }

    func testProcessControllerLifecycleEvent_ViewDidAppear() {
        lifecycleCollector.enable()
        lifecycleCollector.processControllerLifecycleEvent(.viewDidAppear, for: mockViewController)

        XCTAssertNotNil(mockSignalProcessor.data)
        if let lifecycleData = mockSignalProcessor.data as? VCLifecycleData {
            XCTAssertEqual(lifecycleData.type, "viewDidAppear")
            XCTAssertTrue(lifecycleData.className.contains("MockViewController"))
        } else {
            XCTFail("Data should be of type VCLifecycleData")
        }
        XCTAssertEqual(mockSignalProcessor.type, .lifecycleViewController)
    }

    func testProcessControllerLifecycleEvent_ViewDidAppear_skipsLayoutSnapshot_whenScreenViewSnapshotsDisabled() {
        lifecycleCollector.enable()
        mockConfigProvider.layoutSnapshotScreenViewEnabled = false

        lifecycleCollector.processControllerLifecycleEvent(.viewDidAppear, for: mockViewController)

        XCTAssertEqual(mockLayoutSnapshotCollector.captureCallCount, 0)
        XCTAssertEqual(mockSignalProcessor.type, .lifecycleViewController)
    }

    func testProcessControllerLifecycleEvent_whenDisabled_doesNotTrack() {
        lifecycleCollector.processControllerLifecycleEvent(.viewDidLoad, for: mockViewController)

        XCTAssertNil(mockSignalProcessor.data, "VC lifecycle events should not be tracked when collector is disabled")
    }

    func testProcessControllerLifecycleEvent_whenInExcludeList_doesNotTrack() {
        lifecycleCollector.enable()
        mockConfigProvider.lifecycleViewControllerExcludeList = ["MockViewController"]

        lifecycleCollector.processControllerLifecycleEvent(.viewDidLoad, for: mockViewController)

        XCTAssertNil(mockSignalProcessor.data, "VC lifecycle events should not be tracked for excluded view controllers")
    }

    func testProcessSwiftUILifecycleEvent_onAppear() {
        lifecycleCollector.enable()
        let className = "TestView"
        lifecycleCollector.processSwiftUILifecycleEvent(.onAppear, for: className)

        XCTAssertNotNil(mockSignalProcessor.data)
        if let lifecycleData = mockSignalProcessor.data as? SwiftUILifecycleData {
            XCTAssertEqual(lifecycleData.type, .onAppear)
            XCTAssertEqual(lifecycleData.className, className)
        } else {
            XCTFail("Data should be of type SwiftUILifecycleData")
        }
        XCTAssertEqual(mockSignalProcessor.type, .lifecycleSwiftUI)
    }

    func testProcessControllerLifecycleEvent_truncatesClassName_whenLongerThanMaxLength() {
        let viewController = LongNamedGenericViewController<
            LifecycleNestedTypeWithALongDescriptiveName<
                LifecycleNestedTypeWithALongDescriptiveName<
                    LifecycleNestedTypeWithALongDescriptiveName<
                        LifecycleNestedTypeWithALongDescriptiveName<
                            LifecycleNestedTypeWithALongDescriptiveName<Int>>>>>>()
        XCTAssertGreaterThan(String(describing: type(of: viewController)).count, ValidationLimits.viewControllerClassName)
        lifecycleCollector.enable()

        lifecycleCollector.processControllerLifecycleEvent(.loadView, for: viewController)

        guard let lifecycleData = mockSignalProcessor.data as? VCLifecycleData else {
            XCTFail("Data should be of type VCLifecycleData")
            return
        }
        XCTAssertEqual(lifecycleData.className.count, ValidationLimits.viewControllerClassName)
        XCTAssertTrue(lifecycleData.className.hasPrefix("LongNamedGenericViewController"))
    }

    func testProcessSwiftUILifecycleEvent_whenDisabled_doesNotTrack() {
        lifecycleCollector.processSwiftUILifecycleEvent(.onAppear, for: "TestView")

        XCTAssertNil(mockSignalProcessor.data)
    }

    func testProcessSwiftUILifecycleEvent_afterDisable_doesNotTrack() {
        lifecycleCollector.enable()
        lifecycleCollector.disable()

        lifecycleCollector.processSwiftUILifecycleEvent(.onAppear, for: "TestView")

        XCTAssertNil(mockSignalProcessor.data)
    }

    func testProcessSwiftUILifecycleEvent_truncatesClassName_whenLongerThanMaxLength() {
        lifecycleCollector.enable()
        lifecycleCollector.processSwiftUILifecycleEvent(.onDisappear,
                                                        for: String(repeating: "v", count: ValidationLimits.swiftUIClassName + 1))

        guard let lifecycleData = mockSignalProcessor.data as? SwiftUILifecycleData else {
            XCTFail("Data should be of type SwiftUILifecycleData")
            return
        }
        XCTAssertEqual(lifecycleData.className.count, ValidationLimits.swiftUIClassName)
    }

    func testMsrMonitorView_usesViewName_whenProvided() {
        let view = MsrMonitorView("HomeView") { Text("Home") }

        XCTAssertEqual(view.name, "HomeView")
    }

    func testMsrMonitorView_fallsBackToContentTypeName_whenViewNameIsEmpty() {
        let view = MsrMonitorView("") { Text("Home") }

        XCTAssertEqual(view.name, "Text")
    }

    func testMsrMonitorView_fallsBackToContentTypeName_whenViewNameIsNil() {
        let view = MsrMonitorView { Text("Home") }

        XCTAssertEqual(view.name, "Text")
    }

    func testViewControllerTTIDSpanTracking() {
        lifecycleCollector.enable()

        // Start span in loadView
        lifecycleCollector.processControllerLifecycleEvent(.loadView, for: mockViewController)
        XCTAssertNotNil(mockTracer.lastSpan)

        // Add checkpoint in viewDidLoad
        lifecycleCollector.processControllerLifecycleEvent(.viewDidLoad, for: mockViewController)

        // Add checkpoint in viewWillAppear
        lifecycleCollector.processControllerLifecycleEvent(.viewWillAppear, for: mockViewController)

        // End span in viewDidAppear
        lifecycleCollector.processControllerLifecycleEvent(.viewDidAppear, for: mockViewController)

        // Wait for the async operation to complete
        let expectation = XCTestExpectation(description: "Wait for span status update")
        DispatchQueue.main.async {
            expectation.fulfill()
        }
        wait(for: [expectation], timeout: 0.5)

        // Verify span was ended with OK status
        XCTAssertEqual(mockTracer.lastSpan?.status, .ok)
    }

    func testViewControllerTTIDSpanNotStarted_whenTtidDisabled() {
        mockConfigProvider.ttidTraceEnabled = false
        lifecycleCollector.enable()

        lifecycleCollector.processControllerLifecycleEvent(.loadView, for: mockViewController)
        lifecycleCollector.processControllerLifecycleEvent(.viewDidLoad, for: mockViewController)

        XCTAssertNil(mockTracer.lastSpan)
    }
}
