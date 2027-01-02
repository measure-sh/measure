package sh.measure.android.http

import sh.measure.android.logger.LogLevel
import sh.measure.android.logger.Logger
import sh.measure.android.okhttp.HttpData
import sh.measure.android.utils.TimeProvider

/**
 * Collects the details of one HTTP call and sends them as a single event. It is sent when the app or
 * the network ends the call. A call that the app abandons is not sent, because nothing tells us that
 * it is over.
 *
 * It runs inside the app's own network calls, often on several threads, so no method here throws
 * or blocks. [onEnd] is called without holding the lock.
 */
internal class HttpCallRecord(
    private val url: String,
    private val client: String,
    private val logger: Logger,
    private val timeProvider: TimeProvider,
    private val onEnd: (data: HttpData) -> Unit,
) {
    private val lock = Any()
    private var method = ""
    private var startTime: Long? = null
    private var lastActivityTime = 0L
    private var statusCode: Int? = null
    private var failureReason: String? = null
    private var failureDescription: String? = null
    private var requestHeaders = emptyMap<String, String>()
    private var responseHeaders = emptyMap<String, String>()
    private var requestBody: BodyRecorder? = null
    private var responseBody: BodyRecorder? = null
    private var isResponseFromEarlierAttempt = false
    private var isResponseBodyOpen = false
    private var isEndingAfterBody = false
    private var activeCalls = 0
    private var isDisconnected = false
    private var isSent = false

    fun start(method: String) = update {
        if (startTime == null) {
            startTime = timeProvider.elapsedRealtime
            this.method = method.lowercase()
            onActivity()
        }
    }

    fun setMethod(method: String) = update { this.method = method.lowercase() }

    fun setRequestHeaders(headers: Map<String, String>) = update { requestHeaders = headers }

    /**
     * Replaces any earlier recorder. Null means that the body must not be recorded.
     */
    fun setRequestBody(recorder: BodyRecorder?) = update {
        requestBody?.stop()
        requestBody = recorder
    }

    /**
     * Also clears any earlier failure, because getting a response means that the call recovered.
     */
    fun setStatusCode(statusCode: Int) = update {
        this.statusCode = statusCode
        isResponseFromEarlierAttempt = false
        failureReason = null
        failureDescription = null
        onActivity()
    }

    fun setResponseHeaders(headers: Map<String, String>) = update { responseHeaders = headers }

    /**
     * Replaces any earlier recorder. Null means that the body must not be recorded.
     *
     * After a failure, the body is one that the app made up to hide it, so what arrived before the
     * failure is kept instead. A real response clears the failure first.
     */
    fun setResponseBody(recorder: BodyRecorder?) = update {
        if (failureReason != null) {
            recorder?.stop()
            return@update
        }
        responseBody?.stop()
        responseBody = recorder
        isResponseBodyOpen = recorder != null
    }

    /**
     * Tells that the app is done with the body that [recorder] belongs to.
     */
    fun onResponseBodyEnd(recorder: BodyRecorder) {
        var shouldEnd = false
        update {
            if (recorder === responseBody) {
                isResponseBodyOpen = false
                shouldEnd = isEndingAfterBody
            }
        }
        if (shouldEnd) end()
    }

    /**
     * Ends the call once the app is done with the response body. The network can be done first, for
     * example when the body is compressed or comes from a cache.
     */
    fun endAfterResponseBody() {
        var shouldEnd = false
        update {
            dropEarlierResponse()
            isEndingAfterBody = true
            shouldEnd = !isResponseBodyOpen
        }
        if (shouldEnd) end()
    }

    /**
     * Marks the response so far as belonging to an earlier attempt, for a call that is retried or
     * redirected. It is dropped if the new attempt gets no response, and replaced if it does.
     */
    fun onNewAttempt() = update { isResponseFromEarlierAttempt = true }

    fun setFailure(failure: Throwable) = logger.guard {
        val description = failure.message
        update {
            dropEarlierResponse()
            failureReason = failure.javaClass.name
            failureDescription = description
            isResponseBodyOpen = false
            onActivity()
        }
    }

    private fun dropEarlierResponse() {
        if (!isResponseFromEarlierAttempt) return
        statusCode = null
        responseHeaders = emptyMap()
        responseBody?.stop()
        responseBody = null
        isResponseBodyOpen = false
    }

    fun onActivity() = update { lastActivityTime = timeProvider.elapsedRealtime }

    /**
     * Runs one of the app's calls, including what we record about it. If the app disconnects during
     * the call from another thread, the record ends after the call, so that it has the result.
     */
    inline fun <T> duringCall(block: () -> T): T {
        onCallStart()
        try {
            return block()
        } finally {
            onCallEnd()
        }
    }

    fun onCallStart() = update { activeCalls++ }

    fun onCallEnd() {
        var shouldEnd = false
        update {
            activeCalls--
            shouldEnd = isDisconnected && activeCalls == 0
        }
        if (shouldEnd) end()
    }

    fun onDisconnect() {
        var shouldEnd = false
        update {
            // A connection can still be used after this if it was not open yet.
            if (startTime == null) return@update
            isDisconnected = true
            shouldEnd = activeCalls == 0
        }
        if (shouldEnd) end()
    }

    /**
     * Sends the event. Does nothing if the call never started or the event was already sent.
     */
    fun end() = logger.guard {
        var requestBody: BodyRecorder? = null
        var responseBody: BodyRecorder? = null
        var data: HttpData? = null
        update {
            if (startTime == null) return@update
            data = HttpData(
                url = url,
                method = method,
                status_code = statusCode,
                start_time = startTime,
                end_time = lastActivityTime,
                failure_reason = failureReason,
                failure_description = failureDescription,
                request_headers = requestHeaders,
                response_headers = responseHeaders,
                request_body = null,
                response_body = null,
                client = client,
            )
            requestBody = this.requestBody
            responseBody = this.responseBody
            this.requestBody = null
            this.responseBody = null
            isSent = true
        }
        data?.let {
            logger.guard { it.request_body = requestBody?.finish() }
            logger.guard { it.response_body = responseBody?.finish() }
            onEnd(it)
        }
    }

    private inline fun update(block: () -> Unit) = logger.guard {
        synchronized(lock) {
            if (!isSent) block()
        }
    }
}

/**
 * Runs our own code and logs anything it throws, so that it never reaches the app.
 */
internal inline fun Logger.guard(block: () -> Unit) {
    try {
        block()
    } catch (e: Throwable) {
        log(LogLevel.Debug, "Failed to record HTTP call", e)
    }
}
