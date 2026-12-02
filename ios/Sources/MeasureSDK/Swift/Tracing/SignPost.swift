//
//  SignPost.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 07/09/24.
//

import Foundation
import os

struct SignPost {
    private static let signposter = OSSignposter(subsystem: Bundle.main.bundleIdentifier ?? "com.measure.MeasureSDK", category: "Measure")

    static func trace<T>(
        subcategory: StaticString,
        label: @autoclosure () -> String,
        block: () -> T
    ) -> T {
        let label = label()
        return signposter.withIntervalSignpost(subcategory, id: signposter.makeSignpostID(), "\(label, privacy: .public)", around: block)
    }
}
