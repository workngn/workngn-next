import Cocoa

@main
@MainActor
struct Launcher {
    static func main() {
        let app = NSApplication.shared
        let delegate = App(home: FileManager.default.homeDirectoryForCurrentUser) { NSWorkspace.shared.open($0) }
        app.delegate = delegate
        app.setActivationPolicy(.regular)
        withExtendedLifetime(delegate) { app.run() }
    }
}
