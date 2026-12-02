//
//  LifecycleCollector.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 27/10/24.
//

import Foundation
import UIKit
import SwiftUI

protocol LifecycleCollector {
    func applicationDidEnterBackground()
    func applicationWillEnterForeground()
    func applicationWillTerminate()
    func applicationDidLaunch()
    func processControllerLifecycleEvent(_ vcLifecycleType: VCLifecycleEventType, for viewController: UIViewController)
    func processSwiftUILifecycleEvent(_ swiftUILifecycleType: SwiftUILifecycleType, for viewName: String)
    func enable()
    func disable()
}

final class BaseLifecycleCollector: LifecycleCollector {
    private let signalProcessor: SignalProcessor
    private let timeProvider: TimeProvider
    private let tracer: Tracer
    private let configProvider: ConfigProvider
    private let logger: Logger
    private var isEnabled = AtomicBool(false)
    private var activeSpans: [String: Span] = [:]
    private let sessionManager: SessionManager
    private let layoutSnapshotCollector: LayoutSnapshotCollector
    private var isAppLaunchForegroundTriggered = false

    init(signalProcessor: SignalProcessor,
         timeProvider: TimeProvider,
         tracer: Tracer,
         configProvider: ConfigProvider,
         sessionManager: SessionManager,
         logger: Logger,
         layoutSnapshotCollector: LayoutSnapshotCollector) {
        self.signalProcessor = signalProcessor
        self.timeProvider = timeProvider
        self.tracer = tracer
        self.configProvider = configProvider
        self.sessionManager = sessionManager
        self.logger = logger
        self.layoutSnapshotCollector = layoutSnapshotCollector
    }

    func enable() {
        isEnabled.setTrueIfFalse {
            UIViewController.swizzleLifecycleMethods()
            LifecycleManager.shared.setLifecycleCollector(self)
            logger.log(level: .info, message: "LifecycleCollector enabled.", error: nil, data: nil)
        }
    }

    func disable() {
        isEnabled.setFalseIfTrue {
            logger.log(level: .info, message: "LifecycleCollector disabled.", error: nil, data: nil)
        }
    }

    func applicationDidEnterBackground() {
        guard isEnabled.get() else { return }
        let timestamp = timeProvider.now()
        collectLayoutSnapshot { [weak self] attachment in
            self?.trackEvent(ApplicationLifecycleData(type: .background),
                             type: .lifecycleApp,
                             timestamp: timestamp,
                             attachments: attachment.map { [$0] })
        }
    }

    func applicationWillEnterForeground() {
        guard isEnabled.get(), isAppLaunchForegroundTriggered else { return }
        trackEvent(ApplicationLifecycleData(type: .foreground), type: .lifecycleApp)
    }

    func applicationDidLaunch() {
        guard !isAppLaunchForegroundTriggered else { return }
        isAppLaunchForegroundTriggered = true
        guard isEnabled.get() else { return }
        trackEvent(ApplicationLifecycleData(type: .foreground), type: .lifecycleApp)
    }

    func applicationWillTerminate() {
        guard isEnabled.get() else { return }
        trackEvent(ApplicationLifecycleData(type: .terminated), type: .lifecycleApp)
    }

