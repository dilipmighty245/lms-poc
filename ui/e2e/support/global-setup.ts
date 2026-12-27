import { mkdirSync, writeFileSync } from 'node:fs'
import { randomBytes } from 'node:crypto'
import { call, login, API } from './api'
import { createGraphAdmin } from './graph-admin'

export type Fixture = {
  password: string
  tenantName: string
  tenantId: string
  slug: string
  admin: string
  author: string
  student: string
  courseId: string
  courseTitle: string
  category: string
  lessons: string[]
}

// Creates an isolated tenant, its users and one published course purely through
// the public API, exactly as an operator would. Unique names keep runs independent.
export default async function globalSetup() {
  const health = await fetch(`${API}/healthz`).catch(() => null)
  if (!health?.ok) throw new Error(`API not reachable at ${API}; start the stack with \`make dev\``)

  const platform = createGraphAdmin()
  let plat: string | null = null
  const id = randomBytes(4).toString('hex')
  const password = `pw-${randomBytes(12).toString('hex')}`
  const f: Fixture = {
    password, tenantName: `E2E Institute ${id}`, tenantId: '', slug: `e2e-${id}`,
    admin: `admin-${id}@e2e.example`, author: `author-${id}@e2e.example`, student: `student-${id}@e2e.example`,
    courseId: '', courseTitle: `Introduction to Soldering ${id}`, category: `E2E-${id}`,
    lessons: ['Tools and setup', 'Making a joint'],
  }

  const cleanup = async () => {
    try {
      if (f.tenantId) {
        const r = await call(plat, 'DELETE', `/api/platform/tenants/${f.tenantId}`, { confirmSlug: f.slug })
        if (r.status !== 204) throw new Error(`e2e tenant cleanup status: ${r.status}`)
      }
    } finally { platform.cleanup() }
  }

  try {
    plat = await login(platform.email, platform.password)
    const t = await call<{ id: string }>(plat, 'POST', '/api/platform/tenants', {
      name: f.tenantName, slug: f.slug, country: 'GB', adminEmail: f.admin, adminName: 'E2E Admin', adminPassword: password })
    if (t.status !== 201) throw new Error(`provision tenant: ${t.status} ${JSON.stringify(t.data)}`)
    f.tenantId = t.data.id
    const admin = await login(f.admin, password)

    for (const [email, name, role] of [[f.author, 'E2E Author', 'content_author'], [f.student, 'Sam Student', 'student']]) {
      const u = await call(admin, 'POST', '/api/users', { email, displayName: name, password, role: { role } })
      if (u.status !== 201) throw new Error(`create ${role}: ${u.status} ${JSON.stringify(u.data)}`)
    }

    const author = await login(f.author, password)
    const c = await call<{ id: string }>(author, 'POST', '/api/courses', {
      title: f.courseTitle, category: f.category,
      summary: 'Learn to make reliable solder joints safely.',
      outcomes: ['Set up a safe soldering station', 'Make a clean through-hole joint'],
      modules: [{ title: 'Soldering basics', lessons: [
        { title: f.lessons[0], kind: 'text', body: '## Tools\n\nYou need an iron, solder and a stand.', minutes: 5 },
        { title: f.lessons[1], kind: 'text', body: '## The joint\n\nHeat the pad and the lead together, then feed solder.', minutes: 8 },
      ] }],
    })
    if (c.status !== 201) throw new Error(`create course: ${c.status} ${JSON.stringify(c.data)}`)
    f.courseId = c.data.id
    const p = await call(author, 'POST', `/api/courses/${f.courseId}/publish`)
    if (p.status !== 200) throw new Error(`publish: ${p.status}`)

    mkdirSync('e2e/.run', { recursive: true })
    writeFileSync('e2e/.run/fixture.json', JSON.stringify(f))

    return cleanup
  } catch (error) {
    await cleanup()
    throw error
  }
}
