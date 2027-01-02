package sh.measure.android.httpurl

import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okhttp3.mockwebserver.SocketPolicy
import okhttp3.tls.HandshakeCertificates
import okhttp3.tls.HeldCertificate
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import org.mockito.Mockito.clearInvocations
import org.mockito.Mockito.mock
import org.mockito.Mockito.never
import org.mockito.Mockito.times
import org.mockito.kotlin.any
import org.mockito.kotlin.anyOrNull
import org.mockito.kotlin.argumentCaptor
import org.mockito.kotlin.eq
import org.mockito.kotlin.verify
import org.mockito.kotlin.whenever
import sh.measure.android.config.ConfigProvider
import sh.measure.android.events.EventType
import sh.measure.android.events.SignalProcessor
import sh.measure.android.fakes.FakeConfigProvider
import sh.measure.android.fakes.NoopLogger
import sh.measure.android.http.BodyRecorder.Companion.BODY_TRUNCATED_MESSAGE
import sh.measure.android.http.BodyRecorder.Companion.MAX_BODY_SIZE_BYTES
import sh.measure.android.okhttp.HttpClientName
import sh.measure.android.okhttp.HttpData
import sh.measure.android.utils.AndroidTimeProvider
import sh.measure.android.utils.TestClock
import java.io.ByteArrayOutputStream
import java.io.FileNotFoundException
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.ProtocolException
import java.net.URL
import javax.net.ssl.HttpsURLConnection
import kotlin.concurrent.thread

class HttpUrlConnectionEventCollectorTest {
    private val logger = NoopLogger()
    private val signalProcessor = mock<SignalProcessor>()
    private val clock = TestClock.create()
    private val timeProvider = AndroidTimeProvider(clock)
    private val configProvider = FakeConfigProvider()
    private val collector = HttpUrlConnectionEventCollectorImpl(
        logger,
        signalProcessor,
        timeProvider,
        configProvider,
    ).also { it.register() }

    private val server = MockWebServer()

    @After
    fun tearDown() {
        server.shutdown()
    }

    private fun jsonResponse(code: Int, body: String): MockResponse = MockResponse().setResponseCode(code).setBody(body)
        .addHeader("Content-Type", "application/json")

    private fun open(path: String = "/"): HttpURLConnection {
        val url = URL(server.url(path).toString())
        return collector.wrap(url.openConnection()) as HttpURLConnection
    }

