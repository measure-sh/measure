//
//  HttpClientTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 21/10/24.
//

import XCTest
@testable import Measure

final class HttpClientRequestTests: XCTestCase {
    private var configProvider: MockConfigProvider!
    private var client: BaseHttpClient!
    private let url = URL(string: "https://example.com/start")!

    override func setUp() {
        super.setUp()
        StubURLProtocol.reset()
        configProvider = MockConfigProvider(timeoutIntervalForRequest: 10)
        client = makeClient()
    }

    override func tearDown() {
        client = nil
        configProvider = nil
        StubURLProtocol.reset()
        super.tearDown()
    }

    private func makeClient() -> BaseHttpClient {
        let sessionConfiguration = URLSessionConfiguration.ephemeral
        sessionConfiguration.protocolClasses = [StubURLProtocol.self]
        return BaseHttpClient(logger: MockLogger(), configProvider: configProvider, sessionConfiguration: sessionConfiguration)
    }

    private func sendJson() async -> HttpResponse {
        await client.sendJsonRequest(url: url, method: .put, headers: ["key": "value"], jsonBody: Data("body".utf8))
    }

    private func upload() async -> HttpResponse {
        await client.uploadFile(url: url, method: .put, contentType: "image/webp", contentEncoding: "gzip",
                                headers: ["key": "value"], fileData: Data("file".utf8))
    }

    func testSendJsonRequest_sendsMethodHeadersAndBody() async throws {
        _ = await sendJson()

        let request = try XCTUnwrap(StubURLProtocol.requests.first)
        XCTAssertEqual(request.url, url)
        XCTAssertEqual(request.method, "PUT")
        XCTAssertEqual(request.headers["Content-Type"], "application/json")
        XCTAssertEqual(request.headers["key"], "value")
        XCTAssertEqual(request.body, Data("body".utf8))
    }

    func testUploadFile_sendsMethodHeadersAndBody() async throws {
        _ = await upload()

        let request = try XCTUnwrap(StubURLProtocol.requests.first)
        XCTAssertEqual(request.url, url)
        XCTAssertEqual(request.method, "PUT")
        XCTAssertEqual(request.headers["Content-Type"], "image/webp")
        XCTAssertEqual(request.headers["Content-Encoding"], "gzip")
        XCTAssertEqual(request.headers["Content-Length"], "4")
        XCTAssertEqual(request.headers["key"], "value")
        XCTAssertEqual(request.body, Data("file".utf8))
    }

    func testRequests_doNotIncludeCustomHeaders() async {
        class CustomHeaders: NSObject, MsrRequestHeadersProvider {
            func getRequestHeaders() -> NSDictionary { ["custom": "1"] }
        }
        let provider = CustomHeaders()
        configProvider = MockConfigProvider(requestHeadersProvider: provider, timeoutIntervalForRequest: 10)
        client = makeClient()

        _ = await sendJson()
        _ = await upload()

        XCTAssertEqual(StubURLProtocol.requests.count, 2)
        XCTAssertTrue(StubURLProtocol.requests.allSatisfy { $0.headers["custom"] == nil })
    }

    func testResponse_success_returnsBodyEtagAndCacheControl() async {
        StubURLProtocol.respond = { _ in
            .response(status: 200, headers: ["Etag": "tag", "Cache-Control": "max-age=10"], body: "ok")
        }

        for response in [await sendJson(), await upload()] {
            guard case .success(let body, let eTag, let cacheControl) = response else {
                return XCTFail("Expected .success, got \(response)")
            }
            XCTAssertEqual(body, "ok")
            XCTAssertEqual(eTag, "tag")
            XCTAssertEqual(cacheControl, "max-age=10")
        }
    }

    func testResponse_mapsStatusCodes() async {
        let expected = [
            (204, "success"), (299, "success"), (304, "client 304 max-age=10"), (400, "client 400 nil"),
            (404, "client 404 nil"), (429, "rateLimit"), (499, "client 499 nil"), (500, "server 500"),
            (503, "server 503"), (302, "unknown")
        ]

        for (status, description) in expected {
            StubURLProtocol.respond = { _ in
                .response(status: status, headers: ["Cache-Control": "max-age=10"], body: "")
            }
            let json = await sendJson()
            let file = await upload()
            XCTAssertEqual(describe(json), description, "JSON, status \(status)")
            XCTAssertEqual(describe(file), description, "file, status \(status)")
        }
    }

    func testResponse_networkFailure_returnsUnknownError() async {
        StubURLProtocol.respond = { _ in .failure(URLError(.notConnectedToInternet)) }

        let json = await sendJson()
        let file = await upload()

        XCTAssertEqual(describe(json), "unknown")
        XCTAssertEqual(describe(file), "unknown")
    }

    func testResponse_timeout_returnsUnknownError() async {
        configProvider.timeoutIntervalForRequest = 0.5
        client = makeClient()
        StubURLProtocol.respond = { _ in .noResponse }

        let response = await sendJson()

        XCTAssertEqual(describe(response), "unknown")
    }

    func testRedirect_withoutLocation_returnsUnknownError() async {
        StubURLProtocol.respond = { _ in .response(status: 307, headers: [:], body: "") }

        let response = await sendJson()

        XCTAssertEqual(describe(response), "unknown")
        XCTAssertEqual(StubURLProtocol.requests.count, 1)
    }

