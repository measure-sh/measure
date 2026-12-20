//
//  NetworkClientTests.swift
//  MeasureSDKTests
//

import XCTest
@testable import Measure

final class NetworkClientTests: XCTestCase {
    private var mockHttpClient: MockHttpClient!
    private var networkClient: BaseNetworkClient!
    private var configBody: String!
    private var configProvider: MockConfigProvider!

    override func setUp() {
        super.setUp()

        mockHttpClient = MockHttpClient()
        configProvider = MockConfigProvider()
        networkClient = makeNetworkClient()

        let data = try? JSONEncoder().encode(BaseDynamicConfig())
        configBody = String(data: data ?? Data(), encoding: .utf8)
    }

    override func tearDown() {
        mockHttpClient = nil
        networkClient = nil
        configBody = nil
        configProvider = nil
        super.tearDown()
    }

    private func makeNetworkClient() -> BaseNetworkClient {
        BaseNetworkClient(
            client: ClientInfo(apiKey: "test", apiUrl: "https://test.com"),
            httpClient: mockHttpClient,
            eventSerializer: EventSerializer(),
            systemFileManager: MockSystemFileManager(),
            logger: MockLogger(),
            configProvider: configProvider
        )
    }

    func testExecute_sendsGzippedBatch() async throws {
        let event = TestDataGenerator.generateEvents(type: EventType.custom.rawValue, customEvent: Data(#"{"name":"test"}"#.utf8))

        _ = await networkClient.execute(batchId: "batch1", events: [event], spans: [])

        XCTAssertEqual(mockHttpClient.sentHeaders.first?["Content-Encoding"], "gzip")
        let body = try XCTUnwrap(mockHttpClient.sentBodies.first)
        // Foundation can decode the deflate data after the gzip header and trailer are removed.
        let json = try (Data(body.dropFirst(10).dropLast(8)) as NSData).decompressed(using: .zlib) as Data
        let payload = try XCTUnwrap(JSONSerialization.jsonObject(with: json) as? [String: Any])
        let events = try XCTUnwrap(payload["events"] as? [[String: Any]])
        XCTAssertEqual(events.first?["id"] as? String, "event1")
    }

    func testExecute_sendsPutToEventsEndpointWithBatchId() async {
        let event = TestDataGenerator.generateEvents(type: EventType.custom.rawValue, customEvent: Data(#"{"name":"test"}"#.utf8))

        _ = await networkClient.execute(batchId: "batch1", events: [event], spans: [])

        XCTAssertEqual(mockHttpClient.sentUrls.map { $0.absoluteString }, ["https://test.com/events"])
        XCTAssertEqual(mockHttpClient.sentMethods, [.put])
        XCTAssertEqual(mockHttpClient.sentHeaders.first, [
            "Authorization": "Bearer test",
            "msr-req-id": "batch1",
            "Content-Encoding": "gzip"
        ])
    }

    func testExecute_returnsSuccessWithoutRequest_whenNothingToSend() async {
        let response = await networkClient.execute(batchId: "batch1", events: [], spans: [])

        guard case .success = response else { return XCTFail("Expected .success, got \(response)") }
        XCTAssertTrue(mockHttpClient.sentUrls.isEmpty)
    }

    func testGetConfig_sendsGetWithEtag() async {
        _ = await networkClient.getConfig(eTag: "etag")

        XCTAssertEqual(mockHttpClient.sentUrls.map { $0.absoluteString }, ["https://test.com/config"])
        XCTAssertEqual(mockHttpClient.sentMethods, [.get])
        XCTAssertEqual(mockHttpClient.sentHeaders.first, ["Authorization": "Bearer test", "If-None-Match": "etag"])
        XCTAssertEqual(mockHttpClient.sentBodies, [Data()])
    }

    func testGetConfig_omitsIfNoneMatch_whenNoEtag() async {
        _ = await networkClient.getConfig(eTag: nil)

        XCTAssertEqual(mockHttpClient.sentHeaders.first, ["Authorization": "Bearer test"])
    }

    func testGetConfig_success_parsesMaxAgeFromHeader() async throws {
        mockHttpClient.sendResponse = .success(body: configBody, eTag: "etag", cacheControl: "max-age=600")

        let response = await networkClient.getConfig(eTag: nil)

        guard case .success(_, _, let cacheControl) = response else {
            return XCTFail("Expected .success")
        }
        XCTAssertEqual(cacheControl, 600_000)
    }

    func testGetConfig_success_fallsBackToZero_whenHeaderMissing() async throws {
        mockHttpClient.sendResponse = .success(body: configBody, eTag: "etag", cacheControl: nil)

        let response = await networkClient.getConfig(eTag: nil)

        guard case .success(_, _, let cacheControl) = response else {
            return XCTFail("Expected .success")
        }
        XCTAssertEqual(cacheControl, 0)
    }

    func testGetConfig_success_fallsBackToZero_whenHeaderUnparseable() async throws {
        mockHttpClient.sendResponse = .success(body: configBody, eTag: "etag", cacheControl: "no-cache")

        let response = await networkClient.getConfig(eTag: nil)

        guard case .success(_, _, let cacheControl) = response else {
            return XCTFail("Expected .success")
        }
        XCTAssertEqual(cacheControl, 0)
    }

    func testGetConfig_notModified_parsesMaxAgeFromHeader() async {
        mockHttpClient.sendResponse = .error(.clientError(responseCode: 304, body: nil, cacheControl: "max-age=600"))

        let response = await networkClient.getConfig(eTag: "etag")

        guard case .notModified(let cacheControl) = response else {
            return XCTFail("Expected .notModified")
        }
        XCTAssertEqual(cacheControl, 600_000)
    }

    func testGetConfig_notModified_fallsBackToZero_whenHeaderMissing() async {
        mockHttpClient.sendResponse = .error(.clientError(responseCode: 304, body: nil, cacheControl: nil))

        let response = await networkClient.getConfig(eTag: "etag")

        guard case .notModified(let cacheControl) = response else {
            return XCTFail("Expected .notModified")
        }
        XCTAssertEqual(cacheControl, 0)
    }

    func testGetConfig_error_whenClientErrorIsNot304() async {
        mockHttpClient.sendResponse = .error(.clientError(responseCode: 400, body: nil, cacheControl: nil))

        let response = await networkClient.getConfig(eTag: nil)

        guard case .error = response else {
            return XCTFail("Expected .error")
        }
    }

    func testCustomHeaders_areSentOnlyWithEvents() async {
        class CustomHeader: NSObject, MsrRequestHeadersProvider {
            func getRequestHeaders() -> NSDictionary { ["custom": "1", "Authorization": "ignored"] }
        }
        let provider = CustomHeader()
        configProvider = MockConfigProvider(requestHeadersProvider: provider)
        networkClient = makeNetworkClient()
        let event = TestDataGenerator.generateEvents(type: EventType.custom.rawValue, customEvent: Data(#"{"name":"test"}"#.utf8))

        _ = await networkClient.execute(batchId: "batch1", events: [event], spans: [])
        _ = await networkClient.getConfig(eTag: nil)

        XCTAssertEqual(mockHttpClient.sentHeaders, [
            ["Authorization": "Bearer test", "msr-req-id": "batch1", "Content-Encoding": "gzip", "custom": "1"],
            ["Authorization": "Bearer test"]
        ])
    }

    func testGetCustomHeader_notNilIfSet() {
        class CustomHeader: NSObject, MsrRequestHeadersProvider {
            func getRequestHeaders() -> NSDictionary {
                return ["key1": "value1", "key2": "value2"]
            }
        }
        configProvider = MockConfigProvider(requestHeadersProvider: CustomHeader())
        networkClient = makeNetworkClient()
        let customHeader = networkClient.getCustomHeaders()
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
        networkClient = makeNetworkClient()
        let customHeader = networkClient.getCustomHeaders()
        XCTAssertNotNil(customHeader)
        XCTAssertEqual(customHeader!.count, 2)
        XCTAssertEqual(customHeader!["key1"], "value1")
        XCTAssertEqual(customHeader!["key2"], "value2")
    }

    func testGetCustomHeader_returnsNil_whenProviderIsNil() {
        configProvider = MockConfigProvider(requestHeadersProvider: nil)
        networkClient = makeNetworkClient()

        let customHeader = networkClient.getCustomHeaders()
        XCTAssertNil(customHeader)
    }

    func testGetCustomHeader_caseInsensitiveDisallowFiltering() {
        class CustomHeader: NSObject, MsrRequestHeadersProvider {
            func getRequestHeaders() -> NSDictionary {
                return ["Authorization": "abc", "authorization": "xyz", "Key1": "value"]
            }
        }
        configProvider = MockConfigProvider(requestHeadersProvider: CustomHeader())
        networkClient = makeNetworkClient()

        let customHeader = networkClient.getCustomHeaders()
        XCTAssertNotNil(customHeader)
        XCTAssertEqual(customHeader!.count, 1)
        XCTAssertEqual(customHeader!["Key1"], "value")
        XCTAssertNil(customHeader!["Authorization"])
        XCTAssertNil(customHeader!["authorization"])
    }
}
