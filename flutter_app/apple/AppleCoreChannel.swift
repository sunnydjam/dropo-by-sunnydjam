import DropoAppleCore
import Foundation
import NetworkExtension

#if os(macOS)
import AppKit
import FlutterMacOS
import SystemExtensions
#else
import Flutter
import UIKit
#endif

@MainActor
final class AppleCoreChannel {
  private let channel: FlutterMethodChannel
  private let vpn = AppleVPNController()
  private let core = DispatchQueue(label: "in.droponevedimka.dropo.core", attributes: .concurrent)
  private let dataURL: URL
  private var ready = false
  private var observedConnected: Bool?

  init(messenger: FlutterBinaryMessenger) {
    channel = FlutterMethodChannel(name: "dropo/core", binaryMessenger: messenger)
    dataURL = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
      .appendingPathComponent("DropoVPN", isDirectory: true)
    channel.setMethodCallHandler { [weak self] call, reply in
      Task { @MainActor in
        guard let self else {
          reply(FlutterMethodNotImplemented)
          return
        }
        await self.handle(call, reply: reply)
      }
    }
  }

  private func handle(_ call: FlutterMethodCall, reply: @escaping FlutterResult) async {
    let args = call.arguments as? [String: Any] ?? [:]
    do {
      switch call.method {
      case "ensureStarted":
        try startCore()
        reply(["success": true])
      case "status":
        try startCore()
        reply(await readStatus())
      case "setConnected":
        try startCore()
        if args["connected"] as? Bool == true {
          let catalog = Bundle.main.resourcePath ?? ""
          try await vpn.connect {
            let raw = await self.runCore { DropoandroidBuildAppleSingBoxConfig(catalog) }
            let built = Self.decode(raw)
            guard built["success"] as? Bool == true, let configuration = built["config"] as? String, let plan = built["sourcePlan"] as? String else {
              throw AppleVPNError(built["error"] as? String ?? "Не удалось подготовить источник VPN.")
            }
            return ["configuration": configuration as NSString, "sourcePlan": plan as NSString]
          }
        } else {
          DropoandroidCancelPendingSourceWork()
          try await vpn.disconnect()
        }
        reply(await readStatus())
      case "logs":
        reply(DropoandroidLogs())
      case "events":
        reply(DropoandroidEvents((args["since"] as? NSNumber)?.int64Value ?? 0))
      case "recordConnectionPreflightFailure":
        reply(nil)
      case "shutdown":
        DropoandroidCancelPendingSourceWork()
        try await vpn.disconnect()
        observedConnected = nil
        ready = false
        reply(DropoandroidShutdown())
      case "androidOpenExternal":
        try await openExternal(args["url"] as? String)
        reply(["success": true])
      case "call":
        try startCore()
        let method = args["method"] as? String ?? ""
        let arguments = args["argsJson"] as? String ?? "[]"
        if Self.offlineSettings.contains(method) {
          let status = await vpn.status()
          if status != .invalid && status != .disconnected {
            throw AppleVPNError("Отключите VPN, чтобы изменить эту настройку.")
          }
        }
        let raw = await runCore { DropoandroidCall(method, arguments) }
        if method == "GetVPNSources", let snapshot = await vpn.routeSnapshot(),
           let views = snapshot["sourceViews"] as? [String: [String: Any]] {
          var list = Self.decode(raw)
          if let rows = list["sources"] as? [[String: Any]] {
            list["sources"] = rows.map { row in row.merging(views[row["id"] as? String ?? ""] ?? [:]) { _, live in live } }
          }
          reply(list)
        } else { reply(raw) }
      default:
        reply(FlutterMethodNotImplemented)
      }
    } catch {
      reply(["success": false, "error": (error as? LocalizedError)?.errorDescription
        ?? error.localizedDescription])
    }
  }

  private func startCore() throws {
    guard !ready else { return }
    try FileManager.default.createDirectory(
      at: dataURL, withIntermediateDirectories: true,
      attributes: [.posixPermissions: 0o700]
    )
    let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""
    let state = Self.decode(DropoandroidEnsureStarted(dataURL.path, version))
    guard state["success"] as? Bool == true else {
      throw AppleVPNError("Не удалось запустить ядро DropoVPN.")
    }
    DropoandroidSetAppleCatalogDirectory(Bundle.main.resourcePath)
    ready = true
  }

