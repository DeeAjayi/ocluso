import Foundation
import AppKit
import CryptoKit
import LocalAuthentication
import UserNotifications

struct LastCheck: Codable, Hashable {
    var at: Date?
    var status: String
    var message: String?
    var identity: String?
    var scopes: [String]?
}

struct CustomCheck: Codable, Hashable {
    var command: String?
    var url: String?
    var headers: [String]?
    var with: [String]?
}

struct HealthReport: Codable, Hashable {
    var level: Int
    var status: String
    var reasons: [String]?
    var expires_in_days: Int?
    var rotation_due: Date?
    var rotation_in_days: Int?
}

/// Mirrors `tokenward list --json`. Metadata only: there is no value field.
struct Token: Codable, Identifiable, Hashable {
    var id: String { name }
    var name: String
    var env: [String]?
    var provider: String?
    var api_url: String?
    var commands: [String]?
    var command_env: [String: [String]]?
    var store: String?
    var aws_profile: String? // temporary credentials for this AWS profile; nothing stored
    var agent_denied: Bool?
    var agents_allowed: [String]? // if set, only these agents (with agent_denied)
    var note: String?
    var created_at: Date?
    var rotated_at: Date?
    var expires_at: Date?
    var expiry_source: String?
    var rotate_every_days: Int?
    var warn_days: Int?
    var check: CustomCheck?
    var last_check: LastCheck?
    var health: HealthReport

    var lastRotated: Date? { rotated_at ?? created_at }
    var inOnePassword: Bool { store == "1password" }
    /// "$GITHUB_TOKEN", "$GH_TOKEN (gh)"…
    var envLabels: [String] {
        var out = (env ?? [name]).map { "$" + $0 }
        for cmd in (command_env ?? [:]).keys.sorted() {
            for e in command_env?[cmd] ?? [] { out.append("$\(e) (\(cmd))") }
        }
        return out
    }
    var storeLabel: String { Self.storeLabel(store) }
    /// `nil` = every agent, empty = none.
    var agents: [String]? {
        if let some = agents_allowed, !some.isEmpty { return some } // agent_denied is also set then
        return agent_denied == true ? [] : nil
    }
    static func storeLabel(_ store: String?) -> String {
        switch store {
        case "1password": return "1Password"
        case "aws-profile": return "AWS profile"
        default: return "macOS Keychain"
        }
    }
    /// False for AWS profiles, which have no value to copy or rotate.
    var hasValue: Bool { aws_profile == nil }
    var needsAttention: Bool { health.level != 0 }
    /// Nothing is wrong, but no check has ever confirmed the value works.
    var isUnverified: Bool { !needsAttention && last_check?.status != "valid" }
    var isHealthy: Bool { !needsAttention && !isUnverified }
    /// List order: critical, warning, check failed, not verified, healthy.
    var rank: Int {
        switch health.level {
        case 0: return isUnverified ? 3 : 4
        case 1: return 1
        case 2: return 0
        default: return 2
        }
    }
}

struct ListResponse: Codable { var tokens: [Token] }

/// Mirrors `tokenward check --json`.
struct CheckResponse: Codable {
    struct Outcome: Codable {
        var status: String // valid | invalid | error | skipped
        var message: String?
        var identity: String?
    }
    struct Item: Codable {
        var name: String
        var result: Outcome
        var health: HealthReport
    }
    var results: [Item]

    init(results: [Item]) { self.results = results }

    /// The result the CLI recorded for `t`, e.g. by `rotate --check`.
    init(recorded t: Token) {
        let c = t.last_check
        results = [Item(name: t.name, result: Outcome(status: c?.status ?? "skipped", message: c?.message, identity: c?.identity), health: t.health)]
    }

    /// False when a token was rejected or could not be checked, or when nothing was verified.
    var passed: Bool {
        results.contains { $0.result.status == "valid" } && !results.contains { ["invalid", "error"].contains($0.result.status) }
    }

