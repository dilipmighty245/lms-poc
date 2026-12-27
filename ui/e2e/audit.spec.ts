import { expect, test } from '@playwright/test'
import { call, login } from './support/api'
import { fx } from './support/fixture'

test('mutation appears in audit', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('Email').fill(fx.admin)
  await page.getByLabel('Password').fill(fx.password)
  await page.getByRole('button', { name: 'Sign in' }).click()

  await expect(page.getByRole('heading', { name: /Welcome back/ })).toBeVisible()
  await page.getByRole('navigation', { name: 'Main', exact: true }).getByRole('link', { name: 'Author courses' }).click()
  await page.getByRole('link', { name: 'New course' }).click()
  const title = `Audit course ${Date.now()}`
  await page.getByLabel('Title', { exact: true }).fill(title)
  await page.getByLabel('Category').fill('E2E')
  await page.getByLabel('Module 1 title').fill('Module')
  await page.getByLabel('Lesson title').fill('Lesson')
  await page.getByRole('button', { name: 'Save draft' }).click()
  await expect(page.getByRole('status')).toHaveText('Draft saved.')

  const token = await login(fx.admin, fx.password)
  const me = await call<{ id: string }>(token, 'GET', '/api/me')
  expect(me.status).toBe(200)
  const events = await call<{ events: Array<{ operation_id: string; phase: string; action: string; actor_id: string | null; object_type: string; result: string | null }> }>(token, 'GET', '/api/audit/events?limit=200')
  expect(events.status).toBe(200)
  const pair = events.data.events.filter(event => event.action === 'course.create' && event.object_type === 'course' && event.actor_id === me.data.id)
  const intent = pair.find(event => event.phase === 'intent')
  expect(intent).toBeTruthy()
  const outcome = pair.find(event => event.phase === 'outcome' && event.operation_id === intent?.operation_id)
  expect(outcome?.result).toBe('success')

  const verify = await call<{ ok: boolean }>(token, 'GET', '/api/audit/verify')
  expect(verify.status).toBe(200)
  expect(verify.data.ok).toBe(true)

  await page.getByRole('navigation', { name: 'Main', exact: true }).getByRole('link', { name: 'Overview', exact: true }).click()
  await expect(page.getByRole('heading', { name: /Welcome back/ })).toBeVisible()
  await page.getByRole('navigation', { name: 'Main', exact: true }).getByRole('link', { name: 'People & roles' }).click()
  await expect(page.getByRole('heading', { name: 'People & roles' })).toBeVisible()
})
