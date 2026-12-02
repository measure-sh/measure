//
//  HttpEventCollectorTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 02/12/26.
//

import XCTest
@testable import Measure

final class HttpEventCollectorTests: XCTestCase {
    private var signalProcessor: MockSignalProcessor!
    private var signalSampler: MockSignalSampler!
    private var collector: BaseHttpEventCollector!

    override func setUp() {
        super.setUp()
        signalProcessor = MockSignalProcessor()
        signalSampler = MockSignalSampler()
        let configProvider = MockConfigProvider()
        collector = BaseHttpEventCollector(logger: MockLogger(),
                                           signalProcessor: signalProcessor,
                                           timeProvider: MockTimeProvider(),
                                           urlSessionTaskSwizzler: URLSessionTaskSwizzler(),
                                           httpInterceptorCallbacks: HttpInterceptorCallbacks(),
                                           client: ClientInfo(apiKey: "test", apiUrl: "https://test.com"),
                                           configProvider: configProvider,
                                           signalSampler: signalSampler,
                                           httpEventValidator: BaseHttpEventValidator())
        collector.enable()
    }

    override func tearDown() {
        collector.disable()
        collector = nil
        signalProcessor = nil
        signalSampler = nil
        super.tearDown()
    }

    func testOnHttpCompletion_whenHttpEventSampled_marksEventForReporting() {
        signalSampler.shouldSampleTHttpEventValue = true

        collector.onHttpCompletion(data: makeHttpData())

        XCTAssertEqual(signalProcessor.type, .http)
        XCTAssertEqual(signalProcessor.needsReporting, true)
    }

    func testOnHttpCompletion_whenHttpEventNotSampled_doesNotMarkEventForReporting() {
        signalSampler.shouldSampleTHttpEventValue = false

        collector.onHttpCompletion(data: makeHttpData())

        XCTAssertEqual(signalProcessor.type, .http)
        XCTAssertEqual(signalProcessor.needsReporting, false)
    }

    private func makeHttpData() -> HttpData {
        HttpData(url: "https://example.com/api",
                 method: "get",
                 statusCode: 200,
                 startTime: 1,
                 endTime: 2,
                 failureReason: nil,
                 failureDescription: nil,
                 requestHeaders: nil,
                 responseHeaders: nil,
                 requestBody: nil,
                 responseBody: nil,
                 client: "URLSession")
    }
}
