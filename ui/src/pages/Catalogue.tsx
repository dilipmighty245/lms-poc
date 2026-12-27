import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Clock, Layers, Search } from 'lucide-react'
import { api, type Course } from '../api'
import { Cover, Empty, ErrorBox, Loading, PageHeader } from '../components/ui'

export default function Catalogue() {
  const [q, setQ] = useState('')
  const [cat, setCat] = useState('')
  const query = useQuery({
    queryKey: ['courses', q, cat],
    queryFn: () => api<{ courses: Course[]; categories: string[] }>(`/api/courses?q=${encodeURIComponent(q)}&category=${encodeURIComponent(cat)}`),
    placeholderData: prev => prev,
  })
  const cats = query.data?.categories ?? []

  return (
    <>
      <PageHeader title="Course catalogue" subtitle="Find a course and start learning." />
      <div className="mb-6 flex flex-wrap items-center gap-3">
        <div className="relative w-full max-w-sm">
          <Search size={16} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
          <input aria-label="Search courses" className="input pl-9" placeholder="Search courses" value={q} onChange={e => setQ(e.target.value)} />
        </div>
        <div className="flex flex-wrap gap-2" role="group" aria-label="Filter by category">
          {['', ...cats].map(c => (
            <button key={c || 'all'} onClick={() => setCat(c)} aria-pressed={cat === c}
              className={`chip px-3 py-1.5 ${cat === c ? 'bg-navy text-white' : 'bg-white text-slate-600 ring-1 ring-slate-200 hover:bg-slate-50'}`}>
              {c || 'All'}
            </button>
          ))}
        </div>
      </div>
      {query.isLoading && <Loading />}
      {query.error && <ErrorBox error={query.error} />}
      {query.data && query.data.courses.length === 0 && (
        <Empty title={q || cat ? 'No courses match your search' : 'No courses are published yet'}>
          {q || cat ? 'Try a different search or category.' : 'Courses will appear here once an author publishes them.'}
        </Empty>
      )}
      <div className="grid gap-5 md:grid-cols-2 lg:grid-cols-3">
        {query.data?.courses.map(c => (
          <Link key={c.id} to={`/courses/${c.id}`} className="card group overflow-hidden transition hover:-translate-y-0.5 hover:shadow-lg">
            <Cover seed={c.id}>
              <span className="chip bg-white/20 text-white">{c.category || 'Course'}</span>
              {c.publishedVersion === 0 && <span className="chip ml-2 bg-amber-200 text-amber-900">Draft</span>}
            </Cover>
            <div className="p-5">
              <h3 className="font-semibold text-navy group-hover:text-brand">{c.title}</h3>
              <p className="mt-2 line-clamp-2 text-sm text-slate-600">{c.summary}</p>
              <div className="mt-4 flex gap-4 text-xs text-slate-500">
                <span className="flex items-center gap-1"><Layers size={14} />{c.lessons} lessons</span>
                <span className="flex items-center gap-1"><Clock size={14} />{c.minutes} min</span>
              </div>
            </div>
          </Link>
        ))}
      </div>
    </>
  )
}
