//
//  MeasureInitializer.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 26/08/24.
//

import Foundation
import UIKit

/// Protocol defining the requirements for initializing the Measure SDK.
protocol MeasureInitializer {
    var configLoader: ConfigLoader { get }
    var configProvider: ConfigProvider { get }
    var client: Client { get }
    var logger: Logger { get }
    var sessionManager: SessionManager { get }
    var idProvider: IdProvider { get }
    var timeProvider: TimeProvider { get }
    var userDefaultStorage: UserDefaultStorage { get }
    var appAttributeProcessor: AppAttributeProcessor { get }
    var deviceAttributeProcessor: DeviceAttributeProcessor { get }
    var foldableDetector: FoldableDetector { get }
    var installationIdAttributeProcessor: InstallationIdAttributeProcessor { get }
    var networkStateAttributeProcessor: NetworkStateAttributeProcessor { get }
    var userAttributeProcessor: UserAttributeProcessor { get }
    var patchAttributeProcessor: PatchAttributeProcessor { get }
    var sessionAttributeProcessor: SessionAttributeProcessor { get }
    var attributeProcessors: [AttributeProcessor] { get }
    var signalProcessor: SignalProcessor { get }
    var crashReportManager: CrashReportManager { get }
    var crashDataPersistence: CrashDataPersistence { get set }
    var systemFileManager: SystemFileManager { get }
    var systemCrashReporter: SystemCrashReporter { get }
    var coreDataManager: CoreDataManager { get }
    var sessionStore: SessionStore { get }
    var eventStore: EventStore { get }
    var signalStore: SignalStore { get }
    var gestureCollector: GestureCollector { get }
    var gestureTargetFinder: GestureTargetFinder { get }
    var networkClient: NetworkClient { get }
    var httpClient: HttpClient { get }
    var exporter: Exporter { get }
    var buildEnvironment: BuildEnvironment { get }
    var periodicExporter: PeriodicExporter { get }
    var batchStore: BatchStore { get }
    var lifecycleCollector: LifecycleCollector { get }
    var cpuUsageCollector: CpuUsageCollector { get }
    var memoryUsageCollector: MemoryUsageCollector { get }
    var cpuUsageCalculator: CpuUsageCalculator { get }
    var memoryUsageCalculator: MemoryUsageCalculator { get }
    var sysCtl: SysCtl { get }
    var launchCallback: LaunchCallbacks { get }
    var launchTracker: LaunchTracker { get }
    var appLaunchCollector: AppLaunchCollector { get }
    var httpEventCollector: HttpEventCollector { get }
    var networkChangeCollector: NetworkChangeCollector { get }
    var customEventCollector: CustomEventCollector { get }
    var logEventCollector: LogEventCollector { get }
    var userTriggeredEventCollector: UserTriggeredEventCollector { get }
    var dataCleanupService: DataCleanupService { get }
    var attachmentProcessor: AttachmentProcessor { get }
    var layoutSnapshotGenerator: LayoutSnapshotGenerator { get }
    var layoutSnapshotThrottler: LayoutSnapshotThrottler { get }
    var layoutSnapshotCollector: LayoutSnapshotCollector { get }
    var httpEventValidator: HttpEventValidator { get }
    var randomizer: Randomizer { get }
    var spanProcessor: SpanProcessor { get }
    var tracer: Tracer { get }
    var spanCollector: SpanCollector { get }
    var spanStore: SpanStore { get }
    var attachmentStore: AttachmentStore { get }
    var internalSignalCollector: InternalSignalCollector { get set }
    var bugReportManager: BugReportManager { get }
    var bugReportCollector: BugReportCollector { get }
    var shakeBugReportCollector: ShakeBugReportCollector { get }
    var shakeDetector: ShakeDetector { get }
    var screenshotGenerator: ScreenshotGenerator { get }
    var exceptionGenerator: ExceptionGenerator { get }
    var measureDispatchQueue: MeasureDispatchQueue { get }
    var attributeValueValidator: AttributeValueValidator { get }
    var signalSampler: SignalSampler { get }
    var appHangCollector: AppHangCollector { get }
    var attributeTransformer: AttributeTransformer { get }
}

