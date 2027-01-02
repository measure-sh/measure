package sh.measure.asm

import com.android.build.api.instrumentation.AsmClassVisitorFactory
import com.android.build.api.instrumentation.ClassData
import org.objectweb.asm.ClassVisitor
import org.objectweb.asm.Label
import org.objectweb.asm.MethodVisitor
import org.objectweb.asm.Opcodes
import org.objectweb.asm.commons.AdviceAdapter
import sh.measure.SemVer
import sh.measure.isVersionCompatible

class OkHttpTransformer : AsmBytecodeTransformer() {
    override val visitorFactoryClass = OkHttpVisitorFactory::class.java

    // Tested from 4.7.0, earlier versions do not have all required event factory overrides
    override val minVersion = SemVer(4, 7, 0)

    // Tested up-to 5.3.2 which is the latest version at the time of writing
    override val maxVersion = SemVer(5, 3, 2)
}

abstract class OkHttpVisitorFactory :
    AsmClassVisitorFactory<TransformerParameters>,
    VersionAwareVisitor<TransformerParameters> {
    override fun isVersionCompatible(
        versions: Map<ModuleInfo, SemVer>,
        minVersion: SemVer,
        maxVersion: SemVer,
    ): Boolean {
        return versions.isVersionCompatible(
            "com.squareup.okhttp3",
            "okhttp",
            minVersion,
            maxVersion,
        )
    }

    override fun createClassVisitor(nextClassVisitor: ClassVisitor): ClassVisitor {
        val versions = parameters.get().versions.get().get()
        val okHttpVersion = versions[ModuleInfo("com.squareup.okhttp3", "okhttp")]
        println("[Measure] OkHttp transformer creating visitor (okhttp3 version: $okHttpVersion)")
        return OkHttpClassVisitor(nextClassVisitor)
    }

    override fun isInstrumentable(classData: ClassData): Boolean {
        return classData.className == "okhttp3.OkHttpClient"
    }
}

class OkHttpClassVisitor(classVisitor: ClassVisitor) : ClassVisitor(Opcodes.ASM9, classVisitor) {
    override fun visitMethod(
        access: Int,
        name: String,
        descriptor: String,
        signature: String?,
        exceptions: Array<String>?,
    ): MethodVisitor {
        val methodVisitor = super.visitMethod(access, name, descriptor, signature, exceptions)
        return if (name == "<init>" && descriptor == "(Lokhttp3/OkHttpClient\$Builder;)V") {
            OkHttpMethodVisitor(Opcodes.ASM9, methodVisitor, access, name, descriptor)
        } else {
            methodVisitor
        }
    }
}

