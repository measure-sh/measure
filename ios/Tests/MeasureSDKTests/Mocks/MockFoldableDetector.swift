//
//  MockFoldableDetector.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 24/11/26.
//

import Foundation
@testable import Measure

final class MockFoldableDetector: FoldableDetector {
    var isFoldable = false
    private(set) var startCount = 0

    func start() {
        startCount += 1
    }
}
