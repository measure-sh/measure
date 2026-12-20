//
//  SerialTaskQueue.swift
//  Measure
//
//  Created by Adwin Ross on 16/12/26.
//

import Foundation

/// Runs async operations one at a time, in the order they were submitted.
final class SerialTaskQueue {
    private let priority: TaskPriority
    private let lock = NSLock()
    private var lastTask: Task<Void, Never>?

    init(priority: TaskPriority = .background) {
        self.priority = priority
    }

    /// Cancelling the returned task does not affect other operations. A task cancelled before its turn
    /// still runs, so the operation must check for cancellation.
    @discardableResult
    func submit(_ operation: @escaping () async -> Void) -> Task<Void, Never> {
        lock.lock()
        defer { lock.unlock() }

        let previousTask = lastTask
        let task = Task.detached(priority: priority) {
            await previousTask?.value
            await operation()
        }
        lastTask = task
        return task
    }
}
