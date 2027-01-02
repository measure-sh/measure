package sh.measure.android.httpurl

import sh.measure.android.Measure
import java.io.InputStream
import java.net.URL
import java.net.URLConnection

/**
 * Public entry point that the Gradle plugin's bytecode rewrite calls into.
 *
 * After every `URL.openConnection()` / `URL.openConnection(Proxy)` callsite, the
 * plugin emits an `INVOKESTATIC` to [wrap], replacing the returned
 * [URLConnection] with one of the Measure wrappers.
 *
 * `URL.openStream()` callsites are rewritten to call [openStream] directly so
 * we capture the implicit `openConnection().getInputStream()` chain too.
 *
 * Changing this API may break the bytecode rewrite.
 */
object MsrHttpUrlFactory {
    @JvmStatic
    fun wrap(connection: URLConnection?): URLConnection? {
        if (connection == null) return null
        return Measure.getHttpUrlConnectionEventCollector()?.wrap(connection) ?: connection
    }

    @JvmStatic
    fun openStream(url: URL): InputStream {
        val wrapped = wrap(url.openConnection()) ?: return url.openStream()
        return wrapped.getInputStream()
    }
}
