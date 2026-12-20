//
//  ConfigLoaderTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 26/01/26.
//

import XCTest
@testable import Measure

final class ConfigLoaderTests: XCTestCase {
    private var mockNetworkClient: MockNetworkClient!
    private var mockUserDefaults: MockUserDefaultStorage!
    private var mockFileManager: MockSystemFileManager!
    private var mockTimeProvider: MockTimeProvider!
    private var configLoader: ConfigLoader!
    private var taskQueue: SerialTaskQueue!

    override func setUp() {
        super.setUp()

        mockNetworkClient = MockNetworkClient()
        mockUserDefaults = MockUserDefaultStorage()
        mockFileManager = MockSystemFileManager()
        mockTimeProvider = MockTimeProvider()
        taskQueue = SerialTaskQueue()

        configLoader = BaseConfigLoader(
            userDefaultStorage: mockUserDefaults,
            fileManager: mockFileManager,
            networkClient: mockNetworkClient,
            timeProvider: mockTimeProvider,
            logger: MockLogger(),
            taskQueue: taskQueue
        )
    }

    override func tearDown() {
        configLoader = nil
        mockNetworkClient = nil
        mockUserDefaults = nil
        mockFileManager = nil
        mockTimeProvider = nil
        taskQueue = nil
        super.tearDown()
    }

    private func loadConfigAndRefresh() async {
        configLoader.loadDynamicConfig { _ in }
        await taskQueue.submit {}.value
    }

    // MARK: - Disk loading

    func testLoadDynamicConfig_returnsDefault_whenNoFile() {
        let exp = expectation(description: "loaded")

        configLoader.loadDynamicConfig { config in
            XCTAssertNotNil(config)
            exp.fulfill()
        }

        wait(for: [exp], timeout: 1)
    }

    func testLoadDynamicConfig_returnsMeasureConfigValues_whenNoFile() {
        let config = BaseMeasureConfig(traceSamplingRate: 5)
        let loader = BaseConfigLoader(
            userDefaultStorage: mockUserDefaults,
            fileManager: mockFileManager,
            networkClient: mockNetworkClient,
            timeProvider: mockTimeProvider,
            logger: MockLogger(),
            taskQueue: taskQueue,
            dynamicConfig: config.dynamicConfig
        )
        let exp = expectation(description: "loaded")

        loader.loadDynamicConfig { config in
            XCTAssertEqual(config.traceSamplingRate, 5)
            exp.fulfill()
        }

        wait(for: [exp], timeout: 1)
    }

