import SwiftUI

/// The window's content, plus the sheets and questions that belong to it.
struct MainView: View {
    @EnvironmentObject var store: TokenStore
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        WindowContent()
            .ignoresSafeArea()
            .background(WindowSetup())
            .sheet(item: $store.sheet, onDismiss: { Nav.shared.focusSearch += 1 }) { kind in
                SheetContent(kind: kind).environmentObject(store).tint(Theme.accent)
            }
            .confirmationDialog("Delete \(store.deleting?.name ?? "")?", isPresented: Binding(get: { store.deleting != nil }, set: { if !$0 { store.deleting = nil } }),
                                presenting: store.deleting) { t in
                Button(t.isElsewhere || !t.hasValue ? "Remove from Ocluso" : t.asksTouchID ? "Delete" : "Delete from \(t.storeLabel)", role: .destructive) { Task { await delete(t) } }
            } message: { t in Text(deleteWarning(t)) }
            .onAppear { store.openMainWindow = { openWindow(id: "main") } }
            .task { await store.refresh() }
    }

    private func deleteWarning(_ t: Token) -> String {
        if !t.hasValue { return "Your AWS profile itself is not changed." }
        if t.isElsewhere { return "The key itself stays in \(t.storeLabel)." }
        let places = store.folders(of: t.name).prefix(3).map { Folder.short($0.folder) }
        let used = places.isEmpty ? "" : "It was used in \(places.formatted(.list(type: .and))). "
        return used + (t.inOnePassword ? "The key is moved to 1Password's archive." : "This cannot be undone.")
    }

    private func delete(_ t: Token) async {
        let r = await store.perform(["rm", t.name, "--yes"])
        guard r.ok else { return store.failed("Could not delete \(t.name): \(r.message)") }
        store.finishReplacing(t.name)
        store.succeeded("Deleted \(t.name)")
        await store.refreshReports()
    }
}

/// Hosts the layout in a view of its own that knows nothing of the title bar:
/// scroll views would otherwise grow under the search field and take its clicks.
struct WindowContent: NSViewRepresentable {
    func makeNSView(context: Context) -> NSView {
        let v = NSHostingView(rootView: MainLayout().environmentObject(TokenStore.shared))
        v.safeAreaRegions = []
        v.sizingOptions = []
        return v
    }
    func updateNSView(_ v: NSView, context: Context) {}
}

