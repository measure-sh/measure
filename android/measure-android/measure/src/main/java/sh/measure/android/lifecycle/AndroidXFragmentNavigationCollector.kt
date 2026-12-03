package sh.measure.android.lifecycle

import android.content.Context
import android.content.res.Resources
import android.os.Bundle
import android.view.View
import androidx.fragment.app.Fragment
import androidx.fragment.app.FragmentManager
import androidx.navigation.NavController
import androidx.navigation.NavDestination
import androidx.navigation.fragment.NavHostFragment
import androidx.navigation.fragment.findNavController
import sh.measure.android.config.ConfigProvider
import sh.measure.android.events.Attachment
import sh.measure.android.events.EventType
import sh.measure.android.events.SignalProcessor
import sh.measure.android.layoutinspector.LayoutSnapshotCollector
import sh.measure.android.navigation.ScreenViewData
import sh.measure.android.utils.TimeProvider
import sh.measure.android.utils.ValidationLimits
import sh.measure.android.utils.isClassAvailable

internal class AndroidXFragmentNavigationCollector(
    private val signalProcessor: SignalProcessor,
    private val timeProvider: TimeProvider,
    private val configProvider: ConfigProvider,
    private val layoutSnapshotCollector: LayoutSnapshotCollector,
    private val isEnabled: () -> Boolean,
) : FragmentLifecycleAdapter(),
    NavController.OnDestinationChangedListener {

    override fun onFragmentViewCreated(
        fm: FragmentManager,
        f: Fragment,
        v: View,
        savedInstanceState: Bundle?,
    ) {
        safelyTrackAndroidxNavChanges(f)
    }

    override fun onFragmentViewDestroyed(fm: FragmentManager, f: Fragment) {
        safelyRemoveAndroidxNavChanges(f)
    }

    override fun onDestinationChanged(
        controller: NavController,
        destination: NavDestination,
        arguments: Bundle?,
    ) {
        if (!isEnabled()) {
            return
        }
        val displayName = getDisplayName(controller.context, destination.id)
        val timestamp = timeProvider.now()
        if (configProvider.layoutSnapshotScreenViewEnabled) {
            layoutSnapshotCollector.captureAttachmentAfterNextDraw { attachment ->
                trackScreenView(displayName, timestamp, attachment)
            }
        } else {
            trackScreenView(displayName, timestamp)
        }
    }

    private fun trackScreenView(displayName: String, timestamp: Long, attachment: Attachment? = null) {
        if (!isEnabled()) {
            return
        }
        signalProcessor.track(
            type = EventType.SCREEN_VIEW,
            timestamp = timestamp,
            data = ScreenViewData(name = displayName.take(ValidationLimits.SCREEN_VIEW_NAME)),
            attachments = listOfNotNull(attachment).toMutableList(),
        )
    }

    private fun safelyTrackAndroidxNavChanges(f: Fragment) {
        try {
            if (hasAndroidxFragmentNavigation() && f is NavHostFragment) {
                f.findNavController().addOnDestinationChangedListener(this)
            }
        } catch (e: IllegalStateException) {
            // ignore
        }
    }

    private fun safelyRemoveAndroidxNavChanges(f: Fragment) {
        try {
            if (hasAndroidxFragmentNavigation() && f is NavHostFragment) {
                f.findNavController().removeOnDestinationChangedListener(this)
            }
        } catch (e: IllegalStateException) {
            // ignore
        }
    }

    private fun getDisplayName(context: Context, id: Int): String = if (id <= 0x00FFFFFF) {
        id.toString()
    } else {
        try {
            context.resources.getResourceName(id)
        } catch (e: Resources.NotFoundException) {
            id.toString()
        }
    }

    private fun hasAndroidxFragmentNavigation() = isClassAvailable("androidx.navigation.fragment.NavHostFragment")
}
