package sh.measure.android.httpurl

import sh.measure.android.http.BodyRecorder
import java.io.OutputStream

/**
 * Passes every call straight to [stream] and copies what was written. [body] is null when the
 * request body should not be recorded.
 */
internal class RequestOutputStream(
    private val stream: OutputStream,
    private val body: BodyRecorder?,
    private val recorder: HttpUrlConnectionRecorder,
) : OutputStream() {
    override fun write(b: Int) {
        recorder.write { stream.write(b) }
        body?.write(b)
    }

    override fun write(b: ByteArray) {
        recorder.write { stream.write(b) }
        body?.write(b)
    }

    override fun write(b: ByteArray, off: Int, len: Int) {
        recorder.write { stream.write(b, off, len) }
        body?.write(b, off, len)
    }

    override fun flush() = recorder.write { stream.flush() }

    override fun close() = recorder.write { stream.close() }
}
