import SwiftUI

/// Mirrors `ocluso start --dry-run --json` (never contains a value).
struct StartPlan: Codable, Equatable {
    struct Key: Codable, Identifiable, Hashable {
        var id: String { "\(file):\(line)" }
        var name: String
        var file: String
        var line: Int
        var action: String // move | keep
        var commands: [String]?
        var reason: String?
    }
    struct Server: Codable, Identifiable, Hashable {
        var id: String { "\(file)|\(server)" }
        var server: String
        var file: String
        var keys: [String]?
    }
    var keys: [Key]
    var tools: [String]
    var files: Int?
    var mcp: [Server]?
    var left: [String]? // what else stays, and why

    var moving: [Key] { keys.filter { $0.action == "move" } }
    var servers: [Server] { mcp ?? [] }
    var staying: Int { keys.count - moving.count + (left ?? []).count }
    var isEmpty: Bool { moving.isEmpty && tools.isEmpty && servers.isEmpty }
}

extension TokenStore {
    /// What "Set everything up" does. `start` carries on when one part fails, and warns about it.
    func setUpEverything() async {
        settingUp = true
        defer { settingUp = false }
        let r = await perform(["start", "--yes"], cwd: "/") // "/": no project's .env belongs to this
        let problems = r.ok ? r.stderr.components(separatedBy: "\n").filter { $0.contains("warning: ") }.map { KeyWords.sentence($0.components(separatedBy: "warning: ").last ?? $0) } : [r.message]
        await refreshSetup()
        await refreshReports()
        let shell = ((CLI.childEnv["SHELL"] ?? "zsh") as NSString).lastPathComponent
        if let first = tokens.sorted(by: { ($0.isHealthy ? 0 : 1, $0.name) < ($1.isHealthy ? 0 : 1, $1.name) }).first { Nav.shared.select(.key(first.name)) } // end on a key, not on the next suggestion
        if problems.isEmpty { succeeded("All set. In an open terminal, run: exec \(shell) -l") } else { failed("Not everything worked: " + problems.joined(separator: " ")) }
    }
}

/// What Ocluso can't do, in the places where people decide to rely on it.
struct Seatbelt: View {
    static let text = "A seatbelt, not a wall: a program running as you that really tries can still reach the keychain."
    var body: some View { Text(Self.text).font(.system(size: 12)).foregroundStyle(Theme.soft).fixedSize(horizontal: false, vertical: true) }
}

