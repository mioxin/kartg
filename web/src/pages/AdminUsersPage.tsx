import React, { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { authApi, getApiErrorMessage, ManagedUserRole, UserInfo } from '../api/api'
import { useAuthStore } from '../store/authStore'
import i18n from '../i18n'
import { getRoleLabel } from '../constants/roles'

export const AdminUsersPage: React.FC = () => {
  const { t } = useTranslation()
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
      setError(getApiErrorMessage(err, i18n.t('admin.loadError')))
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
      setError(getApiErrorMessage(err, t('admin.createError')))
    }
  }

  const setDisabled = async (user: UserInfo) => {
    const disabled = !user.disabled
    const confirmMessage = disabled
      ? t('admin.confirmBlockUser', { username: user.username })
      : t('admin.confirmUnblockUser', { username: user.username })
    if (!window.confirm(confirmMessage)) return
    setError('')
    try {
      await authApi.setUserDisabled(user.id, disabled)
      await loadUsers()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, t('admin.statusError')))
    }
  }

  const deleteUser = async (user: UserInfo) => {
    if (!window.confirm(t('admin.confirmDeleteUser', { username: user.username }))) return
    setError('')
    try {
      await authApi.deleteManagedUser(user.id)
      await loadUsers()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, t('admin.deleteError')))
    }
  }

  return (
    <div className="px-4 py-6 sm:px-0 space-y-6">
      <header>
        <h1 className="text-3xl font-bold text-gray-900">{t('admin.title')}</h1>
        <p className="mt-2 text-sm text-gray-600">{t('admin.subtitle')}</p>
      </header>

      {error && <div role="alert" className="rounded-md border border-red-200 bg-red-50 p-3 text-sm text-red-800">{error}</div>}

      {temporaryPassword && (
        <section className="rounded-md border border-amber-300 bg-amber-50 p-4" aria-live="polite">
          <h2 className="font-semibold text-amber-900">{t('admin.tempPasswordTitle')}</h2>
          <p className="mt-1 text-sm text-amber-800">{t('admin.tempPasswordDescription')}</p>
          <div className="mt-3 flex flex-col gap-2 sm:flex-row">
            <input aria-label={t('admin.tempPasswordAria')} readOnly value={temporaryPassword} className="min-w-0 flex-1 rounded border border-amber-400 bg-white px-3 py-2 font-mono text-sm" onFocus={event => event.currentTarget.select()} />
            <button type="button" onClick={() => void navigator.clipboard.writeText(temporaryPassword)} className="rounded bg-amber-700 px-4 py-2 text-sm font-medium text-white hover:bg-amber-800">{t('common.copy')}</button>
            <button type="button" onClick={() => setTemporaryPassword('')} className="rounded border border-amber-500 px-4 py-2 text-sm font-medium text-amber-900 hover:bg-amber-100">{t('common.hide')}</button>
          </div>
        </section>
      )}

      <section className="rounded-lg bg-white p-5 shadow">
        <h2 className="text-lg font-semibold text-gray-900">{t('admin.newUserTitle')}</h2>
        <p className="mt-1 text-sm text-gray-600">{t('admin.newUserDescription')}</p>
        <form onSubmit={createUser} className="mt-4 grid grid-cols-1 gap-4 sm:grid-cols-4">
          <label className="text-sm font-medium text-gray-700">
            {t('admin.usernameLabel')}
            <input required minLength={3} maxLength={50} pattern="[A-Za-z0-9_]+" autoComplete="off" value={username} onChange={event => setUsername(event.target.value)} className="mt-1 block w-full rounded-md border border-gray-300 px-3 py-2" />
          </label>
          <label className="text-sm font-medium text-gray-700">
            {t('admin.fullNameLabel')}
            <input maxLength={100} value={fullName} onChange={event => setFullName(event.target.value)} className="mt-1 block w-full rounded-md border border-gray-300 px-3 py-2" />
          </label>
          <label className="text-sm font-medium text-gray-700">
            {t('admin.roleLabel')}
            <select value={role} onChange={event => setRole(event.target.value === 'analyst' ? 'analyst' : 'user')} className="mt-1 block w-full rounded-md border border-gray-300 px-3 py-2">
              <option value="user">{t('roles.user')}</option>
              <option value="analyst">{t('roles.analyst')}</option>
            </select>
          </label>
          <div className="flex items-end">
            <button type="submit" disabled={loading} className="w-full rounded-md bg-blue-600 px-4 py-2 font-medium text-white hover:bg-blue-700 disabled:opacity-50">{loading ? t('common.saving') : t('admin.createButton')}</button>
          </div>
        </form>
        <p className="mt-2 text-xs text-gray-500">{t('admin.usernameHint')}</p>
      </section>

      <section className="overflow-hidden rounded-lg bg-white shadow">
        <div className="flex items-center justify-between border-b border-gray-200 px-5 py-4">
          <h2 className="text-lg font-semibold text-gray-900">{t('admin.accountsTitle')}</h2>
          <button type="button" onClick={() => void loadUsers()} disabled={loading} className="text-sm font-medium text-blue-700 hover:text-blue-900 disabled:opacity-50">{t('common.refresh')}</button>
        </div>
        {loading && users.length === 0 ? <p className="p-5 text-sm text-gray-600">{t('common.loading')}</p> : users.length === 0 ? <p className="p-5 text-sm text-gray-600">{t('admin.noUsers')}</p> : (
          <div className="overflow-x-auto">
            <table className="min-w-full divide-y divide-gray-200">
              <thead className="bg-gray-50 text-left text-xs uppercase tracking-wide text-gray-500">
                <tr><th className="px-5 py-3">{t('admin.colUser')}</th><th className="px-5 py-3">{t('admin.colRole')}</th><th className="px-5 py-3">{t('admin.colStatus')}</th><th className="px-5 py-3">{t('admin.colActions')}</th></tr>
              </thead>
              <tbody className="divide-y divide-gray-200">
                {users.map(user => {
                  const isSelf = user.id === currentUser?.id
                  return <tr key={user.id}>
                    <td className="px-5 py-4"><div className="font-medium text-gray-900">{user.fullName || user.username}</div><div className="text-sm text-gray-500">{user.username}</div></td>
                    <td className="px-5 py-4 text-sm text-gray-700">{getRoleLabel(user.role, t)}</td>
                    <td className="px-5 py-4 text-sm">
                      {user.disabled ? <span className="text-red-700">{t('admin.statusDisabled')}</span> : user.passwordChangeRequired ? <span className="text-amber-700">{t('admin.statusPendingPassword')}</span> : <span className="text-green-700">{t('admin.statusActive')}</span>}
                    </td>
                    <td className="px-5 py-4 whitespace-nowrap text-sm">
                      <div className="flex flex-wrap gap-3">
                        <button type="button" disabled={isSelf || user.role === 'admin'} onClick={() => void setDisabled(user)} className="font-medium text-blue-700 hover:text-blue-900 disabled:cursor-not-allowed disabled:text-gray-400">{user.disabled ? t('admin.actionUnblock') : t('admin.actionBlock')}</button>
                        <button type="button" disabled={isSelf || user.role === 'admin'} onClick={() => void deleteUser(user)} className="font-medium text-red-700 hover:text-red-900 disabled:cursor-not-allowed disabled:text-gray-400">{t('common.delete')}</button>
                      </div>
                    </td>
                  </tr>
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>
      <p className="text-xs text-gray-500">{t('admin.adminProtectedHint')}</p>
    </div>
  )
}
