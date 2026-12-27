import Darwin
import Foundation

enum WorkspaceBackup {
    enum Failure: Error { case empty, busy, invalidSource, exists, destination }

    // Called off the main thread by the native menu. The app commits with
    // rename, so an open descriptor pins a complete revision during later saves.
    static func save(home: URL, to file: URL,
                     helper: URL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/workngn")) throws {
        let support = home.appendingPathComponent("Library/Application Support/workngn-next")
        let root = open(support.path, O_DIRECTORY | O_NOFOLLOW_ANY | O_CLOEXEC)
        guard root >= 0 else { throw errno == ENOENT ? Failure.empty : Failure.invalidSource }
        defer { close(root) }
        let input = openat(root, "personal/personal.json", O_RDONLY | O_NOFOLLOW_ANY | O_NONBLOCK | O_CLOEXEC)
        guard input >= 0 else { throw errno == ENOENT ? Failure.empty : Failure.invalidSource }
        defer { close(input) }
        let original = try inspect(input)
        try validate(input, helper: helper)

        guard file.isFileURL, (file.host ?? "").isEmpty, file.pathExtension == "json",
              !file.pathComponents.contains("..") else { throw Failure.destination }
        let folder = open(file.deletingLastPathComponent().path, O_DIRECTORY | O_NOFOLLOW_ANY | O_CLOEXEC)
        guard folder >= 0 else { throw Failure.destination }
        defer { close(folder) }
        try outsideSupport(folder, root)
        let name = ".workngn-backup-" + UUID().uuidString
        let output = openat(folder, name, O_RDWR | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, mode_t(0o600))
        guard output >= 0 else { throw Failure.destination }
        var published = false
        defer {
            close(output)
            if !published { unlinkat(folder, name, 0) }
        }
        // Clear any ACL inherited from the chosen folder before copying data.
        guard let acl = acl_init(1) else { throw Failure.destination }
        defer { acl_free(UnsafeMutableRawPointer(acl)) }
        var saved = stat()
        guard acl_set_fd_np(output, acl, ACL_TYPE_EXTENDED) == 0,
              fchmod(output, 0o600) == 0, fstat(output, &saved) == 0,
              saved.st_uid == geteuid(), saved.st_mode & 0o777 == 0o600,
              lseek(input, 0, SEEK_SET) == 0,
              fcopyfile(input, output, nil, copyfile_flags_t(COPYFILE_DATA)) == 0,
              fsync(output) == 0 else { throw Failure.destination }

        var current = stat()
        guard fstat(input, &current) == 0, current.st_size == original.st_size,
              current.st_mtimespec.tv_sec == original.st_mtimespec.tv_sec,
              current.st_mtimespec.tv_nsec == original.st_mtimespec.tv_nsec else { throw Failure.busy }
        var staged = stat()
        guard fstatat(folder, name, &staged, AT_SYMLINK_NOFOLLOW) == 0, sameFile(saved, staged),
              staged.st_nlink == 1, staged.st_size == original.st_size,
              staged.st_mode & 0o777 == 0o600 else { throw Failure.destination }
        guard renameatx_np(folder, name, folder, file.lastPathComponent, UInt32(RENAME_EXCL)) == 0 else {
            throw errno == EEXIST ? Failure.exists : Failure.destination
        }
        published = true
        _ = fsync(folder)
    }

    struct Counts: Decodable, Equatable {
        let messages, tickets, decisions: Int
    }

    static func check(home: URL, file: URL,
                      helper: URL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/workngn")) throws -> Counts {
        try withSource(home: home, file: file) { input in
            try summary(input, helper: helper)
        }
    }

    private static func withSource<T>(home: URL, file: URL, read: (Int32) throws -> T) throws -> T {
        guard file.isFileURL, (file.host ?? "").isEmpty, file.pathExtension.lowercased() == "json",
              !file.pathComponents.contains("..") else { throw Failure.invalidSource }
        let folder = open(file.deletingLastPathComponent().path, O_DIRECTORY | O_NOFOLLOW_ANY | O_CLOEXEC)
        guard folder >= 0 else { throw Failure.invalidSource }
        defer { close(folder) }
        var volume = statfs()
        guard fstatfs(folder, &volume) == 0, volume.f_flags & UInt32(MNT_LOCAL) != 0 else { throw Failure.invalidSource }
        let support = home.appendingPathComponent("Library/Application Support/workngn-next")
        let root = open(support.path, O_DIRECTORY | O_NOFOLLOW_ANY | O_CLOEXEC)
        if root >= 0 {
            defer { close(root) }
            try outsideSupport(folder, root)
        } else if errno != ENOENT { throw Failure.invalidSource }

        // Reject cloud placeholders and special files before opening the selection.
        var selected = stat()
        guard fstatat(folder, file.lastPathComponent, &selected, AT_SYMLINK_NOFOLLOW) == 0,
              selected.st_mode & S_IFMT == S_IFREG, selected.st_flags & UInt32(SF_DATALESS) == 0 else {
            throw Failure.invalidSource
        }
        let input = openat(folder, file.lastPathComponent, O_RDONLY | O_NOFOLLOW_ANY | O_NONBLOCK | O_CLOEXEC)
        guard input >= 0 else { throw Failure.invalidSource }
        defer { close(input) }
        let original = try inspect(input)
        guard sameFile(selected, original) else { throw Failure.busy }
        let result = try read(input)
        var current = stat()
        guard fstatat(folder, file.lastPathComponent, &current, AT_SYMLINK_NOFOLLOW) == 0,
              sameFile(original, current), current.st_size == original.st_size,
              current.st_mtimespec.tv_sec == original.st_mtimespec.tv_sec,
              current.st_mtimespec.tv_nsec == original.st_mtimespec.tv_nsec else { throw Failure.busy }
        return result
    }

