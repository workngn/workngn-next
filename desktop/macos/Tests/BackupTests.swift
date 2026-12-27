import Darwin
import Foundation

@main struct BackupTests {
    static func main() throws {
        let helper = URL(fileURLWithPath: CommandLine.arguments[1])
        let home = URL(fileURLWithPath: CommandLine.arguments[2])
        let fm = FileManager.default
        let running = try Data(contentsOf: home.appendingPathComponent("running.json"))
        precondition(ProcessInfo.processInfo.environment["HOME"] == home.path)
        let personal = "Library/Application Support/workngn-next/personal"
        let folder = home.appendingPathComponent(personal)
        let original = folder.appendingPathComponent("personal.json")
        let raw = try Data(contentsOf: original)
        let restore = home.appendingPathComponent("restored")
        try fm.createDirectory(at: restore, withIntermediateDirectories: false)
        let target = restore.appendingPathComponent("personal.json")
        func save(_ source: URL, _ destination: URL, _ expected: WorkspaceBackup.Failure? = nil,
                  line: UInt = #line) throws {
            do {
                try WorkspaceBackup.save(home: source, to: destination, helper: helper)
                precondition(expected == nil, "expected failure at line \(line)")
            } catch let error as WorkspaceBackup.Failure {
                precondition(error == expected, "unexpected failure \(error) at line \(line)")
            }
        }
        let sentinel = Data("never export".utf8)
        let profile = folder.deletingLastPathComponent().appendingPathComponent("mac-codex")
        try fm.createDirectory(at: profile, withIntermediateDirectories: false)
        for file in [profile.appendingPathComponent("marker"), folder.appendingPathComponent(".uncommitted"),
                     folder.appendingPathComponent("state.json")] {
            try sentinel.write(to: file, options: .withoutOverwriting)
        }
        func reject(_ file: URL, busy: Bool = false, line: UInt = #line) {
            do {
                _ = try WorkspaceBackup.check(home: home, file: file, helper: helper)
                preconditionFailure("accepted invalid file at line \(line)")
            } catch let failure as WorkspaceBackup.Failure {
                precondition((failure == .busy) == busy)
            } catch { preconditionFailure("unexpected failure at line \(line)") }
        }
        try save(home, target)
        let counts = try WorkspaceBackup.check(home: home, file: target, helper: helper)
        precondition(counts == .init(messages: 5, tickets: 1, decisions: 1))
        let destination = home.appendingPathComponent("Workngn-Restored-00000000-0000-4000-8000-000000000001")
        var created: WorkspaceBackup.Copy?
        func restoreCopy(_ file: URL, to path: URL, expect failure: WorkspaceBackup.Failure? = nil,
                         line: UInt = #line) throws {
            do {
                let actual = try WorkspaceBackup.restore(home: home, file: file, to: path, helper: helper)
                created = actual
                precondition(failure == nil && actual.counts == counts, "unexpected restore at line \(line)")
            } catch let error as WorkspaceBackup.Failure {
                precondition(error == failure, "unexpected restore failure \(error) at line \(line)")
            }
        }
        let start = DispatchTime.now()
        try restoreCopy(target, to: destination)
        let elapsed = DispatchTime.now().uptimeNanoseconds - start.uptimeNanoseconds
        print("Validated personal restore in \(elapsed / 1_000_000) ms")
        try restoreCopy(target, to: destination, expect: .exists)
        let reopened = try WorkspaceBackup.verifyCopy(home: home, folder: destination, helper: helper)
        precondition(reopened.counts == counts && created == reopened)
        func refuseOpen(_ folder: URL) {
            precondition((try? WorkspaceBackup.verifyCopy(home: home, folder: folder, helper: helper)) == nil)
        }
        refuseOpen(restore)
        precondition(chmod(destination.path, 0o755) == 0)
        refuseOpen(destination)
        precondition(chmod(destination.path, 0o700) == 0)
        let restored = destination.appendingPathComponent("personal.json")
        let contents = try fm.contentsOfDirectory(atPath: destination.path)
        let copy = try Data(contentsOf: restored)
        var permissions = stat()
        precondition(copy == raw && contents == ["personal.json"])
        precondition(stat(restored.path, &permissions) == 0 && permissions.st_mode & 0o777 == 0o600)
        precondition(stat(destination.path, &permissions) == 0 && permissions.st_mode & 0o777 == 0o700)
        let another = home.appendingPathComponent("Workngn-Restored-00000000-0000-4000-8000-000000000002")
        try restoreCopy(original, to: another, expect: .destination)
        try restoreCopy(home.appendingPathComponent("running.json"), to: another, expect: .busy)
        try restoreCopy(target, to: profile.appendingPathComponent(another.lastPathComponent), expect: .destination)
        precondition(!fm.fileExists(atPath: another.path))
        reject(original)
        reject(home.appendingPathComponent("running.json"), busy: true)
        reject(home.appendingPathComponent("missing.json"))
        let oversized = home.appendingPathComponent("oversized.json")
        try raw.write(to: oversized, options: .withoutOverwriting)
        precondition(chmod(oversized.path, 0o600) == 0)
        precondition(truncate(oversized.path, (128 << 20) + 1) == 0)
        reject(oversized)
        try save(home, target, .exists)
        try save(home, profile.appendingPathComponent("unsafe.json"), .destination)
        try save(home, folder.appendingPathComponent("unsafe.json"), .destination)
        let existing = home.appendingPathComponent("existing.json")
        try sentinel.write(to: existing, options: .withoutOverwriting)
        try save(home, existing, .exists)
        let link = home.appendingPathComponent("link.json")
        try fm.createSymbolicLink(at: link, withDestinationURL: existing)
        try save(home, link, .exists)
        reject(link)
        try restoreCopy(existing, to: another, expect: .invalidSource)
        try restoreCopy(link, to: another, expect: .invalidSource)
        try fm.createSymbolicLink(at: another, withDestinationURL: destination)
        try restoreCopy(target, to: another, expect: .exists)
        refuseOpen(another)
        let unchanged = try Data(contentsOf: restored)
        precondition(unchanged == raw)
        try raw.write(to: restored, options: .atomic)
        precondition(chmod(restored.path, 0o600) == 0)
        let replaced = try WorkspaceBackup.verifyCopy(home: home, folder: destination, helper: helper)
        precondition(replaced.counts == reopened.counts && replaced != reopened)
        let alias = home.appendingPathComponent("alias")
        try fm.createSymbolicLink(at: alias, withDestinationURL: restore)
        reject(alias.appendingPathComponent("personal.json"))
        try save(home, alias.appendingPathComponent("unsafe.json"), .destination)
        try restoreCopy(target, to: alias.appendingPathComponent(another.lastPathComponent), expect: .destination)
        let failed = try fm.contentsOfDirectory(atPath: home.path)
        precondition(!failed.contains { $0.hasPrefix(".workngn-restore-") })
        let scratch = home.appendingPathComponent("fixtures")
        let invalid = scratch.appendingPathComponent(personal)
        try fm.createDirectory(at: invalid, withIntermediateDirectories: true)
        let input = invalid.appendingPathComponent("personal.json")
        let absent = restore.appendingPathComponent("absent.json")
        try save(scratch, absent, .empty)
        let linked = home.appendingPathComponent("linked-home")
        try fm.createSymbolicLink(at: linked, withDestinationURL: home)
        try save(linked, absent, .invalidSource)
        try fm.createSymbolicLink(at: input, withDestinationURL: original)
        try save(scratch, absent, .invalidSource)
        try fm.removeItem(at: input)
        for bytes in [Data(), sentinel, running, raw] {
            try bytes.write(to: input)
            precondition(chmod(input.path, bytes == raw ? 0o644 : 0o600) == 0)
            reject(input, busy: bytes == running)
            try save(scratch, absent, bytes == running ? .busy : .invalidSource)
        }
        precondition(chmod(input.path, 0o600) == 0)
        try fm.linkItem(at: input, to: scratch.appendingPathComponent("other"))
        try save(scratch, absent, .invalidSource)
        reject(input)
        let exported = try Data(contentsOf: target)
        let untouched = try Data(contentsOf: existing)
        let files = try fm.contentsOfDirectory(atPath: restore.path)
        var info = stat()
        precondition(stat(target.path, &info) == 0 && info.st_mode & 0o777 == 0o600)
        precondition(exported == raw && untouched == sentinel && files == ["personal.json"])
    }
}
