import type { Visit } from "./rules.ts"

export const api: typeof chrome = (globalThis as { browser?: typeof chrome }).browser ?? chrome

export type Context = {
  focus: { title: string; goal: string; project_name: string } | null
  action: { title: string; small_step: string; project_name: string } | null
  paused: boolean
  learning_sites: string[]
  learning_words: string[]
}

export type Capture = { id: string; body: string; at: string }

export type State = {
  port: number
  token: string
  context: Context | null
  visits: Record<string, Visit>
  sent: Record<string, number> // seconds of each visit that Orbit already has
  captures: Capture[]
  choices: Record<string, boolean> // pages the user said do or don't count
}

const empty: State = { port: 4747, token: "", context: null, visits: {}, sent: {}, captures: [], choices: {} }

export const load = async (): Promise<State> => ({ ...empty, ...(await api.storage.local.get(null)) })
export const save = (part: Partial<State>) => api.storage.local.set(part)

export class OrbitError extends Error {
  constructor(message: string, readonly status: number) {
    super(message)
  }
}

export async function call<T>(state: Pick<State, "port" | "token">, method: string, path: string, body?: object): Promise<T> {
  let res: Response
  try {
    res = await fetch(`http://127.0.0.1:${state.port}/api/device/v1${path}`, {
      method,
      headers: { "Content-Type": "application/json", ...(state.token && { Authorization: `Bearer ${state.token}` }) },
      body: body && JSON.stringify(body),
      credentials: "omit",
      signal: AbortSignal.timeout(5000),
    })
  } catch {
    throw new OrbitError("Orbit isn't running.", 0)
  }
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => null)
  if (!res.ok) throw new OrbitError(data?.error?.message ?? "Orbit didn't answer.", res.status)
  return data as T
}
