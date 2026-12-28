import SwiftUI

// What the settings and list pages are made of.

/// A row's name, with what it does under it.
struct RowName: View {
    let title: String
    var detail: String?
    init(_ title: String, _ detail: String? = nil) {
        self.title = title
        self.detail = detail
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.subheadline.weight(.semibold)).foregroundStyle(Color.wrenCream)
            if let detail, !detail.isEmpty {
                Text(detail).font(.footnote).foregroundStyle(Color.wrenMuted).fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(.vertical, 2)
        // The line under a row starts here, whatever else the row holds.
        .alignmentGuide(.listRowSeparatorLeading) { $0[.leading] }
    }
}

/// A line of a menu page, with a count at its end.
struct PageLink<Value: Hashable>: View {
    let title: String
    let symbol: String
    var note: String?
    let value: Value

    var body: some View {
        NavigationLink(value: value) {
            HStack(spacing: 13) {
                Image(systemName: symbol).font(.system(size: 17)).foregroundStyle(Color.wrenMuted).frame(width: 26)
                Text(title).font(.body.weight(.medium))
                Spacer(minLength: 4)
                if let note { Text(note).font(.footnote).foregroundStyle(Color.wrenMuted) }
            }
            .padding(.vertical, 4)
        }
    }
}

/// Over a group of rows.
struct RowsHeading: View {
    let text: String
    init(_ text: String) { self.text = text }
    var body: some View { Text(text).font(.heading(size: 17)).foregroundStyle(Color.wrenCream).textCase(nil).padding(.bottom, 2) }
}
