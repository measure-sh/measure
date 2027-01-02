package sh.measure.android

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import okhttp3.Cache
import okhttp3.Call
import okhttp3.Callback
import okhttp3.Connection
import okhttp3.EventListener
import okhttp3.Headers.Companion.headersOf
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okhttp3.mockwebserver.SocketPolicy
import okhttp3.tls.HandshakeCertificates
import okhttp3.tls.HeldCertificate
import okio.Buffer
import okio.BufferedSink
import okio.GzipSink
import okio.buffer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import sh.measure.android.config.ConfigProvider
import sh.measure.android.events.SignalProcessor
import sh.measure.android.httpurl.HttpUrlConnectionEventCollectorImpl
import sh.measure.android.logger.AndroidLogger
import sh.measure.android.okhttp.HttpData
import sh.measure.android.okhttp.MeasureOkHttpApplicationInterceptor
import sh.measure.android.okhttp.OkHttpEventCollectorImpl
import sh.measure.android.okhttp.OkHttpEventListener
import sh.measure.android.utils.AndroidSystemClock
import sh.measure.android.utils.AndroidTimeProvider
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.lang.reflect.Proxy
import java.net.HttpURLConnection
import java.net.InetSocketAddress
import java.net.URL
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import javax.net.ssl.HttpsURLConnection

/**
 * Runs the same requests with and without the SDK, and checks that the app and its server can't
 * tell the difference. The SDK must also send one correct event for each request.
 */
@RunWith(AndroidJUnit4::class)
class HttpTrafficTest {
    private val problems = mutableListOf<String>()
    private val events = CopyOnWriteArrayList<HttpData>()
    private val signalProcessor = Proxy.newProxyInstance(
        javaClass.classLoader,
        arrayOf(SignalProcessor::class.java),
    ) { _, _, args ->
        args?.filterIsInstance<HttpData>()?.forEach { events.add(it) }
        null
    } as SignalProcessor

    private var recordBodies = true
    private val configProvider = object : ConfigProvider by FakeConfigProvider() {
        override fun shouldTrackHttpEvent(url: String) = true
        override fun shouldTrackHttpRequestBody(url: String) = recordBodies
        override fun shouldTrackHttpResponseBody(url: String) = recordBodies
    }

    private val logger = AndroidLogger(true)
    private val timeProvider = AndroidTimeProvider(AndroidSystemClock())
    private val connections = HttpUrlConnectionEventCollectorImpl(logger, signalProcessor, timeProvider, configProvider)
        .apply { register() }
    private val okHttp = OkHttpEventCollectorImpl(logger, signalProcessor, timeProvider, configProvider)
        .apply { register() }

    private val certificate = HeldCertificate.Builder().addSubjectAlternativeName("localhost").rsa2048().build()
    private val serverCertificates = HandshakeCertificates.Builder().heldCertificate(certificate).build()
    private val clientCertificates = HandshakeCertificates.Builder().addTrustedCertificate(certificate.certificate).build()

    private val large = buildString { while (length < 1_000_000) append("item-").append(length).append(',') }
    private val json = "application/json".toMediaType()

    private class Scenario<T>(val name: String, val path: String, val event: String, val bodies: String, val run: (T) -> String)

