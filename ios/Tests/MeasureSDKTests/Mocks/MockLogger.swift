//
//  MockLogger.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 02/09/24.
//

import Foundation
@testable import Measure

final class MockLogger: Logger {
    var enabled: Bool = true
    private let lock = NSLock()
    private var recordedLogs = [String]()
    var logs: [String] {
        get { lock.withLock { recordedLogs } }
        set { lock.withLock { recordedLogs = newValue } }
    }
    var onLog: ((LogLevel, String, (any Error)?, Encodable?) -> Void)?
    var onInternalLog: ((LogLevel, String, (any Error)?, Encodable?) -> Void)?
    var logCallback: ((LogLevel, String, (any Error)?) -> Void)?

    func log(level: LogLevel, message: String, error: (any Error)?, data: Encodable?) {
        onLog?(level, message, error, data)
        print("---------------------------------------------------------------------------")
        print("Log: level \(level) message \(message) error \(String(describing: error)) data \(data ?? "nil")")
        lock.withLock { recordedLogs.append(message) }
    }

    func internalLog(level: LogLevel, message: String, error: (any Error)?, data: Encodable?) {
        onInternalLog?(level, message, error, data)
        print("---------------------------------------------------------------------------")
        print("InternalLog: level \(level) message \(message) error \(String(describing: error)) data \(data ?? "")")
        lock.withLock { recordedLogs.append(message) }
    }

    func setLogCallback(_ callback: ((LogLevel, String, (any Error)?) -> Void)?) {
        logCallback = callback
    }
}
