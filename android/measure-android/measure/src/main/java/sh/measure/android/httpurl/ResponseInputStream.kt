package sh.measure.android.httpurl

import sh.measure.android.http.BodyRecorder
import sh.measure.android.http.HttpCallRecord
import java.io.IOException
import java.io.InputStream

/**
 * Passes every call straight to [stream], copies what was read, and ends the call when the body is
 * done. [body] is null when the response body should not be recorded.
 *
 * `skip` is not overridden, so skipped bytes are read and recorded. Android's own stream skips the
 * same way.
 */
internal class ResponseInputStream(
    private val stream: InputStream,
    private val body: BodyRecorder?,
    private val record: HttpCallRecord,
) : InputStream() {
    override fun read(): Int = call({ stream.read() }) { byte -> body?.write(byte) }

    override fun read(b: ByteArray): Int = read(b, 0, b.size)

    override fun read(b: ByteArray, off: Int, len: Int): Int = call({ stream.read(b, off, len) }) { count -> if (count > 0) body?.write(b, off, count) }

    override fun available(): Int = stream.available()

    override fun markSupported(): Boolean = stream.markSupported()

    override fun mark(readlimit: Int) = stream.mark(readlimit)

    override fun reset() {
        stream.reset()
        // The app is about to read the same bytes again, which would record them twice.
        body?.stop()
    }

    override fun close() {
        try {
            stream.close()
        } finally {
            record.onActivity()
            record.end()
        }
    }

    private inline fun call(read: () -> Int, onRead: (Int) -> Unit): Int = record.duringCall {
        val result = try {
            read()
        } catch (e: IOException) {
            record.setFailure(e)
            record.end()
            throw e
        }
        record.onActivity()
        if (result == -1) record.end() else onRead(result)
        result
    }
}
