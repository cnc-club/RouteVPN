import Foundation
import NetworkExtension

final class PacketTunnelProvider: NEPacketTunnelProvider {
    private let lifecycle = DispatchQueue(label: "club.cnc.routevpn.lifecycle")
    private var handle: UInt64 = 0
    private var generation = UUID()

    override func startTunnel(options: [String: NSObject]?, completionHandler: @escaping (Error?) -> Void) {
        lifecycle.async {
            do {
                let library = try ProfileLibrary.load()
                let attempts = library.attempts
                guard !attempts.isEmpty else { throw Failure.inactive }
                let token = UUID()
                self.generation = token
                let settings = NEPacketTunnelNetworkSettings(tunnelRemoteAddress: "127.0.0.1")
                let v4 = NEIPv4Settings(addresses: ["172.29.231.1"], subnetMasks: ["255.255.255.252"])
                v4.includedRoutes = [.default()]
                settings.ipv4Settings = v4
                let v6 = NEIPv6Settings(addresses: ["fd87:24da:973b::1"], networkPrefixLengths: [126])
                v6.includedRoutes = [.default()]
                settings.ipv6Settings = v6
                settings.mtu = 1400
                let dns = NEDNSSettings(servers: ["172.29.231.2"])
                dns.matchDomains = [""]
                settings.dnsSettings = dns
                self.setTunnelNetworkSettings(settings) { error in
                    self.lifecycle.async {
                        guard error == nil, self.generation == token else {
                            completionHandler(error ?? Failure.tunnel)
                            return
                        }
                        self.tryNext(library, attempts[...], token, completionHandler)
                    }
                }
            } catch { completionHandler(error) }
        }
    }

    // Only the HTTPS check blocks. Leave the lifecycle queue free so disconnect
    // can close the current engine and invalidate pending callbacks immediately.
    private func tryNext(_ library: ProfileLibrary, _ remaining: ArraySlice<SavedProfile>,
                         _ token: UUID, _ completion: @escaping (Error?) -> Void) {
        guard generation == token else { completion(Failure.tunnel); return }
        guard let entry = remaining.first else {
            if var latest = try? ProfileLibrary.load() {
                latest.exhausted = true
                try? latest.save()
            }
            completion(Failure.exhausted)
            return
        }
        let json = (try? library.connection(for: entry).encoded()) ?? ""
        let id = json.withCString { raw in
            NSTemporaryDirectory().withCString { cache in RouteStart(raw, cache) }
        }
        handle = id
        DispatchQueue.global(qos: .userInitiated).async {
            let ok = id != 0 && RouteCheck(id) == 1
            self.lifecycle.async {
                guard self.generation == token, self.handle == id else {
                    completion(Failure.tunnel)
                    return
                }
                if !ok {
                    if id != 0 { RouteStop(id) }
                    self.handle = 0
                    self.tryNext(library, remaining.dropFirst(), token, completion)
                    return
                }
                do {
                    if library.selectedID != entry.id || library.exhausted == true {
                        var latest = try ProfileLibrary.load()
                        try latest.select(entry.id)
                        latest.exhausted = nil
                        try latest.save()
                    }
                    self.receive(id)
                    self.deliver(id)
                    completion(nil)
                } catch {
                    RouteStop(id)
                    self.handle = 0
                    completion(error)
                }
            }
        }
    }

    private func receive(_ id: UInt64) {
        packetFlow.readPackets { [weak self] packets, _ in
            guard let self else { return }
            self.lifecycle.async {
                guard self.handle == id else { return }
                for packet in packets {
                    packet.withUnsafeBytes { bytes in
                        RouteInput(id, bytes.baseAddress, Int32(bytes.count))
                    }
                }
                self.receive(id)
            }
        }
    }

    private func deliver(_ id: UInt64) {
        let flow = packetFlow
        DispatchQueue.global(qos: .userInitiated).async {
            var buffer = [UInt8](repeating: 0, count: 65535)
            while true {
                let size = buffer.withUnsafeMutableBytes { bytes in
                    RouteRead(id, bytes.baseAddress, Int32(bytes.count))
                }
                if size <= 0 { return }
                autoreleasepool {
                    let family = buffer[0] >> 4 == 6 ? AF_INET6 : AF_INET
                    _ = flow.writePackets([Data(buffer.prefix(Int(size)))], withProtocols: [NSNumber(value: family)])
                }
            }
        }
    }

    override func handleAppMessage(_ messageData: Data, completionHandler: ((Data?) -> Void)? = nil) {
        lifecycle.async {
            if self.handle != 0, messageData == Data("refresh".utf8) {
                let id = self.handle
                DispatchQueue.global(qos: .utility).async {
                    let result = UInt8(RouteRefresh(id))
                    self.lifecycle.async {
                        completionHandler?(self.handle == id ? Data([result]) : nil)
                    }
                }
                return
            }
            guard self.handle != 0, messageData == Data("update".utf8),
                  let profile = try? Profile.load() else { completionHandler?(nil); return }
            let ok = profile.rules.withCString { RouteUpdate(self.handle, $0) }
            completionHandler?(ok == 1 ? Data([1]) : nil)
        }
    }

    override func stopTunnel(with reason: NEProviderStopReason, completionHandler: @escaping () -> Void) {
        lifecycle.async {
            self.generation = UUID()
            RouteStop(self.handle)
            self.handle = 0
            completionHandler()
        }
    }
}
