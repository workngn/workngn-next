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
        let checkout = mode == "checkout" || mode == "gitcodex"
        let app = NSApplication.shared
        app.setActivationPolicy(.prohibited)
        var opened: [URL] = []
        let backupFolder = home.appendingPathComponent("Backups")
        let restored = home.appendingPathComponent("Restored")
        let personal = "Library/Application Support/workngn-next/personal"
        var picked = false
        var checks = 0
        var backupFile: URL?
        var checkoutPicks = 0
        var sourcePicks = 0

        let delegate = App(home: mode == "restore" ? restored : home, pickBackupFolder: { _, done in
            precondition(mode == "backup" && !picked)
            picked = true
            try! FileManager.default.createDirectory(at: backupFolder, withIntermediateDirectories: false)
            done(backupFolder)
        }, pickBackupFile: { _, done in
            precondition(mode == "backup")
            checks += 1
            if checks == 1 { done(nil); return }
            if checks == 2 {
                let invalid = home.appendingPathComponent("malformed.json")
                try! Data("private marker".utf8).write(to: invalid)
                try! FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: invalid.path)
                done(invalid)
                return
            }
            precondition(checks == 3)
            done(backupFile!)
        }, pickCheckout: { _, done in
            precondition(checkout)
            checkoutPicks += 1
            done(home.appendingPathComponent(mode == "checkout" && checkoutPicks == 2 ? "Not a checkout" : "Sample checkout"))
        }, pickSource: { _, repo, _ in
            precondition(checkout && repo.lastPathComponent == "Sample checkout")
            sourcePicks += 1
            return sourcePicks == 1 ? nil : [repo.appendingPathComponent("layout.css")]
        }, codexLocations: mode == "cancel" ? [home.appendingPathComponent("never-run")]
            : [home.appendingPathComponent("alternate"), home.appendingPathComponent("mock")]) { url in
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
        DispatchQueue.global().asyncAfter(deadline: .now() + (checkout ? 90 : 25)) { exit(2) }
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
                    if checkout {
                        guard web.url != nil, !web.isLoading else { poll(); return }
                        Task { @MainActor in
                            do { try await checkoutSmoke(web, delegate, home, mode) }
                            catch { fatalError("Checkout smoke failed: \(error)") }
                        }
                        return
                    }
                    if mode == "backup" || mode == "restore" {
                        let item = app.mainMenu!.item(withTitle: "File")!.submenu!.item(withTitle: "Back Up Workspace…")!
                        if stage == 2 {
                            guard picked, let sheet = web.window?.attachedSheet else { poll(); return }
                            let files = try! FileManager.default.contentsOfDirectory(at: backupFolder, includingPropertiesForKeys: nil)
                            precondition(files.count == 1 && files[0].pathExtension == "json")
                            backupFile = files[0]
                            let source = home.appendingPathComponent(personal + "/personal.json")
                            let data = try! Data(contentsOf: files[0])
                            precondition(data == (try! Data(contentsOf: source)))
                            precondition(!String(decoding: data, as: UTF8.self).contains("Unsent backup draft"))
                            let copy = restored.appendingPathComponent(personal)
                            try! FileManager.default.createDirectory(at: copy, withIntermediateDirectories: true,
                                                                     attributes: [.posixPermissions: 0o700])
                            try! FileManager.default.copyItem(at: files[0], to: copy.appendingPathComponent("personal.json"))
                            web.window?.endSheet(sheet, returnCode: .alertFirstButtonReturn)
                            stage = 3
                            poll()
                            return
                        }
                        let check = app.mainMenu!.item(withTitle: "File")!.submenu!.item(withTitle: "Check Workspace Backup…")!
                        if stage == 5 || stage == 7 {
                            guard let sheet = web.window?.attachedSheet else { poll(); return }
                            func labels(_ view: NSView) -> String {
                                ([ (view as? NSTextField)?.stringValue ?? "" ] + view.subviews.map(labels)).joined(separator: " ")
                            }
                            let text = labels(sheet.contentView!)
                            precondition(!delegate.validateMenuItem(check) && !text.contains("private marker"))
                            if stage == 5 {
                                precondition(text.contains("Couldn’t verify"))
                            } else {
                                precondition(text.contains("Messages including replies: 2") && text.contains("Tickets: 3"))
                                precondition(text.contains("Acceptance decisions: 1") && !text.contains("Bring notes"))
                            }
                            web.window?.endSheet(sheet, returnCode: .alertFirstButtonReturn)
                            stage += 1
                            poll()
                            return
                        }
                        guard !web.isLoading, delegate.validateMenuItem(item) else { poll(); return }
                        web.callAsyncJavaScript(backupTest, arguments: ["restore": mode == "restore", "stage": stage],
                                                in: nil, in: .page) { result in
                            guard case .success(let value) = result else { exit(8) }
                            guard value as? Bool == true else { poll(); return }
                            if stage == 3 || stage == 4 || stage == 6 {
                                precondition(delegate.validateMenuItem(check))
                                precondition(app.sendAction(check.action!, to: check.target, from: check))
                                stage += 1
                                poll()
                                return
                            }
                            if stage == 8 {
                                let current = home.appendingPathComponent(personal + "/personal.json")
                                precondition(checks == 3 && (try! Data(contentsOf: current)) == (try! Data(contentsOf: backupFile!)))
                            }
                            if mode == "restore" || stage == 8 {
                                try! Data().write(to: home.appendingPathComponent("passed-" + mode))
                                app.terminate(nil)
                                return
                            }
                            precondition(!picked && app.sendAction(item.action!, to: item.target, from: item))
                            guard let sheet = web.window?.attachedSheet else { exit(9) }
                            precondition(!delegate.validateMenuItem(item))
                            web.window?.endSheet(sheet, returnCode: stage == 0 ? .alertFirstButtonReturn : .alertSecondButtonReturn)
                            stage += 1
                            poll()
                        }
                        return
                    }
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
                                    delegate.launch(stage == 1 ? .connect(CodexSession(home.appendingPathComponent("mock"))) : .offline)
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
                        let candidate = home.appendingPathComponent("never-run")
                        if stage == 1 || stage == 3 || stage == 4 {
                            guard let sheet = root.window?.attachedSheet else { poll(); return }
                            func views(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(views) }
                            let labels = views(sheet.contentView!).compactMap { ($0 as? NSTextField)?.stringValue }
                            if stage == 1 {
                                precondition(labels.contains("No Codex executable found"))
                                precondition(views(sheet.contentView!).contains { ($0 as? NSButton)?.title == "Choose File…" })
                                try! Data("#!/bin/sh\ntouch \"$HOME/unexpected-execution\"\n".utf8).write(to: candidate)
                                precondition(chmod(candidate.path, 0o700) == 0)
                            } else if stage == 3 {
                                precondition(labels.contains(candidate.path))
                            } else {
                                guard labels.contains("Trust this Codex executable?") else { poll(); return }
                                precondition(labels.contains { $0.contains(candidate.path) })
                            }
                            root.window?.endSheet(sheet, returnCode: stage == 3 ? .alertSecondButtonReturn : .alertFirstButtonReturn)
                            stage += 1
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
                        if (field.value !== 'Unsent test draft' || window.webkit.messageHandlers.workngnOwner) throw Error();
                        if (stage === 2) return window.webkit.messageHandlers.workngnSetup.postMessage({action:'open'});
                        return true;
                        """
                        web.callAsyncJavaScript(setup, arguments: ["stage": stage], in: nil, in: .page) { result in
                            guard case .success(let answer) = result else { exit(5) }
                            if answer as? Bool != true { poll(); return }
                            if stage == 0 || stage == 2 {
                                stage += 1
                                poll()
                                return
                            }
                            precondition(!FileManager.default.fileExists(atPath: home.appendingPathComponent("unexpected-execution").path))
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
                                delegate.launch(.connect(CodexSession(home.appendingPathComponent("mock"), limit: 2)))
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
if (snapshot.codex.unlocked || sessionStorage.length || localStorage.length ||
    "requestLimit" in snapshot.codex || "remainingRequests" in snapshot.codex) throw Error();
if (!connected) {
  if (handlers.workngnOwner || snapshot.codex.enabled) throw Error();
  if (stage === 3 && (snapshot.taskResults.map(t=>t.status).join() !== 'accepted,failed' ||
      document.querySelector('.task-activity') || snapshot.taskResults.some(t=>t.text))) throw Error();
  return true;
}
const call = (path, body = null, workspaceID = snapshot.workspaceID) =>
  handlers.workngnOwner.postMessage({ path, body: body && JSON.stringify(body), workspaceID });
const owner = JSON.parse((await call('/api/workspace', null, '')).body);
if (!owner.codex.unlocked || !owner.codex.ready || owner.codex.requestLimit !== 2 ||
    owner.codex.remainingRequests !== 3 - stage) throw Error();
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
  if (stage === 1) {
    await click('.task-activity a[href="#item/' + id + '"]');
    await click('[data-task=review]');
  } else {
    // A different task used one request. Refresh the old disclosure.
    await click('.agent-ticket[href="#item/' + id + '"]');
    await click('[data-task=select]');
    await click('dialog[open] button[type=submit]');
    await wait('dialog[open] [data-keep]');
  }
  const dialog = await wait('dialog[open]');
  if (!dialog.textContent.includes(id) || !dialog.querySelector('.cost') ||
      !dialog.textContent.includes((3 - stage) + ' of 2 remaining') ||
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
  for (let i = 0; i < 100; i++) {
    if (JSON.parse((await call('/api/workspace')).body).codex.remainingRequests === 0) break;
    await new Promise(resolve => setTimeout(resolve, 50));
  }
  await click('[data-task=cancel]');
  await wait('[data-task=check]');
  const task = document.querySelector('.task');
  if (!task.textContent.includes('Run stopped') || !task.textContent.includes('0 of 2 remaining') ||
      task.querySelector('[data-task=select]')) throw Error();
}
const locked = await fetch('/api/workspace').then(r => r.json());
if (locked.taskResults.some(t=>t.text)) throw Error();
return true;
"""

private let backupTest = """
const field = document.querySelector('.composer textarea');
if (!field) return false;
const state = await fetch('/api/workspace').then(r => r.json());
if (state.codex.enabled || state.codex.unlocked || state.taskResults.some(result => result.text)) throw Error();
if (state.taskResults.map(result => result.status).join() !== 'accepted,failed') throw Error();
if (restore) {
  if (state.messages[1]?.body !== 'Bring notes' || state.messages[1].parentID !== state.messages[0].id ||
      state.items[2]?.messageID !== state.messages[1].id || state.agents[0]?.name !== 'Editor' || field.value) throw Error();
  return true;
}
if (stage === 0) {
  const save = async (resource, data) => {
    const response = await fetch('/api/workspace/' + resource, {
      method: 'POST', headers: {'X-Workspace-ID':state.workspaceID,'Content-Type':'application/json'},
      body: JSON.stringify(data)
    });
    if (!response.ok) throw Error();
    return response.headers.get('X-Created-ID');
  };
  const parentID = await save('messages', {channelID:'C-1',body:'Review schedule'});
  const messageID = await save('messages', {channelID:'C-1',parentID,body:'Bring notes'});
  await save('items', {projectID:'P-1',messageID,title:'Prepare notes'});
  field.value = 'Unsent backup draft';
  field.dispatchEvent(new Event('input', {bubbles:true}));
}
if (field.value !== 'Unsent backup draft' || !window.workngnHasDrafts()) throw Error();
return true;
"""

@MainActor
private func checkoutSmoke(_ personal: WKWebView, _ delegate: App, _ home: URL, _ mode: String) async throws {
    func evaluate(_ web: WKWebView, _ script: String, _ arguments: [String: Any]) async throws -> Any? {
        try await withCheckedThrowingContinuation { continuation in
            web.callAsyncJavaScript(script, arguments: arguments, in: nil, in: .page) {
                continuation.resume(with: $0)
            }
        }
    }
    func pause() async throws { try await Task.sleep(nanoseconds: 100_000_000) }
    func views(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(views) }
    func checkDraft(_ create: Bool) async throws {
        let script = """
        const field = document.querySelector('.composer textarea');
        if (!field) return false;
        const state = await fetch('/api/workspace').then(r => r.json());
        if (state.projects[0].name !== 'Disposable test' || state.items.length) throw Error();
        if (create) {
          field.value = 'Keep personal draft';
          field.dispatchEvent(new Event('input', {bubbles:true}));
        }
        return field.value === 'Keep personal draft' && window.workngnHasDrafts();
        """
        while try await evaluate(personal, script, ["create": create]) as? Bool != true { try await pause() }
    }

    let item = NSApp.mainMenu!.item(withTitle: "File")!.submenu!.item(withTitle: "Open Git Checkout…")!
    func open(_ folder: String, jobs: Int, connect: Bool = false) async throws -> NSWindow? {
        while !delegate.validateMenuItem(item) || personal.window?.attachedSheet != nil { try await pause() }
        precondition(NSApp.sendAction(item.action!, to: item.target, from: item))
        let sheet = personal.window!.attachedSheet!
        let content = views(sheet.contentView!)
        let path = home.appendingPathComponent(folder).path
        precondition(content.contains { ($0 as? NSTextField)?.stringValue.hasPrefix(path + "\n") == true })
        let popup = content.compactMap { $0 as? NSPopUpButton }.first!
        precondition(popup.indexOfSelectedItem == 0 && popup.numberOfItems == 2)
        let toggle = content.compactMap { $0 as? NSButton }.first { $0.title == "Connect Codex for this checkout" }!
        precondition(toggle.state == .off && toggle.isEnabled)
        if connect { toggle.state = .on }
        if jobs == 2 { popup.selectItem(at: 1) }
        personal.window!.endSheet(sheet, returnCode: jobs == 0 ? .alertFirstButtonReturn : .alertSecondButtonReturn)
        while personal.window?.attachedSheet === sheet { try await pause() }
        if jobs == 0 { return nil }
        if connect {
            while personal.window?.attachedSheet == nil { try await pause() }
            let chooser = personal.window!.attachedSheet!
            let options = views(chooser.contentView!)
            let list = options.compactMap { $0 as? NSPopUpButton }.first!
            precondition(list.numberOfItems == 2 && list.indexOfSelectedItem == 0)
            let pathLabel = options.compactMap { $0 as? NSTextField }.first {
                $0.stringValue == home.appendingPathComponent("alternate").path
            }!
            list.selectItem(at: 1)
            list.sendAction(list.action, to: list.target)
            precondition(pathLabel.stringValue == home.appendingPathComponent("mock").path)
            personal.window!.endSheet(chooser, returnCode: .alertSecondButtonReturn)
            while personal.window?.attachedSheet == nil || personal.window?.attachedSheet === chooser { try await pause() }
            let trust = personal.window!.attachedSheet!
            let labels = views(trust.contentView!).compactMap { ($0 as? NSTextField)?.stringValue }
            precondition(labels.contains { $0.contains(path) && $0.contains(home.appendingPathComponent("mock").path)
                && $0.contains("mac-codex") && $0.contains("charges") })
            let input = views(trust.contentView!).compactMap { $0 as? NSTextField }.first { $0.isEditable }!
            let submit = views(trust.contentView!).compactMap { $0 as? NSButton }.first { $0.title == "Trust and Connect" }!
            precondition(input.stringValue.isEmpty && submit.isEnabled)
            for value in ["0", "10000", "2"] {
                input.stringValue = value
                input.delegate?.controlTextDidChange?(Notification(name: NSControl.textDidChangeNotification, object: input))
                precondition(submit.isEnabled == (value == "2"))
            }
            personal.window!.endSheet(trust, returnCode: .alertSecondButtonReturn)
        }
        while true {
            for window in NSApp.windows where window.title == "Git Review — " + folder {
                if jobs == 1 && folder == "Not a checkout" {
                    if views(window.contentView!).contains(where: {
                        ($0 as? NSTextField)?.stringValue.contains("Choose a regular Git checkout") == true
                    }) { return window }
                } else if let web = window.contentView as? WKWebView, web.url != nil, !web.isLoading {
                    return window
                }
            }
            try await pause()
        }
    }

    if mode == "gitcodex" {
        let profile = home.appendingPathComponent("Library/Application Support/workngn-next/mac-codex")
        let alternate = home.appendingPathComponent("alternate")
        try FileManager.default.copyItem(at: home.appendingPathComponent("mock"), to: alternate)
        try Data("hang".utf8).write(to: profile.appendingPathComponent("testcase"))
        let called = profile.appendingPathComponent("called")
        if FileManager.default.fileExists(atPath: called.path) { try FileManager.default.removeItem(at: called) }
        let window = try await open("Sample checkout", jobs: 1, connect: true)!
        try await gitCodexSmoke(window.contentView as! WKWebView, profile) {
            let next = try await open("Sample checkout", jobs: 1, connect: true)!
            return next.contentView as! WKWebView
        }
        try Data().write(to: home.appendingPathComponent("passed-gitcodex"))
        NSApp.perform(#selector(NSApplication.terminate(_:)), with: nil, afterDelay: 0)
        return
    }
    try await checkDraft(true)
    _ = try await open("Sample checkout", jobs: 0)
    let invalid = try await open("Not a checkout", jobs: 1)!
    invalid.close()
    var accepted = ""
    for jobs in [2, 1] {
        let window = try await open("Sample checkout", jobs: jobs)!
        let web = window.contentView as! WKWebView
        let exercise = """
        const get = selector => document.querySelector(selector);
        async function waitFor(test) {
          for (let n = 0; n < 100; ++n) {
            if (test()) return;
            await new Promise(resolve => setTimeout(resolve, 50));
          }
          throw Error('Missing checkout control');
        }
        const state = () => fetch('/api/state').then(r => r.json());
        const button = name => [...document.querySelectorAll('#ticket button')]
          .find(b => b.textContent === name && !b.disabled);
        const initial = await state();
        if (!initial.desktop || initial.localJobLimit !== jobs || initial.codex?.enabled ||
            window.webkit?.messageHandlers?.workngnOwner || window.webkit?.messageHandlers?.workngnSetup ||
            window.webkit?.messageHandlers?.workngnGitCodex) throw Error();
        if (jobs === 2) {
          await waitFor(() => !get('#create').hidden && !get('#title').readOnly);
          get('#title').value = 'Local checkout test';
          get('#title').dispatchEvent(new Event('input', {bubbles:true}));
          get('#submit').click();
          await waitFor(() => button('Run demo'));
          button('Run demo').click();
          await waitFor(() => button('Accept result'));
          if (!get('#ticket .patch').textContent.includes('docs/tasks/WNG-1.md')) throw Error();
          button('Accept result').click();
          get('#confirm').click();
        }
        await waitFor(() => get('#ticket').innerText.includes('Accepted locally'));
        const text = document.body.innerText;
        if (!text.includes('Offline Git review') || /Off PATH|-codex-|-receipts|-local-jobs/.test(text)) throw Error();
        const tickets = (await state()).tickets;
        if (tickets.length !== 1 || tickets[0].provider !== 'demo' || tickets[0].status !== 'accepted') throw Error();
        return tickets[0].commit;
        """
        let commit = try await evaluate(web, exercise, ["jobs": jobs]) as! String
        precondition(!commit.isEmpty && (jobs == 2 || commit == accepted))
        accepted = commit
        try await checkDraft(false)
        if jobs == 2 {
            window.close()
        } else {
            try await handoffSmoke(web, home) {
                let next = try await open("Sample checkout", jobs: 1)!
                return next.contentView as! WKWebView
            }
            try await checkDraft(false)
        }
    }
    try Data().write(to: home.appendingPathComponent("passed-checkout"))
    // Simulate a menu event outside the active main queue task. AppKit runs
    // a nested event loop while both helpers report termination.
    NSApp.perform(#selector(NSApplication.terminate(_:)), with: nil, afterDelay: 0)
}

@MainActor
private func handoffSmoke(_ first: WKWebView, _ home: URL, reopen: () async throws -> WKWebView) async throws {
    var web = first
    func evaluate(_ script: String, in target: WKWebView? = nil) async throws -> Any? {
        try await withCheckedThrowingContinuation { continuation in
            (target ?? web).callAsyncJavaScript(script, arguments: [:], in: nil, in: .page) {
                continuation.resume(with: $0)
            }
        }
    }
    func pause() async throws { try await Task.sleep(nanoseconds: 100_000_000) }
    func wait(_ condition: String, in target: WKWebView? = nil) async throws {
        for _ in 0..<80 {
            if try await evaluate("return !!(" + condition + ")", in: target) as? Bool == true { return }
            try await pause()
        }
        fatalError("Missing handoff control: " + condition)
    }
    func click(_ action: String) async throws {
        let selector = "document.getElementById('handoff-" + action + "')"
        try await wait(selector + " && !" + selector + ".disabled")
        _ = try await evaluate(selector + ".click()")
        try await pause()
    }
    func confirm(_ action: String, expecting text: String, approve: Bool = true) async throws {
        try await click(action)
        while web.window?.attachedSheet == nil { try await pause() }
        let sheet = web.window!.attachedSheet!
        func views(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(views) }
        let disclosure = views(sheet.contentView!).compactMap { ($0 as? NSTextView)?.string }
        if action == "share" {
            precondition(disclosure.contains { $0.contains(text) && $0.contains("C-1") && $0.contains("M-1")
                && !$0.contains("layout.css") && !$0.contains("overflow") && !$0.contains(home.path) })
        } else {
            precondition(disclosure.contains { $0.contains(text) && $0.contains("layout.css") && $0.contains("WNG-2") })
        }
        web.window!.endSheet(sheet, returnCode: approve ? .alertSecondButtonReturn : .alertFirstButtonReturn)
        while web.window?.attachedSheet != nil { try await pause() }
    }

    func follow(_ selector: String, project: Bool) async throws {
        let old = web
        let window = old.window!
        try await wait("document.querySelector('\(selector)')")
        _ = try await evaluate("setTimeout(() => document.querySelector('\(selector)').click(), 20)")
        for _ in 0..<100 {
            if let next = window.contentView as? WKWebView, next !== old, !next.isLoading, let url = next.url {
                precondition(url.path == (project ? "/workspace" : "/"))
                web = next
                let bridges = try await evaluate("return !!window.webkit?.messageHandlers?.workngnHandoff")
                precondition(bridges as? Bool == !project)
                return
            }
            try await pause()
        }
        fatalError("Checkout navigation failed")
    }
    _ = try await evaluate("""
    const s = await fetch('/api/state').then(r => r.json());
    const direct = window.webkit.messageHandlers.workngnHandoff;
    let blocked = false;
    try {
      await direct.postMessage({workspaceID:s.workspaceID,ticketID:'WNG-1',body:JSON.stringify({action:'preview',path:'layout.css'})});
    } catch { blocked = true }
    if (!blocked) throw Error();
    const workspace = await fetch('/api/workspace').then(r => r.json());
    const post = async (part, data) => {
        const r = await fetch('/api/workspace/' + part, {method:'POST',
            headers:{'Content-Type':'application/json','X-Workspace-ID':workspace.workspaceID},
            body:JSON.stringify(data)});
        if(!r.ok) throw Error();
    };
    await post('projects', {name:'Checkout fixture'});
    await post('messages', {channelID:'C-1',body:'Long menus'});
    await post('messages', {channelID:'C-1',parentID:'M-1',body:'Allow scrolling'});
    await post('items', {messageID:'M-2',projectID:'P-1',title:'Allow scrolling through a long menu',
                        description:'Keep focus visible.',assigneeID:'me'});
    """)
    try await follow(".project-workspace", project: true)
    _ = try await evaluate("location.hash='item/WNG-1'")
    try await wait("document.querySelector('#review-create')")
    _ = try await evaluate("document.querySelector('#review-create').click()")
    try await wait("document.querySelector('#review-open')?.getAttribute('href') === '/#WNG-2'")
    try await follow("#review-open", project: false)
    try await wait("location.hash === '#WNG-2' && document.querySelector('#ticket').textContent.includes('Keep focus visible.')")
    try await click("select") // Cancel the first native picker.
    try await click("select")
    try await wait("document.getElementById('handoff-content')?.textContent === '.menu { overflow: hidden; }\\n'")
    try await confirm("prepare", expecting: "overflow: hidden", approve: false)
    try await confirm("prepare", expecting: "overflow: hidden")
    try await wait("document.getElementById('handoff-review')")
    let folder = try await evaluate("return document.getElementById('handoff-folder').textContent") as! String
    precondition(folder.hasPrefix(home.path + "/Library/Application Support/") && folder.hasSuffix("/files"))
    let copy = URL(fileURLWithPath: folder).appendingPathComponent("layout.css")
    let edited = ".menu { overflow: auto; }\n"
    try Data(edited.utf8).write(to: copy)
    try await confirm("review", expecting: folder)
    try await wait("document.getElementById('handoff-patch')?.textContent.includes('+.menu')")
    try await confirm("accept", expecting: "overflow: auto", approve: false)
    let prior = try await evaluate("return document.getElementById('handoff-commit').textContent") as! String
    try Data(".menu { overflow-y: auto; }\n".utf8).write(to: copy)
    try await confirm("review", expecting: folder)
    try await wait("document.getElementById('handoff-patch')?.textContent.includes('overflow-y: auto')")
    let commit = try await evaluate("return document.getElementById('handoff-commit').textContent") as! String
    precondition(prior != commit && !commit.isEmpty)

    // Another web view has its own data store and no native capability.
    let config = WKWebViewConfiguration()
    config.websiteDataStore = .nonPersistent()
    let observer = WKWebView(frame: web.bounds, configuration: config)
    observer.load(URLRequest(url: web.url!))
    while observer.isLoading || observer.url == nil { try await pause() }
    let denied = try await evaluate("""
    const raw = await fetch('/api/state').then(r => r.text());
    const response = await fetch('/api/tickets/WNG-2/handoff', {
      method:'POST', headers:{'Content-Type':'application/json','X-Workspace-ID':JSON.parse(raw).workspaceID},
      body:JSON.stringify({action:'read'})
    });
    return response.status === 403 && !window.webkit?.messageHandlers?.workngnHandoff &&
      !/layout[.]css|overflow-y: auto|overflow: hidden/.test(raw + document.body.innerText + await response.text());
    """, in: observer)
    precondition(denied as? Bool == true)
    web.window!.close()
    web = try await reopen()
    try await wait("document.getElementById('handoff-patch')?.textContent.includes('overflow-y: auto')")
    let restored = try await evaluate("return document.getElementById('handoff-commit').textContent") as! String
    precondition(restored == commit)
    try await confirm("accept", expecting: commit)
    try await wait("document.getElementById('handoff-heading')?.textContent === 'Accepted locally'")
    let summary = "Project ticket WNG-1 · Git review WNG-2 accepted locally. No merge or push."
    try await confirm("share", expecting: summary, approve: false)
    let count = try await evaluate("return (await fetch('/api/workspace').then(r=>r.json())).messages.length")
    precondition(count as? Int == 2)
    try await confirm("share", expecting: summary)
    try await wait("!document.getElementById('handoff-share') && document.getElementById('review-thread')?.href.includes('M-3')")
    try await follow("#review-thread", project: true)
    try await wait("location.hash.startsWith('#thread/M-1/M-3') && document.body.innerText.includes('Git review WNG-2 accepted locally')")
    let verified = try await evaluate("""
    const raw = await fetch('/api/workspace').then(r => r.text());
    const s = JSON.parse(raw);
    return !/layout[.]css|overflow-y: auto|patchDigest/.test(raw) && s.messages.length === 3 &&
      s.messages[2].body === '\(summary)' && s.messages[2].parentID === 'M-1' &&
      s.items[0].assigneeID === 'me' && s.items[0].status !== 'done' && s.reviews[0].replyID === 'M-3';
    """)
    precondition(verified as? Bool == true)
    web.window!.close()
    web = try await reopen()
    try await follow("#review-item", project: true)
    try await wait("location.hash === '#item/WNG-1' && document.querySelector('[data-review]').textContent.includes('Accepted locally')")
    try await follow("#review-open", project: false)
    try await wait("location.hash === '#WNG-2' && document.getElementById('handoff-heading')?.textContent === 'Accepted locally'")
    try await wait("!document.getElementById('handoff-share') && document.getElementById('handoff-commit')?.textContent === '\(commit)'")

}

@MainActor
private func gitCodexSmoke(_ first: WKWebView, _ profile: URL, reopen: () async throws -> WKWebView) async throws {
    var web = first
    func evaluate(_ script: String) async throws -> Bool {
        let value: Any? = try await withCheckedThrowingContinuation { continuation in
            web.callAsyncJavaScript(script, arguments: [:], in: nil, in: .page) {
                continuation.resume(with: $0)
            }
        }
        return value as? Bool == true
    }
    func pause() async throws { try await Task.sleep(nanoseconds: 100_000_000) }
    func wait(_ condition: String) async throws {
        for _ in 0..<120 {
            if try await evaluate("return !!(" + condition + ")") { return }
            try await pause()
        }
        fatalError("Missing Git Codex control: " + condition)
    }
    func click(_ selector: String) async throws {
        let node = "document.querySelector('" + selector + "')"
        try await wait(node + " && !" + node + ".disabled")
        _ = try await evaluate(node + ".click()")
    }
    func press(_ title: String) async throws {
        let button = "[...document.querySelectorAll('#ticket button')].find(b => !b.disabled && b.textContent === '" + title + "')"
        try await wait(button)
        _ = try await evaluate(button + ".click()")
    }
    func confirm(_ approve: Bool, left: Int = 2, linked: Bool = false, revision: Bool = false) async throws {
        let title = linked ? "Linked menu change" : "Private checkout change"
        let source = revision ? ".ticket { min-width: 0; overflow-wrap: anywhere; }" : ".menu { overflow: hidden; }"
        try await press("Preview request")
        try await wait("document.querySelector('#consent').open")
        let exact = try await evaluate("""
        const text = id => document.getElementById(id).textContent;
        const prompt = JSON.parse(text('prompt'));
        return text('source-text') === '\(source)\\n' &&
          prompt.Content === text('source-text') && prompt.Title === '\(title)' &&
          (!\(revision) || (prompt.RevisionOf === 'WNG-4' && prompt.Feedback === 'Add a focus outline')) &&
          text('source-heading').startsWith('layout.css') && text('instructions').length > 0 &&
          text('consent').includes('test-model') && text('consent').includes('Charges may apply') &&
          document.activeElement.id === 'consent-title';
        """)
        precondition(exact)
        try await wait("document.querySelector('#consent').textContent.includes('\(left) of 2 remaining')")
        try await click("#approve")
        while web.window?.attachedSheet == nil { try await pause() }
        let sheet = web.window!.attachedSheet!
        func views(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(views) }
        let disclosure = views(sheet.contentView!).compactMap { ($0 as? NSTextView)?.string }
        let labels = views(sheet.contentView!).compactMap { ($0 as? NSTextField)?.stringValue }
        precondition(labels.contains { $0.contains("\(left) of 2 remaining") })
        precondition(disclosure.contains { $0.contains(title) && $0.contains("layout.css")
            && $0.contains(source) && !$0.contains("unstaged style") })
        web.window!.endSheet(sheet, returnCode: approve ? .alertSecondButtonReturn : .alertFirstButtonReturn)
        while web.window?.attachedSheet != nil { try await pause() }
    }

    let called = profile.appendingPathComponent("called").path
    try await wait("document.querySelector('#account')?.textContent.includes('Account fingerprint')")
    _ = try await evaluate("location.hash = 'new'")
    try await wait("!document.querySelector('#create').hidden")
    try await click("#codex-choice input")
    _ = try await evaluate("""
    const title = document.querySelector('#title');
    title.value = 'Private checkout change';
    title.dispatchEvent(new Event('input', {bubbles:true}));
    """)
    try await click("#pick-file")
    try await wait("!document.querySelector('#pick-file').disabled")
    try await wait("document.querySelector('#submit').disabled")
    try await click("#pick-file")
    try await click("#submit")
    try await confirm(false)
    try await wait("!document.querySelector('#error').hidden")
    precondition(!FileManager.default.fileExists(atPath: called))
    try await confirm(true)
    while !FileManager.default.fileExists(atPath: called) { try await pause() }
    try await press("Stop run")
    try await wait("document.querySelector('#ticket .failed')")
    try Data("edit".utf8).write(to: profile.appendingPathComponent("testcase"))
    try await confirm(true, left: 1)
    try await wait("document.querySelector('#account').textContent.includes('0 of 2 remaining')")
    try await wait("document.querySelector('#ticket .patch')?.textContent.includes('overflow-wrap: anywhere')")
    try await press("Accept result")
    try await click("#confirm")
    try await wait("document.querySelector('#ticket .accepted')")
    let privateEdit = try await evaluate("""
    const state = await fetch('/api/state').then(r => r.json());
    const text = JSON.stringify(state);
    return !state.codex.unlocked && !('requestLimit' in state.codex) && !('remainingRequests' in state.codex) &&
      !text.includes('Private checkout change') &&
      !text.includes('layout.css') && !text.includes('overflow-wrap: anywhere') &&
      !localStorage.length && !sessionStorage.length && !!window.webkit.messageHandlers.workngnHandoff;
    """)
    precondition(privateEdit)

    // Start a fresh two-request session for a linked edit and its revision.
    func follow(_ selector: String, project: Bool) async throws {
        let old = web
        let window = old.window!
        try await wait("document.querySelector('\(selector)')")
        _ = try await evaluate("setTimeout(() => document.querySelector('\(selector)').click(), 20)")
        for _ in 0..<100 {
            if let next = window.contentView as? WKWebView, next !== old, !next.isLoading, let url = next.url {
                precondition(url.path == (project ? "/workspace" : "/"))
                web = next
                let bridges = try await evaluate("return !!window.webkit?.messageHandlers?.workngnGitCodex")
                precondition(bridges == !project)
                return
            }
            try await pause()
        }
        fatalError("Checkout navigation failed")
    }
    web.window!.close()
    web = try await reopen()
    try FileManager.default.removeItem(atPath: called)
    _ = try await evaluate("""
    const workspace = await fetch('/api/workspace').then(r => r.json());
    const post = async (part, data) => {
        const r = await fetch('/api/workspace/' + part, {method:'POST',
            headers:{'Content-Type':'application/json','X-Workspace-ID':workspace.workspaceID},
            body:JSON.stringify(data)});
        if(!r.ok) throw Error();
    };
    await post('messages', {channelID:'C-1',body:'A narrow menu'});
    await post('messages', {channelID:'C-1',parentID:'M-4',body:'Wrap text'});
    await post('items', {messageID:'M-5',projectID:'P-1',title:'Linked menu change',
                        description:'Wrap the label.',assigneeID:'me'});
    """)
    try await follow(".project-workspace", project: true)
    _ = try await evaluate("location.hash='item/WNG-2'")
    try await click("#review-create")
    try await follow("#review-open", project: false)
    try await wait("location.hash === '#WNG-4'")
    for approve in [false, true] {
        try await click("#review-edit")
        while web.window?.attachedSheet == nil { try await pause() }
        let sheet = web.window!.attachedSheet!
        func views(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(views) }
        let details = views(sheet.contentView!).compactMap { ($0 as? NSTextView)?.string }
        precondition(details.contains { $0.contains("WNG-2") && $0.contains("WNG-4") && $0.contains("layout.css")
            && $0.contains("Linked menu change") && $0.contains("Wrap the label.") && !$0.contains("unstaged style") })
        web.window!.endSheet(sheet, returnCode: approve ? .alertSecondButtonReturn : .alertFirstButtonReturn)
        if !approve { try await wait("!document.querySelector('#review-edit')?.disabled && document.querySelector('#error')?.textContent.includes('Kept the offline')") }
        precondition(!FileManager.default.fileExists(atPath: called))
    }
    try await wait("document.querySelector('#ticket')?.innerText.includes('layout.css')")
    precondition(!FileManager.default.fileExists(atPath: called))
    try await confirm(true, linked: true)
    try await wait("document.querySelector('#ticket .patch')?.textContent.includes('overflow-wrap: anywhere')")
    try await press("Request revision")
    try await wait("document.querySelector('#revise').open")
    _ = try await evaluate("document.querySelector('#feedback').value = 'Add a focus outline'")
    try await click("#request-revision .primary")
    try await wait("location.hash === '#WNG-5'")
    try Data("revision".utf8).write(to: profile.appendingPathComponent("testcase"))
    try await confirm(true, left: 1, linked: true, revision: true)
    try await wait("document.querySelector('#ticket .patch')?.textContent.includes('.ticket:focus-visible')")
    try await wait("document.querySelector('#account').textContent.includes('0 of 2 remaining')")
    try await press("Accept result")
    try await click("#confirm")
    try await wait("document.querySelector('#review-edit-share')")
    web.window!.close()
    web = try await reopen()
    _ = try await evaluate("location.hash='WNG-5'")
    let summary = "Project ticket WNG-2 · Git review WNG-5 accepted locally. No merge or push."
    for share in [false, true] {
        try await click("#review-edit-share")
        while web.window?.attachedSheet == nil { try await pause() }
        let sheet = web.window!.attachedSheet!
        func views(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(views) }
        let disclosure = views(sheet.contentView!).compactMap { ($0 as? NSTextView)?.string }
        precondition(disclosure.contains { $0.contains(summary) && $0.contains("M-4") && $0.contains("M-5")
            && !$0.contains("layout.css") && !$0.contains("outline") })
        web.window!.endSheet(sheet, returnCode: share ? .alertSecondButtonReturn : .alertFirstButtonReturn)
        while web.window?.attachedSheet != nil { try await pause() }
        if !share {
            let untouched = try await evaluate("return (await fetch('/api/workspace').then(r=>r.json())).messages.length === 5")
            precondition(untouched)
        }
    }
    try await wait("!document.querySelector('#review-edit-share') && document.querySelector('#review-thread')?.href.includes('M-6')")
    try await follow("#review-thread", project: true)
    try await wait("location.hash.startsWith('#thread/M-4/M-6') && document.body.innerText.includes('Git review WNG-5 accepted locally')")
    let verified = try await evaluate("""
    const state = await fetch('/api/state').then(r => r.text());
    const raw = await fetch('/api/workspace').then(r => r.text());
    const s = JSON.parse(raw);
    return !/layout[.]css|overflow-wrap|patchDigest|Add a focus outline|test-model|remainingRequests/.test(raw + state) &&
      s.messages.length === 6 && s.messages[5].body === '\(summary)' && s.messages[5].parentID === 'M-4' &&
      s.items[1].assigneeID === 'me' && s.items[1].status !== 'done' &&
      s.reviews.some(r => r.ticketID === 'WNG-5' && r.replyID === 'M-6' && r.itemID === 'WNG-2');
    """)
    precondition(verified)
}
