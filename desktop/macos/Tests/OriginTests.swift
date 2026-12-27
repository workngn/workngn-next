import Foundation

@main
struct OriginTests {
    static func main() throws {
        let base = "http://127.0.0.1:4321/"
        let launch = Origin(base)!
        for value in ["http://127.0.0.1:0/", "http://127.0.0.1:65536/", "http://127.0.0.1:04321/",
                      "https://127.0.0.1:4321/", "http://localhost:4321/", "http://x@127.0.0.1:4321/",
                      "http://127.0.0.1:4321@other.invalid/", "http://127.0.0.1:4322/not-root",
                      "file:///tmp/index.html", base + "api/state", base + "?x", base + "\n", "busy", ""] {
            precondition(Origin(value) == nil)
            precondition(!launch.permits(URL(string: value)))
        }
        precondition(launch.permits(URL(string: base)))
        precondition(launch.permits(URL(string: base + "#item/WNG-1")))
        precondition(!launch.permits(URL(string: "http://127.0.0.1:4322/")))
        for value in [base + "\n", "busy\n", String(repeating: "x", count: 65) + "\n", base] {
            let pipe = Pipe()
            try pipe.fileHandleForWriting.write(contentsOf: Data(value.utf8))
            try pipe.fileHandleForWriting.close()
            let line = launchLine(pipe.fileHandleForReading)
            precondition(line == (value.hasSuffix("\n") && value.count <= 65 ? String(value.dropLast()) : nil))
        }
        print("Loopback and launch pipe tests passed")
    }
}
