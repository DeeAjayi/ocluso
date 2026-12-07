import SwiftUI

// MARK: - Add / edit

struct TokenForm: View {
    enum Mode { case add, edit(Token) }
    let mode: Mode
    @EnvironmentObject var store: TokenStore
    @Environment(\.dismiss) private var dismiss

    @State private var name = ""
    @State private var storeChoice = "default"
    @State private var value = ""      // add only; never pre-filled
    @State private var env = ""
    @State private var provider = "auto"
    @State private var commands = ""
    @State private var commandEnv = ""
    @State private var agentAccess = "all" // all | some | none
    @State private var chosenAgents: Set<String> = []
    @State private var manualExpiry = false
    @State private var expiryDate = Calendar.current.date(byAdding: .day, value: 90, to: Date())!
    @State private var hadManualExpiry = false
    @State private var rotateEvery = 0
    @State private var checkCmd = ""
    @State private var checkURL = ""
    @State private var apiURL = ""
    @State private var note = ""
    @State private var showAdvanced = false
    @State private var error: String?
    @State private var saving = false

    private var isAdd: Bool { if case .add = mode { return true }; return false }
    private var existing: Token? { if case .edit(let t) = mode { return t }; return nil }
    private var providers: [String] {
        let all = store.providers.map(\.name)
        return ["auto"] + (all.isEmpty ? [provider].filter { $0 != "auto" && $0 != "none" } : all) + ["none"]
    }
    private var isProfile: Bool { existing?.hasValue == false }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 12) {
                ProviderBadge(provider: provider == "auto" ? existing?.provider : provider, size: 36)
                VStack(alignment: .leading) {
                    Text(isAdd ? "Add Token" : "Edit \(name)").font(.title2.weight(.bold))
                    Text(isAdd ? "The value goes straight into \(targetStore)." : "Settings only. Use Rotate to change the value.")
                        .font(.callout).foregroundStyle(.secondary)
                }
                Spacer()
            }
            .padding([.horizontal, .top], 20).padding(.bottom, 8)

            Form {
                Section("Token") {
                    TextField("Name", text: $name, prompt: Text("GITHUB_TOKEN"))
                        .disabled(!isAdd)
                    if isAdd {
                        SecureField("Value", text: $value, prompt: Text("Paste the token"))
                        Picker("Store in", selection: $storeChoice) {
                            Text("Default (\(Token.storeLabel(store.defaultStore)))").tag("default")
                            Text("macOS Keychain").tag("keychain")
                            Text("1Password").tag("1password")
                        }
                    } else if let t = existing {
                        LabeledContent("Stored in", value: t.storeLabel)
                    }
                    if isAdd, !store.awsProfiles.isEmpty {
                        Button("Use an AWS profile (SSO) instead…") { store.sheet = .awsProfile }.buttonStyle(.link)
                    }
                    Picker("Provider", selection: $provider) {
                        ForEach(providers, id: \.self) { p in
                            Text(p == "auto" ? "Detect automatically" : (p == "none" ? "None" : ProviderStyle.info(p).label)).tag(p)
                        }
                    }
                    .disabled(isProfile)
                }
                Section {
                    TextField("Environment variables", text: $env, prompt: Text(name.isEmpty ? "same as name" : name.uppercased().replacingOccurrences(of: "-", with: "_")))
                    TextField("Per-command names", text: $commandEnv, prompt: Text("gh=GH_TOKEN, glab=GITLAB_TOKEN"))
                    TextField("Inject into commands", text: $commands, prompt: Text("tofu, terraform, gh"))
                    Picker("AI agents", selection: $agentAccess) {
                        Text("All may use it").tag("all")
                        Text("Only some").tag("some")
                        Text("None").tag("none")
                    }
                    if agentAccess == "some" {
                        ForEach(agentChoices, id: \.self) { a in
                            Toggle(Agents.label(a), isOn: Binding(get: { chosenAgents.contains(a) }, set: { if $0 { chosenAgents.insert(a) } else { chosenAgents.remove(a) } }))
                        }
                        Text("Agents are recognised by the name they give themselves. Choose None for tokens no agent should ever use.")
                            .font(.caption).foregroundStyle(.secondary)
                    }
                } header: { Text("Usage") } footer: {
                    Text("The secret is injected under every variable name listed; per-command names apply only when that command runs. Commands under \u{201C}Inject into\u{201D} receive it automatically. Agents can run them but never see the value.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Section("Lifecycle") {
                    Toggle("Set an expiry date", isOn: $manualExpiry)
                    if manualExpiry {
                        DatePicker("Expires", selection: $expiryDate, displayedComponents: .date)
                    } else if let e = existing?.expires_at {
                        LabeledContent("Expires", value: "\(Fmt.long(e)) (\(existing?.expiry_source ?? "recorded"))")
                    }
                    Picker("Rotate every", selection: $rotateEvery) {
                        Text("No policy").tag(0)
                        ForEach(rotationChoices, id: \.self) { d in Text("\(d) days").tag(d) }
                    }
                }
                Section {
                    DisclosureGroup("Custom validity check & API URL", isExpanded: $showAdvanced) {
                        TextField("Check command", text: $checkCmd, prompt: Text("aws sts get-caller-identity"))
                        TextField("Check URL", text: $checkURL, prompt: Text("https://api.vendor.com/v1/me"))
                        TextField("API base URL", text: $apiURL, prompt: Text("GitHub Enterprise / self-hosted GitLab"))
                    }
                    TextField("Note", text: $note, prompt: Text("Optional"))
                }
            }
            .formStyle(.grouped)

            HStack {
                if let e = error {
                    Label(e, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red).font(.callout).lineLimit(3)
                }
                Spacer()
                if saving { ProgressView().controlSize(.small) }
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction).disabled(saving)
                Button(isAdd ? "Store in \(targetStore)" : "Save") { Task { await save() } }
                    .keyboardShortcut(.defaultAction)
                    .buttonStyle(.borderedProminent)
                    .disabled(saving || name.isEmpty || (isAdd && trimmed.isEmpty) || (agentAccess == "some" && chosenAgents.isEmpty))
            }
            .padding(16)
        }
        .frame(width: 560, height: 640)
        .interactiveDismissDisabled(saving)
        .onAppear(perform: load)
    }

    private var targetStore: String { Token.storeLabel(storeChoice == "default" ? store.defaultStore : storeChoice) }
    private var trimmed: String { value.trimmingCharacters(in: .whitespacesAndNewlines) }

    /// Known agents, those already allowed, and any seen in the last day.
    private var agentChoices: [String] {
        let seen = Set(store.activity.filter(\.isAgent).map(\.actor)
            .filter { $0 != "mcp-client" && $0.range(of: "^[a-z0-9][a-z0-9:._-]{0,47}$", options: .regularExpression) != nil }).union(existing?.agents_allowed ?? [])
        return Agents.known + seen.subtracting(Agents.known).sorted()
    }

    private var rotationChoices: [Int] {
        var c = [30, 60, 90, 180, 365]
        if rotateEvery > 0 && !c.contains(rotateEvery) { c.append(rotateEvery); c.sort() }
        return c
    }

    private func load() {
        guard let t = existing else { return }
        name = t.name
        env = (t.env ?? []).joined(separator: ", ")
        provider = t.provider ?? "none"
        commands = (t.commands ?? []).joined(separator: ", ")
        commandEnv = (t.command_env ?? [:]).keys.sorted().flatMap { cmd in (t.command_env?[cmd] ?? []).map { "\(cmd)=\($0)" } }.joined(separator: ", ")
        agentAccess = t.agents.map { $0.isEmpty ? "none" : "some" } ?? "all"
        chosenAgents = Set(t.agents ?? [])
        hadManualExpiry = t.expiry_source == "manual"
        manualExpiry = hadManualExpiry
        if hadManualExpiry, let e = t.expires_at { expiryDate = e }
        rotateEvery = t.rotate_every_days ?? 0
        checkCmd = t.check?.command ?? ""
        checkURL = t.check?.url ?? ""
        apiURL = t.api_url ?? ""
        note = t.note ?? ""
        showAdvanced = !checkCmd.isEmpty || !checkURL.isEmpty || !apiURL.isEmpty
    }

    private func save() async {
        saving = true
        defer { saving = false }
        // Accept commas, spaces or both between items.
        let clean = { (s: String) in s.split { $0 == "," || $0.isWhitespace }.joined(separator: ",") }
        var args = [isAdd ? "add" : "edit", name.trimmingCharacters(in: .whitespaces)]
        if !env.isEmpty && !isProfile { args += ["--env", clean(env)] }
        if provider != "auto" && !isProfile { args += ["--provider", provider] }
        args += ["--for", clean(commands)]
        if !isProfile { args += ["--command-env", clean(commandEnv.replacingOccurrences(of: #"\s*([=:])\s*"#, with: "$1", options: .regularExpression))] }
        if manualExpiry {
            args += ["--expires", Fmt.day.string(from: expiryDate)]
        } else if hadManualExpiry {
            args += ["--expires", "never"]
        }
        args += ["--rotate-every", "\(rotateEvery)d"]
        args.append(agentAccess == "none" ? "--no-agents" : (agentAccess == "all" ? "--agents" : "--agents=" + chosenAgents.sorted().joined(separator: ",")))
        if !checkCmd.isEmpty || !isAdd { args += ["--check-cmd", checkCmd] }
        if !checkURL.isEmpty || !isAdd { args += ["--check-url", checkURL] }
        if !apiURL.isEmpty || !isAdd { args += ["--api-url", apiURL] }
        if !note.isEmpty || !isAdd { args += ["--note", note] }
        if isAdd && storeChoice != "default" { args += ["--store", storeChoice] }
        if isAdd { args.append("--stdin") }
        let r = await store.perform(args, stdin: isAdd ? trimmed : nil)
        guard r.ok else { error = r.message; return } // keep the pasted value for another try
        value = ""
        store.succeeded(isAdd ? "Added \(args[1])." : "Saved \(args[1]).")
        dismiss()
    }
}

// MARK: - Rotate

struct RotateForm: View {
    let token: Token
    @EnvironmentObject var store: TokenStore
    @Environment(\.dismiss) private var dismiss
    @State private var value = ""
    @State private var checkFirst = true
    @State private var confirmAuto = false
    @State private var expiryDate = Date()
    @State private var error: String?
    @State private var saving = false

    /// The date was typed in by hand, so only the user knows the new one.
    private var manualExpiry: Bool { token.expiry_source == "manual" && token.expires_at != nil }
    private var canCheck: Bool { token.check != nil || !["", "custom"].contains(token.provider ?? "") }

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            HStack(spacing: 12) {
                ProviderBadge(provider: token.provider, size: 36)
                VStack(alignment: .leading) {
                    Text("Rotate \(token.name)").font(.title2.weight(.bold))
                    Text(token.rotated_at == nil ? "Never rotated" : "Last rotated \(Fmt.ago(token.rotated_at))").font(.callout).foregroundStyle(.secondary)
                }
            }
            VStack(alignment: .leading, spacing: 8) {
                step(1, "Create a new token \(providerName.map { "at \($0)" } ?? "at its provider") with the same scopes.")
                if let scopes = token.last_check?.scopes, !scopes.isEmpty { ChipRow(items: scopes, mono: true).padding(.leading, 30) }
                if let url = ProviderStyle.tokenPage(token) { Link("Open \(url.host() ?? "")", destination: url).font(.callout).padding(.leading, 30) }
                step(2, "Paste it below. It replaces the old value in \(token.storeLabel).")
                step(3, "Revoke the old token at the provider once everything works.")
            }
            SecureField("New value", text: $value, prompt: Text("Paste the new token"))
                .textFieldStyle(.roundedBorder).controlSize(.large)
            if manualExpiry { DatePicker("New expiry date (as shown by the provider)", selection: $expiryDate, displayedComponents: .date) }
            if canCheck {
                // One half of a key pair can fail until the other is rotated, so the CLI saves it anyway.
                Toggle(token.check?.with?.isEmpty == false ? "Check the new value" : "Check the new value first, and keep the old one if it is rejected", isOn: $checkFirst)
            }
            if let e = error { InlineError(text: e) }
            HStack {
                if token.provider == "gitlab" {
                    Button("Let GitLab Replace It…") { confirmAuto = true }.disabled(saving)
                        .help("GitLab creates the new token and TokenWard stores it")
                }
                if saving { ProgressView().controlSize(.small) }
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction).disabled(saving)
                Button("Rotate") { Task { await rotate() } }
                    .keyboardShortcut(.defaultAction).buttonStyle(.borderedProminent).disabled(saving || trimmed.isEmpty)
            }
        }
        .padding(22).frame(width: 520)
        .interactiveDismissDisabled(saving)
        .confirmationDialog("Let GitLab replace \(token.name)?", isPresented: $confirmAuto) {
            Button("Replace Token", role: .destructive) { Task { await rotateAuto() } }
        } message: { Text("GitLab creates a new token and revokes the old one at once. Anything outside TokenWard that uses the old value stops working.") }
        .onAppear {
            let days = token.rotate_every_days ?? 0
            expiryDate = Calendar.current.date(byAdding: .day, value: days > 0 ? days : 90, to: Date())!
        }
    }

    private var trimmed: String { value.trimmingCharacters(in: .whitespacesAndNewlines) }
    private func rotateAuto() async {
        saving = true
        defer { saving = false }
        error = nil
        let r = await store.perform(["rotate", token.name, "--auto", "--yes"] + (manualExpiry ? ["--expires", Fmt.day.string(from: expiryDate)] : []))
        guard r.ok else { error = r.message; return }
        store.succeeded("GitLab replaced \(token.name). The old value is revoked.")
        dismiss()
    }

    private var providerName: String? { ["", "custom", "jwt"].contains(token.provider ?? "") ? nil : ProviderStyle.info(token.provider).label }

    /// `rotate` exits 0 only if the new value was stored.
    private func rotate() async {
        saving = true
        defer { saving = false }
        error = nil
        var args = ["rotate", token.name, "--stdin"]
        if manualExpiry { args += ["--expires", Fmt.day.string(from: expiryDate)] }
        let check = canCheck && checkFirst
        if check { args.append("--check") }
        let r = await store.perform(args, stdin: trimmed)
        guard r.ok else { error = r.message; return } // keep the pasted value for another try
        value = ""
        if check, let t = store.tokens.first(where: { $0.name == token.name }) {
            let result = CheckResponse(recorded: t)
            if result.passed { store.succeeded("Rotated. " + result.summary) } else { store.failed("Rotated, but " + result.summary) }
        } else {
            store.succeeded("Rotated \(token.name).")
        }
        dismiss()
    }

    private func step(_ n: Int, _ text: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text("\(n)").font(.caption.weight(.bold)).frame(width: 20, height: 20)
                .background(Color.accentColor.opacity(0.2), in: Circle())
            Text(text).font(.callout).fixedSize(horizontal: false, vertical: true)
        }
    }
}

