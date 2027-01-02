package sh.measure.android.okhttp

import okhttp3.Call
import okhttp3.EventListener
import okhttp3.Headers
import okhttp3.Request
import okhttp3.Response
import sh.measure.android.config.ConfigProvider
import sh.measure.android.events.EventType
import sh.measure.android.events.SignalProcessor
import sh.measure.android.http.BodyRecorder
import sh.measure.android.http.HttpCallRecord
import sh.measure.android.http.guard
import sh.measure.android.logger.Logger
import sh.measure.android.utils.TimeProvider
import java.io.IOException
import java.net.InetSocketAddress
import java.net.Proxy
import java.util.Collections
import java.util.WeakHashMap
import java.util.concurrent.atomic.AtomicBoolean

internal abstract class OkHttpEventCollector :
    EventListener(),
    HttpEventCollector {
    /**
     * Returns the request to send in place of [request].
     */
    abstract fun request(call: Call, request: Request): Request

    /**
     * Returns the response to give to the app in place of [response].
     */
    abstract fun response(call: Call, request: Request, response: Response): Response
}

internal class OkHttpEventCollectorImpl(
    private val logger: Logger,
    private val signalProcessor: SignalProcessor,
    private val timeProvider: TimeProvider,
    private val configProvider: ConfigProvider,
) : OkHttpEventCollector() {
    private val enabled = AtomicBoolean(false)

    // OkHttp never ends a call if the app doesn't close its response, so the keys are weak.
    private val records: MutableMap<Call, HttpCallRecord> = Collections.synchronizedMap(WeakHashMap())

    override fun register() {
        enabled.compareAndSet(false, true)
    }

    override fun unregister() {
        enabled.compareAndSet(true, false)
    }

    override fun callStart(call: Call) = logger.guard {
        // A client made with newBuilder() has two Measure listeners, and both report the same call.
        if (!enabled.get() || records.containsKey(call)) return
        val request = call.request()
        val url = request.url.toString()
        if (!configProvider.shouldTrackHttpEvent(url)) return
        val record = HttpCallRecord(
            url = url,
            client = HttpClientName.OK_HTTP,
            logger = logger,
            timeProvider = timeProvider,
            onEnd = ::track,
        )
        record.start(request.method)
        records[call] = record
    }

    override fun dnsStart(call: Call, domainName: String) = onNewAttempt(call)

    override fun connectStart(call: Call, inetSocketAddress: InetSocketAddress, proxy: Proxy) = onNewAttempt(call)

    override fun requestHeadersStart(call: Call) = onNewAttempt(call)

    override fun requestHeadersEnd(call: Call, request: Request) = logger.guard {
        val record = records[call] ?: return
        if (configProvider.shouldTrackHttpRequestBody(request.url.toString())) {
            record.setRequestHeaders(trackedHeaders(request.headers))
        }
    }

    override fun responseHeadersEnd(call: Call, response: Response) = onResponse(call, response)

    override fun cacheHit(call: Call, response: Response) = onResponse(call, response)

    override fun satisfactionFailure(call: Call, response: Response) = onResponse(call, response)

    // An interceptor can hide a network failure from the app and return its own response, so OkHttp
    // reports that the call ended well. If OkHttp tries again and gets a response, that clears this.
    override fun requestFailed(call: Call, ioe: IOException) = logger.guard {
        // A two-way call can get its whole response even if sending the rest of the request fails.
        if (call.request().body?.isDuplex() != true) records[call]?.setFailure(ioe)
    }

    override fun responseFailed(call: Call, ioe: IOException) = logger.guard { records[call]?.setFailure(ioe) }

    override fun callEnd(call: Call) = logger.guard {
        val record = records.remove(call) ?: return
        record.onActivity()
        record.endAfterResponseBody()
    }

    override fun callFailed(call: Call, ioe: IOException) = logger.guard {
        val record = records.remove(call) ?: return
        record.setFailure(ioe)
        record.end()
    }

    override fun request(call: Call, request: Request): Request {
        logger.guard {
            val record = records[call] ?: return request
            val body = request.body
            // A client made with newBuilder() has two Measure interceptors.
            if (body is RecordingRequestBody && body.record === record) return request
            val contentType = request.header("Content-Type") ?: body?.contentType()?.toString()
            if (body == null || body.isDuplex() ||
                !configProvider.shouldTrackHttpRequestBody(request.url.toString()) ||
                !BodyRecorder.isRecordable(contentType, request.header("Content-Encoding"))
            ) {
                record.setRequestBody(null)
                return request
            }
            val recorder = BodyRecorder(contentType)
            val recordingRequest = request.newBuilder()
                .method(request.method, RecordingRequestBody(body, recorder, record))
                .build()
            record.setRequestBody(recorder)
            return recordingRequest
        }
        return request
    }

    override fun response(call: Call, request: Request, response: Response): Response {
        logger.guard {
            val record = records[call] ?: return response
            val body = response.body
            if (body is RecordingResponseBody && body.record === record) return response
            val contentType = response.header("Content-Type")
            if (body == null || body.contentLength() == 0L ||
                !configProvider.shouldTrackHttpResponseBody(request.url.toString()) ||
                !BodyRecorder.isRecordable(contentType, response.header("Content-Encoding"))
            ) {
                record.setResponseBody(null)
                return response
            }
            val recorder = BodyRecorder(contentType)
            val recordingResponse = response.newBuilder()
                .body(RecordingResponseBody(body, recorder, record))
                .build()
            record.setResponseBody(recorder)
            return recordingResponse
        }
        return response
    }

    private fun onNewAttempt(call: Call) = logger.guard { records[call]?.onNewAttempt() }

    private fun onResponse(call: Call, response: Response) = logger.guard {
        val record = records[call] ?: return
        record.setStatusCode(response.code)
        if (configProvider.shouldTrackHttpResponseBody(call.request().url.toString())) {
            record.setResponseHeaders(trackedHeaders(response.headers))
        }
    }

    private fun trackedHeaders(headers: Headers): Map<String, String> = headers.names()
        .filter { configProvider.shouldTrackHttpHeader(it) }
        .associateWith { headers.values(it).joinToString() }

    private fun track(data: HttpData) {
        if (!enabled.get()) return
        signalProcessor.track(
            type = EventType.HTTP,
            timestamp = timeProvider.now(),
            data = data,
        )
    }
}
