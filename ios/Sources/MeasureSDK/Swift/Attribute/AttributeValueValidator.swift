//
//  AttributeValueValidator.swift
//  Measure
//
//  Created by Adwin Ross on 09/10/25.
//

import Foundation

protocol AttributeValueValidator {
    func validateAttributes(name: String, attributes: [String: AttributeValue]?) -> Bool
    func dropInvalidAttributes(name: String, attributes: [String: AttributeValue]?) -> [String: AttributeValue]?
}

final class BaseAttributeValueValidator: AttributeValueValidator {
    private let configProvider: ConfigProvider
    private let logger: Logger

    init(configProvider: ConfigProvider, logger: Logger) {
        self.configProvider = configProvider
        self.logger = logger
    }

    func validateAttributes(name: String, attributes: [String: AttributeValue]?) -> Bool {
        guard let attributes = attributes else {
            return true
        }

        if attributes.count > configProvider.maxUserDefinedAttributesPerEvent {
            logger.log(level: .warning, message: "AttributeValueValidator: Event(\(name)) contains more than max allowed attributes. This event will be dropped.", error: nil, data: nil)
            return false
        }

        return attributes.allSatisfy { key, value in
            let isKeyValid = validateKey(key)
            let isValueValid = validateValue(value)

            if !isKeyValid {
                logger.log(level: .warning, message: "AttributeValueValidator: Event(\(name)) contains invalid attribute key: \(key). This event will be dropped.", error: nil, data: nil)
            }
            if !isValueValid {
                logger.log(level: .warning, message: "AttributeValueValidator: Event(\(name)) contains invalid attribute value. This event will be dropped.", error: nil, data: nil)
            }

            return isKeyValid && isValueValid
        }
    }

    func dropInvalidAttributes(name: String, attributes: [String: AttributeValue]?) -> [String: AttributeValue]? {
        guard let attributes, !attributes.isEmpty else {
            return attributes
        }

        var validAttributes: [String: AttributeValue] = [:]

        for (key, value) in attributes {
            let isKeyValid = validateKey(key)
            let isValueValid = validateValue(value)

            if isKeyValid && isValueValid {
                validAttributes[key] = value
            } else {
                if !isKeyValid {
                    logger.log(level: .warning, message: "AttributeValueValidator: Event(\(name)) dropped attribute with invalid key: \(key)", error: nil, data: nil)
                }
                if !isValueValid {
                    logger.log(level: .warning, message: "AttributeValueValidator: Event(\(name)) dropped attribute with invalid value for key: \(key)", error: nil, data: nil)
                }
            }
        }

        // Enforce max attributes limit
        let maxAllowed = Int(configProvider.maxUserDefinedAttributesPerEvent)
        if validAttributes.count > maxAllowed {
            let trimmedPairs = Array(validAttributes.prefix(maxAllowed))
            let trimmedAttributes = Dictionary(uniqueKeysWithValues: trimmedPairs)

            logger.log(level: .warning,
                       message: "AttributeValueValidator: Event(\(name)) exceeded max attributes. Dropped \(validAttributes.count - trimmedAttributes.count) attributes.",
                       error: nil,
                       data: nil)
            return trimmedAttributes
        }

        return validAttributes
    }

    private func validateKey(_ key: String) -> Bool {
        guard !key.isEmpty, key.count <= configProvider.maxUserDefinedAttributeKeyLength else {
            return false
        }
        return key.unicodeScalars.allSatisfy { scalar in
            switch scalar {
            case "a"..."z", "A"..."Z", "0"..."9", "_", "-":
                return true
            default:
                return false
            }
        }
    }

    private func validateValue(_ value: AttributeValue) -> Bool {
        switch value {
        case .string(let stringValue):
            return stringValue.utf8.count <= configProvider.maxUserDefinedAttributeValueLength
        default:
            return true
        }
    }
}
