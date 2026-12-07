import SwiftUI

struct MainView: View {
    @EnvironmentObject var store: TokenStore
    @Environment(\.openWindow) private var openWindow
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var search = ""

    private var filtered: [Token] {
        guard !search.isEmpty else { return store.tokens }
        return store.tokens.filter {
            $0.name.localizedCaseInsensitiveContains(search) ||
            ($0.provider ?? "").localizedCaseInsensitiveContains(search) ||
            ($0.commands ?? []).joined(separator: " ").localizedCaseInsensitiveContains(search)
        }
    }

    var body: some View {
        NavigationSplitView(columnVisibility: Binding(get: { store.sidebarHidden ? .detailOnly : .all }, set: { store.sidebarHidden = $0 == .detailOnly })) {
            sidebar
                .navigationSplitViewColumnWidth(min: 240, ideal: 280, max: 360)
        } detail: {
            Group {
                if store.route == .activity {
                    ActivityView()
                } else if let t = store.selectedToken {
                    TokenDetail(token: t).id(t.name)
                } else {
                    Overview()
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .overlay(alignment: .bottom) { banners }
        }
        .searchable(text: $search, placement: .sidebar, prompt: "Filter tokens")
        .toolbar {
            ToolbarItemGroup(placement: .primaryAction) {
                if store.busy { ProgressView().controlSize(.small) }
                Button { Task { await store.check() } } label: {
                    Label("Check All", systemImage: "checkmark.shield").labelStyle(.titleAndIcon)
                }
                .disabled(store.busy || store.tokens.isEmpty || store.loadState == .cliMissing)
                .help("Test every token against its provider (network)")
                Button { store.sheet = .agents } label: { Label("Agents", systemImage: "sparkles").labelStyle(.titleAndIcon) }
                    .disabled(store.loadState == .cliMissing)
                    .help("Set up or remove the shell & AI agent integration")
                Button { store.sheet = .add } label: { Label("Add Token", systemImage: "plus").labelStyle(.titleAndIcon) }
                    .disabled(store.loadState == .cliMissing)
                    .help("Store a new token in \(Token.storeLabel(store.defaultStore)) (⌘N)")
            }
        }
        .sheet(item: $store.sheet) { kind in
            switch kind {
            case .add: TokenForm(mode: .add).environmentObject(store)
            case .edit(let t): TokenForm(mode: .edit(t)).environmentObject(store)
            case .rotate(let t): RotateForm(token: t).environmentObject(store)
            case .agents: AgentSetupView().environmentObject(store)
            case .importRC: ImportView().environmentObject(store)
            case .awsProfile: AWSProfileForm().environmentObject(store)
            case .importFile(let url): ImportFileView(url: url).environmentObject(store)
            }
        }
        .confirmationDialog("Delete \(store.deleting?.name ?? "")?", isPresented: Binding(get: { store.deleting != nil }, set: { if !$0 { store.deleting = nil } }),
                            presenting: store.deleting) { t in
            Button("Delete from \(t.storeLabel)", role: .destructive) { Task { await delete(t) } }
        } message: { t in Text(t.hasValue ? "The value is removed from \(t.storeLabel). \(t.inOnePassword ? "" : "This cannot be undone.")" : "Your AWS profile itself is not changed.") }
        .onAppear { store.openMainWindow = { openWindow(id: "main") } }
        .task { await store.refresh() }
    }

    private func delete(_ t: Token) async {
        let r = await store.perform(["rm", t.name, "--yes"])
        guard r.ok else { return store.failed("Could not delete \(t.name): \(r.message)") }
        if store.route == .token(t.name) { store.route = .overview }
        store.succeeded("Deleted \(t.name).")
    }

    // MARK: Sidebar

    private var sidebar: some View {
        let attention = filtered.filter(\.needsAttention).sorted { ($0.rank, $0.name) < ($1.rank, $1.name) }
        let unverified = filtered.filter(\.isUnverified)
        let healthy = filtered.filter(\.isHealthy)
        return List(selection: $store.route) {
            Section {
                Label("Overview", systemImage: "square.grid.2x2").tag(Route.overview)
                Label {
                    HStack {
                        Text("Activity")
                        Spacer()
                        let blocked = store.newBlockedCount
                        if blocked > 0 {
                            Text("\(blocked)").font(.caption.weight(.bold)).padding(.horizontal, 6).padding(.vertical, 1)
                                .background(.red.opacity(0.2), in: Capsule()).foregroundStyle(.red)
                                .help("\(blocked) new blocked attempt\(blocked == 1 ? "" : "s")")
                                .accessibilityLabel("\(blocked) new blocked")
                        }
                    }
                } icon: { Image(systemName: "list.bullet.rectangle.portrait") }
                .tag(Route.activity)
            }
            if store.tokens.isEmpty, store.loadState == .loaded {
                Text("No tokens yet").foregroundStyle(.secondary)
            }
            if !attention.isEmpty {
                Section("Needs attention") { ForEach(attention) { row($0) } }
            }
            if !unverified.isEmpty {
                Section("Not verified") { ForEach(unverified) { row($0) } }
            }
            if !healthy.isEmpty {
                Section("Healthy") { ForEach(healthy) { row($0) } }
            }
        }
        .listStyle(.sidebar)
        .onDeleteCommand { store.deleting = store.selectedToken }
        .overlay {
            if filtered.isEmpty, !store.tokens.isEmpty { ContentUnavailableView.search(text: search) }
        }
        .safeAreaInset(edge: .bottom) {
            HStack(spacing: 6) {
                Image(systemName: "lock.fill").font(.caption)
                Text("Values live in \(store.storesInUse)").font(.caption)
            }
            .foregroundStyle(.secondary)
            .frame(maxWidth: .infinity)
            .padding(.vertical, 8)
        }
    }

    private func row(_ t: Token) -> some View {
        HStack(spacing: 10) {
            ProviderBadge(provider: t.provider, size: 28)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 4) {
                    Text(t.name).font(.body.weight(.medium)).lineLimit(1)
                    if let agents = t.agents {
                        Image(systemName: agents.isEmpty ? "hand.raised.fill" : "person.crop.circle.badge.checkmark").font(.caption2).foregroundStyle(.secondary)
                            .help(agents.isEmpty ? "Off-limits to AI agents" : "Only \(agents.map(Agents.label).joined(separator: ", "))")
                            .accessibilityLabel(agents.isEmpty ? "Off-limits to AI agents" : "Limited to some agents")
                    }
                }
                Text(HealthStyle.subtitle(t)).font(.caption).foregroundStyle(t.needsAttention ? HealthStyle.color(t) : .secondary).lineLimit(1)
            }
            Spacer(minLength: 4)
            HealthIcon(token: t)
        }
        .padding(.vertical, 3)
        .tag(Route.token(t.name))
        .contextMenu {
            Button("Check Now") { Task { await store.check(t.name) } }.disabled(store.busy)
            if t.hasValue {
                Button("Copy Value (clears in \(Clipboard.seconds)s)") { Task { await store.copy(t) } }
                Button("Rotate…") { store.sheet = .rotate(t) }
            } else if store.canSignIn(t) {
                Button("Sign In…") { Task { await store.signIn(t) } }.disabled(store.busy)
            }
            Button("Edit…") { store.sheet = .edit(t) }
            Divider()
            Button("Delete…", role: .destructive) { store.deleting = t }
        }
    }

