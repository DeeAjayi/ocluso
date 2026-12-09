import SwiftUI

/// Every place on this Mac that still holds a key as plain text, each with its own way out.
/// The Clean up page.
struct PlainPage: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @ObservedObject private var logins = Logins.shared

    private struct Place: Identifiable {
        let id: String
        let symbol: String
        let title: String
        let detail: String
        let keys: [String]
        var what = ""
        var note = ""
        let button: String
        var open: (@MainActor () -> Void)? // more about it
        let run: @MainActor () -> Void
    }

    private var places: [Place] {
        var out: [Place] = []
        let rc = store.rcFindings
        if !rc.isEmpty {
            let files = Set(rc.map { Folder.short($0.file) }).sorted()
            out.append(Place(id: "rc", symbol: "terminal.fill", title: "Shell files", detail: files.joined(separator: ", "), keys: rc.map(\.name),
                             note: "Every program you start gets these, agents included.", button: "Move") { [store] in store.sheet = .importRC })
        }
        for (folder, files) in store.envFiles.sorted(by: { $0.key < $1.key }) {
            for f in files {
                let plain = f.plain ?? []
                guard !plain.isEmpty else { continue }
                let movable = plain.contains { ($0.reason ?? "").isEmpty }
                let name = (f.file as NSString).lastPathComponent
                out.append(Place(id: "env-" + f.file, symbol: "doc.text.fill", title: "\(name) in \(Folder.name(folder))", detail: Folder.short(folder), keys: plain.map(\.var),
                                 note: f.in_git == true ? "Git has this file, so its history keeps the old keys." : "", button: movable && store.canConvert ? "Convert" : "Show",
                                 open: { [nav] in nav.open(.folder(folder)) }) { [store, nav] in
                    if movable, store.canConvert { store.sheet = .convert(URL(fileURLWithPath: Folder.full(f.file))) } else { nav.open(.folder(folder)) }
                })
            }
        }
        for s in store.integrations?.mcp_servers ?? [] where s.status == "exposed" {
            out.append(Place(id: "mcp-" + s.id, symbol: "server.rack", title: "\(s.title), an MCP server" + (s.appName.map { " in \($0)" } ?? ""), detail: s.file.map(Folder.short) ?? "", keys: s.keys ?? [],
                             note: s.in_git == true ? "Git has this file, so its history keeps the old key." : "", button: s.move != nil ? "Move the key" : "Show",
                             open: { [nav] in nav.open(.server(s.id)) }) { [store, nav] in
                if s.move != nil { store.sheet = .moveMCP(s) } else { nav.open(.server(s.id)) }
            })
        }
        for f in store.looseFiles where !CleanUp.lists(f) {
            out.append(Place(id: "file-" + f.path, symbol: KeyFileInfo.symbol(f.kind), title: f.file, detail: Folder.short(f.path), keys: [], what: f.label,
                             note: f.stored.map { "Also in Ocluso as \($0), so this copy can go." } ?? (f.isSSH ? "Any program can copy it. Kept in Ocluso, ssh and git work as before." : (f.locked == true ? "It has a password of its own, but any program can copy it." : "Any program can read it.")),
                             button: f.isSSH ? "Protect" : "Store") { [store] in store.sheet = .keep(path: f.path, replacing: nil) })
        }
        return out
    }

    var body: some View {
        let all = places
        let ssh = store.looseFiles.filter(CleanUp.lists)
        let left = all.reduce(ssh.count) { $0 + max($1.keys.count, 1) }
        let safe = store.tokens.count
        let taken = logins.open.count
        let share = safe + left == 0 ? 1 : Double(safe) / Double(safe + left)
        Scroll {
            VStack(alignment: .leading, spacing: 18) {
                PageTop(title: taken > 0 ? "\(Fmt.count(taken, "login"))\(left > 0 ? " and \(Fmt.count(left, "key"))" : "") in the open" : left == 0 ? "No key is in plain text" : "\(Fmt.count(left, "key")) still in plain text",
                        text: taken > 0 ? "Any program you start can take \(taken + left == 1 ? "it" : "them"), AI agents included." : left == 0 ? "Every key Ocluso found on this Mac is stored safely." + (store.removedKeys > 0 ? " \(store.removedKeys) taken out of files so far." : "")
                            : "Any program on this Mac can read \(left == 1 ? "it" : "them"), AI agents included.")
                VStack(alignment: .leading, spacing: 6) {
                    GeometryReader { g in HStack(spacing: 0) { Theme.good.frame(width: g.size.width * share); left > 0 ? Theme.warn : Theme.good } }.frame(height: 6).accessibilityHidden(true)
                    HStack { Text("\(safe) in Ocluso").foregroundStyle(Theme.good); Spacer(); if left > 0 { Text("\(left) in files").foregroundStyle(Theme.warn) } }.font(.ui(size: 12, weight: .medium)).monospacedDigit()
                }
                LoginsCard()
                if !all.isEmpty {
                    if !logins.all.isEmpty { Heading(text: "Keys in files").padding(.bottom, -10) }
                    VStack(spacing: 0) { ForEach(Array(all.enumerated()), id: \.element.id) { i, p in if i > 0 { Hairline() }; row(i + 1, p) } }.card()
                }
                if !ssh.isEmpty { SSHKeyGroups(keys: ssh) }
                if !store.watchDownloads {
                    HStack(spacing: 10) {
                        Text("Keys also arrive as downloads. Ocluso can watch that folder and offer to store them. macOS asks you once.").font(.ui(size: 12.5)).foregroundStyle(Theme.soft).fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 0)
                        Button("Watch Downloads") { store.watchDownloads = true }.buttonStyle(PillButton())
                    }
                    .padding(14).card()
                }
                if all.isEmpty, ssh.isEmpty {
                    Button("Look again") { Task { await store.refreshSetup(); await store.refreshReports() } }.buttonStyle(MainButton(strong: false)).disabled(store.busy)
                } else if all.contains(where: { $0.id == "rc" || $0.id.hasPrefix("mcp-") }) {
                    HStack(spacing: 8) {
                        Text("In a terminal, shell files and MCP servers in one go:").font(.ui(size: 12.5)).foregroundStyle(Theme.faint)
                        Text("ocluso start").font(.ui(size: 12, design: .monospaced)).foregroundStyle(Theme.soft).textSelection(.enabled)
                    }
                    .padding(.top, 2)
                }
            }
            .page()
        }
        .safeAreaInset(edge: .bottom, spacing: 0) { CleanUpBar() }
        .onDisappear { CleanUp.shared.leave() }
    }

    private func row(_ n: Int, _ p: Place) -> some View {
        HStack(alignment: .top, spacing: 10) {
            SymbolMark(symbol: p.symbol)
            VStack(alignment: .leading, spacing: 7) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(p.title).font(.ui(size: 13, weight: .semibold)).foregroundStyle(Theme.ink).lineLimit(2)
                    Text(p.what.isEmpty ? Fmt.count(max(p.keys.count, 1), "key") : p.what).font(.ui(size: 12)).foregroundStyle(Theme.warn).fixedSize()
                }
                if !p.detail.isEmpty { Text(p.detail).font(.ui(size: 12, design: .monospaced)).foregroundStyle(Theme.soft).lineLimit(1).truncationMode(.middle).help(p.detail) }
                if !p.keys.isEmpty { ChipRow(items: Array(p.keys.prefix(8)) + (p.keys.count > 8 ? ["+\(p.keys.count - 8)"] : [])) }
                if !p.note.isEmpty { Text(p.note).font(.ui(size: 12.5)).foregroundStyle(Theme.soft).fixedSize(horizontal: false, vertical: true) }
            }
            Spacer(minLength: 10)
            VStack(alignment: .trailing, spacing: 8) {
                Button(p.button, action: p.run).buttonStyle(MainButton(strong: n == 1 && logins.open.isEmpty)).disabled(store.loadState == .cliMissing)
                if let open = p.open, p.button != "Show" { Button("Details", action: open).buttonStyle(LinkButton()) }
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .contain)
    }
}
