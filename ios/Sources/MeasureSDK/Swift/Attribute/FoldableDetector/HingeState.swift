//
//  HingeState.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 22/12/26.
//

import UIKit

/// The state of the device hinge.
enum HingeState: Equatable {
    case none
    case unknown
    case closed
    case partiallyOpen
    case fullyOpen
    case other

    var confirmsHinge: Bool {
        switch self {
        case .closed, .partiallyOpen, .fullyOpen:
            return true
        case .none, .unknown, .other:
            return false
        }
    }
}

#if canImport(SwiftUI, _version: 8.0.85)
@available(iOS 27.1, *)
extension HingeState {
    init(_ hinge: UIHinge?) {
        guard let hinge else {
            self = .none
            return
        }
        switch hinge.status {
        case .unknown: self = .unknown
        case .closed: self = .closed
        case .partiallyOpen: self = .partiallyOpen
        case .fullyOpen: self = .fullyOpen
        @unknown default: self = .other
        }
    }
}
#endif