    var summary: String {
        if results.count == 1, let r = results.first {
            let detail = r.result.message.map { ": \($0)" } ?? "."
            switch r.result.status {
            case "valid":
                var s = "\(r.name) is valid"
                if let id = r.result.identity, !id.isEmpty { s += " (\(id))" }
                if let d = r.health.expires_in_days, d > 0 { s += ", expires in \(d) day\(d == 1 ? "" : "s")" }
                return s + "."
            case "invalid": return "\(r.name) is invalid\(detail)"
            case "skipped": return "\(r.name) was not checked\(detail)"
            default: return "\(r.name) could not be checked\(detail)"
            }
        }
        if results.isEmpty { return "There are no tokens to check." }
        let labels = [("valid", "valid"), ("invalid", "invalid"), ("error", "could not be checked"), ("skipped", "with no check set up")]
        let parts = labels.compactMap { status, label -> String? in
            let n = results.filter { $0.result.status == status }.count
            return n > 0 ? "\(n) \(label)" : nil
        }
        return "\(results.count) tokens: " + parts.joined(separator: ", ") + "."
    }
}

/// One line of `tokenward log --json` (never contains a value).
struct AuditEntry: Codable, Identifiable, Hashable {
    var id: String { "\(baseID)-\(seq)" }
    private var baseID: String { "\(time.timeIntervalSince1970)-\(pid ?? 0)-\(event)-\(entryID ?? "")-\((tokens ?? []).joined(separator: ","))" }
    /// Tells apart entries written in the same millisecond. Set by `joined`.
    private var seq = 0
    var time: Date
    var entryID: String?
    var event: String
    var actor: String
    var client: String? // what an MCP client calls itself
    var via: String?
    var tokens: [String]?
    var command: String?
    var cwd: String?
    var pid: Int?
    var parent: String?
    var result: String?
    var duration_ms: Int?
    /// For "access": how the command ended. Filled in by `joined`.
    var exit: String?
    var took: Int?

    enum CodingKeys: String, CodingKey {
        case time, event, actor, client, via, tokens, command, cwd, pid, parent, result, duration_ms
        case entryID = "id"
    }

    var isAgent: Bool { actor != "human" }

    /// Folds each "end" entry into the "access" it belongs to. Takes the log
    /// oldest first and returns it newest first.
    static func joined(_ log: [AuditEntry]) -> [AuditEntry] {
        var ends: [String: AuditEntry] = [:]
        for e in log where e.event == "end" { if let id = e.entryID { ends[id] = e } }
        var count: [String: Int] = [:]
        return log.compactMap { e -> AuditEntry? in
            if e.event == "end" { return nil }
            var e = e
            e.seq = count[e.baseID, default: 0]
            count[e.baseID] = e.seq + 1
            if e.event == "access", let id = e.entryID, let end = ends[id] {
                e.exit = end.result
                e.took = end.duration_ms
            }
            return e
        }.reversed()
    }
}

struct LogResponse: Codable { var entries: [AuditEntry] }

/// Mirrors `tokenward scan-rc --json --no-compare`: a token exported in a shell file.
struct RCFinding: Codable, Identifiable, Hashable {
    var id: String { location }
    var file: String
    var line: Int
    var name: String
    var kind: String // literal | command-substitution
    var stored_as: String?

    var location: String { "\(file):\(line)" }
}

struct RCResponse: Codable { var findings: [RCFinding] }

/// Mirrors `tokenward cleanup --json` for shell-file lines (never contains a value).
struct CleanupResponse: Codable {
    struct Line: Codable {
        var name: String
        var line: Int
        var stored_as: String?
        var action: String // remove | keep
        var reason: String?
        var in_git: Bool?
        var unbound: Bool? // no command gets the stored token automatically
    }
    var rc: [Line]
}

/// Mirrors `tokenward providers --json`.
struct ProviderInfo: Codable, Identifiable, Hashable {
    var id: String { name }
    var name: String
    var label: String
    var page: String?
    /// Set once at launch, so plain functions can look labels up.
    @MainActor static var all: [ProviderInfo] = []
}