    // MARK: Banners

    @ViewBuilder private var banners: some View {
        VStack(spacing: 8) {
            // With no tokens to show, Overview explains the problem itself.
            if let p = store.loadState.problem, !store.tokens.isEmpty || store.route == .activity {
                Banner(symbol: "exclamationmark.triangle.fill", tint: .orange) { Text(p) } action: {
                    Button("Retry") { Task { await store.retry() } }.disabled(store.busy)
                }
            }
            if let n = store.notice {
                Banner(symbol: n.isError ? "exclamationmark.triangle.fill" : "checkmark.circle.fill", tint: n.isError ? .red : .green) {
                    Text(n.text)
                } action: {
                    Button { store.dismissNotice() } label: { Image(systemName: "xmark") }
                        .buttonStyle(.borderless).accessibilityLabel("Dismiss")
                }
            }
            if let hold = store.clipboard {
                Banner(symbol: "doc.on.clipboard.fill", tint: .orange) { ClipboardCountdown(hold: hold) } action: {
                    Button("Clear Now") { store.clearClipboard() }
                }
            }
        }
        .padding(16)
        .animation(reduceMotion ? nil : .spring(duration: 0.3), value: store.loadState)
        .animation(reduceMotion ? nil : .spring(duration: 0.3), value: store.notice)
        .animation(reduceMotion ? nil : .spring(duration: 0.3), value: store.clipboard)
    }
}

