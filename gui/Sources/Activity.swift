import SwiftUI

enum ActivityStyle {
    static func symbol(_ e: AuditEntry) -> String {
        switch e.event {
        case "access": return "key.horizontal.fill"
        case "end": return "flag.checkered"
        case "denied": return "hand.raised.fill"
        case "check": return "checkmark.shield.fill"
        case "copy": return "doc.on.clipboard.fill"
        case "add": return "plus.circle.fill"
        case "rotate": return "arrow.triangle.2.circlepath"
        case "edit": return "slider.horizontal.3"
        case "remove": return "trash.fill"
        case "setup", "teardown": return "sparkles"
        case "request": return "questionmark.bubble.fill"
        case "cleanup": return "eraser.fill"
        case "trust", "untrust": return "folder.badge.gearshape"
        default: return "circle.fill"
        }
    }
    static func color(_ e: AuditEntry) -> Color {
        switch e.event {
        case "denied": return .red
        case "access": return e.isAgent ? .purple : .blue
        case "check": return (e.result ?? "").hasPrefix("valid") ? .green : .orange
        case "copy": return .orange
        case "end": return (e.result ?? "") == "exit 0" ? .secondary : .orange
        default: return .secondary
        }
    }
    static func title(_ e: AuditEntry) -> String {
        let who = e.isAgent ? Agents.label(e.actor) : "You"
        let toks = (e.tokens ?? []).joined(separator: ", ")
        switch e.event {
        case "access": return "\(who) used \(toks)" + (e.via.map { " via \($0)" } ?? "")
        case "end": return "Finished: \(toks)"
        case "denied": return "Blocked \(who)" + (toks.isEmpty ? "" : " from \(toks)")
        case "check": return "Checked \(toks)"
        case "copy": return "\(who) copied \(toks)"
        case "add": return "\(who) added \(toks)"
        case "rotate": return "\(who) rotated \(toks)"
        case "edit": return "\(who) edited \(toks)"
        case "remove": return "\(who) deleted \(toks)"
        case "setup": return "Shell & agent integration set up"
        case "teardown": return "Shell & agent integration removed"
        case "request": return "\(who) asked for \(toks)"
        case "trust": return "\(who) trusted a project file"
        case "cleanup": return "\(who) removed plain-text copies of \(toks)"
        case "untrust": return "\(who) stopped trusting a project file"
        default: return e.event
        }
    }
}

struct ActorBadge: View {
    let actor: String
    var body: some View {
        let agent = actor != "human"
        Label(agent ? Agents.label(actor) : "you", systemImage: agent ? "sparkles" : "person.fill")
            .font(.caption.weight(.semibold))
            .padding(.horizontal, 7).padding(.vertical, 2)
            .background((agent ? Color.purple : Color.blue).opacity(0.15), in: Capsule())
            .foregroundStyle(agent ? .purple : .blue)
    }
}

struct ActivityRow: View {
    let e: AuditEntry
    var compact = false
    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: ActivityStyle.symbol(e)).foregroundStyle(ActivityStyle.color(e))
                .frame(width: 26, height: 26).background(ActivityStyle.color(e).opacity(0.12), in: RoundedRectangle(cornerRadius: 7))
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(ActivityStyle.title(e)).font(.callout.weight(.medium))
                    if !compact { ActorBadge(actor: e.actor) }
                    Spacer()
                    if let exit = e.exit { outcome(exit) }
                    Text(compact ? Fmt.ago(e.time) : e.time.formatted(date: .omitted, time: .shortened)).font(.caption).foregroundStyle(.secondary)
                        .help(e.time.formatted(date: .abbreviated, time: .standard))
                }
                if let c = e.command, !c.isEmpty {
                    Text(c).font(.system(.caption, design: .monospaced)).foregroundStyle(.secondary).lineLimit(compact ? 1 : 2)
                        .textSelection(.enabled)
                }
                if !compact {
                    HStack(spacing: 10) {
                        if let r = e.result, !r.isEmpty { Text(r) }
                        if let d = e.duration_ms, d > 0 { Text(d < 1000 ? "\(d) ms" : String(format: "%.1f s", Double(d) / 1000)) }
                        if let cwd = e.cwd { Text(cwd.replacingOccurrences(of: NSHomeDirectory(), with: "~")).lineLimit(1) }
                        if let c = e.client { Text("app: \(c)").lineLimit(1) }
                        if let p = e.parent { Text("from \(p)") }
                    }
                    .font(.caption).foregroundStyle(.tertiary)
                } else if let r = e.result, !r.isEmpty {
                    Text(r).font(.caption).foregroundStyle(.tertiary).lineLimit(1)
                }
            }
        }
        .padding(.vertical, 5)
        .accessibilityElement(children: .combine)
    }

    /// "✓ 1.2 s", or "exit 1 · 1.2 s" when the command failed.
    private func outcome(_ exit: String) -> some View {
        let ok = exit == "exit 0"
        let time = e.took.map { $0 < 1000 ? "\($0) ms" : String(format: "%.1f s", Double($0) / 1000) }
        return HStack(spacing: 3) {
            Image(systemName: ok ? "checkmark" : "exclamationmark.triangle.fill").foregroundStyle(ok ? .green : .orange)
                .accessibilityLabel(ok ? "Succeeded" : "Failed")
            Text([ok ? nil : exit, time].compactMap { $0 }.joined(separator: " · ")).monospacedDigit()
        }
        .font(.caption)
    }
}

