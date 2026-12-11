import SwiftUI

// The main places besides Keys and Activity: what needs you, who may use what, and the folders that ask for keys.

extension TokenStore {
    /// Approved project files first by state, then folders whose .ocluso.toml nobody approved yet.
    var projects: [ProjectInfo] {
        var out: [String: ProjectInfo] = [:]
        for r in trusted ?? [] where r.config_file != true {
            let env = r.refs != nil
            // The list names the project file itself; the page is about its folder.
            let dir = r.path.hasSuffix("/" + ".ocluso.toml") || env ? (r.path as NSString).deletingLastPathComponent : r.path
            let p = ProjectInfo(path: Folder.short(env ? r.path : dir), kind: env ? "env" : "folder", state: r.state, since: r.trusted_at.flatMap { $0 > Date(timeIntervalSince1970: 0) ? $0 : nil },
                                tokens: r.tokens ?? [], commands: r.commands ?? [])
            out[p.path] = p
        }
        // A folder that declares keys in .ocluso.toml but isn't on the list waits for you.
        for e in places?.tokens ?? [] {
            for pl in e.places ?? [] where pl.declared?.contains("ocluso.toml") == true && !pl.isUnknown {
                let f = Folder.short(pl.folder)
                var p = out[f] ?? ProjectInfo(path: f, state: pl.isGone ? "missing" : "untrusted")
                if !p.tokens.contains(e.name) { p.tokens.append(e.name) }
                for c in pl.commands ?? [] where !p.commands.contains(c) { p.commands.append(c) }
                out[f] = p
            }
        }
        let order = ["untrusted": 0, "changed": 1, "trusted": 2, "missing": 3]
        return out.values.sorted { (order[$0.state] ?? 4, $0.path) < (order[$1.state] ?? 4, $1.path) }
    }

    /// The agents on this Mac, and any others a key names: the columns of the Access page.
    var agentColumns: [String] {
        let here = tools.filter { $0.id != "shell" && $0.status != "not_installed" }.map { Agents.actor(tool: $0.id) }
        var out = here
        for t in tokens { for a in t.agents ?? [] where !out.contains(a) { out.append(a) } }
        return out
    }

    /// Lets one agent use a key, or keeps it out. "Every agent" also covers ones installed later; a list doesn't.
    func toggleAgent(_ a: String, on t: Token) async {
        let all = agentColumns
        var now = Set(all.filter { t.agents?.contains($0) ?? true })
        if now.remove(a) == nil { now.insert(a) }
        let option = now.isEmpty ? ["--no-agents"] : (now == Set(all) ? ["--agents"] : ["--agents=" + all.filter(now.contains).joined(separator: ",")])
        let r = await perform(["edit", t.name] + option)
        if !r.ok { failed(r.message) }
    }
}

// MARK: - Needs you

/// The first page: a list that empties. When it's empty, a line about today.
struct NeedsPage: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let needs = nav.needs
        let asks = needs.filter { if case .ask = $0 { return true }; return false }
        let rest = needs.filter { if case .ask = $0 { return false }; return true }
        let selected = nav.selected
        GeometryReader { g in
            let width = min(g.size.width, S(1120)) - 56
            ScrollViewReader { proxy in
                Scroll {
                    VStack(alignment: .leading, spacing: 14) {
                        PageTop(title: headline(needs), text: sub) {
                            if store.tokens.isEmpty, store.loadState == .loaded { Button("Set up this Mac") { SetupRun.shared.start() }.buttonStyle(MainButton(strong: false)) }
                            else { Button { Task { await store.check() } } label: { Label("Check all", systemImage: "arrow.clockwise") }.buttonStyle(MainButton(strong: false))
                                .disabled(store.busy || store.loadState == .cliMissing).help("Ask every provider whether your keys still work (⇧⌘K)") }
                        }
                        if !store.tokens.isEmpty { HomeTiles(width: min(g.size.width, S(900)) - 56).padding(.bottom, 4) }
                        if let done = store.justAnswered { AskDone(done: done).transition(.opacity) }
                        ForEach(asks) { AskCard(need: $0).id($0.item).transition(.opacity) }
                        if !rest.isEmpty {
                            VStack(spacing: 0) {
                                ForEach(Array(rest.enumerated()), id: \.element.id) { i, n in
                                    if i > 0 { Hairline() }
                                    NeedRow(need: n, first: i == 0 && asks.isEmpty, wide: width > S(620), selected: selected == n.item).id(n.item)
                                }
                            }
                            .card()
                        }
                        if needs.isEmpty, !store.tokens.isEmpty { Today(wide: width > S(560)).padding(.top, 6) }
                    }
                    .page(900)
                    .animation(reduceMotion ? nil : .easeOut(duration: 0.2), value: asks.map(\.id))
                    .animation(reduceMotion ? nil : .easeOut(duration: 0.2), value: store.justAnswered)
                }
                .onChange(of: selected) { _, s in if let s { withAnimation(reduceMotion ? nil : .easeOut(duration: 0.12)) { proxy.scrollTo(s) } } }
            }
        }
    }

    private func headline(_ needs: [Need]) -> String {
        if store.asks.count > 1 { return "\(store.asks.count) agents are waiting for you" }
        if let a = store.asks.first { return "\(a.who) is waiting for you" }
        if store.tokens.isEmpty { return "No keys yet" }
        return needs.isEmpty ? "All clear" : (needs.count == 1 ? "1 thing needs you" : "\(needs.count) things need you")
    }

    private var sub: String {
        let keys = store.tokens
        let bad = keys.filter(\.isInvalid).count
        let works = keys.filter { $0.last_check?.status == "valid" }.count
        if bad > 0 { return bad == 1 ? "1 key stopped working" : "\(bad) keys stopped working" }
        if works == 0 { return "" }
        return works == keys.count ? (works == 1 ? "Your key works" : "All \(works) keys work") : "\(works) of \(Fmt.count(keys.count, "key")) confirmed to work"
    }
}

