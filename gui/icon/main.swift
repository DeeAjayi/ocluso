// Writes the PNGs of an .iconset. Run through gui/make-icon.sh.
import AppKit

let out = URL(fileURLWithPath: CommandLine.arguments[1])
for points in [16, 32, 128, 256, 512] {
    for scale in [1, 2] {
        let px = points * scale, s = CGFloat(px)
        let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: px, pixelsHigh: px, bitsPerSample: 8, samplesPerPixel: 4,
                                   hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
        // Apple's icon grid: an 824 pt tile on a 1024 pt canvas.
        let tile = NSRect(x: 0, y: 0, width: s, height: s).insetBy(dx: s * 100 / 1024, dy: s * 100 / 1024)
        Brand.ink.setFill()
        NSBezierPath(roundedRect: tile, xRadius: tile.width * 0.225, yRadius: tile.width * 0.225).fill()
        Brand.drawMark(in: tile.insetBy(dx: tile.width * 0.19, dy: tile.width * 0.19), color: Brand.paper, accent: Brand.mint)
        NSGraphicsContext.current?.flushGraphics()
        try! rep.representation(using: .png, properties: [:])!
            .write(to: out.appendingPathComponent("icon_\(points)x\(points)\(scale == 2 ? "@2x" : "").png"))
    }
}
