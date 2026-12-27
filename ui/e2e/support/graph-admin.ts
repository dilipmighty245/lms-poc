import { execFileSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'

type Admin = { id: string; email: string; password: string }

export function createGraphAdmin(flagged = false): Admin & { cleanup: () => void } {
  const directory = mkdtempSync(join(tmpdir(), 'lms-e2e-admin-'))
  const path = join(directory, 'admin.json')
  const invoke = (command: string) => execFileSync('go', ['run', '-tags', 'integration', './cmd/e2e-admin', command, path], {
    cwd: resolve('../backend'), stdio: ['ignore', 'ignore', 'pipe'],
  })
  try { invoke(flagged ? 'create-flagged' : 'create') } catch { rmSync(directory, { recursive: true, force: true }); throw new Error('Could not create graph admin fixture') }
  const admin = JSON.parse(readFileSync(path, 'utf8')) as Admin
  return { ...admin, cleanup: () => {
    invoke('delete')
    rmSync(directory, { recursive: true, force: true })
  } }
}
