//
//  FoldableDetector.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 24/11/26.
//

import UIKit

/// Detects whether the device is foldable.
protocol FoldableDetector {
    var isFoldable: Bool { get }
    func start()
}

/// Detects a foldable device from the known models, or by observing the hinge of the app's window.
final class BaseFoldableDetector: FoldableDetector {
    private static let knownFoldableModels: Set<String> = [
        "iPhone19,4" // iPhone Duo
    ]

    private let hingeSource: HingeSource
    private let userDefaultStorage: UserDefaultStorage
    private let logger: Logger
    private let modelIdentifier: String
    private let windowProvider: () -> UIWindow?
    private let notificationCenter: NotificationCenter
    private let lock = NSLock()
    private var foldable: Bool
    private var isStarted = false
    private var keyWindowObserver: NSObjectProtocol?
    private weak var observedWindow: UIWindow?

    init(hingeSource: HingeSource,
         userDefaultStorage: UserDefaultStorage,
         logger: Logger,
         modelIdentifier: String = UIDevice.modelIdentifier,
         windowProvider: @escaping () -> UIWindow? = { UIWindow.currentWindow() },
         notificationCenter: NotificationCenter = .default) {
        self.hingeSource = hingeSource
        self.userDefaultStorage = userDefaultStorage
        self.logger = logger
        self.modelIdentifier = modelIdentifier
        self.windowProvider = windowProvider
        self.notificationCenter = notificationCenter
        self.foldable = Self.knownFoldableModels.contains(modelIdentifier)
            || userDefaultStorage.getFoldableDeviceModel() == modelIdentifier
    }

    deinit {
        stopObservingKeyWindow()
    }

    var isFoldable: Bool {
        lock.lock()
        defer { lock.unlock() }
        return foldable
    }

    func start() {
        guard !isStarted else { return }
        isStarted = true
        guard !isFoldable, hingeSource.isSupported else { return }

        attachToCurrentWindow()
    }

    private func attachToCurrentWindow() {
        if let window = windowProvider(), window !== observedWindow {
            attach(to: window)
        } else {
            observeNextKeyWindow()
        }
    }

    private func attach(to window: UIWindow) {
        observedWindow = window
        hingeSource.attach(to: window) { [weak self] state in
            self?.handle(state)
        }
    }

    private func handle(_ state: HingeState) {
        if state == .none {
            hingeSource.detach()
            attachToCurrentWindow()
            return
        }
        guard state.confirmsHinge else { return }

        lock.lock()
        let wasFoldable = foldable
        foldable = true
        lock.unlock()
        guard !wasFoldable else { return }

        hingeSource.detach()
        userDefaultStorage.setFoldableDeviceModel(modelIdentifier)
        logger.internalLog(level: .debug, message: "FoldableDetector: hinge confirmed (\(state)), device is foldable.", error: nil, data: nil)
    }

    private func observeNextKeyWindow() {
        guard keyWindowObserver == nil else { return }
        keyWindowObserver = notificationCenter.addObserver(forName: UIWindow.didBecomeKeyNotification,
                                                           object: nil,
                                                           queue: nil) { [weak self] notification in
            guard let self, let window = notification.object as? UIWindow else { return }
            self.stopObservingKeyWindow()
            self.attach(to: window)
        }
    }

    private func stopObservingKeyWindow() {
        if let keyWindowObserver {
            notificationCenter.removeObserver(keyWindowObserver)
            self.keyWindowObserver = nil
        }
    }
}