struct ActivityView: View {
    @EnvironmentObject var store: TokenStore
    @State private var who = "all"
    @State private var kind = "all"
    @State private var range = "24h"
    @State private var search = ""
    @State private var older: [AuditEntry]? // for ranges beyond the 24 hours the store keeps
    @State private var failed = false

    private var loaded: [AuditEntry]? { range == "24h" ? store.activity : older }
    private var filtering: Bool { who != "all" || kind != "all" || !search.isEmpty }

    private func matches(_ e: AuditEntry) -> Bool {
        guard who == "all" || (who == "agents") == e.isAgent else { return false }
        switch kind {
        case "access", "denied": guard e.event == kind else { return false }
        case "other": guard e.event != "access", e.event != "denied" else { return false }
        default: break
        }
        return search.isEmpty || ((e.tokens ?? []) + [e.command, e.cwd, e.actor, e.client].compactMap { $0 }).contains { $0.localizedCaseInsensitiveContains(search) }
    }

    var body: some View {
        // Grouped by day; entries are already newest first.
        let entries = (loaded ?? []).filter(matches)
        let days = Dictionary(grouping: entries) { Calendar.current.startOfDay(for: $0.time) }
        VStack(alignment: .leading, spacing: 16) {
            VStack(alignment: .leading, spacing: 4) {
                Text("Activity").font(.largeTitle.weight(.bold))
                Text("Who used which token, when, and for what. Values are never logged.").foregroundStyle(.secondary)
            }
            HStack(spacing: 12) {
                let all = store.activity.filter { $0.time > Date().addingTimeInterval(-86400) }
                StatTile(value: "\(all.filter { $0.event == "access" && $0.isAgent }.count)", label: "Agent uses (24h)", symbol: "sparkles", tint: .purple)
                StatTile(value: "\(all.filter { $0.event == "access" && !$0.isAgent }.count)", label: "Your uses (24h)", symbol: "person.fill", tint: .blue)
                StatTile(value: "\(all.filter { $0.event == "denied" }.count)", label: "Blocked (24h)", symbol: "hand.raised.fill", tint: .red)
            }
            HStack {
                TextField("Filter by token, command or folder", text: $search).textFieldStyle(.roundedBorder)
                Picker("Period", selection: $range) {
                    Text("Last 24 hours").tag("24h"); Text("Last 7 days").tag("7d"); Text("Last 30 days").tag("30d")
                }.fixedSize()
                Picker("Who", selection: $who) {
                    Text("Everyone").tag("all"); Text("Agents").tag("agents"); Text("You").tag("human")
                }.fixedSize()
                Picker("Show", selection: $kind) {
                    Text("All events").tag("all"); Text("Token use").tag("access"); Text("Blocked").tag("denied"); Text("Changes & checks").tag("other")
                }.fixedSize()
            }
            .labelsHidden()
            if failed {
                ContentUnavailableView("Could not read the activity log", systemImage: "exclamationmark.triangle")
            } else if loaded == nil || (entries.isEmpty && store.loadState == .loading) {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if entries.isEmpty, filtering {
                ContentUnavailableView {
                    Label("No matching events", systemImage: "line.3.horizontal.decrease.circle")
                } description: {
                    Text("Nothing in this period matches your filters.")
                } actions: {
                    Button("Clear Filters") { who = "all"; kind = "all"; search = "" }
                }
            } else if entries.isEmpty {
                ContentUnavailableView("No activity in this period", systemImage: "list.bullet.rectangle",
                                       description: Text("Token use, blocked attempts, checks and changes appear here."))
            } else {
                List {
                    ForEach(days.keys.sorted(by: >), id: \.self) { day in
                        Section(dayTitle(day)) { ForEach(days[day] ?? []) { ActivityRow(e: $0) } }
                    }
                }
                .listStyle(.inset)
                .scrollContentBackground(.hidden)
                .background(.background.secondary, in: RoundedRectangle(cornerRadius: 14))
            }
            HStack(spacing: 6) {
                Image(systemName: "terminal").font(.caption).accessibilityHidden(true)
                Text("Also in the terminal: tokenward log --since \(range)").font(.caption.monospaced())
            }.foregroundStyle(.secondary)
        }
        .padding(28)
        .frame(maxWidth: 980, alignment: .leading)
        .frame(maxWidth: .infinity, alignment: .leading)
        .onChange(of: range) { older = nil; failed = false }
        .task(id: "\(range) \(store.activityRevision)") {
            store.markBlockedSeen()
            guard range != "24h" else { return }
            let log = await store.log(["--since", range, "-n", "0"])
            guard !Task.isCancelled else { return }
            failed = log == nil
            older = log ?? []
        }
    }

    private func dayTitle(_ d: Date) -> String {
        if Calendar.current.isDateInToday(d) { return "Today" }
        if Calendar.current.isDateInYesterday(d) { return "Yesterday" }
        return d.formatted(date: .complete, time: .omitted)
    }
}