/// First-time setup on one screen: what was found, and one button that does it all.
struct StartGuide: View {
    var close: (() -> Void)? // in a sheet
    @EnvironmentObject var store: TokenStore
    @State private var plan: StartPlan?
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if let p = plan {
                if p.isEmpty, close == nil {
                    Text("Your tools are connected. Paste your first key to begin.").font(.system(size: 14))
                    TokenForm(mode: .add, embedded: true)
                        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous)).overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(Theme.line))
                } else if p.isEmpty {
                    Text("Everything is set up already.").font(.system(size: 14))
                } else {
                    found(p)
                }
                if p.staying > 0 { staying(p) }
            } else if error == nil {
                HStack(spacing: 8) { ProgressView().controlSize(.small); Text("Looking for keys and tools on this Mac…").foregroundStyle(Theme.soft) }.frame(minHeight: 60)
            }
            if let e = error { InlineError(text: e) }
            HStack(spacing: 8) {
                if let p = plan, !p.isEmpty {
                    Button(store.settingUp ? "Setting up…" : "Set everything up") { Task { await run() } }.buttonStyle(MainButton()).disabled(store.settingUp).keyboardShortcut(close == nil ? nil : .defaultAction)
                    if store.settingUp { ProgressView().controlSize(.small) }
                }
                if plan == nil, error != nil { Button("Try again") { Task { await load() } }.buttonStyle(MainButton()) }
                if store.tokens.isEmpty, plan?.isEmpty == false || error != nil { Button("Just add a key") { store.sheet = .add }.buttonStyle(MainButton(strong: false)).disabled(store.settingUp) }
                if let close { Button(plan?.isEmpty == true ? "Done" : "Cancel", action: close).buttonStyle(MainButton(strong: false)).keyboardShortcut(.cancelAction).disabled(store.settingUp) }
            }
            if plan != nil { Seatbelt() }
            if let p = plan, !p.isEmpty { Text(promise(p)).font(.system(size: 12)).foregroundStyle(Theme.soft).fixedSize(horizontal: false, vertical: true) }
        }
        .font(.system(size: 13)).foregroundStyle(Theme.ink)
        .task { await load() }
        .onChange(of: plan) { _, p in if close == nil { offer(p) } }
        .onDisappear { if close == nil { Nav.shared.firstStep = nil } }
    }

    /// Return and the action bar do the same as the button.
    private func offer(_ p: StartPlan?) {
        guard let p else { Nav.shared.firstStep = nil; return }
        Nav.shared.firstStep = p.isEmpty ? nil : MenuEntry(title: "Set everything up") { [store] in if !store.settingUp { Task { await run() } } }
    }

    private func found(_ p: StartPlan) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            if !p.moving.isEmpty {
                part("key.fill", "\(Fmt.count(p.moving.count, "key")) in your shell files", "Ocluso takes \(p.moving.count == 1 ? "it" : "them") out and gives \(p.moving.count == 1 ? "it" : "each") only to the commands that need it.", p.moving.map { k in k.name + (k.commands.map { " for " + $0.joined(separator: ", ") } ?? "") })
            }
            if !p.tools.isEmpty {
                part("sparkles", p.tools == ["shell"] ? "Your terminal" : "\(p.tools.contains("shell") ? "Your terminal and " : "")\(Fmt.count(p.tools.filter { $0 != "shell" }.count, "AI tool"))", "They can use your keys. Ocluso doesn't show AI tools one, and blocks the usual ways to read it.", p.tools.map { ["shell": "Terminal", "claude": "Claude Code", "codex": "Codex", "cursor": "Cursor"][$0] ?? $0 })
            }
            if !p.servers.isEmpty {
                part("server.rack", "\(Fmt.count(p.servers.count, "MCP server")) with a plain key", "The \(p.servers.count == 1 ? "key moves" : "keys move") into Ocluso. Restart \(p.servers.count == 1 ? "its app" : "their apps") afterwards.", p.servers.map { Outside.shorten($0.server, 40) })
            }
        }
    }

    private func part(_ symbol: String, _ title: String, _ text: String, _ names: [String]) -> some View {
        HStack(alignment: .top, spacing: 14) {
            SymbolMark(symbol: symbol, size: 34)
            VStack(alignment: .leading, spacing: 6) {
                VStack(alignment: .leading, spacing: 1) {
                    Text(title).font(.system(size: 14, weight: .semibold))
                    Text(text).foregroundStyle(Theme.soft).fixedSize(horizontal: false, vertical: true)
                }
                ChipRow(items: Array(names.prefix(8)) + (names.count > 8 ? ["and \(names.count - 8) more"] : []))
            }
        }
    }

    /// Unclear ones are left alone, and it says why.
    private func staying(_ p: StartPlan) -> some View {
        DisclosureGroup {
            VStack(alignment: .leading, spacing: 5) {
                ForEach(p.keys.filter { $0.action != "move" }) { k in Text("\(k.name) in \(Folder.short(k.file)): \(k.reason ?? "")").fixedSize(horizontal: false, vertical: true) }
                ForEach(p.left ?? [], id: \.self) { Text($0).fixedSize(horizontal: false, vertical: true) }
            }
            .foregroundStyle(Theme.soft).textSelection(.enabled).padding(.top, 5)
        } label: { Text("\(p.staying) more \(p.staying == 1 ? "stays where it is" : "stay where they are")").foregroundStyle(Theme.soft) }
        .font(.system(size: 12))
    }

    private func promise(_ p: StartPlan) -> String {
        var s = "Keys go into \(Token.storeLabel(store.defaultStore))"
        if !p.moving.isEmpty { s += " and are checked once with their own provider" }
        return s + "." + ((p.files ?? 0) > 0 ? " This changes \(Fmt.count(p.files ?? 0, "settings file")), and you can undo that with Disconnect." : "")
    }

    private func load() async {
        error = nil
        await CLI.loadPath() // or it would link fewer programs than a terminal has
        let r = await CLI.run(["start", "--dry-run", "--json"], cwd: "/")
        if let d = r.json(StartPlan.self) { plan = d; return }
        // An older CLI has no such report. Its own pieces tell nearly as much.
        await store.refreshSetup()
        let tools = ["shell", "claude", "codex", "cursor"].filter { ![nil, "set up", "n/a"].contains(store.setupStatus[$0]) }
        if store.setupStatus.isEmpty { error = r.message } else { plan = StartPlan(keys: store.rcFindings.map { .init(name: $0.name, file: $0.file, line: $0.line, action: $0.kind == "literal" ? "move" : "keep", reason: "it is set by a command") }, tools: tools) }
    }

    private func run() async {
        await store.setUpEverything()
        if let close { close() } else { await load() }
    }
}

