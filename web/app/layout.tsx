import type { Metadata, Viewport } from "next"
import "@fontsource-variable/instrument-sans/wght.css"
import "@fontsource/ibm-plex-mono/400.css"
import "./globals.css"
import { Shell } from "@/components/shell"

export const metadata: Metadata = {
  title: { default: "Orbit", template: "%s · Orbit" },
  description: "Remembers what you were doing and suggests one thing to do next.",
  manifest: "/manifest.webmanifest",
}

export const viewport: Viewport = { themeColor: "#111719", width: "device-width", initialScale: 1 }

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" className="dark">
      <body>
        <Shell>{children}</Shell>
      </body>
    </html>
  )
}
