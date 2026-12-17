import Foundation
import SwiftUI
import NetworkExtension

@MainActor final class Model: ObservableObject {
    @Published private(set) var library = ProfileLibrary()
    @Published var rules = ""
    @Published var status: NEVPNStatus = .disconnected
    @Published var notice = ""
    @Published var busy = true
    private var loaded = false
    private var manager: NETunnelProviderManager?
    private var providerID: String { (Bundle.main.bundleIdentifier ?? "") + ".tunnel" }

    var running: Bool { ![.invalid, .disconnected].contains(status) }
    var starting: Bool { running && status != .connected }
    var profileName: String {
        guard let selected = library.selected else { return "VLESS или WireGuard" }
        return selected.active ? selected.name : selected.name + " · выкл."
    }
    var statusLabel: String {
        switch status {
        case .connected: return "Туннель включён"
        case .connecting, .reasserting: return "Подключение…"
        case .disconnecting: return "Отключение…"
        default: return "VPN выключен"
        }
    }

    func load() async {
        guard !loaded else { refresh(); return }
        busy = true
        defer { busy = false }
        do {
            library = try ProfileLibrary.load()
            rules = library.rules
            let all = try await NETunnelProviderManager.loadAllFromPreferences()
            manager = all.first { ($0.protocolConfiguration as? NETunnelProviderProtocol)?.providerBundleIdentifier == providerID }
            loaded = true
            notice = ""
            refresh()
        } catch { notice = error.localizedDescription }
    }

    func refresh() {
        let previous = status
        status = manager?.connection.status ?? .disconnected
        guard loaded, status == .connected || !running else { return }
        if previous != status, let saved = try? ProfileLibrary.load() {
            library = saved
        }
        if !running && library.exhausted == true { notice = Failure.exhausted.localizedDescription }
    }

    private func commit(_ next: ProfileLibrary) throws {
        guard loaded else { throw Failure.storage }
        var next = next
        next.exhausted = nil
        try next.save()
        library = next
        notice = ""
    }

    func setActive(_ id: UUID, _ value: Bool) throws {
        refresh()
        guard !busy, !running else { throw Failure.running }
        var next = library
        try next.setActive(id, value)
        try commit(next)
    }

    func choose(_ id: UUID) throws {
        refresh()
        guard !busy, !running else { throw Failure.running }
        var next = library
        try next.select(id)
        try commit(next)
    }

    func saveProfile(_ entry: SavedProfile) throws {
        refresh()
        let editing = library.profiles.contains { $0.id == entry.id }
        guard !busy, !starting, !editing || !running else { throw Failure.running }
        var next = library
        try next.put(entry, choose: !editing && !running)
        try commit(next)
        notice = running ? "Профиль добавлен. Для переключения отключите VPN." : "Профиль сохранён"
    }

    func remove(_ id: UUID) throws {
        refresh()
        guard !busy, !running else { throw Failure.running }
        var next = library
        next.remove(id)
        try commit(next)
    }

    func setIPv4(_ only: Bool) {
        guard !running, !busy else { return }
        var next = library
        next.allowIPv6 = !only
        do { try commit(next) } catch { notice = error.localizedDescription }
    }

    private func commitRules() throws {
        guard !starting, library.selected != nil,
              !rules.contains("\0"), rules.withCString({ RouteRulesValid($0) }) == 1 else { throw Failure.invalid }
        var next = library
        next.rules = rules
        try commit(next)
    }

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
            guard !library.attempts.isEmpty else { throw Failure.inactive }
            try commitRules()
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
            try commitRules()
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

private enum ProfilePage { case list, manual, scanner }

@main struct RouteVPNApp: App {
    @StateObject private var model = Model()
    @State private var modal: ProfilePage?
    @Environment(\.scenePhase) private var phase
    private let navy = Color(red: 0.08, green: 0.18, blue: 0.32)
    private let mint = Color(red: 0.53, green: 0.93, blue: 0.8)

    var body: some Scene {
        WindowGroup {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Label("RouteVPN", systemImage: "point.topleft.down.curvedto.point.bottomright.up").font(.title.bold())
                    VStack(alignment: .leading, spacing: 12) {
                        HStack {
                            VStack(alignment: .leading, spacing: 5) {
                                Text(model.statusLabel).font(.title2.bold())
                                Text(model.profileName)
                                    .font(.subheadline).lineLimit(2).opacity(0.85)
                            }
                            Spacer()
                            Button {
                                modal = model.library.selected == nil ? .scanner : .list
                            } label: {
                                if model.library.selected == nil { Label("QR-код", systemImage: "qrcode.viewfinder") }
                                else { Label("Профили", systemImage: "chevron.down") }
                            }.buttonStyle(.bordered).disabled(model.busy || model.starting)
                        }
                        Button {
                            if model.library.selected == nil && !model.running { modal = .manual }
                            else { Task { await model.toggle() } }
                        } label: {
                            Text(model.running ? "Отключить" : model.library.selected == nil ? "Добавить профиль" : "Подключить")
                                .fontWeight(.semibold).frame(maxWidth: .infinity).padding(14)
                                .foregroundColor(navy).background(mint, in: RoundedRectangle(cornerRadius: 12))
                        }.buttonStyle(.plain).disabled(model.busy)
                    }.padding(20).foregroundColor(.white).background(navy, in: RoundedRectangle(cornerRadius: 21))
                    if !model.notice.isEmpty { Text(model.notice).font(.subheadline).foregroundStyle(.secondary) }
                    Toggle("Только IPv4", isOn: Binding(get: { !model.library.allowIPv6 }, set: model.setIPv4))
                        .disabled(model.busy || model.running)
                    GroupBox {
                        VStack(alignment: .leading, spacing: 10) {
                            Text("Без VPN").font(.headline)
                            Text("Один адрес на строку. Список общий для всех профилей.")
                                .font(.subheadline).foregroundStyle(.secondary)
                            TextEditor(text: $model.rules).font(.system(.body, design: .monospaced))
                                .frame(minHeight: 140).autocorrectionDisabled()
                                .overlay(RoundedRectangle(cornerRadius: 10).stroke(.secondary.opacity(0.25)))
                            Button("Сохранить изменения") { model.saveRules() }
                                .buttonStyle(.borderedProminent).disabled(model.busy || model.starting || model.library.selected == nil)
                        }.padding(6)
                    }
                }.padding(18)
            }
            .task { await model.load() }
            .onReceive(NotificationCenter.default.publisher(for: .NEVPNStatusDidChange)) { _ in model.refresh() }
            .onChange(of: phase) { value in if value == .active { model.refresh() } }
            .sheet(item: $modal) { start in ProfileSheet(model: model, page: start) }
        }
    }
}

