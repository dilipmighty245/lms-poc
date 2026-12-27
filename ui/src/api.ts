import { operations, type OperationTypes } from './generated/operations.gen'

export type {
  Course, CourseDetail, Dashboard, Draft, Enrolment, Lesson, LessonInput, Me, Module,
  ModuleInput, Role, RoleBinding, Tenant, User,
} from './generated'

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

async function send(path: string, method: string, options: { body?: unknown; noAuth?: boolean } = {}) {
  const headers: Record<string, string> = {}
  if (options.body !== undefined) headers['Content-Type'] = 'application/json'
  if (accessToken && !options.noAuth) headers.Authorization = `Bearer ${accessToken}`
  return fetch(path, {
    method,
    headers,
    credentials: 'same-origin',
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
  })
}

export async function refreshSession(): Promise<boolean> {
  refreshing ??= (async () => {
    try {
      const r = await send('/api/auth/refresh', 'POST', { noAuth: true })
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

type OperationName = keyof OperationTypes
type Data<K extends OperationName> = OperationTypes[K]['data']
type Field<D, K extends PropertyKey> = K extends keyof D ? D[K] : never
type FieldArg<D, K extends 'body' | 'path' | 'query'> =
  [Field<D, K>] extends [never] ? {} : undefined extends Field<D, K>
    ? { [P in K]?: Exclude<Field<D, K>, undefined> }
    : { [P in K]: Field<D, K> }
type RequestOptions<D> = FieldArg<D, 'body'> & FieldArg<D, 'path'> & FieldArg<D, 'query'>
type RequiredDataKeys<D> = { [K in keyof D]-?: {} extends Pick<D, K> ? never : K }[keyof D]
type RequestArguments<D> = [RequiredDataKeys<Pick<D, Extract<keyof D, 'body' | 'path' | 'query'>>>] extends [never]
  ? [options?: RequestOptions<D>]
  : [options: RequestOptions<D>]

export async function request<K extends OperationName>(
  operation: K,
  ...args: RequestArguments<Data<K>>
): Promise<OperationTypes[K]['response']> {
  const options = (args[0] ?? {}) as RequestOptions<Data<K>>
  const endpoint = operations[operation]
  const pathParams = (options as { path?: Record<string, string | number> }).path ?? {}
  let path = endpoint.path.replace(/\{([^}]+)\}/g, (_, name: string) => encodeURIComponent(String(pathParams[name])))
  const query = (options as { query?: Record<string, string | number | boolean | undefined> }).query
  if (query) {
    const search = new URLSearchParams()
    for (const [name, value] of Object.entries(query)) {
      if (value !== undefined) search.set(name, String(value))
    }
    const suffix = search.toString()
    if (suffix) path += `?${suffix}`
  }

  const body = (options as { body?: unknown }).body
  let r = await send(path, endpoint.method, { body })
  if (r.status === 401 && !endpoint.path.startsWith('/api/auth/')) {
    if (await refreshSession()) r = await send(path, endpoint.method, { body })
    else window.dispatchEvent(new Event('lms:signed-out'))
  }
  if (r.status === 204) return undefined as OperationTypes[K]['response']
  const text = await r.text()
  const data = text ? JSON.parse(text) : undefined
  if (!r.ok) throw new ApiError(r.status, data?.error ?? `Request failed (${r.status})`)
  return data as OperationTypes[K]['response']
}
