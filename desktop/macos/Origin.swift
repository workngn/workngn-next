import Foundation

// Accept only the single launch line written by our own -desktop child.
// Parsing the port first also rules out credentials, redirects and host aliases.
struct Origin {
    let url: URL

    init?(_ line: String) {
        let prefix = "http://127.0.0.1:"
        guard line.hasPrefix(prefix), line.hasSuffix("/"),
              let port = UInt16(line.dropFirst(prefix.count).dropLast()), port != 0,
              line == prefix + String(port) + "/", let url = URL(string: line) else { return nil }
        self.url = url
    }

    // The document can veto opening, but only the helper supplies the URL.
    func browserURL(for document: URL?) -> URL? {
        permits(document) ? url : nil
    }

    func permits(_ destination: URL?) -> Bool {
        guard let value = destination?.absoluteString else { return false }
        return value == url.absoluteString || value.hasPrefix(url.absoluteString + "#")
    }
}

func launchLine(_ file: FileHandle) -> String? {
    var line = Data()
    while line.count <= 64 {
        guard let chunk = try? file.read(upToCount: 1), let byte = chunk.first else { return nil }
        if byte == 10 { return String(data: line, encoding: .ascii) }
        line.append(byte)
    }
    return nil
}
