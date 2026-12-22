//
//  MeasureInternalTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 31/03/25.
//

import XCTest
@testable import Measure

final class MeasureInternalTests: XCTestCase {
    private var mockMeasureInitializer: MockMeasureInitializer!
    private var measureInternal: MeasureInternal!

    override func setUp() {
        super.setUp()
        mockMeasureInitializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false))
        measureInternal = MeasureInternal(mockMeasureInitializer)
    }

    override func tearDown() {
        measureInternal = nil
        mockMeasureInitializer = nil
        super.tearDown()
    }

    func testInitialization_logsInitializationMessage() {
        guard let logger = mockMeasureInitializer.logger as? MockLogger else {
            XCTFail("Unexpected logger type.")
            return
        }
        XCTAssertTrue(logger.logs.contains("MeasureInternal: Initializing Measure SDK"))
    }

    func testInitialization_startsFoldableDetectorWithoutAutoStart() {
        guard let detector = mockMeasureInitializer.foldableDetector as? MockFoldableDetector else {
            XCTFail("Unexpected foldable detector type.")
            return
        }
        XCTAssertEqual(detector.startCount, 1)
    }

    func testStart_logsStartMessage() {
        measureInternal.start()
        guard let logger = mockMeasureInitializer.logger as? MockLogger else {
            XCTFail("Unexpected logger type.")
            return
        }
        XCTAssertTrue(logger.logs.contains("MeasureInternal: Starting Measure SDK"))
    }

    func testStop_logsStopMessage() {
        measureInternal.start()
        measureInternal.stop()
        guard let logger = mockMeasureInitializer.logger as? MockLogger else {
            XCTFail("Unexpected logger type.")
            return
        }
        XCTAssertTrue(logger.logs.contains("MeasureInternal: Starting Measure SDK"))
        XCTAssertTrue(logger.logs.contains("MeasureInternal: Stopping Measure SDK"))
    }

    func testStart_registersCollectors() {
        measureInternal.start()
        guard let logger = mockMeasureInitializer.logger as? MockLogger else {
            XCTFail("Unexpected logger type.")
            return
        }
        XCTAssertTrue(logger.logs.contains("CustomEventCollector enabled."))
        XCTAssertTrue(logger.logs.contains("CpuUsageCollector enabled."))
        XCTAssertTrue(logger.logs.contains("CustomEventCollector enabled."))
        XCTAssertTrue(logger.logs.contains("UserTriggeredEventCollector enabled."))
        XCTAssertTrue(logger.logs.contains("CpuUsageCollector enabled."))
        XCTAssertTrue(logger.logs.contains("MemoryUsageCollector enabled."))
        XCTAssertTrue(logger.logs.contains("HttpEventCollector enabled."))
        XCTAssertTrue(logger.logs.contains("NetworkChangeCollector enabled."))
        XCTAssertTrue(logger.logs.contains("AppLaunchCollector enabled."))
        XCTAssertTrue(logger.logs.contains("LifecycleCollector enabled."))
        XCTAssertTrue(logger.logs.contains("InternalEventCollector enabled."))
    }

    func testStop_unregistersCollectors() {
        measureInternal.start()
        measureInternal.stop()
        guard let logger = mockMeasureInitializer.logger as? MockLogger else {
            XCTFail("Unexpected logger type.")
            return
        }
        XCTAssertTrue(logger.logs.contains("CustomEventCollector disabled."))
        XCTAssertTrue(logger.logs.contains("CpuUsageCollector disabled."))
        XCTAssertTrue(logger.logs.contains("CustomEventCollector disabled."))
        XCTAssertTrue(logger.logs.contains("UserTriggeredEventCollector disabled."))
        XCTAssertTrue(logger.logs.contains("CpuUsageCollector disabled."))
        XCTAssertTrue(logger.logs.contains("MemoryUsageCollector disabled."))
        XCTAssertTrue(logger.logs.contains("HttpEventCollector disabled."))
        XCTAssertTrue(logger.logs.contains("GestureCollector disabled."))
        XCTAssertTrue(logger.logs.contains("NetworkChangeCollector disabled."))
        XCTAssertTrue(logger.logs.contains("CustomEventCollector disabled."))
        XCTAssertTrue(logger.logs.contains("InternalEventCollector disabled."))
        XCTAssertTrue(logger.logs.contains("AppLaunchCollector disabled."))
    }

    private var isCrashDataPersistenceEnabled: Bool? {
        (mockMeasureInitializer.crashDataPersistence as? BaseCrashDataPersistence)?.isEnabled
    }

    func testInit_doesNotEnableCollectors_whenNotStarted() {
        guard let logger = mockMeasureInitializer.logger as? MockLogger else {
            XCTFail("Unexpected logger type.")
            return
        }
        XCTAssertFalse(logger.logs.contains("AppLaunchCollector enabled."))
        XCTAssertEqual(isCrashDataPersistenceEnabled, false)
    }

    func testStart_enablesCrashDataPersistence() {
        measureInternal.start()

        XCTAssertEqual(isCrashDataPersistenceEnabled, true)
    }

    func testStop_disablesCrashDataPersistence() {
        measureInternal.start()
        measureInternal.stop()

        XCTAssertEqual(isCrashDataPersistenceEnabled, false)
    }

    func testStart_enablesSpanProcessor() {
        let spanProcessor = MockSpanProcessor()
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false),
                                                 spanProcessor: spanProcessor)
        let sut = MeasureInternal(initializer)

        sut.start()

        XCTAssertTrue(spanProcessor.isEnabled)
    }

    func testStop_disablesSpanProcessor() {
        let spanProcessor = MockSpanProcessor()
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false),
                                                 spanProcessor: spanProcessor)
        let sut = MeasureInternal(initializer)

        sut.start()
        sut.stop()

        XCTAssertFalse(spanProcessor.isEnabled)
    }

    func testOnShake_beforeStart_startsDetectorOnStart() {
        let shakeDetector = MockShakeDetector()
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false),
                                                 shakeDetector: shakeDetector)
        let sut = MeasureInternal(initializer)

        sut.onShake {}
        XCTAssertFalse(shakeDetector.didStart)

        sut.start()

        XCTAssertTrue(shakeDetector.didStart)
    }

    func testStop_stopsShakeDetector() {
        let shakeDetector = MockShakeDetector()
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false),
                                                 shakeDetector: shakeDetector)
        let sut = MeasureInternal(initializer)
        sut.onShake {}
        sut.start()
        shakeDetector.didStop = false

        sut.stop()

        XCTAssertTrue(shakeDetector.didStop)
        XCTAssertNil(shakeDetector.getShakeListener())
    }

    func testStart_setsIsStartedToTrue() {
        measureInternal.start()
        XCTAssertTrue(measureInternal.isStarted, "isStarted should be true after calling start()")
    }

    func testStart_doesNothingIfAlreadyStarted() {
        guard let logger = mockMeasureInitializer.logger as? MockLogger else {
            XCTFail("Unexpected logger type.")
            return
        }
        measureInternal.start()
        logger.logs.removeAll()
        measureInternal.start()
        XCTAssertFalse(logger.logs.contains("Starting Measure SDK"), "start() should not log a message if already started")
    }

    func testStop_setsIsStartedToFalse() {
        measureInternal.start()
        measureInternal.stop()
        XCTAssertFalse(measureInternal.isStarted, "isStarted should be false after calling stop()")
    }

    func testStop_doesNothingIfAlreadyStopped() {
        guard let logger = mockMeasureInitializer.logger as? MockLogger else {
            XCTFail("Unexpected logger type.")
            return
        }
        XCTAssertTrue(logger.logs.contains("MeasureInternal: Initializing Measure SDK"))
        measureInternal.stop()
        XCTAssertFalse(logger.logs.contains("Stopping Measure SDK"), "stop() should not log a message if not started")
        measureInternal.start()
        measureInternal.stop()
        logger.logs.removeAll()
        measureInternal.stop()
        XCTAssertFalse(logger.logs.contains("Stopping Measure SDK"), "stop() should not log a message if already stopped")
    }

    func testStop_stopsSdk_whenAutoStartIsTrue() {
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: true))
        let measureInternal = MeasureInternal(initializer)
        guard let logger = initializer.logger as? MockLogger else {
            XCTFail("Unexpected logger type.")
            return
        }
        XCTAssertTrue(measureInternal.isStarted)

        measureInternal.stop()

        XCTAssertFalse(measureInternal.isStarted)
        XCTAssertTrue(logger.logs.contains("MeasureInternal: Stopping Measure SDK"))
        XCTAssertTrue(logger.logs.contains("CustomEventCollector disabled."))
    }

    func testStart_afterStop_restartsSdk_whenAutoStartIsTrue() {
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: true))
        let measureInternal = MeasureInternal(initializer)
        guard let logger = initializer.logger as? MockLogger else {
            XCTFail("Unexpected logger type.")
            return
        }
        measureInternal.stop()
        logger.logs.removeAll()

        measureInternal.start()

        XCTAssertTrue(measureInternal.isStarted)
        XCTAssertTrue(logger.logs.contains("MeasureInternal: Starting Measure SDK"))
        XCTAssertTrue(logger.logs.contains("CustomEventCollector enabled."))
    }

    func testDependentFunctions_returnEarlyIfNotStarted() {
        // Since `isStarted` is now internal, we can directly verify its state.
        XCTAssertFalse(measureInternal.isStarted, "isStarted should be false initially")

        let logger = mockMeasureInitializer.logger as! MockLogger // swiftlint:disable:this force_cast
        logger.logs.removeAll()

        // Test `trackEvent`
        measureInternal.trackEvent(name: "TestEvent", attributes: [:], timestamp: nil)
        XCTAssertFalse(logger.logs.contains(where: { $0.contains("Event processed") }), "trackEvent should not proceed if not started")

        // Test `createSpan`
        let spanBuilder = measureInternal.createSpan(name: "TestSpan")
        XCTAssertNil(spanBuilder, "createSpan should return nil if not started")

        // Test `startSpan`
        let invalidSpan = measureInternal.startSpan(name: "TestSpan")
        XCTAssertTrue(invalidSpan is InvalidSpan, "startSpan should return an InvalidSpan if not started")

        // Test `startBugReportFlow`
        measureInternal.startBugReportFlow(takeScreenshot: false, bugReportConfig: .default)
        XCTAssertFalse(logger.logs.contains("Bug Report Flow Started"), "startBugReportFlow should not proceed if not started")

        // Test `trackBugReport`
        measureInternal.trackBugReport(description: "Bug", attachments: [], attributes: [:])
        XCTAssertFalse(logger.logs.contains(where: { $0.contains("Event processed") }), "trackBugReport should not proceed if not started")

        // Test `captureScreenshot` and `captureLayoutSnapshot`
        let viewController = UIViewController()
        var screenshotAttachment: MsrAttachment?
        measureInternal.captureScreenshot(for: viewController) { attachment in
            screenshotAttachment = attachment
        }
        XCTAssertNil(screenshotAttachment, "captureScreenshot should not create an attachment if not started")

        // Test `trackError`
        measureInternal.trackError(NSError(domain: "Test", code: 1), attributes: [:])
        XCTAssertFalse(logger.logs.contains(where: { $0.contains("Event processed") }), "trackError should not proceed if not started")

        measureInternal.trackError(NSException(name: .genericException, reason: "Test"), attributes: [:])
        XCTAssertFalse(logger.logs.contains(where: { $0.contains("Event processed") }), "trackError with NSException should not proceed if not started")
    }

    func testTrackObjcError_logsUnsupportedType() {
        measureInternal.start()
        guard let logger = mockMeasureInitializer.logger as? MockLogger else {
            XCTFail("Unexpected logger type.")
            return
        }

        measureInternal.trackObjcError("not an error", attributes: nil)

        XCTAssertTrue(logger.logs.contains("trackError: unsupported type String, expected NSError or NSException"))
    }

    func testApplicationWillEnterForeground_triggersExport() {
        measureInternal.start()
        let exporter = mockMeasureInitializer.exporter as! MockExporter // swiftlint:disable:this force_cast
        let before = exporter.exportCallCount
        NotificationCenter.default.post(name: UIApplication.willEnterForegroundNotification, object: nil)
        XCTAssertEqual(exporter.exportCallCount, before + 1, "exporter.export() should be called once when the app enters the foreground")
    }

    func testApplicationWillEnterForeground_triggersExportWhenStarted() {
        measureInternal.start()
        let exporter = mockMeasureInitializer.exporter as! MockExporter // swiftlint:disable:this force_cast
        let before = exporter.exportCallCount
        NotificationCenter.default.post(name: UIApplication.willEnterForegroundNotification, object: nil)
        XCTAssertEqual(exporter.exportCallCount, before + 1, "exporter.export() should be called once when the app enters the foreground after SDK is started")
    }

    func testApplicationWillEnterForeground_triggersExportOnEachTransition() {
        measureInternal.start()
        let exporter = mockMeasureInitializer.exporter as! MockExporter // swiftlint:disable:this force_cast
        let before = exporter.exportCallCount
        NotificationCenter.default.post(name: UIApplication.willEnterForegroundNotification, object: nil)
        NotificationCenter.default.post(name: UIApplication.willEnterForegroundNotification, object: nil)
        XCTAssertEqual(exporter.exportCallCount, before + 2, "exporter.export() should be called once per foreground transition")
    }

    func testApplicationWillEnterForeground_doesNotTriggerExport_whenConfigNotLoaded() {
        let mockConfigLoader = MockConfigLoader(autoSetConfigLoaded: false)
        let initializer = MockMeasureInitializer(
            configLoader: mockConfigLoader,
            configProvider: MockConfigProvider()
        )
        let sut = MeasureInternal(initializer)
        sut.start()
        let exporter = initializer.exporter as! MockExporter // swiftlint:disable:this force_cast
        let before = exporter.exportCallCount

        NotificationCenter.default.post(name: UIApplication.willEnterForegroundNotification, object: nil)

        XCTAssertEqual(exporter.exportCallCount, before, "export() should not be called when config has not been loaded")
        _ = sut
    }

    func testApplicationWillEnterForeground_triggersExport_whenConfigIsLoaded() {
        measureInternal.start()
        let exporter = mockMeasureInitializer.exporter as! MockExporter // swiftlint:disable:this force_cast
        let before = exporter.exportCallCount

        NotificationCenter.default.post(name: UIApplication.willEnterForegroundNotification, object: nil)

        XCTAssertEqual(exporter.exportCallCount, before + 1, "export() should be called when config has been loaded")
    }

    func testNewSession_triggersExport_whenStopped() {
        let timeProvider = MockTimeProvider()
        let exporter = MockExporter()
        let sut = makeStoppedSdk(timeProvider: timeProvider, exporter: exporter)

        enterBackground(for: 30_000, timeProvider: timeProvider)
        let before = exporter.exportCallCount
        NotificationCenter.default.post(name: UIApplication.willEnterForegroundNotification, object: nil)

        XCTAssertEqual(exporter.exportCallCount, before + 1)
        _ = sut
    }

    func testReturningToSameSession_doesNotTriggerExport_whenStopped() {
        let timeProvider = MockTimeProvider()
        let exporter = MockExporter()
        let sut = makeStoppedSdk(timeProvider: timeProvider, exporter: exporter)

        enterBackground(for: 29_999, timeProvider: timeProvider)
        let before = exporter.exportCallCount
        NotificationCenter.default.post(name: UIApplication.willEnterForegroundNotification, object: nil)

        XCTAssertEqual(exporter.exportCallCount, before)
        _ = sut
    }

    func testLaunchSession_doesNotTriggerItsOwnExport() {
        let exporter = MockExporter()
        let sut = makeStoppedSdk(timeProvider: MockTimeProvider(), exporter: exporter)

        // The launch export is queued on the main queue and has not run yet.
        XCTAssertEqual(exporter.exportCallCount, 0)
        let launched = expectation(description: "launch export")
        DispatchQueue.main.async { launched.fulfill() }
        wait(for: [launched], timeout: 1)

        XCTAssertEqual(exporter.exportCallCount, 1)
        _ = sut
    }

    private func makeStoppedSdk(timeProvider: MockTimeProvider, exporter: MockExporter) -> MeasureInternal {
        timeProvider.millisTime = 1_000
        return MeasureInternal(MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false),
                                                      timeProvider: timeProvider,
                                                      exporter: exporter))
    }

    private func enterBackground(for durationMs: Number, timeProvider: MockTimeProvider) {
        NotificationCenter.default.post(name: UIApplication.didEnterBackgroundNotification, object: nil)
        timeProvider.millisTime += durationMs
    }

    func testApplicationWillEnterForeground_doesNotRegisterCollectors_whenStopped() {
        measureInternal.start()
        measureInternal.stop()
        let logger = mockMeasureInitializer.logger as! MockLogger // swiftlint:disable:this force_cast
        logger.logs.removeAll()

        NotificationCenter.default.post(name: UIApplication.willEnterForegroundNotification, object: nil)

        XCTAssertFalse(logger.logs.contains("CustomEventCollector enabled."), "collectors should not be re-enabled when SDK is stopped")
        XCTAssertFalse(logger.logs.contains("CpuUsageCollector enabled."), "collectors should not be re-enabled when SDK is stopped")
        XCTAssertFalse(logger.logs.contains("LifecycleCollector enabled."), "collectors should not be re-enabled when SDK is stopped")
    }

    func testSetUserId_setsUserId_whenWithinMaxLength() {
        let userId = String(repeating: "u", count: ValidationLimits.userId)

        measureInternal.setUserId(userId)

        XCTAssertEqual(mockMeasureInitializer.userAttributeProcessor.getUserId(), userId)
    }

    func testSetUserId_ignoresUserId_whenLongerThanMaxLength() {
        measureInternal.setUserId(String(repeating: "u", count: ValidationLimits.userId + 1))

        XCTAssertNil(mockMeasureInitializer.userAttributeProcessor.getUserId())
    }

    func testInternalSetPatch_setsPatch_whenPatchIdIsValidUUID() {
        let patchId = UUID().uuidString
        let attributes = Attributes()

        measureInternal.internalSetPatch(patchId, patchVersion: "1.0.0")
        mockMeasureInitializer.patchAttributeProcessor.appendAttributes(attributes)

        XCTAssertEqual(attributes.patchId, patchId)
        XCTAssertEqual(attributes.patchVersion, "1.0.0")
    }

    func testInternalSetPatch_ignoresPatch_whenPatchIdIsNotValidUUID() {
        let attributes = Attributes()

        measureInternal.internalSetPatch("not-a-uuid", patchVersion: "1.0.0")
        mockMeasureInitializer.patchAttributeProcessor.appendAttributes(attributes)

        XCTAssertNil(attributes.patchId)
        XCTAssertNil(attributes.patchVersion)
    }

    func testInternalSetPatch_truncatesPatchVersion_whenLongerThanMaxLength() {
        let attributes = Attributes()

        measureInternal.internalSetPatch(UUID().uuidString, patchVersion: String(repeating: "v", count: ValidationLimits.patchVersion + 1))
        mockMeasureInitializer.patchAttributeProcessor.appendAttributes(attributes)

        XCTAssertEqual(attributes.patchVersion?.count, ValidationLimits.patchVersion)
    }

    // MARK: - App hang wiring

    /// Detection is invisible in the logs when it is simply never enabled, so these assert the
    /// wiring directly. A regression here silently turns app hang detection off for everyone.
    func testStart_enablesAppHangCollector() throws {
        let collector = try XCTUnwrap(mockMeasureInitializer.appHangCollector as? MockAppHangCollector)

        measureInternal.start()

        XCTAssertEqual(collector.enableCallCount, 1)
    }

    func testStop_disablesAppHangCollector() throws {
        let collector = try XCTUnwrap(mockMeasureInitializer.appHangCollector as? MockAppHangCollector)

        measureInternal.start()
        measureInternal.stop()

        XCTAssertEqual(collector.disableCallCount, 1)
    }

    private var periodicExporter: MockPeriodicExporter {
        mockMeasureInitializer.periodicExporter as! MockPeriodicExporter // swiftlint:disable:this force_cast
    }

    func testStart_startsPeriodicExporter_whenConfigIsLoaded() {
        measureInternal.start()

        XCTAssertEqual(periodicExporter.startCallCount, 1)
    }

    func testStop_stopsPeriodicExporter() {
        measureInternal.start()

        measureInternal.stop()

        XCTAssertEqual(periodicExporter.stopCallCount, 1)
    }

    func testApplicationDidEnterBackground_setsPeriodicExporterInBackground() {
        measureInternal.start()

        NotificationCenter.default.post(name: UIApplication.didEnterBackgroundNotification, object: nil)

        XCTAssertEqual(periodicExporter.inForegroundValues, [false])
    }

    func testApplicationWillEnterForeground_setsPeriodicExporterInForeground_whenNotStarted() {
        let periodicExporter = MockPeriodicExporter()
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false),
                                                 periodicExporter: periodicExporter)
        let sut = MeasureInternal(initializer)

        NotificationCenter.default.post(name: UIApplication.willEnterForegroundNotification, object: nil)

        XCTAssertEqual(periodicExporter.inForegroundValues, [true])
        _ = sut
    }

    func testApplicationWillEnterForeground_startsPeriodicExporter() {
        measureInternal.start()
        let before = periodicExporter.startCallCount

        NotificationCenter.default.post(name: UIApplication.willEnterForegroundNotification, object: nil)

        XCTAssertEqual(periodicExporter.startCallCount, before + 1)
    }

    func testApplicationWillEnterForeground_doesNotStartPeriodicExporter_whenConfigNotLoaded() {
        let periodicExporter = MockPeriodicExporter()
        let initializer = MockMeasureInitializer(configLoader: MockConfigLoader(autoSetConfigLoaded: false),
                                                 configProvider: MockConfigProvider(),
                                                 periodicExporter: periodicExporter)
        let sut = MeasureInternal(initializer)
        sut.start()

        NotificationCenter.default.post(name: UIApplication.willEnterForegroundNotification, object: nil)

        XCTAssertEqual(periodicExporter.startCallCount, 0)
        _ = sut
    }

    func testInit_tracksSessionStart_whenNotStarted() {
        let signalProcessor = MockSignalProcessor()
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false),
                                                 signalProcessor: signalProcessor)

        let sut = MeasureInternal(initializer)

        XCTAssertEqual(signalProcessor.trackedTypes.filter { $0 == .sessionStart }.count, 1)
        _ = sut
    }

    func testApplicationWillEnterForeground_notifiesSessionManager_whenNotStarted() {
        let sessionManager = MockSessionManager()
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false),
                                                 sessionManager: sessionManager)
        let sut = MeasureInternal(initializer)

        NotificationCenter.default.post(name: UIApplication.willEnterForegroundNotification, object: nil)

        XCTAssertTrue(sessionManager.applicationWillEnterForegroundCalled)
        _ = sut
    }

    func testApplicationDidEnterBackground_doesNotTrackLifecycleEvent_whenNotStarted() {
        let signalProcessor = MockSignalProcessor()
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false),
                                                 signalProcessor: signalProcessor)
        let sut = MeasureInternal(initializer)

        NotificationCenter.default.post(name: UIApplication.didEnterBackgroundNotification, object: nil)

        XCTAssertFalse(signalProcessor.trackedTypes.contains(.lifecycleApp))
        _ = sut
    }

    func testApplicationDidEnterBackground_doesNotTrackLifecycleEvent_afterStop() {
        let signalProcessor = MockSignalProcessor()
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false),
                                                 signalProcessor: signalProcessor)
        let sut = MeasureInternal(initializer)
        sut.start()
        sut.stop()

        NotificationCenter.default.post(name: UIApplication.didEnterBackgroundNotification, object: nil)

        XCTAssertFalse(signalProcessor.trackedTypes.contains(.lifecycleApp))
        _ = sut
    }

    func testApplicationDidEnterBackground_tracksLifecycleEvent_whenStarted() {
        let signalProcessor = MockSignalProcessor()
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false,
                                                                                   layoutSnapshotScreenViewEnabled: false),
                                                 signalProcessor: signalProcessor)
        let sut = MeasureInternal(initializer)
        sut.start()

        NotificationCenter.default.post(name: UIApplication.didEnterBackgroundNotification, object: nil)

        XCTAssertTrue(signalProcessor.trackedTypes.contains(.lifecycleApp))
        _ = sut
    }

    func testApplicationWillTerminate_tracksLifecycleEvent_afterBackground_whenStarted() {
        let signalProcessor = MockSignalProcessor()
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false,
                                                                                   layoutSnapshotScreenViewEnabled: false),
                                                 signalProcessor: signalProcessor)
        let sut = MeasureInternal(initializer)
        sut.start()
        NotificationCenter.default.post(name: UIApplication.didEnterBackgroundNotification, object: nil)
        signalProcessor.trackedTypes.removeAll()

        NotificationCenter.default.post(name: UIApplication.willTerminateNotification, object: nil)

        XCTAssertEqual(signalProcessor.trackedTypes, [.lifecycleApp])
        _ = sut
    }

    func testApplicationWillTerminate_doesNotTrackLifecycleEvent_whenNotStarted() {
        let signalProcessor = MockSignalProcessor()
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false),
                                                 signalProcessor: signalProcessor)
        let sut = MeasureInternal(initializer)

        NotificationCenter.default.post(name: UIApplication.willTerminateNotification, object: nil)

        XCTAssertFalse(signalProcessor.trackedTypes.contains(.lifecycleApp))
        _ = sut
    }

    func testApplicationWillTerminate_tracksLifecycleEvent_whenStarted() {
        let signalProcessor = MockSignalProcessor()
        let initializer = MockMeasureInitializer(configProvider: MockConfigProvider(autoStart: false),
                                                 signalProcessor: signalProcessor)
        let sut = MeasureInternal(initializer)
        sut.start()

        NotificationCenter.default.post(name: UIApplication.willTerminateNotification, object: nil)

        XCTAssertTrue(signalProcessor.trackedTypes.contains(.lifecycleApp))
        _ = sut
    }
}