/// The whole window when there are no keys yet.
struct Welcome: View {
    /// How many keys any program can read right now, from `ocluso report`.
    @State private var exposed = 0
    private struct Report: Decodable { var total: Int }
    private var lead: String {
        (exposed > 0 ? "Right now any program on this Mac can read \(exposed == 1 ? "one of your keys" : "\(exposed) of your keys"). With Ocluso, your" : "Your") + " commands get their keys by themselves, and AI agents can use them without being shown one."
    }
    var body: some View {
        Scroll {
            VStack(alignment: .leading, spacing: 18) {
                HStack(spacing: 10) {
                    VStack(alignment: .leading, spacing: 6) {
                        Text("Your keys, out of sight").font(.system(size: 30, weight: .semibold)).tracking(-0.6).accessibilityAddTraits(.isHeader)
                        Text(lead).font(.system(size: 14)).opacity(0.95).frame(maxWidth: 440, alignment: .leading)
                    }
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    Sky(mood: .evening, fraction: 0.32, inset: 24).frame(minWidth: 180, maxWidth: 340)
                }
                .foregroundStyle(.white).padding(.leading, 26).padding(.trailing, 14).frame(height: 150).frame(maxWidth: .infinity)
                .background(SkyBackground(mood: .evening))
                .clipShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 20, style: .continuous).strokeBorder(.white.opacity(0.10)))
                .shadow(color: .black.opacity(0.25), radius: 18, y: 10)
                .task {
                    let r = await CLI.run(["report", "--json"], cwd: "/", timeout: 20)
                    exposed = (r.json(Report.self))?.total ?? 0
                }
                StartGuide().padding(22).frame(maxWidth: .infinity, alignment: .leading).glass(18)
            }
            .padding(.horizontal, 34).padding(.top, 14).padding(.bottom, 30)
            .frame(maxWidth: 860, alignment: .leading).frame(maxWidth: .infinity)
        }
    }
}

struct StartSheet: View {
    @Environment(\.dismiss) private var dismiss
    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            PageHeader(title: "Set up this Mac", text: "") { SymbolMark(symbol: "sun.horizon.fill", size: 40) } action: { EmptyView() }
            StartGuide(close: { dismiss() })
        }
        .padding(22).frame(width: 560).fixedSize(horizontal: false, vertical: true).background(Theme.paper)
    }
}

/// The command-line tool is missing: one command, and the app goes on by itself once it is there.
struct InstallCLI: View {
    @EnvironmentObject var store: TokenStore
    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            SymbolMark(symbol: "terminal.fill", size: 40)
            Text("One thing to install").font(.system(size: 26, weight: .semibold)).tracking(-0.5).foregroundStyle(Theme.ink).accessibilityAddTraits(.isHeader)
            Text("Ocluso works through its command-line tool. Run this in a terminal:").font(.system(size: 14)).foregroundStyle(Theme.ink)
            CommandSnippet(command: "brew install deeajayi/tap/ocluso")
            HStack(spacing: 8) { ProgressView().controlSize(.small); Text("Waiting for it. This page goes on by itself.").font(.system(size: 13)).foregroundStyle(Theme.soft) }
            Text("Any keys you have stored are safe.").font(.system(size: 13)).foregroundStyle(Theme.soft)
        }
        .frame(maxWidth: 440, alignment: .leading).padding(26).glass(18)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .task {
            while !Task.isCancelled {
                if CLI.binaryPath != nil { await store.retry(); return }
                try? await Task.sleep(for: .seconds(2))
            }
        }
    }
}