    func testLoadDynamicConfig_takesMissingKeysFromMeasureConfig() {
        let config = BaseMeasureConfig(traceSamplingRate: 5, memoryUsageInterval: 1)
        let loader = BaseConfigLoader(
            userDefaultStorage: mockUserDefaults,
            fileManager: mockFileManager,
            networkClient: mockNetworkClient,
            timeProvider: mockTimeProvider,
            logger: MockLogger(),
            taskQueue: taskQueue,
            dynamicConfig: config.dynamicConfig
        )
        let configKey = "\(ConfigFileConstants.folderName)/\(ConfigFileConstants.dynamicConfigFolderName)/\(ConfigFileConstants.fileName)"
        mockFileManager.savedFiles[configKey] = Data(#"{"trace_sampling_rate": 50}"#.utf8)
        let exp = expectation(description: "loaded")

        loader.loadDynamicConfig { config in
            XCTAssertEqual(config.traceSamplingRate, 50)
            XCTAssertEqual(config.memoryUsageInterval, 1)
            exp.fulfill()
        }

        wait(for: [exp], timeout: 1)
    }

    func testLoadConfig_success_savesServerResponseAsReceived() async throws {
        setupCacheExpired()
        let body = Data(#"{"trace_sampling_rate": 50, "key_unknown_to_this_sdk": true}"#.utf8)
        mockNetworkClient.stubConfig(.success(data: body, eTag: "etag", cacheControl: 3600))

        await loadConfigAndRefresh()

        let configKey = "\(ConfigFileConstants.folderName)/\(ConfigFileConstants.dynamicConfigFolderName)/\(ConfigFileConstants.fileName)"
        XCTAssertEqual(mockFileManager.savedFiles[configKey], body)
    }

    func testLoadConfig_success_doesNotSaveResponseThatFailsToDecode() async {
        setupCacheExpired()
        mockNetworkClient.stubConfig(.success(data: Data("not json".utf8), eTag: "etag", cacheControl: 3600))

        await loadConfigAndRefresh()

        XCTAssertTrue(mockFileManager.savedFiles.isEmpty)
        XCTAssert(mockUserDefaults.eTag!.isEmpty)
    }

    func testLoadDynamicConfig_returnsDefault_whenInvalidJSON() {
        let configKey = "\(ConfigFileConstants.folderName)/\(ConfigFileConstants.dynamicConfigFolderName)/\(ConfigFileConstants.fileName)"
        mockFileManager.savedFiles[configKey] = Data("{ invalid".utf8)

        let exp = expectation(description: "loaded")

        configLoader.loadDynamicConfig { config in
            XCTAssertNotNil(config)
            exp.fulfill()
        }

        wait(for: [exp], timeout: 1)
    }

    func testLoadDynamicConfig_returnsConfig_whenValidFileExists() throws {
        let expected = BaseDynamicConfig()
        let data = try JSONEncoder().encode(expected)

        let configKey = "\(ConfigFileConstants.folderName)/\(ConfigFileConstants.dynamicConfigFolderName)/\(ConfigFileConstants.fileName)"
        mockFileManager.savedFiles[configKey] = data

        // Cache NOT expired
        mockUserDefaults.configFetchTimestamp = 1000
        mockUserDefaults.configCacheControl = 10_000
        mockTimeProvider.current = 2000

        let exp = expectation(description: "loaded")

        configLoader.loadDynamicConfig { loaded in
            let result = loaded as? BaseDynamicConfig
            self.assertConfigsEqual(result, expected)
            exp.fulfill()
        }

        wait(for: [exp], timeout: 1)
    }

    // A config file written by an SDK released before the crash to error rename holds only
    // the crash_* keys. Their values must carry over instead of reverting to defaults.
    func testLoadDynamicConfig_readsLegacyCrashKeys_whenErrorKeysAbsent() throws {
        let legacyOnly = """
        { "crash_timeline_duration": 111, "crash_take_screenshot": false }
        """

        let config = try loadConfig(fromJson: legacyOnly)

        XCTAssertEqual(config?.errorReplayDurationSeconds, 111)
        XCTAssertEqual(config?.errorFatalTakeScreenshot, false)
    }

    func testLoadDynamicConfig_prefersErrorKeys_whenBothPresent() throws {
        let bothFamilies = """
        {
            "error_replay_duration": 222, "error_fatal_take_screenshot": true,
            "crash_timeline_duration": 111, "crash_take_screenshot": false
        }
        """

        let config = try loadConfig(fromJson: bothFamilies)

        XCTAssertEqual(config?.errorReplayDurationSeconds, 222)
        XCTAssertEqual(config?.errorFatalTakeScreenshot, true)
    }

    func testEncode_writesLegacyCrashKeys_alongsideErrorKeys() throws {
        let config = BaseDynamicConfig(errorReplayDurationSeconds: 111, errorFatalTakeScreenshot: false)

        let data = try JSONEncoder().encode(config)
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])

        XCTAssertEqual(json["error_replay_duration"] as? Int, 111)
        XCTAssertEqual(json["crash_timeline_duration"] as? Int, 111)
        XCTAssertEqual(json["error_fatal_take_screenshot"] as? Bool, false)
        XCTAssertEqual(json["crash_take_screenshot"] as? Bool, false)
    }

    func testLoadDynamicConfig_readsAppHangKeys() throws {
        let json = """
        {
            "app_hang_threshold_millis": 3000,
            "app_hang_timeline_duration": 120,
            "app_hang_sampling_rate": 25,
            "app_hang_replay_enabled": false
        }
        """

        let config = try loadConfig(fromJson: json)

        XCTAssertEqual(config?.appHangThresholdMillis, 3000)
        XCTAssertEqual(config?.appHangTimelineDurationSeconds, 120)
        XCTAssertEqual(config?.appHangSamplingRate, 25)
        XCTAssertEqual(config?.appHangReplayEnabled, false)
    }