    private static func summary(_ input: Int32, helper: URL) throws -> Counts {
        let output = Pipe()
        try validate(input, helper: helper, summary: output)
        guard let data = try output.fileHandleForReading.read(upToCount: 256),
              let counts = try? JSONDecoder().decode(Counts.self, from: data),
              min(counts.messages, counts.tickets, counts.decisions) >= 0 else { throw Failure.invalidSource }
        return counts
    }

    // Counts alone would miss a replacement containing the same number of tickets.
    struct Copy: Equatable {
        let counts: Counts
        fileprivate let device: dev_t
        fileprivate let inode: ino_t
        fileprivate let size: off_t
        fileprivate let seconds, nanos: Int

        fileprivate init(_ counts: Counts, _ info: stat) {
            self.counts = counts
            device = info.st_dev
            inode = info.st_ino
            size = info.st_size
            seconds = info.st_mtimespec.tv_sec
            nanos = info.st_mtimespec.tv_nsec
        }
    }

    static let copyPrefix = "Workngn-Restored-"

    private static func recoveryFolder(_ url: URL) -> Bool {
        let name = url.lastPathComponent
        return url.isFileURL && (url.host ?? "").isEmpty && !url.pathComponents.contains("..")
            && name.hasPrefix(copyPrefix) && UUID(uuidString: String(name.dropFirst(copyPrefix.count))) != nil
    }

    static func verifyCopy(home: URL, folder: URL,
                           helper: URL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/workngn")) throws -> Copy {
        guard recoveryFolder(folder) else { throw Failure.invalidSource }
        let dir = open(folder.path, O_DIRECTORY | O_CLOEXEC | O_NOFOLLOW_ANY)
        guard dir >= 0 else { throw Failure.invalidSource }
        defer { close(dir) }
        var info = stat()
        guard fstat(dir, &info) == 0, info.st_uid == geteuid(), info.st_mode & 0o777 == 0o700 else {
            throw Failure.invalidSource
        }
        return try withSource(home: home, file: folder.appendingPathComponent("personal.json")) { input in
            try Copy(summary(input, helper: helper), inspect(input))
        }
    }

    // Validate the bytes in the new private directory before publishing its
    // name. Neither a failed validation nor a collision replaces existing data.
    static func restore(home: URL, file: URL, to folder: URL,
                        helper: URL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/workngn")) throws -> Copy {
        try publish(home: home, file: file, folder: folder, helper: helper)
    }

    static func createEmpty(home: URL, to folder: URL, helper: URL) throws -> Copy {
        try publish(home: home, file: nil, folder: folder, helper: helper)
    }

