import { useEffect } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, Navigate, useNavigate, useParams } from 'react-router-dom'
import ReactMarkdown from 'react-markdown'
import { CheckCircle2, Circle, ExternalLink } from 'lucide-react'
import { api, type Enrolment, type Lesson, type ModuleRow } from '../api'
import { ErrorBox, Loading, ProgressBar } from '../components/ui'

type Outline = { enrolment: Enrolment; modules: ModuleRow[] }

export default function LessonPlayer() {
  const { eid, lid } = useParams()
  const nav = useNavigate()
  const qc = useQueryClient()
  const outline = useQuery({ queryKey: ['outline', eid], queryFn: () => api<Outline>(`/api/enrolments/${eid}/outline`) })
  const lesson = useQuery({
    queryKey: ['lesson', eid, lid], enabled: !!lid,
    queryFn: () => api<Lesson>(`/api/enrolments/${eid}/lessons/${lid}`),
  })
  const complete = useMutation({
    mutationFn: () => api(`/api/enrolments/${eid}/lessons/${lid}/completion`, { method: 'PUT' }),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ['outline', eid] })
      await qc.invalidateQueries({ queryKey: ['lesson', eid, lid] })
      qc.invalidateQueries({ queryKey: ['dashboard'] })
      qc.invalidateQueries({ queryKey: ['enrolments'] })
    },
  })
  useEffect(() => { window.scrollTo(0, 0) }, [lid])

  if (outline.isLoading) return <Loading />
  if (outline.error) return <ErrorBox error={outline.error} />
  const { enrolment: e, modules } = outline.data!
  const all = modules.flatMap(m => m.lessons)
  if (!lid) {
    const target = e.nextLessonId ?? all[0]?.id
    return target ? <Navigate to={`/learn/${eid}/${target}`} replace /> : <ErrorBox error={new Error('This course has no lessons.')} />
  }
  const l = lesson.data
  const nextId = l?.nextLessonId ?? (() => { const i = all.findIndex(x => x.id === lid); return all[i + 1]?.id })()

  const markAndNext = async () => {
    await complete.mutateAsync()
    if (nextId) nav(`/learn/${eid}/${nextId}`)
  }

  return (
    <div className="grid gap-6 lg:grid-cols-[320px_1fr]">
      <aside className="card h-fit p-5 lg:sticky lg:top-6">
        <Link to={`/courses/${e.courseId}`} className="text-xs text-slate-500 hover:text-brand">← Course overview</Link>
        <h2 className="mt-2 font-bold text-navy">{e.title}</h2>
        <div className="mt-3 flex items-center gap-3"><ProgressBar value={e.progress} label="Course progress" /><span className="text-sm font-semibold text-navy">{e.progress}%</span></div>
        <nav className="mt-5 space-y-4" aria-label="Lessons">
          {modules.map((m, i) => (
            <div key={m.id}>
              <div className="mb-1 text-xs font-semibold uppercase tracking-wide text-slate-500">Module {i + 1}: {m.title}</div>
              <ul className="space-y-0.5">
                {m.lessons.map(x => (
                  <li key={x.id}>
                    <Link to={`/learn/${eid}/${x.id}`} aria-current={x.id === lid ? 'page' : undefined}
                      className={`flex items-center gap-2 rounded-lg px-2 py-2 text-sm ${x.id === lid ? 'bg-mint font-semibold text-brand' : 'text-slate-700 hover:bg-slate-50'}`}>
                      {x.done ? <CheckCircle2 size={16} className="shrink-0 text-brand" aria-label="Completed" /> : <Circle size={16} className="shrink-0 text-slate-300" />}
                      <span className="flex-1">{x.title}</span>
                    </Link>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </nav>
      </aside>

      <article className="card min-w-0 p-8">
        {lesson.isLoading && <Loading />}
        {lesson.error && <ErrorBox error={lesson.error} />}
        {l && (
          <>
            <div className="text-xs font-semibold uppercase tracking-wide text-brand">{l.module} · {l.minutes} min</div>
            <h1 className="mt-1 text-2xl font-bold text-navy">{l.title}</h1>
            <div className="mt-6">
              {l.kind === 'link' ? (
                <a href={l.body} target="_blank" rel="noopener noreferrer" className="btn-secondary">
                  <ExternalLink size={16} /> Open lesson resource
                </a>
              ) : (
                <div className="prose-lesson"><ReactMarkdown>{l.body}</ReactMarkdown></div>
              )}
            </div>
            <div className="mt-10 flex flex-wrap items-center justify-between gap-3 border-t border-slate-100 pt-6">
              {l.done ? <span className="flex items-center gap-2 text-sm font-semibold text-brand"><CheckCircle2 size={18} /> Completed</span> : <span />}
              <div className="flex gap-3">
                {!l.done && <button className="btn-primary" disabled={complete.isPending} onClick={markAndNext}>{nextId ? 'Mark complete & continue' : 'Mark complete'}</button>}
                {l.done && nextId && <Link className="btn-primary" to={`/learn/${eid}/${nextId}`}>Next lesson</Link>}
              </div>
            </div>
            {complete.error && <div className="mt-4"><ErrorBox error={complete.error} /></div>}
          </>
        )}
      </article>
    </div>
  )
}