// MARK: - AWS profile

/// Adds a token that stands for an AWS profile. Nothing is stored.
struct AWSProfileForm: View {
    @EnvironmentObject var store: TokenStore
    @Environment(\.dismiss) private var dismiss
    @State private var profile = ""
    @State private var name = ""
    @State private var commands = ""
    @State private var agents = false
    @State private var error: String?
    @State private var saving = false

    var body: some View {
        VStack(spacing: 0) {
            VStack(alignment: .leading, spacing: 4) {
                Text("Add AWS Profile").font(.title2.weight(.bold))
                Text("Commands get temporary credentials from your AWS sign-in. Nothing is stored.").font(.callout).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, alignment: .leading).padding([.horizontal, .top], 20)
            Form {
                Picker("Profile", selection: $profile) {
                    ForEach(store.awsProfiles) { Text($0.sso ? "\($0.name) (SSO)" : $0.name).tag($0.name) }
                }
                TextField("Name", text: $name)
                TextField("Inject into commands", text: $commands, prompt: Text("aws, tofu (optional)"))
                Toggle("AI agents may use it", isOn: $agents)
            }
            .formStyle(.grouped)
            HStack {
                if let e = error { InlineError(text: e) }
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction).disabled(saving)
                Button("Add") { Task { await add() } }.keyboardShortcut(.defaultAction).buttonStyle(.borderedProminent)
                    .disabled(saving || name.isEmpty || profile.isEmpty)
            }
            .padding(16)
        }
        .frame(width: 520, height: 360)
        .onAppear { profile = store.awsProfiles.first?.name ?? "" }
        .onChange(of: profile, initial: true) { old, new in if name.isEmpty || name == Self.tokenName(old) { name = Self.tokenName(new) } }
    }

    /// Profile names may hold characters a token name can't.
    private static func tokenName(_ profile: String) -> String {
        profile.isEmpty ? "" : "aws-" + profile.replacingOccurrences(of: "[^A-Za-z0-9_.-]+", with: "-", options: .regularExpression)
    }

    private func add() async {
        saving = true
        defer { saving = false }
        let list = commands.split { $0 == "," || $0.isWhitespace }.joined(separator: ",")
        let r = await store.perform(["add", name, "--aws-profile", profile, "--for", list, agents ? "--agents" : "--no-agents"])
        guard r.ok else { error = r.message; return }
        store.route = .token(name)
        store.succeeded("Added \(name).")
        dismiss()
    }
}

