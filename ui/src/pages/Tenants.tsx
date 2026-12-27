import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { request, type Tenant } from '../api'
import { Empty, ErrorBox, Loading, PageHeader } from '../components/ui'

const empty = { name: '', slug: '', country: '', adminName: '', adminEmail: '', adminPassword: '' }

export default function Tenants() {
  const qc = useQueryClient()
  const q = useQuery({ queryKey: ['tenants'], queryFn: () => request('listTenants') })
  const [f, setF] = useState(empty)
  const create = useMutation({
    mutationFn: () => request('provisionTenant', { body: { Name: f.name, Slug: f.slug, Country: f.country, AdminName: f.adminName, AdminEmail: f.adminEmail, AdminPassword: f.adminPassword } }),
    onSuccess: () => { setF(empty); qc.invalidateQueries({ queryKey: ['tenants'] }) },
  })
  const submit = (e: FormEvent) => { e.preventDefault(); create.mutate() }
  const [target, setTarget] = useState<Tenant | null>(null)
  const [confirm, setConfirm] = useState('')
  const del = useMutation({
    mutationFn: (t: Tenant) => request('deleteTenant', { path: { id: t.id }, body: { confirmSlug: confirm } }),
    onSuccess: () => { setTarget(null); setConfirm(''); qc.invalidateQueries({ queryKey: ['tenants'] }) },
  })
  const field = (k: keyof typeof empty, label: string, type = 'text') => (
    <div><label className="label" htmlFor={k}>{label}</label>
      <input id={k} type={type} required={k !== 'country'} className="input" value={f[k]} minLength={k === 'adminPassword' ? 12 : undefined}
        autoComplete={type === 'password' ? 'new-password' : undefined} onChange={e => setF({ ...f, [k]: e.target.value })} /></div>
  )
  return (
    <>
      <PageHeader title="Institutions" subtitle="Provision a new institution with its first administrator." />
      <form onSubmit={submit} className="card mb-8 grid gap-4 p-6 md:grid-cols-3">
        {field('name', 'Institution name')}{field('slug', 'Short name (a-z, 0-9, -)')}{field('country', 'Country code')}
        {field('adminName', 'Administrator name')}{field('adminEmail', 'Administrator email', 'email')}{field('adminPassword', 'Initial password (12+ chars)', 'password')}
        <div className="md:col-span-3"><button className="btn-primary" disabled={create.isPending}>{create.isPending ? 'Provisioning…' : 'Provision institution'}</button></div>
        {create.error && <div className="md:col-span-3"><ErrorBox error={create.error} /></div>}
      </form>
      {q.isLoading && <Loading />}
      {q.error && <ErrorBox error={q.error} />}
      {q.data && q.data.length === 0 && <Empty title="No institutions yet" />}
      {q.data && q.data.length > 0 && (
        <div className="card overflow-hidden"><table className="w-full text-left text-sm">
          <thead className="bg-slate-50 text-xs uppercase tracking-wide text-slate-500"><tr><th className="px-5 py-3">Name</th><th className="px-5 py-3">Short name</th><th className="px-5 py-3">Country</th><th className="px-5 py-3">Status</th><th /></tr></thead>
          <tbody className="divide-y divide-slate-100">{q.data.map(t => <tr key={t.id}><td className="px-5 py-3 font-medium text-navy">{t.name}</td><td className="px-5 py-3 text-slate-600">{t.slug}</td><td className="px-5 py-3 text-slate-600">{t.country}</td><td className="px-5 py-3 capitalize text-slate-600">{t.status}</td><td className="px-5 py-3 text-right"><button className="btn-danger py-1" onClick={() => { setTarget(t); setConfirm(""); del.reset() }}>Delete</button></td></tr>)}</tbody>
        </table></div>
      )}
      {target && (
        <div role="dialog" aria-modal="true" aria-labelledby="del-title" className="fixed inset-0 z-50 grid place-items-center bg-black/40 p-4">
          <form className="card w-full max-w-md p-6" onSubmit={e => { e.preventDefault(); del.mutate(target) }}>
            <h2 id="del-title" className="text-lg font-bold text-navy">Delete {target.name}?</h2>
            <p className="mt-2 text-sm text-slate-600">This permanently deletes the institution and all of its users, courses, enrolments and progress. It cannot be undone.</p>
            <label className="label mt-4" htmlFor="confirm">Type <b>{target.slug}</b> to confirm</label>
            <input id="confirm" className="input" autoFocus autoComplete="off" value={confirm} onChange={e => setConfirm(e.target.value)} />
            {del.error && <div className="mt-3"><ErrorBox error={del.error} /></div>}
            <div className="mt-5 flex justify-end gap-3">
              <button type="button" className="btn-secondary" onClick={() => setTarget(null)}>Cancel</button>
              <button className="btn bg-red-600 text-white hover:bg-red-700" disabled={confirm !== target.slug || del.isPending}>{del.isPending ? 'Deleting…' : 'Delete institution'}</button>
            </div>
          </form>
        </div>
      )}
    </>
  )
}
