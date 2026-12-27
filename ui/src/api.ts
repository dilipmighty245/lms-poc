// All server state goes through here. The access token lives in memory only; the
// refresh token is an HttpOnly cookie the browser sends to /api/auth.

let accessToken: string | null = null
let refreshing: Promise<boolean> | null = null

export class ApiError extends Error {
  constructor(public status: number, message: string) {
    super(message)
  }
}

export function setToken(t: string | null) {
  accessToken = t
}

export async function refreshSession(): Promise<boolean> {
  refreshing ??= (async () => {
    try {
      const r = await fetch('/api/auth/refresh', { method: 'POST', credentials: 'same-origin' })
      if (!r.ok) return false
      accessToken = (await r.json()).accessToken
      return true
    } catch {
      return false
    } finally {
      refreshing = null
    }
  })()
  return refreshing
}

type Opts = { method?: string; body?: unknown }

export async function api<T = unknown>(path: string, opts: Opts = {}, retry = true): Promise<T> {
  const headers: Record<string, string> = {}
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json'
  if (accessToken) headers.Authorization = `Bearer ${accessToken}`
  const r = await fetch(path, {
    method: opts.method ?? 'GET',
    headers,
    credentials: 'same-origin',
    body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
  })
  if (r.status === 401 && retry && !path.startsWith('/api/auth/')) {
    if (await refreshSession()) return api<T>(path, opts, false)
    window.dispatchEvent(new Event('lms:signed-out'))
  }
  if (r.status === 204) return undefined as T
  const text = await r.text()
  const data = text ? JSON.parse(text) : undefined
  if (!r.ok) throw new ApiError(r.status, data?.error ?? `Request failed (${r.status})`)
  return data as T
}

// ---- types mirroring the API ----
export type Me = {
  id: string
  email: string
  displayName: string
  platform: boolean
  tenant?: { id: string; name: string; slug: string; country: string }
  permissions: string[]
  roles: string[]
}
export type Course = {
  id: string; title: string; category: string; summary: string
  publishedVersion: number; latestVersion: number; modules: number; lessons: number; minutes: number
}
export type LessonRow = { id: string; title: string; kind: string; minutes: number; done?: boolean }
export type ModuleRow = { id: string; title: string; lessons: LessonRow[] }
export type CourseDetail = {
  course: Course; outcomes: string[]; modules: ModuleRow[]; version: number; state: string; enrolmentId?: string
}
export type Enrolment = {
  id: string; courseId: string; title: string; category: string; version: number; status: 'active' | 'completed'
  totalLessons: number; completedLessons: number; progress: number
  enrolledAt: number; lastActivity: number; nextLessonId?: string; nextLessonTitle?: string
}
export type Dashboard = {
  activeCourses: number; completedCourses: number; averageProgress: number; continueLearning: Enrolment[]
}
export type Lesson = {
  id: string; title: string; kind: 'text' | 'link'; body: string; minutes: number; module: string; done: boolean; nextLessonId?: string
}
