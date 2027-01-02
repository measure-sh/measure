package sh.measure.android.okhttp

import okhttp3.MediaType
import okhttp3.ResponseBody
import okio.Buffer
import okio.BufferedSource
import okio.ForwardingSource
import okio.Source
import okio.buffer
import sh.measure.android.http.BodyRecorder
import sh.measure.android.http.HttpCallRecord

/**
 * Copies [body] as the app reads it. It never reads ahead of the app.
 */
internal class RecordingResponseBody(
    private val body: ResponseBody,
    private val recorder: BodyRecorder,
    val record: HttpCallRecord,
) : ResponseBody() {
    private val source = lazy { RecordingSource(body.source()).buffer() }

    @Volatile private var isClosed = false

    override fun contentType(): MediaType? = body.contentType()

    override fun contentLength(): Long = body.contentLength()

    override fun source(): BufferedSource = source.value

    override fun close() {
        isClosed = true
        try {
            // The app may have its own body class here, with work to do in close().
            body.close()
        } finally {
            if (source.isInitialized()) source.value.close()
            record.onResponseBodyEnd(recorder)
        }
    }

    private inner class RecordingSource(source: Source) : ForwardingSource(source) {
        private val expectedCount = body.contentLength()
        private var totalCount = 0L

        override fun read(sink: Buffer, byteCount: Long): Long {
            val count = super.read(sink, byteCount)
            record.onActivity()
            if (count == -1L) {
                record.onResponseBodyEnd(recorder)
            } else {
                recorder.record(sink, sink.size - count, count)
                totalCount += count
                // Some JSON parsers stop after the last byte and never ask if there is more.
                if (totalCount == expectedCount) record.onResponseBodyEnd(recorder)
            }
            return count
        }

        override fun close() {
            try {
                if (!isClosed) super.close()
            } finally {
                record.onResponseBodyEnd(recorder)
            }
        }
    }
}
