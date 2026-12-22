//
//  FoldableDetectorTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 24/11/26.
//

import XCTest
@testable import Measure

final class FoldableDetectorTests: XCTestCase {
    private let unlistedModel = "iPhone99,1"
    private var hingeSource: MockHingeSource!
    private var userDefaultStorage: MockUserDefaultStorage!
    private var notificationCenter: NotificationCenter!
    private var keyWindow: UIWindow?

    override func setUp() {
        super.setUp()
        hingeSource = MockHingeSource()
        userDefaultStorage = MockUserDefaultStorage()
        notificationCenter = NotificationCenter()
        keyWindow = UIWindow(frame: .zero)
    }

    override func tearDown() {
        hingeSource = nil
        userDefaultStorage = nil
        notificationCenter = nil
        keyWindow = nil
        super.tearDown()
    }

    private func makeDetector(modelIdentifier: String? = nil) -> BaseFoldableDetector {
        BaseFoldableDetector(hingeSource: hingeSource,
                             userDefaultStorage: userDefaultStorage,
                             logger: MockLogger(),
                             modelIdentifier: modelIdentifier ?? unlistedModel,
                             windowProvider: { [weak self] in self?.keyWindow },
                             notificationCenter: notificationCenter)
    }

    private func postKeyWindow(_ window: UIWindow) {
        notificationCenter.post(name: UIWindow.didBecomeKeyNotification, object: window)
    }

    func testKnownModelIsFoldableBeforeStart() {
        let detector = makeDetector(modelIdentifier: "iPhone19,4")

        XCTAssertTrue(detector.isFoldable)
    }

    func testKnownModelIsFoldableWhenHingeIsUnsupported() {
        hingeSource.isSupported = false
        let detector = makeDetector(modelIdentifier: "iPhone19,4")
        detector.start()

        XCTAssertTrue(detector.isFoldable)
    }

    func testDoesNotAttachOrCacheForKnownModel() {
        let detector = makeDetector(modelIdentifier: "iPhone19,4")
        detector.start()

        XCTAssertTrue(hingeSource.attachedViews.isEmpty)
        XCTAssertNil(userDefaultStorage.foldableDeviceModel)
    }

    func testIsNotFoldableBeforeHingeIsConfirmed() {
        let detector = makeDetector()
        detector.start()

        XCTAssertFalse(detector.isFoldable)
    }

    func testDoesNotAttachWhenHingeIsUnsupported() {
        hingeSource.isSupported = false
        let detector = makeDetector()
        detector.start()

        XCTAssertTrue(hingeSource.attachedViews.isEmpty)
        XCTAssertFalse(detector.isFoldable)
    }

    func testIsFoldableBeforeStartWhenCachedModelMatches() {
        userDefaultStorage.foldableDeviceModel = unlistedModel
        let detector = makeDetector()

        XCTAssertTrue(detector.isFoldable)
    }

    func testDoesNotAttachWhenCachedModelMatches() {
        userDefaultStorage.foldableDeviceModel = unlistedModel
        let detector = makeDetector()
        detector.start()

        XCTAssertTrue(hingeSource.attachedViews.isEmpty)
    }

    func testIgnoresCachedModelOfAnotherDevice() {
        userDefaultStorage.foldableDeviceModel = "iPhone99,2"
        let detector = makeDetector()
        detector.start()

        XCTAssertFalse(detector.isFoldable)
        XCTAssertTrue(hingeSource.attachedView === keyWindow)
    }

    func testAttachesToKeyWindowOnStart() {
        let detector = makeDetector()
        detector.start()

        XCTAssertTrue(hingeSource.attachedView === keyWindow)
    }

    func testAttachesOnceWhenStartIsCalledTwice() {
        let detector = makeDetector()
        detector.start()
        detector.start()

        XCTAssertEqual(hingeSource.attachedViews.count, 1)
    }

    func testConfirmingHingeStatesMarkDeviceFoldableAndCacheModel() {
        for state in [HingeState.closed, .partiallyOpen, .fullyOpen] {
            hingeSource = MockHingeSource()
            userDefaultStorage = MockUserDefaultStorage()
            let detector = makeDetector()
            detector.start()

            hingeSource.send(state)

            XCTAssertTrue(detector.isFoldable, "\(state)")
            XCTAssertEqual(userDefaultStorage.foldableDeviceModel, unlistedModel, "\(state)")
            XCTAssertFalse(hingeSource.isAttached, "\(state)")
        }
    }

    func testNonConfirmingHingeStatesKeepDeviceNotFoldable() {
        for state in [HingeState.unknown, .other] {
            hingeSource = MockHingeSource()
            userDefaultStorage = MockUserDefaultStorage()
            let detector = makeDetector()
            detector.start()

            hingeSource.send(state)

            XCTAssertFalse(detector.isFoldable, "\(state)")
            XCTAssertNil(userDefaultStorage.foldableDeviceModel, "\(state)")
            XCTAssertTrue(hingeSource.isAttached, "\(state)")
        }
    }

    func testUnknownThenClosedMarksDeviceFoldable() {
        let detector = makeDetector()
        detector.start()

        hingeSource.send(.unknown)
        hingeSource.send(.closed)

        XCTAssertTrue(detector.isFoldable)
    }

    func testWaitsForKeyWindowWhenNoneExistsOnStart() {
        keyWindow = nil
        let detector = makeDetector()
        detector.start()
        XCTAssertTrue(hingeSource.attachedViews.isEmpty)

        let window = UIWindow(frame: .zero)
        postKeyWindow(window)

        XCTAssertTrue(hingeSource.attachedView === window)
    }

    func testAttachesOnlyToFirstKeyWindowAfterWaiting() {
        keyWindow = nil
        let detector = makeDetector()
        detector.start()

        let first = UIWindow(frame: .zero)
        postKeyWindow(first)
        postKeyWindow(UIWindow(frame: .zero))

        XCTAssertEqual(hingeSource.attachedViews.count, 1)
        XCTAssertTrue(hingeSource.attachedView === first)
    }

    func testReattachesToNextKeyWindowWhenHingeIsNone() {
        let detector = makeDetector()
        detector.start()

        hingeSource.send(.none)
        XCTAssertFalse(hingeSource.isAttached)

        let window = UIWindow(frame: .zero)
        postKeyWindow(window)

        XCTAssertTrue(hingeSource.attachedView === window)
        hingeSource.send(.fullyOpen)
        XCTAssertTrue(detector.isFoldable)
    }

    func testAttachesToAnotherCurrentWindowWhenHingeIsNone() {
        let detector = makeDetector()
        detector.start()

        let window = UIWindow(frame: .zero)
        keyWindow = window
        hingeSource.send(.none)

        XCTAssertTrue(hingeSource.attachedView === window)
        hingeSource.send(.fullyOpen)
        XCTAssertTrue(detector.isFoldable)
    }

    func testReattachesToSameWindowWhenItBecomesKeyAgain() throws {
        let detector = makeDetector()
        detector.start()
        hingeSource.send(.none)

        let window = try XCTUnwrap(keyWindow)
        postKeyWindow(window)

        XCTAssertTrue(hingeSource.attachedView === window)
    }

    func testDoesNotReattachAfterDeviceIsFoldable() {
        let detector = makeDetector()
        detector.start()
        hingeSource.send(.closed)

        postKeyWindow(UIWindow(frame: .zero))

        XCTAssertEqual(hingeSource.attachedViews.count, 1)
    }
}
