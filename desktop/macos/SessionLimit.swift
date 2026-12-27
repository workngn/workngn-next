import Cocoa

struct CodexSession {
    let executable: URL
    let limit: Int

    init(_ executable: URL, limit: Int = 0) {
        self.executable = executable
        self.limit = limit
    }

    var arguments: [String] {
        limit == 0 ? [] : ["-desktop-request-limit", String(limit)]
    }
}

@MainActor
final class SessionLimit: NSObject, NSTextFieldDelegate {
    let input = NSTextField(string: "")
    let view = NSStackView()
    private let submit: NSButton
    private let hint = NSTextField(wrappingLabelWithString: "")

    nonisolated static func parse(_ text: String) -> Int? {
        if text.isEmpty { return 0 }
        guard text.utf8.count <= 4, let value = Int(text), value > 0, String(value) == text else { return nil }
        return value
    }

    var value: Int? { Self.parse(input.stringValue) }

    init(_ submit: NSButton) {
        self.submit = submit
        super.init()
        let label = "Maximum Codex requests this session"
        let title = NSTextField(labelWithString: label)
        input.setAccessibilityLabel(label)
        input.placeholderString = "Optional, 1–9999"
        input.delegate = self
        hint.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        hint.widthAnchor.constraint(equalToConstant: 360).isActive = true
        input.widthAnchor.constraint(equalToConstant: 160).isActive = true
        view.orientation = .vertical
        view.alignment = .leading
        view.frame.size = NSSize(width: 360, height: 108)
        for field in [title, input, hint] { view.addArrangedSubview(field) }
        update()
    }

    func controlTextDidChange(_ notification: Notification) { update() }

    private func update() {
        submit.isEnabled = value != nil
        hint.textColor = value == nil ? .systemRed : .secondaryLabelColor
        hint.stringValue = value == nil
            ? "Enter a whole number from 1 to 9999, or leave the field empty."
            : "Blank means no request limit. Failed or stopped requests count once sent. Costs and plan limits are separate."
    }
}
