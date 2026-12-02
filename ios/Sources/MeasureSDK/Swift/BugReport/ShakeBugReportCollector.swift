//
//  ShakeBugReportCollector.swift
//  Measure
//
//  Created by Adwin Ross on 09/05/25.
//

import Foundation
import UIKit

final class ShakeBugReportCollector: ShakeDetectorListener {
    private let shakeDetector: ShakeDetector
    private var shakeHandler: (() -> Void)?
    private var isEnabled = false

    init(shakeDetector: ShakeDetector) {
        self.shakeDetector = shakeDetector
    }

    func setShakeHandler(_ handler: (() -> Void)?) {
        shakeHandler = handler
        updateDetector()
    }

    func enable() {
        isEnabled = true
        updateDetector()
    }

    func disable() {
        isEnabled = false
        updateDetector()
    }

    func onShake() {
        shakeHandler?()
    }

    private func updateDetector() {
        if isEnabled && shakeHandler != nil {
            shakeDetector.setShakeListener(self)
            _ = shakeDetector.start()
        } else {
            shakeDetector.setShakeListener(nil)
            shakeDetector.stop()
        }
    }
}
