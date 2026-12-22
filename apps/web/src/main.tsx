import { lazy, StrictMode, Suspense, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router'
import { getToken, onLogout } from './lib/api'
import { LoginPage } from './pages/login'
import { CommunityPage } from './pages/community'
import { ProjectsPage } from './pages/projects'
import { ProfilePage } from './features/wallet/profile'
import { UserPage } from './pages/user'
import { TooltipProvider } from './components/ui/tooltip'
import { useChosenTexturePack } from './features/packs/texture-pack'
import './index.css'

// Three.js is needed only in these two.
const ViewerPage = lazy(() => import('./pages/viewer'))
const PublicationPage = lazy(() => import('./pages/publication'))

function App() {
  const [loggedIn, setLoggedIn] = useState(() => getToken() !== null)
  useEffect(() => onLogout(() => setLoggedIn(false)), [])

  if (!loggedIn) return <LoginPage onLogin={() => setLoggedIn(true)} />
  return <LoggedIn />
}

function LoggedIn() {
  useChosenTexturePack()
  return (
    <Routes>
      <Route path="/profile" element={<ProfilePage />} />
      <Route path="/u/:name" element={<UserPage />} />
      <Route path="/community" element={<CommunityPage />} />
      <Route path="/community/:id" element={<Suspense><PublicationPage /></Suspense>} />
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
