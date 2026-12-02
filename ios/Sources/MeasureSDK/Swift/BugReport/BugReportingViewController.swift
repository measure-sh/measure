//
//  BugReportingViewController.swift
//  Measure
//
//  Created by Adwin Ross on 05/05/25.
//

import PhotosUI
import UIKit

protocol BugReportingViewControllerDelegate: AnyObject {
    func bugReportingViewControllerDidDismiss(_ description: String?, attachments: [MsrAttachment]?)
    func bugReportingViewControllerDidRequestScreenshot(_ description: String?, attachments: [MsrAttachment])
}

class BugReportingViewController: UIViewController {
    weak var delegate: BugReportingViewControllerDelegate?
    private let navBar = UIView()
    private let cancelButton = UIButton(type: .system)
    private let titleLabel = UILabel()
    private let sendButton = UIButton(type: .system)
    private let textView = UITextView()
    private let placeholderLabel = UILabel()
    private let configProvider: ConfigProvider
    private let bugReportConfig: BugReportConfig
    private let idProvider: IdProvider
    private let systemFileManager: SystemFileManager

    private let imagesCollectionView: UICollectionView = {
        let layout = UICollectionViewFlowLayout()
        layout.scrollDirection = .horizontal
        layout.minimumLineSpacing = 12
        let collectionView = UICollectionView(frame: .zero, collectionViewLayout: layout)
        collectionView.backgroundColor = .clear
        collectionView.showsHorizontalScrollIndicator = false
        return collectionView
    }()
    private let maxAttachmentsLabel = UILabel()
    private var attachments: [MsrAttachment]

    private var previewImages: [String: UIImage] = [:]

    private static let cellSize = CGSize(width: 100, height: 140)
    private static let thumbnailScale: CGFloat = 0.8

    private let screenshotButton = UIButton(type: .system)
    private let galleryButton = UIButton(type: .system)

    private var screenshotButtonBottomConstraint: NSLayoutConstraint?
    private var galleryButtonBottomConstraint: NSLayoutConstraint?
    private var textViewHeightConstraint: NSLayoutConstraint?
    private var screenshotButtonToCollectionConstraint: NSLayoutConstraint?
    private var galleryButtonTopToCollectionConstraint: NSLayoutConstraint?
    private var screenshotButtonTopToLabelConstraint: NSLayoutConstraint?
    private var galleryButtonTopToLabelConstraint: NSLayoutConstraint?

    init(description: String?,
         attachments: [MsrAttachment] = [],
         configProvider: ConfigProvider,
         bugReportConfig: BugReportConfig,
         idProvider: IdProvider,
         systemFileManager: SystemFileManager) {
        self.textView.text = description
        placeholderLabel.isHidden = !textView.text.isEmpty
        self.attachments = attachments
        self.configProvider = configProvider
        self.bugReportConfig = bugReportConfig
        self.idProvider = idProvider
        self.systemFileManager = systemFileManager
        super.init(nibName: nil, bundle: nil)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = bugReportConfig.colors.background

        setupNavBar()
        setupTextView()
        setupImagesCollectionView()
        setupMaxAttachmentsLabel()
        setupActionButtons()
        setupConstraints()

        imagesCollectionView.reloadData()
        updateConstraints(for: view.bounds.size)
    }

