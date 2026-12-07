import React from 'react'
import { BrowserRouter, Routes, Route, Link, Navigate, useLocation, useNavigate } from 'react-router-dom'
import { CartridgesPage } from './pages/CartridgesPage'
import { OperationsPage } from './pages/OperationsPage'
import { AnalyticsPage } from './pages/AnalyticsPage'
import { LoginPage } from './pages/LoginPage'
import { ToastContainer } from './components/ToastContainer'
import { ChangePasswordModal } from './components/ChangePasswordModal'
import { AdminUsersPage } from './pages/AdminUsersPage'
import { useCartridgeStore } from './store/cartridgeStore'
import { useAuthStore } from './store/authStore'
import { authApi } from './api/api'

// Компонент для защиты роутов
interface ProtectedRouteProps {
  children: React.ReactNode
}

const ProtectedRoute: React.FC<ProtectedRouteProps> = ({ children }) => {
  const { isAuthenticated, sessionReady, user } = useAuthStore()
  const location = useLocation()

  if (!sessionReady) {
    return <div className="text-center py-12 text-gray-600" role="status">Проверка сессии...</div>
  }
  
  if (!isAuthenticated) {
    return <Navigate to="/login" replace />
  }
  if (user?.passwordChangeRequired && location.pathname !== '/change-password') {
    return <Navigate to="/change-password" replace />
  }
  if (location.pathname.startsWith('/admin') && user?.role !== 'admin') {
    return <Navigate to="/" replace />
  }
  
  return <>{children}</>
}

// Компонент навигации с logout
const AppNav: React.FC = () => {
  const navigate = useNavigate()
  const { isAuthenticated, user, logout } = useAuthStore()

  React.useEffect(() => {
    const expectedRevision = useAuthStore.getState().sessionRevision
    authApi.getCurrentUser().then((user) => {
      useAuthStore.getState().restoreSession(user, expectedRevision)
    }).catch(() => {
      useAuthStore.getState().finishSessionCheck(expectedRevision)
    })
  }, [])

  const [showChangePassword, setShowChangePassword] = React.useState(false)

  const handleLogout = async () => {
    try {
      await authApi.logout()
    } finally {
      logout()
      navigate('/login')
    }
  }

  return (
    <nav className="bg-white shadow">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
        <div className="flex justify-between h-16">
          <div className="flex items-center">
            <Link to="/" className="text-xl font-bold text-gray-800">
              kartg 🖨️
            </Link>
            {isAuthenticated && !user?.passwordChangeRequired && (
              <div className="ml-10 flex items-baseline space-x-4">
                <Link to="/cartridges" className="text-gray-600 hover:text-gray-900 px-3 py-2 rounded-md text-sm font-medium">
                  Картриджи
                </Link>
                <Link to="/operations" className="text-gray-600 hover:text-gray-900 px-3 py-2 rounded-md text-sm font-medium">
                  Операции
                </Link>
                <Link to="/analytics" className="text-gray-600 hover:text-gray-900 px-3 py-2 rounded-md text-sm font-medium">
                  Аналитика
                </Link>
              </div>
            )}
          </div>
          <div className="flex items-center space-x-4">
            {isAuthenticated && user && (
              <>
                {!user.passwordChangeRequired && <div className="flex items-center space-x-2">
                  <button
                    onClick={() => setShowChangePassword(true)}
                    className="text-sm text-gray-600 hover:text-gray-900 flex items-center space-x-1"
                    title="Сменить пароль"
                  >
                    <span>🔑</span>
                    <span>Сменить пароль</span>
                  </button>
                  {user.role === 'admin' && (
                    <button
                      onClick={() => navigate('/admin/users')}
                      className="text-sm text-gray-600 hover:text-gray-900 flex items-center space-x-1"
                      title="Управление пользователями"
                    >
                      <span>👥</span>
                      <span>Пользователи</span>
                    </button>
                  )}
                </div>}
                <span className="text-sm text-gray-600">
                  👤 {user.fullName || user.username} ({user.role === 'admin' ? 'Администратор' : user.role === 'analyst' ? 'Аналитик' : 'Пользователь'})
                </span>
                <button
                  onClick={handleLogout}
                  className="text-sm text-gray-600 hover:text-gray-900"
                >
                  Выход
                </button>
              </>
            )}
          </div>
        </div>
      </div>

      {/* Модальные окна */}
      <ChangePasswordModal
        isOpen={showChangePassword}
        onClose={() => setShowChangePassword(false)}
      />
    </nav>
  )
}

const MandatoryPasswordChangePage: React.FC = () => {
  const navigate = useNavigate()
  return <ChangePasswordModal isOpen forceChange onClose={() => navigate('/')} />
}

function App() {
  const { toasts, removeToast } = useCartridgeStore()

  return (
    <BrowserRouter>
      <div className="min-h-screen bg-gray-100">
        <AppNav />

        <main className="max-w-7xl mx-auto py-6 sm:px-6 lg:px-8">
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route path="/change-password" element={<ProtectedRoute><MandatoryPasswordChangePage /></ProtectedRoute>} />
            <Route path="/admin/users" element={<ProtectedRoute><AdminUsersPage /></ProtectedRoute>} />
            <Route path="/" element={
              <ProtectedRoute>
                <HomePage />
              </ProtectedRoute>
            } />
            <Route path="/cartridges" element={
              <ProtectedRoute>
                <CartridgesPage />
              </ProtectedRoute>
            } />
            <Route path="/operations" element={
              <ProtectedRoute>
                <OperationsPage />
              </ProtectedRoute>
            } />
            <Route path="/analytics" element={
              <ProtectedRoute>
                <AnalyticsPage />
              </ProtectedRoute>
            } />
          </Routes>
        </main>

        <ToastContainer toasts={toasts} removeToast={removeToast} />
      </div>
    </BrowserRouter>
  )
}

function HomePage() {
  return (
    <div className="px-4 py-6 sm:px-0">
      <h1 className="text-3xl font-bold text-gray-900 mb-6">Добро пожаловать в kartg</h1>
      <div className="grid grid-cols-1 md:grid-cols-3 gap-6">
        <Link to="/cartridges" className="block bg-white overflow-hidden shadow rounded-lg hover:shadow-md transition-shadow">
          <div className="px-4 py-5 sm:p-6">
            <h3 className="text-lg font-medium text-gray-900">📦 Картриджи</h3>
            <p className="mt-2 text-sm text-gray-500">
              Управление реестром картриджей: регистрация, поиск, просмотр статуса
            </p>
          </div>
        </Link>
        <Link to="/operations" className="block bg-white overflow-hidden shadow rounded-lg hover:shadow-md transition-shadow">
          <div className="px-4 py-5 sm:p-6">
            <h3 className="text-lg font-medium text-gray-900">🔄 Операции</h3>
            <p className="mt-2 text-sm text-gray-500">
              Отправка на заправку, прием с заправки, утилизация
            </p>
          </div>
        </Link>
        <Link to="/analytics" className="block bg-white overflow-hidden shadow rounded-lg hover:shadow-md transition-shadow">
          <div className="px-4 py-5 sm:p-6">
            <h3 className="text-lg font-medium text-gray-900">📊 Аналитика</h3>
            <p className="mt-2 text-sm text-gray-500">
              Статистика заправок, отчеты, экспорт данных
            </p>
          </div>
        </Link>
      </div>
    </div>
  )
}

export default App
