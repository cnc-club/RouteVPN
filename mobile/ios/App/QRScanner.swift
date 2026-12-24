import SwiftUI
import AVFoundation
#if os(iOS)
import UIKit

private final class PreviewView: UIView {
    override class var layerClass: AnyClass { AVCaptureVideoPreviewLayer.self }
    var preview: AVCaptureVideoPreviewLayer { layer as! AVCaptureVideoPreviewLayer }
}

private struct CameraPreview: UIViewRepresentable {
    let session: AVCaptureSession

    func makeUIView(context: Context) -> PreviewView {
        let view = PreviewView()
        view.preview.videoGravity = .resizeAspectFill
        view.preview.session = session
        return view
    }

    func updateUIView(_ view: PreviewView, context: Context) {}
    static func dismantleUIView(_ view: PreviewView, coordinator: ()) { view.preview.session = nil }
}
#endif

private final class QRSession: NSObject, ObservableObject, AVCaptureMetadataOutputObjectsDelegate {
    let session = AVCaptureSession()
    private let queue = DispatchQueue(label: "club.cnc.routevpn.qr")
    private var configured = false // session queue only
    private var active = false     // main queue only
    @Published var hint = NSLocalizedString("Наведите камеру на QR-код VLESS или WireGuard", comment: "")
    @Published var scanned: SavedProfile?

    func start() {
        guard !active, scanned == nil else { return }
        active = true
        switch AVCaptureDevice.authorizationStatus(for: .video) {
        case .authorized: configure()
        case .notDetermined:
            AVCaptureDevice.requestAccess(for: .video) { [weak self] allowed in
                DispatchQueue.main.async {
                    guard let self, self.active else { return }
                    if allowed { self.configure() } else { self.denied() }
                }
            }
        default: denied()
        }
    }

    private func denied() {
        hint = NSLocalizedString("Разрешите камеру в настройках iPhone или добавьте профиль вручную.", comment: "")
    }

    private func configure() {
        queue.async { [self] in
            if !configured {
                guard let device = AVCaptureDevice.default(.builtInWideAngleCamera, for: .video, position: .back)
                        ?? AVCaptureDevice.default(for: .video),
                      let input = try? AVCaptureDeviceInput(device: device),
                      session.canAddInput(input) else { unavailable(); return }
                session.addInput(input)
                let output = AVCaptureMetadataOutput()
                guard session.canAddOutput(output) else {
                    session.removeInput(input)
                    unavailable()
                    return
                }
                session.addOutput(output)
                guard output.availableMetadataObjectTypes.contains(.qr) else {
                    session.removeOutput(output)
                    session.removeInput(input)
                    unavailable()
                    return
                }
                output.setMetadataObjectsDelegate(self, queue: .main)
                output.metadataObjectTypes = [.qr]
                configured = true
            }
            if !session.isRunning { session.startRunning() }
            if !session.isRunning { unavailable() }
        }
    }

    private func unavailable() {
        DispatchQueue.main.async { [weak self] in
            self?.hint = NSLocalizedString("Камера недоступна. Добавьте профиль вручную.", comment: "")
        }
    }

    func stop() {
        active = false
        queue.async { [self] in if session.isRunning { session.stopRunning() } }
    }

    func metadataOutput(_ output: AVCaptureMetadataOutput, didOutput metadataObjects: [AVMetadataObject],
                        from connection: AVCaptureConnection) {
        guard active, scanned == nil else { return }
        for case let code as AVMetadataMachineReadableCodeObject in metadataObjects {
            guard let raw = code.stringValue, let entry = SavedProfile.scanned(raw) else { continue }
            stop()
            scanned = entry
            return
        }
        hint = NSLocalizedString("Нужен QR-код со ссылкой VLESS или конфигурацией WireGuard.", comment: "")
    }
}

struct QRScanner: View {
    @Environment(\.scenePhase) private var phase
    @StateObject private var camera = QRSession()
    let onRead: (SavedProfile) -> Void

    var body: some View {
        VStack(spacing: 16) {
            Text(camera.hint).multilineTextAlignment(.center).padding(.horizontal)
            if phase == .active {
                #if os(iOS)
                CameraPreview(session: camera.session)
                    .clipShape(RoundedRectangle(cornerRadius: 20))
                    .accessibilityLabel(NSLocalizedString("Камера для сканирования QR-кода", comment: ""))
                #endif
            }
        }
        .padding(16)
        .onAppear { if phase == .active { camera.start() } }
        .onChange(of: phase) { value in
            if value == .active { camera.start() } else { camera.stop() }
        }
        .onReceive(camera.$scanned) { if let item = $0 { onRead(item) } }
        .onDisappear { camera.stop() }
    }
}
