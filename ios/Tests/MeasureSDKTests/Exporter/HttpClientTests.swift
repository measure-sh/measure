//
//  HttpClientTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 21/10/24.
//

import XCTest
@testable import Measure

class HttpClientTests: XCTestCase {
    private var logger: MockLogger!
    private var configProvider: MockConfigProvider!
    private var client: BaseHttpClient!

    override func setUp() {
        super.setUp()
        logger = MockLogger()
        configProvider = MockConfigProvider()
        client = BaseHttpClient(logger: logger, configProvider: configProvider)
    }

    override func tearDown() {
        client = nil
        configProvider = nil
        logger = nil
        super.tearDown()
    }

    func testGetCustomHeader_notNilIfSet() {
        class CustomHeader: NSObject, MsrRequestHeadersProvider {
            func getRequestHeaders() -> NSDictionary {
                return ["key1": "value1", "key2": "value2"]
            }
        }
        configProvider = MockConfigProvider(requestHeadersProvider: CustomHeader())
        client = BaseHttpClient(logger: logger, configProvider: configProvider)
        let customHeader = client.getCustomHeaders()
        XCTAssertNotNil(customHeader)
        XCTAssertEqual(customHeader!["key1"], "value1")
        XCTAssertEqual(customHeader!["key2"], "value2")
    }

    func testGetCustomHeader_removeValuesIfKeyContainsReservedHeaders() {
        class CustomHeader: NSObject, MsrRequestHeadersProvider {
            func getRequestHeaders() -> NSDictionary {
                return ["key1": "value1", "key2": "value2", "Content-Type": "abc", "msr-req-id": "abc", "Authorization": "abc", "Content-Length": "abc"]
            }
        }
        configProvider = MockConfigProvider(requestHeadersProvider: CustomHeader())
        client = BaseHttpClient(logger: logger, configProvider: configProvider)
        let customHeader = client.getCustomHeaders()
        XCTAssertNotNil(customHeader)
        XCTAssertEqual(customHeader!.count, 2)
        XCTAssertEqual(customHeader!["key1"], "value1")
        XCTAssertEqual(customHeader!["key2"], "value2")
    }

    func testGetCustomHeader_returnsNil_whenProviderIsNil() {
        configProvider = MockConfigProvider(requestHeadersProvider: nil)
        client = BaseHttpClient(logger: logger, configProvider: configProvider)

        let customHeader = client.getCustomHeaders()
        XCTAssertNil(customHeader)
    }

    func testGetCustomHeader_caseInsensitiveDisallowFiltering() {
        class CustomHeader: NSObject, MsrRequestHeadersProvider {
            func getRequestHeaders() -> NSDictionary {
                return ["Authorization": "abc", "authorization": "xyz", "Key1": "value"]
            }
        }
        configProvider = MockConfigProvider(requestHeadersProvider: CustomHeader())
        client = BaseHttpClient(logger: logger, configProvider: configProvider)

        let customHeader = client.getCustomHeaders()
        XCTAssertNotNil(customHeader)
        XCTAssertEqual(customHeader!.count, 1)
        XCTAssertEqual(customHeader!["Key1"], "value")
        XCTAssertNil(customHeader!["Authorization"])
        XCTAssertNil(customHeader!["authorization"])
    }

    func testRequests_areMarkedAsSdkRequests() {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [SdkRequestRecordingProtocol.self]
        let client = BaseHttpClient(logger: logger, configProvider: configProvider, sessionConfiguration: configuration)
        SdkRequestRecordingProtocol.sdkRequestFlags = []
        let url = URL(string: "https://example.com/upload")!

        _ = client.sendJsonRequest(url: url, method: .put, headers: [:], jsonBody: Data("{}".utf8))
        _ = client.uploadFile(url: url, method: .put, contentType: "image/png", contentEncoding: nil, headers: [:], fileData: Data([1]))

        XCTAssertEqual(SdkRequestRecordingProtocol.sdkRequestFlags, [true, true])
    }
}

private final class SdkRequestRecordingProtocol: URLProtocol {
    static var sdkRequestFlags: [Bool] = []

    override class func canInit(with request: URLRequest) -> Bool { true }

    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        Self.sdkRequestFlags.append(task?.msr_isSdkRequest ?? false)
        let response = HTTPURLResponse(url: request.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data())
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}
