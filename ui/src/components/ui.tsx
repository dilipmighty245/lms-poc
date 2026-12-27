import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { BookOpen, Lock, SearchX } from 'lucide-react'

export function PageHeader({ title, subtitle, action }: { title: string; subtitle?: string; action?: ReactNode }) {
  return (
    <div className="mb-6 flex flex-wrap items-end justify-between gap-3">
      <div>
        <h1 className="text-2xl font-bold text-navy">{title}</h1>
        {subtitle && <p className="mt-1 text-sm text-slate-500">{subtitle}</p>}
      </div>
      {action}
    </div>
  )
}

export function Empty({ title, children, icon }: { title: string; children?: ReactNode; icon?: ReactNode }) {
  return (
    <div className="card grid place-items-center px-6 py-14 text-center">
      <div className="mb-3 grid h-12 w-12 place-items-center rounded-full bg-mint text-brand">{icon ?? <BookOpen size={22} />}</div>
      <h2 className="text-base font-semibold text-navy">{title}</h2>
      {children && <div className="mt-1 max-w-md text-sm text-slate-500">{children}</div>}
    </div>
  )
}

export function ErrorBox({ error }: { error: unknown }) {
  return (
    <div role="alert" className="rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
      {error instanceof Error ? error.message : 'Something went wrong'}
    </div>
  )
}

export function Loading() {
  return <div className="py-10 text-center text-sm text-slate-500">Loading…</div>
}

export function Forbidden() {
  return (
    <Empty title="You don't have access to this page" icon={<Lock size={22} />}>
      Your role doesn't include this page. <Link className="text-brand underline" to="/">Go to your start page</Link>, or ask an administrator if you think this is a mistake.
    </Empty>
  )
}

export function NotFound() {
  return (
    <Empty title="Page not found" icon={<SearchX size={22} />}>
      <Link className="text-brand underline" to="/">Back to overview</Link>
    </Empty>
  )
}

export function ProgressBar({ value, label }: { value: number; label?: string }) {
  return (
    <div className="h-2 w-full overflow-hidden rounded-full bg-slate-100" role="progressbar" aria-valuenow={value}
      aria-valuemin={0} aria-valuemax={100} aria-label={label ?? 'Progress'}>
      <div className="h-full rounded-full bg-brand transition-all" style={{ width: `${value}%` }} />
    </div>
  )
}

const palette = [
  'from-[#112e40] to-[#087f69]', 'from-[#087f69] to-[#46b39d]', 'from-[#1b4560] to-[#3b8ea5]',
  'from-[#0b3b2e] to-[#2c9f7f]', 'from-[#26435a] to-[#5aa6a0]',
]
export function Cover({ seed, children }: { seed: string; children?: ReactNode }) {
  let h = 0
  for (const ch of seed) h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return (
    <div className={`relative h-28 rounded-t-2xl bg-gradient-to-br ${palette[h % palette.length]} p-4`} aria-hidden="true">
      <div className="absolute -right-6 -top-6 h-28 w-28 rounded-full bg-white/10" />
      <div className="absolute bottom-0 right-10 h-16 w-16 rounded-full bg-white/10" />
      {children}
    </div>
  )
}

export function ago(unix: number): string {
  const s = Math.max(0, Date.now() / 1000 - unix)
  if (s < 60) return 'just now'
  if (s < 3600) return `${Math.floor(s / 60)} min ago`
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`
  return `${Math.floor(s / 86400)} d ago`
}