/// Today in three numbers, with the way to each.
private struct Today: View {
    let wide: Bool
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared

    var body: some View {
        let today = store.tasks.filter { Calendar.current.isDateInToday($0.last) }
        let runs = today.reduce(0) { $0 + $1.used.count }
        let keys = Set(today.flatMap { $0.used.flatMap { $0.tokens ?? [] } }).count
        let folders = Set(today.filter(\.isUse).compactMap(\.folder)).count
        let blocked = today.reduce(0) { $0 + $1.blocked.count }
        let layout = wide ? AnyLayout(HStackLayout(spacing: 10)) : AnyLayout(VStackLayout(spacing: 10))
        VStack(alignment: .leading, spacing: 10) {
            Heading(text: "Today")
            layout {
                tile("\(runs)", runs == 1 ? "command used a key" : "commands used a key") { nav.clearFilters(); nav.kind = "access"; nav.go(.activity) }
                tile("\(keys)", keys == 1 ? "key used" : "keys used") { nav.keyFilter = KeyFilter(); nav.keyFilter.used = "today"; nav.go(.vault) }
                tile("\(folders)", folders == 1 ? "folder" : "folders") { nav.go(.projects) }
                tile("\(blocked)", "blocked", tint: blocked > 0 ? Theme.blocked : nil) { nav.clearFilters(); nav.kind = "denied"; nav.go(.activity) }
            }
        }
    }

    private func tile(_ n: String, _ label: String, tint: Color? = nil, go: @escaping () -> Void) -> some View {
        Button(action: go) {
            VStack(alignment: .leading, spacing: 2) {
                Text(n).font(.ui(size: 22, weight: .semibold)).monospacedDigit().foregroundStyle(tint ?? Theme.ink)
                Text(label).font(.ui(size: 12)).foregroundStyle(Theme.soft).lineLimit(1)
            }
            .padding(.horizontal, 14).padding(.vertical, 12).frame(maxWidth: .infinity, alignment: .leading)
            .background(Theme.pane, in: RoundedRectangle(cornerRadius: 8, style: .continuous)).contentShape(Rectangle())
        }
        .buttonStyle(.plain).accessibilityLabel("\(n) \(label)")
    }
}

// MARK: - Access

