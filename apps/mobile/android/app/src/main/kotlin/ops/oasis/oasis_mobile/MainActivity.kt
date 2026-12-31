package ops.oasis.oasis_mobile

import android.app.NotificationChannel
import android.app.NotificationChannelGroup
import android.app.NotificationManager
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Color
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.view.Display
import androidx.core.content.FileProvider
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import java.io.File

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

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        MethodChannel(
            flutterEngine.dartExecutor.binaryMessenger,
            "ops.oasis.oasis_mobile/updater",
        ).setMethodCallHandler { call, result ->
            when (call.method) {
                "getAppVersion" -> {
                    try {
                        val pm = packageManager
                        val info = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                            pm.getPackageInfo(packageName, PackageManager.PackageInfoFlags.of(0))
                        } else {
                            @Suppress("DEPRECATION")
                            pm.getPackageInfo(packageName, 0)
                        }
                        val code = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                            info.longVersionCode
                        } else {
                            @Suppress("DEPRECATION")
                            info.versionCode.toLong()
                        }
                        result.success(
                            mapOf(
                                "versionName" to (info.versionName ?: "2.0.0"),
                                "versionCode" to code,
                            ),
                        )
                    } catch (e: Exception) {
                        result.error("VERSION_ERROR", e.message, null)
                    }
                }

                "getUpdateCacheDir" -> {
                    val dir = File(cacheDir, "updates")
                    if (!dir.exists()) dir.mkdirs()
                    result.success(dir.absolutePath)
                }

                "canInstallPackages" -> {
                    val allowed = Build.VERSION.SDK_INT < Build.VERSION_CODES.O ||
                        packageManager.canRequestPackageInstalls()
                    result.success(allowed)
                }

                "openInstallPermissionSettings" -> {
                    try {
                        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                            val intent = Intent(
                                Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                                Uri.parse("package:$packageName"),
                            ).apply {
                                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                            }
                            startActivity(intent)
                        }
                        result.success(true)
                    } catch (e: Exception) {
                        result.error("SETTINGS_ERROR", e.message, null)
                    }
                }

                "installApk" -> {
                    val path = call.arguments as? String
                    if (path.isNullOrBlank()) {
                        result.error("INVALID_PATH", "APK path is required", null)
                        return@setMethodCallHandler
                    }
                    try {
                        val updatesDir = File(cacheDir, "updates").apply { if (!exists()) mkdirs() }
                        val apkFile = File(path).canonicalFile
                        val allowedPrefix = updatesDir.canonicalPath + File.separator
                        if (!apkFile.path.startsWith(allowedPrefix) || !apkFile.exists()) {
                            result.error("INVALID_PATH", "APK must reside inside updates cache dir", null)
                            return@setMethodCallHandler
                        }
                        val uri = FileProvider.getUriForFile(
                            this,
                            "$packageName.fileprovider",
                            apkFile,
                        )
                        val intent = Intent(Intent.ACTION_VIEW).apply {
                            setDataAndType(uri, "application/vnd.android.package-archive")
                            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                        }
                        startActivity(intent)
                        result.success(true)
                    } catch (e: Exception) {
                        result.error("INSTALL_ERROR", e.message, null)
                    }
                }

                else -> result.notImplemented()
            }
        }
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
