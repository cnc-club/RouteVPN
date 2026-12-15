import Foundation
import Security

struct Profile: Codable {
    var name = ""
    var profile = ""
    var rules = ""
    var allowIPv6 = false

    private static var query: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: "RouteVPN",
         kSecAttrAccount as String: "selected",
         kSecAttrAccessGroup as String: Bundle.main.object(forInfoDictionaryKey: "KeychainGroup") as? String ?? ""]
    }

    static func load() throws -> Profile {
        var q = query
        q[kSecReturnData as String] = true
        var item: CFTypeRef?
        let status = SecItemCopyMatching(q as CFDictionary, &item)
        if status == errSecItemNotFound { return Profile() }
        guard status == errSecSuccess, let data = item as? Data else { throw Failure.storage }
        return try JSONDecoder().decode(Profile.self, from: data)
    }

    func encoded() throws -> String {
        String(decoding: try JSONEncoder().encode(self), as: UTF8.self)
    }

    func save() throws {
        let text = try encoded()
        guard !rules.contains("\0"), text.withCString({ RouteValidate($0) }) == 1 else { throw Failure.invalid }
        let change: [String: Any] = [kSecValueData as String: Data(text.utf8),
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly]
        var status = SecItemUpdate(Self.query as CFDictionary, change as CFDictionary)
        if status == errSecItemNotFound {
            status = SecItemAdd(Self.query.merging(change) { _, value in value } as CFDictionary, nil)
        }
        guard status == errSecSuccess else { throw Failure.storage }
    }
}

enum Failure: LocalizedError {
    case invalid, storage, tunnel, update
    var errorDescription: String? {
        switch self {
        case .invalid: return "Проверьте профиль, режим IPv4 и список исключений."
        case .storage: return "Не удалось открыть общую Связку ключей."
        case .tunnel: return "Не удалось запустить туннель. Проверьте разрешение VPN."
        case .update: return "Список сохранён, но служба не подтвердила обновление."
        }
    }
}
