//
//  DeviceAttributeProcessor.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 03/09/24.
//

import MachO
import Foundation
import UIKit

/// Generates the device attributes such as device name, model, manufacturer, and more. These attributes are expected to be constant during the session and are computed once.
final class DeviceAttributeProcessor: BaseComputeOnceAttributeProcessor {
    private let sysCtl: SysCtl
    private let foldableDetector: FoldableDetector
    private var isComputed = false
    private var deviceName: String?
    private var deviceModel: String?
    private var deviceManufacturer: String?
    private var deviceType: DeviceType?
    private var deviceIsPhysical: Bool?
    private var deviceDensityDpi: Number?
    private var deviceWidthPx: Number?
    private var deviceHeightPx: Number?
    private var deviceDensity: Number?
    private var deviceTotalMemory: UnsignedNumber?
    private var deviceLocale: String?
    private var osName: String?
    private var osVersion: String?
    private var deviceCpuArch: String?

    init(sysCtl: SysCtl, foldableDetector: FoldableDetector) {
        self.sysCtl = sysCtl
        self.foldableDetector = foldableDetector
    }

    override func updateAttribute(_ attribute: Attributes) {
        attribute.deviceName = deviceName
        attribute.deviceModel = deviceModel
        attribute.deviceManufacturer = deviceManufacturer
        attribute.deviceType = deviceType
        attribute.deviceIsFoldable = foldableDetector.isFoldable
        attribute.deviceIsPhysical = deviceIsPhysical
        attribute.deviceDensityDpi = deviceDensityDpi
        attribute.deviceWidthPx = deviceWidthPx
        attribute.deviceHeightPx = deviceHeightPx
        attribute.deviceDensity = deviceDensity
        attribute.deviceTotalMemory = deviceTotalMemory
        attribute.deviceLocale = deviceLocale
        attribute.osName = osName
        attribute.osVersion = osVersion
        attribute.deviceCpuArch = deviceCpuArch
    }

    override func computeAttributes() {
        deviceName = UIDevice.current.name
        deviceModel = UIDevice.modelName
        deviceManufacturer = AttributeConstants.deviceManufacturer
        deviceType = UIDevice.current.userInterfaceIdiom == .phone ? .phone : .tablet
        #if targetEnvironment(simulator)
        deviceIsPhysical = false
        #else
        deviceIsPhysical = true
        #endif
        deviceDensityDpi = Number(UIScreen.main.scale * 160)
        deviceWidthPx = Number(UIScreen.main.bounds.width * UIScreen.main.scale)
        deviceHeightPx = Number(UIScreen.main.bounds.height * UIScreen.main.scale)
        deviceDensity = Number(UIScreen.main.scale)
        deviceTotalMemory = sysCtl.getMaximumAvailableRam()
        deviceLocale = Locale.current.identifier
        osName = UIDevice.current.systemName.lowercased()
        osVersion = UIDevice.current.systemVersion
        deviceCpuArch = getCPUArchitecture()
    }

    func getCPUArchitecture() -> String {
        if let archInfo = NXGetLocalArchInfo() {
            return String(cString: archInfo.pointee.name)
        }
        return AttributeConstants.unknown
    }
}