extension ProfilePage: Identifiable {
    var id: Self { self }
}

private struct ProfileSheet: View {
    @ObservedObject var model: Model
    @State var page: ProfilePage
    @State private var draft = SavedProfile()
    @State private var visible = false
    @State private var fromScan = false
    @State private var errorText = ""
    @State private var confirmDelete = false
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase

    private var editing: Bool { model.library.profiles.contains { $0.id == draft.id } }

    private func edit(_ item: SavedProfile, scanned: Bool = false) {
        errorText = ""
        draft = item
        visible = false
        fromScan = scanned
        page = .manual
    }

    var body: some View {
        NavigationStack {
            Group {
                switch page {
                case .list: profileList
                case .manual: form
                case .scanner:
                    QRScanner { entry in edit(entry, scanned: true) }
                        .navigationTitle("Сканировать QR")
                }
            }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(page == .list ? "Готово" : "Отмена") {
                        if page == .list || model.library.profiles.isEmpty { dismiss() }
                        else { visible = false; page = .list; errorText = "" }
                    }
                }
            }
            .onChange(of: phase) { value in if value != .active { visible = false } }
        }
    }

    private var profileList: some View {
        List {
            Section {
                Button { edit(SavedProfile()) } label: { Label("Добавить вручную", systemImage: "plus") }
                Button { page = .scanner } label: { Label("Сканировать QR-код", systemImage: "qrcode.viewfinder") }
            }.disabled(model.busy || model.starting)
            if model.running {
                Text("Для переключения или изменения профиля отключите VPN.")
                    .font(.subheadline).foregroundStyle(.secondary)
            } else {
                Text("Выберите первый профиль. Переключателями отметьте, какие профили пробовать. Если связи нет, повторим круг ещё раз.")
                    .font(.subheadline).foregroundStyle(.secondary)
            }
            ForEach(model.library.profiles) { item in
                HStack {
                    Button {
                        do { try model.choose(item.id); dismiss() }
                        catch { errorText = error.localizedDescription }
                    } label: {
                        HStack {
                            Image(systemName: model.library.selectedID == item.id ? "checkmark.circle.fill" : "circle")
                            VStack(alignment: .leading, spacing: 4) {
                                Text(item.name).font(.headline).foregroundStyle(.primary)
                                Text(item.kind).font(.subheadline).foregroundStyle(.secondary)
                            }
                            Spacer()
                        }.contentShape(Rectangle())
                    }
                    Toggle("Пробовать профиль \(item.name)", isOn: Binding(
                        get: { item.active },
                        set: { value in
                            do { try model.setActive(item.id, value); errorText = "" }
                            catch { errorText = error.localizedDescription }
                        }
                    )).labelsHidden().toggleStyle(.switch)
                    Button { edit(item) } label: { Image(systemName: "pencil").frame(width: 44, height: 44) }
                        .accessibilityLabel("Изменить профиль \(item.name)")
                }.buttonStyle(.borderless).disabled(model.running || model.busy)
            }
            if !errorText.isEmpty { Text(errorText).foregroundStyle(.red) }
        }.navigationTitle("Профили")
    }

    private var form: some View {
        Form {
            TextField("Название", text: $draft.name)
            Section("Ссылка VLESS или текст WireGuard") {
                if fromScan { Text("QR-код прочитан. Проверьте профиль перед сохранением.").font(.subheadline) }
                if visible && phase == .active {
                    TextEditor(text: $draft.profile).font(.system(.body, design: .monospaced))
                        .autocorrectionDisabled().frame(minHeight: 180).privacySensitive()
                } else {
                    SecureField("vless://…", text: $draft.profile).privacySensitive()
                }
                Toggle("Показать данные профиля", isOn: $visible)
            }
            if !errorText.isEmpty { Text(errorText).foregroundStyle(.red) }
            if editing {
                Button("Удалить профиль", role: .destructive) { confirmDelete = true }
                    .disabled(model.running)
                    .confirmationDialog("Удалить профиль?", isPresented: $confirmDelete, titleVisibility: .visible) {
                        Button("Удалить", role: .destructive) {
                            do { try model.remove(draft.id); dismiss() }
                            catch { errorText = error.localizedDescription }
                        }
                    }
            }
        }
        .navigationTitle(editing ? "Изменить профиль" : "Новый профиль")
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button("Сохранить") {
                    do { try model.saveProfile(draft); dismiss() }
                    catch { errorText = error.localizedDescription }
                }.disabled(model.busy || (editing && model.running))
            }
        }
    }
}
