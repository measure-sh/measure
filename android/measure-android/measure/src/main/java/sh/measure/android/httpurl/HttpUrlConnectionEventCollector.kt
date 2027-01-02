package sh.measure.android.httpurl

import sh.measure.android.config.ConfigProvider
import sh.measure.android.events.EventType
import sh.measure.android.events.SignalProcessor
import sh.measure.android.http.HttpCallRecord
import sh.measure.android.http.guard
import sh.measure.android.logger.Logger
import sh.measure.android.okhttp.HttpClientName
import sh.measure.android.okhttp.HttpData
import sh.measure.android.utils.TimeProvider
import java.net.HttpURLConnection
import java.net.URLConnection
import java.util.concurrent.atomic.AtomicBoolean
import javax.net.ssl.HttpsURLConnection

internal interface HttpUrlConnectionEventCollector {
    fun register()
    fun unregister()

    /**
     * Returns a connection that records what the app does with [connection], or [connection] itself
     * if it should not be tracked.
     */
    fun wrap(connection: URLConnection): URLConnection
}

internal class HttpUrlConnectionEventCollectorImpl(
    private val logger: Logger,
    private val signalProcessor: SignalProcessor,
    private val timeProvider: TimeProvider,
    private val configProvider: ConfigProvider,
) : HttpUrlConnectionEventCollector {
    private val enabled = AtomicBoolean(false)

    override fun register() {
        enabled.compareAndSet(false, true)
    }

    override fun unregister() {
        enabled.compareAndSet(true, false)
    }

    override fun wrap(connection: URLConnection): URLConnection {
        logger.guard {
            if (!enabled.get() || connection is MsrHttpURLConnection || connection is MsrHttpsURLConnection) {
                return connection
            }
            val url = connection.url.toString()
            if (!configProvider.shouldTrackHttpEvent(url)) return connection
            return when (connection) {
                is HttpsURLConnection -> MsrHttpsURLConnection(connection, newRecorder(connection, url))
                is HttpURLConnection -> MsrHttpURLConnection(connection, newRecorder(connection, url))
                else -> connection
            }
        }
        return connection
    }

    private fun newRecorder(connection: HttpURLConnection, url: String): HttpUrlConnectionRecorder {
        val record = HttpCallRecord(
            url = url,
            client = HttpClientName.HTTP_URL_CONNECTION,
            logger = logger,
            timeProvider = timeProvider,
            onEnd = ::track,
        )
        return HttpUrlConnectionRecorder(connection, url, record, configProvider, logger)
    }

    private fun track(data: HttpData) {
        if (!enabled.get()) return
        signalProcessor.track(
            type = EventType.HTTP,
            timestamp = timeProvider.now(),
            data = data,
        )
    }
}
