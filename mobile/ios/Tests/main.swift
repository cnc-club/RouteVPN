import Foundation

// Synthetic fixtures. Exercise the real Go validator without Keychain or a VPN session.
let link = "vless://00112233-4455-4677-8899-aabbccddeeff@127.0.0.1:443?security=tls&sni=example.com#%D0%A2%D0%B5%D1%81%D1%82"
let wireguard = """
[Interface]
Address = 10.24.3.1/32
PrivateKey = \(Data(repeating: 7, count: 32).base64EncodedString())
[Peer]
PublicKey = \(Data(repeating: 8, count: 32).base64EncodedString())
Endpoint = 198.51.100.1:55555
AllowedIPs = 0.0.0.0/0
"""
let old = Profile(name: "Старый", profile: link, rules: "example.org\n192.0.2.0/24", allowIPv6: true)
var data = try ProfileLibrary.decode(JSONEncoder().encode(old))
let original = data.selected!
precondition(original.profile == link && original.name == old.name)
precondition(data.rules == old.rules && data.allowIPv6)
precondition(SavedProfile.scanned(link)?.name == "Тест")
precondition(SavedProfile.scanned("https://bad.example/") == nil)
precondition(SavedProfile.scanned("vless://example\0") == nil)

var added = SavedProfile.scanned(wireguard)!
precondition(added.kind == "WireGuard")
added.name = old.name
try data.put(added, choose: false)
precondition(data.selectedID == original.id && data.profiles.count == 2)
try data.select(added.id)
var restored = try ProfileLibrary.decode(JSONEncoder().encode(data))
precondition(restored.selectedID == added.id)
precondition(restored.attempts.map(\.id) == [added.id, original.id, added.id, original.id])
try restored.setActive(added.id,false)
restored = try ProfileLibrary.decode(JSONEncoder().encode(restored))
precondition(restored.attempts.map(\.id) == [original.id, original.id])
try restored.setActive(original.id,false)
precondition(restored.attempts.isEmpty)
try restored.setActive(original.id,true)
try restored.setActive(added.id,true)
precondition("example.org".withCString { RouteRulesValid($0) } == 1)
precondition("bad..host".withCString { RouteRulesValid($0) } == 0)
precondition(RouteCheck(0) == 0)
precondition(RouteRefresh(0) == 6)
let offline = try Profile(name: "Test", profile: link, rules: "*.example.org", allowIPv6: false).encoded()
let session = offline.withCString { raw in NSTemporaryDirectory().withCString { RouteStart(raw, $0) } }
precondition(session != 0 && RouteRefresh(session) == 4)
precondition("192.0.2.1".withCString { RouteUpdate(session, $0) } == 1 && RouteRefresh(session) == 5)
RouteStop(session)
precondition(RouteRefresh(session) == 6)
let onlyOne = try restored.connection(for: added).encoded()
precondition(!onlyOne.contains("profiles") && !onlyOne.contains("00112233"))
precondition(onlyOne.withCString { RouteValidate($0) } == 1)
added.name = "Новое имя"
try restored.put(added, choose: false)
precondition(restored.selected?.name == added.name)
do {
    try restored.put(SavedProfile(name: "invalid", profile: "vless://broken"), choose: true)
    fatalError("accepted invalid profile")
} catch Failure.invalid {}
precondition(restored.profiles.count == 2 && restored.selectedID == added.id)
restored.remove(added.id)
precondition(restored.selectedID == original.id)
restored.remove(original.id)
precondition(restored.profiles.isEmpty && restored.selectedID == nil && restored.rules == old.rules)
let empty = try ProfileLibrary.decode(JSONEncoder().encode(restored))
precondition(empty.profiles.isEmpty)
print("OK: migration, QR, real VLESS/WireGuard validation, two rounds, disabled profiles, selection, editing, deletion, shared rules")
