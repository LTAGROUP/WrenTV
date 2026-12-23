import SwiftUI

// The choices on a page, the same on iPhone, iPad and Mac.

extension View {
    /// Room around a chip's words: more where it's touched.
    func chipPadding() -> some View {
        #if os(macOS)
        padding(.horizontal, 12).padding(.vertical, 5)
        #else
        padding(.horizontal, 14).padding(.vertical, 8)
        #endif
    }
}

/// A choice: cream when it's on, faint otherwise.
struct Chip: View {
    let title: String
    let selected: Bool
    let action: () -> Void

    init(_ title: String, selected: Bool, action: @escaping () -> Void) {
        self.title = title
        self.selected = selected
        self.action = action
    }

    var body: some View {
        Button(action: action) {
            Text(title).font(.callout)
                .chipPadding()
                .foregroundStyle(selected ? Color.wrenInk : Color.wrenText)
                .background(selected ? AnyShapeStyle(Color.wrenText) : AnyShapeStyle(Color.white.opacity(0.08)), in: Capsule())
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
    }
}

/// A chip that opens something rather than choosing: an icon and a few words.
struct ChipLabel: View {
    let title: String
    let symbol: String

    init(_ title: String, symbol: String) {
        self.title = title
        self.symbol = symbol
    }

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: symbol)
            Text(title)
        }
        .font(.callout)
        .chipPadding()
        .background(.white.opacity(0.08), in: Capsule())
        .contentShape(Capsule())
    }
}

/// The choices on a page's row of controls that open a menu, drawn as a chip.
struct ChipMenu<Value: Hashable>: View {
    let symbol: String
    let options: [(Value, String)]
    @Binding var selection: Value

    var body: some View {
        Menu {
            Picker("", selection: $selection) {
                ForEach(options, id: \.0) { Text($0.1).tag($0.0) }
            }
            .pickerStyle(.inline)
            .labelsHidden()
        } label: {
            HStack(spacing: 6) {
                Image(systemName: symbol)
                Text(options.first { $0.0 == selection }?.1 ?? options.first?.1 ?? "")
                Image(systemName: "chevron.down").font(.caption2.bold()).foregroundStyle(Color.wrenMuted)
            }
            .font(.callout)
            .chipPadding()
            .background(.white.opacity(0.08), in: Capsule())
            .contentShape(Capsule())
        }
        #if os(macOS)
        .menuStyle(.button)
        .menuIndicator(.hidden)
        #endif
        .buttonStyle(.plain)
        .fixedSize()
    }
}

/// The page's two views, as one switch under its title: the same in every
/// Wren TV app.
struct LiveViewSwitch: View {
    /// "overview" or "guide".
    @Binding var view: String

    var body: some View {
        HStack(spacing: 4) {
            part("overview", "Overview", "square.grid.2x2")
            part("guide", "Guide", "list.bullet.rectangle")
        }
        .padding(4)
        .background(Color.wrenRaised, in: Capsule())
        .overlay(Capsule().strokeBorder(Color.wrenLineStrong))
    }

    private func part(_ id: String, _ title: String, _ symbol: String) -> some View {
        let on = view == id
        return Button { withAnimation(.easeOut(duration: 0.15)) { view = id } } label: {
            HStack(spacing: 7) {
                Image(systemName: symbol)
                Text(title)
            }
            .font(.body.weight(.semibold))
            .foregroundStyle(on ? Color.white : Color.wrenMuted)
            #if os(macOS)
            .frame(width: 128, height: 34)
            #else
            .frame(maxWidth: 170, minHeight: 42)
            #endif
            .background(on ? Color.wrenEmber : .clear, in: Capsule())
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}
