//
//  MockHttpClient.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 26/01/26.
//

import Foundation
@testable import Measure

final class MockHttpClient: HttpClient {
    private(set) var sentUrls: [URL] = []
    private(set) var uploadedUrls: [URL] = []
    private(set) var sentHeaders: [[String: String]] = []
    private(set) var sentBodies: [Data] = []
    private(set) var sentMethods: [HttpMethod] = []
    /// Runs while an upload is in flight.
    var onUpload: (() -> Void)?

    var sendResponse: HttpResponse = .success(body: nil, eTag: nil, cacheControl: nil)
    var uploadResponse: HttpResponse = .success(body: nil, eTag: nil, cacheControl: nil)

    func sendJsonRequest(
        url: URL,
        method: HttpMethod,
        headers: [String: String],
        jsonBody: Data
    ) async -> HttpResponse {
        sentUrls.append(url)
        sentHeaders.append(headers)
        sentBodies.append(jsonBody)
        sentMethods.append(method)
        return sendResponse
    }

    func uploadFile(
        url: URL,
        method: HttpMethod,
        contentType: String,
        contentEncoding: String?,
        headers: [String: String],
        fileData: Data
    ) async -> HttpResponse {
        uploadedUrls.append(url)
        onUpload?()
        return uploadResponse
    }
}