/// Search on top, a list on the left, its detail on the right, and what can be
/// done with it along the bottom.
struct MainLayout: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @State private var welcomed = false // stay on the first screen until its work is done

    private var firstRun: Bool { (store.tokens.isEmpty || store.settingUp && welcomed) && store.loadState == .loaded && nav.page == .keys && nav.q.isEmpty }

    var body: some View {
        GeometryReader { g in
            VStack(spacing: 0) {
                TopBar()
                Rectangle().fill(Theme.line).frame(height: 1)
                content(side: min(max(g.size.width * 0.36, 284), 380))
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .overlay(alignment: .bottom) { Banners() }
                ActionBar()
            }
        }
        .background(Theme.paper)
        .tint(Theme.accent)
        .dropDestination(for: URL.self) { urls, _ in drop(urls) }
    }

    /// A dropped .env file is converted; other files with keys are imported.
    private func drop(_ urls: [URL]) -> Bool {
        guard let u = urls.first, u.isFileURL, !store.presenting, store.loadState != .cliMissing else { return false }
        let name = u.lastPathComponent
        let isEnv = name == ".env" || name.hasPrefix(".env.") || name.hasSuffix(".env")
        guard isEnv || [".npmrc", "credentials"].contains(name) else { store.failed("Ocluso can take keys from .env files, .npmrc and ~/.aws/credentials, not from \(name)."); return false }
        store.show(sheet: isEnv && store.canConvert ? .convert(u) : .importFile(u))
        return true
    }

    @ViewBuilder private func content(side: CGFloat) -> some View {
        if store.tokens.isEmpty, store.loadState != .loaded {
            LoadStateView()
        } else if firstRun {
            Welcome().onAppear { welcomed = true }.onDisappear { welcomed = false }
        } else {
            HStack(spacing: 0) {
                Group {
                    if nav.page == .activity { ActivityFilters() } else { SideList() }
                }
                .frame(width: side).background(Theme.pane)
                Rectangle().fill(Theme.line).frame(width: 1)
                detail.frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
    }

    @ViewBuilder private var detail: some View {
        switch nav.page {
        case .activity: ActivityView()
        case .integrations: IntegrationDetail()
        case .keys:
            switch nav.selected {
            case .key(let n): if let t = store.tokens.first(where: { $0.name == n }) { KeyPage(token: t).id(n) }
            case .tip(let id): if let t = nav.tips.first(where: { $0.id == id }) { TipPage(tip: t) }
            case .folder(let f): FolderPage(folder: f).id(f)
            case .task(let id): if let t = store.tasks.first(where: { $0.id == id }) { TaskPage(task: t) }
            case .command(let c): Blank(title: c.replacingOccurrences(of: "…", with: ""), text: "Press Return to go ahead.")
            default: Blank(title: "Nothing found", text: "No key, folder or recent activity matches “\(nav.q)”.") { Button("Clear search") { nav.query = "" }.buttonStyle(MainButton(strong: false)) }
            }
        }
    }
}

struct SheetContent: View {
    let kind: SheetKind
    var body: some View {
        switch kind {
        case .add: TokenForm(mode: .add)
        case .edit(let t): TokenForm(mode: .edit(t))
        case .rotate(let t): ReplaceFlow(token: t)
        case .agents: AgentSetupView()
        case .connect(let t): AgentSetupView(tool: t)
        case .importRC: ImportView()
        case .awsProfile: AWSProfileForm()
        case .importFile(let url): ImportFileView(url: url)
        case .start: StartSheet()
        case .moveMCP(let s): MoveMCPView(server: s)
        case .convert(let url): ConvertView(url: url)
        case .addFor(let n, let url): TokenForm(mode: .add, suggestedName: n, convert: url)
        }
    }
}

// MARK: - Top bar

struct TopBar: View {
    static let height: CGFloat = 52
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared

    var body: some View {
        HStack(spacing: 10) {
            SearchField(text: $nav.query, prompt: prompt, focus: nav.focusSearch)
                .frame(minWidth: 120, maxWidth: 460).frame(height: 26)
            Spacer(minLength: 0)
            if store.busy { ProgressView().controlSize(.small).accessibilityLabel("Working") }
            HStack(spacing: 2) { ForEach(Nav.Page.allCases, id: \.self) { tab($0) } }
            Button { store.sheet = .add } label: { Image(systemName: "plus") }
                .buttonStyle(IconButton()).disabled(store.loadState == .cliMissing)
                .help("Add a key (⌘N)").accessibilityLabel("Add a key")
        }
        .padding(.leading, 98).padding(.trailing, 12)
        .frame(height: Self.height)
        .background(DragArea())
        .background(Theme.pane)
    }

    private var prompt: String {
        switch nav.page {
        case .keys: return "Search keys, folders and activity"
        case .activity: return "Search activity"
        case .integrations: return "Search tools and MCP servers"
        }
    }

    private func tab(_ p: Nav.Page) -> some View {
        let on = nav.page == p
        let n = badge(p)
        return Button { nav.go(p) } label: {
            HStack(spacing: 5) {
                Text(p.rawValue).font(.system(size: 13, weight: on ? .semibold : .medium))
                if n > 0 {
                    Text("\(n)").font(.system(size: 10.5, weight: .bold, design: .rounded)).foregroundStyle(.white)
                        .padding(.horizontal, 5).frame(minWidth: 16, minHeight: 16).background(Theme.blocked, in: Capsule())
                }
            }
            .foregroundStyle(on ? Theme.ink : Theme.soft).fixedSize()
            .padding(.horizontal, 10).frame(height: 28)
            .background(on ? Theme.selection : .clear, in: RoundedRectangle(cornerRadius: Theme.corner, style: .continuous))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(p.rawValue + (n > 0 ? ", \(n) new" : "")).accessibilityAddTraits(on ? .isSelected : [])
        .help(help(p, n))
    }

    private func badge(_ p: Nav.Page) -> Int { p == .activity ? store.newBlockedCount : 0 }
    private func help(_ p: Nav.Page, _ n: Int) -> String {
        switch p {
        case .keys: return "Your keys (⌘1)"
        case .activity: return n > 0 ? "\(n) blocked since you last looked (⌘2)" : "Who used which key (⌘2)"
        case .integrations: return "What is connected to Ocluso (⌘3)"
        }
    }
}

/// Moves the window like a title bar does.
private struct DragArea: NSViewRepresentable {
    func makeNSView(context: Context) -> NSView { Area() }
    func updateNSView(_ v: NSView, context: Context) {}
    private final class Area: NSView {
        override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }
        override func mouseDown(with e: NSEvent) {
            guard e.clickCount == 2 else { window?.performDrag(with: e); return }
            switch UserDefaults.standard.string(forKey: "AppleActionOnDoubleClick") { // System Settings > Desktop & Dock
            case "Minimize": window?.performMiniaturize(nil)
            case "None": break
            default: window?.performZoom(nil)
            }
        }
    }
}

/// The search field keeps the keyboard, and hands arrows, Return and Escape to the list.
struct SearchField: NSViewRepresentable {
    @Binding var text: String
    let prompt: String
    let focus: Int

    func makeNSView(context: Context) -> NSTextField {
        let f = NSTextField()
        f.isBordered = false
        f.drawsBackground = false
        f.focusRingType = .none
        f.font = .systemFont(ofSize: 17)
        f.cell?.usesSingleLineMode = true
        f.cell?.isScrollable = true
        f.delegate = context.coordinator
        f.identifier = NSUserInterfaceItemIdentifier("search")
        f.setContentHuggingPriority(.defaultLow, for: .horizontal)
        f.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        DispatchQueue.main.async { f.window?.makeFirstResponder(f) }
        return f
    }

    func updateNSView(_ f: NSTextField, context: Context) {
        context.coordinator.parent = self
        if f.stringValue != text, (f.currentEditor() as? NSTextView)?.hasMarkedText() != true { f.stringValue = text }
        if f.accessibilityLabel() != prompt { f.setAccessibilityLabel(prompt) }
        f.textColor = NSColor(Theme.ink)
        f.placeholderAttributedString = NSAttributedString(string: prompt, attributes: [
            .font: NSFont.systemFont(ofSize: 17), .foregroundColor: NSColor(Theme.soft),
            .paragraphStyle: { let p = NSMutableParagraphStyle(); p.lineBreakMode = .byTruncatingTail; return p }(),
        ])
        if context.coordinator.focus != focus {
            context.coordinator.focus = focus
            DispatchQueue.main.async { if f.currentEditor() == nil { f.window?.makeFirstResponder(f) } }
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    @MainActor final class Coordinator: NSObject, NSTextFieldDelegate {
        var parent: SearchField
        var focus = 0
        init(_ p: SearchField) { parent = p; focus = p.focus }
        func controlTextDidChange(_ n: Notification) {
            guard let f = n.object as? NSTextField else { return }
            guard KeyShape.matches(f.stringValue) else { parent.text = f.stringValue; return }
            // A key must not be readable here. Before it is ever drawn, hand it to the Add form.
            let key = f.stringValue
            f.stringValue = ""
            f.currentEditor()?.undoManager?.removeAllActions()
            parent.text = ""
            let store = TokenStore.shared
            guard !store.presenting, store.loadState != .cliMissing else { return }
            store.caught = key
            store.sheet = .add
        }
        func control(_ c: NSControl, textView: NSTextView, doCommandBy s: Selector) -> Bool {
            guard !textView.hasMarkedText() else { return false }
            switch s {
            case #selector(NSResponder.moveUp(_:)): Nav.shared.move(-1)
            case #selector(NSResponder.moveDown(_:)): Nav.shared.move(1)
            case #selector(NSResponder.scrollPageUp(_:)), #selector(NSResponder.pageUp(_:)): Nav.shared.move(-8)
            case #selector(NSResponder.scrollPageDown(_:)), #selector(NSResponder.pageDown(_:)): Nav.shared.move(8)
            case #selector(NSResponder.moveToBeginningOfDocument(_:)): Nav.shared.move(-100_000)
            case #selector(NSResponder.moveToEndOfDocument(_:)): Nav.shared.move(100_000)
            case #selector(NSResponder.insertNewline(_:)): Nav.shared.runMain()
            case #selector(NSResponder.cancelOperation(_:)): Nav.shared.escape()
            default: return false
            }
            return true
        }
    }
}

/// Title bar details SwiftUI has no words for, and arrows when a button has the keyboard.
struct WindowSetup: NSViewRepresentable {
    func makeNSView(context: Context) -> NSView { Probe() }
    func updateNSView(_ v: NSView, context: Context) {}

    private final class Probe: NSView {
        private var monitor: Any?
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            if let m = monitor { NSEvent.removeMonitor(m); monitor = nil }
            guard let w = window else { return }
            w.titleVisibility = .hidden
            w.titlebarAppearsTransparent = true
            w.styleMask.insert(.fullSizeContentView)
            // An empty toolbar makes the title bar as tall as the search field, which centres the window buttons.
            let bar = NSToolbar(identifier: "main")
            bar.showsBaselineSeparator = false
            w.toolbar = bar
            w.toolbarStyle = .unified
            w.titlebarSeparatorStyle = .none
            monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak w] e in
                guard let w, e.window === w, w.isKeyWindow, w.attachedSheet == nil, !(w.firstResponder is NSText),
                      e.modifierFlags.intersection([.command, .option, .control, .shift]).isEmpty else { return e }
                switch e.keyCode {
                case 126: Nav.shared.move(-1)
                case 125: Nav.shared.move(1)
                // With Tab on a button, Return is not ours.
                case 36, 76: if w.firstResponder === w { Nav.shared.runMain() } else { return e }
                case 53: Nav.shared.escape()
                default: return e
                }
                return nil
            }
        }
    }
}