/// Keys down the side, agents along the top. Each cell says Yes, No or Touch ID, and a click changes it.
struct AccessPage: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @State private var working: String?

    var body: some View {
        let agents = store.agentColumns
        let keys = store.tokens.filter(\.hasValue).sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
        let open = keys.filter { $0.agents == nil }.count
        Scroll {
            VStack(alignment: .leading, spacing: 18) {
                PageTop(title: "Access", text: keys.isEmpty ? "" : "\(open) of \(Fmt.count(keys.count, "key")) every agent can use. An agent uses a key in a command and never sees it.") {
                    Button("Connect agents") { store.sheet = .agents }.buttonStyle(MainButton(strong: false)).disabled(store.loadState == .cliMissing)
                }
                if keys.isEmpty {
                    Blank(title: "No keys yet", text: "Add a key, then choose here which agents may use it.").frame(minHeight: 260)
                } else {
                    ScrollView(.horizontal) {
                        VStack(spacing: 0) {
                            header(agents)
                            ForEach(keys) { t in Hairline(); row(t, agents) }
                            Hairline()
                        }
                        .padding(.horizontal, 2)
                    }
                    legend
                }
            }
            .page()
        }
        .disabled(working != nil || store.loadState == .cliMissing)
    }

    private static let nameWidth: CGFloat = 210
    private static let cellWidth: CGFloat = 96

    private func header(_ agents: [String]) -> some View {
        HStack(spacing: 0) {
            Text("Key").frame(width: S(Self.nameWidth), alignment: .leading)
            VStack(spacing: 3) {
                ActorMark(actor: "human", size: 18)
                Text("You").lineLimit(1)
            }
            .frame(width: S(Self.cellWidth)).help("You, in Terminal")
            ForEach(agents, id: \.self) { a in
                let tool = store.tools.first { Agents.actor(tool: $0.id) == a }
                VStack(spacing: 3) {
                    ActorMark(actor: a, size: 18)
                    Text(Agents.label(a)).lineLimit(1).truncationMode(.tail)
                }
                .frame(width: S(Self.cellWidth))
                .opacity(tool?.status == "connected" ? 1 : 0.6)
                .help(tool?.status == "connected" ? Agents.label(a) : "\(Agents.label(a)) isn't connected to Ocluso, so it can't use any key yet")
            }
        }
        .font(.ui(size: 12, weight: .medium)).foregroundStyle(Theme.soft).padding(.bottom, 8)
    }

    private func row(_ t: Token, _ agents: [String]) -> some View {
        HStack(spacing: 0) {
            Button { nav.open(.key(t.name)) } label: {
                HStack(spacing: 8) {
                    KeyMark(token: t)
                    Text(t.name).font(.ui(size: 12.5, weight: .medium, design: .monospaced)).foregroundStyle(Theme.ink).lineLimit(1).truncationMode(.middle)
                }
                .frame(width: S(Self.nameWidth), alignment: .leading).contentShape(Rectangle())
            }
            .buttonStyle(.plain).help("Open \(t.name)")
            cell(t.asksTouchID ? "Touch ID" : "Yes", t.asksTouchID ? Theme.warn : Theme.good,
                 help: t.asksTouchID ? "Each use asks for Touch ID. Click to stop asking" : "You can use it. Click to ask for Touch ID each time") {
                working = t.name
                Task { await store.setTouchID(t, !t.asksTouchID); working = nil }
            }
            ForEach(agents, id: \.self) { a in
                let on = t.agents?.contains(a) ?? true
                cell(on ? (t.asksTouchID ? "Touch ID" : "Yes") : "No", on ? (t.asksTouchID ? Theme.warn : Theme.good) : Theme.faint,
                     help: on ? "\(Agents.label(a)) can use \(t.name). Click to keep it out" : "\(Agents.label(a)) can't use \(t.name). Click to let it in") {
                    working = t.name
                    Task { await store.toggleAgent(a, on: t); working = nil }
                }
            }
        }
        .frame(minHeight: S(36))
        .opacity(working == t.name ? 0.5 : 1)
    }

    private func cell(_ word: String, _ tint: Color, help: String, act: @escaping () -> Void) -> some View {
        Button(action: act) {
            Text(word).font(.ui(size: 12.5, weight: word == "No" ? .regular : .medium)).foregroundStyle(tint)
                .frame(width: S(Self.cellWidth), height: S(34)).contentShape(Rectangle())
        }
        .buttonStyle(CellButton()).help(help).accessibilityLabel(help)
    }

    private var legend: some View {
        Text("Yes: it gets the key in a command. Touch ID: it waits for your finger each time. No: it's turned away and you see it in Activity.")
            .font(.ui(size: 12)).foregroundStyle(Theme.faint).fixedSize(horizontal: false, vertical: true)
    }
}

/// A cell that lights up under the pointer.
private struct CellButton: ButtonStyle {
    func makeBody(configuration c: Configuration) -> some View { Face(c: c) }
    private struct Face: View {
        let c: ButtonStyleConfiguration
        @State private var over = false
        var body: some View {
            c.label.background(over || c.isPressed ? Theme.hover : .clear, in: Theme.shape).onHover { over = $0 }
        }
    }
}

// MARK: - Projects

