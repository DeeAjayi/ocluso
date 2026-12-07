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

    private var firstRun: Bool { (store.tokens.isEmpty || store.settingUp && welcomed) && store.asks.isEmpty && store.loadState == .loaded && nav.page == .keys && nav.q.isEmpty }

    var body: some View {
        GeometryReader { _ in
            HStack(spacing: 0) {
                Rail()
                VStack(spacing: 0) {
                    CommandBar()
                    content.frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
            .padding(.top, nav.topInset)
            .overlay(alignment: .bottom) { VStack(spacing: 8) { Banners(); Toast() }.padding(.bottom, 14) }
        }
        .background(Aurora())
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

    @ViewBuilder private var content: some View {
        if store.tokens.isEmpty, store.loadState != .loaded {
            LoadStateView()
        } else if firstRun {
            Welcome().onAppear { welcomed = true }.onDisappear { welcomed = false }
        } else if let item = nav.opened, nav.q.isEmpty {
            VStack(spacing: 0) {
                BackBar()
                opened(item).frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        } else if nav.page == .activity {
            ActivityView()
        } else if !nav.q.isEmpty {
            SideList().frame(maxWidth: 620).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        } else if nav.page == .integrations {
            AgentsBoard()
        } else if nav.page == .vault {
            KeysPage()
        } else {
            HomePage()
        }
    }

    @ViewBuilder private func opened(_ item: Nav.Item) -> some View {
        switch item {
        case .key(let n):
            if let t = store.tokens.first(where: { $0.name == n }) { KeyPage(token: t).id(n) } else { gone }
        case .folder(let f): FolderPage(folder: f).id(f)
        case .tool, .server, .health: IntegrationDetail()
        case .plain: PlainPage()
        default: gone
        }
    }
    private var gone: some View {
        Blank(title: "It isn't there any more") { Button("Back") { nav.close() }.buttonStyle(MainButton(strong: false)) }
    }
}

/// The way back from an open page to the board. Escape does the same.
private struct BackBar: View {
    @ObservedObject private var nav = Nav.shared
    var body: some View {
        HStack(spacing: 6) {
            Button { nav.close() } label: {
                HStack(spacing: 5) {
                    Image(systemName: "chevron.left").font(.system(size: 11, weight: .bold))
                    Text(Rail.title(nav.page)).font(.system(size: 13, weight: .medium))
                }
                .foregroundStyle(Theme.accent).padding(.horizontal, 8).frame(height: 28).contentShape(Rectangle())
            }
            .buttonStyle(.plain).help("Back (Esc)").accessibilityLabel("Back")
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 26).padding(.top, 8)
        .frame(maxWidth: 900).frame(maxWidth: .infinity)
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

// MARK: - Frame

/// The narrow strip on the left: the mark, the four places, and what you add or set.
struct Rail: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @Environment(\.colorScheme) private var scheme

    static func title(_ p: Nav.Page) -> String {
        switch p {
        case .keys: return "Home"
        case .vault: return "Keys"
        case .activity: return "Activity"
        case .integrations: return "Agents"
        }
    }
    private static func symbol(_ p: Nav.Page) -> String {
        switch p {
        case .keys: return "house"
        case .vault: return "key"
        case .activity: return "waveform.path.ecg"
        case .integrations: return "sparkles"
        }
    }

    var body: some View {
        VStack(spacing: 6) {
            Mark().frame(width: 34, height: 34).padding(.bottom, 16)
            ForEach(Nav.Page.allCases, id: \.self) { item($0) }
            Spacer(minLength: 0)
            Button { store.sheet = .add } label: { Image(systemName: "plus") }
                .buttonStyle(RailButton(on: false)).disabled(store.loadState == .cliMissing).help("Add a key (⌘N)").accessibilityLabel("Add a key")
            SettingsLink { Image(systemName: "gearshape") }.buttonStyle(RailButton(on: false)).help("Settings (⌘,)").accessibilityLabel("Settings")
        }
        .padding(.top, nav.fullScreen ? 18 : 56).padding(.bottom, 14)
        .frame(width: 76)
        .background(scheme == .dark ? Color.white.opacity(0.015) : Color.white.opacity(0.35))
        .overlay(alignment: .trailing) { Rectangle().fill(Theme.line.opacity(0.7)).frame(width: 1) }
    }

    private func item(_ p: Nav.Page) -> some View {
        let n = badge(p)
        return Button { nav.go(p) } label: {
            VStack(spacing: 4) {
                Image(systemName: Self.symbol(p)).frame(height: 20)
                Text(Self.title(p)).font(.system(size: 10, weight: .medium)).lineLimit(1).fixedSize()
            }
        }
            .buttonStyle(RailButton(on: nav.page == p, tall: true))
            .overlay(alignment: .topTrailing) {
                if n > 0 { Circle().fill(p == .activity ? Theme.blocked : Theme.warn).frame(width: 8, height: 8).overlay(Circle().strokeBorder(Theme.bg, lineWidth: 2).padding(-2)).offset(x: -11, y: 6) }
            }
            .help(help(p, n))
            .accessibilityLabel(Self.title(p) + (n > 0 ? ", \(n) waiting" : "")).accessibilityAddTraits(nav.page == p ? .isSelected : [])
    }
    private func badge(_ p: Nav.Page) -> Int {
        switch p {
        case .keys: return nav.needs.count
        case .activity: return store.newBlockedCount
        default: return 0
        }
    }
    private func help(_ p: Nav.Page, _ n: Int) -> String {
        switch p {
        case .keys: return n > 0 ? "Home: \(Fmt.count(n, "thing")) for you (⌘1)" : "Home (⌘1)"
        case .vault: return "All your keys (⌘2)"
        case .activity: return n > 0 ? "\(n) stopped since you last looked (⌘3)" : "Who used which key (⌘3)"
        case .integrations: return "Your AI agents and what they did (⌘4)"
        }
    }

    /// The mark from the icon: an "o" behind blinds, the middle slat in mint.
    private struct Mark: View {
        @Environment(\.colorScheme) private var scheme
        var body: some View {
            GeometryReader { g in
                ZStack(alignment: .top) {
                    ForEach(Array(Brand.slats.enumerated()), id: \.offset) { i, s in
                        Rectangle().fill(i == 1 ? Theme.hex(0x5EEAD4) : Theme.ink)
                            .frame(height: (s.1 - s.0) * g.size.height).offset(y: s.0 * g.size.height)
                    }
                }
                .frame(width: g.size.width, height: g.size.height, alignment: .top)
                .clipShape(Circle())
            }
            .shadow(color: Theme.hex(0x5EEAD4).opacity(scheme == .dark ? 0.38 : 0.3), radius: 12)
            .accessibilityHidden(true)
        }
    }
}

private struct RailButton: ButtonStyle {
    let on: Bool
    var tall = false // with its name under the symbol
    func makeBody(configuration c: Configuration) -> some View { Face(c: c, on: on, tall: tall) }
    struct Face: View {
        let c: Configuration
        let on: Bool
        let tall: Bool
        @State private var over = false
        @Environment(\.isEnabled) private var enabled
        @Environment(\.colorScheme) private var scheme
        var body: some View {
            let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
            c.label
                .font(.system(size: 17, weight: .medium)).foregroundStyle(on ? Theme.ink : (over ? Theme.ink : Theme.soft))
                .frame(width: tall ? 60 : 42, height: tall ? 54 : 42)
                .background {
                    if on {
                        shape.fill(LinearGradient(colors: [Theme.accent.opacity(0.22), Theme.accent.opacity(0.06)], startPoint: .top, endPoint: .bottom))
                            .overlay(shape.strokeBorder(Theme.accent.opacity(0.30)))
                            .shadow(color: Theme.glow(scheme).opacity(0.5), radius: 12, y: 6)
                    } else if over || c.isPressed { shape.fill(Theme.hover) }
                }
                .opacity(enabled ? 1 : 0.4).contentShape(Rectangle()).onHover { over = $0 }
        }
    }
}

/// Along the top: one field to find things with, floating, and how the agents stand.
struct CommandBar: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        HStack(spacing: 12) {
            Color.clear.frame(minWidth: 0, maxWidth: .infinity)
            HStack(spacing: 9) {
                Image(systemName: "magnifyingglass").font(.system(size: 12.5, weight: .semibold)).foregroundStyle(Theme.soft).accessibilityHidden(true)
                SearchField(text: $nav.query, prompt: prompt, focus: nav.focusSearch).frame(height: 22)
                KeyCap(text: "⌘F")
            }
            .padding(.leading, 14).padding(.trailing, 8).frame(height: 36).frame(minWidth: 240, maxWidth: 520)
            .background {
                Capsule().fill(scheme == .dark ? Color.white.opacity(0.055) : Color.white.opacity(0.8))
                    .overlay(Capsule().strokeBorder(LinearGradient(colors: scheme == .dark ? [.white.opacity(0.14), .white.opacity(0.05)] : [.black.opacity(0.06), .black.opacity(0.10)], startPoint: .top, endPoint: .bottom)))
                    .shadow(color: .black.opacity(scheme == .dark ? 0.25 : 0.06), radius: 10, y: 4)
            }
            .layoutPriority(1)
            HStack(spacing: 8) {
                Spacer(minLength: 0)
                if store.busy { ProgressView().controlSize(.small).accessibilityLabel("Working") }
                guardLine
            }
            .frame(maxWidth: .infinity)
        }
        .padding(.leading, 12).padding(.trailing, 26)
        .frame(height: 56)
        .background(DragArea())
    }

    /// One line on whether the agents here go through Ocluso.
    @ViewBuilder private var guardLine: some View {
        let agents = store.tools.filter { $0.id != "shell" && $0.status != "not_installed" }
        let on = agents.filter { $0.status == "connected" }
        if !agents.isEmpty {
            let off = !store.notes.isEmpty
            Button { nav.go(.integrations) } label: {
                HStack(spacing: 7) {
                    Circle().fill(on.isEmpty ? Theme.faint : (off ? Theme.warn : Theme.accent)).frame(width: 7, height: 7)
                        .shadow(color: on.isEmpty ? .clear : (off ? Theme.warn : Theme.accent).opacity(0.8), radius: 5)
                    Text(on.isEmpty ? "No agent connected" : (on.count == 1 ? "\(on[0].name) connected" : "\(on.count) agents connected")).font(.system(size: 12)).foregroundStyle(Theme.soft)
                }
                .lineLimit(1).fixedSize().padding(.horizontal, 10).frame(height: 28).contentShape(Capsule())
            }
            .buttonStyle(.plain)
            .help((off ? KeyWords.sentence(store.notes[0].detail ?? "") + ". " : "They use your keys through Ocluso. ") + "Click to see your agents")
            .accessibilityElement(children: .combine).accessibilityAddTraits(.isButton)
        }
    }

    private var prompt: String {
        switch nav.page {
        case .keys, .vault: return "Search keys, folders and activity"
        case .activity: return "Search activity"
        case .integrations: return "Search agents and MCP servers"
        }
    }
}

/// What just happened, in a small capsule that goes away again.
struct Toast: View {
    @EnvironmentObject var store: TokenStore
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    var body: some View {
        Group {
            if let hold = store.clipboard {
                HStack(spacing: 10) {
                    Image(systemName: "doc.on.clipboard.fill").font(.system(size: 11)).foregroundStyle(Theme.accent)
                    ClipboardCountdown(hold: hold)
                    Button("Clear") { store.clearClipboard() }.buttonStyle(PillButton())
                }
                .modifier(Capsuled())
            } else if let n = store.notice, !n.isError {
                HStack(spacing: 8) {
                    Image(systemName: "checkmark.circle.fill").font(.system(size: 12)).foregroundStyle(Theme.accent)
                    Text(n.text).lineLimit(1).truncationMode(.middle).help(n.text)
                }
                .modifier(Capsuled()).accessibilityAddTraits(.updatesFrequently)
            }
        }
        .transition(reduceMotion ? .opacity : .move(edge: .bottom).combined(with: .opacity))
        .animation(reduceMotion ? nil : .spring(response: 0.35, dampingFraction: 0.8), value: store.notice)
        .animation(reduceMotion ? nil : .spring(response: 0.35, dampingFraction: 0.8), value: store.clipboard)
    }
    private struct Capsuled: ViewModifier {
        @Environment(\.colorScheme) private var scheme
        func body(content: Content) -> some View {
            content.font(.system(size: 13, weight: .medium)).foregroundStyle(Theme.ink)
                .padding(.horizontal, 16).frame(height: 38).frame(maxWidth: 560)
                .background {
                    Capsule().fill(scheme == .dark ? Theme.hex(0x151D21) : .white)
                        .overlay(Capsule().strokeBorder(Theme.line))
                        .shadow(color: .black.opacity(scheme == .dark ? 0.5 : 0.14), radius: 18, y: 8)
                }
                .fixedSize()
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
        f.font = .systemFont(ofSize: 14)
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
            .font: NSFont.systemFont(ofSize: 14), .foregroundColor: NSColor(Theme.soft),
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
        private var watching: [NSObjectProtocol] = []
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
            // In full screen macOS draws the title bar as a band of its own, on top of whatever is under it,
            // and on some Macs it stays there. So the toolbar goes, the band gets the window's own
            // colour, and the page starts below it.
            w.backgroundColor = NSColor(Theme.bg)
            for o in watching { NotificationCenter.default.removeObserver(o) }
            let full = { [weak w] (on: Bool) in
                guard let w else { return }
                if on { w.toolbar = nil } else if w.toolbar == nil { w.toolbar = bar }
                Nav.shared.fullScreen = on
                let measure = { [weak w] in
                    guard let w else { return }
                    Nav.shared.topInset = w.styleMask.contains(.fullScreen) ? max(0, w.frame.height - w.contentLayoutRect.maxY) : 0
                }
                measure()
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.6, execute: measure)
            }
            let nc = NotificationCenter.default
            watching = [
                nc.addObserver(forName: NSWindow.willEnterFullScreenNotification, object: w, queue: .main) { _ in MainActor.assumeIsolated { full(true) } },
                nc.addObserver(forName: NSWindow.didEnterFullScreenNotification, object: w, queue: .main) { _ in MainActor.assumeIsolated { full(true) } },
                nc.addObserver(forName: NSWindow.didExitFullScreenNotification, object: w, queue: .main) { _ in MainActor.assumeIsolated { full(false) } },
            ]
            if w.styleMask.contains(.fullScreen) { full(true) }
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
                        case .title(""): EmptyView()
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
        Button { nav.select(item); nav.focusSearch += 1; go() } label: {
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

    /// A found row opens what it stands for; a command runs.
    private func go() {
        switch item {
        case .key, .folder, .tool, .server, .health, .task: nav.open(item)
        case .command: nav.runMain()
        default: break
        }
    }

    /// The fix, for rows that have one.
    private var fix: MenuEntry? {
        switch item {
        case .key(let n): return store.tokens.first { $0.name == n && $0.needsAttention }.map { nav.mainAction($0) }
        case .tip(let id): return nav.tips.first { $0.id == id }.map { MenuEntry(title: $0.button, run: $0.run) }
        case .ask: return MenuEntry(title: "Answer") {}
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
        case .ask(let id):
            if let a = store.asks.first(where: { $0.id == id }) {
                Row2(title: a.title, detail: a.short, tint: Theme.accent, truncation: .tail) { ActorMark(actor: a.agent) } action: { pill }.help(a.title)
            }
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
            Row1(title: Folder.short(f), trailing: store.knownFolders.first { $0.folder == f }.map { Fmt.count($0.keys.count, "key") } ?? "", truncation: .head) { SymbolMark(symbol: "folder.fill") }.help(f)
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
        case .plain: Row1(title: "Keys in plain text") { SymbolMark(symbol: "eye", tint: Theme.warn) }
        }
    }

    private func shortcut(_ c: String) -> String { c.hasPrefix("Add a Key") ? "⌘N" : (c.hasPrefix("Check All") ? "⇧⌘K" : "") }

    private var spoken: String {
        switch item {
        case .ask(let id): return store.asks.first { $0.id == id }.map { "\($0.title), \($0.short)" } ?? ""
        case .key(let n): return store.tokens.first { $0.name == n }.map(KeyWords.spoken) ?? n
        case .tip(let id): return nav.tips.first { $0.id == id }.map { "\($0.title), \($0.short)" } ?? ""
        case .folder(let f): return "Folder \(f)"
        case .task(let id): return store.tasks.first { $0.id == id }.map { "\($0.title), \($0.summary)" } ?? ""
        case .command(let c): return c
        case .tool(let id): return store.tools.first { $0.id == id }.map { "\($0.name), \(IntegrationWords.tool($0.status))" } ?? ""
        case .server(let id): return store.integrations?.mcp_servers?.first { $0.id == id }.map { "\($0.title), MCP server, \(IntegrationWords.server($0.status))" } ?? ""
        case .health: return "Your setup, \(Fmt.count(store.problems.count, "thing")) to fix"
        case .plain: return "Keys in plain text"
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
        .padding(.horizontal, 12)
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
