import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { request } from '../api'
import { useAuth } from '../auth'

export default function ChangePassword() {
  const { me, reloadMe } = useAuth()
  const navigate = useNavigate()
  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setError('')
    if (newPassword !== confirmation) { setError('New passwords do not match.'); return }
    setBusy(true)
    try {
      await request('changePassword', { body: { currentPassword, newPassword } })
      setCurrentPassword(''); setNewPassword(''); setConfirmation('')
      await reloadMe()
      navigate(me?.platform ? '/platform/tenants' : '/', { replace: true })
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not change password')
    } finally { setBusy(false) }
  }

  return <main className="grid min-h-screen place-items-center px-6 py-12">
    <form onSubmit={submit} className="w-full max-w-sm space-y-4" aria-labelledby="change-password-title">
      <h1 id="change-password-title" className="text-2xl font-bold text-navy">Change password</h1>
      <p className="text-sm text-slate-500">Choose a new password to continue. Use at least 12 characters. Your other sessions will be signed out.</p>
      <div>
        <label htmlFor="current-password" className="label">Current password</label>
        <input id="current-password" className="input" type="password" autoComplete="current-password" required maxLength={256} value={currentPassword} onChange={e => setCurrentPassword(e.target.value)} />
      </div>
      <div>
        <label htmlFor="new-password" className="label">New password</label>
        <input id="new-password" className="input" type="password" autoComplete="new-password" required minLength={12} maxLength={256} value={newPassword} onChange={e => setNewPassword(e.target.value)} />
      </div>
      <div>
        <label htmlFor="confirm-password" className="label">Confirm new password</label>
        <input id="confirm-password" className="input" type="password" autoComplete="new-password" required minLength={12} maxLength={256} value={confirmation} onChange={e => setConfirmation(e.target.value)} />
      </div>
      {error && <div role="alert" className="rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700">{error}</div>}
      <button className="btn-primary w-full" disabled={busy}>{busy ? 'Changing password…' : 'Change password'}</button>
    </form>
  </main>
}