/// Folders whose .ocluso.toml or .env asks for keys. Nothing is handed out until you approve one.
struct ProjectsPage: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared

    var body: some View {
        let all = store.projects
        let wait = all.filter(\.waits)
        let ok = all.filter { $0.state == "trusted" }
        let gone = all.filter { $0.state == "missing" }
        Scroll {
            VStack(alignment: .leading, spacing: 18) {
                PageTop(title: "Projects", text: wait.isEmpty ? "Folders that ask for keys in .ocluso.toml or .env. Commands there get only what you approved." : "\(Fmt.count(wait.count, "folder")) \(wait.count == 1 ? "waits" : "wait") for you. Nothing is handed out until you approve.")
                if store.trusted == nil, all.isEmpty, store.reportsLoaded {
                    Blank(title: "Your ocluso command can't list projects", text: "Update it with: brew upgrade ocluso", failed: true).frame(minHeight: 260)
                } else if all.isEmpty {
                    Blank(title: "No project asks for keys yet", text: "In a repository, run: ocluso project init NAME…\nIt writes the names, never the keys, to .ocluso.toml.").frame(minHeight: 260)
                }
                group("Waiting for you", wait)
                group("Approved", ok)
                group("Gone from this Mac", gone)
            }
            .page(980)
        }
    }

    @ViewBuilder private func group(_ title: String, _ rows: [ProjectInfo]) -> some View {
        if !rows.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                Heading(text: title, detail: "\(rows.count)")
                VStack(spacing: 0) {
                    ForEach(Array(rows.enumerated()), id: \.element.id) { i, p in
                        if i > 0 { Hairline() }
                        ProjectRow(project: p)
                    }
                }
                .card()
            }
        }
    }
}

private struct ProjectRow: View {
    let project: ProjectInfo
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @State private var over = false

    var body: some View {
        let p = project
        HStack(spacing: 12) {
            Image(systemName: p.kind == "env" ? "doc.text" : "folder").font(.ui(size: 14)).foregroundStyle(Theme.soft).frame(width: S(20))
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 8) {
                    Text(Folder.name(p.path)).font(.ui(size: 13, weight: .semibold)).foregroundStyle(Theme.ink)
                    Text(p.path).font(.ui(size: 12)).foregroundStyle(Theme.faint).truncationMode(.middle)
                }
                Text(detail).font(.ui(size: 12)).foregroundStyle(p.state == "changed" ? Theme.warn : Theme.soft).truncationMode(.tail)
            }
            .lineLimit(1)
            Spacer(minLength: 8)
            state
            if p.state != "missing" {
                Button(p.waits ? "Review" : "Open") { nav.open(.folder(p.kind == "env" ? (p.path as NSString).deletingLastPathComponent : p.path)) }
                    .buttonStyle(PillButton(strong: p.waits))
                    .help(p.waits ? "See what it asks for, and how to approve it" : "Its keys and what ran there")
            }
        }
        .padding(.horizontal, 14).frame(minHeight: S(50))
        .background(over ? Theme.hover : .clear).onHover { over = $0 }
        .contextMenu {
            if p.state != "missing" { Button("Show in Finder") { Nav.reveal(p.path) } }
            Button("Copy Path") { NSPasteboard.general.clearContents(); NSPasteboard.general.setString(Folder.full(p.path), forType: .string) }
        }
        .accessibilityElement(children: .combine)
    }

    private var detail: String {
        let p = project
        var parts: [String] = []
        if p.state == "changed" { parts.append("Changed since you approved it") }
        if !p.tokens.isEmpty { parts.append("wants " + p.tokens.prefix(3).joined(separator: ", ") + (p.tokens.count > 3 ? " and \(p.tokens.count - 3) more" : "")) }
        else if p.waits { parts.append("asks for keys") }
        if !p.commands.isEmpty { parts.append("for " + p.commands.prefix(3).joined(separator: ", ")) }
        if p.state == "trusted", let d = p.since { parts.append("approved \(Fmt.ago(d))") }
        if p.kind == "env" { parts.append(".env file") }
        return KeyWords.sentence(parts.joined(separator: " · "))
    }

    @ViewBuilder private var state: some View {
        let (word, tint): (String, Color) = switch project.state {
        case "trusted": ("Approved", Theme.good)
        case "changed": ("Changed", Theme.warn)
        case "missing": ("Gone", Theme.faint)
        default: ("Not approved", Theme.warn)
        }
        Text(word).font(.ui(size: 11.5, weight: .medium)).foregroundStyle(tint).padding(.horizontal, 7).frame(minHeight: S(20))
            .overlay(Theme.shape.strokeBorder(tint.opacity(0.5)))
    }
}
