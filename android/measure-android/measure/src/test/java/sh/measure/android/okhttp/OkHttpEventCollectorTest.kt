package sh.measure.android.okhttp

import okhttp3.Cache
import okhttp3.Headers.Companion.headersOf
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.ResponseBody
import okhttp3.ResponseBody.Companion.toResponseBody
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okhttp3.mockwebserver.SocketPolicy
import okio.Buffer
import okio.BufferedSink
import okio.GzipSink
import okio.buffer
import org.junit.After
import org.junit.Assert
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import org.mockito.Mockito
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
import sh.measure.android.http.BodyRecorder
import sh.measure.android.utils.AndroidTimeProvider
import sh.measure.android.utils.TestClock
import java.io.IOException
import java.net.ConnectException
import java.net.ServerSocket
import java.util.concurrent.CountDownLatch
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread

class OkHttpEventCollectorTest {
    private val logger = NoopLogger()
    private val signalProcessor = mock<SignalProcessor>()
    private val clock = TestClock.create()
    private val timeProvider = AndroidTimeProvider(clock)
    private val configProvider = FakeConfigProvider()
    private val okHttpEventCollector: OkHttpEventCollector = OkHttpEventCollectorImpl(
        logger,
        signalProcessor,
        timeProvider,
        configProvider,
    )
    private val mockWebServer = MockWebServer()

    @get:Rule
    val temporaryFolder = TemporaryFolder()

    private val clientWithInterceptor: OkHttpClient = OkHttpClient.Builder()
        .addInterceptor(MeasureOkHttpApplicationInterceptor(okHttpEventCollector))
        .eventListenerFactory { okHttpEventCollector }.build()

    private val clientWithoutInterceptor: OkHttpClient =
        OkHttpClient.Builder().eventListenerFactory { okHttpEventCollector }.build()

    @After
    fun tearDown() {
        mockWebServer.shutdown()
    }

