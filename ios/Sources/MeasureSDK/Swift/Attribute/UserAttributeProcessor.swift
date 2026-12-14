//
//  UserAttributeProcessor.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 03/09/24.
//

import Foundation

/// Maintains the state for the user ID attribute. The user ID is set by the SDK user and can change during the session.
/// This class returns the latest user ID set by the user.
final class UserAttributeProcessor: AttributeProcessor {
    private let measureDispatchQueue: MeasureDispatchQueue
    private let userDefaultStorage: UserDefaultStorage
    private let lock = NSLock()
    private var userId: String?
    private var loadedFromDisk = false

    init(userDefaultStorage: UserDefaultStorage, measureDispatchQueue: MeasureDispatchQueue) {
        self.userDefaultStorage = userDefaultStorage
        self.measureDispatchQueue = measureDispatchQueue
    }

    func appendAttributes(_ attributes: Attributes) {
        attributes.userId = getUserId()
    }

    func setUserId(_ userId: String) {
        lock.lock()
        defer { lock.unlock() }
        updateUserId(userId)
    }

    func getUserId() -> String? {
        lock.lock()
        defer { lock.unlock() }
        loadFromDiskIfNeeded()
        return userId
    }

    func clearUserId() {
        lock.lock()
        defer { lock.unlock() }
        updateUserId(nil)
    }

    private func updateUserId(_ userId: String?) {
        self.userId = userId
        loadedFromDisk = true
        measureDispatchQueue.submit {
            self.userDefaultStorage.setUserId(userId)
        }
    }

    private func loadFromDiskIfNeeded() {
        guard !loadedFromDisk else { return }
        loadedFromDisk = true

        let storedUserId = userDefaultStorage.getUserId()
        if let storedUserId, storedUserId.count > ValidationLimits.userId {
            updateUserId(nil)
        } else {
            userId = storedUserId
        }
    }
}
