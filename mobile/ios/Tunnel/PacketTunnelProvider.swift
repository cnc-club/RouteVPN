import Foundation
import NetworkExtension

final class PacketTunnelProvider: NEPacketTunnelProvider {
    private let lifecycle = DispatchQueue(label: "club.cnc.routevpn.lifecycle")
    private var handle: UInt64 = 0
    private var generation = UUID()

    override func startTunnel(options: [String: NSObject]?, completionHandler: @escaping (Error?) -> Void) {
        lifecycle.async {
            do {
                let profile = try Profile.load()
                let json = try profile.encoded()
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
                        let id = json.withCString { raw in
                            NSTemporaryDirectory().withCString { cache in RouteStart(raw, cache) }
                        }
                        guard id != 0 else { completionHandler(Failure.tunnel); return }
                        self.handle = id
                        self.receive(id)
                        self.deliver(id)
                        completionHandler(nil)
                    }
                }
            } catch { completionHandler(error) }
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
