//
//  MockBackgroundTaskRunner.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 11/11/26.
//

import UIKit
@testable import Measure

final class MockBackgroundTaskRunner: BackgroundTaskRunner {
    private let lock = NSLock()
    private var begunIds: [UIBackgroundTaskIdentifier] = []
    private var endedIds: [UIBackgroundTaskIdentifier] = []
    private var expirationHandlers: [UIBackgroundTaskIdentifier: () -> Void] = [:]

    var begunTaskIds: [UIBackgroundTaskIdentifier] {
        lock.withLock { begunIds }
    }
    var endedTaskIds: [UIBackgroundTaskIdentifier] {
        lock.withLock { endedIds }
    }

    func begin(name: String, onExpiration: @escaping () -> Void) -> UIBackgroundTaskIdentifier {
        lock.withLock {
            let taskId = UIBackgroundTaskIdentifier(rawValue: begunIds.count + 1)
            begunIds.append(taskId)
            expirationHandlers[taskId] = onExpiration
            return taskId
        }
    }

    func end(_ taskId: UIBackgroundTaskIdentifier) {
        lock.withLock { endedIds.append(taskId) }
    }

    func expire(_ taskId: UIBackgroundTaskIdentifier) {
        let handler = lock.withLock { expirationHandlers[taskId] }
        handler?()
    }
}