    func processControllerLifecycleEvent(_ vcLifecycleType: VCLifecycleEventType, for viewController: UIViewController) { // swiftlint:disable:this cyclomatic_complexity
        guard isEnabled.get() else { return }

        let className = String(describing: type(of: viewController))

        guard !configProvider.lifecycleViewControllerExcludeList.contains(where: { className.contains($0) }) else { return }

        let eventClassName = className.truncated(maxLength: ValidationLimits.viewControllerClassName)

        if vcLifecycleType == .viewDidAppear {
            let timestamp = timeProvider.now()
            collectLayoutSnapshot { [weak self] attachment in
                guard let self else { return }
                self.trackEvent(VCLifecycleData(type: vcLifecycleType.stringValue, className: eventClassName),
                                 type: .lifecycleViewController,
                                 timestamp: timestamp,
                                 attachments: (attachment.map { [$0] } ?? nil))
            }
        } else {
            trackEvent(VCLifecycleData(type: vcLifecycleType.stringValue, className: eventClassName), type: .lifecycleViewController)
        }

        switch vcLifecycleType {
        case .loadView:
            startViewControllerTtidSpan(for: viewController, className: className, checkpoint: CheckpointName.vcLoadView)
        case .viewDidLoad:
            // Only start span in viewDidLoad if we haven't already started it in loadView
            let key = ObjectIdentifier(viewController).debugDescription
            if activeSpans[key] == nil {
                startViewControllerTtidSpan(for: viewController, className: className, checkpoint: CheckpointName.vcViewDidLoad)
            } else if let span = activeSpans[key] {
                span.setCheckpoint(CheckpointName.vcViewDidLoad)
            }
        case .viewWillAppear:
            addCheckpoint(for: viewController, checkpoint: CheckpointName.vcViewWillAppear)
        case .viewDidAppear:
            endViewControllerTtidSpan(for: viewController, className: className)
        default:
            break
        }
    }

    func processSwiftUILifecycleEvent(_ swiftUILifecycleType: SwiftUILifecycleType, for className: String) {
        guard isEnabled.get() else { return }

        let eventClassName = className.truncated(maxLength: ValidationLimits.swiftUIClassName)

        if swiftUILifecycleType == .onAppear {
            let timestamp = timeProvider.now()
            collectLayoutSnapshot { [weak self] attachment in
                guard let self else { return }
                self.trackEvent(SwiftUILifecycleData(type: swiftUILifecycleType, className: eventClassName),
                                 type: .lifecycleSwiftUI,
                                 timestamp: timestamp,
                                 attachments: attachment.map { [$0] })
            }
        } else {
            trackEvent(
                SwiftUILifecycleData(type: swiftUILifecycleType, className: eventClassName),
                type: .lifecycleSwiftUI
            )
        }
    }

    // MARK: - TTID Span Tracking

    private func startViewControllerTtidSpan(for viewController: UIViewController, className: String, checkpoint: String) {
        guard configProvider.ttidTraceEnabled else { return }

        let spanName = SpanName.viewControllerTtidSpan(className: className, maxLength: configProvider.maxSpanNameLength)
        let span = tracer
            .spanBuilder(name: spanName)
            .startSpan()
            .setCheckpoint(checkpoint)

        if viewController.isInitialViewController {
            span.setAttribute(AttributeName.appStartupFirstViewController, value: true)
        }

        let key = ObjectIdentifier(viewController).debugDescription
        activeSpans[key] = span
    }

    private func addCheckpoint(for viewController: UIViewController, checkpoint: String) {
        let key = ObjectIdentifier(viewController).debugDescription

        guard let span = activeSpans[key] else { return }

        span.setCheckpoint(checkpoint)
    }

    private func endViewControllerTtidSpan(for viewController: UIViewController, className: String) {
        let key = ObjectIdentifier(viewController).debugDescription

        guard let span = activeSpans[key] else { return }

        span.setCheckpoint(CheckpointName.vcViewDidAppear)

        DispatchQueue.main.async {
            span.setStatus(.ok).end()
            self.activeSpans.removeValue(forKey: key)
        }
    }

    // MARK: - Event tracking

    private func collectLayoutSnapshot(completion: @escaping (MsrAttachment?) -> Void) {
        if configProvider.layoutSnapshotScreenViewEnabled {
            layoutSnapshotCollector.captureAttachment(completion: completion)
        } else {
            completion(nil)
        }
    }

    private func trackEvent(_ data: Codable, type: EventType, timestamp: Number? = nil, attachments: [MsrAttachment]? = nil) {
        signalProcessor.track(data: data,
                              timestamp: timestamp ?? timeProvider.now(),
                              type: type,
                              attributes: nil,
                              sessionId: nil,
                              attachments: attachments,
                              userDefinedAttributes: nil,
                              threadName: nil,
                              needsReporting: false,
                              synchronous: false)
    }
}