    func testRedirect_resendsRequestToNewLocation() async {
        StubURLProtocol.respond = { request in
            request.url?.path == "/start"
                ? .response(status: 307, headers: ["Location": "/end"], body: "")
                : .response(status: 200, headers: [:], body: "ok")
        }

        let response = await sendJson()

        XCTAssertEqual(describe(response), "success")
        XCTAssertEqual(StubURLProtocol.requests.map { $0.url?.absoluteString }, ["https://example.com/start", "https://example.com/end"])
        XCTAssertEqual(StubURLProtocol.requests.map { $0.method }, ["PUT", "PUT"])
        XCTAssertEqual(StubURLProtocol.requests.map { $0.headers["key"] }, ["value", "value"])
        XCTAssertEqual(StubURLProtocol.requests.map { $0.body }, [Data("body".utf8), Data("body".utf8)])
    }

    func testRedirect_stopsAfterFiveRequests() async {
        StubURLProtocol.respond = { _ in .response(status: 308, headers: ["Location": "/start"], body: "") }

        let response = await upload()

        XCTAssertEqual(describe(response), "unknown")
        XCTAssertEqual(StubURLProtocol.requests.count, 5)
    }

    func testCancellation_stopsRequestInFlight() async {
        StubURLProtocol.respond = { _ in .noResponse }
        let client = self.client!
        let url = self.url
        let start = Date()

        let request = Task { await client.sendJsonRequest(url: url, method: .put, headers: [:], jsonBody: Data()) }
        while StubURLProtocol.requests.isEmpty { try? await Task.sleep(nanoseconds: 10_000_000) }
        request.cancel()
        let response = await request.value

        XCTAssertEqual(describe(response), "unknown")
        XCTAssertLessThan(Date().timeIntervalSince(start), 5)
    }

    func testSdkRequests_areNotTrackedAsHttpEvents() async throws {
        let appUrl = try XCTUnwrap(URL(string: "https://example.com/app/\(UUID().uuidString)"))
        let appRequestTracked = expectation(description: "app request tracked")
        var trackedUrls: [String] = []
        let callbacks = HttpInterceptorCallbacks()
        callbacks.httpDataCallback = { data in
            trackedUrls.append(data.url)
            if data.url == appUrl.absoluteString { appRequestTracked.fulfill() }
        }
        URLSessionTaskSwizzler().swizzleURLSessionTask()
        URLSessionTaskInterceptor.shared.setHttpInterceptorCallbacks(callbacks)
        URLSessionTaskInterceptor.shared.setTimeProvider(BaseTimeProvider())
        URLSessionTaskInterceptor.shared.setConfigProvider(configProvider)

        _ = await sendJson()
        _ = await upload()
        StubURLProtocol.respond = { _ in .response(status: 307, headers: ["Location": "https://uploads.example.org/file"], body: "") }
        _ = await upload()
        StubURLProtocol.respond = { _ in .failure(URLError(.notConnectedToInternet)) }
        _ = await upload()

        // Events are delivered in order, so any SDK request would be recorded before this one.
        StubURLProtocol.respond = { _ in .response(status: 200, headers: [:], body: "") }
        let appConfiguration = URLSessionConfiguration.ephemeral
        appConfiguration.protocolClasses = [StubURLProtocol.self]
        _ = try await URLSession(configuration: appConfiguration).data(from: appUrl)
        await fulfillment(of: [appRequestTracked], timeout: 5)

        XCTAssertEqual(trackedUrls, [appUrl.absoluteString])
    }

    private func describe(_ response: HttpResponse) -> String {
        switch response {
        case .success: return "success"
        case .error(.unknownError): return "unknown"
        case .error(.rateLimitError): return "rateLimit"
        case .error(.clientError(let code, _, let cacheControl)): return "client \(code) \(cacheControl ?? "nil")"
        case .error(.serverError(let code, _)): return "server \(code)"
        }
    }
}

/// Answers requests in-process and records what was sent.
private final class StubURLProtocol: URLProtocol {
    struct SentRequest {
        let url: URL?
        let method: String?
        let headers: [String: String]
        let body: Data?
    }

    enum Stub {
        case response(status: Int, headers: [String: String], body: String)
        case failure(Error)
        case noResponse
    }

    private static let lock = NSLock()
    private static var _requests: [SentRequest] = []
    private static var _respond: (URLRequest) -> Stub = { _ in .response(status: 200, headers: [:], body: "") }

    static var requests: [SentRequest] {
        lock.lock()
        defer { lock.unlock() }
        return _requests
    }

    static var respond: (URLRequest) -> Stub {
        get {
            lock.lock()
            defer { lock.unlock() }
            return _respond
        }
        set {
            lock.lock()
            defer { lock.unlock() }
            _respond = newValue
        }
    }

    static func reset() {
        respond = { _ in .response(status: 200, headers: [:], body: "") }
        lock.lock()
        defer { lock.unlock() }
        _requests = []
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func stopLoading() {}

    override func startLoading() {
        let sent = SentRequest(url: request.url, method: request.httpMethod,
                               headers: request.allHTTPHeaderFields ?? [:], body: readBody())
        Self.lock.lock()
        Self._requests.append(sent)
        Self.lock.unlock()

        switch Self.respond(request) {
        case .response(let status, let headers, let body):
            guard let url = request.url,
                  let response = HTTPURLResponse(url: url, statusCode: status, httpVersion: nil, headerFields: headers) else { return }
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(body.utf8))
            client?.urlProtocolDidFinishLoading(self)
        case .failure(let error):
            client?.urlProtocol(self, didFailWithError: error)
        case .noResponse:
            break
        }
    }

    /// URLSession hands the body to a URLProtocol as a stream.
    private func readBody() -> Data? {
        guard let stream = request.httpBodyStream else { return request.httpBody }
        stream.open()
        defer { stream.close() }
        var body = Data()
        var buffer = [UInt8](repeating: 0, count: 1024)
        while true {
            let count = stream.read(&buffer, maxLength: buffer.count)
            guard count > 0 else { return body }
            body.append(buffer, count: count)
        }
    }
}
