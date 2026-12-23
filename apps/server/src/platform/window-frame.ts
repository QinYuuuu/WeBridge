import koffi from 'koffi'
import { join } from 'node:path'
import { PNG } from 'pngjs'

const system = join(process.env.SystemRoot!, 'System32')
const gdi = koffi.load(join(system, 'gdi32.dll'))
const user = koffi.load(join(system, 'user32.dll'))
const bounds = user.func('int __stdcall GetWindowRect(void *, void *)')
const print = user.func('int __stdcall PrintWindow(void *, void *, uint32_t)')
const dpi = user.func('void * __stdcall SetThreadDpiAwarenessContext(intptr_t)')
const createDC = gdi.func('void * __stdcall CreateCompatibleDC(void *)')
const bitmap = gdi.func(
  'void * __stdcall CreateDIBSection(void *, void *, uint32_t, _Out_ void **, void *, uint32_t)',
)
const select = gdi.func('void * __stdcall SelectObject(void *, void *)')
const flush = gdi.func('int __stdcall GdiFlush()')
const freeBitmap = gdi.func('int __stdcall DeleteObject(void *)')
const freeDC = gdi.func('int __stdcall DeleteDC(void *)')

// Render just this window into a private, top-down BGRA bitmap. Never read the desktop.
export function windowFrame(hwnd: bigint, stillSelected: () => boolean) {
  const previousDpi = dpi(-4) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
  let dc, image, old
  try {
    const rect = Buffer.alloc(16)
    if (!bounds(hwnd, rect)) return
    const width = rect.readInt32LE(8) - rect.readInt32LE(0)
    const height = rect.readInt32LE(12) - rect.readInt32LE(4)
    if (width < 1 || height < 1 || width * height > 12_000_000) return
    const header = Buffer.alloc(40)
    header.writeUInt32LE(40)
    header.writeInt32LE(width, 4)
    header.writeInt32LE(-height, 8)
    header.writeUInt16LE(1, 12)
    header.writeUInt16LE(32, 14)
    dc = createDC(null)
    if (!dc) return
    const bits = [null]
    image = bitmap(dc, header, 0, bits, null, 0)
    if (!image || !bits[0]) return
    old = select(dc, image)
    if (!old || !stillSelected() || !print(hwnd, dc, 2) || !flush() || !stillSelected()) return
    const pixels = Buffer.from(koffi.view(bits[0], width * height * 4))
    let hasColor = false
    for (let i = 0; i < pixels.length; i += 4) {
      const blue = pixels[i]
      pixels[i] = pixels[i + 2]
      pixels[i + 2] = blue
      pixels[i + 3] = 255
      if (blue || pixels[i] || pixels[i + 1]) hasColor = true
    }
    if (!hasColor) return
    const png = new PNG()
    png.width = width
    png.height = height
    png.data = pixels
    return PNG.sync.write(png, { deflateLevel: 1, filterType: 0 })
  } finally {
    if (old) select(dc, old)
    if (image) freeBitmap(image)
    if (dc) freeDC(dc)
    if (previousDpi) dpi(previousDpi)
  }
}
