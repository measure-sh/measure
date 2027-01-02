package sh.measure.android.okhttp

import okhttp3.Cache
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.ResponseBody.Companion.toResponseBody
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okhttp3.mockwebserver.SocketPolicy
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
import sh.measure.android.utils.AndroidTimeProvider
import sh.measure.android.utils.TestClock
import java.io.IOException
import java.net.ConnectException
import kotlin.concurrent.thread

class OkHttpEventCollectorTest {
    private val logger = NoopLogger()
    private val signalProcessor = mock<SignalProcessor>()
    private val timeProvider = AndroidTimeProvider(TestClock.create())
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
