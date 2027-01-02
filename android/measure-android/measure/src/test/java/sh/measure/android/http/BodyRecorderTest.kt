package sh.measure.android.http

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import sh.measure.android.http.BodyRecorder.Companion.BODY_TRUNCATED_MESSAGE
import sh.measure.android.http.BodyRecorder.Companion.MAX_BODY_SIZE_BYTES

class BodyRecorderTest {
    private val recorder = BodyRecorder("application/json")

    @Test
    fun `records bytes from every write method`() {
        recorder.write('a'.code)
        recorder.write("xbcx".toByteArray(), 1, 2)
        recorder.write("d".toByteArray())

        assertEquals("abcd", recorder.finish())
    }

    @Test
    fun `returns null when nothing is written`() {
        assertNull(recorder.finish())
    }

    @Test
    fun `does not truncate a body that is exactly at the limit`() {
        val body = "a".repeat(MAX_BODY_SIZE_BYTES)
        recorder.write(body.toByteArray())

        assertEquals(body, recorder.finish())
    }

    @Test
    fun `truncates a body that is over the limit`() {
        recorder.write("a".repeat(MAX_BODY_SIZE_BYTES).toByteArray())
        recorder.write('b'.code)
        recorder.write('c'.code)

        assertFalse(recorder.isRecording)
        assertEquals("a".repeat(MAX_BODY_SIZE_BYTES) + BODY_TRUNCATED_MESSAGE, recorder.finish())
    }

    @Test
    fun `drops a partial character at the size limit`() {
        val start = "a".repeat(MAX_BODY_SIZE_BYTES - 2)
        recorder.write("$start😀".toByteArray())

        assertEquals(start + BODY_TRUNCATED_MESSAGE, recorder.finish())
    }

    @Test
    fun `decodes using the charset in the content type`() {
        val recorder = BodyRecorder("application/json; charset=\"ISO-8859-1\"")
        recorder.write("é".toByteArray(Charsets.ISO_8859_1))

        assertEquals("é", recorder.finish())
    }

    @Test
    fun `decodes as UTF-8 when the charset is unknown`() {
        val recorder = BodyRecorder("application/json; charset=nope")
        recorder.write("é".toByteArray())

        assertEquals("é", recorder.finish())
    }

    @Test
    fun `restart clears the recorded body`() {
        recorder.write(ByteArray(MAX_BODY_SIZE_BYTES + 1))
        recorder.restart()
        recorder.write("second".toByteArray())

        assertEquals("second", recorder.finish())
    }

    @Test
    fun `does not record after finish is called`() {
        recorder.write("a".toByteArray())
        recorder.finish()
        recorder.write("b".toByteArray())

        assertFalse(recorder.isRecording)
        assertNull(recorder.finish())
    }

    @Test
    fun `does not use more memory than the limit when a body is written in small chunks`() {
        val chunk = ByteArray(20) { 'a'.code.toByte() }
        val bytes = BodyRecorder::class.java.getDeclaredField("bytes").apply { isAccessible = true }

        repeat(1_000_000 / chunk.size) { recorder.write(chunk) }

        assertEquals(MAX_BODY_SIZE_BYTES, (bytes.get(recorder) as ByteArray).size)
    }

    @Test
    fun `allows only uncompressed JSON`() {
        assertTrue(BodyRecorder.isRecordable("application/json", null))
        assertTrue(BodyRecorder.isRecordable("Application/JSON; charset=utf-8", "identity"))
        assertFalse(BodyRecorder.isRecordable("application/json", "gzip"))
        assertFalse(BodyRecorder.isRecordable("image/png", null))
        assertFalse(BodyRecorder.isRecordable(null, null))
    }
}