struct ProvidersResponse: Codable { var providers: [ProviderInfo] }

/// Mirrors `tokenward aws-profiles --json`.
struct AWSProfile: Codable, Identifiable, Hashable {
    var id: String { name }
    var name: String
    var sso: Bool
    var region: String?
    var login: String? // the SSO profile to sign in to
}

struct AWSProfilesResponse: Codable { var profiles: [AWSProfile] }

/// Mirrors `tokenward import --json` (never contains a value).
struct ImportResponse: Codable {
    struct Item: Codable, Identifiable {
        var id: String { "\(file):\(line):\(name)" }
        var file: String
        var line: Int
        var name: String
        var provider: String?
        var action: String // import | skip | imported
        var reason: String?
    }
    var items: [Item]
}

/// Mirrors `tokenward backend --json`.
struct BackendResponse: Codable { var `default`: String }

/// What the main window shows.
enum Route: Hashable { case overview, activity, token(String) }

enum SheetKind: Identifiable {
    case add, edit(Token), rotate(Token), agents, importRC, awsProfile, importFile(URL)
    var id: String {
        switch self {
        case .add: return "add"
        case .edit(let t): return "edit-\(t.name)"
        case .rotate(let t): return "rotate-\(t.name)"
        case .agents: return "agents"
        case .importRC: return "import"
        case .awsProfile: return "aws-profile"
        case .importFile(let u): return "import-\(u.path)"
        }
    }
}

enum Agents {
    /// The agents `tokenward setup` connects.
    static let known = ["claude-code", "codex", "cursor"]
    static func label(_ name: String) -> String {
        switch name {
        case "claude-code": return "Claude Code"
        case "codex": return "Codex"
        case "cursor": return "Cursor"
        case "mcp-client": return "Unknown MCP app"
        default: return name.hasPrefix("mcp:") ? "\(name.dropFirst(4)) (MCP)" : name
        }
    }
}

enum Fmt {
    /// For the CLI, so independent of the user's calendar and digits.
    static let day: DateFormatter = {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.calendar = Calendar(identifier: .gregorian)
        f.dateFormat = "yyyy-MM-dd"
        return f
    }()
    static let rel: RelativeDateTimeFormatter = { let f = RelativeDateTimeFormatter(); f.unitsStyle = .abbreviated; return f }()
    static func date(_ d: Date?) -> String { d.map { day.string(from: $0) } ?? "—" }
    static func ago(_ d: Date?) -> String {
        guard let d else { return "never" }
        if abs(d.timeIntervalSinceNow) < 60 { return "just now" }
        return rel.localizedString(for: d, relativeTo: Date())
    }
    static func long(_ d: Date?) -> String {
        guard let d else { return "—" }
        let f = DateFormatter(); f.dateStyle = .medium; f.timeStyle = .none
        return f.string(from: d)
    }

    static func decoder() -> JSONDecoder {
        let dec = JSONDecoder()
        let withFrac = ISO8601DateFormatter()
        withFrac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let plain = ISO8601DateFormatter()
        dec.dateDecodingStrategy = .custom { d in
            let s = try d.singleValueContainer().decode(String.self)
            if let t = withFrac.date(from: s) ?? plain.date(from: s) { return t }
            throw DecodingError.dataCorrupted(.init(codingPath: d.codingPath, debugDescription: "bad date \(s)"))
        }
        return dec
    }
}

/// Whether the token list could be read. Owned by `refresh()`.
enum LoadState: Equatable {
    case loading, loaded, cliMissing, failed(String)

    var problem: String? {
        switch self {
        case .loading, .loaded: return nil
        case .cliMissing: return "The tokenward command-line tool was not found, so this list may be out of date."
        case .failed(let m): return "Could not refresh tokens: \(m)"
        }
    }
}

/// The outcome of something the user did. Never touched by `refresh()`.
struct Notice: Identifiable, Equatable {
    let id = UUID()
    let text: String
    let isError: Bool
}

