package ops.oasis.oasis_mobile

import android.app.NotificationChannel
import android.app.NotificationChannelGroup
import android.app.NotificationManager
import android.graphics.Color
import android.os.Build
import android.os.Bundle
import android.view.Display
import io.flutter.embedding.android.FlutterActivity

class MainActivity : FlutterActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableHighRefreshRate()
        ensureNotificationChannels()
    }

    override fun onResume() {
        super.onResume()
        enableHighRefreshRate()
    }

    /**
     * Create grouped Android 8+ notification channels so users can customize critical
     * alerts, recovery alerts, and the silent background monitor independently.
     */
    private fun ensureNotificationChannels() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        val manager = getSystemService(NotificationManager::class.java) ?: return
        val groupId = "oasis_notifications"
        manager.createNotificationChannelGroup(
            NotificationChannelGroup(groupId, "Oasis 矿场告警"),
        )
        val channels = listOf(
            NotificationChannel(
                "oasis_alerts_critical",
                "矿机告警（离线 / 高温 / 故障）",
                NotificationManager.IMPORTANCE_HIGH,
            ).apply {
                group = groupId
                description = "矿机离线、GPU 高温或矿工故障时立即弹出强提醒"
                enableVibration(true)
                enableLights(true)
                lightColor = Color.parseColor("#F0555F")
                setShowBadge(true)
            },
            NotificationChannel(
                "oasis_alerts_recovery",
                "矿机恢复上线",
                NotificationManager.IMPORTANCE_DEFAULT,
            ).apply {
                group = groupId
                description = "离线矿机恢复上线时通知"
                enableLights(true)
                lightColor = Color.parseColor("#10B981")
                setShowBadge(true)
            },
            NotificationChannel(
                "oasis_monitor",
                "后台常驻监控",
                NotificationManager.IMPORTANCE_LOW,
            ).apply {
                group = groupId
                description = "保持后台定时检查 Oasis 主控新告警（静默常驻）"
                setShowBadge(false)
                setSound(null, null)
            },
        )
        manager.createNotificationChannels(channels)
    }

    /**
     * Request the highest refresh-rate display mode matching the active physical resolution
     * (90Hz / 120Hz / 144Hz OLED panels) so Flutter renders at native high refresh rate.
     */
    private fun enableHighRefreshRate() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) return
        val activeDisplay: Display = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            display ?: return
        } else {
            @Suppress("DEPRECATION")
            windowManager.defaultDisplay ?: return
        }
        val current = activeDisplay.mode
        val best = activeDisplay.supportedModes
            .filter {
                it.physicalWidth == current.physicalWidth &&
                    it.physicalHeight == current.physicalHeight
            }
            .maxByOrNull { it.refreshRate }
            ?: return
        val attrs = window.attributes
        if (attrs.preferredDisplayModeId != best.modeId ||
            attrs.preferredRefreshRate != best.refreshRate
        ) {
            attrs.preferredDisplayModeId = best.modeId
            attrs.preferredRefreshRate = best.refreshRate
            window.attributes = attrs
        }
    }
}
