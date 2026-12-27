import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams } from 'react-router-dom'
import { Plus, Trash2 } from 'lucide-react'
import { api } from '../api'
import { useAuth } from '../auth'
import { ErrorBox, Loading, PageHeader } from '../components/ui'

type L = { title: string; kind: 'text' | 'link'; body: string; minutes: number }
type M = { title: string; lessons: L[] }
type Form = { title: string; category: string; summary: string; outcomes: string; modules: M[] }
type Draft = { title: string; category: string; summary: string; outcomes: string[]; modules: M[]; version: number; state: string }

const blank: Form = { title: '', category: '', summary: '', outcomes: '', modules: [{ title: '', lessons: [{ title: '', kind: 'text', body: '', minutes: 5 }] }] }

export default function AuthorEditor() {
  const { id } = useParams()
  const nav = useNavigate()
  const qc = useQueryClient()
  const { can } = useAuth()
  const [f, setF] = useState<Form>(blank)
  const [state, setState] = useState<string>('new')
  const [notice, setNotice] = useState('')
  const draft = useQuery({ queryKey: ['draft', id], enabled: !!id, queryFn: () => api<Draft>(`/api/courses/${id}/draft`) })

  useEffect(() => {
    if (draft.data) {
      const d = draft.data
      setF({ title: d.title, category: d.category, summary: d.summary, outcomes: (d.outcomes ?? []).join('\n'), modules: d.modules ?? [] })
      setState(d.state)
    }
  }, [draft.data])

  const payload = () => ({
    title: f.title, category: f.category, summary: f.summary,
    outcomes: f.outcomes.split('\n').map(s => s.trim()).filter(Boolean),
    modules: f.modules.map(m => ({ ...m, lessons: m.lessons.map(l => ({ ...l, minutes: Number(l.minutes) || 0 })) })),
  })

  const save = useMutation({
    mutationFn: async () => id
      ? api<{ id: string }>(`/api/courses/${id}/draft`, { method: 'PUT', body: payload() })
      : api<{ id: string }>('/api/courses', { method: 'POST', body: payload() }),
    onSuccess: async r => {
      await qc.invalidateQueries()
      setNotice('Draft saved.')
      if (!id) nav(`/author/${r.id}`, { replace: true })
    },
  })
  const publish = useMutation({
    mutationFn: async () => {
      const saved = await save.mutateAsync()
      return api(`/api/courses/${saved.id}/publish`, { method: 'POST' })
    },
    onSuccess: async () => {
      await qc.invalidateQueries()
      nav('/author')
    },
  })

  if (id && draft.isLoading) return <Loading />
  if (id && draft.error) return <ErrorBox error={draft.error} />

  const setMod = (i: number, m: M) => setF({ ...f, modules: f.modules.map((x, j) => (j === i ? m : x)) })
  const setLes = (i: number, j: number, l: L) => setMod(i, { ...f.modules[i], lessons: f.modules[i].lessons.map((x, k) => (k === j ? l : x)) })
  const busy = save.isPending || publish.isPending

  return (
    <>
      <PageHeader title={id ? 'Edit course' : 'New course'}
        subtitle={id ? (state === 'published' ? 'Published versions are immutable — saving starts a new draft version.' : 'Editing the current draft.') : 'Add modules and lessons, then publish.'} />
      <form onSubmit={e => { e.preventDefault(); setNotice(''); save.mutate() }} className="space-y-6">
        <section className="card space-y-4 p-6">
          <div><label className="label" htmlFor="title">Title</label><input id="title" className="input" required maxLength={200} value={f.title} onChange={e => setF({ ...f, title: e.target.value })} /></div>
          <div className="grid gap-4 sm:grid-cols-2">
            <div><label className="label" htmlFor="cat">Category</label><input id="cat" className="input" maxLength={80} value={f.category} onChange={e => setF({ ...f, category: e.target.value })} /></div>
          </div>
          <div><label className="label" htmlFor="sum">Summary</label><textarea id="sum" rows={3} className="input" maxLength={2000} value={f.summary} onChange={e => setF({ ...f, summary: e.target.value })} /></div>
          <div><label className="label" htmlFor="out">Learning outcomes (one per line)</label><textarea id="out" rows={3} className="input" value={f.outcomes} onChange={e => setF({ ...f, outcomes: e.target.value })} /></div>
        </section>

        {f.modules.map((m, i) => (
          <section key={i} className="card p-6">
            <div className="flex items-end gap-3">
              <div className="flex-1"><label className="label" htmlFor={`m${i}`}>Module {i + 1} title</label><input id={`m${i}`} className="input" required value={m.title} onChange={e => setMod(i, { ...m, title: e.target.value })} /></div>
              <button type="button" className="btn-danger" onClick={() => setF({ ...f, modules: f.modules.filter((_, j) => j !== i) })} aria-label={`Remove module ${i + 1}`}><Trash2 size={16} /></button>
            </div>
            <div className="mt-5 space-y-4">
              {m.lessons.map((l, j) => (
                <div key={j} className="rounded-xl border border-slate-200 bg-slate-50 p-4">
                  <div className="grid gap-3 sm:grid-cols-[1fr_140px_100px_auto]">
                    <div><label className="label" htmlFor={`l${i}-${j}`}>Lesson title</label><input id={`l${i}-${j}`} className="input" required value={l.title} onChange={e => setLes(i, j, { ...l, title: e.target.value })} /></div>
                    <div><label className="label" htmlFor={`k${i}-${j}`}>Type</label>
                      <select id={`k${i}-${j}`} className="input" value={l.kind} onChange={e => setLes(i, j, { ...l, kind: e.target.value as L['kind'] })}>
                        <option value="text">Text (markdown)</option><option value="link">External link</option>
                      </select></div>
                    <div><label className="label" htmlFor={`t${i}-${j}`}>Minutes</label><input id={`t${i}-${j}`} className="input" type="number" min={0} max={1000} value={l.minutes} onChange={e => setLes(i, j, { ...l, minutes: Number(e.target.value) })} /></div>
                    <div className="flex items-end"><button type="button" className="btn-danger" aria-label={`Remove lesson ${j + 1} of module ${i + 1}`} onClick={() => setMod(i, { ...m, lessons: m.lessons.filter((_, k) => k !== j) })}><Trash2 size={16} /></button></div>
                  </div>
                  <div className="mt-3">
                    <label className="label" htmlFor={`b${i}-${j}`}>{l.kind === 'link' ? 'URL (https://…)' : 'Content (markdown)'}</label>
                    <textarea id={`b${i}-${j}`} rows={l.kind === 'link' ? 1 : 5} className="input font-mono" value={l.body} onChange={e => setLes(i, j, { ...l, body: e.target.value })} />
                  </div>
                </div>
              ))}
              <button type="button" className="btn-secondary" onClick={() => setMod(i, { ...m, lessons: [...m.lessons, { title: '', kind: 'text', body: '', minutes: 5 }] })}><Plus size={16} /> Add lesson</button>
            </div>
          </section>
        ))}
        <button type="button" className="btn-secondary" onClick={() => setF({ ...f, modules: [...f.modules, { title: '', lessons: [] }] })}><Plus size={16} /> Add module</button>

        {(save.error || publish.error) && <ErrorBox error={save.error ?? publish.error} />}
        {notice && !busy && <div role="status" className="rounded-xl bg-brand-50 px-4 py-3 text-sm text-brand-600">{notice}</div>}
        <div className="flex gap-3 border-t border-slate-200 pt-6">
          <button className="btn-secondary" disabled={busy}>{save.isPending ? 'Saving…' : 'Save draft'}</button>
          {can('course:publish') && <button type="button" className="btn-primary" disabled={busy} onClick={() => { setNotice(''); publish.mutate() }}>{publish.isPending ? 'Publishing…' : 'Save & publish'}</button>}
        </div>
      </form>
    </>
  )
}
