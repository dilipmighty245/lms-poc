// Minimal client for the public HTTP API, used only to create test fixtures.
export const API = process.env.E2E_API_URL ?? 'http://127.0.0.1:8090'

export async function call<T = unknown>(token: string | null, method: string, path: string, body?: unknown): Promise<{ status: number; data: T }> {
  const r = await fetch(API + path, {
    method,
    headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const text = await r.text()
  return { status: r.status, data: (text ? JSON.parse(text) : undefined) as T }
}

export async function login(email: string, password: string): Promise<string> {
  const r = await call<{ accessToken: string }>(null, 'POST', '/api/auth/login', { email, password })
  if (r.status !== 200) throw new Error(`login ${email} failed: ${r.status}`)
  return r.data.accessToken
}

export function need(name: string): string {
  const v = process.env[name]
  if (!v) throw new Error(`${name} is required (use \`make e2e\`, which reads it from the local demo setup)`)
  return v
}
