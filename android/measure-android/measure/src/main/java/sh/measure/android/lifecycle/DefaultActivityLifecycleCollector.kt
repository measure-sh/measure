package sh.measure.android.lifecycle

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import androidx.fragment.app.FragmentActivity
import curtains.onNextDraw
import sh.measure.android.config.ConfigProvider
import sh.measure.android.events.Attachment
import sh.measure.android.events.EventType
import sh.measure.android.events.SignalProcessor
import sh.measure.android.layoutinspector.LayoutSnapshotCollector
import sh.measure.android.mainHandler
import sh.measure.android.postAtFrontOfQueueAsync
import sh.measure.android.tracing.AttributeName
import sh.measure.android.tracing.CheckpointName
import sh.measure.android.tracing.Span
import sh.measure.android.tracing.SpanName
import sh.measure.android.tracing.SpanStatus
import sh.measure.android.tracing.Tracer
import sh.measure.android.utils.TimeProvider
import sh.measure.android.utils.ValidationLimits
import sh.measure.android.utils.isClassAvailable
import java.util.concurrent.atomic.AtomicBoolean

internal interface ActivityLifecycleCollector {
    fun register()
    fun unregister()
}

internal class DefaultActivityLifecycleCollector(
    private val appLifecycleManager: AppLifecycleManager,
    private val signalProcessor: SignalProcessor,
    private val timeProvider: TimeProvider,
    private val configProvider: ConfigProvider,
    private val tracer: Tracer,
    private val layoutSnapshotCollector: LayoutSnapshotCollector,
) : ActivityLifecycleCollector,
    ActivityLifecycleListener {
    private val createdActivities = mutableMapOf<String, Span>()
    private val fragmentLifecycleCollector by lazy {
        FragmentLifecycleCollector(signalProcessor, timeProvider, configProvider, tracer) { enabled.get() }
    }
    private val androidXFragmentNavigationCollector by lazy {
        AndroidXFragmentNavigationCollector(signalProcessor, timeProvider, configProvider, layoutSnapshotCollector) { enabled.get() }
    }

    private val isListening = AtomicBoolean(false)
    private val enabled = AtomicBoolean(false)
    private var firstActivityHash: String? = null

    override fun register() {
        if (!isListening.getAndSet(true)) {
            appLifecycleManager.addListener(this)
        }
        enabled.set(true)
    }

    /**
     * Stops tracking but keeps listening to activities. An activity created while tracking is
     * off still needs its fragment callbacks attached, otherwise its fragments would be missed
     * once tracking is turned on again.
     */
    override fun unregister() {
        enabled.set(false)
    }

    override fun onActivityPreCreated(activity: Activity, savedInstanceState: Bundle?) {
        createTtidSpan(activity)
    }

    override fun onActivityCreated(activity: Activity, savedInstanceState: Bundle?) {
        createTtidSpan(activity)

        registerFragmentLifecycleCollector(activity)
        registerAndroidXFragmentNavigationCollector(activity)
        if (!enabled.get()) {
            return
        }
        val intentData = getIntentData(activity.intent)
        signalProcessor.track(
            timestamp = timeProvider.now(),
            type = EventType.LIFECYCLE_ACTIVITY,
            data = ActivityLifecycleData(
                type = ActivityLifecycleType.CREATED,
                class_name = activity.javaClass.name.take(ValidationLimits.ACTIVITY_CLASS_NAME),
                saved_instance_state = savedInstanceState != null,
                intent = intentData,
            ),
        )
    }

    override fun onActivityStarted(activity: Activity) {
        val activityIdentityHash = Integer.toHexString(System.identityHashCode(activity))
        val ttidSpan = createdActivities[activityIdentityHash]
        ttidSpan?.setCheckpoint(CheckpointName.ACTIVITY_STARTED)
    }

    override fun onActivityResumed(activity: Activity) {
        if (!enabled.get()) {
            // The TTID span ends on the first draw after this resume. Discard it here, otherwise
            // a resume after the next start would end it with a duration that covers the time
            // the SDK was stopped.
            createdActivities.remove(Integer.toHexString(System.identityHashCode(activity)))
            return
        }
        val timestamp = timeProvider.now()
        if (configProvider.layoutSnapshotScreenViewEnabled) {
            layoutSnapshotCollector.captureAttachmentAfterNextDraw(activity.window) { attachment ->
                trackActivityResumed(activity, timestamp, attachment)
            }
        } else {
            trackActivityResumed(activity, timestamp)
        }

        activity.window.onNextDraw {
            mainHandler.postAtFrontOfQueueAsync {
                val activityIdentityHash = Integer.toHexString(System.identityHashCode(activity))
                val ttidSpan = createdActivities[activityIdentityHash]
                ttidSpan?.setCheckpoint(CheckpointName.ACTIVITY_RESUMED)
                endActivityTtidSpan(activityIdentityHash)
            }
        }
    }

    override fun onActivityPaused(activity: Activity) {
        if (!enabled.get()) {
            return
        }
        signalProcessor.track(
            timestamp = timeProvider.now(),
            type = EventType.LIFECYCLE_ACTIVITY,
            data = ActivityLifecycleData(
                type = ActivityLifecycleType.PAUSED,
                class_name = activity.javaClass.name.take(ValidationLimits.ACTIVITY_CLASS_NAME),
            ),
        )
    }

    override fun onActivityDestroyed(activity: Activity) {
        createdActivities.remove(Integer.toHexString(System.identityHashCode(activity)))
        if (isAndroidXFragmentAvailable() && activity is FragmentActivity) {
            activity.supportFragmentManager.unregisterFragmentLifecycleCallbacks(
                fragmentLifecycleCollector,
            )
        }
        if (!enabled.get()) {
            return
        }
        signalProcessor.track(
            timestamp = timeProvider.now(),
            type = EventType.LIFECYCLE_ACTIVITY,
            data = ActivityLifecycleData(
                type = ActivityLifecycleType.DESTROYED,
                class_name = activity.javaClass.name.take(ValidationLimits.ACTIVITY_CLASS_NAME),
            ),
        )
    }

    private fun trackActivityResumed(activity: Activity, timestamp: Long, attachment: Attachment? = null) {
        if (!enabled.get()) {
            return
        }
        signalProcessor.track(
            timestamp = timestamp,
            type = EventType.LIFECYCLE_ACTIVITY,
            data = ActivityLifecycleData(
                type = ActivityLifecycleType.RESUMED,
                class_name = activity.javaClass.name.take(ValidationLimits.ACTIVITY_CLASS_NAME),
            ),
            attachments = listOfNotNull(attachment).toMutableList(),
        )
    }

    private fun registerAndroidXFragmentNavigationCollector(activity: Activity) {
        if (isAndroidXFragmentNavigationAvailable() && activity is FragmentActivity) {
            activity.supportFragmentManager.registerFragmentLifecycleCallbacks(
                androidXFragmentNavigationCollector,
                true,
            )
        }
    }

    private fun registerFragmentLifecycleCollector(activity: Activity) {
        if (isAndroidXFragmentAvailable() && activity is FragmentActivity) {
            activity.supportFragmentManager.registerFragmentLifecycleCallbacks(
                fragmentLifecycleCollector,
                true,
            )
        }
    }

    private fun getIntentData(intent: Intent?): String? {
        if (configProvider.trackActivityIntentData) {
            return intent?.dataString
        }
        return null
    }

    private fun createTtidSpan(activity: Activity) {
        val identityHash = Integer.toHexString(System.identityHashCode(activity))
        setFirstActivityHash(identityHash)
        if (!enabled.get() || !configProvider.ttidTraceEnabled) {
            return
        }
        if (!createdActivities.containsKey(identityHash)) {
            createdActivities[identityHash] = startActivityTtidSpan(activity)
        }
    }

    private fun startActivityTtidSpan(activity: Activity): Span {
        val span = tracer.spanBuilder(
            SpanName.activityTtidSpan(
                activity.javaClass.name,
                configProvider.maxSpanNameLength,
            ),
        ).startSpan()
        span.setCheckpoint(CheckpointName.ACTIVITY_CREATED)
        return span
    }

    private fun endActivityTtidSpan(activityIdentityHash: String) {
        val ttidSpan = createdActivities[activityIdentityHash]

        if (firstActivityHash == activityIdentityHash) {
            ttidSpan?.setAttribute(AttributeName.APP_STARTUP_FIRST_ACTIVITY, true)
        }

        ttidSpan?.setStatus(SpanStatus.Ok)?.end()
        if (activityIdentityHash in createdActivities && ttidSpan != null) {
            createdActivities.remove(activityIdentityHash)
        }
    }

    private fun setFirstActivityHash(identityHash: String) {
        if (firstActivityHash == null) {
            firstActivityHash = identityHash
        }
    }

    private fun isAndroidXFragmentAvailable() = isClassAvailable("androidx.fragment.app.FragmentActivity")

    private fun isAndroidXFragmentNavigationAvailable() = isClassAvailable("androidx.navigation.fragment.NavHostFragment")
}
