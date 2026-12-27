import { NavLink, Outlet } from 'react-router-dom'
import { BookMarked, Building2, GraduationCap, LayoutDashboard, LibraryBig, LogOut, PenSquare, Users } from 'lucide-react'
import { useAuth } from '../auth'

export default function Layout() {
  const { me, logout, can } = useAuth()
  if (!me) return null
  const items = [
    !me.platform && { to: '/', label: 'Overview', icon: LayoutDashboard, end: true },
    can('course:read') && { to: '/catalogue', label: 'Course catalogue', icon: LibraryBig },
    can('enrolment:read:self') && { to: '/learning', label: 'My learning', icon: BookMarked },
    can('course:create') && { to: '/author', label: 'Author courses', icon: PenSquare },
    can('user:manage') && { to: '/people', label: 'People & roles', icon: Users },
    can('tenant:provision') && { to: '/platform/tenants', label: 'Institutions', icon: Building2 },
  ].filter(Boolean) as { to: string; label: string; icon: typeof Users; end?: boolean }[]

  const initials = me.displayName.split(/\s+/).map(w => w[0]).slice(0, 2).join('').toUpperCase()

  return (
    <div className="flex min-h-screen">
      <aside className="sticky top-0 hidden h-screen w-64 shrink-0 flex-col bg-navy text-white md:flex">
        <div className="flex items-center gap-3 px-6 py-6">
          <div className="grid h-9 w-9 place-items-center rounded-xl bg-brand"><GraduationCap size={20} /></div>
          <div>
            <div className="text-base font-bold leading-tight">Carbon LMS</div>
            <div className="max-w-[10rem] truncate text-xs text-white/60">{me.tenant?.name ?? 'Platform'}</div>
          </div>
        </div>
        <nav className="flex-1 space-y-1 px-3" aria-label="Main">
          {items.map(({ to, label, icon: Icon, end }) => (
            <NavLink key={to} to={to} end={end}
              className={({ isActive }) => `flex items-center gap-3 rounded-lg px-3 py-2.5 text-sm font-medium transition ${isActive ? 'bg-white/10 text-white' : 'text-white/70 hover:bg-white/5 hover:text-white'}`}>
              <Icon size={18} /> {label}
            </NavLink>
          ))}
        </nav>
        <div className="border-t border-white/10 p-4">
          <div className="flex items-center gap-3">
            <div className="grid h-9 w-9 place-items-center rounded-full bg-brand text-xs font-bold">{initials}</div>
            <div className="min-w-0 flex-1">
              <div className="truncate text-sm font-semibold">{me.displayName}</div>
              <div className="truncate text-xs capitalize text-white/60">{me.platform ? 'platform admin' : me.roles.map(r => r.replace(/_/g, ' ')).join(', ')}</div>
            </div>
            <button onClick={logout} aria-label="Sign out" title="Sign out" className="rounded-lg p-2 text-white/70 hover:bg-white/10 hover:text-white"><LogOut size={18} /></button>
          </div>
        </div>
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex items-center justify-between border-b border-slate-200 bg-white px-4 py-3 md:hidden">
          <span className="font-bold text-navy">Carbon LMS</span>
          <button onClick={logout} className="btn-secondary py-1">Sign out</button>
        </header>
        <nav className="flex gap-1 overflow-x-auto border-b border-slate-200 bg-white px-2 py-2 md:hidden" aria-label="Main (mobile)">
          {items.map(({ to, label, end }) => (
            <NavLink key={to} to={to} end={end}
              className={({ isActive }) => `whitespace-nowrap rounded-lg px-3 py-1.5 text-sm font-medium ${isActive ? 'bg-mint text-brand' : 'text-slate-600'}`}>{label}</NavLink>
          ))}
        </nav>
        <main className="mx-auto w-full max-w-6xl flex-1 px-5 py-8 md:px-10"><Outlet /></main>
      </div>
    </div>
  )
}
