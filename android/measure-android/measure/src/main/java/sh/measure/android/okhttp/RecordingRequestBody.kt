package sh.measure.android.okhttp

import okhttp3.MediaType
import okhttp3.RequestBody
import okio.Buffer
import okio.BufferedSink
import okio.ForwardingSink
import okio.Sink
import okio.buffer
import sh.measure.android.http.BodyRecorder
import sh.measure.android.http.HttpCallRecord

/**
 * Copies [body] as OkHttp writes it. Some bodies can only be written once, so this never writes it
 * an extra time.
 */
internal class RecordingRequestBody(
    private val body: RequestBody,
    private val recorder: BodyRecorder,
    val record: HttpCallRecord,
) : RequestBody() {
    override fun contentType(): MediaType? = body.contentType()

    override fun contentLength(): Long = body.contentLength()

    override fun isDuplex(): Boolean = body.isDuplex()

    override fun isOneShot(): Boolean = body.isOneShot()

    override fun writeTo(sink: BufferedSink) {
        recorder.restart()
        if (sink is Buffer) {
            // An interceptor is reading the body, for example to log it. Some bodies check for a
            // Buffer, so that they do not count this as upload progress.
            val start = sink.size
            try {
                body.writeTo(sink)
            } finally {
                recorder.record(sink, start, sink.size - start)
            }
            return
        }
        val recordingSink = RecordingSink(sink).buffer()
        body.writeTo(recordingSink)
        // The body is allowed to close the sink, which also sends what is left in it.
        if (recordingSink.isOpen) recordingSink.emit()
    }

    private inner class RecordingSink(sink: Sink) : ForwardingSink(sink) {
        override fun write(source: Buffer, byteCount: Long) {
            recorder.record(source, 0, byteCount)
            super.write(source, byteCount)
        }
    }
}

/**
 * Copies bytes out of [buffer] without taking them from the app.
 */
internal fun BodyRecorder.record(buffer: Buffer, offset: Long, byteCount: Long) {
    if (!isRecording) return
    try {
        buffer.copyTo(this, offset, byteCount)
    } catch (_: Throwable) {
        // This runs inside the app's own read or write, which must not fail because of us.
        stop()
    }
}
