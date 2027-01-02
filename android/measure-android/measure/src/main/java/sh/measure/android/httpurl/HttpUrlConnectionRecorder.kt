package sh.measure.android.httpurl

import sh.measure.android.config.ConfigProvider
import sh.measure.android.http.BodyRecorder
import sh.measure.android.http.HttpCallRecord
import sh.measure.android.http.guard
import sh.measure.android.logger.Logger
import java.io.FileNotFoundException
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.ProtocolException

/**
 * Runs the app's calls on [connection] and records what happened. Shared by [MsrHttpURLConnection]
 * and [MsrHttpsURLConnection], which have to extend different classes.
 *
 * It asks the connection for its status after each call. Android keeps the response or the error
 * from the first attempt, so this never sends another request.
 */
internal class HttpUrlConnectionRecorder(
    private val connection: HttpURLConnection,
    private val url: String,
    private val record: HttpCallRecord,
    private val configProvider: ConfigProvider,
    private val logger: Logger,
) {
    @Volatile private var isStarted = false

    @Volatile private var hasResponse = false

    @Volatile private var requestBody: BodyRecorder? = null

    @Volatile private var responseBody: BodyRecorder? = null

    /**
     * Runs a call that opens the connection but does not wait for a response.
     */
    fun <T> connect(call: () -> T): T = record.duringCall {
        onStart()
        val result = try {
            call()
        } catch (e: Throwable) {
            if (!hasResponse) onFailure(e, isFinal = e is IOException && e !is ProtocolException)
            throw e
        }
        record.onActivity()
        onConnected()
        result
    }

    /**
     * Runs a call that waits for a response. Many getters do this without saying so, and return null
     * instead of throwing if the connection fails.
     */
    fun <T> awaitResponse(call: () -> T): T = record.duringCall {
        onStart()
        val result = try {
            call()
        } catch (e: Throwable) {
            if (!hasResponse) onResponseFailure(e)
            throw e
        }
        onResponse()
        result
    }

    /**
     * Runs a call on the request body. The server may answer before reading the whole body, so the
     * app can still get a response after this fails.
     */
    inline fun write(call: () -> Unit) = record.duringCall {
        try {
            call()
        } catch (e: IOException) {
            if (!hasResponse) record.setFailure(e)
            throw e
        }
        record.onActivity()
    }

    fun outputStream(): OutputStream? {
        val stream: OutputStream? = connect { connection.outputStream }
        return stream?.let { RequestOutputStream(it, requestBody, this) }
    }

    fun inputStream(): InputStream? = wrap(awaitResponse { connection.inputStream })

    fun errorStream(): InputStream? = wrap(awaitResponse { connection.errorStream })

    fun content(content: () -> Any?): Any? {
        val result = awaitResponse(content)
        logger.guard {
            // For types Android can't convert, such as JSON, this is the plain response stream.
            if (result is InputStream && result.javaClass == connection.inputStream.javaClass) {
                return wrap(result)
            }
        }
        return result
    }

    fun disconnect() {
        try {
            connection.disconnect()
        } finally {
            record.onDisconnect()
        }
    }

    private fun wrap(stream: InputStream?) = stream?.let { ResponseInputStream(it, responseBody, record) }

    private fun onStart() = logger.guard {
        if (isStarted) return
        isStarted = true
        record.start(connection.requestMethod.orEmpty())
        // Android does not allow reading request headers once the connection is open.
        if (configProvider.shouldTrackHttpRequestBody(url)) {
            record.setRequestHeaders(trackedHeaders(connection.requestProperties))
            val contentType = connection.getRequestProperty("Content-Type")
            if (BodyRecorder.isRecordable(contentType, connection.getRequestProperty("Content-Encoding"))) {
                requestBody = BodyRecorder(contentType).also { record.setRequestBody(it) }
            }
        }
    }

    private fun onConnected() = logger.guard {
        // Opening a connection that has output turns a GET into a POST.
        if (!hasResponse) record.setMethod(connection.requestMethod.orEmpty())
    }

    /**
     * [failure] is what the app's call threw, if it did.
     */
    private fun onResponse(failure: Throwable? = null) {
        if (hasResponse) return
        val statusCode = try {
            connection.responseCode
        } catch (e: IOException) {
            onFailure(e, isFinalForResponse(e))
            return
        } catch (_: Throwable) {
            return
        }
        hasResponse = true
        if (statusCode > 0) record.setStatusCode(statusCode)
        logger.guard {
            // Some connections change this to GET when they follow a redirect. The app sent the method
            // from before that.
            if (connection.requestMethod != "GET") record.setMethod(connection.requestMethod.orEmpty())
            if (configProvider.shouldTrackHttpResponseBody(url)) {
                record.setResponseHeaders(trackedHeaders(connection.headerFields))
                val contentType = connection.contentType
                if (BodyRecorder.isRecordable(contentType, connection.contentEncoding)) {
                    responseBody = BodyRecorder(contentType).also { record.setResponseBody(it) }
                }
            }
        }
        // Android throws FileNotFoundException for every 4xx and 5xx response, which is not a failed call.
        if (failure != null && failure !is FileNotFoundException) {
            record.setFailure(failure)
            record.end()
            return
        }
        logger.guard {
            // There is no body to read, so the app may not do anything else with the connection.
            if (statusCode == 204 || statusCode == 304 || connection.requestMethod == "HEAD") record.end()
        }
    }

    private fun onResponseFailure(failure: Throwable) {
        if (!isFinalForResponse(failure)) {
            onFailure(failure, isFinal = false)
            return
        }
        onResponse(failure)
    }

    /**
     * The app can still get a response after some errors. Examples are asking for the output stream
     * of a request that can't have one, or connecting on the main thread.
     */
    private fun onFailure(failure: Throwable, isFinal: Boolean) {
        logger.guard {
            // Android turns a GET with output into a POST before it connects, so a failed connection
            // has the new method too. A redirect can turn a POST into a GET, which the app didn't send.
            if (connection.requestMethod != "GET") record.setMethod(connection.requestMethod.orEmpty())
        }
        record.setFailure(failure)
        if (isFinal) record.end()
    }

    /**
     * A [ProtocolException] can mean that the server's response is broken, or that it redirects
     * forever. It can also mean that the app asked for input after turning input off. Nothing was
     * sent in that case.
     */
    private fun isFinalForResponse(failure: Throwable) = failure is IOException && (failure !is ProtocolException || connection.doInput)

    private fun trackedHeaders(headers: Map<String?, List<String>>): Map<String, String> {
        val result = mutableMapOf<String, String>()
        headers.forEach { (name, values) ->
            if (name != null && configProvider.shouldTrackHttpHeader(name)) {
                result[name] = values.joinToString()
            }
        }
        return result
    }
}
