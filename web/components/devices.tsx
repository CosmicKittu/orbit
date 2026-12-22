"use client"

import { useState } from "react"
import { toast } from "sonner"

import { Section } from "@/components/page"
import { Button } from "@/components/ui/button"
import { Switch } from "@/components/ui/switch"
import { send, useApi } from "@/lib/api"
import { ago, clock } from "@/lib/format"
import type { Device, Settings } from "@/lib/types"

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
