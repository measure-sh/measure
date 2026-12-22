//
//  HingeSource.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 22/12/26.
//

import UIKit

/// Observes the hinge of a view's hierarchy.
protocol HingeSource: AnyObject {
    var isSupported: Bool { get }
    func attach(to view: UIView, onUpdate: @escaping (HingeState) -> Void)
    func detach()
}

/// A `HingeSource` backed by `UIHingeInteraction`.
final class BaseHingeSource: HingeSource {
    private var interaction: UIInteraction?

    var isSupported: Bool {
        #if canImport(SwiftUI, _version: 8.0.85)
        if #available(iOS 27.1, *) {
            return true
        }
        #endif
        return false
    }

    func attach(to view: UIView, onUpdate: @escaping (HingeState) -> Void) {
        detach()
        #if canImport(SwiftUI, _version: 8.0.85)
        if #available(iOS 27.1, *) {
            let interaction = UIHingeInteraction { _, update in
                onUpdate(HingeState(update.hinge))
            }
            self.interaction = interaction
            view.addInteraction(interaction)
        }
        #endif
    }

    func detach() {
        if let interaction {
            interaction.view?.removeInteraction(interaction)
        }
        interaction = nil
    }
}
