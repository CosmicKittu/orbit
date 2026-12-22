import Link from "next/link"

export default function NotFound() {
  return (
    <div className="mx-auto max-w-2xl px-5 pt-16 sm:px-8">
      <h1 className="text-2xl font-medium">There&apos;s nothing at this address.</h1>
      <Link href="/" className="mt-3 inline-block underline underline-offset-4">Go home</Link>
    </div>
  )
}
