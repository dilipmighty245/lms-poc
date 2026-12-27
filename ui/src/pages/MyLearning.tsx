import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { api, type Enrolment } from '../api'
import { Empty, ErrorBox, Loading, PageHeader, ProgressBar, ago } from '../components/ui'

const tabs = [['all', 'All'], ['active', 'In progress'], ['completed', 'Completed']] as const

export default function MyLearning() {
  const [tab, setTab] = useState<(typeof tabs)[number][0]>('all')
  const q = useQuery({ queryKey: ['enrolments'], queryFn: () => api<Enrolment[]>('/api/me/enrolments') })
  const rows = (q.data ?? []).filter(e => tab === 'all' || e.status === tab)

  return (
    <>
      <PageHeader title="My learning" subtitle="Everything you're enrolled in, with your progress." />
      <div className="mb-5 flex gap-2" role="tablist">
        {tabs.map(([k, label]) => (
          <button key={k} role="tab" aria-selected={tab === k} onClick={() => setTab(k)}
            className={`chip px-4 py-1.5 ${tab === k ? 'bg-navy text-white' : 'bg-white text-slate-600 ring-1 ring-slate-200'}`}>{label}</button>
        ))}
      </div>
      {q.isLoading && <Loading />}
      {q.error && <ErrorBox error={q.error} />}
      {q.data && rows.length === 0 && (
        <Empty title={q.data.length === 0 ? "You're not enrolled in any courses" : 'Nothing in this view'}>
          {q.data.length === 0 && <>Find one in the <Link to="/catalogue" className="text-brand underline">catalogue</Link>.</>}
        </Empty>
      )}
      <div className="space-y-3">
        {rows.map(e => (
          <div key={e.id} className="card flex flex-wrap items-center gap-5 p-5">
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2">
                <Link to={`/courses/${e.courseId}`} className="truncate font-semibold text-navy hover:text-brand">{e.title}</Link>
                <span className={`chip ${e.status === 'completed' ? 'bg-brand-100 text-brand-600' : 'bg-amber-100 text-amber-800'}`}>
                  {e.status === 'completed' ? 'Completed' : 'In progress'}
                </span>
              </div>
              <p className="mt-1 text-xs text-slate-500">{e.category} · {e.completedLessons} of {e.totalLessons} lessons · last activity {ago(e.lastActivity)}</p>
              <div className="mt-3 flex items-center gap-3"><ProgressBar value={e.progress} label={`${e.title} progress`} /><span className="w-10 text-sm font-semibold text-navy">{e.progress}%</span></div>
            </div>
            <Link className={e.status === 'completed' ? 'btn-secondary' : 'btn-primary'}
              to={e.nextLessonId ? `/learn/${e.id}/${e.nextLessonId}` : `/learn/${e.id}`}>
              {e.status === 'completed' ? 'Review' : 'Resume'}
            </Link>
          </div>
        ))}
      </div>
    </>
  )
}
