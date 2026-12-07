import SwiftUI
import ServiceManagement
import UserNotifications

/// Brings the window to the front at launch, keeps the app (and its menu bar
/// item) alive after the window is closed, and handles notification clicks.
final class AppDelegate: NSObject, NSApplicationDelegate, UNUserNotificationCenterDelegate {
    func applicationWillFinishLaunching(_ notification: Notification) {
        if Notifier.available { UNUserNotificationCenter.current().delegate = self }
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        let nc = NotificationCenter.default
        nc.addObserver(self, selector: #selector(windowsChanged), name: NSWindow.willCloseNotification, object: nil)
        nc.addObserver(self, selector: #selector(windowsChanged), name: NSWindow.didBecomeMainNotification, object: nil)
        let menuBarOnly = TokenStore.shared.menuBarOnly
        NSApp.setActivationPolicy(menuBarOnly ? .accessory : .regular)
        if !menuBarOnly { NSApp.activate(ignoringOtherApps: true) }
        DispatchQueue.main.async {
            let main = NSApp.windows.first { $0.identifier?.rawValue.hasPrefix("main") == true || $0.title == "TokenWard" }
            if menuBarOnly { main?.close() } else { main?.makeKeyAndOrderFront(nil) }
        }
    }

    /// In menu-bar-only mode the Dock icon is there only while a window is open.
    @objc func windowsChanged() {
        DispatchQueue.main.async { // a closing window is still visible during the notification
            let open = NSApp.isHidden || NSApp.windows.contains { $0.isMiniaturized || ($0.isVisible && $0.canBecomeMain) }
            let policy: NSApplication.ActivationPolicy = TokenStore.shared.menuBarOnly && !open ? .accessory : .regular
            if NSApp.activationPolicy() != policy { NSApp.setActivationPolicy(policy) }
        }
    }

    /// The shell files and integration may have been changed in another app.
    func applicationDidBecomeActive(_ notification: Notification) { Task { await TokenStore.shared.refreshSetup() } }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        let name = response.notification.request.content.userInfo["token"] as? String
        let rotate = response.actionIdentifier == "rotate"
        await open(name, rotate: rotate)
    }

    @MainActor private func open(_ name: String?, rotate: Bool) async {
        let store = TokenStore.shared
        if store.loadState == .loading { await store.refresh() } // the click launched the app
        let token = store.tokens.first { $0.name == name }
        store.show(name.map { .token($0) } ?? .overview, sheet: rotate && token?.hasValue == true ? token.map { .rotate($0) } : nil)
    }

    /// Quitting must not leave a token behind on the clipboard.
    func applicationWillTerminate(_ notification: Notification) { TokenStore.shared.clearClipboard() }
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        if !hasVisibleWindows { TokenStore.shared.show(TokenStore.shared.route ?? .overview, sheet: TokenStore.shared.sheet) }
        return true
    }
}

@main
struct TokenWardApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @StateObject private var store = TokenStore.shared

    var body: some Scene {
        Window("TokenWard", id: "main") {
            MainView().environmentObject(store)
                .frame(minWidth: 860, minHeight: 540)
        }
        .defaultSize(width: 1100, height: 720)
        .commands { AppCommands(store: store) }

        MenuBarExtra {
            MenuBarPanel().environmentObject(store)
        } label: {
            MenuBarLabel(store: store)
        }
        .menuBarExtraStyle(.window)

        Settings {
            SettingsView().environmentObject(store).frame(width: 460)
        }
    }
}

struct MenuBarLabel: View {
    @ObservedObject var store: TokenStore
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        let n = store.attentionCount
        HStack {
            Image(systemName: store.clipboard != nil ? "doc.on.clipboard.fill" : (n > 0 ? "key.horizontal.fill" : "key.horizontal"))
                .accessibilityLabel("TokenWard")
            if n > 0 { Text("\(n)").accessibilityLabel("\(n) need attention") }
        }
        // This view lives as long as the app, so notifications can open the window through it.
        .onAppear { store.openMainWindow = { openWindow(id: "main") } }
    }
}

// MARK: - Menu commands

struct AppCommands: Commands {
    @ObservedObject var store: TokenStore