  private func readStatus() async -> [String: Any] {
    let systemStatus = await vpn.status()
    let connected = systemStatus == .connected
    if observedConnected != connected {
      DropoandroidSetConnected(connected)
      observedConnected = connected
    }
    var result = Self.decode(DropoandroidStatus())
    let state: String
    switch systemStatus {
    case .connected: state = "connected"
    case .connecting: state = "starting"
    case .reasserting: state = "reconnecting"
    case .disconnecting: state = "disconnecting"
    default: state = "stopped"
    }
    result["connected"] = connected
    result["running"] = connected
    result["connecting"] = systemStatus == .connecting || systemStatus == .reasserting
    result["disconnecting"] = systemStatus == .disconnecting
    result["vpnState"] = state
    result["serviceMessage"] = connected ? "VPN работает" : ""
    result["networkMode"] = "apple_vpn"
    result["networkModeLabel"] = "Apple VPN"
    result["networkModeDescription"] = "Network Extension + sing-box libbox"
    if connected { result["sourceVerification"] = "pending" }
    if connected, let snapshot = await vpn.routeSnapshot() {
      for key in ["sourceVerification", "routeSwitchId", "routeSwitchLabel", "vpnResponse"] { result[key] = snapshot[key] }
    }
    if var version = result["version"] as? [String: Any] {
      #if os(macOS)
      let platform = "macos"
      #else
      let platform = "ios"
      #endif
      version["fullVersion"] = "\(version["version"] as? String ?? "")-\(platform)-native"
      result["version"] = version
    }
    return result
  }

  private func runCore(_ operation: @escaping @Sendable () -> String) async -> String {
    await withCheckedContinuation { result in
      core.async { result.resume(returning: operation()) }
    }
  }

  private static func decode(_ value: String) -> [String: Any] {
    (try? JSONSerialization.jsonObject(with: Data(value.utf8))) as? [String: Any] ?? [:]
  }

  private func openExternal(_ value: String?) async throws {
    guard let value, let url = URL(string: value),
          let scheme = url.scheme?.lowercased(), ["https", "http", "tg", "mailto"].contains(scheme) else {
      throw AppleVPNError("Неверная ссылка.")
    }
    #if os(macOS)
    let opened = NSWorkspace.shared.open(url)
    #else
    let opened = await UIApplication.shared.open(url)
    #endif
    if !opened { throw AppleVPNError("Не удалось открыть ссылку.") }
  }

  // The provider holds the active routing graph in a separate process.
  // Changing these values while it is active would silently leave old rules in use.
  private static let offlineSettings: Set<String> = [
    "SetPersonalAddress", "SetApplicationBinding", "SetRoutingMode",
    "SetAndroidRoutePolicy", "SetFreeAccessServiceMethod", "SetCustomVPNService",
    "SetNetworkMode", "SetHideRuTraffic", "SetDisableFreeAccess",
    "SetVPNSubscription", "RemoveVPNSubscription", "AddWireGuard", "UpdateWireGuard", "DeleteWireGuard",
    "SetManagedIngress", "AddVPNSource", "AddManagedVPNSource", "RestoreManagedVPNSource",
    "RemoveVPNSource", "SetVPNSourceNode", "SetVPNSourceNodeByID",
    "SetVPNSourceEnabled", "MoveVPNSource", "EnableVPNSourceAutoSelect",
  ]
}

private struct AppleVPNError: LocalizedError {
  let errorDescription: String?
  init(_ message: String) { errorDescription = message }
}

@MainActor
private final class AppleVPNController {
  private let providerID = "in.droponevedimka.dropo.PacketTunnel"
  private var manager: NETunnelProviderManager?
  private var pendingConnect: UUID?
  private var stopping = false
  #if os(macOS)
  private let activator = AppleSystemExtensionActivator()
  #endif

  func status() async -> NEVPNStatus {
    if stopping { return .disconnecting }
    if pendingConnect != nil && manager?.connection.status != .connected { return .connecting }
    if manager == nil {
      manager = try? await existingManager()
    }
    return manager?.connection.status ?? .disconnected
  }

