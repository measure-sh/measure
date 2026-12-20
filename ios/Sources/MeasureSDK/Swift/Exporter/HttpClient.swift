//
//  HttpClient.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 16/10/24.
//

import Foundation

protocol HttpClient {
    func sendJsonRequest(url: URL, method: HttpMethod, headers: [String: String], jsonBody: Data) async -> HttpResponse
    // swiftlint:disable:next function_parameter_count
    func uploadFile(
        url: URL, method: HttpMethod, contentType: String, contentEncoding: String?,
        headers: [String: String], fileData: Data
    ) async -> HttpResponse
}

final class BaseHttpClient: HttpClient {
    private let logger: Logger
    private let maxRedirects = 5
    private let session: URLSession
    private let configProvider: ConfigProvider

    init(logger: Logger, configProvider: ConfigProvider, sessionConfiguration: URLSessionConfiguration = .default) {
        self.logger = logger
        self.configProvider = configProvider
        sessionConfiguration.timeoutIntervalForRequest = configProvider.timeoutIntervalForRequest
        self.session = URLSession(configuration: sessionConfiguration)
    }

    func sendJsonRequest(url: URL, method: HttpMethod, headers: [String: String], jsonBody: Data) async -> HttpResponse {
        var request = createJsonRequest(url: url, method: method, headers: headers)
        request.httpBody = jsonBody
        return await send(request)
    }

    // swiftlint:disable:next function_parameter_count
    func uploadFile(
        url: URL, method: HttpMethod, contentType: String, contentEncoding: String?,
        headers: [String: String], fileData: Data
    ) async -> HttpResponse {
        var request = createFileUploadRequest(
            url: url, method: method, contentType: contentType, contentEncoding: contentEncoding,
            headers: headers, fileSize: Int64(fileData.count))
        request.httpBody = fileData
        return await send(request)
    }

    private func send(_ originalRequest: URLRequest) async -> HttpResponse {
        var request = markedAsMeasureRequest(originalRequest)

        for _ in 0..<maxRedirects {
            let data: Data
            let urlResponse: URLResponse
            do {
                (data, urlResponse) = try await session.data(for: request)
            } catch {
                logger.internalLog(level: .error, message: "HttpClient: Failed to send request: \(error.localizedDescription)", error: nil, data: nil)
                return .error(.unknownError(error.localizedDescription))
            }

            guard let httpResponse = urlResponse as? HTTPURLResponse, isRedirect(httpResponse.statusCode) else {
                return processResponse(data: data, urlResponse: urlResponse)
            }
            guard let location = httpResponse.allHeaderFields["Location"] as? String,
                  let baseUrl = httpResponse.url,
                  let newUrl = resolveRedirectUrl(baseUrl: baseUrl, location: location) else {
                return .error(.unknownError("Redirect location missing"))
            }

            logger.internalLog(level: .info, message: "HttpClient: Redirecting to: \(newUrl.absoluteString)", error: nil, data: nil)
            request.url = newUrl
        }

        logger.internalLog(level: .error, message: "HttpClient: Too many redirects for request to \(originalRequest.url?.absoluteString ?? "")", error: nil, data: nil)
        return .error(.unknownError("Too many redirects"))
    }

    private func markedAsMeasureRequest(_ request: URLRequest) -> URLRequest {
        guard let markedRequest = (request as NSURLRequest).mutableCopy() as? NSMutableURLRequest else { return request }
        URLProtocol.setProperty(true, forKey: measureRequestKey, in: markedRequest)
        return markedRequest as URLRequest
    }

    private func isRedirect(_ statusCode: Int) -> Bool {
        return statusCode == 307 || statusCode == 308
    }

    private func resolveRedirectUrl(baseUrl: URL, location: String) -> URL? {
        return URL(string: location, relativeTo: baseUrl)
    }

    func createJsonRequest(url: URL, method: HttpMethod, headers: [String: String]) -> URLRequest {
        var request = URLRequest(url: url)
        request.timeoutInterval = configProvider.timeoutIntervalForRequest
        request.httpMethod = method.rawValue

        request.setValue("application/json", forHTTPHeaderField: "Content-Type")

        headers.forEach { request.setValue($0.value, forHTTPHeaderField: $0.key) }

        return request
    }

    // swiftlint:disable:next function_parameter_count
    func createFileUploadRequest(
        url: URL, method: HttpMethod, contentType: String, contentEncoding: String?,
        headers: [String: String], fileSize: Int64
    ) -> URLRequest {
        var request = URLRequest(url: url)
        request.timeoutInterval = configProvider.timeoutIntervalForRequest
        request.httpMethod = method.rawValue

        request.setValue(contentType, forHTTPHeaderField: "Content-Type")

        if let contentEncoding = contentEncoding, !contentEncoding.isEmpty {
            request.setValue(contentEncoding, forHTTPHeaderField: "Content-Encoding")
        }

        headers.forEach { request.setValue($0.value, forHTTPHeaderField: $0.key) }

        if headers["Content-Length"] == nil && headers["content-length"] == nil {
            request.setValue("\(fileSize)", forHTTPHeaderField: "Content-Length")
        }

        return request
    }

    private func processResponse(data: Data, urlResponse: URLResponse) -> HttpResponse {
        guard let httpResponse = urlResponse as? HTTPURLResponse else {
            return .error(.unknownError("Invalid response"))
        }

        let responseBody = String(data: data, encoding: .utf8)

        if let body = responseBody {
            logger.internalLog(level: .info, message: "HttpClient: Response (\(httpResponse.statusCode)): \(body)", error: nil, data: nil)
        } else {
            logger.internalLog(level: .info, message: "HttpClient: Response (\(httpResponse.statusCode)): No body", error: nil, data: nil)
        }

        let etag = httpResponse.allHeaderFields["Etag"] as? String
        let cacheControl = httpResponse.allHeaderFields["Cache-Control"] as? String
        switch httpResponse.statusCode {
        case 200..<300:
            return .success(body: responseBody, eTag: etag, cacheControl: cacheControl)
        case 304:
            return .error(.clientError(responseCode: httpResponse.statusCode, body: responseBody, cacheControl: cacheControl))
        case 429:
            return .error(.rateLimitError(body: responseBody))
        case 400..<500:
            return .error(.clientError(responseCode: httpResponse.statusCode, body: responseBody, cacheControl: nil))
        case 500..<600:
            return .error(.serverError(responseCode: httpResponse.statusCode, body: responseBody))
        default:
            return .error(.unknownError("Unexpected response code: \(httpResponse.statusCode)"))
        }
    }
}
