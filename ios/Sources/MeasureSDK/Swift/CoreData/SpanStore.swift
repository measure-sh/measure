//
//  SpanStore.swift
//  Measure
//
//  Created by Adwin Ross on 14/04/25.
//

import Foundation
import CoreData

protocol SpanStore {
    func insertSpan(span: SpanEntity)
    func getSpans(spanIds: [String]) async -> [SpanEntity]?
    func deleteSpans(spanIds: [String]) async
    func deleteSpans(sessionIds: [String])
    func getUnBatchedSpans(spanCount: Int64, ascending: Bool) async -> [String]
    func updateBatchId(_ batchId: String, for spans: [String]) async
    func getSpansCount() -> Int
    func getSpansCount(sessionId: String) -> Int
    func getAllSpans() -> [SpanEntity]
}

final class BaseSpanStore: SpanStore, @unchecked Sendable {
    private let coreDataManager: CoreDataManager
    private let logger: Logger

    init(coreDataManager: CoreDataManager, logger: Logger) {
        self.coreDataManager = coreDataManager
        self.logger = logger
    }

    func insertSpan(span: SpanEntity) {
        guard let context = coreDataManager.backgroundContext else {
            logger.internalLog(level: .error, message: "SpanStore: Background context not available", error: nil, data: nil)
            return
        }

        context.performAndWait {
            let spanOb = SpanOb(context: context)
            spanOb.name = span.name
            spanOb.traceId = span.traceId
            spanOb.spanId = span.spanId
            spanOb.parentId = span.parentId
            spanOb.sessionId = span.sessionId
            spanOb.startTime = span.startTime
            spanOb.startTimeString = span.startTimeString
            spanOb.endTime = span.endTime
            spanOb.endTimeString = span.endTimeString
            spanOb.duration = span.duration
            spanOb.status = span.status ?? 0
            spanOb.attributes = span.attributes
            spanOb.userDefinedAttrs = span.userDefinedAttrs
            spanOb.checkpoints = span.checkpoints
            spanOb.hasEnded = span.hasEnded
            spanOb.isSampled = span.isSampled
            spanOb.batchId = span.batchId

            do {
                try context.saveIfNeeded()
            } catch {
                logger.internalLog(level: .error, message: "SpanStore: Failed to save span: \(span.spanId)", error: error, data: nil)
            }
        }
    }

    func getSpans(spanIds: [String]) async -> [SpanEntity]? {
        guard let context = coreDataManager.backgroundContext else {
            logger.internalLog(level: .error, message: "SpanStore: Background context not available", error: nil, data: nil)
            return nil
        }

        return await context.perform {
            let fetchRequest: NSFetchRequest<SpanOb> = SpanOb.fetchRequest()
            fetchRequest.predicate = NSPredicate(format: "spanId IN %@", spanIds)

            do {
                let spans = try context.fetch(fetchRequest)
                return spans.map { $0.toSpanEntity() }
            } catch {
                self.logger.internalLog(level: .error, message: "SpanStore: Failed to fetch spans for IDs", error: error, data: nil)
                return nil
            }
        }
    }

    func deleteSpans(spanIds: [String]) async {
        guard let context = coreDataManager.backgroundContext else {
            logger.internalLog(level: .error, message: "SpanStore: Background context not available", error: nil, data: nil)
            return
        }

        await context.perform {
            let fetchRequest: NSFetchRequest<NSFetchRequestResult> = SpanOb.fetchRequest()
            fetchRequest.predicate = NSPredicate(format: "spanId IN %@", spanIds)

            let deleteRequest = NSBatchDeleteRequest(fetchRequest: fetchRequest)
            deleteRequest.resultType = .resultTypeObjectIDs

            do {
                let result = try context.execute(deleteRequest) as? NSBatchDeleteResult
                let objectIDs = result?.result as? [NSManagedObjectID] ?? []

                NSManagedObjectContext.mergeChanges(
                    fromRemoteContextSave: [NSDeletedObjectsKey: objectIDs],
                    into: [context]
                )

                try context.saveIfNeeded()
            } catch {
                self.logger.internalLog(level: .error, message: "SpanStore: Failed to delete spans: \(spanIds)", error: error, data: nil)
            }
        }
    }

    func deleteSpans(sessionIds: [String]) {
        guard let context = coreDataManager.backgroundContext else {
            logger.internalLog(level: .error, message: "SpanStore: Background context not available", error: nil, data: nil)
            return
        }

        context.performAndWait {
            let fetchRequest: NSFetchRequest<SpanOb> = SpanOb.fetchRequest()
            fetchRequest.predicate = NSPredicate(format: "sessionId IN %@", sessionIds)

            do {
                let spans = try context.fetch(fetchRequest)
                spans.forEach { context.delete($0) }
                try context.saveIfNeeded()
            } catch {
                logger.internalLog(
                    level: .error,
                    message: "SpanStore: Failed to delete spans for sessionIds: \(sessionIds)",
                    error: error,
                    data: nil
                )
            }
        }
    }

