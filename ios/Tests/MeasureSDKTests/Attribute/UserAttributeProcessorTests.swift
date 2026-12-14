//
//  UserAttributeProcessorTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 04/09/24.
//

import XCTest
@testable import Measure

final class UserAttributeProcessorTests: XCTestCase {
    private var userDefaultStorage: MockUserDefaultStorage!
    private var userAttributeProcessor: UserAttributeProcessor!
    private var attributes: Attributes!

    override func setUp() {
        super.setUp()
        userDefaultStorage = MockUserDefaultStorage()
        userAttributeProcessor = UserAttributeProcessor(userDefaultStorage: userDefaultStorage, measureDispatchQueue: MockMeasureDispatchQueue())
        attributes = Attributes()
    }

    override func tearDown() {
        userDefaultStorage = nil
        userAttributeProcessor = nil
        attributes = nil
        super.tearDown()
    }

    func testSetsUserIdInMemoryAndUpdatesUserDefaults() {
        userAttributeProcessor.setUserId("user-id")

        XCTAssertEqual("user-id", userAttributeProcessor.getUserId())
        XCTAssertEqual("user-id", userDefaultStorage.getUserId())
    }

    func testClearsUserIdFromMemoryAndUserDefaults() {
        userAttributeProcessor.setUserId("user-id")

        userAttributeProcessor.clearUserId()

        XCTAssertNil(userAttributeProcessor.getUserId())
        XCTAssertNil(userDefaultStorage.getUserId())
    }

    func testAppendsUserIdToAttributesFromMemory() {
        userAttributeProcessor.setUserId("user-id")

        userAttributeProcessor.appendAttributes(attributes)

        XCTAssertEqual("user-id", attributes.userId)
    }

    func testAppendsUserIdToAttributesFromUserDefaults() {
        userDefaultStorage.setUserId("user-id")

        userAttributeProcessor.appendAttributes(attributes)

        XCTAssertEqual("user-id", attributes.userId)
    }

    func testDiscardsUserIdFromUserDefaults_whenLongerThanMaxLength() {
        userDefaultStorage.setUserId(String(repeating: "u", count: ValidationLimits.userId + 1))

        userAttributeProcessor.appendAttributes(attributes)

        XCTAssertNil(attributes.userId)
        XCTAssertNil(userAttributeProcessor.getUserId())
        XCTAssertNil(userDefaultStorage.getUserId())
    }

    func testKeepsUserIdFromUserDefaults_whenEqualToMaxLength() {
        let userId = String(repeating: "u", count: ValidationLimits.userId)
        userDefaultStorage.setUserId(userId)

        userAttributeProcessor.appendAttributes(attributes)

        XCTAssertEqual(userId, attributes.userId)
    }

    func testSetUserIdWhileAppendingAttributes_doesNotCrash() {
        let iterations = 100_000
        let processor = userAttributeProcessor!
        let setterDone = expectation(description: "setter thread finished")
        let readerDone = expectation(description: "reader thread finished")

        Thread.detachNewThread {
            for i in 0..<iterations {
                if i % 2 == 0 {
                    processor.setUserId("user-id-long-enough-for-heap-storage-\(i)")
                } else {
                    processor.clearUserId()
                }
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
