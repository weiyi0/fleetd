import { useAuth } from './auth.js'
import router from './router.js'

export class ApiError extends Error {
  constructor(status, message) {
    super(message)
    this.status = status
  }
}

export async function api(method, path, body, { quiet401 = false } = {}) {
  const raw = body instanceof Blob // file uploads go as the request body itself
  const headers = {}
  if (body !== undefined) headers['Content-Type'] = raw ? 'application/octet-stream' : 'application/json'
  if (method !== 'GET') headers['X-CSRF-Token'] = useAuth().csrf
  const res = await fetch(path, {
    method,
    headers,
    body: body === undefined || raw ? body : JSON.stringify(body),
    credentials: 'same-origin',
  })
  if (res.status === 204) return null
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    if (res.status === 401 && !quiet401 && path !== '/api/login') {
      useAuth().$reset()
      router.push({ path: '/login', query: { next: router.currentRoute.value.fullPath } })
    }
    throw new ApiError(res.status, data.error || res.statusText)
  }
  return data
}
