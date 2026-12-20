//
//  NetworkClient.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 16/10/24.
//

import Foundation

enum ConfigResponse {
    case success(data: Data, eTag: String?, cacheControl: Number)
    case notModified(cacheControl: Number)
    case error
}

protocol NetworkClient {
    func execute(batchId: String, events: [EventEntity], spans: [SpanEntity]) async -> HttpResponse
    func getConfig(eTag: String?) async -> ConfigResponse
}

final class BaseNetworkClient: NetworkClient {
    private let baseUrl: URL
    private let apiKey: String
    private let httpClient: HttpClient
    private let eventSerializer: EventSerializer
    private let systemFileManager: SystemFileManager
    private let logger: Logger
    private let configProvider: ConfigProvider

    init(client: Client, httpClient: HttpClient, eventSerializer: EventSerializer, systemFileManager: SystemFileManager, logger: Logger, configProvider: ConfigProvider) {
        self.baseUrl = client.apiUrl
        self.apiKey = client.apiKey
        self.httpClient = httpClient
        self.eventSerializer = eventSerializer
        self.systemFileManager = systemFileManager
        self.logger = logger
        self.configProvider = configProvider
    }

    func execute(batchId: String, events: [EventEntity], spans: [SpanEntity]) async -> HttpResponse {
        let serializedEvents = events.compactMap { eventSerializer.getSerialisedEvent(for: $0) }
        let serializedSpans = spans.compactMap { eventSerializer.serializeSpan($0) }

        if serializedEvents.isEmpty && serializedSpans.isEmpty {
            return .success(body: "{}", eTag: nil, cacheControl: nil)
        }

        let jsonBody = buildBatchPayload(events: serializedEvents, spans: serializedSpans)
        guard let gzippedBody = jsonBody.gzipped() else {
            logger.internalLog(level: .error, message: "NetworkClient: Failed to gzip event batch.", error: nil, data: nil)
            return .error(.unknownError("Failed to gzip event batch"))
        }

        let headers = [
            authorization: "\(bearer) \(apiKey)",
            msrRequestId: batchId,
            contentEncodingHeader: gzipContentEncoding
        ].merging(getCustomHeaders() ?? [:]) { _, custom in custom }

        return await httpClient.sendJsonRequest(url: baseUrl.appendingPathComponent(eventsEndpoint),
                                                method: .put,
                                                headers: headers,
                                                jsonBody: gzippedBody)
    }

    func getConfig(eTag: String?) async -> ConfigResponse {
        let url = baseUrl.appendingPathComponent("config")

        var headers: [String: String] = [
            authorization: "\(bearer) \(apiKey)"
        ]

        if let eTag {
            headers["If-None-Match"] = eTag
        }

        let response = await httpClient.sendJsonRequest(
            url: url,
            method: .get,
            headers: headers,
            jsonBody: Data()
        )

        switch response {
        case .success(let body, let newETag, let cacheControlHeader):

            guard let body,
                  let data = body.data(using: .utf8) else {
                return .error
            }

            do {
                // Only rejects an invalid body. ConfigLoader decodes it.
                _ = try JSONDecoder().decode(BaseDynamicConfig.self, from: data)

                let cacheControlMs = parseCacheControlMaxAgeMs(cacheControlHeader)

                return .success(
                    data: data,
                    eTag: newETag,
                    cacheControl: cacheControlMs
                )
            } catch {
                return .error
            }

        case .error(let error):
            if case .clientError(let code, _, let cacheControlHeader) = error, code == 304 {
                let cacheControlMs = parseCacheControlMaxAgeMs(cacheControlHeader)
                return .notModified(cacheControl: cacheControlMs)
            }

            return .error
        }
    }

    func getCustomHeaders() -> [String: String]? {
        guard let requestHeadersProvider = configProvider.requestHeadersProvider else {
            return nil
        }

        let disallowed = Set(configProvider.disallowedCustomHeaders.map { $0.lowercased() })

        guard let headers = requestHeadersProvider.getRequestHeaders() as? [String: String] else {
            return nil
        }

        return headers.filter { key, _ in
            !disallowed.contains(key.lowercased())
        }
    }

    private func parseCacheControlMaxAgeMs(_ header: String?) -> Number {
        guard let header,
              let range = header.range(of: "max-age=(\\d+)", options: .regularExpression) else {
            return 0
        }

        let match = header[range]
        guard let equalsIndex = match.firstIndex(of: "="),
              let maxAgeSeconds = Number(match[match.index(after: equalsIndex)...]) else {
            return 0
        }

        return maxAgeSeconds * 1000
    }

    private func buildBatchPayload(events: [Data], spans: [Data]) -> Data {
        let payloadSize = (events + spans).reduce(0) { $0 + $1.count + 1 }

        var jsonBody = Data(capacity: payloadSize + 32)
        jsonBody.append(contentsOf: "{\"events\":".utf8)
        JSONWriter.appendArray(of: events, to: &jsonBody)
        jsonBody.append(contentsOf: ",\"spans\":".utf8)
        JSONWriter.appendArray(of: spans, to: &jsonBody)
        jsonBody.append(contentsOf: "}".utf8)

        return jsonBody
    }
}
