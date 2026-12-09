import SwiftUI

/// On a key's page: whether each use asks you, and what a command really gets.
struct KeyUse: View {
    let token: Token
    @EnvironmentObject var store: TokenStore
    @State private var working = false

    private var isAWS: Bool { token.provider == "aws" && token.hasValue && !token.isElsewhere }
    private var short: Bool { token.short_lived == true }

    var body: some View {
        if token.hasValue, !token.isElsewhere {
            VStack(alignment: .leading, spacing: 0) {
                line("Each use", token.asksTouchID ? "Asks you, and says who wants it" : "Goes ahead without a question") {
                    Segments(options: [("no", "No question"), ("touch", "Touch ID")], selection: Binding(get: { token.asksTouchID ? "touch" : "no" }, set: { v in
                        guard (v == "touch") != token.asksTouchID else { return }
                        act { await store.setTouchID(token, v == "touch") }
                    }))
                }
                if isAWS {
                    Hairline()
                    line("One-hour keys", short ? "Commands get a key that ends by itself. It can't change IAM" : "Commands get this key itself") {
                        Toggle("One-hour keys", isOn: Binding(get: { short }, set: { on in
                            act {
                                let r = await store.perform(["edit", token.name, on ? "--short-lived" : "--no-short-lived"])
                                if !r.ok { store.failed(r.message) }
                            }
                        })).toggleStyle(.switch).labelsHidden().controlSize(.small)
                    }
                    Hairline()
                    FlowLayout(spacing: 8) {
                        step(short ? "\(token.name) stays in Ocluso" : token.name, good: short)
                        if token.asksTouchID { arrow; step("Touch ID") }
                        if short { arrow; step("one-hour key") }
                        arrow
                        step("the command")
                    }
                    .padding(14).accessibilityElement(children: .combine)
                }
            }
            .card().disabled(working || store.loadState == .cliMissing)
        }
    }

    private func act(_ f: @escaping @MainActor () async -> Void) {
        working = true
        Task { await f(); working = false; await Logins.shared.refresh() }
    }

    private func line<C: View>(_ title: String, _ text: String, @ViewBuilder control: () -> C) -> some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 1) {
                Text(title).font(.ui(size: 13, weight: .semibold)).foregroundStyle(Theme.ink)
                Text(text).font(.ui(size: 12.5)).foregroundStyle(Theme.soft).fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 8)
            control()
        }
        .padding(.horizontal, 14).padding(.vertical, 11)
    }

    private var arrow: some View { Image(systemName: "arrow.right").font(.ui(size: 10, weight: .medium)).foregroundStyle(Theme.faint).frame(height: S(26)).accessibilityHidden(true) }
    private func step(_ s: String, good: Bool = false) -> some View {
        Text(s).font(.ui(size: 12)).foregroundStyle(Theme.ink).lineLimit(1).truncationMode(.middle).padding(.horizontal, 9).frame(height: S(26)).overlay(Theme.shape.strokeBorder(good ? Theme.good : Theme.edge))
    }
}
