#if os(macOS)
import FlutterMacOS
#else
import Flutter
#endif
import Foundation
import Security

enum AccountSessionChannel {
  private enum Scope: String {
    case account
    case managedVPN = "managed-vpn-v1"
  }

  private enum Operation: String {
    case read
    case write
    case clear
  }

  private struct StorageError: Error {}
  private static let queue = DispatchQueue(label: "dropo.account_session")

  static func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    guard let operation = Operation(rawValue: call.method) else {
      result(FlutterMethodNotImplemented)
      return
    }

    let arguments: [String: Any]
    if call.arguments == nil || call.arguments is NSNull {
      arguments = [:]
    } else if let values = call.arguments as? [String: Any] {
      arguments = values
    } else {
      result(invalid("Invalid protected storage arguments."))
      return
    }

    guard let scopeName = (arguments["scope"] ?? Scope.account.rawValue) as? String,
          let scope = Scope(rawValue: scopeName) else {
      result(invalid("Invalid protected storage scope."))
      return
    }

    let token = (arguments["token"] as? String).flatMap(tokenData)
    if operation == .write && token == nil {
      result(invalid("Invalid account session token."))
      return
    }

    queue.async {
      do {
        let response: String?
        switch operation {
        case .read:
          response = try read(scope)
        case .write:
          guard let token else { throw StorageError() }
          try write(token, scope)
          response = nil
        case .clear:
          try clear(scope)
          response = nil
        }
        DispatchQueue.main.async { result(response) }
      } catch {
        DispatchQueue.main.async {
          result(FlutterError(
            code: "ACCOUNT_SESSION_UNAVAILABLE",
            message: "Protected account session storage is unavailable.",
            details: nil
          ))
        }
      }
    }
  }

  private static func invalid(_ message: String) -> FlutterError {
    FlutterError(code: "ACCOUNT_SESSION_INVALID", message: message, details: nil)
  }

  private static func tokenData(_ token: String) -> Data? {
    let bytes = token.utf8
    guard !bytes.isEmpty, bytes.count <= 16 * 1024,
          bytes.allSatisfy({ (0x21...0x7e).contains($0) }) else { return nil }
    return Data(bytes)
  }

  private static func query(for scope: Scope) -> [String: Any] {
    [
      kSecClass as String: kSecClassGenericPassword,
      kSecAttrService as String: "dropo.account_session",
      kSecAttrAccount as String: scope.rawValue,
      kSecAttrSynchronizable as String: false,
      kSecUseDataProtectionKeychain as String: true,
    ]
  }

  private static func read(_ scope: Scope) throws -> String? {
    var attributes = query(for: scope)
    attributes[kSecMatchLimit as String] = kSecMatchLimitOne
    attributes[kSecReturnData as String] = true
    var item: CFTypeRef?
    let status = SecItemCopyMatching(attributes as CFDictionary, &item)
    if status == errSecItemNotFound { return nil }
    guard status == errSecSuccess, let data = item as? Data,
          let token = String(data: data, encoding: .ascii), tokenData(token) != nil else {
      throw StorageError()
    }
    return token
  }

  private static func write(_ token: Data, _ scope: Scope) throws {
    var attributes = query(for: scope)
    let update = [kSecValueData as String: token]
    let status = SecItemUpdate(attributes as CFDictionary, update as CFDictionary)
    if status == errSecSuccess { return }
    guard status == errSecItemNotFound else { throw StorageError() }
    attributes[kSecValueData as String] = token
    attributes[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
    guard SecItemAdd(attributes as CFDictionary, nil) == errSecSuccess else {
      throw StorageError()
    }
  }

  private static func clear(_ scope: Scope) throws {
    let status = SecItemDelete(query(for: scope) as CFDictionary)
    guard status == errSecSuccess || status == errSecItemNotFound else {
      throw StorageError()
    }
  }
}
