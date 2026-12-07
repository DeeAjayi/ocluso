import SwiftUI

/// Something the main button, Return, a menu or a context menu can do.
struct MenuEntry: Identifiable {
    var id: String { title }
    let title: String
    var key = "" // shown as a shortcut; the menu bar is what handles it
    var modifiers: NSEvent.ModifierFlags = .command
    var enabled = true
    var destructive = false
    var divider = false // a line above it
    let run: @MainActor () -> Void
}

/// A suggestion in "Needs you" that is not about a single key's health.
struct Tip: Identifiable {
    let id: String
    let symbol: String
    let title: String
    let short: String // for the list
    let text: String
    let button: String
    var command: String? // the same thing in a terminal
    var hideable = true
    let run: @MainActor () -> Void
}

/// Where the user is in the main window: page, search and selected row.
@MainActor
final class Nav: ObservableObject {
    static let shared = Nav()

    enum Page: String, CaseIterable { case keys = "Keys", activity = "Activity", integrations = "Integrations" }
    enum Item: Hashable {
        case key(String), tip(String), folder(String), task(String), command(String), tool(String), server(String), health
    }
    struct Group: Identifiable {
        var id: String { title }
        let title: String
        let items: [Item]
    }

    private let store = TokenStore.shared

    @Published var page = Page.keys { didSet { if page != oldValue { query = "" } } }
    @Published var query = "" { didSet { if query != oldValue { chosen[page] = nil } } } // typing starts again at the first row
    /// The row last chosen on each page. The first row counts if it is gone.
    @Published private var chosen: [Page: Item] = [:]
    @Published var expanded: Set<String> = []
    /// Rises to ask the search field to take the keyboard.
    @Published var focusSearch = 0
    /// Opened with the global shortcut, so Escape puts it away again.
    var summoned = false
    /// The first-run page's one button.
    @Published var firstStep: MenuEntry?

    // Activity page
    @Published var who = "all" // all | human | an agent's name
    @Published var kind = "all" // all | access | denied | other
    @Published var range = "24h"
    @Published private(set) var older: [ActivityTask]? // beyond the 24 hours the store keeps
    @Published private(set) var olderFailed = false

    var q: String { query.trimmingCharacters(in: .whitespaces) }

    // MARK: Rows

    var groups: [Group] {
        let all: [Group]
        switch page {
        case .keys: all = q.isEmpty ? keyGroups : results
        case .activity: all = [Group(title: "Activity", items: shownTasks.map { .task($0.id) })]
        case .integrations: all = integrationGroups
        }
        return all.filter { !$0.items.isEmpty }
    }

    var selected: Item? {
        let rows = groups.flatMap(\.items)
        if let c = chosen[page], rows.contains(c) { return c }
        return rows.first
    }

    var selectedToken: Token? {
        guard page == .keys, case .key(let n) = selected else { return nil }
        return store.tokens.first { $0.name == n }
    }

    private var keyGroups: [Group] {
        let ts = store.tokens
        guard !ts.isEmpty else { return [] } // the first-run page covers it
        let needy = ts.filter(\.needsAttention).sorted { ($0.rank, $0.ends ?? .distantFuture, $0.name) < ($1.rank, $1.ends ?? .distantFuture, $1.name) }
        let unsure = ts.filter(\.isUnverified).sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
        let fine = ts.filter(\.isHealthy).sorted { ($0.ends ?? .distantFuture, $0.name) < ($1.ends ?? .distantFuture, $1.name) }
        return [
            Group(title: "Needs you", items: needy.map { .key($0.name) } + tips.map { .tip($0.id) }),
            Group(title: fine.count == ts.count && ts.count > 1 ? "All \(ts.count) keys work" : "Working", items: fine.map { .key($0.name) }),
            Group(title: "Not confirmed", items: unsure.map { .key($0.name) }),
        ]
    }

