import AVFoundation
import UIKit
import Vision

final class LocalinkQRScanner: UIViewController, AVCaptureVideoDataOutputSampleBufferDelegate {
    private let capture = AVCaptureSession()
    private let cameraQueue = DispatchQueue(label: "app.localink.camera", qos: .userInitiated)
    private let reply: PluginReply
    private var finished = false
    private lazy var preview = AVCaptureVideoPreviewLayer(session: capture)

    static func present(_ reply: @escaping PluginReply) {
        AVCaptureDevice.requestAccess(for: .video) { granted in
            DispatchQueue.main.async {
                if granted {
                    PluginHost.present(LocalinkQRScanner(reply: reply))
                } else {
                    reply(.failure(PluginFailure("CameraPermission", "需要相机权限才能扫码")))
                }
            }
        }
    }

    private init(reply: @escaping PluginReply) {
        self.reply = reply
        super.init(nibName: nil, bundle: nil)
        isModalInPresentation = true
    }

    required init?(coder: NSCoder) { return nil }

    override func viewDidLoad() {
        super.viewDidLoad()
        preview.videoGravity = .resizeAspectFill
        view.layer.addSublayer(preview)
        let cancel = UIButton(type: .system, primaryAction: UIAction(title: "取消") { [weak self] _ in
            self?.finish(.success(""))
        })
        cancel.configuration = .filled()
        cancel.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(cancel)
        NSLayoutConstraint.activate([
            cancel.centerXAnchor.constraint(equalTo: view.centerXAnchor),
            cancel.bottomAnchor.constraint(equalTo: view.safeAreaLayoutGuide.bottomAnchor, constant: -16)
        ])
        cameraQueue.async {
            do {
                guard let camera = AVCaptureDevice.default(.builtInWideAngleCamera, for: .video, position: .back) else {
                    throw PluginFailure("Camera", "找不到后置相机")
                }
                let input = try AVCaptureDeviceInput(device: camera)
                let output = AVCaptureVideoDataOutput()
                output.alwaysDiscardsLateVideoFrames = true
                output.setSampleBufferDelegate(self, queue: self.cameraQueue)
                guard self.capture.canAddInput(input), self.capture.canAddOutput(output) else {
                    throw PluginFailure("Camera", "无法打开相机")
                }
                self.capture.addInput(input)
                self.capture.addOutput(output)
                self.capture.startRunning()
            } catch {
                DispatchQueue.main.async { self.finish(.failure(PluginFailure("Camera", error.localizedDescription))) }
            }
        }
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        preview.frame = view.bounds
    }

    func captureOutput(_ output: AVCaptureOutput, didOutput sampleBuffer: CMSampleBuffer, from connection: AVCaptureConnection) {
        let request = VNDetectBarcodesRequest()
        request.symbologies = [.qr]
        guard (try? VNImageRequestHandler(cmSampleBuffer: sampleBuffer, orientation: .right).perform([request])) != nil else { return }
        for observation in request.results ?? [] {
            guard let value = observation.payloadStringValue, let components = URLComponents(string: value),
                  components.scheme == "localink", components.host == "pair", components.query != nil else { continue }
            DispatchQueue.main.async { self.finish(.success(value)) }
            return
        }
    }

    private func finish(_ result: Result<Any?, PluginFailure>) {
        guard !finished else { return }
        finished = true
        cameraQueue.async { self.capture.stopRunning() }
        dismiss(animated: true)
        reply(result)
    }
}
