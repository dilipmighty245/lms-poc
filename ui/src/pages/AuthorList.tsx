import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Plus } from 'lucide-react'
import { api, type Course } from '../api'
import { Empty, ErrorBox, Loading, PageHeader } from '../components/ui'

export default function AuthorList() {
  const q = useQuery({ queryKey: ['courses', '', ''], queryFn: () => api<{ courses: Course[] }>('/api/courses') })
  return (
    <>
      <PageHeader title="Author courses" subtitle="Create, edit and publish courses."
        action={<Link to="/author/new" className="btn-primary"><Plus size={16} /> New course</Link>} />
      {q.isLoading && <Loading />}
      {q.error && <ErrorBox error={q.error} />}
      {q.data && q.data.courses.length === 0 && <Empty title="No courses yet">Create the first course to get started.</Empty>}
      {q.data && q.data.courses.length > 0 && (
        <div className="card overflow-hidden">
          <table className="w-full text-left text-sm">
            <thead className="bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr><th className="px-5 py-3">Course</th><th className="px-5 py-3">Category</th><th className="px-5 py-3">Lessons</th><th className="px-5 py-3">Status</th><th /></tr>
            </thead>
            <tbody className="divide-y divide-slate-100">
              {q.data.courses.map(c => (
                <tr key={c.id}>
                  <td className="px-5 py-3 font-medium text-navy">{c.title}</td>
                  <td className="px-5 py-3 text-slate-600">{c.category}</td>
                  <td className="px-5 py-3 text-slate-600">{c.lessons}</td>
                  <td className="px-5 py-3">
                    {c.publishedVersion === 0 ? <span className="chip bg-amber-100 text-amber-800">Draft</span>
                      : c.latestVersion > c.publishedVersion ? <span className="chip bg-sky-100 text-sky-800">v{c.publishedVersion} live · v{c.latestVersion} draft</span>
                      : <span className="chip bg-brand-100 text-brand-600">Published v{c.publishedVersion}</span>}
                  </td>
                  <td className="px-5 py-3 text-right"><Link className="font-semibold text-brand hover:underline" to={`/author/${c.id}`}>Edit</Link></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}