@MainActor
final class TokenStore: ObservableObject {
    static let shared = TokenStore()

    @Published var tokens: [Token] = []
    /// The last 24 hours, newest first.
    @Published private(set) var activity: [AuditEntry] = []
    /// Goes up whenever `activity` changes, including when a running command ends.
    @Published private(set) var activityRevision = 0
    @Published private(set) var loadState = LoadState.loading
    @Published private(set) var notice: Notice?
    @Published private(set) var clipboard: ClipboardHold?
    /// `nil` (nothing selected) shows the overview.
    @Published var route: Route? = .overview
    @Published var sheet: SheetKind?
    @Published var deleting: Token? // waiting for confirmation
    var presenting: Bool { sheet != nil || deleting != nil }
    @Published var sidebarHidden = false
    /// Component ("shell", "claude"…) to status, from `setup --status`. Empty until loaded.
    @Published private(set) var setupStatus: [String: String] = [:]
    @Published private(set) var rcFindings: [RCFinding] = []
    @Published private(set) var awsProfiles: [AWSProfile] = []
    @Published private(set) var providers: [ProviderInfo] = []
    /// Where new tokens go: "keychain" or "1password".
    @Published var defaultStore = "keychain"
    /// Opens the main window. Set by a view, because only views can do that.
    var openMainWindow: () -> Void = {}
    @Published private var running = 0 // user actions in progress; they can overlap
    var busy: Bool { running > 0 }
    @Published var lastBackgroundCheck: Date?

    @Published var backgroundChecks: Bool = UserDefaults.standard.object(forKey: "backgroundChecks") as? Bool ?? true {
        didSet { UserDefaults.standard.set(backgroundChecks, forKey: "backgroundChecks") }
    }
    @Published var checkIntervalHours: Int = UserDefaults.standard.object(forKey: "checkIntervalHours") as? Int ?? 12 {
        didSet { UserDefaults.standard.set(checkIntervalHours, forKey: "checkIntervalHours") }
    }

    /// Hide the Dock icon while no window is open, and start without a window.
    @Published var menuBarOnly = UserDefaults.standard.bool(forKey: "menuBarOnly") {
        didSet { UserDefaults.standard.set(menuBarOnly, forKey: "menuBarOnly") }
    }
    /// Ask for Touch ID or the password before Copy Value. A speed bump against
    /// anything clicking around in this app, not a Keychain access control.
    @Published var authBeforeCopy = UserDefaults.standard.object(forKey: "authBeforeCopy") as? Bool ?? true {
        didSet { UserDefaults.standard.set(authBeforeCopy, forKey: "authBeforeCopy") }
    }
    @Published var guideDismissed = UserDefaults.standard.bool(forKey: "guideDismissed") {
        didSet { UserDefaults.standard.set(guideDismissed, forKey: "guideDismissed") }
    }
    /// Blocked attempts up to here have been seen in Activity.
    @Published private var blockedSeen = UserDefaults.standard.object(forKey: "blockedSeen") as? Date ?? .distantPast {
        didSet { UserDefaults.standard.set(blockedSeen, forKey: "blockedSeen") }
    }

    var newBlockedCount: Int { activity.filter { $0.event == "denied" && $0.time > blockedSeen }.count }
    func markBlockedSeen() {
        if let latest = activity.first(where: { $0.event == "denied" })?.time, latest > blockedSeen { blockedSeen = latest }
    }

    var selectedToken: Token? {
        guard case .token(let name) = route else { return nil }
        return tokens.first { $0.name == name }
    }

    /// "1Password", "macOS Keychain" or both, for the tokens there are.
    var storesInUse: String {
        let used = Set(tokens.filter(\.hasValue).map(\.storeLabel))
        return used.isEmpty ? Token.storeLabel(defaultStore) : used.sorted().reversed().joined(separator: " and ")
    }