    var body: some Commands {
        let noCLI = store.loadState == .cliMissing
        let inSheet = store.presenting
        CommandGroup(replacing: .newItem) {
            Button("Add Token…") { store.show(store.route ?? .overview, sheet: .add) }.keyboardShortcut("n").disabled(noCLI || inSheet)
            Button("Add AWS Profile…") { store.show(store.route ?? .overview, sheet: .awsProfile) }.disabled(noCLI || inSheet || store.awsProfiles.isEmpty)
            Button("Import from File…") { if let url = Self.chooseFile() { store.show(store.route ?? .overview, sheet: .importFile(url)) } }.disabled(noCLI || inSheet)
            Button("Import from Shell Files…") { store.show(store.route ?? .overview, sheet: .importRC) }.disabled(noCLI || inSheet)
            Button("Shell & AI Agents…") { store.show(store.route ?? .overview, sheet: .agents) }.disabled(noCLI || inSheet)
        }
        CommandGroup(after: .textEditing) {
            Button("Find Token") { store.show(store.route ?? .overview); store.sidebarHidden = false; Self.focusSearch() }.keyboardShortcut("f").disabled(inSheet)
        }
        CommandGroup(before: .sidebar) {
            Button("Overview") { store.show(.overview) }.keyboardShortcut("1").disabled(inSheet)
            Button("Activity") { store.show(.activity) }.keyboardShortcut("2").disabled(inSheet)
            Button("Refresh") { Task { await store.retry(); await store.refreshSetup() } }.keyboardShortcut("r")
            Divider()
        }
        CommandMenu("Token") {
            let t = inSheet ? nil : store.selectedToken
            Button("Check Now") { if let t { Task { await store.check(t.name) } } }.keyboardShortcut("k").disabled(t == nil || store.busy || noCLI)
            Button("Copy Value") { if let t { Task { await store.copy(t) } } }.keyboardShortcut("c", modifiers: [.command, .shift]).disabled(t?.hasValue != true)
            Button("Rotate…") { if let t { store.show(.token(t.name), sheet: .rotate(t)) } }.keyboardShortcut("r", modifiers: [.command, .shift]).disabled(t?.hasValue != true || noCLI)
            Button("Edit…") { if let t { store.show(.token(t.name), sheet: .edit(t)) } }.keyboardShortcut("e").disabled(t == nil || noCLI)
            Button("Delete…") { if let t { store.show(.token(t.name)); store.deleting = t } }.disabled(t == nil || noCLI)
            Divider()
            Button("Check All") { Task { await store.check() } }.keyboardShortcut("k", modifiers: [.command, .shift])
                .disabled(store.busy || store.tokens.isEmpty || noCLI)
        }
    }

    static func chooseFile() -> URL? {
        let p = NSOpenPanel()
        p.message = "Choose a .env file, .npmrc or ~/.aws/credentials"
        p.showsHiddenFiles = true
        p.directoryURL = FileManager.default.homeDirectoryForCurrentUser
        return p.runModal() == .OK ? p.url : nil
    }

    /// `.searchFocused` needs macOS 15, so find the sidebar's search field directly.
    static func focusSearch() {
        func find(_ v: NSView?) -> NSSearchField? {
            guard let v else { return nil }
            return v as? NSSearchField ?? v.subviews.lazy.compactMap { find($0) }.first
        }
        // Wait for a closed window or a hidden sidebar to appear.
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.35) {
            for w in NSApp.windows where w.isVisible && w.canBecomeMain {
                if let f = find(w.contentView?.superview), !f.isHiddenOrHasHiddenAncestor { w.makeKeyAndOrderFront(nil); w.makeFirstResponder(f); return }
            }
        }
    }
}

// MARK: - Menu bar popover

struct MenuBarPanel: View {
    @EnvironmentObject var store: TokenStore

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Image(systemName: "key.horizontal.fill").foregroundStyle(.tint)
                Text("TokenWard").font(.headline)
                Spacer()
                if store.busy { ProgressView().controlSize(.small) }
            }
            Text(summary).font(.callout).foregroundStyle(store.attentionCount > 0 ? .orange : .secondary)
            if let hold = store.clipboard {
                HStack(alignment: .firstTextBaseline) {
                    ClipboardCountdown(hold: hold).font(.caption)
                    Spacer()
                    Button("Clear Now") { store.clearClipboard() }.controlSize(.small)
                }
            }
            if let n = store.notice {
                Text(n.text).font(.caption).foregroundStyle(n.isError ? .red : .secondary).lineLimit(3)
            }
            Divider()
            if !store.tokens.isEmpty {
                ScrollView {
                    VStack(spacing: 2) {
                        ForEach(store.tokens.sorted { ($0.rank, $0.name) < ($1.rank, $1.name) }) { t in
                            Button { store.show(.token(t.name)) } label: {
                                HStack(spacing: 8) {
                                    ProviderBadge(provider: t.provider, size: 22)
                                    VStack(alignment: .leading, spacing: 0) {
                                        Text(t.name).font(.callout.weight(.medium)).lineLimit(1)
                                        Text(HealthStyle.subtitle(t)).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                                    }
                                    Spacer()
                                    HealthIcon(token: t)
                                }
                                .padding(.vertical, 4).padding(.horizontal, 6)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .contextMenu {
                                Button("Check Now") { Task { await store.check(t.name) } }.disabled(store.busy)
                                if t.hasValue {
                                    Button("Copy Value (clears in \(Clipboard.seconds)s)") { Task { await store.copy(t) } }
                                    Button("Rotate…") { store.show(.token(t.name), sheet: .rotate(t)) }
                                } else if store.canSignIn(t) {
                                    Button("Sign In…") { Task { await store.signIn(t) } }.disabled(store.busy)
                                }
                            }
                        }
                    }
                }
                .frame(maxHeight: 260)
                Divider()
            }
            HStack {
                Button { Task { await store.check() } } label: { Label("Check All", systemImage: "checkmark.shield") }
                    .disabled(store.busy || store.tokens.isEmpty || store.loadState == .cliMissing)
                Spacer()
                Button("Open TokenWard") { store.show(store.route ?? .overview) }.buttonStyle(.borderedProminent)
            }
            HStack {
                SettingsLink { Text("Settings…") }.buttonStyle(.link)
                    // Without a Dock icon the app is not active, and Settings would open behind other windows.
                    .simultaneousGesture(TapGesture().onEnded { NSApp.setActivationPolicy(.regular); NSApp.activate(ignoringOtherApps: true) })
                Spacer()
                Button("Quit") { NSApp.terminate(nil) }.buttonStyle(.link)
            }
            .font(.caption)
        }
        .padding(14)
        .frame(width: 320)
    }

    private var summary: String {
        if !store.tokens.isEmpty { return store.healthSummary }
        switch store.loadState {
        case .loading: return "Loading tokens…"
        case .loaded: return "No tokens yet. Open TokenWard to add one."
        case .cliMissing: return "The tokenward command-line tool was not found."
        case .failed: return "Could not load tokens. Open TokenWard for details."
        }
    }
}