/// `BaseMeasureInitializer` is responsible for setting up the internal configuration
///
/// Properties:
/// - `configLoader`: `ConfigLoader` object responsible for fetching and managing dynamic config.
/// - `configProvider`: `ConfigProvider` object managing the `Config` for the Measure.
/// - `client`: `Client` object managing the `Config` for the Measure.
/// - `logger`: `Logger` object used for logging messages and errors within the Measure.
/// - `sessionManager`: `SessionManager` for the Measure.
/// - `idProvider`: `IdProvider` object used to generate unique identifiers.
/// - `timeProvider`: `TimeProvider` object providing time-related information.
/// - `userDefaultStorage`: `UserDefaultStorage` object used to manage userDefaults data
/// - `appAttributeProcessor`: `AppAttributeProcessor` object used to process app related info.
/// - `deviceAttributeProcessor`: `DeviceAttributeProcessor` object used to process device related info.
/// - `foldableDetector`: `FoldableDetector` object that detects whether the device is foldable.
/// - `installationIdAttributeProcessor`: `InstallationIdAttributeProcessor` object used to process installation_id.
/// - `networkStateAttributeProcessor`: `NetworkStateAttributeProcessor` object used to process network info.
/// - `userAttributeProcessor`: `UserAttributeProcessor` object used to process user_id.
/// - `sessionAttributeProcessor`: `SessionAttributeProcessor` object responsible for adding session start time.
/// - `attributeProcessors`: An array containing all the `AttributeProcessor`.
/// - `signalProcessor`: `SignalProcessor` object used to track events, traces and spans.
/// - `crashReportManager`: `CrashReportManager` object used to manage crash reports.
/// - `crashDataPersistence`: `CrashDataPersistence` object used to manage crash `Attributes` and metadata.
/// - `systemFileManager`: `SystemFileManager` object used to manage files in local file system.
/// - `systemCrashReporter`: `SystemCrashReporter` object generates crash reports.
/// - `coreDataManager`: `CoreDataManager` object that generates and manages core data persistance and contexts
/// - `sessionStore`: `SessionStore` object that manages `Session` related operations
/// - `eventStore`: `EventStore` object that manages `Event` related operations
/// - `signalStore`: `SignalStore` object that manages span and event insertion buffers.
/// - `spanStore`: `SpanStore` object that manages `Span` related operations
/// - `attachmentStore`: `AttachmentStore` object that manages `Attachment` related operations
/// - `gestureCollector`: `GestureCollector` object which is responsible for detecting and saving gesture related data.
/// - `lifecycleCollector`: `LifecycleCollector` object which is responsible for detecting and saving ViewController lifecycle events.
/// - `cpuUsageCollector`: `CpuUsageCollector` object which is responsible for detecting and saving CPU usage data.
/// - `memoryUsageCollector`: `MemoryUsageCollector` object which is responsible for detecting and saving memory usage data.
/// - `launchCallback`: `LaunchCallbacks` object that manages communication between `LaunchTracker` and `AppLaunchCollector`.
/// - `launchTracker`: `LaunchTracker` object responsible for collecting launch events.
/// - `appLaunchCollector`: `AppLaunchCollector` object which is responsible for detecting and saving launch related events.
/// - `httpEventCollector`: `HttpEventCollector` object that collects HTTP request data.
/// - `userTriggeredEventCollector`: `UserTriggeredEventCollector` object which is responsible for tracking user triggered events.
/// - `gestureTargetFinder`: `GestureTargetFinder` object that determines which view is handling the gesture.
/// - `cpuUsageCalculator`: `CpuUsageCalculator` object that generates CPU usage data.
/// - `memoryUsageCalculator`: `MemoryUsageCalculator` object that generates memory usage data.
/// - `customEventCollector`: `CustomEventCollector` object that triggers custom events.
/// - `logEventCollector`: `LogEventCollector` object that tracks log events.
/// - `spanCollector`: `SpanCollector`object that generates span data.
/// - `bugReportCollector`: `BugReportCollector` object which is responsible to managing bug report collection.
/// - `shakeBugReportCollector`: `ShakeBugReportCollector` object which is responsible to managing bug report collection when shake gesture in enabled.
/// - `sysCtl`: `SysCtl` object which provides sysctl functionalities.
/// - `httpClient`: `HttpClient` object that handles HTTP requests.
/// - `networkClient`: `NetworkClient` object is responsible for initializing the network configuration and executing API requests.
/// - `exporter`: `Exporter` object that exports a single batch.
/// - `buildEnvironment`: `BuildEnvironment` object that tells whether the host app is a debug build.
/// - `periodicExporter`: `PeriodicExporter` object that exports data at a fixed interval in debug builds, and does nothing in release builds.
/// - `batchStore`: `BatchStore` object that manages `Batch` related operations
/// - `dataCleanupService`: `DataCleanupService` object responsible for clearing stale data
/// - `attachmentProcessor`: `AttachmentProcessor` object responsible for generating and managing screenshots.
/// - `layoutSnapshotGenerator`: `LayoutSnapshotGenerator` object responsible for generating a layout snapshot.
/// - `layoutSnapshotThrottler`: `LayoutSnapshotThrottler` object that limits how often layout snapshots are captured.
/// - `layoutSnapshotCollector`: `LayoutSnapshotCollector` object that coordinates capturing layout snapshots for
///   lifecycle, background and screen view events.
/// - `httpEventValidator`: `HttpEventValidator` object that lets you check if a http event should be tracked or not.
/// - `randomizer`: `Randomizer` object that generates random numbers.
/// - `spanProcessor`: `SpanProcessor` object that processes spans at different stages of their lifecycle.
/// - `tracer`: `Tracer` object to create and manage tracing spans.
/// - `internalSignalCollector`: `InternalEventCollector` object that collects events from cross plafrom frameworks.
/// - `bugReportingManager`: `BugReportingManager` object that manages the BugReportingViewController.
/// - `shakeDetector`: `ShakeDetector` object responsible detecting shake gesture.
/// - `screenshotGenerator`: `ScreenshotGenerator` object responsible for generating a screenshot.
/// - `exceptionGenerator`: `ExceptionGenerator` object responsible for generating `Exception` object for `Error` or `NSError`
/// - `measureDispatchQueue`: `MeasureDispatchQueue` object to run tasks on a serial queue.
/// - `attributeValueValidator`: `AttributeValueValidator` object to validate user defined attributes
/// - `signalSampler`: `SignalSampler` object that is responsible for managing event sampling.
/// - `appHangCollector`: `AppHangCollector` object that detects app hangs, i.e. periods where the main thread is blocked, and records them as events.
///
final class BaseMeasureInitializer: MeasureInitializer { // swiftlint:disable:this type_body_length
    let configLoader: ConfigLoader
    let configProvider: ConfigProvider
    let client: Client
    let logger: Logger
    let sessionManager: SessionManager
    let idProvider: IdProvider
    let timeProvider: TimeProvider
    let userDefaultStorage: UserDefaultStorage
    let appAttributeProcessor: AppAttributeProcessor
    let deviceAttributeProcessor: DeviceAttributeProcessor
    let foldableDetector: FoldableDetector
    let installationIdAttributeProcessor: InstallationIdAttributeProcessor
    let networkStateAttributeProcessor: NetworkStateAttributeProcessor
    let userAttributeProcessor: UserAttributeProcessor
    let patchAttributeProcessor: PatchAttributeProcessor
    let sessionAttributeProcessor: SessionAttributeProcessor
    let attributeProcessors: [AttributeProcessor]
    let signalProcessor: SignalProcessor
    let crashReportManager: CrashReportManager
    var crashDataPersistence: CrashDataPersistence
    let systemFileManager: SystemFileManager
    let systemCrashReporter: SystemCrashReporter
    let sessionStore: SessionStore
    let coreDataManager: CoreDataManager
    let eventStore: EventStore
    let signalStore: SignalStore
    let gestureCollector: GestureCollector
    let gestureTargetFinder: GestureTargetFinder
    let networkClient: NetworkClient
    let httpClient: HttpClient
    let exporter: Exporter
    let buildEnvironment: BuildEnvironment
    let periodicExporter: PeriodicExporter
    let batchStore: BatchStore
    let lifecycleCollector: LifecycleCollector
    let cpuUsageCollector: CpuUsageCollector
    let memoryUsageCollector: MemoryUsageCollector
    let cpuUsageCalculator: CpuUsageCalculator
    let memoryUsageCalculator: MemoryUsageCalculator
    let sysCtl: SysCtl
    let launchCallback: LaunchCallbacks
    let launchTracker: LaunchTracker
    let appLaunchCollector: AppLaunchCollector
    var httpEventCollector: HttpEventCollector
    let networkChangeCollector: NetworkChangeCollector
    let customEventCollector: CustomEventCollector
    let logEventCollector: LogEventCollector
    let userTriggeredEventCollector: UserTriggeredEventCollector
    let dataCleanupService: DataCleanupService
    let attachmentProcessor: AttachmentProcessor
    let layoutSnapshotGenerator: LayoutSnapshotGenerator
    let layoutSnapshotThrottler: LayoutSnapshotThrottler
    let layoutSnapshotCollector: LayoutSnapshotCollector
    let httpEventValidator: HttpEventValidator
    let randomizer: Randomizer
    let spanProcessor: SpanProcessor
    let spanCollector: SpanCollector
    let tracer: Tracer
    let spanStore: SpanStore
    var internalSignalCollector: InternalSignalCollector
    let bugReportManager: BugReportManager
    let bugReportCollector: BugReportCollector
    let shakeBugReportCollector: ShakeBugReportCollector
    let shakeDetector: ShakeDetector
    let screenshotGenerator: ScreenshotGenerator
    let exceptionGenerator: ExceptionGenerator
    let measureDispatchQueue: MeasureDispatchQueue
    let attributeValueValidator: AttributeValueValidator
    let attachmentStore: AttachmentStore
    let signalSampler: SignalSampler
    let appHangCollector: AppHangCollector
    let attributeTransformer: AttributeTransformer

