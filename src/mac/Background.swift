import AppKit

// Render at both display scales without opening Finder or launching the app.
let width: CGFloat = 620
let height: CGFloat = 380
let output = URL(fileURLWithPath: CommandLine.arguments[1])
func rgb(_ value: UInt32) -> NSColor {
    .init(srgbRed: CGFloat((value >> 16) & 255) / 255, green: CGFloat((value >> 8) & 255) / 255,
          blue: CGFloat(value & 255) / 255, alpha: 1)
}
let mint = rgb(0xd6f5eb)
let teal = rgb(0x087c71)
let paper = rgb(0xf8fbfa)
let bounds = NSRect(x: 0, y: 0, width: width, height: height)

func drawBackground() {
    let fill = NSGradient(starting: paper, ending: rgb(0xffffff))!
    fill.draw(in: bounds, angle: 90)
    for center in [CGPoint(x: 0, y: height), CGPoint(x: width, y: -40)] {
        let gradient = NSGradient(starting: mint, ending: mint.withAlphaComponent(0))!
        gradient.draw(fromCenter: center, radius: 0, toCenter: center, radius: 224, options: [])
    }
    func centered(_ text: String, y: CGFloat, size: CGFloat, weight: NSFont.Weight, color: NSColor) {
        let style: [NSAttributedString.Key: Any] = [.font: NSFont.systemFont(ofSize: size, weight: weight),
                                                    .foregroundColor: color]
        let label = NSAttributedString(string: text, attributes: style)
        let box = label.size()
        label.draw(at: NSPoint(x: (width - box.width) / 2, y: height - y - box.height / 2))
    }
    centered("安装轻同步", y: 59, size: 25, weight: .semibold, color: rgb(0x162f3b))
    centered("将左侧图标拖入右侧的“应用程序”文件夹", y: 97, size: 15, weight: .regular, color: rgb(0x425e66))

    let mid = height - 208
    let arrow = NSBezierPath()
    arrow.lineCapStyle = .round
    arrow.lineJoinStyle = .round
    arrow.lineWidth = 4
    arrow.move(to: NSPoint(x: 273, y: mid))
    arrow.line(to: NSPoint(x: 347, y: mid))
    arrow.move(to: NSPoint(x: 332, y: mid + 15))
    arrow.line(to: NSPoint(x: 347, y: mid))
    arrow.line(to: NSPoint(x: 332, y: mid - 15))
    teal.setStroke()
    arrow.stroke()
    centered("LumaSync", y: 341, size: 13, weight: .semibold, color: teal)
}

for scale in [1, 2] {
    let image = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(width) * scale,
        pixelsHigh: Int(height) * scale, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true,
        isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
    image.size = bounds.size
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: image)!
    drawBackground()
    NSGraphicsContext.restoreGraphicsState()
    let data = image.representation(using: .png, properties: [:])!
    try data.write(to: output.appendingPathComponent("installer-\(scale).png"))
}