// MARK: - List

struct SideList: View {
    /// One flat list, so a row that changes groups stays the same row and never shows an old selection.
    private enum Line: Hashable { case title(String), item(Nav.Item) }
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let selected = nav.selected
        let groups = nav.groups
        ScrollViewReader { proxy in
            Scroll {
                LazyVStack(alignment: .leading, spacing: 1) {
                    ForEach(groups.flatMap { [.title($0.title)] + $0.items.map { .item($0) } } as [Line], id: \.self) { line in
                        switch line {
                        case .title(let t):
                            Text(t).font(.system(size: 12, weight: .semibold))
                                .foregroundStyle(t.hasPrefix("All ") ? Theme.good : Theme.soft)
                                .padding(.horizontal, 10).padding(.top, 14).padding(.bottom, 5)
                                .accessibilityAddTraits(.isHeader)
                        case .item(let i): ListRow(item: i, selected: i == selected)
                        }
                    }
                    if groups.isEmpty {
                        Text(nav.q.isEmpty ? "Nothing here yet" : "Nothing found").font(.system(size: 13)).foregroundStyle(Theme.soft).padding(.horizontal, 10).padding(.top, 16)
                    }
                }
                .padding(.horizontal, 10).padding(.bottom, 12)
            }
            .onChange(of: selected) { _, s in
                guard let s else { return }
                // The first row brings its heading along.
                let to: Line = groups.first?.items.first == s ? .title(groups[0].title) : .item(s)
                if reduceMotion { proxy.scrollTo(to) } else { withAnimation(.easeOut(duration: 0.12)) { proxy.scrollTo(to) } }
            }
        }
        .accessibilityLabel(nav.page.rawValue)
    }
}

