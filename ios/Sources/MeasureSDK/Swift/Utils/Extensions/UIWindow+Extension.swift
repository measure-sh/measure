//
//  UIWindow+Extension.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 30/09/24.
//

import UIKit

extension UIWindow {
    /// Returns the key window of the foreground active scene, then the key window of any connected scene,
    /// then the first window when nothing is key yet.
    static func currentWindow() -> UIWindow? {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        return scenes.first { $0.activationState == .foregroundActive }?.keyWindow
            ?? scenes.lazy.compactMap { $0.keyWindow }.first
            ?? scenes.lazy.flatMap { $0.windows }.first
    }
}
