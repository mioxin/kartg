import React, { useCallback, useEffect, useState } from 'react'
import { authApi, getApiErrorMessage, ManagedUserRole, UserInfo } from '../api/api'
import { useAuthStore } from '../store/authStore'

export const AdminUsersPage: React.FC = () => {
  const currentUser = useAuthStore(state => state.user)
  const [users, setUsers] = useState<UserInfo[]>([])
  const [username, setUsername] = useState('')
  const [fullName, setFullName] = useState('')
  const [role, setRole] = useState<ManagedUserRole>('user')
  const [temporaryPassword, setTemporaryPassword] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)

  const loadUsers = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      setUsers(await authApi.listUsers())
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, 'Не удалось загрузить пользователей'))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { void loadUsers() }, [loadUsers])

  const createUser = async (event: React.FormEvent) => {
    event.preventDefault()
    setError('')
    try {
      const result = await authApi.createManagedUser(username.trim(), fullName.trim(), role)
      setTemporaryPassword(result.temporaryPassword)
      setUsername('')
      setFullName('')
      setRole('user')
      await loadUsers()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, 'Не удалось создать пользователя'))
    }
  }

  const setDisabled = async (user: UserInfo) => {
    const disabled = !user.disabled
    const verb = disabled ? 'заблокировать' : 'разблокировать'
    if (!window.confirm(`Вы действительно хотите ${verb} вход для ${user.username}?`)) return
    setError('')
    try {
      await authApi.setUserDisabled(user.id, disabled)
      await loadUsers()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, 'Не удалось изменить статус пользователя'))
    }
  }

  const deleteUser = async (user: UserInfo) => {
    if (!window.confirm(`Удалить пользователя ${user.username}? Его учетная запись будет деактивирована.`)) return
    setError('')
    try {
      await authApi.deleteManagedUser(user.id)
      await loadUsers()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, 'Не удалось удалить пользователя'))
    }
  }

  return (
    <div className="px-4 py-6 sm:px-0 space-y-6">
      <header>
        <h1 className="text-3xl font-bold text-gray-900">Пользователи</h1>
        <p className="mt-2 text-sm text-gray-600">Создание учетных записей, блокировка входа и удаление пользователей.</p>
      </header>

      {error && <div role="alert" className="rounded-md border border-red-200 bg-red-50 p-3 text-sm text-red-800">{error}</div>}

      {temporaryPassword && (
        <section className="rounded-md border border-amber-300 bg-amber-50 p-4" aria-live="polite">
          <h2 className="font-semibold text-amber-900">Одноразовый пароль создан</h2>
          <p className="mt-1 text-sm text-amber-800">Передайте его пользователю безопасным способом. После закрытия страницы пароль больше не отображается.</p>
          <div className="mt-3 flex flex-col gap-2 sm:flex-row">
            <input aria-label="Одноразовый пароль" readOnly value={temporaryPassword} className="min-w-0 flex-1 rounded border border-amber-400 bg-white px-3 py-2 font-mono text-sm" onFocus={event => event.currentTarget.select()} />
            <button type="button" onClick={() => void navigator.clipboard.writeText(temporaryPassword)} className="rounded bg-amber-700 px-4 py-2 text-sm font-medium text-white hover:bg-amber-800">Скопировать</button>
            <button type="button" onClick={() => setTemporaryPassword('')} className="rounded border border-amber-500 px-4 py-2 text-sm font-medium text-amber-900 hover:bg-amber-100">Скрыть</button>
          </div>
        </section>
      )}

      <section className="rounded-lg bg-white p-5 shadow">
        <h2 className="text-lg font-semibold text-gray-900">Новый пользователь</h2>
        <p className="mt-1 text-sm text-gray-600">Система сгенерирует временный пароль. При первом входе пользователь должен будет задать свой.</p>
        <form onSubmit={createUser} className="mt-4 grid grid-cols-1 gap-4 sm:grid-cols-4">
          <label className="text-sm font-medium text-gray-700">
            Логин
            <input required minLength={3} maxLength={50} pattern="[A-Za-z0-9_]+" autoComplete="off" value={username} onChange={event => setUsername(event.target.value)} className="mt-1 block w-full rounded-md border border-gray-300 px-3 py-2" />
          </label>
          <label className="text-sm font-medium text-gray-700">
            Имя
            <input maxLength={100} value={fullName} onChange={event => setFullName(event.target.value)} className="mt-1 block w-full rounded-md border border-gray-300 px-3 py-2" />
          </label>
          <label className="text-sm font-medium text-gray-700">
            Роль
            <select value={role} onChange={event => setRole(event.target.value === 'analyst' ? 'analyst' : 'user')} className="mt-1 block w-full rounded-md border border-gray-300 px-3 py-2">
              <option value="user">Пользователь</option>
              <option value="analyst">Аналитик</option>
            </select>
          </label>
          <div className="flex items-end">
            <button type="submit" disabled={loading} className="w-full rounded-md bg-blue-600 px-4 py-2 font-medium text-white hover:bg-blue-700 disabled:opacity-50">{loading ? 'Сохранение…' : 'Создать пользователя'}</button>
          </div>
        </form>
        <p className="mt-2 text-xs text-gray-500">Логин: латинские буквы, цифры и знак подчеркивания; от 3 до 50 символов.</p>
      </section>

      <section className="overflow-hidden rounded-lg bg-white shadow">
        <div className="flex items-center justify-between border-b border-gray-200 px-5 py-4">
          <h2 className="text-lg font-semibold text-gray-900">Учетные записи</h2>
          <button type="button" onClick={() => void loadUsers()} disabled={loading} className="text-sm font-medium text-blue-700 hover:text-blue-900 disabled:opacity-50">Обновить</button>
        </div>
        {loading && users.length === 0 ? <p className="p-5 text-sm text-gray-600">Загрузка…</p> : users.length === 0 ? <p className="p-5 text-sm text-gray-600">Пользователей нет.</p> : (
          <div className="overflow-x-auto">
            <table className="min-w-full divide-y divide-gray-200">
              <thead className="bg-gray-50 text-left text-xs uppercase tracking-wide text-gray-500">
                <tr><th className="px-5 py-3">Пользователь</th><th className="px-5 py-3">Роль</th><th className="px-5 py-3">Статус</th><th className="px-5 py-3">Действия</th></tr>
              </thead>
              <tbody className="divide-y divide-gray-200">
                {users.map(user => {
                  const isSelf = user.id === currentUser?.id
                  return <tr key={user.id}>
                    <td className="px-5 py-4"><div className="font-medium text-gray-900">{user.fullName || user.username}</div><div className="text-sm text-gray-500">{user.username}</div></td>
                    <td className="px-5 py-4 text-sm text-gray-700">{user.role === 'admin' ? 'Администратор' : user.role === 'analyst' ? 'Аналитик' : 'Пользователь'}</td>
                    <td className="px-5 py-4 text-sm">
                      {user.disabled ? <span className="text-red-700">Вход заблокирован</span> : user.passwordChangeRequired ? <span className="text-amber-700">Ожидает смены временного пароля</span> : <span className="text-green-700">Активен</span>}
                    </td>
                    <td className="px-5 py-4 whitespace-nowrap text-sm">
                      <div className="flex flex-wrap gap-3">
                        <button type="button" disabled={isSelf || user.role === 'admin'} onClick={() => void setDisabled(user)} className="font-medium text-blue-700 hover:text-blue-900 disabled:cursor-not-allowed disabled:text-gray-400">{user.disabled ? 'Разблокировать' : 'Заблокировать'}</button>
                        <button type="button" disabled={isSelf || user.role === 'admin'} onClick={() => void deleteUser(user)} className="font-medium text-red-700 hover:text-red-900 disabled:cursor-not-allowed disabled:text-gray-400">Удалить</button>
                      </div>
                    </td>
                  </tr>
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>
      <p className="text-xs text-gray-500">Администраторские учетные записи нельзя блокировать или удалять через этот раздел.</p>
    </div>
  )
}
