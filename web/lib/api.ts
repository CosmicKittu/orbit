import useSWR, { mutate } from "swr"

const BASE = "/api/v1"

export class ApiError extends Error {
  constructor(
    readonly code: string,
    message: string
  ) {
    super(message)
  }
}

/** Orbit itself did not answer, as opposed to answering with a problem. */
export function isUnreachable(e: unknown) {
  return e instanceof ApiError && e.code === "unreachable"
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(BASE + path, {
      method,
      headers: body === undefined ? undefined : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError("unreachable", "Orbit isn't running.")
  }
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => null)
  if (res.status === 401 && data?.error?.code === "signed_out") location.reload() // only on the copy, which then shows its sign-in page
  if (!res.ok) {
    throw new ApiError(data?.error?.code ?? "unreachable", data?.error?.message ?? "Orbit isn't answering.")
  }
  return data as T
}

const get = <T>(path: string) => request<T>("GET", path)

/** Reads a path and keeps it fresh while the page is visible. */
export function useApi<T>(path: string | null, refreshMs = 60_000) {
  return useSWR<T, ApiError>(path, get, { refreshInterval: refreshMs, keepPreviousData: true, dedupingInterval: 1000 })
}

/** Changes something, then refreshes whatever is on screen. */
export async function send<T = unknown>(method: "POST" | "PUT" | "PATCH" | "DELETE", path: string, body?: unknown) {
  const result = await request<T>(method, path, body ?? (method === "DELETE" ? undefined : {}))
  void mutate(() => true)
  return result
}
