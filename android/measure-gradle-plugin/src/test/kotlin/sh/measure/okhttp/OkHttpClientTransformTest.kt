package sh.measure.okhttp

import okhttp3.Call
import okhttp3.EventListener
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import org.junit.Assert.assertEquals
import org.junit.Test
import org.objectweb.asm.ClassReader
import org.objectweb.asm.ClassWriter
import sh.measure.android.okhttp.MeasureEventListenerFactory
import sh.measure.android.okhttp.MeasureOkHttpApplicationInterceptor
import sh.measure.asm.OkHttpClassVisitor
import java.util.concurrent.Callable

class OkHttpClientTransformTest {
    @Test
    fun `adds one interceptor and listener when a client is built`() {
        assertEquals(listOf("app", "measure", "listener: measure, app"), run(NewClient::class.java))
    }

    @Test
    fun `keeps one interceptor and listener when a client is built from another client`() {
        assertEquals(listOf("app", "measure", "listener: measure, app"), run(DerivedClient::class.java))
    }

    @Test
    fun `keeps its interceptor last when the app adds one to a client built from another client`() {
        assertEquals(
            listOf("app", "app", "measure", "listener: measure, app"),
            run(DerivedClientWithInterceptor::class.java),
        )
    }

    @Test
    fun `wraps the new listener when the app replaces it on a client built from another client`() {
        assertEquals(listOf("measure", "listener: measure, app"), run(DerivedClientWithListener::class.java))
    }

    @Test
    fun `keeps one interceptor and listener when a builder is used twice`() {
        assertEquals(listOf("app", "measure", "listener: measure, app"), run(ReusedBuilder::class.java))
    }

    private fun run(scenario: Class<out Callable<List<String>>>): List<String> {
        val loaded = TransformingClassLoader(javaClass.classLoader).loadClass(scenario.name)
        @Suppress("UNCHECKED_CAST")
        return (loaded.getDeclaredConstructor().newInstance() as Callable<List<String>>).call()
    }

    // Loads its own copy of OkHttp, so that other tests keep using the original OkHttpClient.
    private class TransformingClassLoader(parent: ClassLoader) : ClassLoader(parent) {
        override fun loadClass(name: String, resolve: Boolean): Class<*> {
            if (!name.startsWith("okhttp3.") && !name.startsWith("sh.measure.")) {
                return super.loadClass(name, resolve)
            }
            return findLoadedClass(name) ?: run {
                val original = parent.getResourceAsStream("${name.replace('.', '/')}.class")!!.use { it.readBytes() }
                val bytes = if (name == "okhttp3.OkHttpClient") transform(original) else original
                defineClass(name, bytes, 0, bytes.size)
            }
        }

        private fun transform(original: ByteArray): ByteArray {
            val writer = ClassWriter(ClassWriter.COMPUTE_FRAMES)
            ClassReader(original).accept(OkHttpClassVisitor(writer), ClassReader.SKIP_FRAMES)
            return writer.toByteArray()
        }
    }

    class NewClient : Callable<List<String>> {
        override fun call() = describe(appClient())
    }

    class DerivedClient : Callable<List<String>> {
        override fun call() = describe(appClient().newBuilder().build().newBuilder().build())
    }

    class DerivedClientWithInterceptor : Callable<List<String>> {
        override fun call() = describe(appClient().newBuilder().addInterceptor(AppInterceptor()).build())
    }

    class DerivedClientWithListener : Callable<List<String>> {
        override fun call() = describe(OkHttpClient().newBuilder().eventListenerFactory(AppListenerFactory()).build())
    }

    class ReusedBuilder : Callable<List<String>> {
        override fun call(): List<String> {
            val builder = appClient().newBuilder()
            builder.build()
            return describe(builder.build())
        }
    }

    class AppInterceptor : Interceptor {
        override fun intercept(chain: Interceptor.Chain) = chain.proceed(chain.request())
    }

    class AppListenerFactory : EventListener.Factory {
        override fun create(call: Call) = EventListener.NONE
    }
}

private fun appClient() = OkHttpClient.Builder()
    .addInterceptor(OkHttpClientTransformTest.AppInterceptor())
    .eventListenerFactory(OkHttpClientTransformTest.AppListenerFactory())
    .build()

private fun describe(client: OkHttpClient): List<String> {
    val listeners = generateSequence(client.eventListenerFactory) { factory ->
        (factory as? MeasureEventListenerFactory)?.let {
            MeasureEventListenerFactory::class.java.getDeclaredField("delegate")
                .apply { isAccessible = true }
                .get(it) as EventListener.Factory?
        }
    }
    return client.interceptors.map { if (it is MeasureOkHttpApplicationInterceptor) "measure" else "app" } +
        listeners.joinToString(prefix = "listener: ") { if (it is MeasureEventListenerFactory) "measure" else "app" }
}
