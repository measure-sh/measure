package sh.measure.android.httpurl

import android.os.Build
import androidx.annotation.RequiresApi
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.URL
import java.security.Permission
import java.security.Principal
import java.security.cert.Certificate
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLPeerUnverifiedException
import javax.net.ssl.SSLSocketFactory

/**
 * HTTPS counterpart of [MsrHttpURLConnection]. Required because user code
 * frequently casts the result of [java.net.URL.openConnection] to
 * [HttpsURLConnection] and calls TLS-specific getters; our wrapper must extend
 * [HttpsURLConnection] for those casts to succeed.
 */
internal class MsrHttpsURLConnection(
    private val delegate: HttpsURLConnection,
    private val recorder: HttpUrlConnectionRecorder,
) : HttpsURLConnection(delegate.url) {
    override fun disconnect() = recorder.disconnect()

    override fun usingProxy(): Boolean = delegate.usingProxy()

    override fun connect() = recorder.connect { delegate.connect() }

    override fun getInputStream(): InputStream? = recorder.inputStream()

    override fun getErrorStream(): InputStream? = recorder.errorStream()

    override fun getOutputStream(): OutputStream? = recorder.outputStream()

    override fun getContent(): Any? = recorder.content { delegate.content }

    override fun getContent(classes: Array<out Class<*>>?): Any? = recorder.content { delegate.getContent(classes) }

    override fun getResponseCode(): Int = recorder.awaitResponse { delegate.responseCode }

    override fun getResponseMessage(): String? = recorder.awaitResponse { delegate.responseMessage }

    override fun getContentLength(): Int = recorder.awaitResponse { delegate.contentLength }

    @RequiresApi(Build.VERSION_CODES.N)
    override fun getContentLengthLong(): Long = recorder.awaitResponse { delegate.contentLengthLong }

    override fun getContentType(): String? = recorder.awaitResponse { delegate.contentType }

    override fun getContentEncoding(): String? = recorder.awaitResponse { delegate.contentEncoding }

    override fun getExpiration(): Long = recorder.awaitResponse { delegate.expiration }

    override fun getDate(): Long = recorder.awaitResponse { delegate.date }

    override fun getLastModified(): Long = recorder.awaitResponse { delegate.lastModified }

    override fun getHeaderField(name: String?): String? = recorder.awaitResponse { delegate.getHeaderField(name) }

    override fun getHeaderField(n: Int): String? = recorder.awaitResponse { delegate.getHeaderField(n) }

    override fun getHeaderFieldKey(n: Int): String? = recorder.awaitResponse { delegate.getHeaderFieldKey(n) }

    override fun getHeaderFields(): Map<String, List<String>>? = recorder.awaitResponse { delegate.headerFields }

    override fun getHeaderFieldInt(name: String?, default: Int): Int = recorder.awaitResponse { delegate.getHeaderFieldInt(name, default) }

    @RequiresApi(Build.VERSION_CODES.N)
    override fun getHeaderFieldLong(name: String?, default: Long): Long = recorder.awaitResponse { delegate.getHeaderFieldLong(name, default) }

    override fun getHeaderFieldDate(name: String?, default: Long): Long = recorder.awaitResponse { delegate.getHeaderFieldDate(name, default) }

    override fun getCipherSuite(): String? = delegate.cipherSuite

    @Throws(SSLPeerUnverifiedException::class)
    override fun getPeerPrincipal(): Principal? = delegate.peerPrincipal

    override fun getLocalPrincipal(): Principal? = delegate.localPrincipal

    @Throws(SSLPeerUnverifiedException::class)
    override fun getServerCertificates(): Array<Certificate>? = delegate.serverCertificates

    override fun getLocalCertificates(): Array<Certificate>? = delegate.localCertificates

    override fun getHostnameVerifier(): HostnameVerifier? = delegate.hostnameVerifier

    override fun setHostnameVerifier(v: HostnameVerifier?) {
        delegate.hostnameVerifier = v
    }

    override fun getSSLSocketFactory(): SSLSocketFactory? = delegate.sslSocketFactory

    override fun setSSLSocketFactory(sf: SSLSocketFactory?) {
        delegate.sslSocketFactory = sf
    }

    override fun setRequestMethod(method: String?) {
        delegate.requestMethod = method
    }

    override fun getRequestMethod(): String? = delegate.requestMethod

    override fun getInstanceFollowRedirects(): Boolean = delegate.instanceFollowRedirects

    override fun setInstanceFollowRedirects(followRedirects: Boolean) {
        delegate.instanceFollowRedirects = followRedirects
    }

    override fun setChunkedStreamingMode(chunklen: Int) {
        delegate.setChunkedStreamingMode(chunklen)
    }

    override fun setFixedLengthStreamingMode(contentLength: Int) {
        delegate.setFixedLengthStreamingMode(contentLength)
    }

    override fun setFixedLengthStreamingMode(contentLength: Long) {
        delegate.setFixedLengthStreamingMode(contentLength)
    }

    override fun getURL(): URL? = delegate.url

    @Throws(IOException::class)
    override fun getPermission(): Permission? = delegate.permission

    override fun setDoInput(doinput: Boolean) {
        delegate.doInput = doinput
    }

    override fun getDoInput(): Boolean = delegate.doInput

    override fun setDoOutput(dooutput: Boolean) {
        delegate.doOutput = dooutput
    }

    override fun getDoOutput(): Boolean = delegate.doOutput

    override fun setAllowUserInteraction(allowuserinteraction: Boolean) {
        delegate.allowUserInteraction = allowuserinteraction
    }

    override fun getAllowUserInteraction(): Boolean = delegate.allowUserInteraction

    override fun setUseCaches(usecaches: Boolean) {
        delegate.useCaches = usecaches
    }

    override fun getUseCaches(): Boolean = delegate.useCaches

    override fun setIfModifiedSince(ifmodifiedsince: Long) {
        delegate.ifModifiedSince = ifmodifiedsince
    }

    override fun getIfModifiedSince(): Long = delegate.ifModifiedSince

    override fun getDefaultUseCaches(): Boolean = delegate.defaultUseCaches

    override fun setDefaultUseCaches(defaultusecaches: Boolean) {
        delegate.defaultUseCaches = defaultusecaches
    }

    override fun setRequestProperty(key: String?, value: String?) {
        delegate.setRequestProperty(key, value)
    }

    override fun addRequestProperty(key: String?, value: String?) {
        delegate.addRequestProperty(key, value)
    }

    override fun getRequestProperty(key: String?): String? = delegate.getRequestProperty(key)

    override fun getRequestProperties(): Map<String, List<String>>? = delegate.requestProperties

    override fun setConnectTimeout(timeout: Int) {
        delegate.connectTimeout = timeout
    }

    override fun getConnectTimeout(): Int = delegate.connectTimeout

    override fun setReadTimeout(timeout: Int) {
        delegate.readTimeout = timeout
    }

    override fun getReadTimeout(): Int = delegate.readTimeout

    override fun toString(): String = delegate.toString()
}