struct ListRow: View {
    let item: Nav.Item
    let selected: Bool
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @State private var over = false

    var body: some View {
        Button { nav.select(item); nav.focusSearch += 1 } label: {
            content
                .padding(.horizontal, 10)
                .frame(maxWidth: .infinity, minHeight: 38, alignment: .leading)
                .background(selected ? Theme.selection : (over ? Theme.hover : .clear), in: RoundedRectangle(cornerRadius: 9, style: .continuous))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .contextMenu { context }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(spoken)
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction { nav.select(item) }
        .accessibilityAction(named: "Do the main action") { nav.select(item); nav.runMain() }
        // On top of the row, because a button inside a button gets no clicks.
        .overlay(alignment: .trailing) { pill.padding(.trailing, 10).accessibilityHidden(true) }
        .onHover { over = $0 }
    }

    /// The fix, for rows that have one.
    private var fix: MenuEntry? {
        switch item {
        case .key(let n): return store.tokens.first { $0.name == n && $0.needsAttention }.map { nav.mainAction($0) }
        case .tip(let id): return nav.tips.first { $0.id == id }.map { MenuEntry(title: $0.button, run: $0.run) }
        case .tool(let id): return store.tools.first { $0.id == id && $0.automatic != false && ["partial", "missing"].contains($0.status) }.flatMap { nav.toolAction($0) }
        case .server(let id):
            guard let s = store.integrations?.mcp_servers?.first(where: { $0.id == id }), s.move != nil, let a = nav.serverAction(s) else { return nil }
            return MenuEntry(title: "Move", run: a.run)
        default: return nil
        }
    }
    @ViewBuilder private var pill: some View {
        if let a = fix { Button(a.title) { nav.select(item); a.run() }.buttonStyle(PillButton(strong: selected)).disabled(!a.enabled) }
    }
    @ViewBuilder private var context: some View {
        switch item {
        case .key(let n): if let t = store.tokens.first(where: { $0.name == n }) { MenuItems(entries: nav.actions(t)) }
        case .tip(let id): if let t = nav.tips.first(where: { $0.id == id }), t.hideable { Button("Don't Suggest This Again") { store.hiddenTips.insert(t.id) } }
        default: EmptyView()
        }
    }

    @ViewBuilder private var content: some View {
        switch item {
        case .key(let n):
            if let t = store.tokens.first(where: { $0.name == n }) {
                if t.needsAttention {
                    Row2(title: t.name, detail: KeyWords.short(t), tint: t.rank == 0 ? Theme.bad : Theme.warn) { ProviderMark(provider: t.provider, name: t.name) } action: { pill }.help(t.name)
                } else {
                    Row1(title: t.name, trailing: KeyWords.trailing(t), barred: t.agents != nil) { ProviderMark(provider: t.provider, name: t.name) }.help(t.name)
                }
            }
        case .tip(let id):
            if let t = nav.tips.first(where: { $0.id == id }) {
                Row2(title: t.title, detail: t.short, tint: Theme.soft, truncation: .tail) { SymbolMark(symbol: t.symbol) } action: { pill }.help(t.title)
            }
        case .folder(let f):
            Row1(title: f, trailing: store.knownFolders.first { $0.folder == f }.map { Fmt.count($0.keys.count, "key") } ?? "", truncation: .head) { SymbolMark(symbol: "folder.fill") }.help(f)
        case .task(let id):
            if let t = store.tasks.first(where: { $0.id == id }) {
                Row2(title: t.title, detail: [t.summary, Fmt.ago(t.last)].filter { !$0.isEmpty }.joined(separator: ", "), tint: t.blocked.isEmpty ? Theme.soft : Theme.warn) { ActorMark(actor: t.mark) } action: { EmptyView() }
            }
        case .command(let c): Row1(title: c, trailing: shortcut(c)) { SymbolMark(symbol: "return") }
        case .tool(let id):
            if let t = store.tools.first(where: { $0.id == id }) {
                if t.status == "partial" || t.status == "missing" {
                    Row2(title: t.name, detail: t.status == "partial" ? "Partly connected" : "Not connected", tint: t.status == "partial" ? Theme.warn : Theme.soft) { ToolMark(id: t.id) } action: { pill }
                } else {
                    Row1(title: t.name, check: t.status == "connected") { ToolMark(id: t.id) }.opacity(t.status == "not_installed" ? 0.6 : 1)
                }
            }
        case .server(let id):
            if let s = store.integrations?.mcp_servers?.first(where: { $0.id == id }) {
                if s.status == "exposed" || s.status == "check" {
                    Row2(title: s.title, detail: s.isWholeFile ? "Couldn't be read" : (s.status == "exposed" ? "Plain key in \(s.appName ?? "a settings file")" : "Needs a look, \(s.appName ?? "a settings file")"), tint: s.status == "exposed" ? Theme.warn : Theme.soft) { SymbolMark(symbol: "server.rack") } action: { pill }
                } else {
                    Row1(title: s.title, trailing: s.appName ?? "", check: s.status == "protected") { SymbolMark(symbol: "server.rack") }
                }
            }
        case .health:
            let p = store.problems
            Row2(title: "Your setup", detail: p.count == 1 ? p[0].title : "\(p.count) things to fix", tint: Theme.warn) { SymbolMark(symbol: "stethoscope", tint: Theme.warn) } action: { EmptyView() }
        }
    }

    private func shortcut(_ c: String) -> String { c.hasPrefix("Add a Key") ? "⌘N" : (c.hasPrefix("Check All") ? "⇧⌘K" : "") }

    private var spoken: String {
        switch item {
        case .key(let n): return store.tokens.first { $0.name == n }.map(KeyWords.spoken) ?? n
        case .tip(let id): return nav.tips.first { $0.id == id }.map { "\($0.title), \($0.short)" } ?? ""
        case .folder(let f): return "Folder \(f)"
        case .task(let id): return store.tasks.first { $0.id == id }.map { "\($0.title), \($0.summary)" } ?? ""
        case .command(let c): return c
        case .tool(let id): return store.tools.first { $0.id == id }.map { "\($0.name), \(IntegrationWords.tool($0.status))" } ?? ""
        case .server(let id): return store.integrations?.mcp_servers?.first { $0.id == id }.map { "\($0.title), MCP server, \(IntegrationWords.server($0.status))" } ?? ""
        case .health: return "Your setup, \(Fmt.count(store.problems.count, "thing")) to fix"
        }
    }
}

/// One line: mark, name, quiet detail.
private struct Row1<Mark: View>: View {
    let title: String
    var trailing = ""
    var truncation = Text.TruncationMode.middle
    var check = false
    var barred = false // not for every agent
    @ViewBuilder var mark: Mark
    var body: some View {
        HStack(spacing: 6) {
            mark.padding(.trailing, 4)
            Text(title).font(.system(size: 13, weight: .medium)).foregroundStyle(Theme.ink).lineLimit(1).truncationMode(truncation)
            if barred { Image(systemName: "hand.raised.fill").font(.system(size: 9)).foregroundStyle(Theme.soft).help("Not for every AI agent") }
            Spacer(minLength: 0)
            Text(trailing).font(.system(size: 12)).monospacedDigit().foregroundStyle(Theme.soft).lineLimit(1).fixedSize()
            if check { Image(systemName: "checkmark").font(.system(size: 11, weight: .bold)).foregroundStyle(Theme.good) }
        }
    }
}

/// Two lines: what it is, what is wrong, and the fix.
private struct Row2<Mark: View, Action: View>: View {
    let title: String
    let detail: String
    let tint: Color
    var truncation = Text.TruncationMode.middle
    @ViewBuilder var mark: Mark
    @ViewBuilder var action: Action // only keeps the room for it
    var body: some View {
        HStack(spacing: 10) {
            mark
            VStack(alignment: .leading, spacing: 1) {
                Text(title).font(.system(size: 13, weight: .medium)).foregroundStyle(Theme.ink).truncationMode(truncation)
                Text(detail).font(.system(size: 12)).foregroundStyle(tint).truncationMode(.tail)
            }
            .lineLimit(1)
            Spacer(minLength: 0)
            action.hidden()
        }
        .padding(.vertical, 7)
    }
}

// MARK: - Action bar

struct ActionBar: View {
    static let height: CGFloat = 42
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared

