// Decodes real `tokenward list --json` and `tokenward log --json` output with
// the GUI's model types. Run: gui/check-contract.sh
import Foundation
let args = CommandLine.arguments
let data = FileHandle.standardInput.readDataToEndOfFile()
do {
    if args.count > 1 && args[1] == "log" {
        let resp = try Fmt.decoder().decode(LogResponse.self, from: data)
        for e in resp.entries.suffix(5) { print(e.event, e.actor, e.via ?? "-", (e.tokens ?? []).joined(separator: ","), e.result ?? "") }
        print("decoded \(resp.entries.count) audit entries")
    } else {
        let resp = try Fmt.decoder().decode(ListResponse.self, from: data)
        for t in resp.tokens { print(t.name, t.provider ?? "-", Fmt.date(t.expires_at), t.health.status) }
        print("decoded \(resp.tokens.count) tokens; attention=\(resp.tokens.filter(\.needsAttention).count)")
    }
} catch {
    print("DECODE FAILED: \(error)"); exit(1)
}
