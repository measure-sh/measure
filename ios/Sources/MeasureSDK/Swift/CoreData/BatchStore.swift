//
//  BatchStore.swift
//  MeasureSDK
//
//  Created by Adwin Ross on 17/10/24.
//

import Foundation
import CoreData

protocol BatchStore {
    func insertBatch(_ batch: BatchEntity) async -> Bool
    func getBatches(_ maxNumberOfBatches: Int) async -> [BatchEntity]
    func getBatch(_ batchId: String) async -> BatchEntity?
    func deleteBatch(_ batchId: String) async
}

final class BaseBatchStore: BatchStore, @unchecked Sendable {
    private let coreDataManager: CoreDataManager
    private let logger: Logger

    init(coreDataManager: CoreDataManager, logger: Logger) {
        self.coreDataManager = coreDataManager
        self.logger = logger
    }

    func insertBatch(_ batch: BatchEntity) async -> Bool {
        guard let context = coreDataManager.backgroundContext else {
            logger.internalLog(
                level: .error,
                message: "BatchStore: Background context not available",
                error: nil,
                data: nil
            )
            return false
        }

        return await context.perform {
            let batchOb = BatchOb(context: context)
            batchOb.batchId = batch.batchId
            batchOb.createdAt = batch.createdAt
            batchOb.eventId = batch.eventIds.joined(separator: ",")
            batchOb.spanIds = batch.spanIds.joined(separator: ",")

            do {
                try context.saveIfNeeded()
                return true
            } catch {
                self.logger.internalLog(
                    level: .error,
                    message: "BatchStore: Failed to save batch: \(batch.batchId)",
                    error: error,
                    data: nil
                )
                return false
            }
        }
    }

    func getBatches(_ maxNumberOfBatches: Int) async -> [BatchEntity] {
        guard let context = coreDataManager.backgroundContext else {
            logger.internalLog(
                level: .error,
                message: "BatchStore: Background context not available",
                error: nil,
                data: nil
            )
            return []
        }

        return await context.perform {
            let fetchRequest: NSFetchRequest<BatchOb> = BatchOb.fetchRequest()
            fetchRequest.fetchLimit = maxNumberOfBatches

            do {
                let results = try context.fetch(fetchRequest)
                return results.compactMap { batchOb in
                    guard let batchId = batchOb.batchId else { return nil }

                    let eventIds = batchOb.eventId?.components(separatedBy: ",") ?? []
                    let spanIds = batchOb.spanIds?.components(separatedBy: ",") ?? []

                    return BatchEntity(
                        batchId: batchId,
                        eventIds: eventIds,
                        spanIds: spanIds,
                        createdAt: batchOb.createdAt
                    )
                }
            } catch {
                self.logger.internalLog(
                    level: .error,
                    message: "BatchStore: Failed to fetch batches",
                    error: error,
                    data: nil
                )
                return []
            }
        }
    }

    func getBatch(_ batchId: String) async -> BatchEntity? {
        guard let context = coreDataManager.backgroundContext else {
            logger.internalLog(
                level: .error,
                message: "BatchStore: Background context not available",
                error: nil,
                data: nil
            )
            return nil
        }

        return await context.perform {
            let fetchRequest: NSFetchRequest<BatchOb> = BatchOb.fetchRequest()
            fetchRequest.fetchLimit = 1
            fetchRequest.predicate = NSPredicate(format: "batchId == %@", batchId)

            do {
                guard let batchOb = try context.fetch(fetchRequest).first,
                      let batchId = batchOb.batchId else {
                    return nil
                }

                let eventIds = batchOb.eventId?.components(separatedBy: ",") ?? []
                let spanIds = batchOb.spanIds?.components(separatedBy: ",") ?? []

                return BatchEntity(
                    batchId: batchId,
                    eventIds: eventIds,
                    spanIds: spanIds,
                    createdAt: batchOb.createdAt
                )
            } catch {
                self.logger.internalLog(
                    level: .error,
                    message: "BatchStore: Failed to fetch batch \(batchId)",
                    error: error,
                    data: nil
                )
                return nil
            }
        }
    }

    func deleteBatch(_ batchId: String) async {
        guard let context = coreDataManager.backgroundContext else {
            logger.internalLog(
                level: .error,
                message: "BatchStore: Background context unavailable while deleting batch",
                error: nil,
                data: nil
            )
            return
        }

        await context.perform {
            let fetchRequest: NSFetchRequest<BatchOb> = BatchOb.fetchRequest()
            fetchRequest.predicate = NSPredicate(format: "batchId == %@", batchId)
            fetchRequest.fetchLimit = 1

            do {
                if let batch = try context.fetch(fetchRequest).first {
                    context.delete(batch)
                    try context.saveIfNeeded()
                }
            } catch {
                self.logger.internalLog(
                    level: .error,
                    message: "BatchStore: Failed to delete batch with id: \(batchId)",
                    error: error,
                    data: nil
                )
            }
        }
    }
}
