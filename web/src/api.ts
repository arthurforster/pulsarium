/** Answers of the service, see internal/web/web.go. */
export interface Setup {
  url: string
  header: string
  key: string
  /** link that opens the app and connects it */
  app: string
  /** image that leads to this page on a phone */
  qr: string
  last_contact: number
}

export interface State {
  version: string
  mcp: string
  regions: string[]
  /** whether the user manages the others */
  owner: boolean
  /** ID of the person whose data this is */
  person: string
  /** everybody that the user can see */
  people: Person[]
  phone: { devices: string[] | null; last_upload?: number; last_contact: number }
  accounts: Account[]
  /** that may read the data */
  apps: App[]
  syncing: boolean
  sign_in: { state?: 'waiting' | 'failed'; url?: string; error?: string }
}

export interface Person {
  id: string
  name: string
}

/** An account at a vendor whose cloud the service reads. */
export interface Account {
  id: string
  vendor: Vendor
  user: string
  region: string
  refused: boolean
  devices: string[] | null
  last_sync?: number
  last_error?: string
}

/** ID of a brand */
export type Vendor = 'xiaomi' | 'huawei'

/** An application like Claude. */
export interface App {
  id: string
  /** host */
  name: string
  connected: number
}

export interface AccessRequest {
  /** host that gets the access */
  app: string
  /** whether it runs on the computer of the user */
  local: boolean
  signed_in: boolean
  /** of the user, can be empty */
  name: string
  /** whether the data of other people is included */
  everyone: boolean
}

/** Api calls the service for the data of one person. */
export type Api = <T = unknown>(method: string, path: string, body?: unknown) => Promise<T>

export const ownerId = 'owner'

/** stay remembers in this browser whether its user wants to stay logged in. */
export const stay = {
  get wanted() {
    return localStorage.getItem('stay') === '1'
  },
  set wanted(on: boolean) {
    localStorage.setItem('stay', on ? '1' : '0')
  },
}

/** code is one of the keys of errors in i18n.ts. */
export class ApiError extends Error {
  constructor(
    readonly code: string,
    readonly next = '',
  ) {
    super(code)
  }
}

export async function api<T = unknown>(method: string, path: string, body?: unknown): Promise<T> {
  let response: Response
  try {
    response = await fetch(`/api/${path}`, { method, body: body === undefined ? undefined : JSON.stringify(body) })
  } catch {
    throw new ApiError('offline')
  }
  const answer = await response.json().catch(() => ({ error: 'failed' }))
  if (!response.ok) throw new ApiError(answer.error ?? 'failed', answer.next)
  return answer as T
}
