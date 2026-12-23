import { inspectWindows } from './windows.ts'

process.on('message', ({ exe, mode }: { exe: string; mode: 'status' | 'launch' }) => {
  try {
    process.send!(inspectWindows(exe, mode))
  } catch {
    // A failed process query must not look like an empty process list.
    process.send!(null)
  }
})
process.on('disconnect', () => process.exit(0))
