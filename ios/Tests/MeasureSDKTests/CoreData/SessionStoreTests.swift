//
//  SessionStoreTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 22/09/24.
//

import XCTest
@testable import Measure

final class SessionStoreTests: XCTestCase {
    var sessionStore: SessionStore!
    var mockCoreDataManager: MockCoreDataManager!
    var mockLogger: MockLogger!

    override func setUp() {
        super.setUp()
        mockCoreDataManager = MockCoreDataManager()
        mockLogger = MockLogger()
        sessionStore = BaseSessionStore(coreDataManager: mockCoreDataManager, logger: mockLogger)
    }

    override func tearDown() {
        sessionStore = nil
        mockCoreDataManager = nil
        mockLogger = nil
        super.tearDown()
    }

    func testInsertSession() {
        let session1 = SessionEntity(sessionId: "1", pid: 123, createdAt: 1000, needsReporting: false, crashed: false)
        let session2 = SessionEntity(sessionId: "2", pid: 123, createdAt: 1000, needsReporting: false, crashed: false)

        sessionStore.insertSession(session1)
        sessionStore.insertSession(session2)

        let sessions = sessionStore.getAllSessions()
        XCTAssertEqual(sessions.count, 2, "Expected 2 sessions to be inserted.")
    }

    func testGetSession() {
        let session = SessionEntity(sessionId: "1", pid: 123, createdAt: 1000, needsReporting: false, crashed: false)

        sessionStore.insertSession(session)

        let result1 = sessionStore.getSession(byId: "1")
        XCTAssertEqual(result1?.sessionId, "1")

        let result2 = sessionStore.getSession(byId: "1")
        XCTAssertEqual(result2?.sessionId, "1")
    }

    func testDeleteSession() {
        let session1 = SessionEntity(sessionId: "1", pid: 123, createdAt: 1000, needsReporting: false, crashed: false)
        let session2 = SessionEntity(sessionId: "2", pid: 123, createdAt: 1000, needsReporting: false, crashed: false)

        sessionStore.insertSession(session1)
        sessionStore.insertSession(session2)

        sessionStore.deleteSessions(["1"])
        sessionStore.deleteSessions(["2"])

        let sessions = sessionStore.getAllSessions()
        XCTAssertTrue(sessions.isEmpty, "Expected all sessions to be deleted.")
    }

    func testMarkCrashedSessions() {
        let session = SessionEntity(sessionId: "1", pid: 123, createdAt: 1000, needsReporting: false, crashed: false)

        sessionStore.insertSession(session)
        sessionStore.markCrashedSession(sessionId: "1")

        let fetchedSession = sessionStore.getSession(byId: "1")
        XCTAssertTrue(fetchedSession?.crashed == true, "Expected session to be marked as crashed.")
    }

    func testGetOldestSession() {
        let session1 = SessionEntity(sessionId: "1", pid: 123, createdAt: 1000, needsReporting: false, crashed: false)
        let session2 = SessionEntity(sessionId: "2", pid: 123, createdAt: 2000, needsReporting: false, crashed: false)

        sessionStore.insertSession(session1)
        sessionStore.insertSession(session2)

        let oldestSessionId = sessionStore.getOldestSession()
        XCTAssertEqual(oldestSessionId, "1", "Expected session with ID '1' to be the oldest.")
    }

    func testGetSessionReturnsNilForUnknownId() {
        XCTAssertNil(sessionStore.getSession(byId: "unknown"))
    }

    func testGetOldestSessionReturnsNilWhenThereAreNoSessions() {
        XCTAssertNil(sessionStore.getOldestSession())
    }

    func testGetSessionsToDeleteReturnsSessionsNotNeedingReporting() {
        sessionStore.insertSession(SessionEntity(sessionId: "1", pid: 123, createdAt: 1000, needsReporting: false, crashed: false))
        sessionStore.insertSession(SessionEntity(sessionId: "2", pid: 123, createdAt: 2000, needsReporting: true, crashed: false))

        XCTAssertEqual(sessionStore.getSessionsToDelete(), ["1"])
    }

    func testReadsReturnEmptyValuesWhenContextIsUnavailable() {
        sessionStore.insertSession(SessionEntity(sessionId: "1", pid: 123, createdAt: 1000, needsReporting: false, crashed: false))
        mockCoreDataManager.backgroundContext = nil

        XCTAssertNil(sessionStore.getSession(byId: "1"))
        XCTAssertNil(sessionStore.getOldestSession())
        XCTAssertNil(sessionStore.getSessionsToDelete())
        XCTAssertTrue(sessionStore.getAllSessions().isEmpty)
    }

    func testGetPrioritySessionIdsReturnsSessionsNeedingReportingOldestFirst() async {
        sessionStore.insertSession(SessionEntity(sessionId: "1", pid: 123, createdAt: 3000, needsReporting: true, crashed: false))
        sessionStore.insertSession(SessionEntity(sessionId: "2", pid: 123, createdAt: 1000, needsReporting: true, crashed: false))
        sessionStore.insertSession(SessionEntity(sessionId: "3", pid: 123, createdAt: 2000, needsReporting: false, crashed: false))

        let sessionIds = await sessionStore.getPrioritySessionIds()

        XCTAssertEqual(sessionIds, ["2", "1"])
    }

    func testGetPrioritySessionIdsReturnsEmptyWhenContextIsUnavailable() async {
        sessionStore.insertSession(SessionEntity(sessionId: "1", pid: 123, createdAt: 1000, needsReporting: true, crashed: false))
        mockCoreDataManager.backgroundContext = nil

        let sessionIds = await sessionStore.getPrioritySessionIds()

        XCTAssertTrue(sessionIds.isEmpty)
    }
}
