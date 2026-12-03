package sh.measure.android.events

import kotlinx.serialization.encodeToString
import sh.measure.android.MsrAttachment
import sh.measure.android.SessionManager
import sh.measure.android.attributes.AttributeProcessor
import sh.measure.android.attributes.AttributeValue
import sh.measure.android.bugreport.BugReportData
import sh.measure.android.config.ConfigProvider
import sh.measure.android.exceptions.ExceptionData
import sh.measure.android.exceptions.ExceptionFramework
import sh.measure.android.exceptions.ExceptionSeverity
import sh.measure.android.gestures.ClickData
import sh.measure.android.gestures.LongClickData
import sh.measure.android.gestures.ScrollData
import sh.measure.android.layoutinspector.LayoutSnapshotCollector
import sh.measure.android.logger.LogLevel
import sh.measure.android.logger.Logger
import sh.measure.android.logs.LogData
import sh.measure.android.navigation.ScreenViewData
import sh.measure.android.okhttp.HttpData
import sh.measure.android.serialization.jsonSerializer
import sh.measure.android.toEventAttachment
import sh.measure.android.tracing.Checkpoint
import sh.measure.android.tracing.SpanData
import sh.measure.android.tracing.SpanStatus
import sh.measure.android.tracing.sanitize
import sh.measure.android.utils.ProcessInfoProvider
import sh.measure.android.utils.ValidationLimits
import sh.measure.android.utils.toJsonElement
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Processes and tracks events or spans received from cross platform sources like Flutter/RN.
 */
