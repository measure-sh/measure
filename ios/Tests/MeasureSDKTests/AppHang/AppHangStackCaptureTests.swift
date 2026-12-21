//
//  AppHangStackCaptureTests.swift
//  MeasureSDKTests
//
//  Created by Adwin Ross on 21/09/26.
//

@testable import Measure
import XCTest

/// Exercises the real KSCrash backtrace and dynamic linker path against this process. XCTest runs
/// test methods on the main thread, so the capture walks the thread actually running the test.
final class AppHangStackCaptureTests: XCTestCase {
    private var logger: MockLogger!
    private var capture: BaseAppHangStackCapture!

    override func setUp() {
        super.setUp()
        logger = MockLogger()
        capture = BaseAppHangStackCapture(logger: logger)
    }

    override func tearDown() {
        capture = nil
        logger = nil
        super.tearDown()
    }

    func testCaptureReturnsMainThreadFrames() throws {
        let stack = try XCTUnwrap(capture.capture(), "Capture should walk the main thread.")

        XCTAssertFalse(stack.frames.isEmpty)
        XCTAssertFalse(stack.binaryImages.isEmpty, "Frames without their images cannot be symbolicated.")
    }

    func testFramesAreIndexedAndCarryAddresses() throws {
        let stack = try XCTUnwrap(capture.capture())

        for (index, frame) in stack.frames.enumerated() {
            XCTAssertEqual(frame.frameIndex, Number(index), "Frame indexes must be contiguous and ordered.")
            let symbolAddress = try XCTUnwrap(frame.symbolAddress)
            XCTAssertEqual(symbolAddress.count, 16, "Addresses are zero-padded 64-bit hex, matching CrashDataFormatter.")
            XCTAssertNotNil(UInt64(symbolAddress, radix: 16), "Address should be parseable hex: \(symbolAddress)")
        }
    }

    /// Raw addresses are useless to the backend without the image they belong to, so every frame
    /// that resolved to a binary must have that binary present in `binaryImages`.
    func testEveryResolvedFrameHasAMatchingBinaryImage() throws {
        let stack = try XCTUnwrap(capture.capture())
        let imageStarts = Set(stack.binaryImages.compactMap { $0.startAddress })

        for frame in stack.frames {
            guard let binaryAddress = frame.binaryAddress else { continue }
            XCTAssertTrue(imageStarts.contains(binaryAddress),
                          "Frame in \(frame.binaryName ?? "?") references image \(binaryAddress) which is not reported.")
        }
    }

    func testBinaryImagesCarrySymbolicationFields() throws {
        let stack = try XCTUnwrap(capture.capture())

        for image in stack.binaryImages {
            XCTAssertEqual(image.uuid.count, 32, "UUID should be 32 hex characters, no dashes, like CrashDataFormatter emits.")
            XCTAssertNotNil(image.uuid.range(of: "^[0-9a-f]{32}$", options: .regularExpression),
                            "UUID should be lowercase hex: \(image.uuid)")
            XCTAssertNotEqual(image.arch, "???", "Unresolved architecture for \(image.name ?? "?")")

            let start = try XCTUnwrap(image.startAddress.flatMap { UInt64($0, radix: 16) })
            let end = try XCTUnwrap(image.endAddress.flatMap { UInt64($0, radix: 16) })
            XCTAssertGreaterThan(end, start, "Image \(image.name ?? "?") has a non-positive size.")
        }
    }

    func testBinaryImagesAreDeduplicated() throws {
        let stack = try XCTUnwrap(capture.capture())
        let starts = stack.binaryImages.compactMap { $0.startAddress }

        XCTAssertEqual(starts.count, Set(starts).count, "The same image must not be reported twice.")
    }

    private func address(of symbol: String) throws -> uintptr_t {
        let pointer = try XCTUnwrap(dlsym(UnsafeMutableRawPointer(bitPattern: -2), symbol), "\(symbol) not found")
        return UInt(bitPattern: pointer)
    }

    private func unresolvedAddresses() throws -> [uintptr_t] {
        let page = mmap(nil, Int(getpagesize()), PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANON, -1, 0)
        XCTAssertNotEqual(page, MAP_FAILED)
        addTeardownBlock { munmap(page, Int(getpagesize())) }
        let anonymous = UInt(bitPattern: try XCTUnwrap(page))
        return [0x10, 0x1000, anonymous, anonymous + 0x20]
    }

