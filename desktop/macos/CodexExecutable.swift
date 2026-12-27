import Cocoa

// File metadata only. Discovery never asks a program to identify itself.
struct CodexExecutable {
    let url: URL
    private let info: stat

    static func locations(home: URL, root: URL = URL(fileURLWithPath: "/")) -> [URL] {
        let bundles = ["Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex",
                       "Applications/Codex.app/Contents/Resources/codex"]
        return [root, home].flatMap { base in bundles.map { base.appendingPathComponent($0) } }
            + ["opt/homebrew/bin/codex", "usr/local/bin/codex"].map { root.appendingPathComponent($0) }
    }

    init?(_ candidate: URL) {
        guard candidate.isFileURL, (candidate.host ?? "").isEmpty,
              let resolved = realpath(candidate.path, nil) else { return nil }
        defer { free(resolved) }
        var file = stat()
        guard let path = String(validatingUTF8: resolved),
              !path.unicodeScalars.contains(where: {
                  CharacterSet.controlCharacters.contains($0) || CharacterSet.newlines.contains($0)
              }),
              lstat(path, &file) == 0, file.st_mode & S_IFMT == S_IFREG,
              file.st_size > 0, file.st_mode & 0o022 == 0, file.st_mode & 0o111 != 0,
              file.st_flags & UInt32(SF_DATALESS) == 0, access(path, X_OK) == 0 else { return nil }
        url = URL(fileURLWithPath: path, isDirectory: false)
        info = file
    }

    private func sameFile(_ other: Self) -> Bool {
        info.st_dev == other.info.st_dev && info.st_ino == other.info.st_ino
    }

    var unchanged: Bool {
        guard let now = Self(url) else { return false }
        return sameFile(now) && now.url == url && now.info.st_size == info.st_size
            && now.info.st_mtimespec.tv_sec == info.st_mtimespec.tv_sec
            && now.info.st_mtimespec.tv_nsec == info.st_mtimespec.tv_nsec
    }

    static func discover(_ candidates: [URL]) -> [Self] {
        var found = [Self]()
        for url in candidates {
            guard let file = Self(url), !found.contains(where: { file.sameFile($0) }) else { continue }
            found.append(file)
        }
        return found
    }
}

@MainActor
private final class CLIChoices: NSObject {
    let paths: [CodexExecutable]
    let menu = NSPopUpButton()
    let location = NSTextField(wrappingLabelWithString: "")
    var selected: CodexExecutable { paths[menu.indexOfSelectedItem] }

    init(_ files: [CodexExecutable]) {
        paths = files
        super.init()
        menu.setAccessibilityLabel("Detected Codex executable")
        for (index, file) in files.enumerated() {
            let path = file.url.path
            let label = path.contains("/ChatGPT.app/") ? "ChatGPT app" :
                path.contains("/Codex.app/") ? "Codex app" : file.url.lastPathComponent
            menu.addItem(withTitle: "\(index + 1). \(label)")
            menu.lastItem?.toolTip = path
        }
        menu.target = self
        menu.action = #selector(showPath)
        location.isSelectable = true
        location.font = .monospacedSystemFont(ofSize: 11, weight: .regular)
        location.cell?.lineBreakMode = .byCharWrapping
        showPath()
    }

    @objc private func showPath() { location.stringValue = selected.url.path }
}

@MainActor
func chooseCodex(in window: NSWindow, candidates: [URL], explanation: String) async -> CodexExecutable? {
    let files = CodexExecutable.discover(candidates)
    let alert = NSAlert()
    alert.messageText = files.isEmpty ? "No Codex executable found" : "Choose a Codex executable"
    let message = files.isEmpty ? "Workngn checked the standard installation locations. Choose a trusted executable manually."
        : "Found \(files.count) possible \(files.count == 1 ? "installation" : "installations"). Check the resolved path before continuing."
    alert.informativeText = message + " No program has been run.\n\n" + explanation
    alert.addButton(withTitle: "Cancel")
    let choices = files.isEmpty ? nil : CLIChoices(files)
    if let choices {
        let stack = NSStackView(views: [choices.menu, choices.location])
        stack.orientation = .vertical
        stack.alignment = .leading
        stack.frame.size = NSSize(width: 360, height: 100)
        choices.menu.widthAnchor.constraint(equalToConstant: 360).isActive = true
        choices.location.widthAnchor.constraint(equalToConstant: 360).isActive = true
        alert.accessoryView = stack
        alert.addButton(withTitle: "Review Selection")
    }
    alert.addButton(withTitle: "Choose File…")
    let result = await alert.beginSheetModal(for: window)
    let file: CodexExecutable?
    if let choices, result == .alertSecondButtonReturn {
        file = choices.selected
    } else if result == (choices == nil ? .alertSecondButtonReturn : .alertThirdButtonReturn) {
        let panel = NSOpenPanel()
        panel.message = "Choose a trusted Codex executable."
        panel.canChooseDirectories = false
        guard await panel.beginSheetModal(for: window) == .OK, let url = panel.url else { return nil }
        file = CodexExecutable(url)
    } else { return nil }

    if let file, file.unchanged { return file }
    await invalidCodex(in: window)
    return nil
}

@MainActor
func invalidCodex(in window: NSWindow) async {
    let alert = NSAlert()
    alert.messageText = "Codex executable unavailable"
    alert.informativeText = "The selection changed or can’t be used. Choose a regular executable that other accounts can’t change."
    _ = await alert.beginSheetModal(for: window)
}