    private fun respond(request: RecordedRequest, flakyRequests: AtomicInteger): MockResponse {
        val response = MockResponse().setHeader("Content-Type", "application/json")
        return when (request.path) {
            "/large" -> response.setBody(large)
            "/chunked" -> response.setChunkedBody(large, 5_000)
            "/tiny-chunks" -> response.setChunkedBody(large.take(300_000), 20)
            "/slow" -> response.setBody("firstlater").throttleBody(5, 1, TimeUnit.SECONDS)
            "/gzip" -> {
                val zipped = Buffer()
                GzipSink(zipped).buffer().use { it.writeUtf8(large) }
                response.setHeader("Content-Encoding", "gzip").setBody(zipped)
            }
            "/redirect" -> response.setResponseCode(302).setHeader("Location", "/ok")
            "/redirect-forever" -> response.setResponseCode(302).setHeader("Location", "/redirect-forever")
            "/redirect-post" -> response.setResponseCode(307).setHeader("Location", "/ok")
            "/missing" -> response.setResponseCode(404).setBody("missing")
            "/error" -> response.setResponseCode(500).setBody("error")
            "/empty" -> MockResponse().setResponseCode(204)
            "/drop" -> response.setBody(large).setSocketPolicy(SocketPolicy.DISCONNECT_DURING_RESPONSE_BODY)
            "/silent" -> response.setSocketPolicy(SocketPolicy.NO_RESPONSE)
            "/hang-up" -> response.setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST)
            "/flaky" -> {
                val isSecond = flakyRequests.incrementAndGet() == 2
                response.setBody("ok").setSocketPolicy(if (isSecond) SocketPolicy.DISCONNECT_AFTER_REQUEST else SocketPolicy.KEEP_OPEN)
            }
            "/cached" -> response.setBody("cached").setHeader("Cache-Control", "max-age=60")
            "/trailers" -> response.setBody("ok").setTrailers(headersOf("x-trailer", "last"))
            else -> response.setBody("{\"ok\":true}")
        }
    }

    /**
     * Runs [request] against a new server and returns everything the app and the server saw.
     */
    private fun observe(path: String, useTls: Boolean, protocols: List<Protocol>, request: (URL) -> String): String {
        val server = MockWebServer()
        val flakyRequests = AtomicInteger()
        server.protocols = protocols
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) = respond(request, flakyRequests)
        }
        if (useTls) server.useHttps(serverCertificates.sslSocketFactory(), false)
        val url = server.url(path).toUrl()
        if (path == "/refused") server.shutdown()
        val app = try {
            request(url)
        } catch (e: Throwable) {
            e.describe()
        }
        val received = List(server.requestCount) { server.takeRequest() }.map {
            "${it.requestLine} ${it.headers.toList().filter { (name, _) -> name != "Host" }} ${it.bodySize} ${it.body.readUtf8().hashCode()}"
        }
        server.shutdown()
        // Whether a cancelled HTTP/2 request reaches the server depends on timing.
        val seenByServer = if (path == "/cancelled") "" else received
        return "app: $app\nserver: $seenByServer".replace(url.port.toString(), "PORT")
    }

    private fun Throwable.describe() = "$javaClass $message".replace(Regex("@[0-9a-f]+|after \\d+ms"), "")

    private fun check(name: String, scenario: Scenario<*>, plain: String, withSdk: String) {
        if (plain != withSdk) problems += "$name\n  without: $plain\n  with: $withSdk"
        val actual = events.joinToString { event ->
            val failure = if (event.failure_reason == null) "" else " failed"
            val bodies = listOf(event.request_body, event.response_body).joinToString(" ") { body ->
                if (body != null && body.length > 100) "${body.length} chars" else "$body"
            }
            "${event.method} ${event.status_code}$failure, $bodies"
        }
        val bodies = if (recordBodies) scenario.bodies else "null null"
        val expected = if (scenario.event == noEvent) "" else "${scenario.event}, $bodies"
        if (actual != expected) problems += "$name\n  expected event: $expected\n  actual event: $actual"
        events.clear()
    }

    private fun checkConnections(useTls: Boolean) {
        connectionScenarios.forEach { scenario ->
            listOf(true, false).forEach { isRecording ->
                recordBodies = isRecording
                val name = "${scenario.name}, tls=$useTls, recording=$isRecording"
                val (plain, wrapped) = listOf(false, true).map { withSdk ->
                    observe(scenario.path, useTls, listOf(Protocol.HTTP_1_1)) { url ->
                        val real = url.openConnection()
                        val connection = (if (withSdk) connections.wrap(real) else real) as HttpURLConnection
                        if (useTls) (connection as HttpsURLConnection).sslSocketFactory = clientCertificates.sslSocketFactory()
                        connection.readTimeout = 2_000
                        scenario.run(connection)
                    }
                }
                check(name, scenario, plain, wrapped)
            }
        }
    }

    private fun checkOkHttp(useTls: Boolean, protocols: List<Protocol>) {
        okHttpScenarios.forEach { scenario ->
            if (scenario.path == "/trailers" && Protocol.HTTP_2 !in protocols) return@forEach
            // Sharing one connection makes an HTTP/2 server hang up on requests in a different way.
            if (scenario.path == "/flaky" && Protocol.HTTP_2 in protocols) return@forEach
            listOf(true, false).forEach { isRecording ->
                recordBodies = isRecording
                val name = "${scenario.name}, tls=$useTls, $protocols, recording=$isRecording"
                val (plain, wrapped) = listOf(false, true).map { withSdk ->
                    val callbacks = CallbackNames()
                    val builder = OkHttpClient.Builder()
                        .protocols(protocols)
                        .readTimeout(2, TimeUnit.SECONDS)
                        .cache(Cache(newFolder(), 10_000_000))
                        .sslSocketFactory(clientCertificates.sslSocketFactory(), clientCertificates.trustManager)
                    if (withSdk) {
                        builder.eventListener(OkHttpEventListener(okHttp, callbacks))
                            .addInterceptor(MeasureOkHttpApplicationInterceptor(okHttp))
                    } else {
                        builder.eventListener(callbacks)
                    }
                    val client = builder.build()
                    val result = observe(scenario.path, useTls, protocols) { url ->
                        scenario.run(OkHttpRun(client, Request.Builder().url(url).build()) { events.clear() })
                    }
                    client.dispatcher.executorService.shutdown()
                    client.connectionPool.evictAll()
                    "$result\nlistener: ${callbacks.names}"
                }
                check(name, scenario, plain, wrapped)
            }
        }
    }

    @After
    fun reportProblems() = assertEquals("", problems.joinToString("\n"))

    private fun newFolder(): File {
        val root = InstrumentationRegistry.getInstrumentation().targetContext.cacheDir
        return File.createTempFile("http", null, root).apply {
            delete()
            mkdir()
            deleteOnExit()
        }
    }

    @Test
    fun connectionsOverHttp() = checkConnections(useTls = false)

    @Test
    fun connectionsOverHttps() = checkConnections(useTls = true)

    @Test
    fun okHttpOverHttp() = checkOkHttp(useTls = false, listOf(Protocol.HTTP_1_1))

    @Test
    fun okHttpOverHttps() = checkOkHttp(useTls = true, listOf(Protocol.HTTP_1_1))

    @Test
    fun okHttpOverHttp2() = checkOkHttp(useTls = true, listOf(Protocol.HTTP_2, Protocol.HTTP_1_1))

    @Test
    fun parallelOkHttpCallsGiveOneEventEach() {
        val server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) = MockResponse().setBody("ok")
        }
        val client = OkHttpClient.Builder()
            .eventListener(okHttp)
            .addInterceptor(MeasureOkHttpApplicationInterceptor(okHttp))
            .build()
        val url = server.url("/")
        val threads = List(16) {
            Thread {
                repeat(60) { client.newCall(Request.Builder().url(url).build()).execute().use { it.body!!.string() } }
            }.apply { start() }
        }
        threads.forEach { it.join() }
        server.shutdown()

        assertEquals(960, events.size)
    }

    private fun InputStream.text() = use { it.readBytes() }.decodeToString()

    private fun String.short() = "$length chars, hash ${hashCode()}"

    private fun attempt(block: () -> Any?): String = try {
        "${block()}"
    } catch (e: Throwable) {
        e.describe()
    }

    private fun HttpURLConnection.preparePost(contentType: String = "application/json") = apply {
        requestMethod = "POST"
        doOutput = true
        setRequestProperty("Content-Type", contentType)
    }

    private val cut = "262188 chars"

    private val noEvent = "none"

    private val connectionScenarios: List<Scenario<HttpURLConnection>> = buildList {
        fun add(name: String, path: String, event: String, bodies: String, run: (HttpURLConnection) -> String) = add(Scenario(name, path, event, bodies, run))

        add("read all", "/ok", "get 200", "null {\"ok\":true}") { it.inputStream.text() }
        add("read byte by byte", "/ok", "get 200", "null {\"ok\":true}") { c ->
            c.inputStream.use { input -> generateSequence { input.read().takeIf { it != -1 } }.toList().toString() }
        }
        add("large", "/large", "get 200", "null $cut") { it.inputStream.text().short() }
        add("chunked", "/chunked", "get 200", "null $cut") { it.inputStream.text().short() }
        add("tiny chunks", "/tiny-chunks", "get 200", "null $cut") { it.inputStream.text().short() }
        add("slow response", "/slow", "get 200", "null firstlater") { c ->
            val input = c.inputStream
            val start = System.nanoTime()
            val first = ByteArray(5).also { input.read(it) }.decodeToString()
            val isEarly = System.nanoTime() - start < TimeUnit.MILLISECONDS.toNanos(700)
            "$first $isEarly ${input.text()}"
        }
        add("gzip", "/gzip", "get 200", "null $cut") { it.inputStream.text().short() }
        add("gzip unzipped by the app", "/gzip", "get 200", "null null") { c ->
            c.setRequestProperty("Accept-Encoding", "gzip")
            "${c.inputStream.use { it.readBytes() }.contentHashCode()}"
        }
        add("skip bytes", "/ok", "get 200", "null {\"ok\":tru") { c ->
            c.inputStream.use { "${it.read()} ${it.skip(7)} ${it.read()}" }
        }
        add("close without reading", "/ok", "get 200", "null null") { c ->
            c.inputStream.close()
            "${c.responseCode}"
        }
        add("read after close", "/ok", "get 200", "null null") { c ->
            val input = c.inputStream
            input.close()
            input.close()
            attempt { input.read() } + attempt { input.read(ByteArray(4)) } + attempt { input.available() }
        }
        add("call getInputStream twice", "/ok", "get 200", "null {\"ok\":true}") { c ->
            "${c.inputStream.read()} ${c.inputStream.text()}"
        }
        add("disconnect then read", "/large", "get 200", "null i") { c ->
            val input = c.inputStream
            input.read()
            c.disconnect()
            attempt { input.readBytes().size }.substringBefore(' ')
        }
        add("getContent", "/ok", "get 200", "null {\"ok\":true}") { (it.content as InputStream).text() }
        add("getContent with types", "/ok", "get 200", "null {\"ok\":true}") { c ->
            (c.getContent(arrayOf(String::class.java, InputStream::class.java)) as InputStream).text()
        }
        add("read status only", "/ok", noEvent, "") { "${it.responseCode} ${it.responseMessage}" }
        add("status then disconnect", "/ok", "get 200", "null null") { c -> "${c.responseCode}".also { c.disconnect() } }
        add("read headers then disconnect", "/ok", "get 200", "null null") { c ->
            val fields = c.headerFields.filterKeys { it == null || !it.startsWith("X-Android") }
            "$fields ${c.contentType} ${c.contentLength} ${c.getHeaderFieldInt("Content-Length", 0)} ${c.contentEncoding}".also { c.disconnect() }
        }
        add("404, getInputStream then getErrorStream", "/missing", "get 404", "null missing") { c ->
            attempt { c.inputStream } + c.errorStream.text()
        }
        add("404, getInputStream only", "/missing", noEvent, "") { c -> attempt { c.inputStream } }
        add("500, status then error body", "/error", "get 500", "null error") { "${it.responseCode} ${it.errorStream.text()}" }
        add("getErrorStream for a 200", "/ok", noEvent, "") { "${it.errorStream}" }
        add("204 response", "/empty", "get 204", "null null") { "${it.responseCode} ${it.inputStream.text()}" }
        add("HEAD request", "/ok", "head 200", "null null") { c ->
            c.requestMethod = "HEAD"
            "${c.responseCode} ${c.inputStream.text()}"
        }
        add("redirect", "/redirect", "get 200", "null {\"ok\":true}") { "${it.inputStream.text()} ${it.url.path}" }
        add("redirect of a post", "/redirect", "post 200", "{} {\"ok\":true}") { c ->
            c.preparePost().outputStream.use { it.write("{}".toByteArray()) }
            "${c.inputStream.text()} ${c.requestMethod}"
        }
        add("redirect not followed", "/redirect", "get 302", "null null") { c ->
            c.instanceFollowRedirects = false
            "${c.responseCode}".also { c.disconnect() }
        }
        add("endless redirect", "/redirect-forever", "get 302 failed", "null null") { c -> attempt { c.inputStream } }
        add("endless redirect of a HEAD request", "/redirect-forever", "head 302 failed", "null null") { c ->
            c.requestMethod = "HEAD"
            attempt { c.responseCode }
        }
        add("connection drops while reading", "/drop", "get 200 failed", "null $cut") { c ->
            val input = c.inputStream
            "${c.responseCode} ${attempt { input.readBytes() }.substringBefore(' ')}"
        }
        add("server closes without responding", "/hang-up", "get null failed", "null null") { c ->
            c.setRequestProperty("Connection", "close")
            attempt { c.responseCode }.substringBefore(' ')
        }
        add("another thread disconnects while waiting", "/silent", "get null failed", "null null") { c ->
            val cancelling = Thread {
                Thread.sleep(300)
                c.disconnect()
            }.apply { start() }
            attempt { c.responseCode }.also { cancelling.join() }
        }
        add("read timeout", "/silent", "get null failed", "null null") { c ->
            c.readTimeout = 300
            attempt { c.responseCode }.split(" ")[1]
        }
        add("connection refused, connect", "/refused", "get null failed", "null null") { c -> attempt { c.connect() } }
        add("connection refused, getResponseCode", "/refused", "get null failed", "null null") { c -> attempt { c.responseCode } + attempt { c.responseCode } }
        add("connection refused, getInputStream", "/refused", "get null failed", "null null") { c -> attempt { c.inputStream } }
        add("connection refused, getHeaderField", "/refused", "get null failed", "null null") { "${it.getHeaderField("x")} ${it.headerFields}" }
        add("connection refused, getErrorStream", "/refused", "get null failed", "null null") { "${it.errorStream}" }
        add("connection refused, getOutputStream", "/refused", "post null failed", "null null") { c -> attempt { c.preparePost().outputStream } }
        add("connection refused, only doOutput set", "/refused", "post null failed", "null null") { c ->
            c.doOutput = true
            attempt { c.responseCode }
        }
        listOf(13, 8_191, 8_192, 20_000).forEach { size ->
            val recorded = if (size > 100) "$size chars" else "a".repeat(size)
            add("post $size bytes without flush or close", "/ok", "post 200", "$recorded {\"ok\":true}") { c ->
                c.preparePost().outputStream.write("a".repeat(size).toByteArray())
                c.inputStream.text()
            }
            add("post $size bytes of a fixed length without close", "/ok", "post 200", "$recorded {\"ok\":true}") { c ->
                c.preparePost().setFixedLengthStreamingMode(size)
                c.outputStream.write("a".repeat(size).toByteArray())
                c.inputStream.text()
            }
        }
        add("post in chunks", "/ok", "post 200", "$cut {\"ok\":true}") { c ->
            c.preparePost().setChunkedStreamingMode(1_000)
            c.outputStream.use { it.write(large.toByteArray()) }
            c.inputStream.text()
        }
        add("post byte by byte", "/ok", "post 200", "{} {\"ok\":true}") { c ->
            c.preparePost().outputStream.use {
                it.write('{'.code)
                it.write('}'.code)
            }
            c.inputStream.text()
        }
        add("post fewer bytes than the fixed length", "/ok", "post null failed", "a null") { c ->
            c.preparePost().setFixedLengthStreamingMode(5)
            val output = c.outputStream
            output.write('a'.code)
            attempt { output.close() }.also { c.disconnect() }
        }
        add("only doOutput set", "/ok", "post 200", "null {\"ok\":true}") { c ->
            c.doOutput = true
            "${c.inputStream.text()} ${c.requestMethod}"
        }
        add("write after closing the stream", "/ok", "post 200", "null {\"ok\":true}") { c ->
            val output = c.preparePost().outputStream
            output.close()
            attempt { output.write(1) } + attempt { output.flush() } + c.inputStream.text()
        }
        add("getOutputStream after the response", "/ok", "post 200", "null null") { c ->
            c.preparePost()
            "${c.responseCode} ${attempt { c.outputStream }}".also { c.disconnect() }
        }
        add("getOutputStream without doOutput", "/ok", "get 200", "null {\"ok\":true}") { c ->
            attempt { c.outputStream } + c.inputStream.text()
        }
        add("put", "/ok", "put 200", "{} {\"ok\":true}") { c ->
            c.preparePost().requestMethod = "PUT"
            c.outputStream.use { it.write("{}".toByteArray()) }
            c.inputStream.text()
        }
        add("request headers", "/ok", "get 200", "null null") { c ->
            c.setRequestProperty("x-a", "1")
            c.addRequestProperty("x-a", "2")
            c.setRequestProperty("x-b", null)
            "${c.requestProperties} ${c.getRequestProperty("x-a")} ${c.responseCode} ${attempt { c.requestProperties }}".also { c.disconnect() }
        }
        add("null arguments and invalid calls", "/ok", "get 200", "null null") { c ->
            listOf<() -> Any?>(
                { c.requestMethod = null },
                { c.requestMethod = "BREW" },
                { c.setRequestProperty(null, "x") },
                { c.addRequestProperty(null, "x") },
                { c.getRequestProperty(null) },
                { c.setChunkedStreamingMode(-5) },
                { c.setFixedLengthStreamingMode(-5) },
                { c.getHeaderField(null) },
                { c.getHeaderFieldInt(null, 1) },
                { c.getHeaderFieldDate(null, 1) },
                { c.setRequestProperty("late", "x") },
                { c.doOutput = true },
                { (c as? HttpsURLConnection)?.hostnameVerifier = null },
                { (c as? HttpsURLConnection)?.sslSocketFactory = null },
                { (c as? HttpsURLConnection)?.cipherSuite },
                { (c as? HttpsURLConnection)?.serverCertificates?.size },
            ).joinToString { attempt(it) }.also { c.disconnect() }
        }
    }

    private class OkHttpRun(val client: OkHttpClient, val request: Request, val ignoreEventsSoFar: () -> Unit) {
        fun execute(request: Request = this.request): Response = client.newCall(request).execute()

        fun text(request: Request = this.request): String = execute(request).use { "${it.code} ${it.body!!.string()}" }
    }

    private val okHttpScenarios: List<Scenario<OkHttpRun>> = buildList {
        fun add(name: String, path: String, event: String, bodies: String, run: (OkHttpRun) -> String) = add(Scenario(name, path, event, bodies, run))

        add("read all", "/ok", "get 200", "null {\"ok\":true}") { it.text() }
        add("large", "/large", "get 200", "null $cut") { it.text().short() }
        add("chunked", "/chunked", "get 200", "null $cut") { it.text().short() }
        add("tiny chunks", "/tiny-chunks", "get 200", "null $cut") { it.text().short() }
        add("slow response", "/slow", "get 200", "null firstlater") { run ->
            run.execute().use { response ->
                val start = System.nanoTime()
                val first = response.body!!.source().readUtf8(5)
                val isEarly = System.nanoTime() - start < TimeUnit.MILLISECONDS.toNanos(700)
                "$first $isEarly ${response.body!!.string()}"
            }
        }
        add("gzip", "/gzip", "get 200", "null $cut") { it.text().short() }
        add("gzip unzipped by the app", "/gzip", "get 200", "null null") { run ->
            val request = run.request.newBuilder().header("Accept-Encoding", "gzip").build()
            run.execute(request).use { it.body!!.byteString().md5().hex() }
        }
        add("close without reading", "/ok", "get 200", "null null") { run -> run.execute().use { "${it.code}" } }
        add("read the whole body without closing", "/ok", "get 200", "null {\"ok\":true}") { run ->
            run.execute().body!!.source().readUtf8(11)
        }
        add("close a large body without reading", "/large", "get 200", "null null") { run -> run.execute().use { "${it.code}" } }
        add("read after close", "/ok", "get 200", "null null") { run ->
            val response = run.execute()
            response.close()
            response.close()
            attempt { response.body!!.string() } + attempt { response.body!!.source().readByte() }
        }
        add("peek then read", "/ok", "get 200", "null {\"ok\":true}") { run ->
            run.execute().use { "${it.peekBody(4).string()} ${it.body!!.string()}" }
        }
        add("buffer everything then read", "/large", "get 200", "null $cut") { run ->
            run.execute().use {
                val source = it.body!!.source()
                source.request(Long.MAX_VALUE)
                "${source.buffer.size} ${source.buffer.clone().readUtf8().hashCode()} ${it.body!!.string().short()}"
            }
        }
        add("404 response", "/missing", "get 404", "null missing") { it.text() }
        add("500, body not read", "/error", "get 500", "null null") { run -> run.execute().use { "${it.code}" } }
        add("204 response", "/empty", "get 204", "null null") { it.text() }
        add("HEAD request", "/ok", "head 200", "null null") { it.text(it.request.newBuilder().head().build()) }
        add("redirect", "/redirect", "get 200", "null {\"ok\":true}") { run ->
            run.execute().use { "${it.request.url.encodedPath} ${it.priorResponse?.code} ${it.body!!.string()}" }
        }
        add("connection drops while reading", "/drop", "get 200 failed", "null $cut") { run ->
            run.execute().use { "${it.code} ${attempt { it.body!!.string() }.substringBefore(' ')}" }
        }
        add("retry after a dropped connection", "/flaky", "get 200", "null ok") { run ->
            val first = run.text()
            run.ignoreEventsSoFar()
            first + run.text()
        }
        add("server closes without responding", "/hang-up", "get null failed", "null null") { run -> attempt { run.text() }.substringBefore(' ') }
        add("read timeout", "/silent", "get null failed", "null null") { run ->
            val client = run.client.newBuilder().readTimeout(300, TimeUnit.MILLISECONDS).build()
            attempt { client.newCall(run.request).execute() }.split(" ")[1]
        }
        add("failed retry handled by an interceptor", "/error", "get null failed", "null null") { run ->
            val client = run.client.newBuilder()
                .readTimeout(300, TimeUnit.MILLISECONDS)
                .addInterceptor { chain ->
                    val error = chain.proceed(chain.request())
                    error.close()
                    try {
                        chain.proceed(chain.request().newBuilder().url(run.request.url.resolve("/silent")!!).build())
                    } catch (_: IOException) {
                        error.newBuilder().code(200).body("{}".toResponseBody(json)).build()
                    }
                }
                .build()
            client.newCall(run.request).execute().use { "${it.code} ${it.body!!.string()}" }
        }
        add("connection refused", "/refused", "get null failed", "null null") { run -> attempt { run.text() }.substringBefore(' ') }
        add("cancelled while reading", "/slow", "get 200 failed", "null first") { run ->
            val call = run.client.newCall(run.request)
            val response = call.execute()
            response.body!!.source().readUtf8(5)
            call.cancel()
            attempt { response.body!!.string() }.substringBefore(' ')
        }
        add("cached response", "/cached", "get 200", "null cached") { run ->
            val first = run.text()
            run.ignoreEventsSoFar()
            first + run.execute().use { "${it.cacheResponse?.code} ${it.networkResponse?.code} ${it.body!!.string()}" }
        }
        add("post", "/ok", "post 200", "{} {\"ok\":true}") { run ->
            val request = run.request.newBuilder().post("{}".toRequestBody(json)).build()
            run.execute(request).use { "${it.request === request} ${it.request.body === request.body} ${it.body!!.string()}" }
        }
        add("large post", "/ok", "post 200", "$cut {\"ok\":true}") { run ->
            run.text(run.request.newBuilder().post(large.toRequestBody(json)).build())
        }
        add("post repeated after a redirect", "/redirect-post", "post 200", "{} {\"ok\":true}") { run ->
            run.text(run.request.newBuilder().post("{}".toRequestBody(json)).build())
        }
        add("one-shot post of unknown length", "/ok", "post 200", "{} {\"ok\":true}") { run ->
            val writes = AtomicInteger()
            val body = object : RequestBody() {
                override fun contentType() = json
                override fun isOneShot() = true
                override fun writeTo(sink: BufferedSink) {
                    if (writes.incrementAndGet() > 1) throw IOException("written twice")
                    sink.writeUtf8("{").flush()
                    sink.writeUtf8("}")
                }
            }
            run.text(run.request.newBuilder().post(body).build()) + writes.get()
        }
        add("post body written to a Buffer by an interceptor", "/ok", "post 200", "{} {\"ok\":true}") { run ->
            val isBuffer = mutableListOf<Boolean>()
            val body = object : RequestBody() {
                override fun contentType() = json
                override fun writeTo(sink: BufferedSink) {
                    isBuffer.add(sink is Buffer)
                    sink.writeUtf8("{}")
                }
            }
            val client = run.client.newBuilder()
                .addNetworkInterceptor { chain ->
                    chain.request().body!!.writeTo(Buffer())
                    chain.proceed(chain.request())
                }
                .build()
            client.newCall(run.request.newBuilder().post(body).build()).execute().use { "${it.code} ${it.body!!.string()} $isBuffer" }
        }
        add("post body that closes the sink", "/ok", "post 200", "{} {\"ok\":true}") { run ->
            val body = object : RequestBody() {
                override fun contentType() = json
                override fun writeTo(sink: BufferedSink) = sink.outputStream().writer().use { it.write("{}") }
            }
            run.text(run.request.newBuilder().post(body).build())
        }
        add("post body that throws while writing", "/cancelled", "post null failed", "{ null") { run ->
            val body = object : RequestBody() {
                override fun contentType() = json
                override fun writeTo(sink: BufferedSink) {
                    sink.writeUtf8("{").flush()
                    throw IOException("app error")
                }
            }
            attempt { run.text(run.request.newBuilder().post(body).build()) }
        }
        add("enqueue", "/ok", "get 200", "null {\"ok\":true}") { run ->
            val done = CountDownLatch(1)
            var result = ""
            run.client.newCall(run.request).enqueue(
                object : Callback {
                    override fun onFailure(call: Call, e: IOException) = done.countDown()

                    override fun onResponse(call: Call, response: Response) {
                        result = response.use { it.body!!.string() }
                        done.countDown()
                    }
                },
            )
            done.await()
            result
        }
        add("trailers", "/trailers", "get 200", "null ok") { run ->
            run.execute().use { "${it.body!!.string()} ${it.trailers()}" }
        }
    }

    private class CallbackNames : EventListener() {
        val names = CopyOnWriteArrayList<String>()

        override fun callStart(call: Call) = add("callStart")
        override fun connectStart(call: Call, inetSocketAddress: InetSocketAddress, proxy: java.net.Proxy) = add("connectStart")
        override fun connectionAcquired(call: Call, connection: Connection) = add("connectionAcquired")
        override fun connectionReleased(call: Call, connection: Connection) = add("connectionReleased")
        override fun requestHeadersStart(call: Call) = add("requestHeadersStart")
        override fun requestBodyStart(call: Call) = add("requestBodyStart")
        override fun requestBodyEnd(call: Call, byteCount: Long) = add("requestBodyEnd $byteCount")
        override fun requestFailed(call: Call, ioe: IOException) = add("requestFailed")
        override fun responseHeadersEnd(call: Call, response: Response) = add("responseHeadersEnd ${response.code}")
        override fun responseBodyStart(call: Call) = add("responseBodyStart")
        override fun responseBodyEnd(call: Call, byteCount: Long) = add("responseBodyEnd $byteCount")
        override fun responseFailed(call: Call, ioe: IOException) = add("responseFailed")
        override fun canceled(call: Call) = add("canceled")
        override fun cacheHit(call: Call, response: Response) = add("cacheHit ${response.code}")
        override fun cacheMiss(call: Call) = add("cacheMiss")
        override fun callEnd(call: Call) = add("callEnd")
        override fun callFailed(call: Call, ioe: IOException) = add("callFailed")

        private fun add(name: String) {
            names.add(name)
        }
    }
}