    // A config written by a backend that does not serve the app hang keys yet must fall back to
    // defaults rather than disabling detection.
    func testLoadDynamicConfig_appHangKeysFallBackToDefaults_whenAbsent() throws {
        let config = try loadConfig(fromJson: #"{ "max_events_in_batch": 500 }"#)

        XCTAssertEqual(config?.appHangThresholdMillis, DefaultConfig.appHangThresholdMillis)
        XCTAssertEqual(config?.appHangTimelineDurationSeconds, DefaultConfig.appHangTimelineDurationSeconds)
        XCTAssertEqual(config?.appHangSamplingRate, DefaultConfig.appHangSamplingRate)
        XCTAssertEqual(config?.appHangReplayEnabled, DefaultConfig.appHangReplayEnabled)
    }

    func testEncode_writesAppHangKeys() throws {
        let config = BaseDynamicConfig(appHangThresholdMillis: 3000,
                                       appHangTimelineDurationSeconds: 120,
                                       appHangSamplingRate: 25,
                                       appHangReplayEnabled: false)

        let data = try JSONEncoder().encode(config)
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])

        XCTAssertEqual(json["app_hang_threshold_millis"] as? Int, 3000)
        XCTAssertEqual(json["app_hang_timeline_duration"] as? Int, 120)
        XCTAssertEqual(json["app_hang_sampling_rate"] as? Float, 25)
        XCTAssertEqual(json["app_hang_replay_enabled"] as? Bool, false)
    }

    // MARK: - Cache + network

    func testLoadConfig_fetchesConfig_whenCacheExpired() async {
        setupCacheExpired()

        mockNetworkClient.configResponse = .notModified(cacheControl: 0)

        await loadConfigAndRefresh()

        XCTAssertEqual(mockNetworkClient.lastETag, "")
    }

    func testLoadConfig_success_updatesFileAndPrefs() async throws {
        setupCacheExpired()

        let config = BaseDynamicConfig(memoryUsageSessionSamplingRate: 37.5)
        let eTag = "new-etag"
        let cache: Number = 3600

        mockNetworkClient.stubConfig(.success(data: try JSONEncoder().encode(config), eTag: eTag, cacheControl: cache))

        await loadConfigAndRefresh()

        let key = "\(ConfigFileConstants.folderName)/\(ConfigFileConstants.dynamicConfigFolderName)/\(ConfigFileConstants.fileName)"
        let saved = try XCTUnwrap(mockFileManager.savedFiles[key])
        let decoded = try JSONDecoder().decode(BaseDynamicConfig.self, from: saved)

        assertConfigsEqual(decoded, config)

        XCTAssertEqual(mockUserDefaults.configFetchTimestamp, mockTimeProvider.current)
        XCTAssertEqual(mockUserDefaults.configCacheControl, cache)
        XCTAssertEqual(mockUserDefaults.eTag, eTag)
    }

    func testLoadConfig_doesNotUpdateEtag_whenNil() async {
        setupCacheExpired()

        let config = BaseDynamicConfig()
        mockNetworkClient.stubConfig(.success(data: try! JSONEncoder().encode(config), eTag: nil, cacheControl: 3600))

        await loadConfigAndRefresh()

        XCTAssert(mockUserDefaults.eTag!.isEmpty)
    }

    func testLoadConfig_notModified_withoutCacheControl_onlyUpdatesTimestamp() async {
        setupCacheExpired()

        mockUserDefaults.configFetchTimestamp = 10
        let existingCacheControl = mockUserDefaults.configCacheControl
        mockNetworkClient.configResponse = .notModified(cacheControl: 0)

        await loadConfigAndRefresh()

        XCTAssertEqual(mockUserDefaults.configFetchTimestamp, mockTimeProvider.current)
        XCTAssertEqual(mockUserDefaults.configCacheControl, existingCacheControl)
        XCTAssertTrue(mockFileManager.savedFiles.isEmpty)
    }

    func testLoadConfig_notModified_withCacheControl_updatesWindow() async {
        setupCacheExpired()

        mockUserDefaults.configFetchTimestamp = 10
        mockNetworkClient.configResponse = .notModified(cacheControl: 3600)

        await loadConfigAndRefresh()

        XCTAssertEqual(mockUserDefaults.configFetchTimestamp, mockTimeProvider.current)
        XCTAssertEqual(mockUserDefaults.configCacheControl, 3600)
        XCTAssertTrue(mockFileManager.savedFiles.isEmpty)
    }

    func testLoadConfig_error_doesNothing() async {
        setupCacheExpired()

        mockUserDefaults.configFetchTimestamp = 10
        mockNetworkClient.configResponse = .error

        await loadConfigAndRefresh()

        XCTAssertEqual(mockUserDefaults.configFetchTimestamp, 10)
        XCTAssertTrue(mockFileManager.savedFiles.isEmpty)
    }

    func testLoadConfig_passesStoredEtag() async {
        setupCacheExpired()
        mockUserDefaults.eTag = "old-etag"
        mockNetworkClient.configResponse = .notModified(cacheControl: 0)

        await loadConfigAndRefresh()

        XCTAssertEqual(mockNetworkClient.lastETag, "old-etag")
    }

    func testLoadConfig_skipsRefresh_whenCacheNotExpired() async {
        mockUserDefaults.configFetchTimestamp = 1000
        mockUserDefaults.configCacheControl = 10_000
        mockTimeProvider.current = 2000

        await loadConfigAndRefresh()

        XCTAssertNil(mockNetworkClient.lastETag)
    }

    func testLoadConfig_deliversCachedConfigBeforeRefreshing() async {
        setupCacheExpired()
        var steps: [String] = []
        mockNetworkClient.onGetConfig = { steps.append("refresh") }

        configLoader.loadDynamicConfig { _ in steps.append("loaded") }
        taskQueue.submit { steps.append("next") }
        await taskQueue.submit {}.value

        XCTAssertEqual(steps, ["loaded", "refresh", "next"])
    }

    // MARK: - Folder structure

    func test_saveConfigToDisk_savesUnderDynamicConfigSubfolder() async {
        setupCacheExpired()
        mockNetworkClient.stubConfig(.success(data: try! JSONEncoder().encode(BaseDynamicConfig()), eTag: "etag", cacheControl: 3600))

        await loadConfigAndRefresh()

        let expectedKey = "\(ConfigFileConstants.folderName)/\(ConfigFileConstants.dynamicConfigFolderName)/\(ConfigFileConstants.fileName)"
        XCTAssertNotNil(mockFileManager.savedFiles[expectedKey])
    }

    func test_loadConfigFromDisk_readsFromDynamicConfigSubfolder() throws {
        let expected = BaseDynamicConfig()
        let data = try JSONEncoder().encode(expected)
        let configKey = "\(ConfigFileConstants.folderName)/\(ConfigFileConstants.dynamicConfigFolderName)/\(ConfigFileConstants.fileName)"
        mockFileManager.savedFiles[configKey] = data
        mockUserDefaults.configFetchTimestamp = 1000
        mockUserDefaults.configCacheControl = 10_000
        mockTimeProvider.current = 2000

        let exp = expectation(description: "loaded")
        configLoader.loadDynamicConfig { loaded in
            let result = loaded as? BaseDynamicConfig
            self.assertConfigsEqual(result, expected)
            exp.fulfill()
        }

        wait(for: [exp], timeout: 1)
    }

    // MARK: - Helpers

    private func setupCacheExpired() {
        mockUserDefaults.configFetchTimestamp = 1000
        mockUserDefaults.configCacheControl = 100
        mockUserDefaults.eTag = ""
        mockTimeProvider.current = 2000
    }

    private func assertConfigsEqual(
        _ actual: BaseDynamicConfig?,
        _ expected: BaseDynamicConfig,
        file: StaticString = #filePath,
        line: UInt = #line
    ) {
        guard let actual else {
            XCTFail("Config is nil", file: file, line: line)
            return
        }

        XCTAssertEqual(actual.maxEventsInBatch, expected.maxEventsInBatch, file: file, line: line)
        XCTAssertEqual(actual.errorReplayDurationSeconds, expected.errorReplayDurationSeconds, file: file, line: line)
        XCTAssertEqual(actual.anrTimelineDurationSeconds, expected.anrTimelineDurationSeconds, file: file, line: line)
        XCTAssertEqual(actual.bugReportTimelineDurationSeconds, expected.bugReportTimelineDurationSeconds, file: file, line: line)
        XCTAssertEqual(actual.traceSamplingRate, expected.traceSamplingRate, file: file, line: line)
        XCTAssertEqual(actual.analyticsSamplingRate, expected.analyticsSamplingRate, file: file, line: line)
        XCTAssertEqual(actual.analyticsEventTypes, expected.analyticsEventTypes, file: file, line: line)
        XCTAssertEqual(actual.screenshotMaskLevel, expected.screenshotMaskLevel, file: file, line: line)
        XCTAssertEqual(actual.cpuUsageInterval, expected.cpuUsageInterval, file: file, line: line)
        XCTAssertEqual(actual.memoryUsageInterval, expected.memoryUsageInterval, file: file, line: line)
        XCTAssertEqual(actual.memoryUsageSessionSamplingRate, expected.memoryUsageSessionSamplingRate, file: file, line: line)
        XCTAssertEqual(actual.errorFatalTakeScreenshot, expected.errorFatalTakeScreenshot, file: file, line: line)
        XCTAssertEqual(actual.anrTakeScreenshot, expected.anrTakeScreenshot, file: file, line: line)
        XCTAssertEqual(actual.appHangThresholdMillis, expected.appHangThresholdMillis, file: file, line: line)
        XCTAssertEqual(actual.appHangTimelineDurationSeconds, expected.appHangTimelineDurationSeconds, file: file, line: line)
        XCTAssertEqual(actual.appHangSamplingRate, expected.appHangSamplingRate, file: file, line: line)
        XCTAssertEqual(actual.appHangReplayEnabled, expected.appHangReplayEnabled, file: file, line: line)
        XCTAssertEqual(actual.launchSamplingRate, expected.launchSamplingRate, file: file, line: line)
        XCTAssertEqual(actual.layoutSnapshotClickEnabled, expected.layoutSnapshotClickEnabled, file: file, line: line)
        XCTAssertEqual(actual.layoutSnapshotScreenViewEnabled, expected.layoutSnapshotScreenViewEnabled, file: file, line: line)
        XCTAssertEqual(actual.httpDisableEventForUrls, expected.httpDisableEventForUrls, file: file, line: line)
        XCTAssertEqual(actual.httpTrackRequestForUrls, expected.httpTrackRequestForUrls, file: file, line: line)
        XCTAssertEqual(actual.httpTrackResponseForUrls, expected.httpTrackResponseForUrls, file: file, line: line)
        XCTAssertEqual(actual.httpBlockedHeaders, expected.httpBlockedHeaders, file: file, line: line)
    }

    /// Loads `json` as the config already on disk, with the cache still valid so no fetch happens.
    private func loadConfig(fromJson json: String) throws -> BaseDynamicConfig? {
        let configKey = "\(ConfigFileConstants.folderName)/\(ConfigFileConstants.dynamicConfigFolderName)/\(ConfigFileConstants.fileName)"
        mockFileManager.savedFiles[configKey] = Data(json.utf8)

        mockUserDefaults.configFetchTimestamp = 1000
        mockUserDefaults.configCacheControl = 10_000
        mockTimeProvider.current = 2000

        var loaded: BaseDynamicConfig?
        let exp = expectation(description: "loaded")
        configLoader.loadDynamicConfig { config in
            loaded = config as? BaseDynamicConfig
            exp.fulfill()
        }
        wait(for: [exp], timeout: 1)

        return loaded
    }
}