    var body: some View {
        HStack(spacing: 4) {
            BlindSun().fill(.white).frame(width: 17, height: 17).accessibilityHidden(true)
            status.font(.system(size: 13, weight: .semibold)).lineLimit(1).truncationMode(.middle).padding(.leading, 6)
            Spacer(minLength: 12)
            if let a = nav.mainAction { item(a.title, "↩", strong: true, enabled: a.enabled) { nav.runMain() } }
            if let t = nav.selectedToken {
                if nav.mainAction(t).title != "Check" { item("Check", "⌘K", enabled: !store.busy) { Task { await store.check(t.name) } } }
                if store.canCopy(t) { item("Copy", "⇧⌘C", hint: "Puts it on the clipboard for \(Clipboard.seconds) seconds") { Task { await store.copy(t) } } }
            }
            item("More", "⌘.") { nav.popUpActions() }
        }
        .foregroundStyle(.white)
        .padding(.leading, 16).padding(.trailing, 8)
        .frame(height: Self.height)
        .background(Theme.sunrise)
        .disabled(store.presenting)
    }

    @ViewBuilder private var status: some View {
        if let hold = store.clipboard {
            HStack(spacing: 8) {
                ClipboardCountdown(hold: hold)
                Button("Clear") { store.clearClipboard() }.buttonStyle(BarPill())
            }
        } else if let n = store.notice, !n.isError {
            Text(n.text).help(n.text).accessibilityAddTraits(.updatesFrequently)
        } else if !store.tokens.isEmpty {
            Text(store.healthSummary)
        } else {
            Text("Ocluso")
        }
    }

