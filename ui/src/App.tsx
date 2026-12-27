import { Navigate, Route, Routes } from 'react-router-dom'
import { useAuth } from './auth'
import Layout from './components/Layout'
import SignIn from './pages/SignIn'
import ChangePassword from './pages/ChangePassword'
import Overview from './pages/Overview'
import Catalogue from './pages/Catalogue'
import MyLearning from './pages/MyLearning'
import CourseOverview from './pages/CourseOverview'
import LessonPlayer from './pages/LessonPlayer'
import AuthorList from './pages/AuthorList'
import AuthorEditor from './pages/AuthorEditor'
import People from './pages/People'
import Tenants from './pages/Tenants'
import { Forbidden, NotFound } from './components/ui'

function Guard({ perm, children }: { perm: string; children: JSX.Element }) {
  const { can } = useAuth()
  return can(perm) ? children : <Forbidden />
}

export default function App() {
  const { me, loading } = useAuth()
  if (loading) return <div className="grid h-screen place-items-center text-slate-500">Loading…</div>
  if (!me) return <Routes><Route path="*" element={<SignIn />} /></Routes>

  if (me.mustChangePassword) return <Routes>
    <Route path="/change-password" element={<ChangePassword />} />
    <Route path="*" element={<Navigate to="/change-password" replace />} />
  </Routes>

  return (
    <Routes>
      <Route path="change-password" element={<Navigate to={me.platform ? "/platform/tenants" : "/"} replace />} />
      <Route element={<Layout />}>
        <Route index element={me.platform ? <Navigate to="/platform/tenants" replace /> : <Overview />} />
        <Route path="catalogue" element={<Guard perm="course:read"><Catalogue /></Guard>} />
        <Route path="learning" element={<Guard perm="enrolment:read"><MyLearning /></Guard>} />
        <Route path="courses/:id" element={<Guard perm="course:read"><CourseOverview /></Guard>} />
        <Route path="learn/:eid" element={<Guard perm="lesson:read"><LessonPlayer /></Guard>} />
        <Route path="learn/:eid/:lid" element={<Guard perm="lesson:read"><LessonPlayer /></Guard>} />
        <Route path="author" element={<Guard perm="course:create"><AuthorList /></Guard>} />
        <Route path="author/new" element={<Guard perm="course:create"><AuthorEditor /></Guard>} />
        <Route path="author/:id" element={<Guard perm="course:edit"><AuthorEditor /></Guard>} />
        <Route path="people" element={<Guard perm="user:manage"><People /></Guard>} />
        <Route path="platform/tenants" element={<Guard perm="tenant:provision"><Tenants /></Guard>} />
        <Route path="*" element={<NotFound />} />
      </Route>
    </Routes>
  )
}
