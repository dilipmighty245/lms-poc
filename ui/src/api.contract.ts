import { request } from './api'

const me: Promise<{ id: string; email: string }> = request('getMe')
const course: Promise<{ id: string }> = request('createCourse', {
  body: {
    title: 'Example',
    category: 'safety',
    summary: 'Example course',
    outcomes: [],
    modules: [],
  },
})

// @ts-expect-error operation names must come from the OpenAPI contract
request('/api/me')
// @ts-expect-error response types are inferred and cannot be overridden
request<{ id: string }>('getMe')
// @ts-expect-error request bodies must match the OpenAPI schema
request('createCourse', { body: { title: 12 } })

void me
void course