    /// Opens the main window at `route`, optionally with a sheet. An open sheet
    /// is left alone, so nothing typed into it is lost.
    func show(_ route: Route, sheet: SheetKind? = nil) {
        if !presenting {
            self.route = route
            self.sheet = sheet
        }
        // Before activating: switching later can leave another app's menu bar showing.
        NSApp.setActivationPolicy(.regular)
        openMainWindow()
        NSApp.activate(ignoringOtherApps: true)
    }

    var attentionCount: Int { tokens.filter(\.needsAttention).count }

    /// One line on overall health. Only tokens a check has confirmed count as healthy.
    var healthSummary: String {
        let total = tokens.count, attention = attentionCount
        let unverified = tokens.filter(\.isUnverified).count
        if attention > 0 {
            return "\(attention) of \(total) token\(total == 1 ? "" : "s") need\(attention == 1 ? "s" : "") attention"
                + (unverified > 0 ? ", \(unverified) not verified" : "")
        }
        if unverified == 0 { return total == 1 ? "Your token is healthy" : "All \(total) tokens are healthy" }
        if unverified == total { return total == 1 ? "Your token is not verified" : "None of your \(total) tokens are verified" }
        return "\(total - unverified) healthy, \(unverified) not verified"
    }

    private var refreshTimer: Timer?
    private var notified: [String: String] {
        get { UserDefaults.standard.dictionary(forKey: "notifiedStatus") as? [String: String] ?? [:] }
        set { UserDefaults.standard.set(newValue, forKey: "notifiedStatus") }
    }

    init() {
        Notifier.requestAuthorization()
        Task { await refresh(); await refreshSetup() }
        // Offline refresh every minute; network checks per the user's interval.
        refreshTimer = Timer.scheduledTimer(withTimeInterval: 60, repeats: true) { [weak self] _ in
            Task { @MainActor in await self?.tick() }
        }
    }

    func tick() async {
        await refresh()
        guard backgroundChecks else { return }
        let last = UserDefaults.standard.object(forKey: "lastBackgroundCheck") as? Date ?? .distantPast
        if Date().timeIntervalSince(last) >= Double(checkIntervalHours) * 3600 {
            UserDefaults.standard.set(Date(), forKey: "lastBackgroundCheck")
            lastBackgroundCheck = Date()
            _ = await CLI.run(["check", "--quiet"])
            await refresh()
        }
    }

    func refresh() async {
        let r = await CLI.run(["list", "--json"])
        guard (0...3).contains(r.code), !r.stdout.isEmpty else {
            loadState = CLI.binaryPath == nil ? .cliMissing : .failed(r.message)
            return
        }
        do {
            let resp = try Fmt.decoder().decode(ListResponse.self, from: Data(r.stdout.utf8))
            tokens = resp.tokens
            loadState = .loaded
            notifyTransitions()
        } catch {
            loadState = .failed("unexpected output from the tokenward CLI (\(error.localizedDescription))")
        }
        if let day = await log(["--since", "24h", "-n", "0"]), day != activity { activity = day; activityRevision += 1 }
    }

    /// Reads the audit log, newest first. `nil` if it could not be read.
    func log(_ args: [String]) async -> [AuditEntry]? {
        let r = await CLI.run(["log", "--json"] + args)
        guard r.ok else { return nil }
        // A month of entries takes a while to decode, so keep it off the main thread.
        return await Task.detached {
            (try? Fmt.decoder().decode(LogResponse.self, from: Data(r.stdout.utf8))).map { AuditEntry.joined($0.entries) }
        }.value
    }