/// "GITHUB_TOKEN is on the clipboard. Clears in 0:23."
struct ClipboardCountdown: View {
    let hold: ClipboardHold
    var body: some View {
        Text("\(hold.name) is on the clipboard. Clears in ")
            + Text(timerInterval: Date()...max(Date(), hold.until), countsDown: true).monospacedDigit()
            + Text(".")
    }
}

struct Banner<Message: View, Action: View>: View {
    let symbol: String
    let tint: Color
    @ViewBuilder var message: Message
    @ViewBuilder var action: Action
    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Image(systemName: symbol).foregroundStyle(tint)
            message.font(.callout).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading)
            action
        }
        .padding(12)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 12))
        .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(tint.opacity(0.4)))
        .shadow(radius: 8, y: 2)
        .transition(.move(edge: .bottom).combined(with: .opacity))
    }
}

// MARK: - Overview (no selection)

struct Overview: View {
    @EnvironmentObject var store: TokenStore

    var body: some View {
        if store.tokens.isEmpty, store.loadState != .loaded {
            LoadStateView()
        } else if store.tokens.isEmpty {
            ScrollView {
                VStack(spacing: 24) {
                    VStack(spacing: 8) {
                        Image(systemName: "key.horizontal").font(.system(size: 44)).foregroundStyle(.secondary).accessibilityHidden(true)
                        Text("Welcome to TokenWard").font(.largeTitle.weight(.bold))
                        Text("Store an API token once. Commands like tofu and gh will get it automatically, and AI agents can use it without seeing it.")
                            .foregroundStyle(.secondary).multilineTextAlignment(.center).frame(maxWidth: 460)
                    }
                    GettingStarted(dismissable: false).frame(maxWidth: 620)
                }
                .padding(28).padding(.top, 24).frame(maxWidth: .infinity)
            }
        } else {
            ScrollView {
                VStack(alignment: .leading, spacing: 22) {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Overview").font(.largeTitle.weight(.bold))
                        Text(store.healthSummary + ".").foregroundStyle(.secondary)
                    }
                    if !store.guideDismissed, store.guideSteps.contains(where: { !$0.done }) { GettingStarted(dismissable: true) }
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 180), spacing: 12)], spacing: 12) {
                        StatTile(value: "\(store.tokens.count)", label: "Tokens", symbol: "key.horizontal.fill", tint: .accentColor)
                        StatTile(value: "\(store.attentionCount)", label: "Need attention", symbol: "exclamationmark.triangle.fill",
                                 tint: store.attentionCount > 0 ? .orange : .green)
                        StatTile(value: "\(expiringSoon)", label: "Expiring soon", symbol: "calendar.badge.clock", tint: .purple)
                            .help("Tokens that expire within 30 days")
                        StatTile(value: lastCheckText, label: "Last checked", symbol: "checkmark.shield.fill", tint: .teal)
                    }
                    let attention = store.tokens.filter(\.needsAttention).sorted { ($0.rank, $0.name) < ($1.rank, $1.name) }
                    if !attention.isEmpty {
                        Card(title: "Needs attention", symbol: "bell.badge.fill") {
                            VStack(spacing: 0) {
                                ForEach(attention) { t in
                                    Button { store.route = .token(t.name) } label: {
                                        HStack(spacing: 10) {
                                            ProviderBadge(provider: t.provider, size: 26)
                                            VStack(alignment: .leading, spacing: 1) {
                                                Text(t.name).font(.body.weight(.medium))
                                                Text(t.health.reasons?.first ?? "").font(.caption).foregroundStyle(.secondary)
                                            }
                                            Spacer()
                                            HealthPill(token: t)
                                            Image(systemName: "chevron.right").foregroundStyle(.tertiary)
                                        }
                                        .padding(.vertical, 8).contentShape(Rectangle())
                                    }
                                    .buttonStyle(.plain)
                                    if t.id != attention.last?.id { Divider() }
                                }
                            }
                        }
                    }
                    Card(title: "Upcoming", symbol: "calendar") {
                        // Past dates are already under "Needs attention".
                        let upcoming = store.tokens.flatMap { t in
                            [(t.expires_at, "expires"), (t.health.rotation_due, "rotation due")].compactMap { d, what in d.map { (t, $0, what) } }
                        }.filter { $0.1 > Date() }.sorted { $0.1 < $1.1 }
                        if upcoming.isEmpty {
                            Text("No upcoming expiry or rotation dates. Run Check All to read real expiry dates from GitHub and GitLab, or set a rotation policy when editing a token.")
                                .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                        } else {
                            ForEach(Array(upcoming.prefix(8).enumerated()), id: \.offset) { _, item in
                                let (t, d, what) = item
                                HStack {
                                    Text(t.name).font(.body.weight(.medium))
                                    Text(what).foregroundStyle(.secondary)
                                    Spacer()
                                    Text(Fmt.long(d)).monospacedDigit()
                                    Text("(\(Fmt.ago(d)))").foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                }
                .padding(28)
                .frame(maxWidth: 980, alignment: .leading)
            }
        }
    }

    private var expiringSoon: Int {
        store.tokens.filter { (0...30).contains($0.health.expires_in_days ?? -1) && ($0.expires_at ?? .distantPast) > Date() }.count
    }

    private var lastCheckText: String {
        let dates = store.tokens.compactMap { $0.last_check?.at }
        guard let latest = dates.max() else { return "Never" }
        return Fmt.ago(latest)
    }
}

