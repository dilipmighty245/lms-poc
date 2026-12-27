import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { ArrowRight, CheckCircle2, Gauge, PlayCircle } from 'lucide-react'
import { api, type Dashboard } from '../api'
import { useAuth } from '../auth'
import { Cover, Empty, ErrorBox, Loading, PageHeader, ProgressBar, ago } from '../components/ui'

function Kpi({ label, value, icon }: { label: string; value: string; icon: React.ReactNode }) {
  return (
    <div className="card flex items-center gap-4 p-5">
      <div className="grid h-11 w-11 place-items-center rounded-xl bg-mint text-brand">{icon}</div>
      <div>
        <div className="text-2xl font-bold text-navy">{value}</div>
        <div className="text-sm text-slate-500">{label}</div>
      </div>
    </div>
  )
}

export default function Overview() {
  const { me, can } = useAuth()
  const q = useQuery({ queryKey: ['dashboard'], queryFn: () => api<Dashboard>('/api/me/dashboard') })
  const first = me?.displayName.split(' ')[0]

  return (
    <>
      <PageHeader title={`Welcome back, ${first}`} subtitle={me?.tenant?.name} />
      {q.isLoading && <Loading />}
      {q.error && <ErrorBox error={q.error} />}
      {q.data && (
        <>
          <div className="grid gap-4 sm:grid-cols-3">
            <Kpi label="Active courses" value={String(q.data.activeCourses)} icon={<PlayCircle />} />
            <Kpi label="Completed courses" value={String(q.data.completedCourses)} icon={<CheckCircle2 />} />
            <Kpi label="Average progress" value={q.data.activeCourses ? `${q.data.averageProgress}%` : '—'} icon={<Gauge />} />
          </div>

          <h2 className="mb-3 mt-10 text-lg font-bold text-navy">Continue learning</h2>
          {q.data.continueLearning.length === 0 ? (
            <Empty title="You haven't started a course yet">
              {can('course:read') ? <>Browse the <Link className="text-brand underline" to="/catalogue">course catalogue</Link> to find something to learn.</> : 'Courses you are enrolled in will appear here.'}
            </Empty>
          ) : (
            <div className="grid gap-5 md:grid-cols-2 lg:grid-cols-3">
              {q.data.continueLearning.map(e => (
                <div key={e.id} className="card overflow-hidden">
                  <Cover seed={e.courseId}><span className="chip bg-white/20 text-white">{e.category || 'Course'}</span></Cover>
                  <div className="p-5">
                    <h3 className="font-semibold text-navy">{e.title}</h3>
                    <p className="mt-1 text-xs text-slate-500">Last activity {ago(e.lastActivity)}</p>
                    <div className="mt-4 flex items-center gap-3">
                      <ProgressBar value={e.progress} label={`${e.title} progress`} />
                      <span className="text-sm font-semibold text-navy">{e.progress}%</span>
                    </div>
                    <p className="mt-1 text-xs text-slate-500">{e.completedLessons} of {e.totalLessons} lessons</p>
                    <Link to={e.nextLessonId ? `/learn/${e.id}/${e.nextLessonId}` : `/learn/${e.id}`} className="btn-primary mt-4 w-full">
                      Resume <ArrowRight size={16} />
                    </Link>
                    {e.nextLessonTitle && <p className="mt-2 truncate text-xs text-slate-500">Next: {e.nextLessonTitle}</p>}
                  </div>
                </div>
              ))}
            </div>
          )}
        </>
      )}
    </>
  )
}