// MARK: - Import from a file

/// Lists credentials in a .env, .npmrc or ~/.aws/credentials file. The CLI
/// copies the chosen ones into the store; this view never sees a value.
struct ImportFileView: View {
    let url: URL
    @EnvironmentObject var store: TokenStore
    @Environment(\.dismiss) private var dismiss
    @State private var items: [ImportResponse.Item]?
    @State private var chosen: Set<String> = []
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Import from \(url.lastPathComponent)").font(.title2.weight(.bold))
            Text("The file is not changed, so it still holds these values in plain text afterwards.").font(.callout).foregroundStyle(.secondary)
            if let items, !items.isEmpty {
                List(items) { i in
                    Toggle(isOn: Binding(get: { chosen.contains(i.name) && i.action == "import" }, set: { if $0 { chosen.insert(i.name) } else { chosen.remove(i.name) } })) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(i.name).font(.system(.body, design: .monospaced).weight(.medium))
                            Text("Line \(i.line)" + (i.reason.map { ": \($0)" } ?? (i.provider.map { " · \(ProviderStyle.info($0).label)" } ?? ""))).font(.caption).foregroundStyle(.secondary)
                        }
                    }
                    .disabled(i.action != "import")
                }
                .listStyle(.bordered)
            } else {
                Group { if items == nil, error == nil { ProgressView() } else { ContentUnavailableView("No credentials found", systemImage: "doc.text.magnifyingglass") } }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            if let e = error { InlineError(text: e) }
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Import \(chosen.count)") { Task { await run() } }.keyboardShortcut(.defaultAction).buttonStyle(.borderedProminent)
                    .disabled(store.busy || chosen.isEmpty)
            }
        }
        .padding(22).frame(width: 600, height: 480)
        .task {
            let r = await CLI.run(["import", url.path, "--dry-run", "--json"])
            guard let d = try? JSONDecoder().decode(ImportResponse.self, from: Data(r.stdout.utf8)) else { error = r.message; return }
            items = d.items
            chosen = Set(d.items.filter { $0.action == "import" }.map(\.name))
        }
    }

    private func run() async {
        let r = await store.perform(["import", url.path, "--only", chosen.sorted().joined(separator: ","), "--yes", "--json"])
        guard r.ok else { error = r.message; return }
        store.succeeded("Imported \(chosen.count) token\(chosen.count == 1 ? "" : "s").")
        dismiss()
    }
}

