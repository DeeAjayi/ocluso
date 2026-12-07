import AppKit

/// Text other people wrote: names of MCP servers and folders, commands, reasons.
/// It must stay one piece of text and never look like the app talking.
enum Outside {
    /// Control characters, invisible characters and ones that change the reading direction.
    static func isTrick(_ u: Unicode.Scalar) -> Bool {
        switch u.value {
        case 0x00..<0x20, 0x7F..<0xA0, 0xAD, 0x61C, 0x180E, 0x200B...0x200F, 0x2028...0x202E, 0x2060...0x206F, 0xFEFF, 0xFFF9...0xFFFB, 0xE0000...0xE007F: return true
        default: return false
        }
    }

    /// Cleans every string in JSON from the CLI: line breaks become a visible
    /// mark, other tricks a replacement character. Works on the bytes, because a
    /// month of activity is megabytes. Not for `list`, whose text goes back to
    /// the CLI when a key is edited.
    static func json(_ s: String) -> Data {
        var out = Data(capacity: s.utf8.count)
        var inString = false
        var it = s.unicodeScalars.makeIterator()
        while let u = it.next() {
            if !inString {
                if u == "\"" { inString = true }
                if u.isASCII { out.append(UInt8(u.value)) } else { out.append(contentsOf: String(u).utf8) }
                continue
            }
            switch u {
            case "\"":
                inString = false
                out.append(0x22)
            case "\\":
                guard let e = it.next() else { return out }
                switch e {
                case "n", "r": out.append(contentsOf: "⏎".utf8)
                case "t": out.append(0x20)
                case "b", "f": out.append(contentsOf: "\u{FFFD}".utf8)
                case "u":
                    let hex = String(String.UnicodeScalarView((0..<4).compactMap { _ in it.next() }))
                    let code = UInt32(hex, radix: 16) ?? 0
                    if let x = Unicode.Scalar(code), isTrick(x) { out.append(contentsOf: (code == 0x2028 || code == 0x2029 ? "⏎" : "\u{FFFD}").utf8) } else { out.append(contentsOf: "\\u\(hex)".utf8) }
                default: out.append(contentsOf: "\\\(e)".utf8)
                }
            default:
                if u.value >= 0x20, u.value < 0x7F { out.append(UInt8(u.value)) } else { out.append(contentsOf: (isTrick(u) ? "\u{FFFD}" : String(u)).utf8) }
            }
        }
        return out
    }

    /// For text that did not come as JSON, such as error messages. Line breaks may stay.
    static func text(_ s: String, lines: Bool = false, max: Int = 600) -> String {
        var v = String.UnicodeScalarView()
        for u in s.unicodeScalars { v.append(isTrick(u) ? (u == "\n" ? (lines ? u : "⏎") : (u == "\t" ? " " : "\u{FFFD}")) : u) }
        return shorten(String(v), max)
    }

    /// A name inside one of our sentences: short, and in quotes unless it is a plain word or path.
    static func name(_ s: String, max: Int = 40) -> String {
        let t = shorten(text(s), max)
        return t.range(of: #"^[\p{L}\p{N}~/._@:+-]+$"#, options: .regularExpression) != nil ? t : "“\(t.replacingOccurrences(of: "“", with: "'").replacingOccurrences(of: "”", with: "'"))”"
    }

    /// Keeps both ends, because the end of a path matters most.
    static func shorten(_ s: String, _ max: Int) -> String { s.count <= max ? s : "\(s.prefix(max / 2))…\(s.suffix(max / 2 - 1))" }
}

extension CLI.Result {
    /// The CLI's JSON answer, cleaned. nil if it isn't one.
    func json<T: Decodable>(_ type: T.Type = T.self) -> T? { try? Fmt.decoder().decode(T.self, from: Outside.json(stdout)) }
}

/// Tells a key from a name or a search, without asking anyone. A bit stricter
/// than the CLI's own check, which has the last word.
enum KeyShape {
    private static let known = #"^(gh[pousr]_|github_pat_|gl[a-z]{2,4}-|sk-|sk_|rk_|pk_|npm_|hf_|xox[a-z]|AKIA|ASIA|AIza|eyJ|r8_|gsk_|xai-|SG\.|lin_api_|ntn_|figd_|PMAK-|sntry|dop_v1_|vc[a-z]_|-----BEGIN)"#

    static func matches(_ s: String) -> Bool {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.hasPrefix("-----BEGIN") { return true }
        guard !t.contains(" ") else { return false }
        let runs = t.split { !$0.isASCII || !($0.isLetter || $0.isNumber) }
        let isKnown = t.range(of: known, options: .regularExpression) != nil
        return runs.contains { r in
            let digit = r.contains(where: \.isNumber), letter = r.contains(where: \.isLetter)
            return isKnown ? (r.count >= 20 || r.count >= 16 && digit) : r.count >= 24 && digit && letter
        }
    }
}

/// Remembers that a field was filled by a paste, so the key can be taken off the
/// clipboard once it is stored. Never reads the clipboard.
struct PasteWatch {
    private var count: Int?
    @MainActor mutating func changed(from old: String, to new: String) {
        if new.count - old.count >= 8 { count = Clipboard.board.changeCount } else if new.isEmpty { count = nil }
    }
    /// Clears the clipboard if nothing else was copied since the paste.
    @MainActor mutating func clear() {
        if let c = count, c == Clipboard.board.changeCount { Clipboard.board.clearContents() }
        count = nil
    }
}
