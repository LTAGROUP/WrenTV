import SwiftUI

/// One group of the sidebar's rows, under an optional heading.
struct SidebarGroup: Identifiable {
    struct Row: Identifiable {
        var item: SidebarItem
        var title: String
        var symbol: String
        var badge = 0
        var id: SidebarItem { item }
    }

    var id: String
    var title: String?
    var rows: [Row]
}

/// The app's own menu, drawn like the web app's: the logo over rows on a dark
/// panel, the page you're on in ember. (A List here gets macOS's sidebar
/// look: blue icons and see-through glass.)
struct Sidebar<Footer: View>: View {
    let groups: [SidebarGroup]
    @Binding var selection: SidebarItem?
    @ViewBuilder let footer: Footer

    var body: some View {
        VStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 2) {
                    Image("Lockup")
                        .resizable()
                        .scaledToFit()
                        .frame(height: 30)
                        .padding(.leading, 8)
                        .padding(.top, 6)
                        .padding(.bottom, 14)
                        .accessibilityLabel("Wren TV")
                    ForEach(groups) { group in
                        if let title = group.title {
                            Text(title.uppercased())
                                .font(.system(size: 10.5, weight: .bold))
                                .tracking(1)
                                .foregroundStyle(Color.wrenCream.opacity(0.42))
                                .padding(.leading, 10)
                                .padding(.top, 16)
                                .padding(.bottom, 4)
                                .accessibilityAddTraits(.isHeader)
                        }
                        ForEach(group.rows) { row in
                            SidebarRow(row: row, selected: selection == row.item) { selection = row.item }
                        }
                    }
                }
                .padding(.horizontal, 10)
                .padding(.bottom, 12)
            }
            .scrollIndicators(.never)
            Rectangle().fill(Color.wrenCream.opacity(0.08)).frame(height: 1)
            footer
        }
        .background(Color.wrenPanel.ignoresSafeArea())
    }
}

private struct SidebarRow: View {
    let row: SidebarGroup.Row
    let selected: Bool
    let open: () -> Void
    @State private var hovering = false

    var body: some View {
        Button(action: open) {
            HStack(spacing: 10) {
                Image(systemName: row.symbol)
                    .font(.system(size: 14, weight: .medium))
                    .foregroundStyle(selected ? Color.wrenEmber : Color.wrenCream.opacity(0.62))
                    .frame(width: 22)
                Text(row.title)
                    .font(.system(size: 13, weight: selected ? .semibold : .regular))
                    .foregroundStyle(Color.wrenCream.opacity(selected ? 1 : 0.86))
                    .lineLimit(1)
                Spacer(minLength: 0)
                if row.badge > 0 {
                    Text("\(row.badge)")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(Color.wrenCream)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 1)
                        .background(Color.wrenEmber, in: Capsule())
                }
            }
            .padding(.horizontal, 8)
            .frame(height: 32)
            .background(fill, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .animation(.easeOut(duration: 0.12), value: hovering)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private var fill: Color {
        if selected { return Color.wrenEmber.opacity(0.18) }
        return hovering ? Color.wrenCream.opacity(0.07) : .clear
    }
}
