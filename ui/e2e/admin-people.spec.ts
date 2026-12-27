import { expect, test } from '@playwright/test'
import { fx } from './support/fixture'

// Regression: roles with no permissions are returned by the API and must not
// break the page. Also covers adding a person through the real API.
test('admin: people page lists users and adds a person', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', e => errors.push(e.message))

  await page.goto('/')
  await page.getByLabel('Email').fill(fx.admin)
  await page.getByLabel('Password').fill(fx.password)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await page.getByRole('navigation', { name: 'Main', exact: true }).getByRole('link', { name: 'People & roles' }).click()

  await expect(page.getByRole('heading', { name: 'People & roles' })).toBeVisible()
  await expect(page.getByRole('cell', { name: fx.student })).toBeVisible()
  await expect(page.getByRole('cell', { name: fx.author })).toBeVisible()

  const email = `added-${Date.now()}@e2e.example`
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Name').fill('Added Person')
  await page.getByLabel('Initial password').fill(`pw-${Date.now()}-long-enough`)
  await page.getByLabel('Role').selectOption('teacher')
  await page.getByRole('button', { name: 'Add person' }).click()
  await expect(page.getByRole('cell', { name: email })).toBeVisible()

  // Reload as a deep link: the page must render from a cold start too.
  await page.goto('/people')
  await expect(page.getByRole('cell', { name: email })).toBeVisible()
  expect(errors).toEqual([])
})