class OkHttpMethodVisitor(
    apiVersion: Int,
    originalVisitor: MethodVisitor,
    access: Int,
    name: String,
    descriptor: String,
) : AdviceAdapter(
    apiVersion,
    originalVisitor,
    access,
    name,
    descriptor,
) {

    // A client made with newBuilder() copies the listener factory and the interceptors of the
    // original client, including the ones added here.
    override fun onMethodEnter() {
        addEventListenerFactory()
        addInterceptor()
    }

    // if (builder.eventListenerFactory !is MeasureEventListenerFactory) {
    //     builder.eventListenerFactory(MeasureEventListenerFactory(builder.eventListenerFactory))
    // }
    private fun addEventListenerFactory() {
        val end = Label()
        loadEventListenerFactory()
        visitTypeInsn(INSTANCEOF, MEASURE_EVENT_LISTENER_FACTORY)
        visitJumpInsn(IFNE, end)

        visitVarInsn(ALOAD, 1)
        visitTypeInsn(NEW, MEASURE_EVENT_LISTENER_FACTORY)
        visitInsn(DUP)
        loadEventListenerFactory()
        visitMethodInsn(
            INVOKESPECIAL,
            MEASURE_EVENT_LISTENER_FACTORY,
            "<init>",
            "(Lokhttp3/EventListener\$Factory;)V",
            false,
        )
        visitMethodInsn(
            INVOKEVIRTUAL,
            OKHTTP_CLIENT_BUILDER,
            "eventListenerFactory",
            "(Lokhttp3/EventListener\$Factory;)Lokhttp3/OkHttpClient\$Builder;",
            false,
        )
        visitInsn(POP)
        visitLabel(end)
    }

    private fun loadEventListenerFactory() {
        visitVarInsn(ALOAD, 1)
        visitMethodInsn(
            INVOKEVIRTUAL,
            OKHTTP_CLIENT_BUILDER,
            "getEventListenerFactory\$okhttp",
            "()Lokhttp3/EventListener\$Factory;",
            false,
        )
    }

    // Measure's interceptor must be last to see the request that the app's interceptors send. If it
    // is already last, the list is not changed, because apps can share a builder between threads.
    //
    // val interceptors = builder.interceptors()
    // if (interceptors.isEmpty() || interceptors[interceptors.size - 1] !is MeasureOkHttpApplicationInterceptor) {
    //     val iterator = interceptors.iterator()
    //     while (iterator.hasNext()) {
    //         if (iterator.next() is MeasureOkHttpApplicationInterceptor) iterator.remove()
    //     }
    //     interceptors.add(MeasureOkHttpApplicationInterceptor())
    // }
    private fun addInterceptor() {
        val add = Label()
        val loop = Label()
        val loopEnd = Label()
        val end = Label()

        loadInterceptors()
        visitMethodInsn(INVOKEINTERFACE, LIST, "isEmpty", "()Z", true)
        visitJumpInsn(IFNE, add)
        loadInterceptors()
        loadInterceptors()
        visitMethodInsn(INVOKEINTERFACE, LIST, "size", "()I", true)
        visitInsn(ICONST_1)
        visitInsn(ISUB)
        visitMethodInsn(INVOKEINTERFACE, LIST, "get", "(I)Ljava/lang/Object;", true)
        visitTypeInsn(INSTANCEOF, MEASURE_INTERCEPTOR)
        visitJumpInsn(IFNE, end)

        // The iterator stays on the stack during the loop.
        loadInterceptors()
        visitMethodInsn(INVOKEINTERFACE, LIST, "iterator", "()Ljava/util/Iterator;", true)
        visitLabel(loop)
        visitInsn(DUP)
        visitMethodInsn(INVOKEINTERFACE, ITERATOR, "hasNext", "()Z", true)
        visitJumpInsn(IFEQ, loopEnd)
        visitInsn(DUP)
        visitMethodInsn(INVOKEINTERFACE, ITERATOR, "next", "()Ljava/lang/Object;", true)
        visitTypeInsn(INSTANCEOF, MEASURE_INTERCEPTOR)
        visitJumpInsn(IFEQ, loop)
        visitInsn(DUP)
        visitMethodInsn(INVOKEINTERFACE, ITERATOR, "remove", "()V", true)
        visitJumpInsn(GOTO, loop)
        visitLabel(loopEnd)
        visitInsn(POP)

        visitLabel(add)
        loadInterceptors()
        visitTypeInsn(NEW, MEASURE_INTERCEPTOR)
        visitInsn(DUP)
        visitMethodInsn(INVOKESPECIAL, MEASURE_INTERCEPTOR, "<init>", "()V", false)
        visitMethodInsn(INVOKEINTERFACE, LIST, "add", "(Ljava/lang/Object;)Z", true)
        visitInsn(POP)
        visitLabel(end)
    }

    private fun loadInterceptors() {
        visitVarInsn(ALOAD, 1)
        visitMethodInsn(INVOKEVIRTUAL, OKHTTP_CLIENT_BUILDER, "interceptors", "()Ljava/util/List;", false)
    }

    private companion object {
        const val MEASURE_EVENT_LISTENER_FACTORY = "sh/measure/android/okhttp/MeasureEventListenerFactory"
        const val MEASURE_INTERCEPTOR = "sh/measure/android/okhttp/MeasureOkHttpApplicationInterceptor"
        const val OKHTTP_CLIENT_BUILDER = "okhttp3/OkHttpClient\$Builder"
        const val LIST = "java/util/List"
        const val ITERATOR = "java/util/Iterator"
    }
}
