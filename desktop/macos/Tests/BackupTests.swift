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
        let alias = home.appendingPathComponent("alias")
        try fm.createSymbolicLink(at: alias, withDestinationURL: restore)
        reject(alias.appendingPathComponent("personal.json"))
        try save(home, alias.appendingPathComponent("unsafe.json"), .destination)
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
