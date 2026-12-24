import Foundation
import Security

// Only this single-profile projection is passed to the tunnel and Go.
struct Profile: Codable {
    var name = ""
    var profile = ""
    var rules = ""
    var allowIPv6 = false

    static func load() throws -> Profile {
        let library = try ProfileLibrary.load()
        guard let chosen = library.selected else { throw Failure.invalid }
        return library.connection(for: chosen)
    }

    func encoded() throws -> String {
        String(decoding: try JSONEncoder().encode(self), as: UTF8.self)
    }

    func validate() throws {
        let text = try encoded()
        guard !rules.contains("\0"), !profile.contains("\0"),
              text.withCString({ RouteValidate($0) }) == 1 else { throw Failure.invalid }
    }
}

struct SavedProfile: Identifiable, Codable {
    var id = UUID()
    var name = ""
    var profile = ""

    var disabled: Bool? // Missing in earlier libraries. Existing profiles stay enabled.
    var active: Bool { disabled != true }

    var kind: String { profile.lowercased().hasPrefix("vless://") ? "VLESS" : "WireGuard" }

    static func scanned(_ value: String) -> SavedProfile? {
        let raw = value.trimmingCharacters(in: .whitespacesAndNewlines.union(CharacterSet(charactersIn: "\u{feff}")))
        guard !raw.contains("\0"), raw.utf8.count <= 65536 else { return nil }
        let lower = raw.lowercased()
        if lower.hasPrefix("vless://") {
            let name = URLComponents(string: raw)?.fragment?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let safe = name.count <= 60 && !name.contains("://") &&
                name.rangeOfCharacter(from: .controlCharacters) == nil
            return SavedProfile(name: safe ? name : "", profile: raw)
        }
        guard (lower.hasPrefix("[interface]") || lower.contains("\n[interface]")),
              lower.contains("\n[peer]") else { return nil }
        return SavedProfile(profile: raw)
    }
}

struct ProfileLibrary: Codable {
    private(set) var profiles: [SavedProfile] = []
    private(set) var selectedID: UUID?
    var rules = ""
    var allowIPv6 = false

    var exhausted: Bool?

    var attempts: [SavedProfile] {
        guard let start = profiles.firstIndex(where: { $0.id == selectedID }) else { return [] }
        let active = (profiles[start...] + profiles[..<start]).filter { $0.active }
        return active + active
    }

    mutating func setActive(_ id: UUID, _ value: Bool) throws {
        guard let index = profiles.firstIndex(where: { $0.id == id }) else { throw Failure.storage }
        profiles[index].disabled = !value
    }

    var selected: SavedProfile? { profiles.first { $0.id == selectedID } }

    func connection(for entry: SavedProfile) -> Profile {
        Profile(name: entry.name, profile: entry.profile, rules: rules, allowIPv6: allowIPv6)
    }

    mutating func select(_ id: UUID) throws {
        guard profiles.contains(where: { $0.id == id }) else { throw Failure.storage }
        selectedID = id
    }

    mutating func put(_ draft: SavedProfile, choose: Bool) throws {
        var entry = draft
        entry.profile = entry.profile.trimmingCharacters(in: .whitespacesAndNewlines)
        entry.name = entry.name.trimmingCharacters(in: .whitespacesAndNewlines)
        try connection(for: entry).validate()
        if entry.name.isEmpty {
            entry.name = SavedProfile.scanned(entry.profile)?.name ?? ""
            var i = 1
            if entry.name.isEmpty {
                repeat {
                    entry.name = "\(entry.kind) \(i)"
                    i += 1
                } while profiles.contains(where: { $0.name == entry.name })
            }
        }
        if let index = profiles.firstIndex(where: { $0.id == entry.id }) { profiles[index] = entry }
        else { profiles.append(entry) }
        if choose || selectedID == nil { selectedID = entry.id }
    }

    mutating func remove(_ id: UUID) {
        profiles.removeAll { $0.id == id }
        if id == selectedID { selectedID = profiles.first?.id }
    }

    // Keep the original account name. Upgrade the old single profile in
    // memory and write the new format atomically on the next successful save.
    static func decode(_ data: Data) throws -> ProfileLibrary {
        let decoder = JSONDecoder()
        guard let object = try JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw Failure.storage
        }
        if object["profiles"] == nil {
            let old = try decoder.decode(Profile.self, from: data)
            var library = ProfileLibrary()
            library.rules = old.rules
            library.allowIPv6 = old.allowIPv6
            if !old.profile.isEmpty {
                let entry = SavedProfile(name: old.name.isEmpty ? NSLocalizedString("Мой профиль", comment: "") : old.name, profile: old.profile)
                library.profiles = [entry]
                library.selectedID = entry.id
            }
            return library
        }
        let library = try decoder.decode(ProfileLibrary.self, from: data)
        guard Set(library.profiles.map(\.id)).count == library.profiles.count,
              library.profiles.allSatisfy({ !$0.profile.isEmpty }),
              library.profiles.isEmpty ? library.selectedID == nil : library.selected != nil else {
            throw Failure.storage
        }
        return library
    }

    private static var query: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: "RouteVPN",
         kSecAttrAccount as String: "selected",
         kSecAttrAccessGroup as String: Bundle.main.object(forInfoDictionaryKey: "KeychainGroup") as? String ?? ""]
    }

    static func load() throws -> ProfileLibrary {
        var q = query
        q[kSecReturnData as String] = true
        var item: CFTypeRef?
        let status = SecItemCopyMatching(q as CFDictionary, &item)
        if status == errSecItemNotFound { return ProfileLibrary() }
        guard status == errSecSuccess, let data = item as? Data else { throw Failure.storage }
        return try decode(data)
    }

    func save() throws {
        let data = try JSONEncoder().encode(self)
        let change: [String: Any] = [kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly]
        var status = SecItemUpdate(Self.query as CFDictionary, change as CFDictionary)
        if status == errSecItemNotFound {
            status = SecItemAdd(Self.query.merging(change) { _, value in value } as CFDictionary, nil)
        }
        guard status == errSecSuccess else { throw Failure.storage }
    }
}

enum Failure: LocalizedError {
    case invalid, storage, tunnel, update, running, inactive, exhausted
    var errorDescription: String? {
        switch self {
        case .inactive: return NSLocalizedString("Включите хотя бы один профиль.", comment: "")
        case .exhausted: return NSLocalizedString("За два круга подключиться не удалось. VPN выключен.", comment: "")
        case .invalid: return NSLocalizedString("Проверьте профиль, режим IPv4 и список исключений.", comment: "")
        case .running: return NSLocalizedString("Для смены или изменения профиля отключите VPN.", comment: "")
        case .storage: return NSLocalizedString("Не удалось открыть общую Связку ключей.", comment: "")
        case .tunnel: return NSLocalizedString("Не удалось запустить туннель. Проверьте разрешение VPN.", comment: "")
        case .update: return NSLocalizedString("Список сохранён, но служба не подтвердила обновление.", comment: "")
        }
    }
}
