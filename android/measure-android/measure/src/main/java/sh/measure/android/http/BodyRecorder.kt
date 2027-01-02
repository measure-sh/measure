package sh.measure.android.http

import java.io.OutputStream
import java.nio.ByteBuffer
import java.nio.CharBuffer
import java.nio.charset.Charset
import java.nio.charset.CodingErrorAction

/**
 * Records up to [MAX_BODY_SIZE_BYTES] of an HTTP body in its own array, so that it never keeps an
 * HTTP client's buffers in memory.
 *
 * It is written to by the thread that reads or writes the body, and finished by whichever thread
 * sends the event.
 */
internal class BodyRecorder(private val contentType: String?) : OutputStream() {
    private var bytes = EMPTY
    private var size = 0
    private var isTruncated = false
    private var isStopped = false

    /**
     * False when nothing more will be kept, which lets callers skip the copy.
     */
    val isRecording: Boolean
        @Synchronized get() = !isStopped && !isTruncated

    @Synchronized
    override fun write(b: Int) {
        if (reserve(1) == 1) {
            bytes[size++] = b.toByte()
        }
    }

    @Synchronized
    override fun write(b: ByteArray, off: Int, len: Int) {
        val count = reserve(len)
        if (count > 0) {
            b.copyInto(bytes, size, off, off + count)
            size += count
        }
    }

    /**
     * Forgets what was recorded so far, for a body that is being sent again.
     */
    @Synchronized
    fun restart() {
        size = 0
        isTruncated = false
    }

    /**
     * Stops recording and frees the memory.
     */
    @Synchronized
    fun stop() {
        isStopped = true
        bytes = EMPTY
        size = 0
    }

    /**
     * Returns the recorded text and stops recording. Returns null if there was nothing to record.
     */
    @Synchronized
    fun finish(): String? = try {
        if (size == 0) null else decode()
    } finally {
        stop()
    }

    private fun reserve(count: Int): Int {
        if (isStopped || isTruncated) return 0
        val accepted = minOf(count, MAX_BODY_SIZE_BYTES - size)
        isTruncated = accepted < count
        if (size + accepted > bytes.size) {
            val capacity = maxOf(size + accepted, bytes.size * 2, MIN_CAPACITY)
            try {
                bytes = bytes.copyOf(minOf(capacity, MAX_BODY_SIZE_BYTES))
            } catch (_: OutOfMemoryError) {
                stop()
                return 0
            }
        }
        return accepted
    }

    private fun decode(): String {
        val decoder = charset().newDecoder()
            .onMalformedInput(CodingErrorAction.REPLACE)
            .onUnmappableCharacter(CodingErrorAction.REPLACE)
        val text = CharBuffer.allocate((size * decoder.maxCharsPerByte().toDouble()).toInt() + 1)
        // Saying that more input could follow makes the decoder leave out a character that was cut
        // in half at the end.
        decoder.decode(ByteBuffer.wrap(bytes, 0, size), text, false)
        text.flip()
        return if (isTruncated) "$text$BODY_TRUNCATED_MESSAGE" else text.toString()
    }

    private fun charset(): Charset {
        val name = contentType?.let { CHARSET.find(it) }?.groupValues?.get(1)
        return try {
            if (name == null) Charsets.UTF_8 else Charset.forName(name)
        } catch (_: IllegalArgumentException) {
            Charsets.UTF_8
        }
    }

    internal companion object {
        const val MAX_BODY_SIZE_BYTES = 256 * 1024
        const val BODY_TRUNCATED_MESSAGE = "\n... [Body truncated - exceeded 256KB limit]"
        private const val MIN_CAPACITY = 1024
        private val EMPTY = ByteArray(0)
        private val CHARSET = Regex(""";\s*charset\s*=\s*"?([^\s;"]+)""", RegexOption.IGNORE_CASE)

        /**
         * Only JSON is recorded. Anything else, including compressed JSON, shows up as garbled text
         * in the timeline.
         */
        fun isRecordable(contentType: String?, contentEncoding: String?): Boolean {
            val isPlain = contentEncoding.isNullOrBlank() ||
                contentEncoding.trim().equals("identity", ignoreCase = true)
            return isPlain && contentType?.startsWith("application/json", ignoreCase = true) == true
        }
    }
}
