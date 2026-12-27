import Foundation

// Keep launch diagnostics out of the window. Only the helper's lock response
// identifies another instance. A storage error need not mean damaged data.
enum PersonalStartup {
    case opening, ready(Origin)
    case busy, unavailable, stopped, timeout, loadFailed, missingHelper

    init(line: String?, running: Bool) {
        if let origin = Origin(line ?? ""), running { self = .ready(origin) }
        else if line == "busy" { self = .busy }
        else { self = .unavailable }
    }

    var title: String {
        switch self {
        case .opening, .ready: return "Opening your workspace…"
        case .busy: return "Your workspace is already open"
        case .unavailable: return "Couldn’t open your workspace"
        case .stopped: return "The workspace stopped"
        case .timeout: return "Opening took too long"
        case .loadFailed: return "Couldn’t load the workspace"
        case .missingHelper: return "Workngn couldn’t start"
        }
    }

    var detail: String {
        switch self {
        case .opening, .ready: return "Starting offline on this Mac."
        case .busy: return "Finish your work in the other Workngn window and quit that copy of the app. If you started a local server, close it before trying again."
        case .missingHelper: return "Reopen the complete Workngn Next app from a local folder. If this keeps happening, reinstall the app and keep your workspace files."
        case .unavailable: return "Check that your Mac has free space and the workspace folder is available, then try again."
        case .stopped, .timeout, .loadFailed: return "Try opening your saved work again. Workngn will start offline without connecting an agent."
        }
    }

    var offersCopies: Bool {
        switch self {
        case .unavailable, .stopped, .timeout, .loadFailed: return true
        default: return false
        }
    }
}

enum RecoverySource {
    case backup(URL), existing, empty

    func prepare(home: URL, folder: URL,
                 helper: URL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/workngn")) throws -> WorkspaceBackup.Copy {
        switch self {
        case .existing: return try WorkspaceBackup.verifyCopy(home: home, folder: folder, helper: helper)
        case .backup(let file): return try WorkspaceBackup.restore(home: home, file: file, to: folder, helper: helper)
        case .empty: return try WorkspaceBackup.createEmpty(home: home, to: folder, helper: helper)
        }
    }
}