// MARK: - Getting started

struct GuideStep: Identifiable {
    var id: String { title }
    let title: String
    let detail: String
    let done: Bool
    let button: String
    let sheet: SheetKind
}

extension TokenStore {
    var guideSteps: [GuideStep] {
        let agents = ["claude", "codex", "cursor"]
        var steps = [
            GuideStep(title: "Add your first token", detail: "Paste it once. It is stored in \(Token.storeLabel(defaultStore)).",
                      done: !tokens.isEmpty, button: "Add Token…", sheet: .add),
            GuideStep(title: "Turn on the shell integration", detail: "Lets commands like gh and tofu get their tokens automatically. You review every change first.",
                      done: setupStatus.isEmpty || setupStatus["shell"] == "set up", button: "Review…", sheet: .agents),
            GuideStep(title: "Connect your AI agents", detail: "Claude Code, Codex and Cursor can then use tokens without reading them.",
                      done: setupStatus.isEmpty || agents.contains { setupStatus[$0] == "set up" }, button: "Review…", sheet: .agents),
        ]
        if !rcFindings.isEmpty {
            let n = rcFindings.count
            steps.append(GuideStep(title: "Move \(n) token\(n == 1 ? "" : "s") out of your shell files", detail: "Every program you start can read these, including AI agents.",
                                   done: false, button: "Import…", sheet: .importRC))
        }
        return steps
    }
}

struct GettingStarted: View {
    let dismissable: Bool
    @EnvironmentObject var store: TokenStore