// MARK: - Import from shell files

/// Lists tokens exported in shell files. The CLI copies a value straight into
/// the store, and removes a line only if its value is still the stored one.
/// This view never sees a value.
struct ImportView: View {
    @EnvironmentObject var store: TokenStore
    @Environment(\.dismiss) private var dismiss
    @State private var loading = true
    @State private var error: String?
    @State private var removing: (finding: RCFinding, plan: CleanupResponse.Line)? // waiting for confirmation

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Tokens in your shell files").font(.title2.weight(.bold))
            Text("Every program you start can read these, including AI agents. Import each one, then remove its line.")
                .font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            if store.rcFindings.isEmpty {
                Group {
                    if loading { ProgressView() } else { ContentUnavailableView("No tokens found", systemImage: "checkmark.circle", description: Text("Your shell files don't export any tokens.")) }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                List(store.rcFindings) { row($0) }.listStyle(.bordered)
            }
            if let e = error { InlineError(text: e) }
            HStack {
                if store.busy { ProgressView().controlSize(.small) }
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
        }
        .padding(22).frame(width: 640, height: 460)
        .task { await store.refreshSetup(); loading = false }
        .confirmationDialog("Remove \(removing?.finding.name ?? "") from line \(removing?.finding.line ?? 0)?",
                            isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }), presenting: removing) { r in
            Button("Remove Line", role: .destructive) { Task { await remove(r.finding) } }
            if r.plan.unbound == true, let t = store.tokens.first(where: { $0.name == r.plan.stored_as }) {
                Button("Choose Commands First…") { store.sheet = .edit(t) }
            }
        } message: { r in Text(warning(r.plan)) }
    }

    private func warning(_ p: CleanupResponse.Line) -> String {
        let name = p.stored_as ?? p.name
        var s = "The value stays stored in TokenWard as \(name)."
        if p.unbound == true { s += " No command gets it automatically yet, so programs that rely on this variable will stop getting it." }
        if p.in_git == true { s += " This file is in a Git repository, so its history may still contain the value." }
        return s + " It was in plain text, so consider rotating it."
    }

    /// Asks the CLI what it would do with this line. Compares values, so 1Password may prompt.
    private func prepareRemoval(_ f: RCFinding) async {
        error = nil
        let r = await store.perform(["cleanup", f.location, "--dry-run", "--json"])
        guard let plan = (try? JSONDecoder().decode(CleanupResponse.self, from: Data(r.stdout.utf8)))?.rc.first else { error = r.message; return }
        if plan.action == "remove" { removing = (f, plan) } else { error = "Line \(f.line) was left alone: \(plan.reason ?? "it can't be removed safely")." }
    }

    private func remove(_ f: RCFinding) async {
        let r = await store.perform(["cleanup", f.location, "--yes", "--json"])
        if !r.ok { error = r.message }
        await store.refreshSetup()
    }

    private func row(_ f: RCFinding) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text(f.name).font(.system(.body, design: .monospaced).weight(.medium))
                Text(f.location.replacingOccurrences(of: NSHomeDirectory(), with: "~")).font(.caption).foregroundStyle(.secondary)
                Text(advice(f)).font(.callout).fixedSize(horizontal: false, vertical: true)
            }
            Spacer()
            if f.stored_as == nil, f.kind == "literal" {
                Button("Import") { Task { await add(f) } }.disabled(store.busy)
            }
            if f.stored_as != nil, f.kind == "literal" {
                Button("Remove Line…") { Task { await prepareRemoval(f) } }.disabled(store.busy)
            }
            Button("Open File") { open(f) }
        }
        .padding(.vertical, 4)
    }

    private func advice(_ f: RCFinding) -> String {
        if let s = f.stored_as { return "TokenWard has \(s) for this. Check that it works, then remove line \(f.line)." }
        if f.kind != "literal" { return "Set by a command, so there is no value to import. Add the token by hand, then delete line \(f.line)." }
        return "Not in TokenWard yet."
    }

    private func add(_ f: RCFinding) async {
        error = nil
        let r = await store.perform(["add", f.name, "--from-rc", f.location])
        if !r.ok { error = r.message }
        await store.refreshSetup()
    }

    private func open(_ f: RCFinding) {
        // Dotfiles have no default app.
        NSWorkspace.shared.open([URL(fileURLWithPath: f.file)], withApplicationAt: URL(fileURLWithPath: "/System/Applications/TextEdit.app"), configuration: NSWorkspace.OpenConfiguration())
    }
}

