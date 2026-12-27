import { expect, test } from '@playwright/test'
import { createGraphAdmin } from './support/graph-admin'
import { call, login } from './support/api'

test('seeded admin must change password before platform access', async ({ page }) => {
  const admin = createGraphAdmin(true)
  try {
    const otherSession = await login(admin.email, admin.password)
    const nextPassword = `Changed-${Date.now()}-password!`
    await page.goto('/platform/tenants')
    await page.getByLabel('Email').fill(admin.email)
    await page.getByLabel('Password', { exact: true }).fill(admin.password)
    await page.getByRole('button', { name: 'Sign in' }).click()
    await expect(page).toHaveURL(/\/change-password$/)
    await expect(page.getByRole('heading', { name: 'Change password' })).toBeVisible()
    await expect(page.getByRole('navigation')).toHaveCount(0)
    await page.goto('/people')
    await expect(page).toHaveURL(/\/change-password$/)
    await page.getByLabel('Current password', { exact: true }).fill(admin.password)
    await page.getByLabel('New password', { exact: true }).fill(nextPassword)
    await page.getByLabel('Confirm new password', { exact: true }).fill(nextPassword)
    await page.getByRole('button', { name: 'Change password', exact: true }).click()
    await expect(page).toHaveURL(/\/platform\/tenants$/)
    await expect(page.getByRole('navigation', { name: 'Main', exact: true })).toBeVisible()
    expect((await call(otherSession, 'GET', '/api/me')).status).toBe(401)
    expect((await call(null, 'POST', '/api/auth/login', { email: admin.email, password: admin.password })).status).toBe(401)
    const token = await login(admin.email, nextPassword)
    const me = await call<{ mustChangePassword: boolean }>(token, 'GET', '/api/me')
    expect(me.status).toBe(200)
    expect(me.data.mustChangePassword).toBe(false)
  } finally { admin.cleanup() }
})