    /// Reloads what only changes outside the app: integration, shell files, default store.
    func refreshSetup() async {
        let s = await CLI.run(["setup", "--status", "--json"])
        if let d = try? JSONDecoder().decode([String: String].self, from: Data(s.stdout.utf8)) { setupStatus = d }
        let rc = await CLI.run(["scan-rc", "--json", "--no-compare"])
        if let d = try? JSONDecoder().decode(RCResponse.self, from: Data(rc.stdout.utf8)) { rcFindings = d.findings }
        if providers.isEmpty {
            let p = await CLI.run(["providers", "--json"])
            if let d = try? JSONDecoder().decode(ProvidersResponse.self, from: Data(p.stdout.utf8)) {
                ProviderInfo.all = d.providers
                providers = d.providers
            }
        }
        let aws = await CLI.run(["aws-profiles", "--json"])
        if let d = try? JSONDecoder().decode(AWSProfilesResponse.self, from: Data(aws.stdout.utf8)) { awsProfiles = d.profiles }
        let b = await CLI.run(["backend", "--json"])
        if let d = try? JSONDecoder().decode(BackendResponse.self, from: Data(b.stdout.utf8)) {
            defaultStore = d.default == "1password" ? "1password" : "keychain"
        }
    }

    /// Everything worth a notification about `t`, such as ["expiring-3", "rotation_due"].
    /// Taken from the facts, because `health.status` only holds the worst one.
    /// A failed check is usually just being offline, so it is not one of them.
    static func alerts(_ t: Token, seen: [String]) -> [String] {
        var out: [String] = []
        // Tied to the value, so a new value that is also invalid counts as news.
        let invalid = "invalid" + (t.rotated_at.map { "@\(Int($0.timeIntervalSince1970))" } ?? "")
        // While checks fail, an invalid token is still invalid as far as we know.
        if t.last_check?.status == "invalid" || (t.last_check?.status == "error" && seen.contains(invalid)) { out.append(invalid) }
        let warn = t.warn_days ?? 14
        if let e = t.expires_at, let d = t.health.expires_in_days, d <= warn || e <= Date() {
            let milestone = [1, 3, 7].first { d <= $0 }
            out.append(e <= Date() ? "expired" : "expiring" + (milestone.map { "-\($0)" } ?? ""))
        }
        if let due = t.health.rotation_due, let d = t.health.rotation_in_days, d <= warn || due <= Date() {
            out.append(due <= Date() ? "rotation_overdue" : "rotation_due")
        }
        return out
    }

    /// Notify once per change. Several at once become a single notification.
    private func notifyTransitions() {
        var seen = notified
        var changed: [(token: Token, alert: String)] = []
        for t in tokens {
            let before = (seen[t.name] ?? "").split(separator: "+").map(String.init)
            let now = Self.alerts(t, seen: before)
            if let new = now.first(where: { !before.contains($0) }) { changed.append((t, new)) }
            seen[t.name] = now.joined(separator: "+")
        }
        if changed.count == 1, let (t, alert) = changed.first {
            let what = alert.prefix { $0 != "-" && $0 != "@" }.replacingOccurrences(of: "_", with: " ")
            Notifier.post(id: "health-\(t.name)", title: "\(t.name): \(what)", body: (t.health.reasons ?? []).joined(separator: "; "), token: t.name)
        } else if changed.count > 1 {
            Notifier.post(id: "health-summary", title: "\(changed.count) tokens need attention", body: changed.map(\.token.name).joined(separator: ", "))
        }
        for name in seen.keys where !tokens.contains(where: { $0.name == name }) { seen.removeValue(forKey: name) }
        notified = seen
    }

    // MARK: Notices

    /// Confirms a success; disappears by itself.
    func succeeded(_ text: String) {
        let n = Notice(text: text, isError: false)
        notice = n
        Task {
            try? await Task.sleep(for: .seconds(6))
            if notice?.id == n.id { notice = nil }
        }
    }

    /// Reports a failure; stays until dismissed or the next action.
    func failed(_ text: String) { notice = Notice(text: text, isError: true) }

    func dismissNotice() { notice = nil }

    // MARK: Actions

    func retry() async {
        running += 1
        defer { running -= 1 }
        await refresh()
    }

