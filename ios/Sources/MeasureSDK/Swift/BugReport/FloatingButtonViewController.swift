//
//  FloatingButtonViewController.swift
//  Measure
//
//  Created by Adwin Ross on 04/05/25.
//

import UIKit

protocol FloatingButtonViewControllerDelegate: AnyObject {
    func floatingButtonViewControllerDismissed(_ attachments: [MsrAttachment])
}

final class FloatingButtonViewController: UIViewController {
    private enum Corner: CaseIterable {
        case topLeft, topRight, bottomLeft, bottomRight
    }

    private let button = UIButton(type: .custom)
    private let badgeLabel = UILabel()
    private let screenshotGenerator: ScreenshotGenerator
    private let cancelButton = UIButton(type: .system)
    private let bugReportConfig: BugReportConfig
    private let buttonSize: CGFloat = 50
    private let buttonPadding: CGFloat = 16
    private var buttonCorner: Corner = .bottomRight
    private var attachments = [MsrAttachment]()
    private let configProvider: ConfigProvider
    private let systemFileManager: SystemFileManager
    weak var delegate: FloatingButtonViewControllerDelegate?
    private var lastKnownBounds: CGRect = .zero

    override func loadView() {
        let view = FloatingButtonContainerView(cancelButton: cancelButton, floatingButton: button)
        // Follow the window's size, e.g. when a foldable is opened or closed.
        view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        self.view = view
    }

    init(screenshotGenerator: ScreenshotGenerator,
         bugReportConfig: BugReportConfig,
         attachments: [MsrAttachment],
         configProvider: ConfigProvider,
         systemFileManager: SystemFileManager) {
        self.screenshotGenerator = screenshotGenerator
        self.bugReportConfig = bugReportConfig
        self.attachments = attachments
        self.configProvider = configProvider
        self.systemFileManager = systemFileManager

        button.setImage(UIImage(systemName: "camera.fill"), for: .normal)
        button.tintColor = bugReportConfig.colors.floatingButtonIcon
        button.backgroundColor = bugReportConfig.colors.floatingButtonBackground
        button.layer.cornerRadius = 25
        button.layer.shadowColor = UIColor.black.cgColor
        button.layer.shadowRadius = 3
        button.layer.shadowOpacity = 0.8
        button.layer.shadowOffset = .zero

        // Positioned in the bottom right corner in viewDidLayoutSubviews.
        button.frame.size = CGSize(width: buttonSize, height: buttonSize)

        // Setup badge label
        badgeLabel.backgroundColor = bugReportConfig.colors.badgeColor
        badgeLabel.textColor = bugReportConfig.colors.badgeTextColor
        badgeLabel.font = UIFont.systemFont(ofSize: 14, weight: .bold)
        badgeLabel.textAlignment = .center
        badgeLabel.layer.cornerRadius = 12
        badgeLabel.clipsToBounds = true
        badgeLabel.isHidden = true
        button.addSubview(badgeLabel)

        super.init(nibName: nil, bundle: nil)

        setupView()
        updateBadge()
    }

    func addAttachment(_ attachment: MsrAttachment) {
        if attachments.count < configProvider.maxAttachmentsInBugReport {
            self.attachments.append(attachment)
            updateBadge()
            if self.attachments.count == configProvider.maxAttachmentsInBugReport {
                dismiss()
            }
        } else {
            dismiss()
        }
    }

    func dismiss() {
        if let delegate = delegate {
            delegate.floatingButtonViewControllerDismissed(attachments)
            self.view.removeFromSuperview()
            self.removeFromParent()
        }
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    private func setupView() {
        view.backgroundColor = .clear
        view.isUserInteractionEnabled = true

        // Setup cancel butto
        cancelButton.setTitle(bugReportConfig.text.exitScreenshotMode, for: .normal)
        cancelButton.setTitleColor(bugReportConfig.colors.floatingExitButtonText, for: .normal)
        cancelButton.backgroundColor = bugReportConfig.colors.floatingButtonBackground
        cancelButton.addTarget(self, action: #selector(cancelButtonTapped), for: .touchUpInside)

        // Add subviews
        view.addSubview(cancelButton)
        view.addSubview(button)

        cancelButton.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            cancelButton.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            cancelButton.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            cancelButton.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor, constant: bugReportConfig.dimensions.topPadding),
            cancelButton.heightAnchor.constraint(equalToConstant: 24)
        ])