// MARK: - Settings

struct SettingsView: View {
    @EnvironmentObject var store: TokenStore
    @State private var launchAtLogin = SMAppService.mainApp.status == .enabled
    @State private var backend = "keychain"
    @State private var savedBackend = "keychain" // what the CLI last reported
    @State private var backendBusy = true // until the first load finishes, and while saving
    @State private var backendError: String?
    @State private var savedLaunchAtLogin = SMAppService.mainApp.status == .enabled
    @State private var loginError: String?

    var body: some View {
        Form {
            Section("Background checks") {
                Toggle("Check tokens with their providers periodically", isOn: $store.backgroundChecks)
                Stepper("Every \(store.checkIntervalHours) hours", value: $store.checkIntervalHours, in: 1...168)
                    .disabled(!store.backgroundChecks)
                Text("Expiry, rotation and health are re-evaluated every minute offline. Background checks only contact each token's own provider.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            Section("Storage") {
                Picker("Store new tokens in", selection: $backend) {
                    Text("macOS Keychain").tag("keychain")
                    Text("1Password").tag("1password")
                }
                .onChange(of: backend) { _, v in
                    guard v != savedBackend else { return } // loaded or reverted, not picked
                    backendBusy = true
                    Task {
                        defer { backendBusy = false }
                        let r = await CLI.run(["backend", "set", v])
                        if r.ok { savedBackend = v; store.defaultStore = v; backendError = nil } else { backendError = r.message; backend = savedBackend }
                    }
                }
                .disabled(backendBusy)
                if let e = backendError { InlineError(text: e) }
                Text("1Password needs the op CLI with \u{201C}Integrate with 1Password CLI\u{201D} enabled (1Password > Settings > Developer). Move existing tokens with: tokenward migrate --to 1password")
                    .font(.caption).foregroundStyle(.secondary)
            }
            Section("Security") {
                // Turning it off needs the same proof, or it would protect nothing.
                Toggle("Ask for Touch ID or password before copying a value", isOn: Binding(get: { store.authBeforeCopy }, set: { on in
                    if on { store.authBeforeCopy = true; return }
                    Task { if await TokenStore.authenticate("turn off the check before copying") { store.authBeforeCopy = false } }
                }))
                Text("1Password asks by itself. This does not change who can read the macOS Keychain.").font(.caption).foregroundStyle(.secondary)
            }
            Section("General") {
                Toggle("Launch at login", isOn: $launchAtLogin)
                    .onChange(of: launchAtLogin) { _, on in
                        guard on != savedLaunchAtLogin else { return } // reverted after a failure
                        do {
                            if on { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() }
                            savedLaunchAtLogin = on
                            loginError = nil
                        } catch {
                            loginError = error.localizedDescription
                            launchAtLogin = savedLaunchAtLogin
                        }
                    }
                if let e = loginError { InlineError(text: e) }
                Toggle("Run in the menu bar only", isOn: $store.menuBarOnly)
                Text("No window at launch, and no Dock icon while the window is closed.").font(.caption).foregroundStyle(.secondary)
                LabeledContent("CLI", value: CLI.binaryPath ?? "not found").font(.caption.monospaced())
            }
        }
        .formStyle(.grouped)
        .padding(.vertical, 8)
        .task {
            await store.refreshSetup()
            savedBackend = store.defaultStore
            backend = savedBackend
            backendBusy = false
        }
    }
}