    init(config: MeasureConfig, // swiftlint:disable:this function_body_length
         client: Client,
         dynamicConfig: BaseDynamicConfig = BaseDynamicConfig()) {
        let defaultConfig = Config(enableLogging: config.enableLogging,
                                   autoStart: config.autoStart,
                                   enableFullCollectionMode: config.enableFullCollectionMode,
                                   requestHeadersProvider: config.requestHeadersProvider,
                                   maxDiskUsageInMb: config.maxDiskUsageInMb,
                                   enableDiagnosticMode: config.enableDiagnosticMode,
                                   enableDiagnosticModeGesture: config.enableDiagnosticModeGesture,
                                   enableCppThrowSiteCapture: config.enableCppThrowSiteCapture)
        self.configProvider = BaseConfigProvider(defaultConfig: defaultConfig, dynamicConfig: dynamicConfig)
        self.configProvider.setMeasureUrl(url: client.apiUrl.absoluteString)
        self.userDefaultStorage = BaseUserDefaultStorage()
        self.logger = MeasureLogger(enabled: config.enableLogging)
        self.attributeTransformer = BaseAttributeTransformer(logger: logger)
        self.systemFileManager = BaseSystemFileManager(logger: logger)
        self.httpClient = BaseHttpClient(logger: logger, configProvider: configProvider)
        self.networkClient = BaseNetworkClient(client: client,
                                               httpClient: httpClient,
                                               eventSerializer: EventSerializer(),
                                               systemFileManager: systemFileManager,
                                               logger: logger,
                                               configProvider: configProvider)
        self.timeProvider = BaseTimeProvider()
        self.measureDispatchQueue = BaseMeasureDispatchQueue()
        let networkTaskQueue = SerialTaskQueue()
        self.configLoader = BaseConfigLoader(userDefaultStorage: userDefaultStorage,
                                             fileManager: systemFileManager,
                                             networkClient: networkClient,
                                             timeProvider: timeProvider,
                                             logger: logger,
                                             taskQueue: networkTaskQueue,
                                             dynamicConfig: dynamicConfig)
        self.idProvider = UUIDProvider()
        self.coreDataManager = BaseCoreDataManager(logger: logger)
        self.sessionStore = BaseSessionStore(coreDataManager: coreDataManager,
                                             logger: logger)
        self.eventStore = BaseEventStore(coreDataManager: coreDataManager,
                                         logger: logger)
        self.spanStore = BaseSpanStore(coreDataManager: coreDataManager,
                                       logger: logger)
        self.signalStore = BaseSignalStore(eventStore: eventStore,
                                           spanStore: spanStore,
                                           sessionStore: sessionStore,
                                           logger: logger,
                                           config: configProvider)
        self.batchStore = BaseBatchStore(coreDataManager: coreDataManager,
                                         logger: logger)
        self.attachmentStore = BaseAttachmentStore(coreDataManager: coreDataManager,
                                                   systemFileManager: systemFileManager,
                                                   logger: logger)
        self.randomizer = BaseRandomizer()
        self.signalSampler = BaseSignalSampler(configProvider: configProvider,
                                               randomizer: randomizer)
        self.sessionManager = BaseSessionManager(idProvider: idProvider,
                                                 logger: logger,
                                                 timeProvider: timeProvider,
                                                 configProvider: configProvider,
                                                 sessionStore: sessionStore,
                                                 userDefaultStorage: userDefaultStorage,
                                                 versionCode: FrameworkInfo.version)
        self.appAttributeProcessor = AppAttributeProcessor()
        self.sysCtl = BaseSysCtl()
        self.foldableDetector = BaseFoldableDetector(hingeSource: BaseHingeSource(),
                                                     userDefaultStorage: userDefaultStorage,
                                                     logger: logger)
        self.deviceAttributeProcessor = DeviceAttributeProcessor(sysCtl: sysCtl,
                                                                 foldableDetector: foldableDetector)
        self.installationIdAttributeProcessor = InstallationIdAttributeProcessor(userDefaultStorage: userDefaultStorage,
                                                                                 idProvider: idProvider)
        self.networkStateAttributeProcessor = NetworkStateAttributeProcessor(measureDispatchQueue: measureDispatchQueue)
        self.userAttributeProcessor = UserAttributeProcessor(userDefaultStorage: userDefaultStorage,
                                                             measureDispatchQueue: measureDispatchQueue)
        self.patchAttributeProcessor = PatchAttributeProcessor()
        self.sessionAttributeProcessor = SessionAttributeProcessor(sessionManager: sessionManager, timeProvider: timeProvider)
        self.attributeProcessors = [appAttributeProcessor,
                                    deviceAttributeProcessor,
                                    installationIdAttributeProcessor,
                                    networkStateAttributeProcessor,
                                    userAttributeProcessor,
                                    patchAttributeProcessor,
                                    sessionAttributeProcessor]
        self.crashDataPersistence = BaseCrashDataPersistence()
        CrashDataWriter.shared.setCrashDataPersistence(crashDataPersistence)
        self.attachmentProcessor = BaseAttachmentProcessor(logger: logger,
                                                           fileManager: systemFileManager,
                                                           idProvider: idProvider)
        self.layoutSnapshotGenerator = BaseLayoutSnapshotGenerator(logger: logger,
                                                                   configProvider: configProvider,
                                                                   timeProvider: timeProvider,
                                                                   attachmentProcessor: attachmentProcessor,
                                                                   measureDispatchQueue: measureDispatchQueue)
        self.layoutSnapshotThrottler = BaseLayoutSnapshotThrottler(timeProvider: timeProvider)
        self.layoutSnapshotCollector = BaseLayoutSnapshotCollector(logger: logger,
                                                                   layoutSnapshotGenerator: layoutSnapshotGenerator,
                                                                   layoutSnapshotThrottler: layoutSnapshotThrottler,
                                                                   configProvider: configProvider)
        self.exporter = BaseExporter(logger: logger,
                                     idProvider: idProvider,
                                     taskQueue: networkTaskQueue,
                                     timeProvider: timeProvider,
                                     networkClient: networkClient,
                                     httpClient: httpClient,
                                     eventStore: eventStore,
                                     spanStore: spanStore,
                                     batchStore: batchStore,
                                     attachmentStore: attachmentStore,
                                     sessionStore: sessionStore,
                                     configProvider: configProvider,
                                     systemFileManager: systemFileManager,
                                     backgroundTaskRunner: BaseBackgroundTaskRunner())
        self.buildEnvironment = BaseBuildEnvironment(sysCtl: sysCtl)
        self.periodicExporter = buildEnvironment.isDebugBuild
            ? BasePeriodicExporter(logger: logger,
                                   configProvider: configProvider,
                                   exporter: exporter,
                                   dispatchQueue: MeasureQueue.periodicExporterTimer)
            : NoopPeriodicExporter()
        self.signalProcessor = BaseSignalProcessor(logger: logger,
                                                   idProvider: idProvider,
                                                   sessionManager: sessionManager,
                                                   attributeProcessors: attributeProcessors,
                                                   configProvider: configProvider,
                                                   timeProvider: timeProvider,
                                                   crashDataPersistence: crashDataPersistence,
                                                   signalStore: signalStore,
                                                   measureDispatchQueue: measureDispatchQueue,
                                                   signalSampler: signalSampler,
                                                   exporter: exporter)
        self.systemCrashReporter = BaseSystemCrashReporter(logger: logger, configProvider: configProvider)
        self.crashReportManager = BaseCrashReportingManager(logger: logger,
                                                            signalProcessor: signalProcessor,
                                                            crashDataPersistence: crashDataPersistence,
                                                            crashReporter: systemCrashReporter,
                                                            idProvider: idProvider,
                                                            sysCtl: sysCtl,
                                                            configProvider: configProvider,
                                                            signalSampler: signalSampler,
                                                            sessionStore: sessionStore,
                                                            timeProvider: timeProvider)
        self.gestureTargetFinder = BaseGestureTargetFinder()
        self.gestureCollector = BaseGestureCollector(logger: logger,
                                                     signalProcessor: signalProcessor,
                                                     timeProvider: timeProvider,
                                                     configProvider: configProvider,
                                                     gestureTargetFinder: gestureTargetFinder,
                                                     layoutSnapshotGenerator: layoutSnapshotGenerator,
                                                     systemFileManager: systemFileManager)
        self.attributeValueValidator = BaseAttributeValueValidator(configProvider: configProvider,
                                                                   logger: logger)
        self.spanProcessor = BaseSpanProcessor(logger: logger,
                                               signalProcessor: signalProcessor,
                                               attributeProcessors: attributeProcessors,
                                               configProvider: configProvider,
                                               sampler: signalSampler,
                                               attributeValueValidator: attributeValueValidator)
        self.tracer = MsrTracer(logger: logger,
                                idProvider: idProvider,
                                timeProvider: timeProvider,
                                spanProcessor: spanProcessor,
                                sessionManager: sessionManager,
                                signalSampler: signalSampler)
        self.spanCollector = BaseSpanCollector(tracer: tracer)
        self.lifecycleCollector = BaseLifecycleCollector(signalProcessor: signalProcessor,
                                                         timeProvider: timeProvider,
                                                         tracer: tracer,
                                                         configProvider: configProvider,
                                                         sessionManager: sessionManager,
                                                         logger: logger,
                                                         layoutSnapshotCollector: layoutSnapshotCollector)
        self.cpuUsageCalculator = BaseCpuUsageCalculator()
        self.memoryUsageCalculator = BaseMemoryUsageCalculator()
        self.cpuUsageCollector = BaseCpuUsageCollector(logger: logger,
                                                       configProvider: configProvider,
                                                       signalProcessor: signalProcessor,
                                                       timeProvider: timeProvider,
                                                       cpuUsageCalculator: cpuUsageCalculator,
                                                       sysCtl: sysCtl)
        self.memoryUsageCollector = BaseMemoryUsageCollector(logger: logger,
                                                             configProvider: configProvider,
                                                             signalProcessor: signalProcessor,
                                                             timeProvider: timeProvider,
                                                             memoryUsageCalculator: memoryUsageCalculator,
                                                             sysCtl: sysCtl)
        let appVersion = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? AttributeConstants.unknown
        self.launchCallback = LaunchCallbacks()
        self.launchTracker = BaseLaunchTracker(launchCallbacks: launchCallback,
                                               timeProvider: timeProvider,
                                               sysCtl: sysCtl,
                                               logger: logger,
                                               userDefaultStorage: userDefaultStorage,
                                               currentAppVersion: appVersion)
        self.appLaunchCollector = BaseAppLaunchCollector(logger: logger,
                                                         timeProvider: timeProvider,
                                                         signalProcessor: signalProcessor,
                                                         sysCtl: sysCtl,
                                                         userDefaultStorage: userDefaultStorage,
                                                         sampler: signalSampler,
                                                         launchTracker: launchTracker,
                                                         launchCallback: launchCallback)
        self.networkChangeCollector = BaseNetworkChangeCollector(logger: logger,
                                                                 signalProcessor: signalProcessor,
                                                                 timeProvider: timeProvider)
        self.customEventCollector = BaseCustomEventCollector(logger: logger,
                                                             signalProcessor: signalProcessor,
                                                             timeProvider: timeProvider,
                                                             configProvider: configProvider,
                                                             attributeValueValidator: attributeValueValidator,
                                                             sessionManager: sessionManager)
        self.logEventCollector = BaseLogEventCollector(logger: logger,
                                                       signalProcessor: signalProcessor,
                                                       timeProvider: timeProvider,
                                                       configProvider: configProvider,
                                                       attributeValueValidator: attributeValueValidator)
        self.exceptionGenerator = BaseExceptionGenerator(logger: logger,
                                                         crashDataPersistence: crashDataPersistence,
                                                         sysCtl: sysCtl)
        self.attributeProcessors.compactMap { $0 as? ComputeOnceAttributeProcessor }.forEach { $0.warmUp() }
        self.appHangCollector = BaseAppHangCollector(logger: logger,
                                                     signalProcessor: signalProcessor,
                                                     signalSampler: signalSampler,
                                                     eventStore: eventStore,
                                                     sessionStore: sessionStore,
                                                     configProvider: configProvider,
                                                     crashDataPersistence: crashDataPersistence,
                                                     sysCtl: sysCtl,
                                                     timeProvider: timeProvider,
                                                     exporter: exporter)
        self.userTriggeredEventCollector = BaseUserTriggeredEventCollector(signalProcessor: signalProcessor,
                                                                           timeProvider: timeProvider,
                                                                           logger: logger,
                                                                           exceptionGenerator: exceptionGenerator,
                                                                           attributeValueValidator: attributeValueValidator,
                                                                           configProvider: configProvider,
                                                                           sessionManager: sessionManager,
                                                                           signalSampler: signalSampler,
                                                                           layoutSnapshotCollector: layoutSnapshotCollector)
        self.dataCleanupService = BaseDataCleanupService(eventStore: eventStore,
                                                         spanStore: spanStore,
                                                         sessionStore: sessionStore,
                                                         logger: logger,
                                                         sessionManager: sessionManager,
                                                         configProvider: configProvider,
                                                         attachmentStore: attachmentStore,
                                                         systemFileManager: systemFileManager,
                                                         userDefaultsStorage: userDefaultStorage)
        self.client = client
        self.httpEventValidator = BaseHttpEventValidator()
        self.httpEventCollector = BaseHttpEventCollector(logger: logger,
                                                         signalProcessor: signalProcessor,
                                                         timeProvider: timeProvider,
                                                         urlSessionTaskSwizzler: URLSessionTaskSwizzler(),
                                                         httpInterceptorCallbacks: HttpInterceptorCallbacks(),
                                                         client: client,
                                                         configProvider: configProvider,
                                                         signalSampler: signalSampler,
                                                         httpEventValidator: httpEventValidator)
        self.screenshotGenerator = BaseScreenshotGenerator(configProvider: configProvider,
                                                           logger: logger,
                                                           attachmentProcessor: attachmentProcessor)
        self.internalSignalCollector = BaseInternalSignalCollector(logger: logger,
                                                                   timeProvider: timeProvider,
                                                                   signalProcessor: signalProcessor,
                                                                   sessionManager: sessionManager,
                                                                   attributeProcessors: attributeProcessors,
                                                                   signalSampler: signalSampler,
                                                                   configProvider: configProvider,
                                                                   screenshotGenerator: screenshotGenerator,
                                                                   systemCrashReporter: systemCrashReporter,
                                                                   layoutSnapshotCollector: layoutSnapshotCollector)
        self.bugReportManager = BaseBugReportManager(screenshotGenerator: screenshotGenerator,
                                                     configProvider: configProvider,
                                                     idProvider: idProvider,
                                                     systemFileManager: systemFileManager)
        self.bugReportCollector = BaseBugReportCollector(bugReportManager: bugReportManager,
                                                         signalProcessor: signalProcessor,
                                                         timeProvider: timeProvider,
                                                         sessionManager: sessionManager,
                                                         idProvider: idProvider,
                                                         logger: logger,
                                                         configProvider: configProvider,
                                                         attributeValueValidator: attributeValueValidator)
        self.shakeDetector = AccelerometerShakeDetector(configProvider: configProvider)
        self.shakeBugReportCollector = ShakeBugReportCollector(shakeDetector: shakeDetector)
    }
} // swiftlint:disable:this file_length
