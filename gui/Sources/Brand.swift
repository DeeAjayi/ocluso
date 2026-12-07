import AppKit

/// The ocluso mark: an "o" with blinds closing over it. Drawn in code so the
/// menu bar, the app and the icon generator (gui/make-icon.sh) share one shape.
enum Brand {
    static let ink = NSColor(srgbRed: 0x0B / 255, green: 0x10 / 255, blue: 0x12 / 255, alpha: 1)
    static let paper = NSColor(srgbRed: 0xF2 / 255, green: 0xF6 / 255, blue: 0xF6 / 255, alpha: 1)
    static let mint = NSColor(srgbRed: 0x5E / 255, green: 0xEA / 255, blue: 0xD4 / 255, alpha: 1)

    /// Slats from top to bottom, as fractions of the height.
    private static let slats: [(CGFloat, CGFloat)] = [(0, 20.0 / 52), (26.0 / 52, 37.0 / 52), (43.0 / 52, 1)]

    /// Draws into a y-up context. `accent` fills the middle slat.
    static func drawMark(in r: NSRect, color: NSColor, accent: NSColor) {
        NSGraphicsContext.saveGraphicsState()
        NSBezierPath(ovalIn: r).addClip()
        for (i, s) in slats.enumerated() {
            (i == 1 ? accent : color).setFill()
            NSRect(x: r.minX, y: r.maxY - s.1 * r.height, width: r.width, height: (s.1 - s.0) * r.height).fill()
        }
        NSGraphicsContext.restoreGraphicsState()
    }

    /// One-colour version that follows the menu bar's (or text's) colour.
    static let template: NSImage = {
        let image = NSImage(size: NSSize(width: 18, height: 18), flipped: false) { r in
            drawMark(in: r.insetBy(dx: 1.5, dy: 1.5), color: .black, accent: .black)
            return true
        }
        image.isTemplate = true
        return image
    }()
}