// MARK: - Agent setup

struct AgentSetupView: View {
    @EnvironmentObject var store: TokenStore
    @Environment(\.dismiss) private var dismiss
    @State private var status: [String: String] = [:]
    @State private var diff = ""
    @State private var loading = true
    @State private var removing = false
    @State private var result: String?
    @State private var resultOK = true

    private let components: [(String, String, String)] = [
        ("shell", "Shell", "terminal.fill"), ("claude", "Claude Code", "sparkles"),
        ("codex", "Codex", "chevron.left.forwardslash.chevron.right"), ("cursor", "Cursor", "cursorarrow.rays"),
    ]

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 12) {
                Image(systemName: "sparkles").font(.title).foregroundStyle(.purple)
                    .frame(width: 44, height: 44).background(.purple.opacity(0.14), in: RoundedRectangle(cornerRadius: 10))
                VStack(alignment: .leading, spacing: 2) {
                    Text("Shell & AI agents").font(.title2.weight(.bold))
                    Text("Shims on your PATH, guard hooks, instructions and an MCP server, so agents can use tokens without reading them.")
                        .font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                }
            }
            HStack(spacing: 10) {
                ForEach(components, id: \.0) { c in
                    let s = status[c.0] ?? "…"
                    let on = s == "set up"
                    HStack(spacing: 6) {
                        Image(systemName: c.2)
                        Text(c.1).fontWeight(.medium)
                        Image(systemName: on ? "checkmark.circle.fill" : (s.hasPrefix("partial") ? "circle.lefthalf.filled" : "circle"))
                            .foregroundStyle(on ? .green : .secondary)
                    }
                    .padding(.horizontal, 10).padding(.vertical, 6)
                    .background(.background.secondary, in: Capsule())
                    .help(s)
                }
            }
            Picker("", selection: $removing) {
                Text("Set up").tag(false)
                Text("Remove").tag(true)
            }
            .pickerStyle(.segmented).labelsHidden().frame(width: 220)

            Text(removing ? "These changes will undo everything setup added. Files you haven't touched since are restored exactly."
                          : "Review the exact changes. Your existing settings are kept, and Remove undoes all of it.")
                .font(.callout).foregroundStyle(.secondary)

            ZStack {
                if loading {
                    ProgressView()
                } else {
                    DiffView(text: diff)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(.background, in: RoundedRectangle(cornerRadius: 10))
            .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(.separator))

            if let r = result {
                Label(r, systemImage: resultOK ? "checkmark.circle.fill" : "exclamationmark.triangle.fill")
                    .foregroundStyle(resultOK ? .green : .red).font(.callout).lineLimit(3)
            }
            HStack {
                Text("Equivalent CLI: tokenward \(removing ? "teardown" : "setup")").font(.caption.monospaced()).foregroundStyle(.secondary)
                Spacer()
                Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
                Button(removing ? "Remove Integration" : "Apply Changes") {
                    Task {
                        let r = await CLI.run([removing ? "teardown" : "setup", "--yes"])
                        resultOK = r.ok
                        result = r.ok ? (removing ? "Removed. Your tokens are still stored." : "Applied. Open a new terminal and restart your agents.") : r.message
                        await reload()
                        await store.refreshSetup()
                    }
                }
                .keyboardShortcut(.defaultAction)
                .buttonStyle(.borderedProminent)
                .tint(removing ? .red : .accentColor)
                .disabled(loading || diff.hasPrefix("Nothing"))
            }
        }
        .padding(22).frame(width: 860, height: 640)
        .task(id: removing) { await reload() }
    }

    private func reload() async {
        loading = true
        let s = await CLI.run(["setup", "--status", "--json"])
        if let d = try? JSONDecoder().decode([String: String].self, from: Data(s.stdout.utf8)) { status = d }
        let d = await CLI.run([removing ? "teardown" : "setup", "--dry-run", "--diff"])
        diff = d.ok ? d.stdout : d.message
        loading = false
    }
}

