import UIKit

final class ShareViewController: UIViewController {
    private let status = UILabel()
    private let done = UIButton(type: .system)

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .systemBackground
        status.text = "正在接收"
        status.numberOfLines = 0
        status.textAlignment = .center
        done.setTitle("完成", for: .normal)
        done.isHidden = true
        done.addAction(UIAction { [weak self] _ in
            self?.extensionContext?.completeRequest(returningItems: nil, completionHandler: nil)
        }, for: .touchUpInside)

        let stack = UIStackView(arrangedSubviews: [status, done])
        stack.translatesAutoresizingMaskIntoConstraints = false
        stack.axis = .vertical
        stack.spacing = 16
        view.addSubview(stack)
        let safe = view.safeAreaLayoutGuide
        NSLayoutConstraint.activate([
            stack.leadingAnchor.constraint(equalTo: safe.leadingAnchor, constant: 24),
            stack.trailingAnchor.constraint(equalTo: safe.trailingAnchor, constant: -24),
            stack.centerYAnchor.constraint(equalTo: safe.centerYAnchor),
            done.heightAnchor.constraint(greaterThanOrEqualToConstant: 44)
        ])
        Task { await receive() }
    }

    private func receive() async {
        do {
            let items = extensionContext?.inputItems.compactMap { $0 as? NSExtensionItem } ?? []
            let text = items.compactMap { $0.attributedContentText?.string }.joined(separator: "\n")
            let queue = try AppGroupQueue()
            do {
                let hasReference = try await queue.save(items.flatMap { $0.attachments ?? [] }, text: text)
                status.text = hasReference ? "已保存文件引用，请打开 Localink 发送" : "已暂存，打开 Localink 即刻同步"
            } catch {
                queue.discard()
                throw error
            }
        } catch {
            status.text = error.localizedDescription
        }
        done.isHidden = false
    }
}