    var body: some View {
        Card(title: "Getting started", symbol: "flag.fill") {
            VStack(alignment: .leading, spacing: 12) {
                ForEach(store.guideSteps) { s in
                    HStack(alignment: .firstTextBaseline, spacing: 10) {
                        Image(systemName: s.done ? "checkmark.circle.fill" : "circle").foregroundStyle(s.done ? .green : .secondary)
                            .accessibilityLabel(s.done ? "Done" : "To do")
                        VStack(alignment: .leading, spacing: 2) {
                            Text(s.title).fontWeight(.medium)
                            if !s.done { Text(s.detail).font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true) }
                        }
                        Spacer()
                        if !s.done { Button(s.button) { store.sheet = s.sheet } }
                    }
                }
                if dismissable { Button("Hide this guide") { store.guideDismissed = true }.buttonStyle(.link).font(.callout) }
            }
        }
    }
}

/// Shown in place of the token list while it is loading or could not be read.
struct LoadStateView: View {
    @EnvironmentObject var store: TokenStore

    var body: some View {
        switch store.loadState {
        case .loading, .loaded:
            ProgressView("Loading tokens…")
        case .cliMissing:
            ContentUnavailableView {
                Label("Command-line tool not found", systemImage: "terminal")
            } description: {
                Text("TokenWard needs the tokenward command-line tool. Your stored tokens are not affected. Run ./install.sh from the tokenward repository, then try again.\n\nLooked in:\n\(CLI.installPaths.joined(separator: "\n"))")
                    .textSelection(.enabled)
            } actions: { retry }
        case .failed(let message):
            ContentUnavailableView {
                Label("Could not load tokens", systemImage: "exclamationmark.triangle")
            } description: {
                Text(message).textSelection(.enabled)
            } actions: { retry }
        }
    }

    private var retry: some View {
        Button("Try Again") { Task { await store.retry() } }
            .buttonStyle(.borderedProminent).controlSize(.large).disabled(store.busy)
    }
}

// MARK: - Token detail

struct TokenDetail: View {
    let token: Token
    @EnvironmentObject var store: TokenStore
    @State private var recent: [AuditEntry] = []

