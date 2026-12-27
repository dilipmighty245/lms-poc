import { expect, test, type Page } from '@playwright/test'
import { call, login } from './support/api'
import { fx } from './support/fixture'

async function signIn(page: Page, email: string, password = fx.password) {
  await page.goto('/')
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Sign in' }).click()
}

const nav = (page: Page) => page.getByRole('navigation', { name: 'Main', exact: true })

test.describe.configure({ mode: 'serial' })

test('rejects a wrong password with a generic message', async ({ page }) => {
  await signIn(page, fx.student, 'definitely-not-the-password')
  await expect(page.getByRole('alert')).toHaveText('invalid email or password')
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
})

test('learner: browse, enrol, complete lessons and see progress', async ({ page }) => {
  await signIn(page, fx.student)

  // A new learner has real, empty state: nothing is invented.
  await expect(page.getByRole('heading', { name: 'Welcome back, Sam' })).toBeVisible()
  await expect(page.getByText("You haven't started a course yet")).toBeVisible()
  await expect(page.getByText('Active courses').locator('..').getByText('0', { exact: true })).toBeVisible()
  await expect(nav(page).getByRole('link', { name: 'Author courses' })).toHaveCount(0)
  await expect(nav(page).getByRole('link', { name: 'People & roles' })).toHaveCount(0)

  // Catalogue: server-side search and category filter.
  await nav(page).getByRole('link', { name: 'Course catalogue', exact: true }).click()
  await page.getByLabel('Search courses').fill('no-such-course-zzz')
  await expect(page.getByText('No courses match your search')).toBeVisible()
  await page.getByLabel('Search courses').fill(fx.courseTitle)
  await expect(page.getByRole('link', { name: new RegExp(fx.courseTitle) })).toBeVisible()
  await page.getByLabel('Search courses').fill('')
  await page.getByRole('button', { name: fx.category }).click()
  await page.getByRole('link', { name: new RegExp(fx.courseTitle) }).click()

  // Course overview shows the real syllabus and outcomes.
  await expect(page.getByRole('heading', { name: fx.courseTitle })).toBeVisible()
  await expect(page.getByText('Set up a safe soldering station')).toBeVisible()
  await expect(page.getByText(`Module 1: Soldering basics`)).toBeVisible()
  await expect(page.getByText(fx.lessons[1])).toBeVisible()

  // Enrol lands on the first lesson.
  await page.getByRole('button', { name: 'Enrol in course' }).click()
  await expect(page).toHaveURL(/\/learn\/e_[a-f0-9]+\/l_/)
  await expect(page.getByRole('heading', { name: fx.lessons[0] })).toBeVisible()
  await expect(page.getByRole('progressbar', { name: 'Course progress' })).toHaveAttribute('aria-valuenow', '0')

  // Complete lesson 1 -> moves on, progress derived from stored completions.
  await page.getByRole('button', { name: 'Mark complete & continue' }).click()
  await expect(page.getByRole('heading', { name: fx.lessons[1] })).toBeVisible()
  await expect(page.getByRole('progressbar', { name: 'Course progress' })).toHaveAttribute('aria-valuenow', '50')

  // Progress survives a reload (it is stored in the graph, not the browser).
  await page.reload()
  await expect(page.getByRole('heading', { name: fx.lessons[1] })).toBeVisible()
  await expect(page.getByRole('progressbar', { name: 'Course progress' })).toHaveAttribute('aria-valuenow', '50')

  // Finish the course.
  await page.getByRole('button', { name: 'Mark complete' }).click()
  await expect(page.getByText('Completed', { exact: true }).first()).toBeVisible()
  await expect(page.getByRole('progressbar', { name: 'Course progress' })).toHaveAttribute('aria-valuenow', '100')

  // My learning and the overview reflect it.
  await nav(page).getByRole('link', { name: 'My learning', exact: true }).click()
  const row = page.locator('div.card', { hasText: fx.courseTitle })
  await expect(row.getByText('Completed')).toBeVisible()
  await expect(row.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '100')
  await nav(page).getByRole('link', { name: 'Overview', exact: true }).click()
  await expect(page.getByText('Completed courses').locator('..').getByText('1', { exact: true })).toBeVisible()
})

test('session survives reload and sign-out ends it', async ({ page }) => {
  await signIn(page, fx.student)
  await expect(page.getByRole('heading', { name: /Welcome back/ })).toBeVisible()
  await page.reload() // access token is memory-only; the HttpOnly refresh cookie restores it
  await expect(page.getByRole('heading', { name: /Welcome back/ })).toBeVisible()
  await page.getByRole('button', { name: 'Sign out' }).first().click()
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
})

test('learner cannot reach staff screens or staff APIs', async ({ page }) => {
  await signIn(page, fx.student)
  await expect(page.getByRole('heading', { name: /Welcome back/ })).toBeVisible()
  for (const path of ['/author', '/author/new', '/people', '/platform/tenants']) {
    await page.goto(path)
    await expect(page.getByText("You don't have access to this page")).toBeVisible()
  }
  // The server enforces it independently of the UI.
  const token = await login(fx.student, fx.password)
  for (const [method, path] of [['GET', '/api/users'], ['POST', '/api/courses'], ['POST', '/api/platform/tenants'], ['GET', '/api/roles']]) {
    expect((await call(token, method, path, method === 'POST' ? {} : undefined)).status, `${method} ${path}`).toBe(403)
  }
  expect((await call(null, 'GET', '/api/me')).status).toBe(401)
})