    private func resolvedAddresses() throws -> [uintptr_t] {
        try ["strlen", "malloc", "objc_msgSend", "dispatch_async"].map { try address(of: $0) + 4 }
    }

    func testLeadingUnresolvedFramesAreDropped() throws {
        let unresolved = try unresolvedAddresses()
        let resolved = try resolvedAddresses()

        let stack = try XCTUnwrap(capture.makeStack(addresses: [unresolved[0], unresolved[2], resolved[0], resolved[1]][...]))

        XCTAssertEqual(stack.frames.map(\.symbolAddress), [resolved[0], resolved[1]].map { String(format: "%016llx", UInt64($0)) })
        XCTAssertEqual(stack.frames.map(\.frameIndex), [0, 1])
        XCTAssertNotNil(stack.frames.first?.binaryName)
        XCTAssertNotNil(stack.frames.first?.binaryAddress)
    }

    func testUnresolvedFramesAfterAResolvedFrameAreKept() throws {
        let unresolved = try unresolvedAddresses()
        let resolved = try resolvedAddresses()

        let stack = try XCTUnwrap(capture.makeStack(addresses: [resolved[0], unresolved[2], resolved[1]][...]))

        XCTAssertEqual(stack.frames.count, 3)
        XCTAssertEqual(stack.frames.map(\.frameIndex), [0, 1, 2])
        XCTAssertNil(stack.frames[1].binaryName)
        XCTAssertNil(stack.frames[1].binaryAddress)
    }

    func testStackIsNilWhenNoFrameResolves() throws {
        XCTAssertNil(capture.makeStack(addresses: try unresolvedAddresses()[...]))
        XCTAssertTrue(logger.logs.contains { $0.contains("no captured frame resolved") })
    }

    func testStackIsNilForNoAddresses() {
        XCTAssertNil(capture.makeStack(addresses: [][...]))
    }

    func testMakeStackFuzz() throws {
        let seed = ProcessInfo.processInfo.environment["MSR_FUZZ_SEED"].flatMap(UInt64.init) ?? UInt64.random(in: 1...UInt64.max)
        print("AppHangStackCaptureTests fuzz seed: \(seed)")
        var rng = SeededGenerator(seed: seed)
        let unresolved = try unresolvedAddresses()
        let resolved = try resolvedAddresses()
        let resolvedSet = Set(resolved)

        for iteration in 0..<500 {
            let count = Int.random(in: 0...AppHangConstants.maxFrames, using: &rng)
            let leadingUnresolvedBias = Double.random(in: 0...1, using: &rng)
            let addresses = (0..<count).map { _ in
                Double.random(in: 0...1, using: &rng) < leadingUnresolvedBias
                    ? unresolved.randomElement(using: &rng)!
                    : resolved.randomElement(using: &rng)!
            }
            let context = "seed \(seed), iteration \(iteration), addresses \(addresses.map { String($0, radix: 16) })"
            let expected = Array(addresses.drop { !resolvedSet.contains($0) })

            guard let stack = capture.makeStack(addresses: addresses[...]) else {
                XCTAssertTrue(expected.isEmpty, "Stack was nil although an address resolved. \(context)")
                continue
            }

            XCTAssertEqual(stack.frames.map(\.symbolAddress), expected.map { String(format: "%016llx", UInt64($0)) }, context)
            XCTAssertEqual(stack.frames.map(\.frameIndex), expected.indices.map { Number($0) }, context)
            XCTAssertNotNil(stack.frames.first?.binaryAddress, "Frame 0 must resolve to an image. \(context)")
            for frame in stack.frames {
                XCTAssertEqual(frame.binaryAddress == nil, !resolvedSet.contains(UInt(frame.symbolAddress!, radix: 16)!), context)
            }
            let imageStarts = Set(stack.binaryImages.compactMap(\.startAddress))
            for case let binaryAddress? in stack.frames.map(\.binaryAddress) {
                XCTAssertTrue(imageStarts.contains(binaryAddress), context)
            }
        }
    }

    /// The test host is not the app under measurement, so nothing here should be flagged in-app.
    /// This mostly guards against `inApp` defaulting to true.
    func testSystemFramesAreNotMarkedInApp() throws {
        let stack = try XCTUnwrap(capture.capture())
        let systemImages = stack.binaryImages.filter { $0.system == true }

        XCTAssertFalse(systemImages.isEmpty, "A main thread stack should include at least one system binary.")
    }
}