    @Test
    fun `disables collection when unregistered`() {
        val statusCode = 200
        okHttpEventCollector.register()
        okHttpEventCollector.unregister()

        // When
        simulateSuccessfulPostRequest(statusCode = statusCode)

        // Then
        verify(signalProcessor, never()).track(
            data = any<HttpData>(),
            timestamp = any(),
            type = any(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
    }

    @Test
    fun `event contains status code for a successful request`() {
        val statusCode = 200
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest(statusCode = statusCode)

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertEquals(statusCode, actualData.status_code)
    }

    @Test
    fun `tracks HTTP method in lowercase for a successful request`() {
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertEquals("post", actualData.method)
    }

    @Test
    fun `tracks request URL for a successful request`() {
        val url = mockWebServer.url("/").toString()
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest(url = url)

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertEquals(url, actualData.url)
    }

    @Test
    fun `tracks request body for a successful request`() {
        val requestBody = "{ \"key\": \"value\" }"
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest(requestBody = requestBody)

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val data = captor.firstValue
        Assert.assertEquals(requestBody, data.request_body)
    }

    @Test
    fun `given interceptor is not set, does not track request body for a successful request`() {
        val requestBody = "{ \"key\": \"value\" }"
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest(requestBody = requestBody, client = clientWithoutInterceptor)

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertNull(requestBody, actualData.request_body)
    }

    @Test
    fun `tracks response body for a successful request`() {
        val responseBody = "{ \"key\": \"value\" }"
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest(responseBody = responseBody)

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertEquals(responseBody, actualData.response_body)
    }

    @Test
    fun `given interceptor is not set, does not track response body for a successful request`() {
        val responseBody = "{ \"key\": \"value\" }"
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest(
            responseBody = responseBody,
            client = clientWithoutInterceptor,
        )

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertNull(responseBody, actualData.response_body)
    }

    // Not verifying the content of the headers as OkHttp adds a number of headers automatically.
    @Test
    fun `tracks request headers for a successful request`() {
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertTrue(actualData.request_headers?.isNotEmpty() == true)
    }

    // Not verifying the content of the headers as OkHttp adds a number of headers automatically.
    @Test
    fun `tracks response headers for a successful request`() {
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertTrue(actualData.response_headers?.isNotEmpty() == true)
    }

    @Test
    fun `tracks a non null start and end time for a successful request`() {
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertNotNull(actualData.start_time)
        Assert.assertNotNull(actualData.end_time)
    }

    @Test
    fun `tracks timestamp for a successful request`() {
        val dataCaptor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest()

        // Then
        verify(signalProcessor, times(1)).track(
            data = dataCaptor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualTimestamp = timestampCaptor.firstValue
        // timestamp is non-null, initialized to -1L to remain transient
        Assert.assertNotEquals(-1L, actualTimestamp)
    }

    @Test
    fun `tracks empty request headers map for a failed request`() {
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        val url = mockWebServer.url("/")
        mockWebServer.shutdown()
        try {
            val response = clientWithInterceptor.newCall(
                Request.Builder().url(url)
                    .header("Content-Type", "application/json").get().build(),
            ).execute()
            response.body!!.source().readByteString()
        } catch (_: Exception) {
            // ignore
        }

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertEquals(actualData.request_headers, emptyMap<String, String>())
    }

    @Test
    fun `tracks client for a successful request`() {
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertEquals(HttpClientName.OK_HTTP, actualData.client)
    }

    @Test
    fun `tracks failure reason and failure description for a connection failure`() {
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateConnectionFailed()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertEquals("java.net.ConnectException", actualData.failure_reason)
        Assert.assertNotNull(actualData.failure_description)

        // ensure rest of the data fields are not set
        Assert.assertNull(actualData.status_code)
        Assert.assertNull(actualData.request_body)
        Assert.assertNull(actualData.response_body)
        Assert.assertEquals(actualData.request_headers, emptyMap<String, String>())
        Assert.assertEquals(actualData.response_headers, emptyMap<String, String>())
    }

    @Test
    fun `tracks non null call start and call end for connection failure`() {
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        okHttpEventCollector.register()

        // When
        simulateConnectionFailed()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertNotNull(actualData.start_time)
        Assert.assertNotNull(actualData.end_time)
    }

    @Test
    fun `does not track event if shouldTrackHttpEvent returns false`() {
        configProvider.shouldTrackHttpEventForUrl = false
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest()

        // Then
        Mockito.verifyNoInteractions(signalProcessor)
    }

    @Test
    fun `does not track request body if shouldTrackHttpRequestBody returns false`() {
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        configProvider.shouldTrackHttpRequestBodyResult = false
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest(
            requestBody = "{\"key\":\"value\"}\"",
            responseBody = "{\"key\":\"value\"}\",",
        )

        // Then
        verify(signalProcessor).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertNull(actualData.request_body)
    }

    @Test
    fun `does not track response body if shouldTrackHttpResponseBody returns false`() {
        val captor = argumentCaptor<HttpData>()
        val timestampCaptor = argumentCaptor<Long>()
        val typeCaptor = argumentCaptor<EventType>()
        configProvider.shouldTrackHttpResponseBodyResult = false
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest(
            requestBody = "{\"key\":\"value\"}\"",
            responseBody = "{\"key\":\"value\"}\",",
        )

        // Then
        verify(signalProcessor).track(
            data = captor.capture(),
            timestamp = timestampCaptor.capture(),
            type = typeCaptor.capture(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        val actualData = captor.firstValue
        Assert.assertNull(actualData.response_body)
    }

    @Test
    fun `does not track request body if content type is not json`() {
        val captor = argumentCaptor<HttpData>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest(requestContentType = "application/octet-stream")

        // Then
        verify(signalProcessor).track(
            data = captor.capture(),
            timestamp = any(),
            type = any(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        Assert.assertNull(captor.firstValue.request_body)
    }

    @Test
    fun `does not track response body if content type is not json`() {
        val captor = argumentCaptor<HttpData>()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest(responseContentType = "image/png")

        // Then
        verify(signalProcessor).track(
            data = captor.capture(),
            timestamp = any(),
            type = any(),
            attributes = eq(mutableMapOf()),
            userDefinedAttributes = eq(emptyMap()),
            attachments = eq(mutableListOf()),
            threadName = eq(null),
            sessionId = eq(null),
            userTriggered = eq(false),
            isSampled = any(),
        )
        Assert.assertNull(captor.firstValue.response_body)
    }

    @Test
    fun `tracks one event per call when calls run in parallel`() {
        val captor = argumentCaptor<HttpData>()
        okHttpEventCollector.register()
        mockWebServer.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) = MockResponse().setBody("ok")
        }
        val url = mockWebServer.url("/").toString()

        // When
        val threads = List(16) { threadIndex ->
            thread {
                repeat(60) { callIndex ->
                    val request = Request.Builder().url("$url$threadIndex/$callIndex").build()
                    clientWithInterceptor.newCall(request).execute().use { it.body!!.string() }
                }
            }
        }
        threads.forEach { it.join() }

        // Then
        verify(signalProcessor, times(960)).track(
            data = captor.capture(),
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
        Assert.assertEquals(960, captor.allValues.map { it.url }.toSet().size)
    }

    @Test
    fun `does not track a failure when OkHttp retries and succeeds`() {
        val captor = argumentCaptor<HttpData>()
        mockWebServer.enqueue(MockResponse().setBody("first"))
        mockWebServer.enqueue(MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST))
        mockWebServer.enqueue(MockResponse().setBody("second"))
        val request = Request.Builder().url(mockWebServer.url("/")).build()
        clientWithInterceptor.newCall(request).execute().use { it.body!!.string() }
        okHttpEventCollector.register()

        // When
        clientWithInterceptor.newCall(request).execute().use { it.body!!.string() }

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals(200, captor.firstValue.status_code)
        Assert.assertNull(captor.firstValue.failure_reason)
        Assert.assertEquals(3, mockWebServer.requestCount)
    }

    @Test
    fun `tracks a failure and no status when a redirect fails to connect`() {
        val captor = argumentCaptor<HttpData>()
        val deadServer = MockWebServer()
        val deadUrl = deadServer.url("/").toString()
        deadServer.shutdown()
        mockWebServer.enqueue(MockResponse().setResponseCode(302).setHeader("Location", deadUrl))
        okHttpEventCollector.register()

        // When
        Assert.assertThrows(ConnectException::class.java) {
            clientWithInterceptor.newCall(Request.Builder().url(mockWebServer.url("/")).build()).execute()
        }

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertNull(captor.firstValue.status_code)
        Assert.assertEquals(emptyMap<String, String>(), captor.firstValue.response_headers)
        Assert.assertEquals("java.net.ConnectException", captor.firstValue.failure_reason)
    }

    @Test
    fun `tracks the failure when a retry fails and an interceptor returns its own response`() {
        val captor = argumentCaptor<HttpData>()
        val client = clientWithInterceptor.newBuilder()
            .retryOnConnectionFailure(false)
            .addInterceptor { chain ->
                val denied = chain.proceed(chain.request())
                denied.close()
                try {
                    chain.proceed(chain.request())
                } catch (_: IOException) {
                    denied.newBuilder().code(200).body("{}".toResponseBody("application/json".toMediaType())).build()
                }
            }
            .build()
        mockWebServer.enqueue(MockResponse().setResponseCode(401))
        mockWebServer.enqueue(MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST))
        okHttpEventCollector.register()

        // When
        client.newCall(Request.Builder().url(mockWebServer.url("/")).build()).execute().close()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertNull(captor.firstValue.status_code)
        Assert.assertNull(captor.firstValue.response_body)
        Assert.assertEquals("java.io.IOException", captor.firstValue.failure_reason)
    }

    @Test
    fun `does not track the previous status when a retry fails to connect and an interceptor returns its own response`() {
        val captor = argumentCaptor<HttpData>()
        val deadServer = MockWebServer()
        val deadUrl = deadServer.url("/")
        deadServer.shutdown()
        val client = clientWithInterceptor.newBuilder()
            .addInterceptor { chain ->
                val denied = chain.proceed(chain.request())
                denied.close()
                try {
                    chain.proceed(chain.request().newBuilder().url(deadUrl).build())
                } catch (_: IOException) {
                    denied.newBuilder().code(200).body("{}".toResponseBody("application/json".toMediaType())).build()
                }
            }
            .build()
        mockWebServer.enqueue(MockResponse().setResponseCode(401))
        okHttpEventCollector.register()

        // When
        client.newCall(Request.Builder().url(mockWebServer.url("/")).build()).execute().close()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertNull(captor.firstValue.status_code)
        Assert.assertNull(captor.firstValue.response_body)
    }

    @Test
    fun `tracks status and failure when the connection drops while reading the body`() {
        val captor = argumentCaptor<HttpData>()
        mockWebServer.enqueue(
            MockResponse().setBody("a".repeat(1_000_000))
                .setSocketPolicy(SocketPolicy.DISCONNECT_DURING_RESPONSE_BODY),
        )
        okHttpEventCollector.register()

        // When
        val response = clientWithInterceptor.newCall(Request.Builder().url(mockWebServer.url("/")).build()).execute()
        Assert.assertThrows(IOException::class.java) { response.body!!.string() }

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals(200, captor.firstValue.status_code)
        Assert.assertNotNull(captor.firstValue.failure_reason)
    }

    @Test
    fun `tracks the partial body when an interceptor handles a dropped connection`() {
        val captor = argumentCaptor<HttpData>()
        // Clients made with newBuilder() have a Measure interceptor on both sides of the app's own.
        val client = clientWithInterceptor.newBuilder()
            .addInterceptor { chain ->
                val response = chain.proceed(chain.request())
                try {
                    response.body!!.string()
                    response
                } catch (_: IOException) {
                    response.newBuilder().code(599).body("{}".toResponseBody("application/json".toMediaType())).build()
                }
            }
            .addInterceptor(MeasureOkHttpApplicationInterceptor(okHttpEventCollector))
            .build()
        mockWebServer.enqueue(
            MockResponse().setBody("a".repeat(100_000)).setHeader("Content-Type", "application/json")
                .setSocketPolicy(SocketPolicy.DISCONNECT_DURING_RESPONSE_BODY),
        )
        okHttpEventCollector.register()

        // When
        client.newCall(Request.Builder().url(mockWebServer.url("/")).build()).execute()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals(200, captor.firstValue.status_code)
        Assert.assertNotNull(captor.firstValue.failure_reason)
        Assert.assertTrue(captor.firstValue.response_body!!.startsWith("aaa"))
    }

    @Test
    fun `tracks status for a cached response`() {
        val captor = argumentCaptor<HttpData>()
        val cache = Cache(temporaryFolder.newFolder(), 1_000_000)
        val client = clientWithInterceptor.newBuilder().cache(cache).build()
        mockWebServer.enqueue(MockResponse().setBody("ok").setHeader("Cache-Control", "max-age=60"))
        val request = Request.Builder().url(mockWebServer.url("/")).build()
        client.newCall(request).execute().use { it.body!!.string() }
        okHttpEventCollector.register()

        // When
        client.newCall(request).execute().use { it.body!!.string() }

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals(200, captor.firstValue.status_code)
        Assert.assertEquals(1, mockWebServer.requestCount)
    }

    @Test
    fun `tracks one event when Measure listeners and interceptors are added twice`() {
        val captor = argumentCaptor<HttpData>()
        val client = OkHttpClient.Builder()
            .addInterceptor(MeasureOkHttpApplicationInterceptor(okHttpEventCollector))
            .addInterceptor(MeasureOkHttpApplicationInterceptor(okHttpEventCollector))
            .eventListenerFactory {
                OkHttpEventListener(okHttpEventCollector, OkHttpEventListener(okHttpEventCollector, null))
            }
            .build()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest(client = client, requestBody = "request", responseBody = "response")

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals("request", captor.firstValue.request_body)
        Assert.assertEquals("response", captor.firstValue.response_body)
    }

    @Test
    fun `returns the response and tracks the event when the SDK throws`() {
        val captor = argumentCaptor<HttpData>()
        val configProvider = mock<ConfigProvider>()
        whenever(configProvider.shouldTrackHttpEvent(any())).thenReturn(true)
        whenever(configProvider.shouldTrackHttpRequestBody(any())).thenThrow(IllegalStateException())
        whenever(configProvider.shouldTrackHttpResponseBody(any())).thenThrow(IllegalStateException())
        val collector = OkHttpEventCollectorImpl(logger, signalProcessor, timeProvider, configProvider)
        val client = OkHttpClient.Builder()
            .addInterceptor(MeasureOkHttpApplicationInterceptor(collector))
            .eventListenerFactory { collector }
            .build()
        collector.register()

        // When
        simulateSuccessfulPostRequest(client = client, statusCode = 201)

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals(201, captor.firstValue.status_code)
    }

    @Test
    fun `does not fail the request when deciding to track or sending the event throws`() {
        val configProvider = mock<ConfigProvider>()
        whenever(configProvider.shouldTrackHttpEvent(any())).thenThrow(IllegalStateException()).thenReturn(true)
        whenever(
            signalProcessor.track(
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
            ),
        ).thenThrow(IllegalStateException())
        val collector = OkHttpEventCollectorImpl(logger, signalProcessor, timeProvider, configProvider)
        val client = OkHttpClient.Builder()
            .addInterceptor(MeasureOkHttpApplicationInterceptor(collector))
            .eventListenerFactory { collector }
            .build()
        collector.register()

        simulateSuccessfulPostRequest(client = client)
        simulateSuccessfulPostRequest(client = client)
    }

    @Test
    fun `returns a large response in full and tracks a truncated body`() {
        val captor = argumentCaptor<HttpData>()
        val body = "a".repeat(5_000_000)
        mockWebServer.enqueue(MockResponse().setBody(body).setHeader("Content-Type", "application/json"))
        okHttpEventCollector.register()

        // When
        val response = clientWithInterceptor.newCall(Request.Builder().url(mockWebServer.url("/")).build()).execute()
        val received = response.use { it.body!!.string() }

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals(body, received)
        Assert.assertEquals(
            "a".repeat(BodyRecorder.MAX_BODY_SIZE_BYTES) + BodyRecorder.BODY_TRUNCATED_MESSAGE,
            captor.firstValue.response_body,
        )
    }

    @Test
    fun `does not delay a response that arrives slowly`() {
        val serverSocket = ServerSocket(0)
        val sendSecondPart = CountDownLatch(1)
        val server = thread {
            serverSocket.accept().use { socket ->
                val input = socket.getInputStream().bufferedReader()
                while (input.readLine().isNotEmpty()) Unit
                val output = socket.getOutputStream()
                output.write("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 10\r\n\r\nfirst".toByteArray())
                output.flush()
                sendSecondPart.await()
                output.write("later".toByteArray())
            }
        }
        okHttpEventCollector.register()

        // When
        val url = "http://localhost:${serverSocket.localPort}/"
        val response = clientWithInterceptor.newCall(Request.Builder().url(url).build()).execute()
        val first = response.body!!.source().readUtf8(5)
        sendSecondPart.countDown()
        val second = response.body!!.source().readUtf8(5)
        response.close()
        server.join()
        serverSocket.close()

        // Then
        Assert.assertEquals("first", first)
        Assert.assertEquals("later", second)
        val captor = argumentCaptor<HttpData>()
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals("firstlater", captor.firstValue.response_body)
    }

    @Test
    fun `tracks only part of the response body when it is closed early`() {
        val captor = argumentCaptor<HttpData>()
        mockWebServer.enqueue(MockResponse().setBody("a".repeat(100_000)).setHeader("Content-Type", "application/json"))
        okHttpEventCollector.register()

        // When
        val response = clientWithInterceptor.newCall(Request.Builder().url(mockWebServer.url("/")).build()).execute()
        response.body!!.source().readUtf8(10)
        response.close()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertTrue(captor.firstValue.response_body!!.length in 10..8192)
        Assert.assertNull(captor.firstValue.failure_reason)
    }

    @Test
    fun `tracks the response when the whole body is read but never closed`() {
        val captor = argumentCaptor<HttpData>()
        mockWebServer.enqueue(MockResponse().setBody("{\"a\":1}").setHeader("Content-Type", "application/json"))
        okHttpEventCollector.register()

        // When
        val response = clientWithInterceptor.newCall(Request.Builder().url(mockWebServer.url("/")).build()).execute()
        response.body!!.source().readUtf8(7)

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals("{\"a\":1}", captor.firstValue.response_body)
    }

    @Test
    fun `does not track a response body when it is closed without being read`() {
        val captor = argumentCaptor<HttpData>()
        mockWebServer.enqueue(MockResponse().setResponseCode(500).setBody("{}").setHeader("Content-Type", "application/json"))
        okHttpEventCollector.register()

        // When
        clientWithInterceptor.newCall(Request.Builder().url(mockWebServer.url("/")).build()).execute().close()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals(500, captor.firstValue.status_code)
        Assert.assertNull(captor.firstValue.response_body)
    }

    @Test
    fun `tracks a cached response only after the app reads it`() {
        val captor = argumentCaptor<HttpData>()
        val client = clientWithInterceptor.newBuilder().cache(Cache(temporaryFolder.newFolder(), 1_000_000)).build()
        mockWebServer.enqueue(
            MockResponse().setBody("{}").setHeader("Content-Type", "application/json")
                .setHeader("Cache-Control", "max-age=60"),
        )
        val request = Request.Builder().url(mockWebServer.url("/")).build()
        client.newCall(request).execute().use { it.body!!.string() }
        okHttpEventCollector.register()

        // When
        client.newCall(request).execute().use { it.body!!.string() }

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals("{}", captor.firstValue.response_body)
    }

    @Test
    fun `tracks a cached response when it is closed without being read`() {
        val captor = argumentCaptor<HttpData>()
        val client = clientWithInterceptor.newBuilder().cache(Cache(temporaryFolder.newFolder(), 1_000_000)).build()
        mockWebServer.enqueue(
            MockResponse().setBody("{}").setHeader("Content-Type", "application/json")
                .setHeader("Cache-Control", "max-age=60"),
        )
        val request = Request.Builder().url(mockWebServer.url("/")).build()
        client.newCall(request).execute().use { it.body!!.string() }
        okHttpEventCollector.register()

        // When
        val response = client.newCall(request).execute()
        Mockito.verifyNoInteractions(signalProcessor)
        response.close()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals(200, captor.firstValue.status_code)
    }

    @Test
    fun `tracks a body unzipped by OkHttp but not one unzipped by the app`() {
        val captor = argumentCaptor<HttpData>()
        val zipped = Buffer()
        GzipSink(zipped).buffer().use { it.writeUtf8("{}") }
        repeat(2) {
            mockWebServer.enqueue(
                MockResponse().setBody(zipped.clone()).setHeader("Content-Type", "application/json")
                    .setHeader("Content-Encoding", "gzip"),
            )
        }
        val request = Request.Builder().url(mockWebServer.url("/")).build()
        okHttpEventCollector.register()

        // When
        val unzipped = clientWithInterceptor.newCall(request).execute().use { it.body!!.string() }
        val raw = clientWithInterceptor.newCall(request.newBuilder().header("Accept-Encoding", "gzip").build())
            .execute().use { it.body!!.byteString() }

        // Then
        Assert.assertEquals("{}", unzipped)
        Assert.assertEquals(zipped.readByteString(), raw)
        verify(signalProcessor, times(2)).track(
            data = captor.capture(),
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
        Assert.assertEquals(listOf("{}", null), captor.allValues.map { it.response_body })
    }

    @Test
    fun `does not write a one-shot request body twice`() {
        val captor = argumentCaptor<HttpData>()
        val writes = AtomicInteger()
        val body = object : RequestBody() {
            override fun contentType() = "application/json".toMediaType()
            override fun isOneShot() = true
            override fun writeTo(sink: BufferedSink) {
                if (writes.incrementAndGet() > 1) throw IOException("written twice")
                sink.writeUtf8("{\"a\":1}")
            }
        }
        mockWebServer.enqueue(MockResponse().setBody("ok"))
        okHttpEventCollector.register()

        // When
        val request = Request.Builder().url(mockWebServer.url("/")).post(body).build()
        clientWithInterceptor.newCall(request).execute().close()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals("{\"a\":1}", mockWebServer.takeRequest().body.readUtf8())
        Assert.assertEquals("{\"a\":1}", captor.firstValue.request_body)
        Assert.assertEquals(1, writes.get())
    }

    @Test
    fun `does not fail the request when its body closes the sink`() {
        val captor = argumentCaptor<HttpData>()
        val body = object : RequestBody() {
            override fun contentType() = "application/json".toMediaType()
            override fun writeTo(sink: BufferedSink) {
                sink.outputStream().writer().use { it.write("{\"a\":1}") }
            }
        }
        mockWebServer.enqueue(MockResponse().setResponseCode(201))
        okHttpEventCollector.register()

        // When
        val request = Request.Builder().url(mockWebServer.url("/")).post(body).build()
        clientWithInterceptor.newCall(request).execute().close()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals("{\"a\":1}", mockWebServer.takeRequest().body.readUtf8())
        Assert.assertEquals("{\"a\":1}", captor.firstValue.request_body)
        Assert.assertEquals(201, captor.firstValue.status_code)
    }

    @Test
    fun `writes the request body directly to the Buffer that an interceptor passes`() {
        val captor = argumentCaptor<HttpData>()
        val sinks = mutableListOf<BufferedSink>()
        val buffer = Buffer()
        val body = object : RequestBody() {
            override fun contentType() = "application/json".toMediaType()
            override fun writeTo(sink: BufferedSink) {
                sinks.add(sink)
                sink.writeUtf8("{\"a\":1}")
            }
        }
        val client = clientWithInterceptor.newBuilder()
            .addNetworkInterceptor { chain ->
                chain.request().body!!.writeTo(buffer)
                val copy = buffer.readByteString().toRequestBody("application/json".toMediaType())
                chain.proceed(chain.request().newBuilder().post(copy).build())
            }
            .build()
        mockWebServer.enqueue(MockResponse().setResponseCode(201))
        okHttpEventCollector.register()

        // When
        client.newCall(Request.Builder().url(mockWebServer.url("/")).post(body).build()).execute().close()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertSame(buffer, sinks.single())
        Assert.assertEquals("{\"a\":1}", mockWebServer.takeRequest().body.readUtf8())
        Assert.assertEquals("{\"a\":1}", captor.firstValue.request_body)
    }

    @Test
    fun `tracks the request body once when OkHttp writes it twice`() {
        val captor = argumentCaptor<HttpData>()
        mockWebServer.enqueue(MockResponse().setResponseCode(307).setHeader("Location", "/next"))
        mockWebServer.enqueue(MockResponse().setBody("ok"))
        okHttpEventCollector.register()

        // When
        val request = Request.Builder().url(mockWebServer.url("/"))
            .put("{}".toRequestBody("application/json".toMediaType())).build()
        clientWithInterceptor.newCall(request).execute().close()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals(listOf("{}", "{}"), List(2) { mockWebServer.takeRequest().body.readUtf8() })
        Assert.assertEquals("{}", captor.firstValue.request_body)
    }

    @Test
    fun `tracks the final request and response when Measure interceptors are added twice`() {
        val captor = argumentCaptor<HttpData>()
        val json = "application/json".toMediaType()
        val client = OkHttpClient.Builder()
            .addInterceptor(MeasureOkHttpApplicationInterceptor(okHttpEventCollector))
            .addInterceptor { chain ->
                val request = chain.request().newBuilder().post("network request".toRequestBody(json)).build()
                val response = chain.proceed(request)
                response.close()
                response.newBuilder().body("app response".toResponseBody(json)).build()
            }
            .addInterceptor(MeasureOkHttpApplicationInterceptor(okHttpEventCollector))
            .eventListenerFactory { okHttpEventCollector }
            .build()
        okHttpEventCollector.register()

        // When
        simulateSuccessfulPostRequest(client = client, requestBody = "app request", responseBody = "network response")

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals("network request", captor.firstValue.request_body)
        Assert.assertEquals("app response", captor.firstValue.response_body)
    }

    @Test
    fun `closes the original body when the response is closed`() {
        val isClosed = AtomicBoolean()
        val buffer = Buffer().writeUtf8("{}")
        val client = OkHttpClient.Builder()
            .addInterceptor(MeasureOkHttpApplicationInterceptor(okHttpEventCollector))
            .addInterceptor { chain ->
                val response = chain.proceed(chain.request())
                response.close()
                val body = object : ResponseBody() {
                    override fun contentType() = "application/json".toMediaType()
                    override fun contentLength() = 2L
                    override fun source() = buffer
                    override fun close() = isClosed.set(true)
                }
                response.newBuilder().body(body).build()
            }
            .eventListenerFactory { okHttpEventCollector }
            .build()
        mockWebServer.enqueue(MockResponse().setBody("{}").setHeader("Content-Type", "application/json"))
        okHttpEventCollector.register()

        // When
        client.newCall(Request.Builder().url(mockWebServer.url("/")).build()).execute().close()

        // Then
        Assert.assertTrue(isClosed.get())
    }

    @Test
    fun `returns the original request in the response`() {
        okHttpEventCollector.register()
        mockWebServer.enqueue(MockResponse().setBody("ok"))

        // When
        val request = Request.Builder().url(mockWebServer.url("/"))
            .post("{}".toRequestBody("application/json".toMediaType())).build()
        val response = clientWithInterceptor.newCall(request).execute()
        response.close()

        // Then
        Assert.assertSame(request, response.request)
    }

    @Test
    fun `tracks an http2 request with trailers`() {
        val captor = argumentCaptor<HttpData>()
        mockWebServer.protocols = listOf(Protocol.H2_PRIOR_KNOWLEDGE)
        mockWebServer.enqueue(
            MockResponse().setBody("a".repeat(100_000)).setHeader("Content-Type", "application/json")
                .setTrailers(headersOf("x-trailer", "last")),
        )
        val client = clientWithInterceptor.newBuilder().protocols(listOf(Protocol.H2_PRIOR_KNOWLEDGE)).build()
        okHttpEventCollector.register()

        // When
        val request = Request.Builder().url(mockWebServer.url("/"))
            .post("{}".toRequestBody("application/json".toMediaType())).build()
        val response = client.newCall(request).execute()
        val received = response.body!!.string()

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals("a".repeat(100_000), received)
        Assert.assertEquals("last", response.trailers()["x-trailer"])
        Assert.assertEquals("{}", mockWebServer.takeRequest().body.readUtf8())
        Assert.assertEquals("{}", captor.firstValue.request_body)
        Assert.assertEquals(received, captor.firstValue.response_body)
    }

    @Test
    fun `tracks one event with a failure when the call is cancelled while reading the body`() {
        val captor = argumentCaptor<HttpData>()
        mockWebServer.enqueue(MockResponse().setBody("a".repeat(5_000_000)).setHeader("Content-Type", "application/json"))
        okHttpEventCollector.register()

        // When
        val call = clientWithInterceptor.newCall(Request.Builder().url(mockWebServer.url("/")).build())
        val response = call.execute()
        response.body!!.source().readUtf8(10)
        call.cancel()
        Assert.assertThrows(IOException::class.java) { response.body!!.string() }

        // Then
        verify(signalProcessor, times(1)).track(
            data = captor.capture(),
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
        Assert.assertEquals(200, captor.firstValue.status_code)
        Assert.assertNotNull(captor.firstValue.failure_reason)
    }

    /**
     * Creates a mock server and enqueues a successful response for a POST request.
     * Then consumes the response to ensure all events for EventFactory are triggered.
     *
     * @param client the OkHttpClient to use for the request
     * @param statusCode the HTTP status code to return
     * @param url the URL to send the request to
     * @param requestBody the request body to send
     * @param responseBody the response body to return from mock server
     */
    private fun simulateSuccessfulPostRequest(
        client: OkHttpClient = clientWithInterceptor,
        statusCode: Int = 200,
        requestHeader: Pair<String, String> = Pair("x-custom-header", "request-header"),
        responseHeader: Pair<String, String> = Pair("x-custom-header", "response-header"),
        url: String = mockWebServer.url("/").toString(),
        requestBody: String = "{ \"key\": \"value\" }",
        responseBody: String = "{ \"key\": \"value\" }",
        requestContentType: String = "application/json",
        responseContentType: String = "application/json",
    ) {
        mockWebServer.enqueue(
            MockResponse().setResponseCode(statusCode).setBody(responseBody)
                .setHeader("Content-Type", responseContentType)
                .setHeader(responseHeader.first, responseHeader.second),
        )
        val response = client.newCall(
            Request.Builder().url(url)
                .header("Content-Type", requestContentType)
                .header(requestHeader.first, requestHeader.second)
                .post(requestBody.toRequestBody()).build(),
        ).execute()
        response.body!!.source().readByteString()
    }

    /**
     * Creates a request to a server that has shut down to simulate a connection failure.
     */
    private fun simulateConnectionFailed() {
        val url = mockWebServer.url("/")
        mockWebServer.shutdown()
        try {
            val response = clientWithInterceptor.newCall(
                Request.Builder().url(url)
                    .header("Content-Type", "application/json").get().build(),
            ).execute()
            response.body!!.source().readByteString()
        } catch (_: ConnectException) {
            // ignore
        }
    }
}
