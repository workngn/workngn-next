import Foundation

@main
struct TeamTests {
    static func main() {
        let origin = "https://stage-abcdefghijklmnopqrstuvwxyz.localhost"
        let path = origin + ":52811/team/"
        let pin = String(repeating: "a9", count: 32)
        precondition(TeamAddress(path, pin) != nil)
        for bad in [origin + ":1000/team/", origin + ":65536/team/", path + "?extra", path + "#extra",
                    path + "\n", path.replacingOccurrences(of: "https:", with: "http:"),
                    path.replacingOccurrences(of: "//", with: "//x@"),
                    path.replacingOccurrences(of: ".localhost", with: ".localhost.invalid"),
                    "https://127.0.0.1:52811/team/"] {
            precondition(TeamAddress(bad, pin) == nil)
        }
        for bad in ["", pin + "\n", String(pin.dropFirst()), pin.uppercased(), "z" + pin.dropFirst()] {
            precondition(TeamAddress(path, bad) == nil)
        }
        print("Local team address and fingerprint checks passed")
    }
}