internal class InternalSignalCollector(
    private val logger: Logger,
    private val configProvider: ConfigProvider,
    private val signalProcessor: SignalProcessor,
    private val processInfoProvider: ProcessInfoProvider,
    private val sessionManager: SessionManager,
    private val spanAttributeProcessors: List<AttributeProcessor>,
    private val layoutSnapshotCollector: LayoutSnapshotCollector,
) {
    private val enabled = AtomicBoolean(false)

    fun register() {
        enabled.set(true)
    }

    fun unregister() {
        enabled.set(false)
    }

    fun trackEvent(
        data: MutableMap<String, Any?>,
        type: String,
        timestamp: Long,
        attributes: MutableMap<String, Any?>,
        userDefinedAttrs: MutableMap<String, AttributeValue>,
        attachments: MutableList<MsrAttachment>,
        userTriggered: Boolean,
        sessionId: String?,
        threadName: String?,
    ) {
        if (!enabled.get()) {
            return
        }
        try {
            if (!validateTimestamp(timestamp, type, sessionId)) {
                return
            }
            val eventAttachments = mutableListOf<Attachment>()
            attachments.mapTo(eventAttachments) { it.toEventAttachment(it.type) }
            val eventType = EventType.fromValue(type)
            if (eventType == null) {
                logger.log(LogLevel.Error, "Unknown event type: $type")
                return
            }
            when (eventType) {
                EventType.CUSTOM -> {
                    val extractedData = extractCustomEventData(data)
                    signalProcessor.track(
                        data = extractedData,
                        timestamp = timestamp,
                        type = eventType,
                        attributes = attributes,
                        userDefinedAttributes = userDefinedAttrs,
                        attachments = eventAttachments,
                        threadName = threadName,
                        sessionId = sessionId,
                        userTriggered = userTriggered,
                    )
                }

                EventType.EXCEPTION -> {
                    // adding foreground property to the exception data here
                    // as we don't want to add duplicate logic in Flutter/RN
                    // to find out whether the app is in foreground or not.
                    if (data.containsKey("foreground")) {
                        data["foreground"] = processInfoProvider.isForegroundProcess()
                    } else {
                        logger.log(
                            LogLevel.Debug,
                            "invalid exception event, missing foreground property",
                        )
                    }
                    val extractedData = extractExceptionEventData(data).withSizeLimitedMeta()
                    if (extractedData.severity == ExceptionSeverity.Fatal) {
                        // ignoring session ID and user triggered properties
                        // this should be safe as handled exceptions are not tracked in
                        // a separate session and are not user triggered.
                        signalProcessor.trackCrash(
                            data = extractedData,
                            timestamp = timestamp,
                            type = eventType,
                            attributes = attributes,
                            userDefinedAttributes = userDefinedAttrs,
                            attachments = eventAttachments,
                            threadName = threadName,
                            // Only JS fatal errors take a screenshot here. Flutter never reports
                            // a fatal error from Dart.
                            takeScreenshot = extractedData.framework == ExceptionFramework.JS,
                        )
                    } else {
                        signalProcessor.track(
                            data = extractedData,
                            timestamp = timestamp,
                            type = eventType,
                            attributes = attributes,
                            userDefinedAttributes = userDefinedAttrs,
                            attachments = eventAttachments,
                            threadName = threadName,
                            sessionId = sessionId,
                            userTriggered = userTriggered,
                        )
                    }
                }

                EventType.SCREEN_VIEW -> {
                    val extractedData = extractScreenViewData(data)
                    val callerThreadName = threadName ?: Thread.currentThread().name
                    fun trackScreenView() {
                        signalProcessor.track(
                            data = extractedData,
                            timestamp = timestamp,
                            type = eventType,
                            attributes = attributes,
                            userDefinedAttributes = userDefinedAttrs,
                            attachments = eventAttachments,
                            threadName = callerThreadName,
                            userTriggered = userTriggered,
                        )
                    }

                    val hasLayoutSnapshot = eventAttachments.any {
                        it.type == AttachmentType.LAYOUT_SNAPSHOT_JSON
                    }
                    if (hasLayoutSnapshot || !configProvider.layoutSnapshotScreenViewEnabled) {
                        trackScreenView()
                    } else {
                        layoutSnapshotCollector.captureAttachmentAfterNextDraw { attachment ->
                            if (attachment != null) {
                                eventAttachments.add(attachment)
                            }
                            trackScreenView()
                        }
                    }
                }

                EventType.HTTP -> {
                    val extractedData = extractHttpData(data)
                    signalProcessor.track(
                        data = extractedData,
                        timestamp = timestamp,
                        type = eventType,
                        attributes = attributes,
                        userDefinedAttributes = userDefinedAttrs,
                        attachments = eventAttachments,
                        userTriggered = userTriggered,
                    )
                }

                EventType.BUG_REPORT -> {
                    val extractedData = extractBugReportData(data)
                    signalProcessor.trackBugReport(
                        data = extractedData,
                        timestamp = timestamp,
                        type = eventType,
                        attributes = attributes,
                        userDefinedAttributes = userDefinedAttrs,
                        attachments = eventAttachments,
                    )
                }

                EventType.CLICK -> {
                    val extractedData = extractClickData(data)
                    signalProcessor.track(
                        data = extractedData,
                        timestamp = timestamp,
                        type = eventType,
                        attributes = attributes,
                        userDefinedAttributes = userDefinedAttrs,
                        attachments = eventAttachments,
                        userTriggered = userTriggered,
                    )
                }

                EventType.LONG_CLICK -> {
                    val extractedData = extractLongClickData(data)
                    signalProcessor.track(
                        data = extractedData,
                        timestamp = timestamp,
                        type = eventType,
                        attributes = attributes,
                        userDefinedAttributes = userDefinedAttrs,
                        attachments = eventAttachments,
                        userTriggered = userTriggered,
                    )
                }

                EventType.LOG -> {
                    val extractedData = extractLogData(data)
                    signalProcessor.track(
                        data = extractedData,
                        timestamp = timestamp,
                        type = eventType,
                        attributes = attributes,
                        userDefinedAttributes = userDefinedAttrs,
                        attachments = eventAttachments,
                        threadName = threadName,
                        sessionId = sessionId,
                        userTriggered = userTriggered,
                    )
                }

                EventType.SCROLL -> {
                    val extractedData = extractScrollData(data)
                    signalProcessor.track(
                        data = extractedData,
                        timestamp = timestamp,
                        type = eventType,
                        attributes = attributes,
                        userDefinedAttributes = userDefinedAttrs,
                        attachments = eventAttachments,
                        userTriggered = userTriggered,
                    )
                }

                else -> {
                    logger.log(LogLevel.Error, "Unknown event type: $type")
                }
            }
        } catch (e: Exception) {
            logger.log(LogLevel.Error, "Failed to decode event $type", e)
        }
    }

    fun trackSpan(
        name: String,
        traceId: String,
        spanId: String,
        parentId: String?,
        startTime: Long,
        endTime: Long,
        duration: Long,
        status: Int,
        attributes: MutableMap<String, Any?>,
        userDefinedAttrs: MutableMap<String, Any?>,
        checkpoints: Map<String, Long>,
        hasEnded: Boolean,
        isSampled: Boolean,
    ) {
        if (!enabled.get()) {
            return
        }
        val sessionId = sessionManager.getSessionId()
        spanAttributeProcessors.forEach {
            it.appendAttributes(attributes)
        }
        val spanIsSampled = configProvider.enableFullCollectionMode || isSampled

        try {
            val spanData = SpanData(
                name = name,
                traceId = traceId,
                spanId = spanId,
                parentId = parentId,
                sessionId = sessionId,
                startTime = startTime,
                endTime = endTime,
                duration = duration,
                status = SpanStatus.fromValue(status),
                attributes = attributes,
                userDefinedAttrs = userDefinedAttrs,
                checkpoints = checkpoints.map { Checkpoint(it.key, it.value) }.toMutableList(),
                hasEnded = hasEnded,
                isSampled = spanIsSampled,
            )
            if (!spanData.sanitize(logger, configProvider)) {
                return
            }
            signalProcessor.trackSpan(spanData)
        } catch (e: Exception) {
            logger.log(LogLevel.Error, "Failed to decode span", e)
        }
    }

    private fun validateTimestamp(timestamp: Long, type: String, sessionId: String?): Boolean {
        if (sessionId != null && sessionId != sessionManager.getSessionId()) {
            return true
        }
        if (timestamp < sessionManager.getSessionStartTime()) {
            logger.log(
                LogLevel.Error,
                "Invalid event($type): timestamp is before the session start time",
            )
            return false
        }
        return true
    }

    private fun ExceptionData.withSizeLimitedMeta(): ExceptionData {
        val meta = meta ?: return this
        val size = jsonSerializer.encodeToString(meta).toByteArray(Charsets.UTF_8).size
        if (size <= ValidationLimits.EXCEPTION_META_BYTES) {
            return this
        }
        logger.log(
            LogLevel.Error,
            "Exception meta exceeds the maximum size of ${ValidationLimits.EXCEPTION_META_BYTES} bytes and will be dropped",
        )
        return copy(meta = null)
    }

    private fun extractHttpData(map: MutableMap<String, Any?>): HttpData = jsonSerializer.decodeFromJsonElement(HttpData.serializer(), map.toJsonElement())

    private fun extractScreenViewData(map: MutableMap<String, Any?>): ScreenViewData = jsonSerializer.decodeFromJsonElement(
        ScreenViewData.serializer(),
        map.toJsonElement(),
    )

    private fun extractExceptionEventData(map: Map<String, Any?>): ExceptionData = jsonSerializer.decodeFromJsonElement(ExceptionData.serializer(), map.toJsonElement())

    private fun extractCustomEventData(data: Map<String, Any?>): CustomEventData = jsonSerializer.decodeFromJsonElement(
        CustomEventData.serializer(),
        data.toJsonElement(),
    )

    private fun extractBugReportData(map: MutableMap<String, Any?>): BugReportData = jsonSerializer.decodeFromJsonElement(
        BugReportData.serializer(),
        map.toJsonElement(),
    )

    private fun extractClickData(data: MutableMap<String, Any?>): ClickData = jsonSerializer.decodeFromJsonElement(ClickData.serializer(), data.toJsonElement())

    private fun extractScrollData(data: MutableMap<String, Any?>): ScrollData = jsonSerializer.decodeFromJsonElement(ScrollData.serializer(), data.toJsonElement())

    private fun extractLongClickData(data: MutableMap<String, Any?>): LongClickData = jsonSerializer.decodeFromJsonElement(
        LongClickData.serializer(),
        data.toJsonElement(),
    )

    private fun extractLogData(data: MutableMap<String, Any?>): LogData = jsonSerializer.decodeFromJsonElement(
        LogData.serializer(),
        data.toJsonElement(),
    )
}