    private func setupNavBar() {
        navBar.backgroundColor = bugReportConfig.colors.background
        navBar.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(navBar)

        // Cancel button with cross icon
        cancelButton.setImage(UIImage(systemName: "xmark"), for: .normal)
        cancelButton.setTitle(nil, for: .normal)
        cancelButton.tintColor = bugReportConfig.colors.text
        cancelButton.backgroundColor = bugReportConfig.colors.buttonBackground
        cancelButton.layer.cornerRadius = 16
        cancelButton.translatesAutoresizingMaskIntoConstraints = false
        cancelButton.addTarget(self, action: #selector(cancelTapped), for: .touchUpInside)
        navBar.addSubview(cancelButton)

        // Title
        titleLabel.text = bugReportConfig.text.reportBugTitle
        titleLabel.textColor = bugReportConfig.colors.text
        titleLabel.font = bugReportConfig.fonts.title
        titleLabel.translatesAutoresizingMaskIntoConstraints = false
        navBar.addSubview(titleLabel)

        // Send button
        sendButton.setTitle(bugReportConfig.text.sendButton, for: .normal)
        sendButton.titleLabel?.font = bugReportConfig.fonts.button
        sendButton.translatesAutoresizingMaskIntoConstraints = false
        sendButton.addTarget(self, action: #selector(sentTapped), for: .touchUpInside)
        sendButton.isEnabled = placeholderLabel.isHidden
        sendButton.setTitleColor(sendButton.isEnabled ? bugReportConfig.colors.text : bugReportConfig.colors.placeholder, for: .normal)
        navBar.addSubview(sendButton)
    }

    @objc private func cancelTapped() {
        self.dismiss(animated: true) {
            guard let delegate = self.delegate else { return }
            delegate.bugReportingViewControllerDidDismiss(nil, attachments: nil)
        }
    }

    @objc private func sentTapped() {
        guard !textView.text.isEmpty && !attachments.isEmpty else { return }
        self.dismiss(animated: true) { [weak self] in
            guard let self,
                  let delegate = self.delegate,
                  let text = self.textView.text,
                  !text.isEmpty,
                  !self.attachments.isEmpty else { return }
            delegate.bugReportingViewControllerDidDismiss(text, attachments: self.attachments)
        }
    }

    private func setupTextView() {
        textView.backgroundColor = .clear
        textView.textColor = bugReportConfig.colors.text
        textView.font = bugReportConfig.fonts.placeholder
        textView.delegate = self
        textView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(textView)

        placeholderLabel.text = bugReportConfig.text.descriptionPlaceholder
        placeholderLabel.textColor = bugReportConfig.colors.placeholder
        placeholderLabel.font = bugReportConfig.fonts.placeholder
        placeholderLabel.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(placeholderLabel)
    }

    private func setupImagesCollectionView() {
        imagesCollectionView.delegate = self
        imagesCollectionView.dataSource = self
        imagesCollectionView.register(BugReportImageCell.self, forCellWithReuseIdentifier: "ImageCell")
        imagesCollectionView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(imagesCollectionView)
    }

    private func setupMaxAttachmentsLabel() {
        maxAttachmentsLabel.text = "Max attachments added"
        maxAttachmentsLabel.textColor = bugReportConfig.colors.placeholder
        maxAttachmentsLabel.font = bugReportConfig.fonts.button
        maxAttachmentsLabel.textAlignment = .center
        maxAttachmentsLabel.translatesAutoresizingMaskIntoConstraints = false
        maxAttachmentsLabel.isHidden = attachments.count < configProvider.maxAttachmentsInBugReport
        view.addSubview(maxAttachmentsLabel)
    }

    private func setupActionButtons() {
        // Configure screenshot button
        let screenshotConfig = UIImage.SymbolConfiguration(pointSize: 14, weight: .medium)
        let screenshotImage = UIImage(systemName: "camera.fill", withConfiguration: screenshotConfig)
        screenshotButton.configuration = actionButtonConfiguration(title: bugReportConfig.text.screenshotButton,
                                                                   image: screenshotImage)
        screenshotButton.backgroundColor = bugReportConfig.colors.buttonBackground
        screenshotButton.layer.cornerRadius = 20
        screenshotButton.translatesAutoresizingMaskIntoConstraints = false
        screenshotButton.addTarget(self, action: #selector(screenshotButtonTapped), for: .touchUpInside)
        screenshotButton.isEnabled = attachments.count < configProvider.maxAttachmentsInBugReport
        view.addSubview(screenshotButton)

        // Configure gallery button
        let galleryConfig = UIImage.SymbolConfiguration(pointSize: 14, weight: .medium)
        let galleryImage = UIImage(systemName: "photo.fill", withConfiguration: galleryConfig)
        galleryButton.configuration = actionButtonConfiguration(title: bugReportConfig.text.galleryButton,
                                                                image: galleryImage)
        galleryButton.backgroundColor = bugReportConfig.colors.buttonBackground
        galleryButton.layer.cornerRadius = 20
        galleryButton.translatesAutoresizingMaskIntoConstraints = false
        galleryButton.addTarget(self, action: #selector(galleryButtonTapped), for: .touchUpInside)
        galleryButton.isEnabled = attachments.count < configProvider.maxAttachmentsInBugReport
        view.addSubview(galleryButton)
        updateActionButtonsState()
    }

    private func actionButtonConfiguration(title: String, image: UIImage?) -> UIButton.Configuration {
        var configuration = UIButton.Configuration.plain()
        configuration.title = title
        configuration.image = image
        configuration.imagePadding = 8
        configuration.baseForegroundColor = bugReportConfig.colors.text
        let font = bugReportConfig.fonts.button
        configuration.titleTextAttributesTransformer = UIConfigurationTextAttributesTransformer { attributes in
            var attributes = attributes
            attributes.font = font
            return attributes
        }
        return configuration
    }

    @objc private func screenshotButtonTapped() {
        // Dismiss and notify delegate
        self.dismiss(animated: true) { [weak self] in
            guard let self = self, let delegate = delegate else { return }
            delegate.bugReportingViewControllerDidRequestScreenshot(textView.text, attachments: self.attachments)
        }
    }

    private func setupConstraints() { // swiftlint:disable:this function_body_length
        let safeArea = view.safeAreaLayoutGuide

        NSLayoutConstraint.activate([
            // NavBar
            navBar.topAnchor.constraint(equalTo: safeArea.topAnchor),
            navBar.leadingAnchor.constraint(equalTo: safeArea.leadingAnchor),
            navBar.trailingAnchor.constraint(equalTo: safeArea.trailingAnchor),
            navBar.heightAnchor.constraint(equalToConstant: 56),

            cancelButton.leadingAnchor.constraint(equalTo: navBar.leadingAnchor, constant: 8),
            cancelButton.centerYAnchor.constraint(equalTo: navBar.centerYAnchor),
            cancelButton.widthAnchor.constraint(equalToConstant: 32),
            cancelButton.heightAnchor.constraint(equalToConstant: 32),

            titleLabel.centerXAnchor.constraint(equalTo: navBar.centerXAnchor),
            titleLabel.centerYAnchor.constraint(equalTo: navBar.centerYAnchor),

            sendButton.trailingAnchor.constraint(equalTo: navBar.trailingAnchor, constant: -12),
            sendButton.centerYAnchor.constraint(equalTo: navBar.centerYAnchor),

            // TextView
            textView.topAnchor.constraint(equalTo: navBar.bottomAnchor, constant: 8),
            textView.leadingAnchor.constraint(equalTo: safeArea.leadingAnchor, constant: 16),
            textView.trailingAnchor.constraint(equalTo: safeArea.trailingAnchor, constant: -16),

            placeholderLabel.leadingAnchor.constraint(equalTo: textView.leadingAnchor, constant: 5),
            placeholderLabel.topAnchor.constraint(equalTo: textView.topAnchor, constant: 8),

            // Images CollectionView
            imagesCollectionView.leadingAnchor.constraint(equalTo: safeArea.leadingAnchor, constant: 16),
            imagesCollectionView.topAnchor.constraint(equalTo: textView.bottomAnchor, constant: 16),
            imagesCollectionView.trailingAnchor.constraint(equalTo: safeArea.trailingAnchor, constant: -16),
            imagesCollectionView.heightAnchor.constraint(equalToConstant: 140),

            // Max Attachments Label
            maxAttachmentsLabel.leadingAnchor.constraint(equalTo: safeArea.leadingAnchor, constant: 16),
            maxAttachmentsLabel.trailingAnchor.constraint(equalTo: safeArea.trailingAnchor, constant: -16),
            maxAttachmentsLabel.topAnchor.constraint(equalTo: imagesCollectionView.bottomAnchor, constant: 4),
            maxAttachmentsLabel.heightAnchor.constraint(equalToConstant: 22),

            // Action buttons (horizontal constraints)
            screenshotButton.leadingAnchor.constraint(equalTo: safeArea.leadingAnchor, constant: 16),
            screenshotButton.heightAnchor.constraint(equalToConstant: 44),
            screenshotButton.trailingAnchor.constraint(equalTo: galleryButton.leadingAnchor, constant: -16),
            screenshotButton.widthAnchor.constraint(equalTo: galleryButton.widthAnchor, multiplier: 1.0),
            galleryButton.trailingAnchor.constraint(equalTo: safeArea.trailingAnchor, constant: -16),
            galleryButton.heightAnchor.constraint(equalToConstant: 44)
        ])

        screenshotButtonBottomConstraint = screenshotButton.bottomAnchor.constraint(equalTo: safeArea.bottomAnchor, constant: -8)
        galleryButtonBottomConstraint = galleryButton.bottomAnchor.constraint(equalTo: safeArea.bottomAnchor, constant: -8)
        textViewHeightConstraint = textView.heightAnchor.constraint(equalToConstant: 120)

        // Top constraints for buttons (to collection view and to label)
        screenshotButtonToCollectionConstraint = screenshotButton.topAnchor.constraint(equalTo: imagesCollectionView.bottomAnchor, constant: 12)
        galleryButtonTopToCollectionConstraint = galleryButton.topAnchor.constraint(equalTo: imagesCollectionView.bottomAnchor, constant: 12)
        screenshotButtonTopToLabelConstraint = screenshotButton.topAnchor.constraint(equalTo: maxAttachmentsLabel.bottomAnchor, constant: 8)
        galleryButtonTopToLabelConstraint = galleryButton.topAnchor.constraint(equalTo: maxAttachmentsLabel.bottomAnchor, constant: 8)

        if attachments.count < configProvider.maxAttachmentsInBugReport {
            screenshotButtonTopToLabelConstraint?.isActive = false
            galleryButtonTopToLabelConstraint?.isActive = false
            screenshotButtonToCollectionConstraint?.isActive = true
            galleryButtonTopToCollectionConstraint?.isActive = true
        } else {
            screenshotButtonToCollectionConstraint?.isActive = false
            galleryButtonTopToCollectionConstraint?.isActive = false
            screenshotButtonTopToLabelConstraint?.isActive = true
            galleryButtonTopToLabelConstraint?.isActive = true
        }
    }

    func addAttachment(_ attachment: MsrAttachment, previewImage: UIImage? = nil) {
        guard attachments.count < configProvider.maxAttachmentsInBugReport else { return }
        attachments.append(attachment)
        if let previewImage = previewImage {
            previewImages[attachment.id] = Self.thumbnail(from: previewImage)
        }
        imagesCollectionView.reloadData()
        updateActionButtonsState()
    }

    private static func thumbnail(from image: UIImage) -> UIImage {
        let box = CGSize(width: cellSize.width * thumbnailScale,
                         height: cellSize.height * thumbnailScale)
        let size = image.size
        guard size.width > 0, size.height > 0 else { return image }

        let ratio = min(box.width / size.width, box.height / size.height)
        guard ratio < 1 else { return image }

        let target = CGSize(width: (size.width * ratio).rounded(),
                            height: (size.height * ratio).rounded())
        let format = UIGraphicsImageRendererFormat.default()
        format.opaque = true
        return UIGraphicsImageRenderer(size: target, format: format).image { _ in
            image.draw(in: CGRect(origin: .zero, size: target))
        }
    }

    private func updateActionButtonsState() {
        let isEnabled = attachments.count < configProvider.maxAttachmentsInBugReport
        screenshotButton.isEnabled = isEnabled
        galleryButton.isEnabled = isEnabled

        let buttonColor = isEnabled ? bugReportConfig.colors.text : bugReportConfig.colors.placeholder
        screenshotButton.configuration?.baseForegroundColor = buttonColor
        galleryButton.configuration?.baseForegroundColor = buttonColor

        maxAttachmentsLabel.isHidden = isEnabled

        // Toggle constraints
        if maxAttachmentsLabel.isHidden {
            screenshotButtonTopToLabelConstraint?.isActive = false
            galleryButtonTopToLabelConstraint?.isActive = false
            screenshotButtonToCollectionConstraint?.isActive = true
            galleryButtonTopToCollectionConstraint?.isActive = true
        } else {
            screenshotButtonToCollectionConstraint?.isActive = false
            galleryButtonTopToCollectionConstraint?.isActive = false
            screenshotButtonTopToLabelConstraint?.isActive = true
            galleryButtonTopToLabelConstraint?.isActive = true
        }
}

    override func viewWillTransition(to size: CGSize, with coordinator: UIViewControllerTransitionCoordinator) {
        super.viewWillTransition(to: size, with: coordinator)
        coordinator.animate(alongsideTransition: { _ in
            self.updateConstraints(for: size)
        })
    }

    private func updateConstraints(for size: CGSize) {
        let isLandscape = size.height < size.width
        #if !targetEnvironment(macCatalyst)
        if UIDevice.current.userInterfaceIdiom == .phone {
            screenshotButtonBottomConstraint?.isActive = isLandscape
            galleryButtonBottomConstraint?.isActive = isLandscape
            textViewHeightConstraint?.constant = isLandscape ? 60 : 120
        }
        #endif
        textViewHeightConstraint?.isActive = true
    }
}

// MARK: - UITextViewDelegate
extension BugReportingViewController: UITextViewDelegate {
    func textViewDidChange(_ textView: UITextView) {
        let isTextAdded = !textView.text.isEmpty
        placeholderLabel.isHidden = isTextAdded
        sendButton.isEnabled = isTextAdded
        sendButton.setTitleColor(isTextAdded ? bugReportConfig.colors.text : bugReportConfig.colors.placeholder, for: .normal)
    }

    func textView(_ textView: UITextView, shouldChangeTextIn range: NSRange, replacementText string: String) -> Bool {
        let currentText = textView.text as NSString
        let newText = currentText.replacingCharacters(in: range, with: string)
        return newText.count <= configProvider.maxDescriptionLengthInBugReport
    }
}

// MARK: - UICollectionViewDataSource
extension BugReportingViewController: UICollectionViewDataSource {
    func collectionView(_ collectionView: UICollectionView, numberOfItemsInSection section: Int) -> Int {
        return attachments.count
    }

    func collectionView(_ collectionView: UICollectionView, cellForItemAt indexPath: IndexPath) -> UICollectionViewCell {
        guard let cell = collectionView.dequeueReusableCell(withReuseIdentifier: "ImageCell", for: indexPath) as? BugReportImageCell else {
            return UICollectionViewCell()
        }
        let attachment = attachments[indexPath.item]

        var image = previewImages[attachment.id]
        if image == nil {
            var imageData = attachment.bytes
            if imageData == nil, let path = attachment.path {
                imageData = systemFileManager.retrieveFile(atPath: path)
            }
            image = imageData.flatMap { UIImage(data: $0) }
        }

        if let image = image {
            cell.configure(with: image, colors: bugReportConfig.colors)
            cell.onDelete = { [weak self] in
                guard let self = self else { return }
                let removed = self.attachments[indexPath.item]
                if let path = removed.path {
                    self.systemFileManager.deleteFile(atPath: path)
                }
                self.previewImages.removeValue(forKey: removed.id)
                self.attachments.remove(at: indexPath.item)
                collectionView.reloadData()
                self.updateActionButtonsState()
            }
        }
        return cell
    }
}

// MARK: - UICollectionViewDelegateFlowLayout
extension BugReportingViewController: UICollectionViewDelegateFlowLayout {
    func collectionView(_ collectionView: UICollectionView, layout collectionViewLayout: UICollectionViewLayout, sizeForItemAt indexPath: IndexPath) -> CGSize {
        return Self.cellSize
    }
}

// MARK: - PHPickerViewControllerDelegate
extension BugReportingViewController: PHPickerViewControllerDelegate {
    @objc private func galleryButtonTapped() {
        var configuration = PHPickerConfiguration()
        configuration.filter = .images
        configuration.selectionLimit = max(1, Int(configProvider.maxAttachmentsInBugReport) - attachments.count)
        let picker = PHPickerViewController(configuration: configuration)
        picker.delegate = self
        present(picker, animated: true)
    }

    func picker(_ picker: PHPickerViewController, didFinishPicking results: [PHPickerResult]) {
        picker.dismiss(animated: true)
        let quality = CGFloat(configProvider.screenshotCompressionQuality) / 100.0
        // Images load concurrently; collect them by index so they're added in the order they were picked.
        var loaded = [(image: UIImage, data: Data)?](repeating: nil, count: results.count)
        let group = DispatchGroup()
        for (index, result) in results.enumerated() where result.itemProvider.canLoadObject(ofClass: UIImage.self) {
            group.enter()
            result.itemProvider.loadObject(ofClass: UIImage.self) { object, _ in
                let image = object as? UIImage
                let data = image.flatMap { WebPEncoder.encode($0, quality: quality) }
                DispatchQueue.main.async {
                    if let image = image, let data = data {
                        loaded[index] = (image, data)
                    }
                    group.leave()
                }
            }
        }
        group.notify(queue: .main) { [weak self] in
            guard let self = self else { return }
            for case let (image, data)? in loaded {
                self.addAttachment(MsrAttachment(name: galleryImageName, type: .screenshot, size: Int64(data.count), id: self.idProvider.uuid(), bytes: data, path: nil),
                                   previewImage: image)
            }
        }
    }
}
