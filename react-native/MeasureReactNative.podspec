require 'json'

package = JSON.parse(File.read(File.join(__dir__, 'package.json')))
measure_ios_sdk = package['measureIosSdk'] || {}

Pod::Spec.new do |s|
    s.name             = "MeasureReactNative"
    s.version          = package['version']
    s.summary          = "A native bridge for the Measure React Native SDK"
    s.description      = "This pod provides a native bridge for integrating the Measure React Native SDK into iOS applications, allowing developers to utilize Measure's features seamlessly."
    s.homepage         = "https://github.com/measure-sh/measure.git"
    s.license          = { :type => "Apache-2.0", :file => "LICENSE" }
    s.author           = "measure.sh"
    s.source           = { :path => "." }
    s.platform     = :ios, "13.0"
    s.swift_version = "5.0"
    s.static_framework = true
    s.source_files = "ios/Swift/**/*.swift", "ios/ObjC/**/*.{h,m}", "ios/MeasureHeaders/*.h"
    s.dependency "React-Core"
    s.header_dir = "measure-sh"
    s.module_name = "MeasureReactNative"

    unless defined?(spm_dependency)
      raise "MeasureReactNative requires React Native 0.75 or later, which adds Swift Package Manager support to CocoaPods"
    end

    spm_dependency(s,
      url: measure_ios_sdk['spmUrl'],
      requirement: { kind: 'revision', revision: measure_ios_sdk['revision'] },
      products: ['Measure']
    )
  end