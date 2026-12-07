import SwiftUI

/// Every place on this Mac that still holds a key as plain text, each with its own way out.
/// Opened from "Clean up" and from the ring on Home.
struct PlainPage: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @Environment(\.colorScheme) private var scheme

    private struct Place: Identifiable {
        let id: String
        let symbol: String
        let title: String
        let detail: String
        let keys: [String]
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
        return out
    }

    var body: some View {
        let all = places
        let left = all.reduce(0) { $0 + max($1.keys.count, 1) }
        let safe = store.tokens.count
        let share = safe + left == 0 ? 1 : Double(safe) / Double(safe + left)
        Scroll {
            VStack(alignment: .leading, spacing: 18) {
                HStack(spacing: 18) {
                    ZStack {
                        Circle().stroke(left > 0 ? Theme.warn.opacity(0.28) : Theme.line, lineWidth: 8)
                        Circle().trim(from: 0, to: share).stroke(Theme.button(scheme), style: StrokeStyle(lineWidth: 8, lineCap: .round)).rotationEffect(.degrees(-90))
                        Text("\(Int((share * 100).rounded()))%").font(.system(size: 15, weight: .bold, design: .rounded)).monospacedDigit().foregroundStyle(Theme.ink)
                    }
                    .frame(width: 68, height: 68).accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 5) {
                        Text(left == 0 ? "No key is in plain text" : "\(Fmt.count(left, "key")) still in plain text").font(.system(size: 26, weight: .semibold)).tracking(-0.5).foregroundStyle(Theme.ink).accessibilityAddTraits(.isHeader)
                        Text(left == 0 ? "Every key Ocluso found on this Mac is stored safely." + (store.removedKeys > 0 ? " \(store.removedKeys) taken out of files so far." : "")
                             : "Any program on this Mac can read \(left == 1 ? "it" : "them"), AI agents included. Take one place at a time: you see every change first, and your commands keep working.")
                            .font(.system(size: 13.5)).foregroundStyle(Theme.soft).lineSpacing(2).fixedSize(horizontal: false, vertical: true)
                    }
                    Spacer(minLength: 0)
                }
                .padding(.top, 6)
                ForEach(Array(all.enumerated()), id: \.element.id) { i, p in row(i + 1, p) }
                if all.isEmpty {
                    Button("Look again") { Task { await store.refreshSetup(); await store.refreshReports() } }.buttonStyle(MainButton(strong: false)).disabled(store.busy)
                } else {
                    HStack(spacing: 8) {
                        Text("In a terminal, all of it in one go:").font(.system(size: 12.5)).foregroundStyle(Theme.faint)
                        Text("ocluso start").font(.system(size: 12, design: .monospaced)).foregroundStyle(Theme.soft).textSelection(.enabled)
                    }
                    .padding(.top, 2)
                }
            }
            .padding(.horizontal, 34).padding(.top, 10).padding(.bottom, 30)
            .frame(maxWidth: 900, alignment: .leading).frame(maxWidth: .infinity)
        }
    }

    private func row(_ n: Int, _ p: Place) -> some View {
        HStack(alignment: .top, spacing: 14) {
            SymbolMark(symbol: p.symbol, tint: Theme.warn, size: 36)
            VStack(alignment: .leading, spacing: 7) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(p.title).font(.system(size: 14.5, weight: .semibold)).foregroundStyle(Theme.ink).lineLimit(2)
                    Text(Fmt.count(max(p.keys.count, 1), "key")).font(.system(size: 12)).foregroundStyle(Theme.warn).fixedSize()
                }
                if !p.detail.isEmpty { Text(p.detail).font(.system(size: 12, design: .monospaced)).foregroundStyle(Theme.soft).lineLimit(1).truncationMode(.middle).help(p.detail) }
                if !p.keys.isEmpty { ChipRow(items: Array(p.keys.prefix(8)) + (p.keys.count > 8 ? ["+\(p.keys.count - 8)"] : [])) }
                if !p.note.isEmpty { Text(p.note).font(.system(size: 12.5)).foregroundStyle(Theme.soft).fixedSize(horizontal: false, vertical: true) }
            }
            Spacer(minLength: 10)
            VStack(alignment: .trailing, spacing: 8) {
                Button(p.button, action: p.run).buttonStyle(MainButton(strong: n == 1)).disabled(store.loadState == .cliMissing)
                if let open = p.open, p.button != "Show" { Button("Details", action: open).buttonStyle(.plain).font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.accent) }
            }
        }
        .padding(18)
        .frame(maxWidth: .infinity, alignment: .leading)
        .glass(18, tint: n == 1 ? Theme.warn : nil, lifted: n == 1)
        .accessibilityElement(children: .contain)
    }
}