    func getUnBatchedSpans(spanCount: Int64, ascending: Bool) async -> [String] {
        guard let context = coreDataManager.backgroundContext else {
            logger.internalLog(level: .error, message: "SpanStore: Background context not available", error: nil, data: nil)
            return []
        }

        return await context.perform {
            let fetchRequest: NSFetchRequest<SpanOb> = SpanOb.fetchRequest()
            fetchRequest.predicate = NSPredicate(format: "batchId == nil")
            fetchRequest.fetchLimit = Int(spanCount)
            fetchRequest.sortDescriptors = [
                NSSortDescriptor(key: "startTime", ascending: ascending)
            ]

            do {
                let spans = try context.fetch(fetchRequest)
                return spans.compactMap { $0.spanId }
            } catch {
                self.logger.internalLog(level: .error, message: "SpanStore: Failed to fetch unbatched spans", error: error, data: nil)
                return []
            }
        }
    }

    func updateBatchId(_ batchId: String, for spans: [String]) async {
        guard !spans.isEmpty else { return }

        guard let context = coreDataManager.backgroundContext else {
            logger.internalLog(level: .error, message: "SpanStore: Background context not available", error: nil, data: nil)
            return
        }

        await context.perform {
            let fetchRequest: NSFetchRequest<SpanOb> = SpanOb.fetchRequest()
            fetchRequest.predicate = NSPredicate(format: "spanId IN %@", spans)

            do {
                let results = try context.fetch(fetchRequest)
                for span in results {
                    span.batchId = batchId
                }
                try context.saveIfNeeded()
            } catch {
                self.logger.internalLog(level: .error, message: "SpanStore: Failed to update batchId for spans: \(spans)", error: error, data: nil)
            }
        }
    }

    func getSpansCount() -> Int {
        guard let context = coreDataManager.backgroundContext else {
            logger.internalLog(level: .error, message: "SpanStore: Background context not available", error: nil, data: nil)
            return 0
        }

        return context.performAndWait {
            let fetchRequest: NSFetchRequest<NSNumber> = NSFetchRequest(entityName: "SpanOb")
            fetchRequest.resultType = .countResultType

            do {
                return try context.count(for: fetchRequest)
            } catch {
                logger.internalLog(level: .error, message: "SpanStore: Failed to fetch spans count", error: error, data: nil)
                return 0
            }
        }
    }

    func getSpansCount(sessionId: String) -> Int {
        guard let context = coreDataManager.backgroundContext else {
            logger.internalLog(level: .error, message: "SpanStore: Background context not available", error: nil, data: nil)
            return 0
        }

        return context.performAndWait {
            let fetchRequest: NSFetchRequest<NSNumber> = NSFetchRequest(entityName: "SpanOb")
            fetchRequest.resultType = .countResultType
            fetchRequest.predicate = NSPredicate(format: "sessionId == %@", sessionId)

            do {
                return try context.count(for: fetchRequest)
            } catch {
                logger.internalLog(level: .error, message: "SpanStore: Failed to fetch spans count for sessionId: \(sessionId)", error: error, data: nil)
                return 0
            }
        }
    }

    func getAllSpans() -> [SpanEntity] {
        guard let context = coreDataManager.backgroundContext else {
            logger.internalLog(level: .error, message: "SpanStore: Background context not available", error: nil, data: nil)
            return []
        }

        return context.performAndWait {
            let fetchRequest: NSFetchRequest<SpanOb> = SpanOb.fetchRequest()

            do {
                let spans = try context.fetch(fetchRequest)
                return spans.map { $0.toSpanEntity() }
            } catch {
                logger.internalLog(level: .error, message: "SpanStore: Failed to fetch all spans", error: error, data: nil)
                return []
            }
        }
    }
}

extension SpanOb {
    func toSpanEntity() -> SpanEntity {
        return SpanEntity(name: self.name,
                          traceId: self.traceId,
                          spanId: self.spanId,
                          parentId: self.parentId,
                          sessionId: self.sessionId,
                          startTime: self.startTime,
                          startTimeString: self.startTimeString,
                          endTime: self.endTime,
                          endTimeString: self.endTimeString,
                          duration: self.duration,
                          status: self.status,
                          attributes: self.attributes,
                          userDefinedAttrs: self.userDefinedAttrs,
                          checkpoints: self.checkpoints,
                          hasEnded: self.hasEnded,
                          isSampled: self.isSampled,
                          batchId: self.batchId)
    }
}
