import { useState, type FormEvent } from 'react'
import { GraduationCap } from 'lucide-react'
import { useAuth } from '../auth'

export default function SignIn() {
  const { login } = useAuth()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      await login(email, password)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Sign in failed')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="grid min-h-screen lg:grid-cols-2">
      <div className="hidden flex-col justify-between bg-navy p-12 text-white lg:flex">
        <div className="flex items-center gap-3">
          <div className="grid h-10 w-10 place-items-center rounded-xl bg-brand"><GraduationCap /></div>
          <span className="text-lg font-bold">Carbon LMS</span>
        </div>
        <div>
          <h2 className="max-w-md text-4xl font-bold leading-tight">Learn it. Practise it. Prove it.</h2>
          <p className="mt-4 max-w-md text-white/70">One place for courses, progress and the skills you can show to an employer.</p>
        </div>
        <div className="text-sm text-white/40">© Carbon LMS</div>
      </div>
      <div className="grid place-items-center px-6 py-12">
        <form onSubmit={submit} className="w-full max-w-sm" aria-labelledby="signin-title">
          <h1 id="signin-title" className="text-2xl font-bold text-navy">Sign in</h1>
          <p className="mt-1 text-sm text-slate-500">Use the email and password for your institution account.</p>
          <div className="mt-8 space-y-4">
            <div>
              <label htmlFor="email" className="label">Email</label>
              <input id="email" className="input" type="email" autoComplete="username" required value={email} onChange={e => setEmail(e.target.value)} />
            </div>
            <div>
              <label htmlFor="password" className="label">Password</label>
              <input id="password" className="input" type="password" autoComplete="current-password" required value={password} onChange={e => setPassword(e.target.value)} />
            </div>
            {error && <div role="alert" className="rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700">{error}</div>}
            <button className="btn-primary w-full" disabled={busy}>{busy ? 'Signing in…' : 'Sign in'}</button>
          </div>
        </form>
      </div>
    </div>
  )
}