    private func item(_ title: String, _ key: String, strong: Bool = false, enabled: Bool = true, hint: String = "", run: @escaping () -> Void) -> some View {
        Button(action: run) {
            HStack(spacing: 6) {
                Text(title).font(.system(size: 13, weight: strong ? .semibold : .regular)).lineLimit(1)
                KeyCap(text: key)
            }
            .fixedSize()
        }
        .buttonStyle(BarButton()).disabled(!enabled).help(hint)
    }

    private struct BarButton: ButtonStyle {
        func makeBody(configuration c: Configuration) -> some View { Face(c: c) }
        struct Face: View {
            let c: Configuration
            @State private var over = false
            @Environment(\.isEnabled) private var enabled
            var body: some View {
                c.label.padding(.horizontal, 8).frame(height: 30)
                    .background(.white.opacity(c.isPressed ? 0.24 : (over ? 0.14 : 0)), in: RoundedRectangle(cornerRadius: 7, style: .continuous))
                    .opacity(enabled ? 1 : 0.55).contentShape(Rectangle()).onHover { over = $0 }
            }
        }
    }
    private struct BarPill: ButtonStyle {
        func makeBody(configuration c: Configuration) -> some View {
            c.label.font(.system(size: 11.5, weight: .semibold)).padding(.horizontal, 9).frame(height: 20)
                .background(.white.opacity(c.isPressed ? 0.4 : 0.24), in: Capsule())
        }
    }
}

/// Failures stay readable above the bar until dismissed.
struct Banners: View {
    @EnvironmentObject var store: TokenStore
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    var body: some View {
        VStack(spacing: 8) {
            if let p = store.loadState.problem, !store.tokens.isEmpty {
                banner(p) { Button("Try again") { Task { await store.retry() } }.buttonStyle(PillButton()).disabled(store.busy) }
            }
            if let n = store.notice, n.isError {
                banner(n.text) { Button { store.dismissNotice() } label: { Image(systemName: "xmark").font(.system(size: 11, weight: .bold)) }.buttonStyle(.plain).foregroundStyle(Theme.soft).accessibilityLabel("Dismiss") }
            }
        }
        .padding(12)
        .animation(reduceMotion ? nil : .easeOut(duration: 0.2), value: store.notice)
        .animation(reduceMotion ? nil : .easeOut(duration: 0.2), value: store.loadState)
    }
    private func banner(_ text: String, @ViewBuilder action: () -> some View) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(Theme.bad).accessibilityHidden(true)
            Text(text).font(.system(size: 13)).foregroundStyle(Theme.ink).lineLimit(5).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading)
            action()
        }
        .padding(12).frame(maxWidth: 640)
        .background(Theme.raised, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).strokeBorder(Theme.bad.opacity(0.45)))
        .shadow(color: .black.opacity(0.18), radius: 10, y: 3)
        .transition(.opacity)
    }
}

/// Shown in place of everything while the keys are loading or could not be read.
struct LoadStateView: View {
    @EnvironmentObject var store: TokenStore
    var body: some View {
        switch store.loadState {
        case .loading, .loaded: ProgressView("Loading your keys…").frame(maxWidth: .infinity, maxHeight: .infinity)
        case .cliMissing: InstallCLI()
        case .failed(let message): Blank(title: "Your keys could not be loaded", text: message, mood: .night) { retry }
        }
    }
    private var retry: some View { Button("Try again") { Task { await store.retry() } }.buttonStyle(MainButton()).disabled(store.busy) }
}