    private var results: [Group] {
        func hit(_ s: String?) -> Bool { s?.localizedCaseInsensitiveContains(q) == true }
        let keys = store.tokens.filter { t in
            hit(t.name) || hit(t.provider) || hit(ProviderStyle.info(t.provider).label) || hit(t.note) || hit(t.storeLabel) || hit(t.last_check?.identity)
                || (t.commands ?? []).contains(where: hit) || t.envLabels.contains(where: hit)
        }.sorted { a, b in // names that start with it first
            let (x, y) = (a.name.lowercased().hasPrefix(q.lowercased()), b.name.lowercased().hasPrefix(q.lowercased()))
            return x != y ? x : a.name.localizedStandardCompare(b.name) == .orderedAscending
        }
        return [
            Group(title: "Keys", items: keys.map { .key($0.name) }),
            Group(title: "Folders", items: store.knownFolders.filter { hit($0.folder) }.prefix(8).map { .folder($0.folder) }),
            Group(title: "Do", items: commands.filter { hit($0.title) && $0.enabled }.map { .command($0.title) }),
            Group(title: "Activity", items: store.tasks.filter { $0.matches(q) }.prefix(8).map { .task($0.id) }),
        ]
    }

    private var integrationGroups: [Group] {
        func hit(_ s: String...) -> Bool { q.isEmpty || s.contains { $0.localizedCaseInsensitiveContains(q) } }
        let tools = store.tools.filter { hit($0.name) }
        let servers = (store.integrations?.mcp_servers ?? []).filter { hit($0.server, $0.app ?? "", $0.file ?? "") }
        func t(_ s: String...) -> [Item] { tools.filter { s.contains($0.status) }.map { .tool($0.id) } }
        func m(_ s: String...) -> [Item] { servers.filter { s.contains($0.status) }.map { .server($0.id) } }
        return [
            Group(title: "Still missing", items: (store.problems.isEmpty || !q.isEmpty ? [] : [.health]) + m("exposed") + t("partial", "missing") + m("check")),
            Group(title: "Connected", items: t("connected") + m("protected")),
            Group(title: "No key needed", items: m("no_key")),
            Group(title: "Not on this Mac", items: t("not_installed")),
        ]
    }

    // MARK: Activity

    var loadedTasks: [ActivityTask]? { range == "24h" ? store.tasks : older }
    private func inKind(_ t: ActivityTask, _ kind: String) -> Bool {
        switch kind {
        case "access": return !t.used.isEmpty
        case "denied": return !t.blocked.isEmpty
        case "other": return !t.isUse
        default: return true
        }
    }
    /// How many tasks a filter would leave, given the other one.
    func count(who w: String? = nil, kind k: String? = nil) -> Int {
        (loadedTasks ?? []).filter { (w ?? who) == "all" || $0.actor == (w ?? who) }.filter { inKind($0, k ?? kind) }.count
    }
    var actors: [String] { Set((loadedTasks ?? []).map(\.actor)).sorted { ($0 != "human" ? 1 : 0, $0) < ($1 != "human" ? 1 : 0, $1) } }
    var shownTasks: [ActivityTask] {
        (loadedTasks ?? []).filter { (who == "all" || $0.actor == who) && inKind($0, kind) && $0.matches(q) }
    }
    var filtering: Bool { who != "all" || kind != "all" || !q.isEmpty }
    func clearFilters() { who = "all"; kind = "all"; query = "" }

    func loadOlder() async {
        guard range != "24h" else { return }
        let wanted = range
        let log = await store.log(["--since", wanted, "-n", "0"])
        guard !Task.isCancelled, wanted == range else { return }
        olderFailed = log == nil
        let roots = store.roots
        let tasks = await Task.detached { ActivityTask.group(log ?? [], roots: roots) }.value
        guard wanted == range else { return }
        older = tasks
    }
    func pick(range r: String) {
        guard r != range else { return }
        older = nil
        olderFailed = false
        range = r
    }

    // MARK: Moving around

    func select(_ i: Item) { chosen[page] = i }

    /// Goes to the page that holds `i` and selects it.
    func open(_ i: Item) {
        switch i {
        case .tool, .server, .health: page = .integrations
        case .task(let id):
            clearFilters()
            page = .activity
            if !store.tasks.contains(where: { $0.id == id }), older == nil { range = "24h" }
            expanded.insert(id)
        default: page = .keys
        }
        if case .folder(let f) = i { query = f } else { query = "" }
        chosen[page] = i
    }

    func go(_ p: Page) {
        page = p
        focusSearch += 1
    }

    func move(_ step: Int) {
        let rows = groups.flatMap(\.items)
        guard !rows.isEmpty else { return }
        let at = selected.flatMap { rows.firstIndex(of: $0) } ?? 0
        chosen[page] = rows[min(max(at + step, 0), rows.count - 1)]
    }