    private static func publish(home: URL, file: URL?, folder: URL, helper: URL) throws -> Copy {
        guard recoveryFolder(folder) else { throw Failure.destination }
        let parent = open(folder.deletingLastPathComponent().path, O_DIRECTORY | O_CLOEXEC | O_NOFOLLOW_ANY)
        guard parent >= 0 else { throw Failure.destination }
        defer { close(parent) }
        var volume = statfs(), info = stat()
        guard fstatfs(parent, &volume) == 0, volume.f_flags & UInt32(MNT_LOCAL) != 0,
              fstat(parent, &info) == 0, info.st_uid == geteuid(), info.st_mode & 0o022 == 0 else {
            throw Failure.destination
        }
        let support = home.appendingPathComponent("Library/Application Support/workngn-next")
        let root = open(support.path, O_DIRECTORY | O_NOFOLLOW_ANY | O_CLOEXEC)
        if root >= 0 {
            defer { close(root) }
            try outsideSupport(parent, root)
        } else if errno != ENOENT { throw Failure.destination }

        let stage = ".workngn-restore-" + UUID().uuidString
        guard mkdirat(parent, stage, 0o700) == 0 else { throw Failure.destination }
        var published = false
        defer { if !published { unlinkat(parent, stage, AT_REMOVEDIR) } }
        let dir = openat(parent, stage, O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard dir >= 0 else { throw Failure.destination }
        defer { close(dir) }
        guard let acl = acl_init(1) else { throw Failure.destination }
        defer { acl_free(UnsafeMutableRawPointer(acl)) }
        var created = stat()
        guard acl_set_fd_np(dir, acl, ACL_TYPE_EXTENDED) == 0, fchmod(dir, 0o700) == 0,
              fstat(dir, &created) == 0, created.st_uid == geteuid(), created.st_mode & 0o777 == 0o700
        else { throw Failure.destination }
        let output = openat(dir, "personal.json", O_RDWR | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o600)
        guard output >= 0 else { throw Failure.destination }
        defer {
            close(output)
            if !published { unlinkat(dir, "personal.json", 0) }
        }
        guard acl_set_fd_np(output, acl, ACL_TYPE_EXTENDED) == 0, fchmod(output, 0o600) == 0 else {
            throw Failure.destination
        }
        func validateOutput() throws -> Copy {
            guard fsync(output) == 0, lseek(output, 0, SEEK_SET) == 0 else { throw Failure.destination }
            let pinned = try inspect(output)
            let result = try summary(output, helper: helper)
            var current = stat()
            guard fstatat(dir, "personal.json", &current, AT_SYMLINK_NOFOLLOW) == 0,
                  sameFile(pinned, current), current.st_nlink == 1, current.st_size == pinned.st_size,
                  current.st_mtimespec.tv_sec == pinned.st_mtimespec.tv_sec,
                  current.st_mtimespec.tv_nsec == pinned.st_mtimespec.tv_nsec else { throw Failure.busy }
            return Copy(result, pinned)
        }
        let copy: Copy
        if let file {
            copy = try withSource(home: home, file: file) { input in
                guard fcopyfile(input, output, nil, copyfile_flags_t(COPYFILE_DATA)) == 0 else { throw Failure.destination }
                return try validateOutput()
            }
        } else {
            // A new offline copy uses the same private staging and validator as a restore.
            let empty = #"{"version":1,"repo":"","projects":[],"channels":[],"messages":[],"items":[],"agents":[],"taskResults":[],"checklists":[]}"#
            try FileHandle(fileDescriptor: output, closeOnDealloc: false).write(contentsOf: Data(empty.utf8))
            copy = try validateOutput()
        }
        var current = stat()
        guard fstatat(parent, stage, &current, AT_SYMLINK_NOFOLLOW) == 0,
              sameFile(created, current), fsync(dir) == 0 else { throw Failure.destination }
        guard renameatx_np(parent, stage, parent, folder.lastPathComponent, UInt32(RENAME_EXCL)) == 0 else {
            throw errno == EEXIST ? Failure.exists : Failure.destination
        }
        published = true
        _ = fsync(parent)
        return copy
    }

    private static func inspect(_ input: Int32) throws -> stat {
        var original = stat()
        guard fstat(input, &original) == 0, original.st_mode & S_IFMT == S_IFREG,
              original.st_uid == geteuid(), original.st_mode & 0o077 == 0, original.st_nlink == 1,
              original.st_flags & UInt32(SF_DATALESS) == 0,
              original.st_size > 0, original.st_size <= 128 << 20 else { throw Failure.invalidSource }
        return original
    }

    private static func sameFile(_ lhs: stat, _ rhs: stat) -> Bool {
        lhs.st_dev == rhs.st_dev && lhs.st_ino == rhs.st_ino
    }

    // Compare directory identities even on case-insensitive volumes.
    private static func outsideSupport(_ folder: Int32, _ support: Int32) throws {
        var root = stat()
        guard fstat(support, &root) == 0 else { throw Failure.destination }
        var cursor = dup(folder)
        guard cursor >= 0 else { throw Failure.destination }
        defer { close(cursor) }
        for _ in 0..<256 {
            var child = stat(), parent = stat()
            guard fstat(cursor, &child) == 0, !sameFile(root, child) else { throw Failure.destination }
            let next = openat(cursor, "..", O_DIRECTORY | O_CLOEXEC | O_NOFOLLOW)
            guard next >= 0 else { throw Failure.destination }
            close(cursor)
            cursor = next
            guard fstat(cursor, &parent) == 0 else { throw Failure.destination }
            if sameFile(child, parent) { return }
        }
        throw Failure.destination
    }

    private static func validate(_ fd: Int32, helper: URL, summary: Pipe? = nil) throws {
        let process = Process()
        process.executableURL = helper
        process.arguments = [summary == nil ? "-validate-personal-backup" : "-check-personal-backup"]
        process.environment = [:]
        process.standardInput = FileHandle(fileDescriptor: fd, closeOnDealloc: false)
        if let summary { process.standardOutput = summary } else { process.standardOutput = FileHandle.nullDevice }
        process.standardError = FileHandle.nullDevice
        let done = DispatchSemaphore(value: 0)
        process.terminationHandler = { _ in done.signal() }
        do { try process.run() } catch { throw Failure.invalidSource }
        guard done.wait(timeout: .now() + 15) == .success else {
            if process.isRunning { process.terminate() }
            throw Failure.invalidSource
        }
        guard process.terminationReason == .exit else { throw Failure.invalidSource }
        if process.terminationStatus == 2 { throw Failure.busy }
        guard process.terminationStatus == 0 else { throw Failure.invalidSource }
    }
}
