import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../api'
import { ErrorBox, Loading, PageHeader } from '../components/ui'

type U = { id: string; email: string; displayName: string; status: string; roles: { id: string; role: string }[] }
type R = { name: string; permissions: string[] }

export default function People() {
  const qc = useQueryClient()
  const users = useQuery({ queryKey: ['users'], queryFn: () => api<U[]>('/api/users') })
  const roles = useQuery({ queryKey: ['roles'], queryFn: () => api<R[]>('/api/roles') })
  const [f, setF] = useState({ email: '', displayName: '', password: '', role: 'student' })
  const create = useMutation({
    mutationFn: () => api('/api/users', { method: 'POST', body: { email: f.email, displayName: f.displayName, password: f.password, role: { role: f.role } } }),
    onSuccess: () => { setF({ email: '', displayName: '', password: '', role: 'student' }); qc.invalidateQueries({ queryKey: ['users'] }) },
  })
  const submit = (e: FormEvent) => { e.preventDefault(); create.mutate() }
  const assignable = (roles.data ?? []).filter(r => (r.permissions ?? []).length > 0)

  return (
    <>
      <PageHeader title="People & roles" subtitle="Add people to your institution and assign their role." />
      <form onSubmit={submit} className="card mb-8 grid gap-4 p-6 md:grid-cols-5">
        <div className="md:col-span-1"><label className="label" htmlFor="pe">Email</label><input id="pe" type="email" required className="input" value={f.email} onChange={e => setF({ ...f, email: e.target.value })} /></div>
        <div><label className="label" htmlFor="pn">Name</label><input id="pn" required className="input" value={f.displayName} onChange={e => setF({ ...f, displayName: e.target.value })} /></div>
        <div><label className="label" htmlFor="pp">Initial password</label><input id="pp" type="password" minLength={12} required className="input" autoComplete="new-password" value={f.password} onChange={e => setF({ ...f, password: e.target.value })} /></div>
        <div><label className="label" htmlFor="pr">Role</label>
          <select id="pr" className="input" value={f.role} onChange={e => setF({ ...f, role: e.target.value })}>
            {assignable.map(r => <option key={r.name} value={r.name}>{r.name.replace(/_/g, ' ')}</option>)}
          </select></div>
        <div className="flex items-end"><button className="btn-primary w-full" disabled={create.isPending}>Add person</button></div>
        <p className="text-xs text-slate-500 md:col-span-5">Passwords must be at least 12 characters.</p>
        {create.error && <div className="md:col-span-5"><ErrorBox error={create.error} /></div>}
      </form>
      {users.isLoading && <Loading />}
      {users.error && <ErrorBox error={users.error} />}
      {users.data && (
        <div className="card overflow-hidden">
          <table className="w-full text-left text-sm">
            <thead className="bg-slate-50 text-xs uppercase tracking-wide text-slate-500"><tr><th className="px-5 py-3">Name</th><th className="px-5 py-3">Email</th><th className="px-5 py-3">Roles</th><th className="px-5 py-3">Status</th></tr></thead>
            <tbody className="divide-y divide-slate-100">
              {users.data.map(u => (
                <tr key={u.id}>
                  <td className="px-5 py-3 font-medium text-navy">{u.displayName}</td>
                  <td className="px-5 py-3 text-slate-600">{u.email}</td>
                  <td className="px-5 py-3"><div className="flex flex-wrap gap-1">{(u.roles ?? []).map(r => <span key={r.id} className="chip bg-mint capitalize text-brand-600">{r.role.replace(/_/g, ' ')}</span>)}</div></td>
                  <td className="px-5 py-3 capitalize text-slate-600">{u.status}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}