    /// Escape: clear the search, then go back to the keys, then put a summoned window away.
    func escape() {
        if !query.isEmpty { query = "" } else if page != .keys { page = .keys } else if summoned { NSApp.hide(nil) }
    }

    // MARK: Doing things

    /// What Return and the main button do for a key.
    func mainAction(_ t: Token) -> MenuEntry {
        if !t.hasValue, store.canSignIn(t), t.needsAttention || t.isUnverified {
            return MenuEntry(title: "Sign in", enabled: !store.busy) { [store] in Task { await store.signIn(t) } }
        }
        if t.isElsewhere, t.needsAttention { return changedAction(t) }
        switch store.replaceStage(t) {
        case .stored: return MenuEntry(title: "Finish") { [store] in store.sheet = .rotate(t) }
        case .started: return MenuEntry(title: "Continue") { [store] in store.sheet = .rotate(t) }
        case .none: break
        }
        if t.isUnverified, !KeyWords.hasCheck(t) { return MenuEntry(title: "Edit") { [store] in store.sheet = .edit(t) } } // to say what it is for
        if !t.canReplace || t.isUnverified {
            return MenuEntry(title: "Check", enabled: !store.busy) { [store] in Task { await store.check(t.name) } }
        }
        return MenuEntry(title: "Replace") { [store] in store.sheet = .rotate(t) }
    }

    /// For a key kept in another manager: the user changes it there, and Ocluso checks the new value.
    private func changedAction(_ t: Token) -> MenuEntry {
        MenuEntry(title: "I've changed it", enabled: !store.busy) { [store] in
            Task {
                let r = await store.perform(["rotate", t.name, "--check"])
                guard r.ok, let now = store.tokens.first(where: { $0.name == t.name }) else { return store.failed(r.message) }
                let c = CheckResponse(recorded: now)
                if c.passed { store.succeeded(c.summary) } else { store.failed(c.summary) }
            }
        }
    }

    var mainAction: MenuEntry? {
        switch selected {
        case .key(let n): return store.tokens.first { $0.name == n }.map { mainAction($0) }
        case .tip(let id): return tips.first { $0.id == id }.map { t in MenuEntry(title: t.button, run: t.run) }
        case .command(let title): return commands.first { $0.title == title }.map { c in MenuEntry(title: "Go", enabled: c.enabled) { [weak self] in self?.query = ""; c.run() } }
        case .folder(let f): return MenuEntry(title: "Show in Finder") { Self.reveal(f) }
        case .task(let id):
            if page == .keys { return MenuEntry(title: "Show in Activity") { [weak self] in self?.open(.task(id)) } }
            return MenuEntry(title: expanded.contains(id) ? "Close" : "Open") { [weak self] in self?.toggle(id) }
        case .tool(let id): return store.tools.first { $0.id == id }.flatMap { toolAction($0) }
        case .server(let id): return store.integrations?.mcp_servers?.first { $0.id == id }.flatMap { serverAction($0) }
        case .health: return MenuEntry(title: "Check again", enabled: !store.busy) { [store] in Task { await store.retry() } }
        case nil: return page == .keys && store.tokens.isEmpty && store.loadState == .loaded && q.isEmpty ? firstStep : nil
        }
    }

    func toolAction(_ t: IntegrationsResponse.Tool) -> MenuEntry? {
        if t.automatic == false { // connected by hand, with what the CLI says to paste or run
            guard t.status == "missing" || t.status == "partial", let text = t.snippet ?? t.fix, !text.isEmpty else { return nil }
            return MenuEntry(title: t.snippet == nil ? "Copy command" : "Copy setting") { [store] in
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(text, forType: .string)
                store.succeeded(t.snippet == nil ? "Copied. Run it in a terminal" : "Copied. Paste it into \(t.name)'s settings file")
            }
        }
        switch t.status {
        case "missing", "partial":
            if t.only == nil, let n = t.note, !n.isEmpty { return nil } // the page says what to do by hand
            return MenuEntry(title: t.status == "missing" ? "Connect" : "Repair") { [store] in store.sheet = t.only == nil ? .agents : .connect(t) }
        case "connected": return MenuEntry(title: "Review") { [store] in store.sheet = t.id == "shell" ? .agents : .connect(t) }
        default: return nil
        }
    }

