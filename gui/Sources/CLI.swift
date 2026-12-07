import Foundation

/// Thin wrapper around the `tokenward` CLI. The GUI never handles a stored
/// value except transiently for copy-to-clipboard; new values typed into the
/// GUI are passed to the CLI on stdin.
enum CLI {
    struct Result {
        let code: Int32
        let stdout: String
        let stderr: String
        var ok: Bool { code == 0 }
        var message: String {
            let s = stderr.trimmingCharacters(in: .whitespacesAndNewlines)
            if !s.isEmpty { return s }
            let o = stdout.trimmingCharacters(in: .whitespacesAndNewlines)
            return o.isEmpty ? "tokenward gave no output (exit code \(code))." : o
        }
    }

    /// Where an installed CLI is looked for, in order.
    static var installPaths: [String] {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        return ["\(home)/.local/bin/tokenward", "/opt/homebrew/bin/tokenward", "/usr/local/bin/tokenward"]
    }

    /// Resolved on every use, so installing the CLI while the app is open works.
    /// Prefers an installed CLI (agent config references that path) over the bundled copy.
    static var binaryPath: String? {
        let bundled = Bundle.main.url(forResource: "tokenward", withExtension: nil)?.path
        return (installPaths + [bundled].compactMap { $0 }).first { FileManager.default.isExecutableFile(atPath: $0) }
    }

    /// Environment for child processes: drop agent markers (the GUI is a human UI).
    static var childEnv: [String: String] {
        var env = ProcessInfo.processInfo.environment
        for k in ["TOKENWARD_AGENT", "CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "CODEX_SANDBOX",
                  "CODEX_SANDBOX_NETWORK_DISABLED", "CODEX_CI", "CODEX_THREAD_ID", "CODEX_MANAGED_BY_NPM",
                  "CURSOR_AGENT", "GEMINI_CLI", "AIDER_MODEL", "OPENCODE", "AMP_AGENT"] {
            env.removeValue(forKey: k)
        }
        if env["SHELL"] == nil { env["SHELL"] = "/bin/zsh" }
        // Apps get a minimal PATH, so custom check commands (aws, gh…) would not be found.
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        var path = (env["PATH"] ?? "/usr/bin:/bin:/usr/sbin:/sbin").split(separator: ":").map(String.init)
        for d in ["/usr/local/bin", "/opt/homebrew/sbin", "/opt/homebrew/bin", "\(home)/.local/bin"] where !path.contains(d) { path.insert(d, at: 0) }
        env["PATH"] = path.joined(separator: ":")
        return env
    }

    /// Starts the CLI without waiting for it. It keeps running if the app dies.
    static func spawn(_ args: [String], stdin: String) {
        guard let exe = binaryPath else { return }
        let p = Process(), inp = Pipe()
        p.executableURL = URL(fileURLWithPath: exe)
        p.arguments = args
        p.environment = childEnv
        p.standardInput = inp
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        guard (try? p.run()) != nil else { return }
        try? inp.fileHandleForWriting.write(contentsOf: Data(stdin.utf8))
        try? inp.fileHandleForWriting.close()
    }

    static func run(_ args: [String], stdin: String? = nil, executable: String? = nil) async -> Result {
        guard let exe = executable ?? binaryPath else {
            return Result(code: 127, stdout: "", stderr: "tokenward CLI not found. Install it (see README) to ~/.local/bin.")
        }
        return await withCheckedContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                let p = Process()
                p.executableURL = URL(fileURLWithPath: exe)
                p.arguments = args
                p.environment = childEnv
                let out = Pipe(), err = Pipe(), inp = Pipe()
                p.standardOutput = out
                p.standardError = err
                p.standardInput = inp
                do { try p.run() } catch {
                    cont.resume(returning: Result(code: 126, stdout: "", stderr: error.localizedDescription))
                    return
                }
                if let s = stdin { inp.fileHandleForWriting.write(Data(s.utf8)) }
                try? inp.fileHandleForWriting.close()
                // Read both pipes concurrently to avoid deadlock on large output.
                var outData = Data(), errData = Data()
                let g = DispatchGroup()
                g.enter(); DispatchQueue.global().async { outData = out.fileHandleForReading.readDataToEndOfFile(); g.leave() }
                g.enter(); DispatchQueue.global().async { errData = err.fileHandleForReading.readDataToEndOfFile(); g.leave() }
                g.wait()
                p.waitUntilExit()
                cont.resume(returning: Result(code: p.terminationStatus,
                                              stdout: String(decoding: outData, as: UTF8.self),
                                              stderr: String(decoding: errData, as: UTF8.self)))
            }
        }
    }
}
