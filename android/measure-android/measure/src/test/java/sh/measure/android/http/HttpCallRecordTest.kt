package sh.measure.android.http

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import sh.measure.android.fakes.NoopLogger
import sh.measure.android.okhttp.HttpData
import sh.measure.android.utils.AndroidTimeProvider
import sh.measure.android.utils.TestClock
import java.io.IOException
import java.time.Duration
import java.util.concurrent.CountDownLatch
import kotlin.concurrent.thread

class HttpCallRecordTest {
    private val clock = TestClock.create(timeInMillis = 1_000)
    private val sent = mutableListOf<HttpData>()
    private val record = HttpCallRecord(
        url = "http://example.com/",
        client = "okhttp",
        logger = NoopLogger(),
        timeProvider = AndroidTimeProvider(clock),
    ) { data ->
        synchronized(sent) {
            sent += data
        }
    }

    @Test
    fun `sends all recorded values`() {
        val requestBody = BodyRecorder("application/json").apply { write("request".toByteArray()) }
        val responseBody = BodyRecorder("application/json").apply { write("response".toByteArray()) }

        record.start("POST")
        record.setRequestHeaders(mapOf("a" to "1"))
        record.setRequestBody(requestBody)
        clock.advance(Duration.ofMillis(50))
        record.setStatusCode(201)
        record.setResponseHeaders(mapOf("b" to "2"))
        record.setResponseBody(responseBody)
        record.end()

        val expected = HttpData(
            url = "http://example.com/",
            method = "post",
            status_code = 201,
            start_time = 1_000,
            end_time = 1_050,
            failure_reason = null,
            failure_description = null,
            request_headers = mapOf("a" to "1"),
            response_headers = mapOf("b" to "2"),
            request_body = "request",
            response_body = "response",
            client = "okhttp",
        )
        assertEquals(listOf(expected), sent)
    }

    @Test
    fun `does not send an event if the call never started`() {
        record.end()

        assertEquals(emptyList<HttpData>(), sent)
    }

    @Test
    fun `sends one event when multiple threads end the call`() {
        record.start("GET")
        val go = CountDownLatch(1)
        val threads = List(16) {
            thread {
                go.await()
                record.end()
            }
        }
        go.countDown()
        threads.forEach { it.join() }

        assertEquals(1, sent.size)
    }

    @Test
    fun `sets end time to the last activity`() {
        record.start("GET")
        clock.advance(Duration.ofMillis(100))
        record.setStatusCode(200)
        clock.advance(Duration.ofSeconds(5))
        record.end()

        assertEquals(1_100L, sent.single().end_time)
    }

    @Test
    fun `clears the previous response when a new attempt fails`() {
        record.start("POST")
        record.setRequestBody(BodyRecorder("application/json").apply { write("request".toByteArray()) })
        record.setStatusCode(302)
        record.setResponseHeaders(mapOf("location" to "/"))
        record.setResponseBody(BodyRecorder("application/json").apply { write("moved".toByteArray()) })
        record.onNewAttempt()
        record.setFailure(IOException("second attempt"))
        record.end()

        val data = sent.single()
        assertNull(data.status_code)
        assertEquals("java.io.IOException", data.failure_reason)
        assertEquals("second attempt", data.failure_description)
        assertEquals(emptyMap<String, String>(), data.response_headers)
        assertNull(data.response_body)
        assertEquals("request", data.request_body)
    }

    @Test
    fun `clears the failure when a response is received`() {
        record.start("POST")
        record.setFailure(IOException("write failed"))
        record.setStatusCode(413)
        record.end()

        val data = sent.single()
        assertEquals(413, data.status_code)
        assertNull(data.failure_reason)
        assertNull(data.failure_description)
    }

    @Test
    fun `sends the event after the active call finishes when disconnected`() {
        record.start("GET")
        record.duringCall {
            record.onDisconnect()
            assertEquals(emptyList<HttpData>(), sent)
            record.setFailure(IOException("closed"))
        }

        assertEquals("closed", sent.single().failure_description)
    }

    @Test
    fun `does not end the call when disconnected before it starts`() {
        record.onDisconnect()
        record.duringCall { record.start("GET") }
        assertEquals(emptyList<HttpData>(), sent)

        record.onDisconnect()
        assertEquals(1, sent.size)
    }

    @Test
    fun `does not throw when sending the event fails`() {
        val record = HttpCallRecord(
            url = "http://example.com/",
            client = "okhttp",
            logger = NoopLogger(),
            timeProvider = AndroidTimeProvider(clock),
        ) { throw IllegalStateException() }

        record.start("GET")
        record.end()
    }
}
