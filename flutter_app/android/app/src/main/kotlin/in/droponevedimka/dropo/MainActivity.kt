package `in`.droponevedimka.dropo

import android.Manifest
import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.appwidget.AppWidgetManager
import android.app.PendingIntent
import android.app.admin.DevicePolicyManager
import android.content.ActivityNotFoundException
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentSender
import android.content.pm.LauncherApps
import android.content.pm.PackageManager
import android.content.pm.ShortcutInfo
import android.content.pm.ShortcutManager
import android.graphics.Rect
import android.view.View
import android.graphics.drawable.Icon
import android.net.Uri
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.UserManager
import android.provider.Settings
import android.util.Base64
import android.util.Log
import com.google.android.play.core.integrity.IntegrityManagerFactory
import com.google.android.play.core.integrity.StandardIntegrityManager
import com.google.android.play.core.appupdate.AppUpdateManagerFactory
import com.google.android.play.core.install.model.UpdateAvailability
import java.security.MessageDigest
import android.widget.Toast
import dropoandroid.Dropoandroid
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.EventChannel
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import org.json.JSONObject
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

class MainActivity : FlutterActivity() {
    private val coreExecutor = Executors.newSingleThreadExecutor()
    private val subscriptionExecutor = Executors.newSingleThreadExecutor()
    private val mainHandler = Handler(Looper.getMainLooper())
    private val playIntegrity by lazy { IntegrityManagerFactory.createStandard(applicationContext) }
    private var integrityProvider: Pair<Long, StandardIntegrityManager.StandardIntegrityTokenProvider>? = null
    private var menuChannel: MethodChannel? = null
    private var coreChannel: MethodChannel? = null
    private var accountSessionChannel: AccountSessionChannel? = null
    private var eventChannel: EventChannel? = null
    private var eventListener: DropoVpnRuntime.Listener? = null
    private var pendingConnectResult: MethodChannel.Result? = null
    private var prepareVpnOnly = false
    private var requestedNotificationPermission = false
    private var pendingUpdateNotice: String? = null
    private val updatesFromPlay by lazy {
        BuildConfig.PLAY_DISTRIBUTION || runCatching {
            val installer = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                packageManager.getInstallSourceInfo(packageName).installingPackageName
            } else {
                @Suppress("DEPRECATION")
                packageManager.getInstallerPackageName(packageName)
            }
            installer == "com.android.vending"
        }.getOrDefault(false)
    }
    private val apkUpdater by lazy { AndroidApkUpdater(this) }
    private var destroyed = false
    private var resumedForReview = false
    private var playReview: PlayReviewClient? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        (application as DropoApplication).onMainScreenOpened(this)
        super.onCreate(savedInstanceState)
        if (repairManagedProfileIfNeeded()) {
            return
        }
        handleDropoSpaceShortcut(intent)
        DropoVpnWidget.observe(this)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        if (repairManagedProfileIfNeeded()) {
            return
        }
        handleDropoSpaceShortcut(intent)
        if (WidgetVpnSetup.pending()) DropoVpnRuntime.emitWidgetStart()
    }

    private fun repairManagedProfileIfNeeded(): Boolean {
        if (!DropoSpaceManager.isProfileOwner(this)) {
            return false
        }
        val report = DropoSpaceManager.installExistingApps(this)
        Log.i(
            "DropoSpace",
            "Repair complete: installed=${report.installed.size} existing=${report.alreadyInstalled.size} " +
                "unavailable=${report.unavailable.size} errors=${report.errors.size}",
        )
        Toast.makeText(this, report.userMessage(), Toast.LENGTH_LONG).show()
        mainHandler.postDelayed({ finishAndRemoveTask() }, 900)
        return true
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        menuChannel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "dropo/menu-gesture").also {
            it.setMethodCallHandler { call, result ->
                if (call.method != "setEdgeArea") {
                    result.notImplemented()
                } else {
                    val view = findViewById<View>(android.R.id.content)
                    val box = call.arguments as? List<*>
                    val rect = if (box?.size == 3) {
                        val (width, top, bottom) = box.map { (it as? Number)?.toInt() ?: 0 }
                        Rect(0, top, width, bottom)
                    } else null
                    view?.systemGestureExclusionRects = if (rect == null || rect.isEmpty) emptyList() else listOf(rect)
                    result.success(null)
                }
            }
        }
        flutterEngine.plugins.add(AndroidSceneVisualStatePlugin())
        accountSessionChannel = AccountSessionChannel(this,
            flutterEngine.dartExecutor.binaryMessenger)
        coreChannel = MethodChannel(
            flutterEngine.dartExecutor.binaryMessenger,
            CHANNEL_CORE,
        ).also { channel ->
            channel.setMethodCallHandler { call, result -> handleCoreCall(call, result) }
        }
        eventChannel = EventChannel(
            flutterEngine.dartExecutor.binaryMessenger,
            CHANNEL_EVENTS,
        ).also { channel ->
            channel.setStreamHandler(
                object : EventChannel.StreamHandler {
                    override fun onListen(arguments: Any?, events: EventChannel.EventSink?) {
                        val listener = object : DropoVpnRuntime.Listener {
                            override fun onEvent(event: Map<String, Any?>) {
                                mainHandler.post { events?.success(event) }
                            }
                        }
                        eventListener = listener
                        DropoVpnRuntime.addListener(listener)
                    }

                    override fun onCancel(arguments: Any?) {
                        eventListener?.let { DropoVpnRuntime.removeListener(it) }
                        eventListener = null
                    }
                },
            )
        }
    }

    override fun onDestroy() {
        destroyed = true
        playReview?.close()
        playReview = null
        apkUpdater.close()
        pendingConnectResult = null
        accountSessionChannel?.close()
        accountSessionChannel = null
        menuChannel?.setMethodCallHandler(null)
        menuChannel = null
        coreChannel?.setMethodCallHandler(null)
        coreChannel = null
        eventChannel?.setStreamHandler(null)
        eventChannel = null
        eventListener?.let { DropoVpnRuntime.removeListener(it) }
        eventListener = null
        coreExecutor.shutdownNow()
        subscriptionExecutor.shutdownNow()
        super.onDestroy()
        (application as DropoApplication).onMainScreenClosed(this)
    }

    override fun onPause() {
        resumedForReview = false
        apkUpdater.onPause()
        super.onPause()
    }

    override fun onResume() {
        super.onResume()
        resumedForReview = true
        apkUpdater.onResume()
    }

    @Deprecated("Deprecated in Android framework API")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (apkUpdater.onActivityResult(requestCode)) return
        when (requestCode) {
            REQUEST_VPN_PREPARE -> {
                if (destroyed || pendingConnectResult == null) return
                if (resultCode == Activity.RESULT_OK) {
                    finishVpnPreparation()
                } else {
                    ConnectionFailure.DENIED.save(this)
                    if (!prepareVpnOnly) {
                        DropoVpnRuntime.setFailed("VPN permission was denied")
                        recordCoreCall("AndroidEngineError", "[\"VPN permission was denied\"]")
                    }
                    resolvePendingConnect(errorJson("VPN permission was denied"))
                }
            }

            REQUEST_MANAGED_PROFILE_PROVISIONING -> {
                val text = if (resultCode == Activity.RESULT_OK) {
                    "profile provisioning finished successfully"
                } else {
                    "profile provisioning closed without confirmation (result=$resultCode)"
                }
                logDropoSpace(text)
            }
        }
    }

    override fun onRequestPermissionsResult(
        requestCode: Int,
        permissions: Array<out String>,
        grantResults: IntArray,
    ) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode == REQUEST_UPDATE_NOTIFICATIONS) {
            val version = pendingUpdateNotice
            pendingUpdateNotice = null
            if (!destroyed && version != null && grantResults.firstOrNull() == PackageManager.PERMISSION_GRANTED) {
                postUpdateNotice(version)
            }
            return
        }
        if (requestCode == REQUEST_POST_NOTIFICATIONS) {
            if (destroyed || pendingConnectResult == null) return
            continueVpnPrepare()
        }
    }

    private fun requestPlayIntegrity(call: MethodCall, result: MethodChannel.Result) {
        val project = call.argument<String>("projectNumber")?.toLongOrNull()
        val body = call.argument<String>("body")?.toByteArray(Charsets.UTF_8)
        if (!BuildConfig.PLAY_DISTRIBUTION || project == null || project <= 0 ||
            body == null || body.isEmpty() || body.size > 4096
        ) {
            result.error("PLAY_INTEGRITY_UNAVAILABLE", null, null)
            return
        }
        // Bind the proof to the body without exposing the installation credential to Google.
        val hash = Base64.encodeToString(
            MessageDigest.getInstance("SHA-256").digest(body),
            Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP,
        )
        fun requestToken(provider: StandardIntegrityManager.StandardIntegrityTokenProvider) {
            provider.request(
                StandardIntegrityManager.StandardIntegrityTokenRequest.builder().setRequestHash(hash).build(),
            ).addOnSuccessListener { result.success(it.token()) }
                .addOnFailureListener {
                    if (integrityProvider?.second === provider) integrityProvider = null
                    result.error("PLAY_INTEGRITY_FAILED", null, null)
                }
        }
        val cached = integrityProvider
        if (cached != null && cached.first == project) {
            requestToken(cached.second)
            return
        }
        playIntegrity.prepareIntegrityToken(
            StandardIntegrityManager.PrepareIntegrityTokenRequest.builder()
                .setCloudProjectNumber(project).build(),
        ).addOnSuccessListener {
            integrityProvider = project to it
            requestToken(it)
        }.addOnFailureListener { result.error("PLAY_INTEGRITY_FAILED", null, null) }
    }

    private fun handleCoreCall(call: MethodCall, result: MethodChannel.Result) {
        if (call.method == "androidCheckPlayUpdate") {
            if (!updatesFromPlay) {
                result.success(mapOf("managedByPlay" to false))
                return
            }
            AppUpdateManagerFactory.create(this).appUpdateInfo
                .addOnSuccessListener { info ->
                    result.success(mapOf(
                        "managedByPlay" to true, "success" to true,
                        "hasUpdate" to (info.updateAvailability() == UpdateAvailability.UPDATE_AVAILABLE ||
                            info.updateAvailability() == UpdateAvailability.DEVELOPER_TRIGGERED_UPDATE_IN_PROGRESS),
                        "platform" to "android", "distributionMode" to "play",
                        "releaseId" to info.availableVersionCode().toString(),
                    ))
                }
                .addOnFailureListener {
                    result.success(mapOf(
                        "managedByPlay" to true, "success" to false,
                        "distributionMode" to "play", "error" to "Google Play недоступен.",
                    ))
                }
            return
        }
        if (call.method == "androidNotifyUpdateAvailable") {
            val version = call.argument<String>("version").orEmpty().take(64)
            if (androidNotificationsEnabled()) {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
                    checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
                ) {
                    if (!requestedNotificationPermission && pendingConnectResult == null) {
                        requestedNotificationPermission = true
                        pendingUpdateNotice = version
                        requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), REQUEST_UPDATE_NOTIFICATIONS)
                    }
                } else {
                    postUpdateNotice(version)
                }
            }
            result.success(mapOf("success" to true))
            return
        }
        if (call.method == "requestPlayIntegrity") {
            requestPlayIntegrity(call, result)
            return
        }
        if (call.method == "preparePlayReview" || call.method == "launchPlayReview") {
            if (!BuildConfig.PLAY_DISTRIBUTION || packageName != PlayReviewClient.PLAY_APPLICATION_ID) {
                result.success(mapOf("prepared" to false, "attempted" to false))
                return
            }
            try {
                val client = playReview ?: PlayReviewClient(
                    this, AndroidReviewPrompt.tracker(this), coreExecutor,
                    canPresent = {
                        val state = DropoVpnRuntime.snapshot()
                        resumedForReview && !destroyed && !isFinishing && hasWindowFocus() &&
                            state["connecting"] != true && state["disconnecting"] != true &&
                            state["hasError"] != true
                    },
                ).also { playReview = it }
                if (call.method == "preparePlayReview") {
                    client.prepare { result.success(it) }
                } else {
                    client.launch(stringArg(call, "claimId")) { result.success(it) }
                }
            } catch (_: Exception) {
                result.success(mapOf("prepared" to false, "attempted" to false))
            }
            return
        }
        if (call.method in setOf("getReviewPromptStatus", "claimReviewPrompt",
                "cancelUnpresentedReviewPrompt", "confirmReviewPrompt")) {
            coreExecutor.execute {
                val response = runCatching {
                    val tracker = AndroidReviewPrompt.tracker(this)
                    when (call.method) {
                        "claimReviewPrompt" -> {
                            val id = tracker.claim()
                            mapOf("claimed" to (id != null), "claimId" to id)
                        }
                        "cancelUnpresentedReviewPrompt" -> mapOf("cancelled" to
                            tracker.cancelUnpresentedClaim(stringArg(call, "claimId")))
                        "confirmReviewPrompt" -> mapOf("confirmed" to
                            tracker.confirmPresentation(stringArg(call, "claimId")))
                        else -> {
                            val state = tracker.snapshot()
                            mapOf("eligible" to state.eligible, "shown" to state.shown)
                        }
                    }
                }.getOrElse { mapOf("eligible" to false, "claimed" to false) }
                runOnUiThread { result.success(response) }
            }
            return
        }
        if (call.method == "recordConnectionPreflightFailure") {
            val failure = when (call.arguments) {
                "start_timeout" -> ConnectionFailure.TIMEOUT
                "source_unavailable" -> ConnectionFailure.SOURCE
                "profile_service_unavailable" -> ConnectionFailure.PROFILE_SERVICE
                "all_disabled" -> ConnectionFailure.DISABLED
                "disclosure_required" -> ConnectionFailure.DISCLOSURE
                "request_failed" -> ConnectionFailure.REQUEST_FAILED
                else -> null
            }
            failure?.save(this)
            result.success(null)
            return
        }
        if (call.method == "getVpnDisclosureConsent") {
            result.success(mapOf(
                "accepted" to VpnDisclosureConsent.isAccepted(this),
                "version" to VpnDisclosurePolicy.VERSION,
            ))
            return
        }
        if (call.method == "acceptVpnDisclosureConsent") {
            val requested = (call.arguments as? Map<*, *>)?.get("version")
            val version = if (requested is Number &&
                requested.toDouble() == VpnDisclosurePolicy.VERSION.toDouble()
            ) VpnDisclosurePolicy.VERSION else 0
            val saved = VpnDisclosureConsent.accept(this, version)
            result.success(mapOf(
                "success" to saved,
                "version" to VpnDisclosurePolicy.VERSION,
                "error" to if (saved) "" else "Не удалось сохранить согласие на использование VPN.",
            ))
            return
        }
        val requestedMethod = if (call.method == "call") stringArg(call, "method") else call.method
        if (AndroidDistributionPolicy.blocksMethod(updatesFromPlay, requestedMethod)) {
            result.success(errorJson("Эта версия обновляется только через Google Play."))
            return
        }
        if (call.method == "androidInstallUpdate" || call.method == "androidDownloadUpdate") {
            apkUpdater.start(result, downloadOnly = call.method == "androidDownloadUpdate")
            return
        }
        if (call.method == "call" && stringArg(call, "method") == "CancelAndroidUpdate") {
            result.success(apkUpdater.cancel())
            return
        }
        if (call.method in ANDROID_NATIVE_METHODS) {
            handleAndroidNativeCall(call, result)
            return
        }
        if (call.method == "setConnected") {
            handleSetConnected(call, result)
            return
        }
        if (call.method == "prepareVpnPermission") {
            requestVpnPreparation(result, permissionOnly = true)
            return
        }
        if (call.method == "consumeVpnWidgetSetup") {
            result.success(WidgetVpnSetup.consume())
            return
        }
        if (call.method == "pinVpnWidget") {
            val manager = AppWidgetManager.getInstance(this)
            val requested = manager.isRequestPinAppWidgetSupported && runCatching {
                manager.requestPinAppWidget(ComponentName(this, DropoVpnWidget::class.java), null, null)
            }.getOrDefault(false)
            result.success(requested)
            return
        }
        if (call.method == "getHapticsEnabled") {
            result.success(prefs().getBoolean("haptics_enabled", true))
            return
        }
        if (call.method == "setHapticsEnabled") {
            val enabled = call.arguments as? Boolean
            if (enabled == null) {
                result.error("invalid_haptics", "Expected a Boolean", null)
            } else {
                prefs().edit().putBoolean("haptics_enabled", enabled).apply()
                result.success(null)
            }
            return
        }
        if (call.method == "getInterfaceLanguage") {
            result.success(prefs().getString("interface_language", "system"))
            return
        }
        if (call.method == "setInterfaceLanguage") {
            val language = call.argument<String>("language")
            if (language !in setOf("system", "ru", "en")) {
                result.error("invalid_language", "Unsupported language", null)
            } else {
                prefs().edit().putString("interface_language", language).apply()
                result.success(null)
            }
            return
        }
        if (call.method !in BACKGROUND_CORE_METHODS) {
            result.notImplemented()
            return
        }
        val executor = if (CoreCallExecutionPolicy.usesNetworkExecutor(
            call.method,
            if (call.method == "call") stringArg(call, "method") else null,
        )) {
            // Source downloads and endpoint checks can spend their bounded
            // HTTP timeouts on the network. Keep status/events/stop-capable
            // core work responsive on the ordered core executor while Go
            // protects shared state and rejects stale-session probe results.
            subscriptionExecutor
        } else {
            coreExecutor
        }
        executor.execute {
            val response = try {
                handleCoreCallInBackground(call)
            } catch (error: Throwable) {
                errorJson(error.message ?: error.javaClass.simpleName)
            }
            runOnUiThread { result.success(response) }
        }
    }

    private fun handleAndroidNativeCall(call: MethodCall, result: MethodChannel.Result) {
        try {
            val response = when (call.method) {
                "androidCompatibility" -> buildAndroidCompatibility()
                "androidVpnProtection" -> buildAndroidVpnProtection()
                "androidOpenVpnSettings" -> openAndroidVpnSettings()
                "androidSetCompatibilityPromptDismissed" -> {
                    val dismissed = boolArg(call, "dismissed")
                    prefs().edit().putBoolean(PREF_COMPAT_PROMPT_DISMISSED, dismissed).apply()
                    successJson("Compatibility prompt preference saved")
                }
                "androidCreateDropoSpace" -> startManagedProfileProvisioning()
                "androidMoveToDropoSpace" -> movePackageToDropoSpace(stringArg(call, "packageName"))
                "androidOpenDropoSpaceMarket" -> openPackageMarketInDropoSpace(stringArg(call, "packageName"))
                "androidRequestDropoSpaceShortcut" -> requestDropoSpaceShortcut(stringArg(call, "packageName"))
                "androidOpenCloneHelpSearch" -> openCloneHelpSearch()
                "androidOpenExternal" -> openExternalUrl(stringArg(call, "url"))
                else -> errorJson("Unsupported Android method ${call.method}")
            }
            result.success(response)
        } catch (error: Throwable) {
            result.success(errorJson(error.message ?: error.javaClass.simpleName))
        }
    }

    // Materialize the APK's search lists only when this catalog is opened.
    private val blockedSearchFiles by lazy {
        for (name in listOf("domains_all.lst", "ipsum.lst")) {
            val file = android.util.AtomicFile(java.io.File(filesDir, name))
            assets.open(name).use { input ->
                val output = file.startWrite()
                try {
                    input.copyTo(output)
                    file.finishWrite(output)
                } catch (error: Throwable) {
                    file.failWrite(output)
                    throw error
                }
            }
        }
    }

    private fun handleCoreCallInBackground(call: MethodCall): String {
        return when (call.method) {
            "ensureStarted" -> ensureCoreStarted()
            "status" -> {
                DropoVpnService.refreshVpnProtection()
                DropoVpnRuntime.mergeCoreStatus(Dropoandroid.status(), ConnectionFailure.last(this))
            }
            "logs" -> Dropoandroid.logs()
            "events" -> Dropoandroid.events(longArg(call, "since"))
            "serviceStatus" -> {
                DropoVpnService.refreshVpnProtection()
                JSONObject(DropoVpnRuntime.snapshot()).toString()
            }
            "diagnostics" -> buildDiagnostics()
            "call" -> {
                val method = stringArg(call, "method")
                val args = stringArg(call, "argsJson", "[]")
                when (method) {
                    "PrepareAndroidSupport" -> {
                        val metadata = org.json.JSONArray().put(packageVersionName().substringBefore("-")).put(Build.VERSION.SDK_INT)
                        val report = JSONObject(Dropoandroid.call(method, metadata.toString()))
                        if (report.optBoolean("success")) {
                            val archive = Base64.decode(report.getString("archive"), Base64.DEFAULT)
                            val name = "Dropo-report-" + java.util.UUID.randomUUID().toString() + ".zip"
                            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                                val values = android.content.ContentValues().apply {
                                    put(android.provider.MediaStore.MediaColumns.DISPLAY_NAME, name)
                                    put(android.provider.MediaStore.MediaColumns.MIME_TYPE, "application/zip")
                                    put(android.provider.MediaStore.MediaColumns.IS_PENDING, 1)
                                }
                                val uri = checkNotNull(contentResolver.insert(android.provider.MediaStore.Downloads.EXTERNAL_CONTENT_URI, values))
                                try {
                                    checkNotNull(contentResolver.openOutputStream(uri)).use { it.write(archive) }
                                    values.clear()
                                    values.put(android.provider.MediaStore.MediaColumns.IS_PENDING, 0)
                                    check(contentResolver.update(uri, values, null, null) == 1)
                                    report.put("path", "Загрузки/" + name)
                                } catch (e: Exception) {
                                    contentResolver.delete(uri, null, null)
                                    throw e
                                }
                            } else {
                                val file = java.io.File(getExternalFilesDir(android.os.Environment.DIRECTORY_DOWNLOADS) ?: filesDir, name)
                                file.writeBytes(archive)
                                report.put("path", file.absolutePath)
                            }
                        }
                        report.toString()
                    }
                    "SearchBlockedCatalog" -> {
                        blockedSearchFiles
                        Dropoandroid.call(method, args)
                    }
                    "SetApplicationBinding", "SetPersonalAddress", "SetRoutingMode", "SetAndroidRoutePolicy", "SetFreeAccessServiceMethod", "SetCustomVPNService" ->
                        DropoVpnService.applyRoutingChange(method, args)
                    else -> Dropoandroid.call(method, args)
                }
            }
            "shutdown" -> Dropoandroid.shutdown()
            else -> error("Unsupported core method ${call.method}")
        }
    }

    private fun handleSetConnected(call: MethodCall, result: MethodChannel.Result) {
        try {
            handleSetConnectedUnsafe(call, result)
        } catch (error: Throwable) {
            result.success(errorJson(error.message ?: error.javaClass.simpleName))
        }
    }

    private fun handleSetConnectedUnsafe(call: MethodCall, result: MethodChannel.Result) {
        val connected = boolArg(call, "connected")
        if (!connected) {
            if (pendingConnectResult != null) {
                // Permission dialogs can return after the user cancels a start.
                // Clear the pending result so their late callbacks cannot start VPN.
                resolvePendingConnect(errorJson("VPN start was cancelled"))
                DropoVpnRuntime.setStopped("VPN остановлен")
                recordCoreCall("AndroidServiceState", "[\"stopped\",\"VPN остановлен\",\"\"]")
                result.success(successJson("Pending VPN start cancelled"))
                return
            }
            val protection = DropoVpnService.refreshVpnProtection()
            if (protection["observed"] != true) {
                result.success(
                    errorJson(
                        "Android не подтвердил состояние Always-on VPN. " +
                            "Проверьте системные настройки VPN.",
                    ),
                )
                return
            }
            if (protection["observed"] == true && protection["alwaysOn"] == true) {
                // Android owns an Always-on VPN session. Stopping the service
                // from inside the app is misleading (and the OS may immediately
                // recreate it), so hand control back to the authoritative
                // system screen instead.
                val settingsResult = JSONObject(openAndroidVpnSettings())
                settingsResult.put("running", true)
                settingsResult.put("requiresSystemSettings", true)
                settingsResult.put(
                    "message",
                    "Always-on VPN управляется в системных настройках Android",
                )
                result.success(settingsResult.toString())
                return
            }
            DropoVpnRuntime.setDisconnecting("VPN останавливается")
            recordCoreCall("AndroidServiceState", "[\"disconnecting\",\"VPN останавливается\",\"\"]")
            recordCoreCall("AndroidEngineLog", "[\"VPN stop requested from Flutter\"]")
            DropoVpnService.stop(this)
            result.success(successJson("Android VPN stop requested"))
            return
        }
        requestVpnPreparation(result, permissionOnly = false)
    }

    private fun requestVpnPreparation(result: MethodChannel.Result, permissionOnly: Boolean) {
        if (pendingConnectResult != null) {
            result.success(errorJson("VPN start is already pending"))
            return
        }
        if (!VpnDisclosureConsent.isAccepted(this)) {
            result.success(errorJson(VpnDisclosurePolicy.REQUIRED_MESSAGE))
            return
        }
        pendingConnectResult = result
        prepareVpnOnly = permissionOnly
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
                !requestedNotificationPermission &&
                androidNotificationsEnabled() &&
                checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) !=
                PackageManager.PERMISSION_GRANTED
            ) {
                requestedNotificationPermission = true
                requestPermissions(
                    arrayOf(Manifest.permission.POST_NOTIFICATIONS),
                    REQUEST_POST_NOTIFICATIONS,
                )
                return
            }
            continueVpnPrepare()
        } catch (_: Exception) {
            ConnectionFailure.REQUEST_FAILED.save(this)
            resolvePendingConnect(errorJson("VPN permission request failed"))
        }
    }

    private fun continueVpnPrepare() {
        if (destroyed || pendingConnectResult == null) return
        if (!VpnDisclosureConsent.isAccepted(this)) {
            resolvePendingConnect(errorJson(VpnDisclosurePolicy.REQUIRED_MESSAGE))
            return
        }
        try {
            val prepareIntent = VpnService.prepare(this)
            if (prepareIntent == null) {
                finishVpnPreparation()
            } else {
                @Suppress("DEPRECATION")
                startActivityForResult(prepareIntent, REQUEST_VPN_PREPARE)
            }
        } catch (_: Exception) {
            ConnectionFailure.REQUEST_FAILED.save(this)
            resolvePendingConnect(errorJson("VPN permission request failed"))
        }
    }

    private fun finishVpnPreparation() {
        if (prepareVpnOnly) {
            resolvePendingConnect(successJson("VPN permission granted"))
        } else {
            startVpnAndResolve()
        }
    }

    private fun startVpnAndResolve() {
        if (destroyed || pendingConnectResult == null) return
        if (!VpnDisclosureConsent.isAccepted(this)) {
            resolvePendingConnect(errorJson(VpnDisclosurePolicy.REQUIRED_MESSAGE))
            return
        }
        try {
            DropoVpnRuntime.setStarting("Android VPN start requested")
            recordCoreCall("AndroidServiceState", "[\"starting\",\"Android VPN start requested\",\"\"]")
            DropoVpnService.start(this)
            resolvePendingConnect(successJson("Android VPN start requested"))
        } catch (error: Throwable) {
            val message = error.message ?: error.javaClass.simpleName
            ConnectionFailure.SERVICE.save(this)
            DropoVpnRuntime.setFailed(message)
            recordCoreCall(
                "AndroidServiceState",
                "[\"failed\",${JSONObject.quote(message)},${JSONObject.quote(message)}]",
            )
            DropoVpnService.stop(this)
            resolvePendingConnect(errorJson(message))
        }
    }

    private fun resolvePendingConnect(value: String) {
        val result = pendingConnectResult
        pendingConnectResult = null
        prepareVpnOnly = false
        result?.success(value)
    }

    private fun ensureCoreStarted(): String {
        Dropoandroid.configureDistribution(BuildConfig.PLAY_DISTRIBUTION)
        return Dropoandroid.ensureStarted(filesDir.absolutePath, packageVersionName())
    }

    private fun postUpdateNotice(version: String) {
        val manager = getSystemService(NotificationManager::class.java)
        val channel = "dropo-updates"
        manager.createNotificationChannel(NotificationChannel(channel, "Обновления Dropo", NotificationManager.IMPORTANCE_DEFAULT))
        val intent = Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        val open = PendingIntent.getActivity(this, UPDATE_NOTIFICATION_ID, intent, PendingIntent.FLAG_IMMUTABLE)
        val message = if (version.isEmpty()) "Откройте Dropo, чтобы обновить приложение." else "Доступна версия $version. Откройте Dropo, чтобы обновиться."
        val notice = Notification.Builder(this, channel)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle("Вышла новая версия Dropo")
            .setContentText(message)
            .setContentIntent(open)
            .setAutoCancel(true)
            .build()
        runCatching { manager.notify(UPDATE_NOTIFICATION_ID, notice) }
    }

    private fun androidNotificationsEnabled(): Boolean {
        return runCatching {
            JSONObject(Dropoandroid.call("GetAppConfig", "[]")).optBoolean("notifications", true)
        }.getOrDefault(true)
    }

    private fun recordCoreCall(method: String, argsJson: String) {
        coreExecutor.execute {
            runCatching { Dropoandroid.call(method, argsJson) }
        }
    }

    private fun logDropoSpace(message: String) {
        val line = "dropo space: $message"
        DropoVpnRuntime.appendLog(line)
        recordCoreCall("AndroidEngineLog", "[${JSONObject.quote(line)}]")
    }

    private fun buildDiagnostics(): String {
        DropoVpnService.refreshVpnProtection()
        val coreStatus = runCatching { Dropoandroid.status() }
            .getOrElse { errorJson(it.message ?: it.javaClass.simpleName) }
        val coreDiagnostics = runCatching {
            JSONObject(Dropoandroid.call("AndroidDiagnostics", "[]")).optString("text")
        }.getOrElse { "core diagnostics failed: ${it.message ?: it.javaClass.simpleName}" }
        val serviceSnapshot = JSONObject(DropoVpnRuntime.snapshot()).toString(2)
        val nativeLogs = DropoVpnRuntime.recentLogs().joinToString("\n")
        val logcat = readLogcatTail()
        val text = listOf(
            "dropo Android native diagnostics",
            "package: $packageName",
            "version: ${packageVersionName()}",
            "sdk: ${Build.VERSION.SDK_INT}",
            "device: ${Build.MANUFACTURER} ${Build.MODEL}",
            "abis: ${Build.SUPPORTED_ABIS.joinToString(",")}",
            "",
            "service snapshot:",
            serviceSnapshot,
            "",
            "core status:",
            coreStatus,
            "",
            coreDiagnostics,
            "",
            "native recent logs:",
            nativeLogs.ifBlank { "empty" },
            "",
            "logcat tail:",
            logcat.ifBlank { "empty" },
        ).joinToString("\n")
        return JSONObject(mapOf("success" to true, "text" to text)).toString()
    }

    private fun buildAndroidCompatibility(): String {
        val apps = buildRiskAppStatuses()
        val installedCount = apps.count { it["installed"] == true }
        val inSpaceCount = apps.count { it["inDropoSpace"] == true }
        val hasDropoSpace = hasDropoSpaceProfile()
        val dropoSpacePaused = isDropoSpacePaused()
        val canCreate = canProvisionManagedProfile()
        val payload = mapOf(
            "success" to true,
            "supported" to true,
            "manufacturer" to Build.MANUFACTURER,
            "model" to Build.MODEL,
            "deviceLabel" to listOf(Build.MANUFACTURER, Build.MODEL)
                .filter { it.isNotBlank() }
                .joinToString(" ")
                .trim(),
            "androidVersion" to Build.VERSION.RELEASE,
            "sdk" to Build.VERSION.SDK_INT,
            "dropoSpaceSupported" to (hasDropoSpace || canCreate),
            "dropoSpaceReady" to hasDropoSpace,
            "dropoSpacePaused" to dropoSpacePaused,
            "dropoSpaceCanCreate" to canCreate,
            "privateSpaceSupported" to (Build.VERSION.SDK_INT >= 35),
            "promptDismissed" to prefs().getBoolean(PREF_COMPAT_PROMPT_DISMISSED, false),
            "installedRiskCount" to installedCount,
            "inDropoSpaceCount" to inSpaceCount,
            "searchUrl" to cloneHelpSearchUrl(),
            "riskApps" to apps,
        )
        return JSONObject(payload).toString()
    }

    private fun buildAndroidVpnProtection(): String {
        val payload = DropoVpnService.refreshVpnProtection().toMutableMap()
        payload["success"] = true
        return JSONObject(payload).toString()
    }

    private fun openAndroidVpnSettings(): String {
        val primaryIntent = Intent(Settings.ACTION_VPN_SETTINGS)
        val fallbackIntent = Intent(Settings.ACTION_WIRELESS_SETTINGS)
        val intent = if (primaryIntent.resolveActivity(packageManager) != null) {
            primaryIntent
        } else {
            fallbackIntent
        }
        return runCatching {
            startActivity(intent)
            val payload = DropoVpnService.refreshVpnProtection().toMutableMap()
            payload["success"] = true
            payload["opened"] = true
            JSONObject(payload).toString()
        }.getOrElse { error ->
            errorJson(error.message ?: "Android VPN settings are unavailable")
        }
    }

    private fun buildRiskAppStatuses(): List<Map<String, Any?>> {
        val profileUsers = dropoSpaceUsers()
        val rawStatuses = RISK_APPS.map { app ->
            val installed = isPackageInstalledInCurrentUser(app.packageName)
            val inSpace = profileUsers.any { user ->
                launchableActivities(app.packageName, user).isNotEmpty()
            }
            mapOf(
                "packageName" to app.packageName,
                "name" to app.name,
                "installed" to installed,
                "inDropoSpace" to inSpace,
                "status" to when {
                    inSpace -> "in_space"
                    installed -> "installed"
                    else -> "not_installed"
                },
            )
        }
        return rawStatuses
            .groupBy { it["name"]?.toString().orEmpty() }
            .values
            .map { variants ->
                val selected =
                    variants.firstOrNull { it["inDropoSpace"] == true }
                        ?: variants.firstOrNull { it["installed"] == true }
                        ?: variants.first()
                val installed = variants.any { it["installed"] == true }
                val inSpace = variants.any { it["inDropoSpace"] == true }
                selected + mapOf(
                    "installed" to installed,
                    "inDropoSpace" to inSpace,
                    "status" to when {
                        inSpace -> "in_space"
                        installed -> "installed"
                        else -> "not_installed"
                    },
                )
            }
    }

    private fun canProvisionManagedProfile(): Boolean {
        return runCatching {
            managedProfileProvisioningBlocker(managedProfileProvisioningIntent()) == null
        }.getOrDefault(false)
    }

    private fun hasDropoSpaceProfile(): Boolean {
        return dropoSpaceUsers().any { user ->
            launchableActivities(packageName, user).isNotEmpty()
        }
    }

    private fun dropoSpaceUsers(): List<android.os.UserHandle> {
        val current = android.os.Process.myUserHandle()
        return runCatching {
            val launcher = getSystemService(LauncherApps::class.java)
            val profiles = launcher?.profiles.orEmpty().filter { it != current }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.VANILLA_ICE_CREAM) {
                profiles.filter { user ->
                    launcher?.getLauncherUserInfo(user)?.userType ==
                        UserManager.USER_TYPE_PROFILE_MANAGED
                }
            } else {
                profiles.filter { user ->
                    launchableActivities(packageName, user).isNotEmpty()
                }
            }
        }.getOrDefault(emptyList())
    }

    private fun isDropoSpacePaused(): Boolean {
        val userManager = getSystemService(UserManager::class.java) ?: return false
        return dropoSpaceUsers().any { user ->
            runCatching { userManager.isQuietModeEnabled(user) }.getOrDefault(false)
        }
    }

    private fun launchableActivities(
        targetPackage: String,
        user: android.os.UserHandle,
    ): List<android.content.pm.LauncherActivityInfo> {
        return runCatching {
            getSystemService(LauncherApps::class.java)
                ?.getActivityList(targetPackage, user)
                .orEmpty()
        }.getOrDefault(emptyList())
    }

    private fun isPackageInstalledInCurrentUser(targetPackage: String): Boolean {
        return runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                packageManager.getPackageInfo(
                    targetPackage,
                    PackageManager.PackageInfoFlags.of(0),
                )
            } else {
                @Suppress("DEPRECATION")
                packageManager.getPackageInfo(targetPackage, 0)
            }
            true
        }.getOrDefault(false)
    }

    private fun managedProfileProvisioningIntent(): Intent {
        val admin = ComponentName(this, DropoDeviceAdminReceiver::class.java)
        return Intent(DevicePolicyManager.ACTION_PROVISION_MANAGED_PROFILE)
            .putExtra(DevicePolicyManager.EXTRA_PROVISIONING_DEVICE_ADMIN_COMPONENT_NAME, admin)
            .putExtra(DevicePolicyManager.EXTRA_PROVISIONING_SKIP_ENCRYPTION, false)
    }

    private fun managedProfileProvisioningBlocker(intent: Intent): String? {
        val dpm = getSystemService(DevicePolicyManager::class.java)
            ?: return "DevicePolicyManager недоступен"
        if (!dpm.isProvisioningAllowed(DevicePolicyManager.ACTION_PROVISION_MANAGED_PROFILE)) {
            return "Android не разрешает создание рабочего профиля для этого пользователя"
        }
        if (intent.resolveActivity(packageManager) == null) {
            return "На устройстве нет системного мастера создания рабочего профиля"
        }
        return null
    }

    private fun startManagedProfileProvisioning(): String {
        logDropoSpace(
            "create requested sdk=${Build.VERSION.SDK_INT} device=${Build.MANUFACTURER} ${Build.MODEL}",
        )
        if (hasDropoSpaceProfile()) {
            logDropoSpace("create skipped: profile already exists")
            return JSONObject(
                mapOf(
                    "success" to true,
                    "action" to "already_ready",
                    "message" to "Dropo Space is already created",
                ),
            ).toString()
        }
        val intent = managedProfileProvisioningIntent()
        val blocker = managedProfileProvisioningBlocker(intent)
        if (blocker != null) {
            logDropoSpace("create blocked: $blocker")
            return JSONObject(
                mapOf(
                    "success" to false,
                    "action" to "unsupported",
                    "error" to "Создание Dropo Space недоступно на этом устройстве: $blocker",
                    "diagnostic" to blocker,
                    "searchUrl" to cloneHelpSearchUrl(),
                ),
            ).toString()
        }
        return try {
            @Suppress("DEPRECATION")
            startActivityForResult(intent, REQUEST_MANAGED_PROFILE_PROVISIONING)
            logDropoSpace("system provisioning activity started")
            JSONObject(
                mapOf(
                    "success" to true,
                    "action" to "provisioning_started",
                    "message" to "Открылся системный мастер создания Dropo Space",
                    "needsRefresh" to true,
                    "searchUrl" to cloneHelpSearchUrl(),
                ),
            ).toString()
        } catch (error: ActivityNotFoundException) {
            dropoSpaceStartError("create failed: no provisioning activity", error)
        } catch (error: SecurityException) {
            dropoSpaceStartError("create failed: security exception", error)
        } catch (error: IllegalArgumentException) {
            dropoSpaceStartError("create failed: invalid provisioning request", error)
        }
    }

    private fun dropoSpaceStartError(prefix: String, error: Throwable): String {
        val detail = error.message ?: error.javaClass.simpleName
        logDropoSpace("$prefix: $detail")
        return JSONObject(
            mapOf(
                "success" to false,
                "action" to "provisioning_failed",
                "error" to "Не удалось открыть системный мастер Dropo Space: $detail",
                "diagnostic" to detail,
                "searchUrl" to cloneHelpSearchUrl(),
            ),
        ).toString()
    }

    private fun movePackageToDropoSpace(targetPackage: String): String {
        val packageName = targetPackage.trim()
        val app = RISK_APPS.firstOrNull { it.packageName == packageName }
        val label = app?.name ?: packageName
        logDropoSpace("configure requested package=$packageName label=$label")
        if (packageName.isBlank()) {
            logDropoSpace("configure rejected: empty package")
            return errorJson("Package name is empty")
        }
        if (app == null) {
            logDropoSpace("configure rejected: package is outside the reviewed allowlist")
            return errorJson("Package is not supported by Dropo Space")
        }
        if (!isPackageInstalledInCurrentUser(packageName)) {
            logDropoSpace("configure rejected: package is not installed in current user")
            return JSONObject(
                mapOf(
                    "success" to false,
                    "action" to "not_installed",
                    "packageName" to packageName,
                    "appName" to label,
                    "error" to "Приложение $label не установлено в основном профиле",
                    "searchUrl" to cloneHelpSearchUrl(),
                ),
            ).toString()
        }
        val profileUsers = dropoSpaceUsers()
        if (profileUsers.isEmpty()) {
            val provisioning = startManagedProfileProvisioning()
            val data = JSONObject(provisioning)
            if (data.optString("action") == "provisioning_started") {
                data.put("action", "provisioning_started_for_app")
                data.put(
                    "message",
                    "Сначала создайте Dropo Space. После завершения вернитесь и нажмите «Настроить» для $label ещё раз.",
                )
            }
            data.put("packageName", packageName)
            data.put("appName", label)
            return data.toString()
        }
        val profileUser = profileUsers.first()
        val userManager = getSystemService(UserManager::class.java)
        if (runCatching { userManager?.isQuietModeEnabled(profileUser) == true }.getOrDefault(false)) {
            logDropoSpace("configure blocked: managed profile is paused")
            return JSONObject(
                mapOf(
                    "success" to false,
                    "action" to "profile_paused",
                    "packageName" to packageName,
                    "appName" to label,
                    "error" to "Dropo Space приостановлен. Включите рабочий профиль в системной панели Android.",
                ),
            ).toString()
        }
        if (launchableActivities(packageName, profileUser).isNotEmpty()) {
            logDropoSpace("package already launchable in profile: $packageName")
            return JSONObject(
                mapOf(
                    "success" to true,
                    "action" to "already_in_space",
                    "packageName" to packageName,
                    "appName" to label,
                    "message" to "Приложение уже есть в Dropo Space",
                ),
            ).toString()
        }

        val repair = startProfileRepair(profileUser)
        if (repair.success) {
            logDropoSpace("profile repair started for $packageName")
            return JSONObject(
                mapOf(
                    "success" to true,
                    "action" to "profile_install_requested",
                    "packageName" to packageName,
                    "appName" to label,
                    "message" to "Dropo Space добавляет установленные приложения",
                ),
            ).toString()
        }

        logDropoSpace("profile repair failed for $packageName: ${repair.error}; waiting for user confirmation")
        return JSONObject(
            mapOf(
                "success" to true,
                "action" to "manual_install_required",
                "packageName" to packageName,
                "appName" to label,
                "message" to "Нужно подтверждение ручной установки в Dropo Space",
                "error" to repair.error,
                "searchUrl" to cloneHelpSearchUrl(),
            ),
        ).toString()
    }

    private fun startProfileRepair(user: android.os.UserHandle): DropoSpaceStartResult {
        return runCatching {
            val launcher = getSystemService(LauncherApps::class.java)
                ?: return DropoSpaceStartResult(false, "LauncherApps service недоступен")
            val activity = launchableActivities(packageName, user)
                .firstOrNull { it.componentName.className == MainActivity::class.java.name ||
                    LauncherMark.entries.any { mark -> mark.activityName == it.componentName.className } }
                ?: return DropoSpaceStartResult(false, "Приложение dropo не найдено в рабочем профиле")
            launcher.startMainActivity(activity.componentName, user, null, null)
            DropoSpaceStartResult(true)
        }.getOrElse { error ->
            DropoSpaceStartResult(false, error.message ?: error.javaClass.simpleName)
        }
    }

    private fun openPackageMarketInDropoSpace(targetPackage: String): String {
        val packageName = targetPackage.trim()
        val app = RISK_APPS.firstOrNull { it.packageName == packageName }
            ?: return errorJson("Package is not supported by Dropo Space")
        val profileUser = dropoSpaceUsers().firstOrNull()
            ?: return errorJson("Dropo Space не найден")
        val market = openMarketInProfile(packageName, profileUser)
        if (market.success) {
            logDropoSpace("fallback market opened in profile for $packageName")
        } else {
            logDropoSpace("fallback market failed for $packageName: ${market.error}")
        }
        return JSONObject(
            mapOf(
                "success" to market.success,
                "action" to if (market.success) "open_market" else "manual_install_required",
                "packageName" to packageName,
                "appName" to app.name,
                "message" to if (market.success) {
                    "Установите ${app.name} в открывшемся магазине рабочего профиля"
                } else {
                    "Не удалось открыть магазин рабочего профиля"
                },
                "error" to market.error,
            ),
        ).toString()
    }

    private fun openMarketInProfile(
        targetPackage: String,
        user: android.os.UserHandle,
    ): DropoSpaceStartResult {
        return runCatching {
            val launcher = getSystemService(LauncherApps::class.java)
                ?: return DropoSpaceStartResult(false, "LauncherApps service недоступен")
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.VANILLA_ICE_CREAM) {
                val intentSender = launcher.getAppMarketActivityIntent(targetPackage, user)
                if (intentSender != null) {
                    startIntentSender(intentSender, null, 0, 0, 0)
                    return DropoSpaceStartResult(true)
                }
            }
            // API < 35: getAppMarketActivityIntent недоступен — открываем главный
            // экран магазина внутри профиля, приложение придётся найти вручную.
            for (store in MARKET_PACKAGES) {
                val activity = launchableActivities(store, user).firstOrNull() ?: continue
                launcher.startMainActivity(activity.componentName, user, null, null)
                return DropoSpaceStartResult(true)
            }
            DropoSpaceStartResult(false, "Магазин приложений недоступен в Dropo Space")
        }.getOrElse { error ->
            val message = when (error) {
                is IntentSender.SendIntentException -> "Не удалось открыть intent магазина"
                is SecurityException -> "Android запретил открыть магазин в рабочем профиле"
                else -> error.message ?: error.javaClass.simpleName
            }
            DropoSpaceStartResult(false, message)
        }
    }

    private fun requestDropoSpaceShortcut(packageName: String): String {
        return requestDropoSpaceShortcutJson(packageName).toString()
    }

    private fun requestDropoSpaceShortcutJson(packageName: String): JSONObject {
        if (packageName.isBlank()) {
            logDropoSpace("shortcut rejected: empty package")
            return JSONObject(mapOf("success" to false, "error" to "Package name is empty"))
        }
        val app = RISK_APPS.firstOrNull { it.packageName == packageName }
            ?: return JSONObject(
                mapOf(
                    "success" to false,
                    "action" to "unsupported_package",
                    "error" to "Package is not supported by Dropo Space",
                ),
            )
        val label = app?.name ?: packageName
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) {
            logDropoSpace("shortcut unsupported: sdk=${Build.VERSION.SDK_INT}")
            return JSONObject(
                mapOf(
                    "success" to false,
                    "action" to "shortcut_unsupported",
                    "error" to "Лаунчер не поддерживает закрепление ярлыков",
                ),
            )
        }
        val manager = getSystemService(ShortcutManager::class.java)
        if (manager?.isRequestPinShortcutSupported != true) {
            logDropoSpace("shortcut unsupported by launcher")
            return JSONObject(
                mapOf(
                    "success" to false,
                    "action" to "shortcut_unsupported",
                    "error" to "Лаунчер не поддерживает закрепление ярлыков",
                ),
            )
        }
        val shortcutId = "dropo-space-$packageName"
        val launchIntent = Intent(this, MainActivity::class.java)
            .setAction(ACTION_DROPO_SPACE_SHORTCUT)
            .putExtra(EXTRA_DROPO_SPACE_PACKAGE, packageName)
            .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        val shortcut = ShortcutInfo.Builder(this, shortcutId)
            .setShortLabel("$label Dropo")
            .setLongLabel("$label - Dropo Space")
            .setIcon(Icon.createWithResource(this, R.mipmap.ic_launcher))
            .setIntent(launchIntent)
            .build()
        val callback = PendingIntent.getActivity(
            this,
            shortcutId.hashCode(),
            manager.createShortcutResultIntent(shortcut),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        ).intentSender
        val requested = manager.requestPinShortcut(shortcut, callback)
        logDropoSpace("shortcut request package=$packageName requested=$requested")
        return JSONObject(
            mapOf(
                "success" to requested,
                "action" to if (requested) "shortcut_requested" else "shortcut_failed",
                "message" to if (requested) "Android запросил закрепление ярлыка Dropo Space" else "Не удалось запросить ярлык",
                "error" to if (requested) "" else "Лаунчер отклонил запрос на ярлык",
            ),
        )
    }

    private fun handleDropoSpaceShortcut(intent: Intent?) {
        if (intent?.action != ACTION_DROPO_SPACE_SHORTCUT) {
            return
        }
        val targetPackage = intent.getStringExtra(EXTRA_DROPO_SPACE_PACKAGE).orEmpty()
        if (targetPackage.isBlank() || RISK_APPS.none { it.packageName == targetPackage }) {
            logDropoSpace("shortcut rejected: unsupported package")
            return
        }
        mainHandler.postDelayed({
            if (!launchPackageFromDropoSpace(targetPackage)) {
                logDropoSpace(
                    "shortcut launch failed for $targetPackage; keeping dropo open instead of launching the main-profile app",
                )
            }
        }, 350)
    }

    private fun launchPackageFromDropoSpace(targetPackage: String): Boolean {
        val launcher = getSystemService(LauncherApps::class.java) ?: return false
        for (user in dropoSpaceUsers()) {
            val activity = launchableActivities(targetPackage, user).firstOrNull() ?: continue
            return runCatching {
                launcher.startMainActivity(activity.componentName, user, null, null)
                logDropoSpace("shortcut launched profile app $targetPackage")
                true
            }.getOrElse { error ->
                logDropoSpace(
                    "shortcut launch failed for $targetPackage: ${error.message ?: error.javaClass.simpleName}",
                )
                false
            }
        }
        return false
    }

    private fun openCloneHelpSearch(): String {
        val url = cloneHelpSearchUrl()
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(url))
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        startActivity(intent)
        return JSONObject(
            mapOf(
                "success" to true,
                "url" to url,
                "message" to "Открыт поиск инструкции по клонированию приложений",
            ),
        ).toString()
    }

    private fun openExternalUrl(url: String): String {
        val trimmed = url.trim()
        if (trimmed == PlayStoreListing.URL) {
            val opened = PlayStoreListing.open(
                inStore = {
                    startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(PlayStoreListing.URL))
                        .setPackage(PlayStoreListing.STORE_PACKAGE))
                },
                inBrowser = {
                    startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(PlayStoreListing.URL)))
                },
                missingHandler = { it is ActivityNotFoundException },
            )
            return if (opened) successJson("Google Play opened") else errorJson("Google Play unavailable")
        }
        if (trimmed.isBlank()) {
            return errorJson("URL is empty")
        }
        val uri = runCatching { Uri.parse(trimmed) }.getOrNull()
            ?: return errorJson("Invalid URL")
        val scheme = uri.scheme?.lowercase().orEmpty()
        if (scheme !in setOf("https", "http", "tg", "market")) {
            return errorJson("Unsupported URL scheme: $scheme")
        }
        TelegramAuthLink.fromHttps(trimmed)?.let { authLink ->
            return openTelegramAuthLink(authLink)
        }
        val intent = Intent(Intent.ACTION_VIEW, uri).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        return runCatching {
            startActivity(intent)
            JSONObject(mapOf("success" to true, "url" to trimmed)).toString()
        }.getOrElse { error ->
            errorJson(error.message ?: error.javaClass.simpleName)
        }
    }

    private fun openTelegramAuthLink(link: TelegramAuthLink): String {
        // Let Android resolve Telegram clients (including the user's preferred client).
        // Do not pin a package, query installed apps, or expose a challenge in responses.
        val outcome = runCatching {
            TelegramAuthLaunchPolicy.launch(
                link,
                launchUrl = { value ->
                    startActivity(
                        Intent(Intent.ACTION_VIEW, Uri.parse(value))
                            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                    )
                },
                isMissingHandler = { it is ActivityNotFoundException },
            )
        }.getOrDefault(TelegramAuthLaunchResult.FAILED)
        return when (outcome) {
            TelegramAuthLaunchResult.TELEGRAM ->
                successJson("Открыт Telegram для подтверждения входа.")
            TelegramAuthLaunchResult.HTTPS_FALLBACK ->
                successJson("Открыта веб-ссылка входа: обработчик Telegram не найден.")
            TelegramAuthLaunchResult.FAILED ->
                errorJson("Не удалось открыть вход через Telegram. Попробуйте ещё раз.")
        }
    }

    private fun cloneHelpSearchUrl(): String {
        val manufacturer = Build.MANUFACTURER.ifBlank { "Android" }
        val model = Build.MODEL.ifBlank { "phone" }
        val query = "$manufacturer $model Android ${Build.VERSION.RELEASE} как клонировать приложение"
        return "https://www.google.com/search?q=${java.net.URLEncoder.encode(query, "UTF-8")}"
    }

    private fun prefs() = getSharedPreferences("dropo_android", Context.MODE_PRIVATE)

    private fun readLogcatTail(): String {
        if (!isDebugBuild()) {
            return "logcat collection is disabled in release builds"
        }
        return runCatching {
            val process = ProcessBuilder("logcat", "-d", "-t", "220")
                .redirectErrorStream(true)
                .start()
            if (!process.waitFor(2, TimeUnit.SECONDS)) {
                process.destroyForcibly()
                return@runCatching "logcat timed out"
            }
            process.inputStream.bufferedReader().use { reader ->
                reader.readText()
                    .lineSequence()
                    .filter { line ->
                        line.contains("DropoVpnService") ||
                            line.contains("dropo", ignoreCase = true) ||
                            line.contains("sing-box", ignoreCase = true) ||
                            line.contains(packageName)
                    }
                    .toList()
                    .takeLast(160)
                    .joinToString("\n")
            }
        }.getOrElse { "logcat unavailable: ${it.message ?: it.javaClass.simpleName}" }
    }

    private fun packageVersionName(): String {
        return try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                packageManager.getPackageInfo(
                    packageName,
                    PackageManager.PackageInfoFlags.of(0),
                ).versionName ?: "dev"
            } else {
                @Suppress("DEPRECATION")
                packageManager.getPackageInfo(packageName, 0).versionName ?: "dev"
            }
        } catch (_: Throwable) {
            "dev"
        }
    }

    private fun stringArg(call: MethodCall, name: String, fallback: String = ""): String {
        return call.argument<String>(name) ?: fallback
    }

    private fun boolArg(call: MethodCall, name: String): Boolean {
        return call.argument<Boolean>(name) ?: false
    }

    private fun longArg(call: MethodCall, name: String): Long {
        val raw = (call.arguments as? Map<*, *>)?.get(name)
        return when (raw) {
            is Long -> raw
            is Int -> raw.toLong()
            is Number -> raw.toLong()
            else -> 0L
        }
    }

    private fun errorJson(message: String): String {
        return JSONObject(mapOf("success" to false, "error" to message)).toString()
    }

    private fun successJson(message: String): String {
        return JSONObject(mapOf("success" to true, "message" to message)).toString()
    }

    private data class DropoSpaceStartResult(
        val success: Boolean,
        val error: String = "",
    )

    companion object {
        private const val CHANNEL_CORE = "dropo/core"
        private const val CHANNEL_EVENTS = "dropo/core/events"
        private val BACKGROUND_CORE_METHODS = setOf(
            "ensureStarted",
            "status",
            "logs",
            "events",
            "serviceStatus",
            "diagnostics",
            "call",
            "shutdown",
        )
        private val ANDROID_NATIVE_METHODS = setOf(
            "androidCompatibility",
            "androidVpnProtection",
            "androidOpenVpnSettings",
            "androidSetCompatibilityPromptDismissed",
            "androidCreateDropoSpace",
            "androidMoveToDropoSpace",
            "androidOpenDropoSpaceMarket",
            "androidRequestDropoSpaceShortcut",
            "androidOpenCloneHelpSearch",
            "androidOpenExternal",
        )
        private const val REQUEST_VPN_PREPARE = 4101
        private const val REQUEST_POST_NOTIFICATIONS = 4102
        private const val REQUEST_UPDATE_NOTIFICATIONS = 4103
        private const val UPDATE_NOTIFICATION_ID = 4104
        private const val REQUEST_MANAGED_PROFILE_PROVISIONING = 4103
        private const val PREF_COMPAT_PROMPT_DISMISSED = "compat_prompt_dismissed"
        private const val ACTION_DROPO_SPACE_SHORTCUT = "in.droponevedimka.dropo.action.DROPO_SPACE_SHORTCUT"
        private const val EXTRA_DROPO_SPACE_PACKAGE = "dropo_space_package"

        private val MARKET_PACKAGES = listOf("com.android.vending", "ru.vk.store")

        private val RISK_APPS = DropoSpaceManager.apps
    }
}