    func serverAction(_ s: IntegrationsResponse.Server) -> MenuEntry? {
        switch s.status {
        case "exposed" where s.move != nil: return MenuEntry(title: "Move the key") { [store] in store.sheet = .moveMCP(s) }
        case "protected": return s.tokens?.first.flatMap { n in store.tokens.contains { $0.name == n } ? MenuEntry(title: "Show the key") { [weak self] in self?.open(.key(n)) } : nil }
        default: return s.file.map { f in MenuEntry(title: "Show the file") { Self.reveal(f) } }
        }
    }

    func runMain() {
        guard !store.presenting, let a = mainAction, a.enabled else { return }
        a.run()
    }

    func toggle(_ id: String) { if expanded.remove(id) == nil { expanded.insert(id) } }

    static func reveal(_ path: String) { NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: Folder.full(path))]) }

    /// Everything that can be done with a key, most likely first.
    func actions(_ t: Token) -> [MenuEntry] {
        let noCLI = store.loadState == .cliMissing
        var out: [MenuEntry] = []
        if t.canReplace { out.append(MenuEntry(title: "Replace…", key: "r", modifiers: [.command, .shift], enabled: !noCLI) { [store] in store.show(.key(t.name), sheet: .rotate(t)) }) }
        if t.isElsewhere { out.append(changedAction(t)) }
        if store.canSignIn(t) { out.append(MenuEntry(title: "Sign In…", enabled: !store.busy) { [store] in Task { await store.signIn(t) } }) }
        out.append(MenuEntry(title: "Check", key: "k", enabled: !store.busy && !noCLI) { [store] in Task { await store.check(t.name) } })
        if store.canCopy(t) { out.append(MenuEntry(title: "Copy for \(Clipboard.seconds) Seconds", key: "c", modifiers: [.command, .shift]) { [store] in Task { await store.copy(t) } }) }
        out.append(MenuEntry(title: "Edit…", key: "e", enabled: !noCLI) { [store] in store.show(.key(t.name), sheet: .edit(t)) })
        if t.hasValue, !t.isElsewhere {
            out.append(MenuEntry(title: t.asksTouchID ? "Stop Asking for Touch ID" : "Ask for Touch ID Every Time", enabled: !store.busy && !noCLI) { [store] in Task { await store.setTouchID(t, !t.asksTouchID) } })
        }
        if let page = ProviderStyle.tokenPage(t) {
            out.append(MenuEntry(title: "Open \(page.host() ?? "Provider's Page")", divider: true) { NSWorkspace.shared.open(page) })
        }
        out.append(MenuEntry(title: "Show Activity", divider: ProviderStyle.tokenPage(t) == nil) { [weak self] in self?.page = .activity; self?.query = t.name })
        out.append(MenuEntry(title: "Delete…", enabled: !noCLI, destructive: true, divider: true) { [store] in store.show(.key(t.name)); store.deleting = t })
        return out
    }

    /// Actions that are not about one row. Also found by searching.
    var commands: [MenuEntry] {
        let ok = store.loadState != .cliMissing
        func sheet(_ title: String, _ s: SheetKind, key: String = "", enabled: Bool = true) -> MenuEntry {
            MenuEntry(title: title, key: key, enabled: ok && enabled) { [store] in store.show(sheet: s) }
        }
        return [
            sheet("Add a Key…", .add, key: "n"),
            MenuEntry(title: "Check All Keys", key: "k", modifiers: [.command, .shift], enabled: ok && !store.busy && !store.tokens.isEmpty) { [store] in Task { await store.check() } },
            store.canConvert ? MenuEntry(title: "Convert a .env File…", key: "o", enabled: ok) { [store] in if let url = AppCommands.chooseFile("Choose a .env file") { store.show(sheet: .convert(url)) } } : nil,
            MenuEntry(title: "Import from a File…", enabled: ok) { [store] in if let url = AppCommands.chooseFile() { store.show(sheet: .importFile(url)) } },
            sheet("Import from Shell Files…", .importRC),
            sheet("Add an AWS Profile…", .awsProfile, enabled: !store.awsProfiles.isEmpty),
            sheet("Connect Terminal & AI Agents…", .agents),
            sheet("Set Up This Mac…", .start),
        ].compactMap { $0 }
    }

    /// Command-period: a native menu, so arrows, typing and VoiceOver work as usual.
    func popUpActions(at point: NSPoint? = nil) {
        guard !store.presenting, let w = NSApp.keyWindow ?? Self.mainWindow, let v = w.contentView else { return }
        let menu = NSMenu()
        menu.autoenablesItems = false
        if let t = selectedToken { actions(t).forEach { menu.add($0) } }
        for (i, c) in commands.enumerated() {
            var c = c
            c.divider = i == 0 && !menu.items.isEmpty
            menu.add(c)
        }
        let size = menu.size
        // Above the bar at the bottom right, or under the button that was clicked.
        let p = point ?? NSPoint(x: v.bounds.maxX - size.width - 12, y: v.isFlipped ? v.bounds.maxY - ActionBar.height - size.height - 8 : ActionBar.height + size.height + 8)
        menu.popUp(positioning: nil, at: p, in: v)
    }

    static var mainWindow: NSWindow? { NSApp.windows.first { $0.identifier?.rawValue.hasPrefix("main") == true } }

    // MARK: Suggestions

    var tips: [Tip] {
        guard store.loadState != .cliMissing else { return [] }
        var out: [Tip] = []
        for t in store.tokens where !t.needsAttention && store.replaceStage(t) == .stored { // others show it on their own row
            let unsure = KeyWords.unconfirmed(t)
            out.append(Tip(id: "revoke-\(t.name)", symbol: "key.slash", title: unsure ? "Check the new \(t.name)" : "Revoke the old \(t.name)", short: unsure ? "It isn't confirmed yet" : "The new one is stored",
                           text: unsure ? "You replaced \(t.name), but no check has confirmed the new key. Keep the old one until it works." : "You replaced \(t.name), but the old key may still work. Revoke it where you made it.", button: "Finish", hideable: false) { [store] in store.sheet = .rotate(t) })
        }
        if let mine = CLI.binaryPath, mine != CLI.bundledPath, let v = CLI.version(mine), let app = CLI.bundledPath.flatMap({ CLI.version($0) }), v.compare(app, options: .numeric) == .orderedAscending {
            out.append(Tip(id: "old-cli", symbol: "arrow.up.circle", title: "Update the ocluso command", short: "\(v) is older than this app",
                           text: "This app came with ocluso \(app), but \(Folder.short(mine)) is \(v). Some things here need the newer one.", button: "Copy command", command: mine.contains("/.local/") ? "./install.sh" : "brew upgrade ocluso") { [store] in
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(mine.contains("/.local/") ? "./install.sh" : "brew upgrade ocluso", forType: .string)
                store.succeeded("Copied. Run it in a terminal")
            })
        }
        let bad = store.problems
        if !bad.isEmpty {
            out.append(Tip(id: "health", symbol: "stethoscope", title: bad.count == 1 ? bad[0].title : "\(bad.count) things to fix in your setup", short: bad.count == 1 ? KeyWords.sentence(bad[0].detail ?? "Needs a look") : bad.prefix(3).map(\.title).joined(separator: ", "),
                           text: "Ocluso looked at its own setup on this Mac and found \(bad.count == 1 ? "a problem" : "\(bad.count) problems").", button: "Show", command: "ocluso doctor", hideable: false) { [weak self] in self?.open(.health) })
        }
        let exposed = (store.integrations?.mcp_servers ?? []).filter { $0.status == "exposed" }
        if let first = exposed.first {
            let one = exposed.count == 1
            out.append(Tip(id: "mcp", symbol: "eye", title: one ? "\(first.title): plain key" : "\(exposed.count) MCP servers have plain keys", short: one ? (first.appName.map { "MCP server in \($0)" } ?? "MCP server") : exposed.prefix(3).map(\.title).joined(separator: ", "),
                           text: "\(one ? "This MCP server keeps its key" : "These MCP servers keep their keys") as plain text in a settings file. Any program can read it there, AI agents included.",
                           button: "Show", command: "ocluso mcp-keys") { [weak self] in self?.open(.server(first.id)) })
        }
        if !store.rcFindings.isEmpty {
            let n = store.rcFindings.count, files = Set(store.rcFindings.map { Folder.short($0.file) }).sorted()
            out.append(Tip(id: "rc", symbol: "terminal", title: "\(Fmt.count(n, "key")) in your shell files", short: files.joined(separator: ", "),
                           text: "Every program you start gets \(n == 1 ? "this key" : "these keys"), AI agents included. Move \(n == 1 ? "it" : "them") into Ocluso and only the commands you choose will.",
                           button: "Move", command: "ocluso start") { [store] in store.sheet = .importRC })
        }
        for (folder, files) in store.envFiles.sorted(by: { $0.key < $1.key }) {
            let plain = files.flatMap { $0.plain ?? [] }
            guard !plain.isEmpty else { continue }
            if store.canConvert, let f = files.first(where: { $0.plain?.contains { ($0.reason ?? "").isEmpty } == true }) {
                out.append(Tip(id: "env-\(folder)", symbol: "doc.text", title: "\(Fmt.count(plain.count, "key")) in \(Outside.name(folder, max: 50))", short: files.filter { $0.plain?.isEmpty == false }.map { ($0.file as NSString).lastPathComponent }.joined(separator: ", "),
                               text: "The .env file in this folder still holds \(plain.count == 1 ? "a key" : "keys") as plain text. Convert it, and the file keeps only \(plain.count == 1 ? "its name" : "their names").", button: "Convert", command: "ocluso convert \(Folder.quoted(f.file))") { [store] in store.sheet = .convert(URL(fileURLWithPath: Folder.full(f.file))) })
                continue
            }
            out.append(Tip(id: "env-\(folder)", symbol: "doc.text", title: "\(Fmt.count(plain.count, "key")) in \(Outside.name(folder, max: 50))", short: files.filter { $0.plain?.isEmpty == false }.map { ($0.file as NSString).lastPathComponent }.joined(separator: ", "),
                           text: "The .env file in this folder still holds \(plain.count == 1 ? "a key" : "keys") as plain text.", button: "Show") { [weak self] in self?.open(.folder(folder)) })
        }
        if let s = store.setupStatus["shell"], s != "set up", s != "n/a", !store.tokens.isEmpty {
            out.append(Tip(id: "shell", symbol: "terminal", title: "Connect your terminal", short: "Then commands get their keys",
                           text: "Commands like gh and tofu get their keys by themselves once your terminal is connected. You see every change first.", button: "Connect", command: "ocluso setup") { [store] in store.sheet = .agents })
        }
        let agents = store.tools.filter { $0.id != "shell" && $0.status != "not_installed" }.compactMap { store.setupStatus[$0.id] }
        if !store.tokens.isEmpty, !agents.isEmpty, !agents.contains("set up"), agents.contains(where: { $0 != "n/a" }) {
            out.append(Tip(id: "agents", symbol: "sparkles", title: "Connect your AI agents", short: "They use keys without being shown them",
                           text: "Claude, Codex, Cursor and the other AI apps on this Mac can then use your keys without being shown one.", button: "Connect", command: "ocluso setup") { [store] in store.sheet = .agents })
        }
        return out.filter { !$0.hideable || !store.hiddenTips.contains($0.id) }
    }
}

extension TokenStore {
    /// Tools from `ocluso integrations`, or from `setup --status` in an older CLI.
    var tools: [IntegrationsResponse.Tool] {
        if let t = integrations?.tools { return t }
        return [("shell", "Terminal"), ("claude", "Claude Code"), ("codex", "Codex"), ("cursor", "Cursor")].compactMap { id, name in
            guard let s = setupStatus[id] else { return nil }
            let status = s == "set up" ? "connected" : (s == "n/a" ? "not_installed" : (s.hasPrefix("partial") ? "partial" : "missing"))
            return .init(id: id, name: name, status: status, automatic: true)
        }
    }
}

// MARK: - Native menus

private final class MenuTarget: NSObject {
    let run: @MainActor () -> Void
    init(_ run: @escaping @MainActor () -> Void) { self.run = run }
    @objc func fire() { let run = run; Task { @MainActor in run() } } // after the menu has closed
}

extension NSMenu {
    func add(_ e: MenuEntry) {
        if e.divider { addItem(.separator()) }
        let target = MenuTarget(e.run)
        let i = NSMenuItem(title: e.title, action: #selector(MenuTarget.fire), keyEquivalent: e.key)
        i.keyEquivalentModifierMask = e.modifiers
        i.target = target
        i.representedObject = target // the item keeps it alive
        i.isEnabled = e.enabled
        addItem(i)
    }
}

/// The same entries as a SwiftUI context menu.
struct MenuItems: View {
    let entries: [MenuEntry]
    var body: some View {
        ForEach(entries) { e in
            if e.divider { Divider() }
            Button(e.title, role: e.destructive ? .destructive : nil, action: e.run).disabled(!e.enabled)
        }
    }
}
