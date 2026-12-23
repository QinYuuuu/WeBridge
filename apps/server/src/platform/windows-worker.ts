import { inspectWindows, listTargets, readFrame } from './windows.ts'
import type { DesktopRequest } from './desktop.ts'

process.on('message', (request: DesktopRequest) => {
  try {
    const { exe, mode } = request
    if (mode === 'processes') return process.send!(listTargets(exe))
    if (mode === 'frame') return process.send!(readFrame(exe, request.target))
    process.send!(inspectWindows(exe, mode))
  } catch {
    // A failed process query must not look like an empty process list.
    process.send!(null)
  }
})
process.on('disconnect', () => process.exit(0))
