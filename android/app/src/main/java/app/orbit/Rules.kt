package app.orbit

// What the numbers mean and when to pause. Nothing here touches Android, so
// it is tested on its own.

/** One line of Android's usage log. The kinds have the values Android gives them. */
data class UsageEvent(val kind: Int, val app: String, val at: Long) {
    companion object {
        const val RESUMED = 1
        const val PAUSED = 2
        const val SCREEN_ON = 15
        const val SCREEN_OFF = 16
        const val LOCKED = 17
        const val UNLOCKED = 18
        const val SHUTDOWN = 26
    }
}

data class AppUse(val app: String, val seconds: Long, val launches: Int, val firstAt: Long)

data class DayUse(val apps: List<AppUse>, val pickups: Int) {
    val seconds get() = apps.sumOf { it.seconds }
}

/** Adds up a day from the usage log. Apps in [ignored], like the home screen, are left out. */
fun addUp(events: List<UsageEvent>, from: Long, to: Long, ignored: Set<String>): DayUse {
    class Sum(val firstAt: Long) { var millis = 0L; var launches = 0 }
    val sums = LinkedHashMap<String, Sum>()
    var open: String? = null // in front now
    var last: String? = null // in front before, to tell opening an app from moving inside it
    var since = 0L
    var unlocks = 0
    var lit = 0

    fun close(at: Long) {
        val app = open ?: return
        val start = maxOf(since, from)
        val end = minOf(at, to)
        if (end > start) sums.getOrPut(app) { Sum(start) }.millis += end - start
        open = null
    }
    for (e in events.sortedBy { it.at }) {
        if (e.at >= to) break
        when (e.kind) {
            UsageEvent.RESUMED -> {
                close(e.at)
                if (e.app != last && e.at >= from) sums.getOrPut(e.app) { Sum(e.at) }.launches++
                open = e.app
                last = e.app
                since = e.at
            }
            UsageEvent.PAUSED -> if (e.app == open) close(e.at)
            UsageEvent.SCREEN_OFF, UsageEvent.LOCKED, UsageEvent.SHUTDOWN -> { close(e.at); last = null }
            UsageEvent.SCREEN_ON -> if (e.at >= from) lit++
            UsageEvent.UNLOCKED -> if (e.at >= from) unlocks++
        }
    }
    close(to)
    val apps = sums.filterKeys { it !in ignored }.map { (app, s) -> AppUse(app, s.millis / 1000, s.launches, s.firstAt) }
    return DayUse(apps.sortedByDescending { it.seconds }, if (unlocks > 0) unlocks else lit) // a phone without a lock never unlocks
}

/** Which app is in front, fed with new events as they come. */
class Front {
    var app: String? = null
        private set

    fun take(events: List<UsageEvent>) {
        for (e in events.sortedBy { it.at }) when (e.kind) {
            UsageEvent.RESUMED -> app = e.app
            UsageEvent.PAUSED -> if (e.app == app) app = null
            UsageEvent.SCREEN_OFF, UsageEvent.LOCKED, UsageEvent.SHUTDOWN -> app = null
        }
    }
}

data class Focus(val title: String, val startedAt: Long, val plannedMinutes: Int) {
    /** Without word from the laptop, a session is over when its planned time is. */
    fun active(now: Long, freshAt: Long): Boolean = now < startedAt + plannedMinutes * MINUTE || now - freshAt < 3 * MINUTE
}

const val MINUTE = 60_000L
const val ALLOWED_FOR = 10 * MINUTE // after "Open anyway"

enum class Why { FOCUS, LIMIT }

/** Whether opening [app] should show the pause, and why. It never blocks. */
fun shouldPause(app: String, watched: Set<String>, focusing: Boolean, usedMinutes: Long, limitMinutes: Int, allowedUntil: Long, now: Long): Why? = when {
    app !in watched || now < allowedUntil -> null
    focusing -> Why.FOCUS
    limitMinutes > 0 && usedMinutes >= limitMinutes -> Why.LIMIT
    else -> null
}

fun minutesText(minutes: Long): String = when {
    minutes < 60 -> "$minutes min"
    minutes % 60 == 0L -> "${minutes / 60} h"
    else -> "${minutes / 60} h ${minutes % 60} min"
}

data class PairLink(val addresses: List<String>, val code: String, val fingerprint: String)

fun parsePairLink(raw: String): PairLink? {
    val query = raw.trim().removePrefix("orbit://pair?")
    if (query == raw.trim()) return null
    val parts = query.split("&").mapNotNull {
        val cut = it.indexOf('=')
        if (cut < 0) null else it.substring(0, cut) to java.net.URLDecoder.decode(it.substring(cut + 1), "UTF-8")
    }.toMap()
    val addresses = listOfNotNull(parts["u"], parts["h"]).filter { it.startsWith("https://") }
    val fingerprint = parts["f"].orEmpty()
    val code = parts["c"].orEmpty()
    if (addresses.isEmpty() || code.isEmpty() || !fingerprint.matches(Regex("[0-9a-f]{64}"))) return null
    return PairLink(addresses, code, fingerprint)
}
