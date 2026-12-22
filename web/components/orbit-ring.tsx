/**
 * A ring with one arc per milestone. Reached milestones are lit. Without
 * milestones it is a plain faint circle, because there is nothing to measure.
 */
export function OrbitRing({ done, total, size = 44, label }: { done: number; total: number; size?: number; label?: string }) {
  const stroke = Math.max(3, size / 13)
  const r = (size - stroke) / 2
  const c = 2 * Math.PI * r
  const gap = total > 1 ? Math.min(stroke * 1.9, (c / total) * 0.4) : 0
  const arc = total > 0 ? c / total - gap : c
  return (
    <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} role="img" aria-label={label ?? describe(done, total)} className="shrink-0">
      <g transform={`rotate(-90 ${size / 2} ${size / 2})`} fill="none" strokeWidth={stroke} strokeLinecap={total > 1 ? "round" : "butt"}>
        {total === 0 ? (
          <circle cx={size / 2} cy={size / 2} r={r} className="stroke-border" strokeDasharray="2 5" />
        ) : (
          Array.from({ length: total }, (_, i) => (
            <circle
              key={i}
              cx={size / 2}
              cy={size / 2}
              r={r}
              className={i < done ? "stroke-primary" : "stroke-input"}
              strokeDasharray={`${arc} ${c - arc}`}
              strokeDashoffset={-(i * (arc + gap) + gap / 2)}
            />
          ))
        )}
      </g>
    </svg>
  )
}

export function describe(done: number, total: number) {
  return total === 0 ? "Progress not estimated" : `${done} of ${total} milestones reached`
}