    private fun verifyTracked(): HttpData {
        val captor = argumentCaptor<HttpData>()
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = any(),
            type = eq(EventType.HTTP),
            attributes = any(),
            userDefinedAttributes = any(),
            attachments = any(),
            threadName = anyOrNull(),
            sessionId = anyOrNull(),
            userTriggered = any(),
            isSampled = any(),
        )
        return captor.firstValue
    }

    private fun verifyNotTracked() {
        verify(signalProcessor, never()).track(
            data = any<HttpData>(),
            timestamp = any(),
            type = any(),
            attributes = any(),
            userDefinedAttributes = any(),
            attachments = any(),
            threadName = anyOrNull(),
            sessionId = anyOrNull(),
            userTriggered = any(),
            isSampled = any(),
        )
    }

    @Test
    fun `captures method url status timings client and ships event on stream close`() {
        server.enqueue(jsonResponse(200, "ok"))

        val conn = open("/path")
        conn.responseCode
        conn.inputStream.use { it.readBytes() }

        val data = verifyTracked()
        assertEquals("get", data.method)
        assertEquals(server.url("/path").toString(), data.url)
        assertEquals(200, data.status_code)
        assertEquals(HttpClientName.HTTP_URL_CONNECTION, data.client)
        assertEquals("ok", data.response_body)
    }

    @Test
    fun `captures request body when POST`() {
        server.enqueue(jsonResponse(201, "created"))

        val conn = open("/post")
        conn.requestMethod = "POST"
        conn.doOutput = true
        conn.setRequestProperty("Content-Type", "application/json")
        conn.outputStream.use { os: OutputStream ->
            os.write("hello".toByteArray())
        }
        conn.inputStream.use { it.readBytes() }

        val data = verifyTracked()
        assertEquals("post", data.method)
        assertEquals("hello", data.request_body)
        assertEquals("created", data.response_body)
    }

    @Test
    fun `captures status and error body on 4xx`() {
        server.enqueue(jsonResponse(404, "not found"))

        val conn = open("/missing")
        conn.responseCode
        try {
            conn.inputStream.use { it.readBytes() }
        } catch (_: Exception) {
            // expected — getInputStream throws on 4xx
        }
        conn.errorStream?.use { it.readBytes() }

        val data = verifyTracked()
        assertEquals(404, data.status_code)
        assertEquals("not found", data.response_body)
    }

    @Test
    fun `does not track when shouldTrackHttpEvent returns false`() {
        configProvider.shouldTrackHttpEventForUrl = false
        server.enqueue(MockResponse().setResponseCode(200).setBody("ignored"))

        val conn = open("/blocked")
        conn.responseCode
        conn.inputStream.use { it.readBytes() }

        verifyNotTracked()
    }

    @Test
    fun `does not track when collector is unregistered`() {
        collector.unregister()
        server.enqueue(MockResponse().setResponseCode(200).setBody("ok"))

        val conn = open("/x")
        conn.responseCode
        conn.inputStream.use { it.readBytes() }

        verifyNotTracked()
    }

    @Test
    fun `request body capture disabled by config`() {
        configProvider.shouldTrackHttpRequestBodyResult = false
        server.enqueue(jsonResponse(200, "ok"))

        val conn = open("/post")
        conn.requestMethod = "POST"
        conn.doOutput = true
        conn.setRequestProperty("Content-Type", "application/json")
        conn.outputStream.use { it.write("body".toByteArray()) }
        conn.inputStream.use { it.readBytes() }

        val data = verifyTracked()
        assertNull(data.request_body)
    }

    @Test
    fun `response body capture disabled by config`() {
        configProvider.shouldTrackHttpResponseBodyResult = false
        server.enqueue(jsonResponse(200, "hidden"))

        val conn = open("/x")
        conn.responseCode
        conn.inputStream.use { it.readBytes() }

        val data = verifyTracked()
        assertNull(data.response_body)
    }

    @Test
    fun `does not capture request body when content type is not json`() {
        server.enqueue(jsonResponse(200, "ok"))

        val conn = open("/post")
        conn.requestMethod = "POST"
        conn.doOutput = true
        conn.setRequestProperty("Content-Type", "application/octet-stream")
        conn.outputStream.use { it.write("hello".toByteArray()) }
        conn.inputStream.use { it.readBytes() }

        val data = verifyTracked()
        assertNull(data.request_body)
    }

    @Test
    fun `does not capture response body when content type is not json`() {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody("binary")
                .addHeader("Content-Type", "image/png"),
        )

        val conn = open("/x")
        conn.responseCode
        conn.inputStream.use { it.readBytes() }

        val data = verifyTracked()
        assertNull(data.response_body)
    }

    @Test
    fun `ships only once even after multiple terminal calls`() {
        server.enqueue(MockResponse().setResponseCode(200).setBody("ok"))

        val conn = open("/x")
        conn.responseCode
        conn.inputStream.use { it.readBytes() }
        conn.disconnect()

        verifyTracked() // times(1) inside
    }

    @Test
    fun `tracks a failure when another thread disconnects while waiting for the response`() {
        server.enqueue(MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE))

        val conn = open()
        var failure: IOException? = null
        val waiting = thread { failure = assertThrows(IOException::class.java) { conn.responseCode } }
        server.takeRequest()
        conn.disconnect()
        waiting.join()

        val data = verifyTracked()
        assertNull(data.status_code)
        assertEquals(failure!!.javaClass.name, data.failure_reason)
        assertEquals(failure!!.message, data.failure_description)
    }

    @Test
    fun `truncates oversized response body and appends marker`() {
        val big = ByteArray(MAX_BODY_SIZE_BYTES + 10) { 'a'.code.toByte() }
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(okio.Buffer().write(big))
                .addHeader("Content-Type", "application/json"),
        )

        val conn = open("/big")
        conn.responseCode
        conn.inputStream.use { it.readBytes() }

        val data = verifyTracked()
        val body = data.response_body!!
        assertTrue(body.endsWith(BODY_TRUNCATED_MESSAGE))
    }

    @Test
    fun `writes bytes to the connection without waiting for a flush`() {
        val real = mock<HttpURLConnection>()
        val sent = ByteArrayOutputStream()
        whenever(real.url).thenReturn(URL("http://example.com/"))
        whenever(real.outputStream).thenReturn(sent)
        val conn = collector.wrap(real) as HttpURLConnection

        conn.outputStream.write("unflushed".toByteArray())

        assertEquals("unflushed", sent.toString())
    }

    @Test
    fun `throws the original exception when a closed stream is used`() {
        val real = mock<HttpURLConnection>()
        val input = mock<InputStream>()
        val output = mock<OutputStream>()
        val readFailure = IOException("closed")
        val writeFailure = IOException("closed")
        whenever(real.url).thenReturn(URL("http://example.com/"))
        whenever(real.inputStream).thenReturn(input)
        whenever(real.outputStream).thenReturn(output)
        whenever(input.read()).thenThrow(readFailure)
        whenever(output.write(1)).thenThrow(writeFailure)
        val conn = collector.wrap(real) as HttpURLConnection

        val wrappedOutput = conn.outputStream
        val wrappedInput = conn.inputStream
        wrappedOutput.close()
        wrappedInput.close()

        assertSame(writeFailure, assertThrows(IOException::class.java) { wrappedOutput.write(1) })
        assertSame(readFailure, assertThrows(IOException::class.java) { wrappedInput.read() })
        assertNull(verifyTracked().failure_reason)
    }

    @Test
    fun `passes null arguments and return values through unchanged`() {
        val real = mock<HttpsURLConnection>()
        whenever(real.url).thenReturn(URL("https://example.com/"))
        val conn = collector.wrap(real) as HttpsURLConnection

        conn.requestMethod = null
        conn.setRequestProperty(null, null)
        conn.addRequestProperty(null, null)
        conn.hostnameVerifier = null
        conn.sslSocketFactory = null

        verify(real).requestMethod = null
        verify(real).setRequestProperty(null, null)
        verify(real).addRequestProperty(null, null)
        verify(real).hostnameVerifier = null
        verify(real).sslSocketFactory = null
        assertNull(conn.requestMethod)
        assertNull(conn.getRequestProperty(null))
        assertEquals(0, conn.getHeaderFieldInt(null, 1))
        assertEquals(0L, conn.getHeaderFieldLong(null, 1))
        assertEquals(0L, conn.getHeaderFieldDate(null, 1))
        assertNull(conn.cipherSuite)
        assertNull(conn.peerPrincipal)
        assertNull(conn.serverCertificates)
        assertNull(conn.hostnameVerifier)
        assertNull(conn.sslSocketFactory)
        assertNull(conn.inputStream)
        assertNull(conn.outputStream)
    }

    @Test
    fun `tracks one event for every method that waits for a response`() {
        responseCalls.forEach { (name, call) ->
            server.enqueue(jsonResponse(200, "ok"))

            val conn = open("/$name")
            call(conn)
            verifyNotTracked()
            conn.disconnect()

            val data = verifyTracked()
            assertEquals(name, server.url("/$name").toString(), data.url)
            assertEquals(name, 200, data.status_code)
            assertNull(name, data.failure_reason)
            clearInvocations(signalProcessor)
        }
    }

    @Test
    fun `tracks one event for every method that waits for a response when the connection fails`() {
        val url = server.url("/").toUrl()
        server.shutdown()
        responseCalls.forEach { (name, call) ->
            try {
                call(collector.wrap(url.openConnection()) as HttpURLConnection)
            } catch (_: IOException) {
                // Only some of these calls throw.
            }

            val data = verifyTracked()
            assertNull(name, data.status_code)
            assertEquals(name, "java.net.ConnectException", data.failure_reason)
            clearInvocations(signalProcessor)
        }
    }

    @Test
    fun `tracks a response without a body as soon as the status is read`() {
        listOf("GET" to 204, "GET" to 304, "HEAD" to 200).forEach { (method, code) ->
            server.enqueue(MockResponse().setResponseCode(code))

            val conn = open()
            conn.requestMethod = method
            conn.responseCode

            val data = verifyTracked()
            assertEquals(method.lowercase(), data.method)
            assertEquals(code, data.status_code)
            clearInvocations(signalProcessor)
        }
    }

    @Test
    fun `tracks the response body when it is read through getContent`() {
        server.enqueue(jsonResponse(200, "ok"))

        (open().content as InputStream).use { it.readBytes() }

        assertEquals("ok", verifyTracked().response_body)
    }

    @Test
    fun `does not track a failure when getInputStream throws for a 404`() {
        server.enqueue(jsonResponse(404, "missing"))

        val conn = open()
        assertThrows(FileNotFoundException::class.java) { conn.inputStream }
        conn.disconnect()

        val data = verifyTracked()
        assertEquals(404, data.status_code)
        assertNull(data.failure_reason)
    }

    @Test
    fun `tracks the error body and no failure for a 404`() {
        server.enqueue(jsonResponse(404, "missing"))

        val conn = open()
        assertThrows(FileNotFoundException::class.java) { conn.inputStream }
        conn.errorStream.use { it.readBytes() }

        val data = verifyTracked()
        assertEquals("missing", data.response_body)
        assertNull(data.failure_reason)
    }

    @Test
    fun `tracks status and failure when the connection drops while reading the body`() {
        server.enqueue(
            jsonResponse(200, "").setChunkedBody("a".repeat(100_000), 1_000)
                .setSocketPolicy(SocketPolicy.DISCONNECT_DURING_RESPONSE_BODY),
        )

        val stream = open().inputStream
        assertThrows(IOException::class.java) { stream.readBytes() }

        val data = verifyTracked()
        assertEquals(200, data.status_code)
        assertEquals("java.io.IOException", data.failure_reason)
        assertTrue(data.response_body!!.startsWith("aaa"))
    }

    @Test
    fun `tracks method as post when only doOutput is set`() {
        server.enqueue(jsonResponse(200, "ok"))

        val conn = open()
        conn.doOutput = true
        conn.outputStream.use { it.write(1) }
        conn.inputStream.use { it.readBytes() }

        assertEquals("post", verifyTracked().method)
    }

    @Test
    fun `tracks method as post when only doOutput is set and the connection fails`() {
        val url = server.url("/").toUrl()
        server.shutdown()

        val conn = collector.wrap(url.openConnection()) as HttpURLConnection
        conn.doOutput = true
        assertThrows(IOException::class.java) { conn.outputStream }

        assertEquals("post", verifyTracked().method)
    }

    @Test
    fun `tracks request headers`() {
        server.enqueue(jsonResponse(200, "ok"))

        val conn = open()
        conn.setRequestProperty("x-a", "1")
        conn.addRequestProperty("x-a", "2")
        conn.inputStream.use { it.readBytes() }

        assertEquals(setOf("1", "2"), verifyTracked().request_headers!!["x-a"]!!.split(", ").toSet())
    }

    @Test
    fun `does not track a connection that was never used`() {
        open().disconnect()

        verifyNotTracked()
    }

    @Test
    fun `does not track when unregistered before the call ends`() {
        server.enqueue(jsonResponse(200, "ok"))

        val stream = open().inputStream
        collector.unregister()
        stream.close()

        verifyNotTracked()
    }

    @Test
    fun `does not track a failure when a write fails but the server responds`() {
        val real = mock<HttpURLConnection>()
        val output = mock<OutputStream>()
        whenever(real.url).thenReturn(URL("http://example.com/"))
        whenever(real.outputStream).thenReturn(output)
        whenever(output.write(1)).thenThrow(IOException("broken pipe"))
        whenever(real.responseCode).thenReturn(413)
        val conn = collector.wrap(real) as HttpURLConnection

        assertThrows(IOException::class.java) { conn.outputStream.write(1) }
        conn.responseCode
        conn.disconnect()

        val data = verifyTracked()
        assertEquals(413, data.status_code)
        assertNull(data.failure_reason)
    }

    @Test
    fun `tracks the response after getOutputStream fails because doOutput is false`() {
        server.enqueue(jsonResponse(200, "ok"))

        val conn = open()
        assertThrows(ProtocolException::class.java) { conn.outputStream }
        conn.doOutput = false
        conn.inputStream.use { it.readBytes() }

        val data = verifyTracked()
        assertEquals(200, data.status_code)
        assertNull(data.failure_reason)
    }

    @Test
    fun `tracks one event for every method that waits for a response when there are too many redirects`() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) = MockResponse().setResponseCode(302).setHeader("Location", "/")
        }
        responseCalls.forEach { (name, call) ->
            try {
                call(open())
            } catch (_: IOException) {
                // Only some of these calls throw.
            }

            assertEquals(name, "java.net.ProtocolException", verifyTracked().failure_reason)
            clearInvocations(signalProcessor)
        }
    }

    @Test
    fun `tracks the failure when a HEAD request has too many redirects`() {
        // Android keeps the last redirect after it gives up. The desktop JDK does not.
        val real = mock<HttpURLConnection>()
        whenever(real.url).thenReturn(URL("http://example.com/"))
        whenever(real.requestMethod).thenReturn("HEAD")
        whenever(real.doInput).thenReturn(true)
        whenever(real.responseCode).thenThrow(ProtocolException("too many")).thenReturn(302)
        val conn = collector.wrap(real) as HttpURLConnection

        assertThrows(ProtocolException::class.java) { conn.responseCode }

        val data = verifyTracked()
        assertEquals(302, data.status_code)
        assertEquals("java.net.ProtocolException", data.failure_reason)
    }

    @Test
    fun `tracks the response after getInputStream fails because doInput is false`() {
        server.enqueue(jsonResponse(200, "ok"))

        val conn = open()
        conn.doInput = false
        assertThrows(ProtocolException::class.java) { conn.inputStream }
        conn.doInput = true
        conn.inputStream.use { it.readBytes() }

        val data = verifyTracked()
        assertEquals(200, data.status_code)
        assertNull(data.failure_reason)
    }

    @Test
    fun `tracks only the bytes the app read or skipped`() {
        server.enqueue(jsonResponse(200, "abcdef"))

        open().inputStream.use {
            it.read()
            it.skip(2)
            it.read()
        }

        assertEquals("abcd", verifyTracked().response_body)
    }

    @Test
    fun `does not track a compressed response body`() {
        server.enqueue(jsonResponse(200, "zipped").setHeader("Content-Encoding", "gzip"))

        open().inputStream.use { it.readBytes() }

        assertNull(verifyTracked().response_body)
    }

    @Test
    fun `returns the response and tracks the event when the SDK throws`() {
        val configProvider = mock<ConfigProvider>()
        whenever(configProvider.shouldTrackHttpEvent(any())).thenReturn(true)
        whenever(configProvider.shouldTrackHttpRequestBody(any())).thenThrow(IllegalStateException())
        whenever(configProvider.shouldTrackHttpResponseBody(any())).thenThrow(IllegalStateException())
        val collector = HttpUrlConnectionEventCollectorImpl(logger, signalProcessor, timeProvider, configProvider)
        collector.register()
        server.enqueue(jsonResponse(200, "ok"))

        val conn = collector.wrap(server.url("/").toUrl().openConnection()) as HttpURLConnection

        assertEquals("ok", conn.inputStream.use { it.readBytes() }.decodeToString())
        assertEquals(200, verifyTracked().status_code)
    }

    @Test
    fun `returns the original connection when the SDK throws`() {
        val configProvider = mock<ConfigProvider>()
        whenever(configProvider.shouldTrackHttpEvent(any())).thenThrow(IllegalStateException())
        val collector = HttpUrlConnectionEventCollectorImpl(logger, signalProcessor, timeProvider, configProvider)
        collector.register()
        val real = server.url("/").toUrl().openConnection()

        assertSame(real, collector.wrap(real))
    }

    @Test
    fun `tracks https requests`() {
        val certificate = HeldCertificate.Builder().addSubjectAlternativeName("localhost").build()
        val serverCertificates = HandshakeCertificates.Builder().heldCertificate(certificate).build()
        val clientCertificates = HandshakeCertificates.Builder().addTrustedCertificate(certificate.certificate).build()
        server.useHttps(serverCertificates.sslSocketFactory(), false)
        server.enqueue(jsonResponse(201, "created"))

        val conn = collector.wrap(URL("https://localhost:${server.port}/").openConnection()) as HttpsURLConnection
        conn.sslSocketFactory = clientCertificates.sslSocketFactory()
        conn.doOutput = true
        conn.setRequestProperty("Content-Type", "application/json")
        conn.outputStream.use { it.write("request".toByteArray()) }
        conn.inputStream.use { it.readBytes() }

        val data = verifyTracked()
        assertEquals("post", data.method)
        assertEquals(201, data.status_code)
        assertEquals("request", data.request_body)
        assertEquals("created", data.response_body)
        assertEquals("request", server.takeRequest().body.readUtf8())
    }

    private val responseCalls: Map<String, (HttpURLConnection) -> Unit> = mapOf(
        "getResponseCode" to { it.responseCode },
        "getResponseMessage" to { it.responseMessage },
        "getInputStream" to { it.inputStream },
        "getContent" to { it.content },
        "getContentWithTypes" to { it.getContent(arrayOf(InputStream::class.java)) },
        "getContentLength" to { it.contentLength },
        "getContentLengthLong" to { it.contentLengthLong },
        "getContentType" to { it.contentType },
        "getContentEncoding" to { it.contentEncoding },
        "getExpiration" to { it.expiration },
        "getDate" to { it.date },
        "getLastModified" to { it.lastModified },
        "getHeaderField" to { it.getHeaderField("x") },
        "getHeaderFieldAt" to { it.getHeaderField(0) },
        "getHeaderFieldKey" to { it.getHeaderFieldKey(0) },
        "getHeaderFields" to { it.headerFields },
        "getHeaderFieldInt" to { it.getHeaderFieldInt("x", 0) },
        "getHeaderFieldLong" to { it.getHeaderFieldLong("x", 0) },
        "getHeaderFieldDate" to { it.getHeaderFieldDate("x", 0) },
    )
}
