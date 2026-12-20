import { lazy, StrictMode, Suspense, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router'
import { getToken, onLogout } from './lib/api'
import { LoginPage } from './pages/login'
import { ProjectsPage } from './pages/projects'
import { ProfilePage } from './features/wallet/profile'
import { UserPage } from './pages/user'
import { TooltipProvider } from './components/ui/tooltip'
import './index.css'

// Three.js is needed only here.
const ViewerPage = lazy(() => import('./pages/viewer'))

function App() {
  const [loggedIn, setLoggedIn] = useState(() => getToken() !== null)
  useEffect(() => onLogout(() => setLoggedIn(false)), [])

  if (!loggedIn) return <LoginPage onLogin={() => setLoggedIn(true)} />
  return (
    <Routes>
      <Route path="/profile" element={<ProfilePage />} />
      <Route path="/u/:name" element={<UserPage />} />
      <Route path="/" element={<ProjectsPage />} />
      <Route path="/projects/:id" element={<Suspense><ViewerPage /></Suspense>} />
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <BrowserRouter>
      <TooltipProvider delayDuration={300}>
        <App />
      </TooltipProvider>
    </BrowserRouter>
  </StrictMode>,
)