    /// Runs a CLI command and reloads. The caller reports the outcome, either
    /// in its own sheet or with `succeeded` / `failed`.
    func perform(_ args: [String], stdin: String? = nil) async -> CLI.Result {
        running += 1
        defer { running -= 1 }
        notice = nil
        let r = await CLI.run(args, stdin: stdin)
        await refresh()
        return r
    }

    /// Checks one token, or all of them. `check` exits 1-3 both for health
    /// levels and for real failures, so only its JSON says which one it was.
    func runCheck(_ name: String? = nil) async -> (response: CheckResponse?, error: String) {
        let r = await perform(["check"] + [name].compactMap { $0 } + ["--json"])
        if let resp = try? Fmt.decoder().decode(CheckResponse.self, from: Data(r.stdout.utf8)) { return (resp, "") }
        return (nil, r.message)
    }

    /// Checks and reports the result. `prefix` says what just happened, e.g. "Rotated. ".
    func check(_ name: String? = nil, prefix: String = "") async {
        let (response, error) = await runCheck(name)
        guard let response else { return failed("\(prefix)The check failed: \(error)") }
        if response.passed { succeeded(prefix + response.summary) } else { failed(prefix + response.summary) }
    }

    func canSignIn(_ t: Token) -> Bool { awsProfiles.first { $0.name == t.aws_profile }?.login != nil }

    /// Signs in to the AWS profile behind `t`, in the browser.
    func signIn(_ t: Token) async {
        let r = await perform(["login", t.name])
        if r.ok { succeeded("Signed in to \(t.aws_profile ?? t.name).") } else { failed("Could not sign in: \(r.message)") }
    }

    // MARK: Clipboard

    /// Touch ID, Apple Watch or the login password. False if the user cancels.
    static func authenticate(_ reason: String) async -> Bool {
        let c = LAContext()
        // Without a login password there is nothing to ask for.
        guard c.canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) else { return true }
        return (try? await c.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason)) ?? false
    }

    func copy(_ t: Token) async {
        notice = nil
        // 1Password asks by itself.
        if authBeforeCopy, !t.inOnePassword, await !Self.authenticate("copy \(t.name) to the clipboard") { return }
        switch await Clipboard.copyToken(t.name, onePassword: t.inOnePassword) {
        case .failure(let e): failed(e.message)
        case .success(let hold):
            clipboard = hold
            Task { await watchClipboard(hold) }
            _ = await CLI.run(["_audit-copy", t.name]) // record the copy in the audit log
        }
    }

    /// Clears the clipboard if it still holds the token we put there.
    func clearClipboard() {
        guard let hold = clipboard else { return }
        Clipboard.clear(hold)
        clipboard = nil
    }

    /// Clears the clipboard on time, or stops early once something else is copied.
    private func watchClipboard(_ hold: ClipboardHold) async {
        // Keep App Nap from delaying the clear while the app is in the background.
        let activity = ProcessInfo.processInfo.beginActivity(options: .userInitiatedAllowingIdleSystemSleep, reason: "Clearing a token from the clipboard")
        defer { ProcessInfo.processInfo.endActivity(activity) }
        while clipboard == hold {
            if hold.until <= Date() { return clearClipboard() }
            if !Clipboard.holds(hold) { clipboard = nil; return }
            try? await Task.sleep(for: .seconds(min(0.5, max(0.05, hold.until.timeIntervalSinceNow))))
        }
    }
}

enum Notifier {
    static var available: Bool { Bundle.main.bundleIdentifier != nil }

    static func requestAuthorization() {
        guard available else { return }
        UNUserNotificationCenter.current().setNotificationCategories([
            UNNotificationCategory(identifier: "token", actions: [UNNotificationAction(identifier: "rotate", title: "Rotate…", options: .foreground)], intentIdentifiers: []),
        ])
        UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound]) { _, _ in }
    }

    /// The same `id` replaces an earlier notification. `token` is a name, never a value.
    static func post(id: String, title: String, body: String, token: String? = nil) {
        guard available else { return }
        let c = UNMutableNotificationContent()
        c.title = title
        c.body = body
        if let token {
            c.categoryIdentifier = "token"
            c.userInfo = ["token": token]
        }
        UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: id, content: c, trigger: nil))
    }
}

