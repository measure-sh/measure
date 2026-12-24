//
//  MockHingeSource.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 24/11/26.
//

import UIKit
@testable import Measure

final class MockHingeSource: HingeSource {
    var isSupported = true
    private(set) var attachedViews: [UIView] = []
    private var onUpdate: ((HingeState) -> Void)?

    var isAttached: Bool {
        onUpdate != nil
    }

    var attachedView: UIView? {
        isAttached ? attachedViews.last : nil
    }

    func attach(to view: UIView, onUpdate: @escaping (HingeState) -> Void) {
        attachedViews.append(view)
        self.onUpdate = onUpdate
    }

    func detach() {
        onUpdate = nil
    }

    func send(_ state: HingeState) {
        onUpdate?(state)
    }
}
