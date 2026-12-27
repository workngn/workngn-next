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
        var opened: [URL] = []
        let delegate = App(home: home) { url in
            precondition(mode == "browser")
            opened.append(url)
            return true
        }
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
        var stage = 0
        var checkingDraft = false
        func browserItem() -> NSMenuItem {
            app.mainMenu!.item(withTitle: "File")!.submenu!.item(withTitle: "Open Workspace in Browser…")!
        }
        func poll() {
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
                guard let root = app.windows.first(where: { $0.title == "Workngn Next" })?.contentView else {
                    poll()
                    return
                }
                if let web = root as? WKWebView {
                    precondition(!other.isRunning)
                    if mode == "browser" {
                        // Cancel once, then confirm offline, connected and after disconnect.
                        guard !web.isLoading, let document = web.url else { poll(); return }
                        let check = """
                        const field = document.querySelector('.composer textarea');
                        if (!field) return false;
                        if (location.hash !== '#channel/C-1') { location.hash = 'channel/C-1'; return false; }
                        const state = await fetch('/api/workspace').then(r => r.json());
                        if (state.codex.unlocked || state.codex.enabled !== connected ||
                            !!window.webkit.messageHandlers.workngnOwner !== connected) throw Error();
                        if (!checking) {
                          field.value = 'Keep this draft';
                          field.dispatchEvent(new Event('input', {bubbles:true}));
                        }
                        if (field.value !== 'Keep this draft' || !window.workngnHasDrafts()) throw Error();
                        return true;
                        """
                        web.callAsyncJavaScript(check, arguments: ["checking": checkingDraft, "connected": stage == 2],
                                                in: nil, in: .page) { result in
                            guard case .success(let answer) = result else { exit(6) }
                            guard answer as? Bool == true, document == web.url else { poll(); return }
                            let item = browserItem()
                            if !checkingDraft {
                                precondition(delegate.validateMenuItem(item))
                                precondition(app.sendAction(item.action!, to: item.target, from: item))
                                guard let sheet = web.window?.attachedSheet else { exit(7) }
                                web.window?.endSheet(sheet, returnCode: stage == 0 ? .alertSecondButtonReturn : .alertFirstButtonReturn)
                                checkingDraft = true
                            } else {
                                guard web.window?.attachedSheet == nil else { poll(); return }
                                precondition(opened.count == stage)
                                if stage > 0 {
                                    precondition(document.fragment == "channel/C-1")
                                    precondition(opened.last?.absoluteString == "http://127.0.0.1:\(document.port!)/")
                                }
                                if stage == 3 {
                                    try! Data().write(to: home.appendingPathComponent("passed-browser"))
                                    app.terminate(nil)
                                    return
                                }
                                if stage > 0 {
                                    delegate.launch(stage == 1 ? .connect(home.appendingPathComponent("mock")) : .offline)
                                    precondition(!delegate.validateMenuItem(item))
                                }
                                stage += 1
                                checkingDraft = false
                            }
                            poll()
                        }
                        return
                    }
                    if mode == "cancel" {
                        if stage == 1 {
                            guard let sheet = root.window?.attachedSheet else { poll(); return }
                            root.window?.endSheet(sheet, returnCode: .alertFirstButtonReturn)
                            stage = 2
                            poll()
                            return
                        }
                        let setup = """
                        const field = document.querySelector('.composer textarea');
                        if (!field) return false;
                        if (stage === 0) {
                          field.value = 'Unsent test draft';
                          field.dispatchEvent(new Event('input', {bubbles:true}));
                          if (!window.workngnHasDrafts()) throw Error();
                          return window.webkit.messageHandlers.workngnSetup.postMessage({action:'open'});
                        }
                        return field.value === 'Unsent test draft' && !window.webkit.messageHandlers.workngnOwner;
                        """
                        web.callAsyncJavaScript(setup, arguments: ["stage": stage], in: nil, in: .page) { result in
                            guard case .success(let answer) = result else { exit(5) }
                            if answer as? Bool != true { poll(); return }
                            if stage == 0 {
                                stage = 1
                                poll()
                                return
                            }
                            try! Data().write(to: home.appendingPathComponent("passed-cancel"))
                            app.terminate(nil)
                        }
                        return
                    }
                    if mode == "owner" {
                        web.callAsyncJavaScript(ownerTest, arguments: ["stage": stage], in: nil, in: .page) { result in
                            guard case .success(let answer) = result else { exit(4) }
                            if answer as? Bool != true { poll(); return }
                            if stage == 0 {
                                delegate.launch(.connect(home.appendingPathComponent("mock")))
                            } else if stage == 1 {
                                let testCase = home.appendingPathComponent("Library/Application Support/workngn-next/mac-codex/testcase")
                                try! Data("hang".utf8).write(to: testCase)
                            } else if stage == 2 {
                                delegate.launch(.offline)
                            } else {
                                try! Data().write(to: home.appendingPathComponent("passed-owner"))
                                app.terminate(nil)
                                return
                            }
                            stage += 1
                            poll()
                        }
                        return
                    }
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
                    if text.hasPrefix("Connecting") {
                        poll()
                        return
                    }
                    if other.isRunning && text.contains("already open") {
                        let item = browserItem()
                        precondition(!delegate.validateMenuItem(item))
                        precondition(app.sendAction(item.action!, to: item.target, from: item))
                        precondition(root.window?.attachedSheet == nil)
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

private let ownerTest = """
if (!document.querySelector('#nav a[href="#agents"]')) return false;
if (location.hash !== '#agents') { location.hash = 'agents'; return false; }
const connected = stage === 1 || stage === 2;
const setupButton = document.getElementById('desktop-setup');
if (!setupButton || setupButton.textContent !== (connected ? 'Manage Codex' : 'Set up Codex')) throw Error();
const handlers = window.webkit.messageHandlers;
if (!handlers.workngnSetup) throw Error();
const snapshot = await fetch('/api/workspace').then(r => r.json());
if (snapshot.codex.unlocked || sessionStorage.length || localStorage.length) throw Error();
if (!connected) {
  if (handlers.workngnOwner || snapshot.codex.enabled) throw Error();
  if (stage === 3 && (snapshot.taskResults.map(t=>t.status).join() !== 'accepted,failed' ||
      document.querySelector('.task-activity') || snapshot.taskResults.some(t=>t.text))) throw Error();
  return true;
}
const call = (path, body = null, workspaceID = snapshot.workspaceID) =>
  handlers.workngnOwner.postMessage({ path, body: body && JSON.stringify(body), workspaceID });
const owner = JSON.parse((await call('/api/workspace', null, '')).body);
if (!owner.codex.unlocked || !owner.codex.ready) throw Error();
for (const args of [['/api/codex/unlock',{}], ['/api/workspace/items',{},'stale']]) {
  if (await call(...args).then(() => true, () => false)) throw Error();
}
const wait = async selector => {
  for (let i = 0; i < 100; i++) {
    const element = document.querySelector(selector);
    if (element) return element;
    await new Promise(resolve => setTimeout(resolve, 50));
  }
  throw Error();
};
const click = async selector => (await wait(selector)).click();
const approve = async id => {
  await click('.task-activity a[href="#item/' + id + '"]');
  await click('[data-task=review]');
  const dialog = await wait('dialog[open]');
  if (!dialog.textContent.includes(id) || !dialog.querySelector('.cost') ||
      document.activeElement !== dialog.querySelector('h2')) throw Error();
  await click('dialog[open] button[type=submit]');
};
if (stage === 1) {
  const agent = await call('/api/workspace/agents', {name:'Editor',role:'Reviewer',provider:'codex'});
  for (const title of ['Write a reminder', 'Plan a meeting']) {
    const item = await call('/api/workspace/items', {projectID:'P-1',title,assigneeID:agent.createdID});
    if (!item.createdID) throw Error();
  }
  await click('#refresh');
  await wait('.agent-ticket[href="#item/WNG-2"]');
  for (const id of ['WNG-1', 'WNG-2']) {
    await click('.agent-ticket[href="#item/' + id + '"]');
    await click('[data-task=select]');
    await click('dialog[open] button[type=submit]');
    await click('dialog[open] [data-keep]');
    if (!window.workngnHasDrafts() || !document.activeElement.matches('[data-task=review]')) throw Error();
    await click('#nav a[href="#agents"]');
  }
  if (document.querySelectorAll('.task-activity a').length !== 2) throw Error();
  await approve('WNG-1');
  await wait('[data-task=accept]');
  if (!document.querySelector('.task .check-text').textContent.includes('Brief text.')) throw Error();
  await click('[data-task=accept]');
  await wait('.task:not(:has([data-task=accept]))');
} else {
  await approve('WNG-2');
  await click('[data-task=cancel]');
  await wait('[data-task=select]');
  if (!document.querySelector('.task').textContent.includes('Run stopped')) throw Error();
}
const locked = await fetch('/api/workspace').then(r => r.json());
if (locked.taskResults.some(t=>t.text)) throw Error();
return true;
"""
