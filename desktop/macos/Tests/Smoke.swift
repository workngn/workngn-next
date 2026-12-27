import Cocoa
import WebKit

// A different entry point and bundle ID keep tests away from the owner's home.
@main
@MainActor
struct Smoke {
    static func main() {
        precondition(CommandLine.arguments.count == 3)
        let home = URL(fileURLWithPath: CommandLine.arguments[1])
        precondition(FileManager.default.fileExists(atPath: home.appendingPathComponent("qa-only").path))
        let mode = CommandLine.arguments[2]
        let app = NSApplication.shared
        app.setActivationPolicy(.prohibited)
        let delegate = App(home: home)
        app.delegate = delegate
        let lock = Pipe()
        let other = Process()
        if mode == "busy" {
            other.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/workngn")
            other.arguments = ["-desktop", "-listen", "127.0.0.1:0", "-data",
                               home.appendingPathComponent("Library/Application Support/workngn-next/personal").path]
            let output = Pipe()
            other.standardInput = lock
            other.standardOutput = output
            other.standardError = FileHandle.nullDevice
            try! other.run()
            precondition(Origin(launchLine(output.fileHandleForReading) ?? "") != nil)
        }
        DispatchQueue.global().asyncAfter(deadline: .now() + 25) { exit(2) }
        var testedNavigation = false
        func poll() {
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
                guard let root = app.windows.first(where: { $0.title == "Workngn Next" })?.contentView else {
                    poll()
                    return
                }
                if let web = root as? WKWebView {
                    precondition(!other.isRunning)
                    let check = """
                    (async () => {
                      if (!document.querySelector('#nav a[href="#agents"]')) return false;
                      const ws = await fetch('/api/workspace').then(r => r.json());
                      if (ws.projects.length) return ws.projects[0].name === 'Disposable test';
                      if (\(mode == "create")) {
                        const response = await fetch('/api/workspace/projects', {
                          method:'POST', headers:{'X-Workspace-ID':ws.workspaceID,'Content-Type':'application/json'},
                          body:JSON.stringify({name:'Disposable test'})
                        });
                        return response.ok;
                      }
                      return false;
                    })()
                    """
                    web.callAsyncJavaScript("return " + check, arguments: [:], in: nil, in: .page) { result in
                        guard case .success(let value) = result, value as? Bool == true else {
                            poll()
                            return
                        }
                        if !testedNavigation {
                            testedNavigation = true
                            web.evaluateJavaScript("location.hash = 'agents'; location.href = 'about:blank'")
                            poll()
                            return
                        }
                        precondition(web.url?.fragment == "agents")
                        if mode == "crash" {
                            try! Data().write(to: home.appendingPathComponent("before-crash"))
                            kill(getpid(), SIGKILL)
                        }
                        try! Data().write(to: home.appendingPathComponent("passed-" + mode))
                        app.terminate(nil)
                    }
                } else if let stack = root.subviews.first as? NSStackView, let button = stack.views.last as? NSButton {
                    let text = (stack.views.first as? NSTextField)?.stringValue ?? ""
                    if other.isRunning && text.contains("already open") {
                        lock.fileHandleForWriting.closeFile()
                        other.waitUntilExit()
                        precondition(other.terminationStatus == 0)
                        button.performClick(nil)
                    } else if mode == "recover" && text.contains("already open") {
                        button.performClick(nil)
                    } else {
                        print("Unexpected startup message: " + text)
                        exit(3)
                    }
                    poll()
                } else {
                    poll()
                }
            }
        }
        poll()
        withExtendedLifetime(delegate) { app.run() }
    }
}