        // Add gesture recognizers
        let panGesture = UIPanGestureRecognizer(target: self, action: #selector(handlePan(_:)))
        button.addGestureRecognizer(panGesture)

        let tapGesture = UITapGestureRecognizer(target: self, action: #selector(handleTap(_:)))
        button.addGestureRecognizer(tapGesture)
    }

    @objc private func cancelButtonTapped() {
        dismiss()
    }

    @objc private func handlePan(_ gesture: UIPanGestureRecognizer) {
        let translation = gesture.translation(in: view)
        button.center = CGPoint(x: button.center.x + translation.x, y: button.center.y + translation.y)
        gesture.setTranslation(.zero, in: view)

        if gesture.state == .ended {
            snapToEdge()
        }
    }

    @objc private func handleTap(_ gesture: UITapGestureRecognizer) {
        screenshotGenerator.generate(window: view.window!, name: screenshotName, storageType: .data, sync: false, onRedactedImage: nil) { [weak self] attachment in
            guard let self = self, let attachment = attachment else { return }
            self.animateScreenshotToButton(attachment)
        }
    }

    private func animateScreenshotToButton(_ attachment: MsrAttachment) {
        var imageData = attachment.bytes
        if imageData == nil, let path = attachment.path {
            imageData = systemFileManager.retrieveFile(atPath: path)
        }
        guard let window = view.window, let imageData = imageData, let screenshot = UIImage(data: imageData) else { return }
        let startFrame = CGRect(x: 0, y: 0 - 80, width: window.bounds.width, height: window.bounds.height)
        let imageView = UIImageView(image: screenshot)
        imageView.frame = startFrame
        imageView.layer.cornerRadius = 12
        imageView.clipsToBounds = true
        imageView.contentMode = .scaleAspectFill
        window.addSubview(imageView)

        // Get the button's frame in window coordinates
        let buttonFrameInWindow = button.superview?.convert(button.frame, to: window) ?? .zero
        let targetCenter = CGPoint(x: buttonFrameInWindow.midX, y: buttonFrameInWindow.midY)

        UIView.animate(withDuration: 0.4, delay: 0, options: [.curveEaseIn], animations: {
            imageView.center = targetCenter
            imageView.transform = CGAffineTransform(scaleX: 0.1, y: 0.1)
            imageView.alpha = 0.2
        }, completion: { _ in
            imageView.removeFromSuperview()
            self.addAttachment(attachment)
        })
    }

    private func snapToEdge() {
        let origin = button.frame.origin
        buttonCorner = Corner.allCases.min { first, second in
            distance(origin, buttonOrigin(for: first)) < distance(origin, buttonOrigin(for: second))
        } ?? buttonCorner

        UIView.animate(withDuration: 0.3) {
            self.button.frame.origin = self.buttonOrigin(for: self.buttonCorner)
        }
    }

    private func buttonOrigin(for corner: Corner) -> CGPoint {
        let area = view.bounds.inset(by: view.safeAreaInsets).insetBy(dx: buttonPadding, dy: buttonPadding)
        switch corner {
        case .topLeft:
            return CGPoint(x: area.minX, y: area.minY)
        case .topRight:
            return CGPoint(x: area.maxX - buttonSize, y: area.minY)
        case .bottomLeft:
            return CGPoint(x: area.minX, y: area.maxY - buttonSize)
        case .bottomRight:
            return CGPoint(x: area.maxX - buttonSize, y: area.maxY - buttonSize)
        }
    }

    private func distance(_ first: CGPoint, _ second: CGPoint) -> CGFloat {
        hypot(first.x - second.x, first.y - second.y)
    }

    private func updateBadge() {
        badgeLabel.isHidden = attachments.isEmpty
        badgeLabel.text = "\(attachments.count)"
        let badgeSize: CGFloat = 24
        badgeLabel.frame = CGRect(
            x: button.bounds.width - badgeSize * 0.6,
            y: -badgeSize * 0.3,
            width: badgeSize,
            height: badgeSize
        )
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        // Keep the button in its corner when the view is resized, e.g. on rotation or when a foldable is opened.
        guard view.bounds != lastKnownBounds else { return }
        lastKnownBounds = view.bounds
        button.frame.origin = buttonOrigin(for: buttonCorner)
    }

    override func viewSafeAreaInsetsDidChange() {
        super.viewSafeAreaInsetsDidChange()
        lastKnownBounds = .zero
        view.setNeedsLayout()
    }
}

private class FloatingButtonContainerView: UIView {
    private weak var cancelButton: UIButton?
    private weak var floatingButton: UIButton?

    init(cancelButton: UIButton, floatingButton: UIButton) {
        self.cancelButton = cancelButton
        self.floatingButton = floatingButton
        super.init(frame: .zero)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func point(inside point: CGPoint, with event: UIEvent?) -> Bool {
        return (cancelButton?.frame.contains(point) ?? false) ||
               (floatingButton?.frame.contains(point) ?? false)
    }
}
