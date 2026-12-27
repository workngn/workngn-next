import AppKit

// Render the workspace masthead mark at each native icon size.
let folder = URL(fileURLWithPath: CommandLine.arguments[1])
for size in [16, 32, 128, 256, 512] {
    for scale in [1, 2] {
        let pixels = size * scale
        let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: pixels, pixelsHigh: pixels,
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
        let context = NSGraphicsContext(bitmapImageRep: rep)!
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = context
        let cg = context.cgContext
        cg.scaleBy(x: CGFloat(pixels) / 64, y: CGFloat(pixels) / 64)
        NSColor(srgbRed: 0.13, green: 0.14, blue: 0.16, alpha: 1).setFill()
        NSBezierPath(roundedRect: CGRect(x: 5, y: 5, width: 54, height: 54), xRadius: 13, yRadius: 13).fill()
        cg.translateBy(x: 14, y: 45.5)
        cg.scaleBy(x: 1, y: -1)
        NSColor(srgbRed: 1, green: 0.45, blue: 0.29, alpha: 1).setFill()
        cg.move(to: CGPoint(x: 1, y: 5))
        for (x, y) in [(8,5), (12,19), (16,8), (21,8), (24,18), (28,2), (35,2),
                       (28,27), (21,27), (18,18), (15,27), (8,27)] {
            cg.addLine(to: CGPoint(x: x, y: y))
        }
        cg.fillPath()
        cg.fillEllipse(in: CGRect(x: 15.5, y: 0, width: 6, height: 6))
        NSGraphicsContext.restoreGraphicsState()
        let suffix = scale == 2 ? "@2x" : ""
        let name = "icon_\(size)x\(size)\(suffix).png"
        try rep.representation(using: .png, properties: [:])!.write(to: folder.appendingPathComponent(name))
    }
}
