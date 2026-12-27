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
        var original = stat()
        guard fstat(input, &original) == 0, original.st_mode & S_IFMT == S_IFREG,
              original.st_uid == geteuid(), original.st_mode & 0o077 == 0, original.st_nlink == 1,
              original.st_size > 0, original.st_size <= 128 << 20 else { throw Failure.invalidSource }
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

    private static func validate(_ fd: Int32, helper: URL) throws {
        let process = Process()
        process.executableURL = helper
        process.arguments = ["-validate-personal-backup"]
        process.environment = [:]
        process.standardInput = FileHandle(fileDescriptor: fd, closeOnDealloc: false)
        process.standardOutput = FileHandle.nullDevice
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
