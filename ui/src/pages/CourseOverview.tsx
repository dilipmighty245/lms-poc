import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { CheckCircle2, Clock, FileText, Layers, Link2, PenSquare } from 'lucide-react'
import { api, type CourseDetail } from '../api'
import { useAuth } from '../auth'
import { Cover, ErrorBox, Loading } from '../components/ui'

export default function CourseOverview() {
  const { id } = useParams()
  const nav = useNavigate()
  const qc = useQueryClient()
  const { can } = useAuth()
  const q = useQuery({ queryKey: ['course', id], queryFn: () => api<CourseDetail>(`/api/courses/${id}`) })
  const enrol = useMutation({
    mutationFn: () => api<{ id: string }>(`/api/courses/${id}/enrolments`, { method: 'POST' }),
    onSuccess: async r => {
      await qc.invalidateQueries()
      nav(`/learn/${r.id}`)
    },
  })

  if (q.isLoading) return <Loading />
  if (q.error) return <ErrorBox error={q.error} />
  const d = q.data!
  const c = d.course
  const canLearn = can('enrolment:create') && d.state === 'published'

  return (
    <>
      <Link to="/catalogue" className="text-sm text-slate-500 hover:text-brand">← Course catalogue</Link>
      <div className="card mt-3 overflow-hidden">
        <Cover seed={c.id}><span className="chip bg-white/20 text-white">{c.category || 'Course'}</span></Cover>
        <div className="flex flex-wrap items-start justify-between gap-4 p-6">
          <div className="max-w-2xl">
            <h1 className="text-2xl font-bold text-navy">{c.title}</h1>
            <p className="mt-2 text-slate-600">{c.summary}</p>
            <div className="mt-4 flex gap-5 text-sm text-slate-500">
              <span className="flex items-center gap-1.5"><Layers size={16} />{c.modules} modules · {c.lessons} lessons</span>
              <span className="flex items-center gap-1.5"><Clock size={16} />{c.minutes} min</span>
            </div>
          </div>
          <div className="flex flex-col gap-2">
            {d.enrolmentId ? (
              <Link className="btn-primary" to={`/learn/${d.enrolmentId}`}>Continue course</Link>
            ) : canLearn ? (
              <button className="btn-primary" disabled={enrol.isPending} onClick={() => enrol.mutate()}>{enrol.isPending ? 'Enrolling…' : 'Enrol in course'}</button>
            ) : null}
            {can('course:edit') && <Link className="btn-secondary" to={`/author/${c.id}`}><PenSquare size={15} /> Edit course</Link>}
            {d.state !== 'published' && <span className="chip bg-amber-100 text-amber-800">Draft v{d.version} — not visible to learners</span>}
          </div>
        </div>
      </div>
      {enrol.error && <div className="mt-4"><ErrorBox error={enrol.error} /></div>}

      <div className="mt-8 grid gap-8 lg:grid-cols-3">
        <section className="lg:col-span-2">
          <h2 className="mb-3 text-lg font-bold text-navy">Syllabus</h2>
          <div className="space-y-3">
            {d.modules.length === 0 && <p className="text-sm text-slate-500">This course has no modules yet.</p>}
            {d.modules.map((m, i) => (
              <details key={m.id} open={i === 0} className="card group">
                <summary className="flex cursor-pointer list-none items-center justify-between px-5 py-4 font-semibold text-navy">
                  <span>Module {i + 1}: {m.title}</span>
                  <span className="text-xs font-normal text-slate-500">{m.lessons.length} lessons</span>
                </summary>
                <ul className="divide-y divide-slate-100 border-t border-slate-100">
                  {m.lessons.map(l => (
                    <li key={l.id} className="flex items-center gap-3 px-5 py-3 text-sm text-slate-700">
                      {l.kind === 'link' ? <Link2 size={16} className="text-slate-400" /> : <FileText size={16} className="text-slate-400" />}
                      <span className="flex-1">{l.title}</span>
                      <span className="text-xs text-slate-500">{l.minutes} min</span>
                    </li>
                  ))}
                </ul>
              </details>
            ))}
          </div>
        </section>
        <aside>
          <h2 className="mb-3 text-lg font-bold text-navy">What you'll learn</h2>
          {(d.outcomes ?? []).length === 0 ? <p className="text-sm text-slate-500">No learning outcomes listed.</p> : (
            <ul className="card space-y-3 p-5">
              {(d.outcomes ?? []).map(o => <li key={o} className="flex gap-2 text-sm text-slate-700"><CheckCircle2 size={18} className="mt-0.5 shrink-0 text-brand" />{o}</li>)}
            </ul>
          )}
        </aside>
      </div>
    </>
  )
}