/// Colourised unified diff.
struct DiffView: View {
    let text: String
    var body: some View {
        ScrollView([.vertical, .horizontal]) {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(Array(text.split(separator: "\n", omittingEmptySubsequences: false).enumerated()), id: \.offset) { _, line in
                    let l = String(line)
                    Text(l.isEmpty ? " " : l)
                        .font(.system(size: 11.5, design: .monospaced))
                        .foregroundStyle(color(l))
                        .fontWeight(l.hasPrefix("# [") ? .bold : .regular)
                        .padding(.top, l.hasPrefix("# [") ? 10 : 0)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(bg(l))
                }
            }
            .padding(12)
            .textSelection(.enabled)
        }
    }
    private func color(_ l: String) -> Color {
        if l.hasPrefix("+++") || l.hasPrefix("---") { return .secondary }
        if l.hasPrefix("+") { return .green }
        if l.hasPrefix("-") { return .red }
        if l.hasPrefix("@@") { return .cyan }
        if l.hasPrefix("#") { return .primary }
        return .secondary
    }
    private func bg(_ l: String) -> Color {
        if l.hasPrefix("+") && !l.hasPrefix("+++") { return .green.opacity(0.08) }
        if l.hasPrefix("-") && !l.hasPrefix("---") { return .red.opacity(0.08) }
        return .clear
    }
}
