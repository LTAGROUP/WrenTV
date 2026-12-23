import CoreText
import SwiftUI

/// Figtree, the brand's typeface, for titles and headings. Body text and
/// controls keep the system's font. Every Apple app has the files and
/// registers them itself, so no Info.plist has to list them.
enum WrenFonts {
    static func register() {
        for name in ["Figtree-SemiBold", "Figtree-Bold"] {
            guard let url = Bundle.main.url(forResource: name, withExtension: "ttf") else { continue }
            CTFontManagerRegisterFontsForURL(url as CFURL, .process, nil)
        }
    }
}

extension Font {
    /// A title in Figtree at the system's size for that style, growing with
    /// the viewer's text size like the system's own.
    static func heading(_ style: Font.TextStyle) -> Font {
        .custom(style == .headline ? "Figtree-SemiBold" : "Figtree-Bold", size: size(style), relativeTo: style)
    }

    /// A title at a set size, such as a hero's.
    static func heading(size: CGFloat) -> Font { .custom("Figtree-Bold", fixedSize: size) }

    private static func size(_ style: Font.TextStyle) -> CGFloat {
        #if os(tvOS)
        switch style {
        case .largeTitle, .title: 76
        case .title2: 57
        case .title3: 48
        default: 38
        }
        #elseif os(macOS)
        switch style {
        case .largeTitle: 26
        case .title: 22
        case .title2: 17
        case .title3: 15
        default: 13
        }
        #else
        switch style {
        case .largeTitle: 34
        case .title: 28
        case .title2: 22
        case .title3: 20
        default: 17
        }
        #endif
    }
}

extension Color {
    /// The brand's light color, which is also the text's.
    static let wrenCream = wrenText
}

extension ShapeStyle where Self == Color {
    static var wrenEmber: Color { Color.wrenEmber }
    static var wrenText: Color { Color.wrenText }
    static var wrenMuted: Color { Color.wrenMuted }
}
