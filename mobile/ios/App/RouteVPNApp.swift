import Foundation
import SwiftUI
import NetworkExtension

@MainActor final class Model: ObservableObject {
    @Published var profile = Profile()
    @Published var status: NEVPNStatus = .disconnected
    @Published var notice = ""
    @Published var busy = true
    private var manager: NETunnelProviderManager?
    private var providerID: String { (Bundle.main.bundleIdentifier ?? "") + ".tunnel" }

    var running: Bool { ![.invalid, .disconnected].contains(status) }
    var statusLabel: String {
        switch status {
        case .connected: return "Туннель включён"
        case .connecting, .reasserting: return "Подключение…"
        case .disconnecting: return "Отключение…"
        default: return "VPN выключен"
        }
    }

    func load() async {
        defer { busy = false }
        do {
            profile = try Profile.load()
            let all = try await NETunnelProviderManager.loadAllFromPreferences()
            manager = all.first { ($0.protocolConfiguration as? NETunnelProviderProtocol)?.providerBundleIdentifier == providerID }
            refresh()
        } catch { notice = error.localizedDescription }
    }

    func refresh() { status = manager?.connection.status ?? .disconnected }

    func toggle() async {
        guard !busy else { return }
        notice = ""
        if running {
            manager?.connection.stopVPNTunnel()
            refresh()
            return
        }
        busy = true
        defer { busy = false }
        do {
            try profile.save()
            let vpn = manager ?? NETunnelProviderManager()
            manager = vpn
            if !vpn.isEnabled || vpn.protocolConfiguration == nil {
                let config = NETunnelProviderProtocol()
                config.providerBundleIdentifier = providerID
                config.serverAddress = "RouteVPN"
                vpn.protocolConfiguration = config
                vpn.localizedDescription = "RouteVPN"
                vpn.isEnabled = true
                try await vpn.saveToPreferences()
                try await vpn.loadFromPreferences()
            }
            try vpn.connection.startVPNTunnel()
            refresh()
        } catch { notice = error.localizedDescription }
    }

    func saveRules() {
        do {
            try profile.save()
            guard running else { notice = "Сохранено"; return }
            guard let connection = manager?.connection as? NETunnelProviderSession else { throw Failure.update }
            notice = "Обновляем маршруты…"
            try connection.sendProviderMessage(Data("update".utf8)) { [weak self] answer in
                Task { @MainActor in
                    self?.notice = answer == Data([1]) ? "Маршруты обновлены" : Failure.update.localizedDescription
                }
            }
        } catch { notice = error.localizedDescription }
    }
}

@main struct RouteVPNApp: App {
    @StateObject private var model = Model()
    @State private var editing = false
    @Environment(\.scenePhase) private var phase
    private let navy = Color(red: 0.08, green: 0.18, blue: 0.32)
    private let mint = Color(red: 0.53, green: 0.93, blue: 0.8)

    var body: some Scene {
        WindowGroup {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Label("RouteVPN", systemImage: "point.topleft.down.curvedto.point.bottomright.up").font(.title.bold())
                    VStack(alignment: .leading, spacing: 12) {
                        Text(model.statusLabel).font(.title2.bold())
                        Text(model.profile.profile.isEmpty ? "VLESS или WireGuard" : model.profile.name)
                            .font(.subheadline).opacity(0.82)
                        Button {
                            if model.profile.profile.isEmpty && !model.running { editing = true }
                            else { Task { await model.toggle() } }
                        } label: {
                            Text(model.running ? "Отключить" : model.profile.profile.isEmpty ? "Добавить профиль" : "Подключить")
                                .fontWeight(.semibold).frame(maxWidth: .infinity).padding(14)
                                .foregroundColor(navy).background(mint, in: RoundedRectangle(cornerRadius: 12))
                        }.buttonStyle(.plain).disabled(model.busy)
                    }.padding(20).foregroundColor(.white).background(navy, in: RoundedRectangle(cornerRadius: 21))
                    if !model.notice.isEmpty { Text(model.notice).font(.subheadline).foregroundStyle(.secondary) }
                    GroupBox {
                        VStack(alignment: .leading, spacing: 14) {
                            Toggle("Только IPv4", isOn: Binding(get: { !model.profile.allowIPv6 },
                                                                 set: { model.profile.allowIPv6 = !$0 }))
                            Button { editing = true } label: {
                                Label(model.profile.profile.isEmpty ? "Добавить профиль" : "Редактировать профиль", systemImage: "pencil")
                            }
                        }.padding(6)
                    }.disabled(model.busy || model.running)
                    GroupBox {
                        VStack(alignment: .leading, spacing: 10) {
                            Text("Без VPN").font(.headline)
                            Text("По одному домену, IP или подсети на строку. Новые правила действуют для новых соединений.")
                                .font(.subheadline).foregroundStyle(.secondary)
                            TextEditor(text: $model.profile.rules).font(.system(.body, design: .monospaced))
                                .frame(minHeight: 140).autocorrectionDisabled()
                                .overlay(RoundedRectangle(cornerRadius: 10).stroke(.secondary.opacity(0.25)))
                            Button("Сохранить изменения") { model.saveRules() }
                                .buttonStyle(.borderedProminent).disabled(model.busy || model.profile.profile.isEmpty)
                        }.padding(6)
                    }
                }.padding(18)
            }
            .task { await model.load() }
            .onReceive(NotificationCenter.default.publisher(for: .NEVPNStatusDidChange)) { _ in model.refresh() }
            .onChange(of: phase) { value in if value == .active { model.refresh() } }
            .sheet(isPresented: $editing) { ProfileEditor(model: model, draft: model.profile) }
        }
    }
}

private struct ProfileEditor: View {
    @ObservedObject var model: Model
    @State var draft: Profile
    @State private var visible = false
    @State private var errorText = ""
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase

    var body: some View {
        NavigationStack {
            Form {
                TextField("Название", text: $draft.name)
                Section("Ссылка VLESS или текст WireGuard") {
                    if visible {
                        TextEditor(text: $draft.profile).font(.system(.body, design: .monospaced))
                            .autocorrectionDisabled().frame(minHeight: 180).privacySensitive()
                    } else {
                        SecureField("vless://…", text: $draft.profile).privacySensitive()
                    }
                    Toggle("Показать данные профиля", isOn: $visible)
                }
                if !errorText.isEmpty { Text(errorText).foregroundStyle(.red) }
            }
            .navigationTitle("Профиль VPN")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Отмена") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Сохранить") {
                        do {
                            if draft.name.isEmpty { draft.name = "Мой профиль" }
                            try draft.save()
                            model.profile = draft
                            model.notice = ""
                            dismiss()
                        } catch { errorText = error.localizedDescription }
                    }.disabled(model.running)
                }
            }
            .onChange(of: phase) { value in if value != .active { visible = false } }
        }
    }
}
