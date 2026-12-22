"use client"

import { useState } from "react"
import { toast } from "sonner"

import { Section } from "@/components/page"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { send, useApi } from "@/lib/api"
import { ago, clock } from "@/lib/format"
import type { Device, Health, Settings } from "@/lib/types"

function DeviceList({ kind }: { kind: Device["kind"] }) {
  const { data } = useApi<Device[]>("/devices", 10_000)
  const list = data?.filter((d) => d.kind === kind) ?? []
  if (list.length === 0) return null
  return (
    <ul className="mb-4 divide-y border-y">
      {list.map((d) => (
        <li key={d.id} className="flex items-center gap-3 py-2.5">
          <div className="min-w-0 flex-1">
            <p className="truncate">{d.name}</p>
            <p className="text-sm text-muted-foreground">{d.last_seen_at ? `Last heard from ${ago(d.last_seen_at)}` : "Connected"}</p>
          </div>
          <Button size="sm" variant="ghost" className="text-muted-foreground" onClick={() => void send("DELETE", `/devices/${d.id}`).then(() => toast("Disconnected. It can't reach Orbit any more."), (e: Error) => toast.error(e.message))}>Disconnect</Button>
        </li>
      ))}
    </ul>
  )
}

export function Browser() {
  const [code, setCode] = useState<{ code: string; expires_at: string }>()
  return (
    <Section title="Browser extension">
      <DeviceList kind="browser" />
      {code ? (
        <div role="status">
          <p>Type this into the extension. It works once, until {clock(code.expires_at)}.</p>
          <p className="mt-2 font-mono text-3xl tracking-wider select-all">{code.code}</p>
        </div>
      ) : (
        <Button variant="secondary" onClick={() => void send<typeof code>("POST", "/devices/code", { kind: "browser" }).then(setCode, (e: Error) => toast.error(e.message))}>Connect a browser</Button>
      )}
      <p className="mt-3 max-w-prose text-sm text-muted-foreground">It notices docs, courses and learning videos from your list, and lets you save a thought from any page. It sees only the address and title, never what is on the page, and skips private windows.</p>
    </Section>
  )
}

export function Phone() {
  const { data: settings } = useApi<Settings>("/settings")
  const [qr, setQR] = useState<{ qr: string; link: string; expires_at: string }>()
  const on = settings?.phone_sync ?? false
  return (
    <Section title="Android phone">
      <DeviceList kind="phone" />
      <label className="flex items-center gap-3">
        <Switch
          checked={on} disabled={!settings}
          onCheckedChange={(phone_sync) => {
            setQR(undefined)
            void send("PATCH", "/settings", { phone_sync }).catch((e: Error) => toast.error(e.message))
          }}
        />
        Let a paired phone reach Orbit over your Wi-Fi
      </label>
      {on && !qr && <Button variant="secondary" className="mt-4" onClick={() => void send<typeof qr>("POST", "/devices/code", { kind: "phone" }).then(setQR, (e: Error) => toast.error(e.message))}>Connect a phone</Button>}
      {on && qr && (
        <div className="mt-4" role="status">
          <p>Open Orbit on your phone and scan this. It works once, until {clock(qr.expires_at)}.</p>
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img src={qr.qr} alt="Code for connecting your phone" className="mt-3 size-56 rounded-lg" />
        </div>
      )}
      <p className="mt-3 max-w-prose text-sm text-muted-foreground">Off by default. While it is on, other devices on your network can see that something is listening, but only a paired phone gets an answer. Everything between them is encrypted.</p>
    </Section>
  )
}

export function WebCopy({ status, hasKey }: { status: Health; hasKey: boolean }) {
  const { data: settings } = useApi<Settings>("/settings")
  const [key, setKey] = useState("")
  const [address, setAddress] = useState<string | null>(null)
  const fail = (e: Error) => { toast.error(e.message) }
  const sync = async () => { if ((await send<Health>("POST", "/sync/copy")).ok) toast("Your copy is up to date.") }
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    await send("PATCH", "/settings", { copy_url: address ?? "" }).then(() => { setAddress(null); setKey(""); return sync() }).catch(fail)
  }
  const url = settings?.copy_url ?? ""
  return (
    <Section title="A copy on the web" aside={status.last_sync_at && `Sent ${ago(status.last_sync_at)}`}>
      {url && <p className="flex items-baseline gap-2.5"><span aria-hidden className={`size-2 shrink-0 rounded-full ${status.ok ? "bg-primary" : "bg-time"}`} /><span className="break-words">{status.message || <>At <a href={url} target="_blank" rel="noreferrer" className="underline underline-offset-4">{url.replace("https://", "")}</a>.</>}</span></p>}
      {!hasKey && <Button variant="secondary" onClick={() => void send<{ key: string }>("POST", "/copy/key").then((r) => setKey(r.key), fail)}>Set up a copy</Button>}
      {key && (
        <div role="status" className="mb-4">
          <p>Give this key to your server as <code className="font-mono text-sm">ORBIT_COPY_KEY</code>. It is shown only now.</p>
          <p className="mt-2 rounded-md bg-card p-3 font-mono text-sm break-all select-all">{key}</p>
        </div>
      )}
      {hasKey && (!url || address !== null) && (
        <form onSubmit={save} className="mt-3 flex max-w-md gap-2">
          <Input value={address ?? ""} onChange={(e) => setAddress(e.target.value)} placeholder="https://my-orbit.onrender.com" aria-label="Address of your copy" />
          <Button type="submit" variant="secondary" disabled={!address?.trim()}>Save</Button>
        </form>
      )}
      {hasKey && (
        <div className="mt-3 flex flex-wrap gap-2">
          {url && <Button variant="secondary" onClick={() => void sync().catch(fail)}>Send now</Button>}
          {url && address === null && <Button variant="ghost" className="text-muted-foreground" onClick={() => setAddress(url)}>Change address</Button>}
          <Button variant="ghost" className="text-muted-foreground" onClick={() => void send("DELETE", "/copy").then(() => { setKey(""); setAddress(null); toast("The copy is deleted and turned off.") }, fail)}>Delete the copy</Button>
        </div>
      )}
      <p className="mt-3 max-w-prose text-sm text-muted-foreground">Optional. Your own small server, such as a free one on Render, so you can look at Orbit from anywhere and save a thought. Everything in Orbit except keys, folder paths and what was sent to AI goes there, encrypted on the way and in its database. The server itself has to read it to show it to you.</p>
    </Section>
  )
}
