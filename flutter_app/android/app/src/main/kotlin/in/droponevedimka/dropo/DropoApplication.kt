package `in`.droponevedimka.dropo

import android.app.Application
import android.content.ComponentName
import android.content.pm.PackageManager
import android.os.Build
import android.os.Handler
import android.os.Looper

internal enum class LauncherMark(val activityName: String) {
    Idle("in.droponevedimka.dropo.LauncherIdle"),
    Connected("in.droponevedimka.dropo.LauncherConnected"),
    Error("in.droponevedimka.dropo.LauncherError"),
}

class DropoApplication : Application(), DropoVpnRuntime.Listener {
    private val mainHandler = Handler(Looper.getMainLooper())
    private val openScreens = mutableSetOf<MainActivity>()
    private var applied: LauncherMark? = null
    private val refresh = Runnable {
        // Android can remove a task when its launcher alias is disabled,
        // even when PackageManager.DONT_KILL_APP keeps the process alive.
        if (openScreens.isNotEmpty()) return@Runnable
        val mark = when (DropoVpnRuntime.snapshot()["state"]) {
            "connected" -> LauncherMark.Connected
            "failed" -> LauncherMark.Error
            else -> LauncherMark.Idle
        }
        if (mark != applied) {
            updateLauncher(mark)
            applied = mark
        }
    }

    override fun onCreate() {
        super.onCreate()
        DropoVpnRuntime.addListener(this)
    }

    override fun onEvent(event: Map<String, Any?>) {
        if (event["name"] == "android-service-status") scheduleLauncherRefresh()
    }

    internal fun onMainScreenOpened(activity: MainActivity) {
        openScreens.add(activity)
    }

    internal fun onMainScreenClosed(activity: MainActivity) {
        if (openScreens.remove(activity) && openScreens.isEmpty()) {
            scheduleLauncherRefresh()
        }
    }

    private fun scheduleLauncherRefresh() {
        mainHandler.removeCallbacks(refresh)
        mainHandler.post(refresh)
    }

    private fun updateLauncher(active: LauncherMark) {
        val changes = (listOf(active) + LauncherMark.entries.filter { it != active }).mapNotNull { mark ->
            val component = ComponentName(packageName, mark.activityName)
            val current = packageManager.getComponentEnabledSetting(component)
            val enabled = when (current) {
                PackageManager.COMPONENT_ENABLED_STATE_DEFAULT -> mark == LauncherMark.Idle
                else -> current == PackageManager.COMPONENT_ENABLED_STATE_ENABLED
            }
            if (enabled == (mark == active)) return@mapNotNull null
            val state = if (mark == active) PackageManager.COMPONENT_ENABLED_STATE_ENABLED
                        else PackageManager.COMPONENT_ENABLED_STATE_DISABLED
            component to state
        }
        if (changes.isEmpty()) return
        if (Build.VERSION.SDK_INT >= 33) {
            packageManager.setComponentEnabledSettings(changes.map { (component, state) ->
                PackageManager.ComponentEnabledSetting(component, state, PackageManager.DONT_KILL_APP)
            })
        } else {
            // Make the new launcher available before removing its predecessor.
            for ((component, state) in changes) {
                packageManager.setComponentEnabledSetting(component, state, PackageManager.DONT_KILL_APP)
            }
        }
    }
}