    var body: some View {
        let t = token
        ScrollView {
            VStack(alignment: .leading, spacing: 20) {
                header(t)
                actions(t)
                if t.needsAttention, let reasons = t.health.reasons, !reasons.isEmpty {
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(reasons, id: \.self) { r in
                            Label { Text(r) } icon: { Image(systemName: HealthStyle.symbol(t)).foregroundStyle(HealthStyle.color(t)) }
                        }
                    }
                    .padding(14)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(HealthStyle.color(t).opacity(0.1), in: RoundedRectangle(cornerRadius: 12))
                }
                Grid(horizontalSpacing: 14, verticalSpacing: 14) {
                    if t.hasValue {
                        GridRow {
                            expiryCard(t).frame(maxHeight: .infinity, alignment: .top)
                            rotationCard(t).frame(maxHeight: .infinity, alignment: .top)
                        }
                    }
                    GridRow {
                        checkCard(t).frame(maxHeight: .infinity, alignment: .top)
                        usageCard(t).frame(maxHeight: .infinity, alignment: .top)
                    }
                }
                Card(title: "Use it", symbol: "terminal.fill") {
                    VStack(alignment: .leading, spacing: 8) {
                        if let cmds = t.commands, !cmds.isEmpty {
                            if let shell = store.setupStatus["shell"], shell != "set up" {
                                HStack {
                                    Label("This needs the shell integration, which is not set up.", systemImage: "exclamationmark.triangle.fill").font(.callout)
                                    Button("Set Up…") { store.sheet = .agents }
                                }
                            }
                            Text("Injected automatically when you or an agent run these commands:").font(.callout).foregroundStyle(.secondary)
                            ForEach(cmds.prefix(3), id: \.self) { CommandSnippet(command: example(for: $0)) }
                        }
                        Text("Anything else:").font(.callout).foregroundStyle(.secondary)
                        CommandSnippet(command: "tokenward run -t \(t.name) -- <command>")
                    }
                }
                Card(title: "Recent activity", symbol: "list.bullet.rectangle.portrait") {
                    if recent.isEmpty {
                        Text("Nothing yet. Every use, check and blocked attempt for this token shows up here.").font(.callout).foregroundStyle(.secondary)
                    } else {
                        VStack(alignment: .leading, spacing: 0) {
                            ForEach(recent) { ActivityRow(e: $0, compact: true) }
                        }
                        Button("Show all activity") { store.route = .activity }.buttonStyle(.link)
                    }
                }
                if let note = t.note, !note.isEmpty {
                    Card(title: "Note", symbol: "note.text") { Text(note).textSelection(.enabled) }
                }
                HStack(spacing: 8) {
                    Image(systemName: "lock.shield.fill").foregroundStyle(.green)
                    Text(!t.hasValue ? "Nothing is stored. Each use gets temporary credentials for the AWS profile \(t.aws_profile ?? "")." : "The value is stored in \(t.storeLabel)\(t.inOnePassword ? " (Touch ID-protected)" : "") and is never displayed. Copy puts it on the clipboard for \(Clipboard.seconds) seconds.")
                        .font(.callout).foregroundStyle(.secondary)
                }
            }
            .padding(28)
            .frame(maxWidth: 980, alignment: .leading)
        }
        .task(id: store.activityRevision) {
            if let log = await store.log([t.name, "-n", "40"]), !Task.isCancelled { recent = Array(log.prefix(6)) }
        }
    }

    private func example(for cmd: String) -> String {
        switch cmd {
        case "tofu", "terraform": return "\(cmd) plan"
        case "gh": return "gh pr list"
        case "glab": return "glab mr list"
        case "aws": return "aws sts get-caller-identity"
        default: return cmd
        }
    }

    private func header(_ t: Token) -> some View {
        HStack(alignment: .center, spacing: 16) {
            ProviderBadge(provider: t.provider, size: 56)
            VStack(alignment: .leading, spacing: 4) {
                Text(t.name).font(.system(size: 28, weight: .bold)).textSelection(.enabled)
                HStack(spacing: 6) {
                    Text(ProviderStyle.info(t.provider).label)
                    Text("·")
                    Text(t.aws_profile ?? t.envLabels.joined(separator: ", ")).font(.system(.body, design: .monospaced))
                    Text("·")
                    Label(t.storeLabel, systemImage: t.inOnePassword ? "lock.rectangle.stack.fill" : "key.fill")
                    if let agents = t.agents {
                        Text("·")
                        Label(agents.isEmpty ? "No agents" : "Some agents", systemImage: "hand.raised.fill")
                    }
                }
                .foregroundStyle(.secondary)
            }
            Spacer()
            HealthPill(token: t)
        }
    }

    private func actions(_ t: Token) -> some View {
        HStack(spacing: 8) {
            Button { Task { await store.check(t.name) } } label: {
                Label(store.busy ? "Working…" : "Check Now", systemImage: "checkmark.shield")
            }
            .buttonStyle(.borderedProminent)
            .disabled(store.busy)
            if t.hasValue {
                Button { Task { await store.copy(t) } } label: { Label("Copy Value", systemImage: "doc.on.clipboard") }
                Button { store.sheet = .rotate(t) } label: { Label("Rotate…", systemImage: "arrow.triangle.2.circlepath") }
            } else if store.canSignIn(t) {
                Button { Task { await store.signIn(t) } } label: { Label("Sign In…", systemImage: "person.badge.key") }.disabled(store.busy)
            }
            Button { store.sheet = .edit(t) } label: { Label("Edit…", systemImage: "slider.horizontal.3") }
            Spacer()
            Button(role: .destructive) { store.deleting = t } label: { Label("Delete", systemImage: "trash") }
        }
        .controlSize(.large)
    }

    private func expiryCard(_ t: Token) -> some View {
        Card(title: "Expiry", symbol: "hourglass") {
            if let e = t.expires_at {
                let days = t.health.expires_in_days ?? 0
                Text(days < 0 ? "Expired \(-days) days ago" : (days == 0 ? "Expires today" : "In \(days) day\(days == 1 ? "" : "s")"))
                    .font(.title3.weight(.semibold))
                    .foregroundStyle(days <= (t.warn_days ?? 14) ? HealthStyle.color(t) : .primary)
                Text("\(Fmt.long(e)) · \(sourceText(t.expiry_source))").font(.callout).foregroundStyle(.secondary)
            } else {
                Text("No expiry recorded").font(.title3.weight(.semibold))
                Text(t.provider == "github" || t.provider == "gitlab"
                     ? "Check Now reads the real expiry from \(ProviderStyle.info(t.provider).label)."
                     : "Set one with Edit… if the provider doesn't report it.")
                    .font(.callout).foregroundStyle(.secondary)
            }
        }
    }

    private func sourceText(_ s: String?) -> String {
        switch s {
        case "provider": return "reported by provider"
        case "jwt": return "read from the JWT"
        case "manual": return "set manually"
        default: return "recorded"
        }
    }

    private func rotationCard(_ t: Token) -> some View {
        Card(title: "Rotation", symbol: "arrow.triangle.2.circlepath") {
            Text(t.rotated_at == nil ? "Never rotated (added \(Fmt.ago(t.created_at)))" : "Rotated \(Fmt.ago(t.rotated_at))").font(.title3.weight(.semibold))
            if let every = t.rotate_every_days, every > 0, let last = t.lastRotated {
                let elapsed = Date().timeIntervalSince(last) / 86400
                TimeBar(fraction: elapsed / Double(every))
                Text("Policy: every \(every) days · next due \(Fmt.long(t.health.rotation_due))").font(.callout).foregroundStyle(.secondary)
            } else {
                Text("No rotation policy. Set one with Edit… to get reminders.").font(.callout).foregroundStyle(.secondary)
            }
        }
    }

    private func checkCard(_ t: Token) -> some View {
        Card(title: "Last check", symbol: "checkmark.shield") {
            if let c = t.last_check {
                let ok = c.status == "valid"
                Label(ok ? "Valid" : c.status.capitalized, systemImage: ok ? "checkmark.circle.fill" : "xmark.circle.fill")
                    .font(.title3.weight(.semibold))
                    .foregroundStyle(ok ? .green : (c.status == "error" ? .gray : .red))
                Text("\(Fmt.ago(c.at))\(c.message.map { " · " + $0 } ?? "")").font(.callout).foregroundStyle(.secondary)
                if let id = c.identity, !id.isEmpty, !(c.message ?? "").contains(id) {
                    Text("Identity: \(id)").font(.callout)
                }
                if let scopes = c.scopes, !scopes.isEmpty { ChipRow(items: scopes, mono: true) }
            } else {
                Text("Never checked").font(.title3.weight(.semibold))
                Text(t.provider == nil ? "Add a provider or custom check with Edit…" : "Check Now tests it against \(ProviderStyle.info(t.provider).label).")
                    .font(.callout).foregroundStyle(.secondary)
            }
        }
    }

    private func usageCard(_ t: Token) -> some View {
        Card(title: "Where it's used", symbol: "point.3.filled.connected.trianglepath.dotted") {
            VStack(alignment: .leading, spacing: 8) {
                HStack(alignment: .firstTextBaseline) {
                    Text("Env").frame(width: 70, alignment: .leading).foregroundStyle(.secondary)
                    ChipRow(items: t.envLabels, mono: true)
                }
                HStack(alignment: .firstTextBaseline) {
                    Text("Auto for").frame(width: 70, alignment: .leading).foregroundStyle(.secondary)
                    ChipRow(items: t.commands ?? [], mono: true, tint: .accentColor, empty: "Only via tokenward run")
                }
                HStack(alignment: .firstTextBaseline) {
                    Text("Agents").frame(width: 70, alignment: .leading).foregroundStyle(.secondary)
                    if let agents = t.agents {
                        Label(agents.isEmpty ? "Off-limits" : "Only \(agents.map(Agents.label).joined(separator: ", "))", systemImage: "hand.raised.fill")
                            .labelStyle(TintedIcon(tint: .orange))
                    } else {
                        Label("Can use, never read", systemImage: "eye.slash.fill").foregroundStyle(.green)
                    }
                }
            }
            .font(.callout)
        }
    }
}