  func connect(configuration: () async throws -> [String: NSObject]) async throws {
    guard pendingConnect == nil && !stopping else {
      throw AppleVPNError("Дождитесь завершения текущего подключения.")
    }
    let attempt = UUID()
    pendingConnect = attempt
    defer { if pendingConnect == attempt { pendingConnect = nil } }

    let existing = try await existingManager()
    try checkAttempt(attempt)
    if existing?.connection.status == .connected {
      manager = existing
      return
    }
    let config = try await configuration()
    try checkAttempt(attempt)
    #if os(macOS)
    try await activator.activate(providerID)
    try checkAttempt(attempt)
    #endif
    let profile = existing ?? NETunnelProviderManager()
    if existing == nil || !profile.isEnabled {
      let vpnProtocol = NETunnelProviderProtocol()
      vpnProtocol.providerBundleIdentifier = providerID
      vpnProtocol.serverAddress = "DropoVPN"
      profile.protocolConfiguration = vpnProtocol
      profile.localizedDescription = "DropoVPN"
      profile.isEnabled = true
      try await profile.saveToPreferences()
      try checkAttempt(attempt)
      try await profile.loadFromPreferences()
      try checkAttempt(attempt)
    }
    manager = profile
    guard let session = profile.connection as? NETunnelProviderSession else {
      throw AppleVPNError("Не удалось открыть системную конфигурацию VPN.")
    }

    try session.startTunnel(options: config)
    // startTunnel accepts a request. Only the OS can report that the provider
    // configured its interface and finished starting the Go service.
    let began = ProcessInfo.processInfo.systemUptime
    var sawConnecting = false
    do {
      while ProcessInfo.processInfo.systemUptime - began < 35 {
        try checkAttempt(attempt)
        switch session.status {
        case .connected:
          return
        case .connecting, .reasserting:
          sawConnecting = true
        case .disconnected, .invalid:
          if sawConnecting || ProcessInfo.processInfo.systemUptime - began > 3 {
            if #available(iOS 16, macOS 13, *) {
              try await session.fetchLastDisconnectError()
            }
            throw AppleVPNError("Система завершила запуск VPN с ошибкой.")
          }
        default:
          break
        }
        try await Task.sleep(nanoseconds: 200_000_000)
      }
      throw AppleVPNError("Запуск VPN занял слишком много времени.")
    } catch {
      if pendingConnect == attempt { session.stopTunnel() }
      throw error
    }
  }

  func routeSnapshot() async -> [String: Any]? {
    guard let session = manager?.connection as? NETunnelProviderSession, session.status == .connected else { return nil }
    return await withCheckedContinuation { continuation in
      var pending: CheckedContinuation<[String: Any]?, Never>? = continuation
      // Both the deadline and the native reply resume on the same actor.
      let finish: @MainActor (Data?) -> Void = { data in
        guard let result = pending else { return }
        pending = nil
        result.resume(returning: data.flatMap { (try? JSONSerialization.jsonObject(with: $0)) as? [String: Any] })
      }
      do {
        try session.sendProviderMessage(Data("routes".utf8)) { data in Task { @MainActor in finish(data) } }
        Task { @MainActor in try? await Task.sleep(nanoseconds: 2_000_000_000); finish(nil) }
      } catch { finish(nil) }
    }
  }

  func disconnect() async throws {
    pendingConnect = nil
    #if os(macOS)
    activator.cancel()
    #endif
    guard !stopping else { return }
    stopping = true
    defer { stopping = false }
    if manager == nil { manager = try await existingManager() }
    guard let connection = manager?.connection else { return }
    connection.stopVPNTunnel()
    let began = ProcessInfo.processInfo.systemUptime
    while connection.status != .disconnected && connection.status != .invalid {
      if ProcessInfo.processInfo.systemUptime - began > 15 {
        throw AppleVPNError("Система ещё завершает VPN-подключение.")
      }
      try await Task.sleep(nanoseconds: 200_000_000)
    }
  }

  private func existingManager() async throws -> NETunnelProviderManager? {
    try await NETunnelProviderManager.loadAllFromPreferences().first {
      ($0.protocolConfiguration as? NETunnelProviderProtocol)?.providerBundleIdentifier == providerID
    }
  }

  private func checkAttempt(_ attempt: UUID) throws {
    guard pendingConnect == attempt else { throw AppleVPNError("Подключение отменено.") }
  }
}

#if os(macOS)
private final class AppleSystemExtensionActivator: NSObject, OSSystemExtensionRequestDelegate {
  private var activeID: String?
  private var request: OSSystemExtensionRequest?
  private var completion: CheckedContinuation<Void, Error>?

  func activate(_ identifier: String) async throws {
    guard activeID != identifier else { return }
    try await withCheckedThrowingContinuation { completion in
      let activation = OSSystemExtensionRequest.activationRequest(forExtensionWithIdentifier: identifier, queue: .main)
      self.request = activation
      self.completion = completion
      activation.delegate = self
      OSSystemExtensionManager.shared.submitRequest(activation)
    }
  }

  func cancel() {
    finish(AppleVPNError("Подключение отменено."))
  }

  func requestNeedsUserApproval(_ request: OSSystemExtensionRequest) {
    guard request === self.request else { return }
    finish(AppleVPNError("Разрешите расширение DropoVPN в системных настройках macOS и подключитесь снова."))
  }

  func request(_ request: OSSystemExtensionRequest, actionForReplacingExtension existing: OSSystemExtensionProperties,
               withExtension replacement: OSSystemExtensionProperties) -> OSSystemExtensionRequest.ReplacementAction {
    .replace
  }

  func request(_ request: OSSystemExtensionRequest, didFinishWithResult result: OSSystemExtensionRequest.Result) {
    guard request === self.request else { return }
    if result == .completed {
      activeID = request.identifier
      finish(nil)
    } else {
      finish(AppleVPNError("Перезагрузите Mac для завершения установки расширения DropoVPN."))
    }
  }

  func request(_ request: OSSystemExtensionRequest, didFailWithError error: Error) {
    guard request === self.request else { return }
    finish(error)
  }

  private func finish(_ error: Error?) {
    let callback = completion
    completion = nil
    request = nil
    if let error { callback?.resume(throwing: error) } else { callback?.resume() }
  }
}
#endif