/// A token this app put on the clipboard (name only, never the value).
struct ClipboardHold: Equatable {
    let name: String
    let until: Date
    let changeCount: Int
}

/// Copies a value to the clipboard. `TokenStore` clears it when the hold ends
/// or the app quits; a detached CLI helper does so if the app is killed. The value is read from the keychain directly and never displayed.
@MainActor
enum Clipboard {
    static let seconds = 30
    struct Failure: Error { let message: String }

    static var opPath: String? {
        ["/opt/homebrew/bin/op", "/usr/local/bin/op"].first { FileManager.default.isExecutableFile(atPath: $0) }
    }

    static func copyToken(_ name: String, onePassword: Bool) async -> Result<ClipboardHold, Failure> {
        var value: String
        if onePassword {
            guard let op = opPath else { return .failure(Failure(message: "1Password CLI (op) not found.")) }
            // 1Password asks for Touch ID / your password if needed.
            let r = await CLI.run(["item", "get", "tokenward.\(name)", "--format", "json", "--reveal"], executable: op)
            guard r.ok, let obj = try? JSONSerialization.jsonObject(with: Data(r.stdout.utf8)) as? [String: Any],
                  let fields = obj["fields"] as? [[String: Any]],
                  let v = fields.first(where: { ($0["id"] as? String) == "credential" })?["value"] as? String
            else { return .failure(Failure(message: "Could not read \(name) from 1Password.")) }
            value = v
        } else {
            let r = await CLI.run(["find-generic-password", "-s", "tokenward", "-a", name, "-w"], executable: "/usr/bin/security")
            guard r.ok else { return .failure(Failure(message: "Could not read \(name) from the Keychain.")) }
            value = r.stdout
            if value.hasSuffix("\n") { value.removeLast() }
        }
        // Mark first, so the agent guard is never behind the clipboard.
        let until = Date().addingTimeInterval(Double(seconds))
        writeMarker(name: name, until: until)
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString(value, forType: .string)
        // Ask clipboard managers not to record it.
        pb.setString("", forType: NSPasteboard.PasteboardType("org.nspasteboard.ConcealedType"))
        pb.setString("", forType: NSPasteboard.PasteboardType("org.nspasteboard.TransientType"))
        // The helper gets only a digest, to recognise the value by.
        let digest = SHA256.hash(data: Data(value.utf8)).map { String(format: "%02x", $0) }.joined()
        CLI.spawn(["_clipclear", "\(seconds)s"], stdin: digest + "\n")
        value = ""
        return .success(ClipboardHold(name: name, until: until, changeCount: pb.changeCount))
    }

    /// Whether nothing else has been copied since.
    static func holds(_ hold: ClipboardHold) -> Bool { NSPasteboard.general.changeCount == hold.changeCount }

    static func clear(_ hold: ClipboardHold) {
        guard holds(hold) else { return }
        NSPasteboard.general.clearContents()
        try? FileManager.default.removeItem(atPath: markerPath)
    }

    /// Same lookup as config.Dir() in the CLI, which the guard uses.
    private static var markerPath: String {
        let env = ProcessInfo.processInfo.environment.filter { !$0.value.isEmpty }
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        return (env["TOKENWARD_HOME"] ?? (env["XDG_CONFIG_HOME"] ?? "\(home)/.config") + "/tokenward") + "/clipboard.json"
    }

    /// Tells the agent guard that a token is on the clipboard (no value stored).
    private static func writeMarker(name: String, until: Date) {
        // Whole seconds in the file, so round up: never end before the clear.
        let end = ISO8601DateFormatter().string(from: until.addingTimeInterval(1))
        let json = "{\"name\":\"\(name)\",\"until\":\"\(end)\"}"
        try? json.write(toFile: markerPath, atomically: true, encoding: .utf8)
    }
}
