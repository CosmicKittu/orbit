package app.orbit

import app.orbit.UsageEvent.Companion.LOCKED
import app.orbit.UsageEvent.Companion.PAUSED
import app.orbit.UsageEvent.Companion.RESUMED
import app.orbit.UsageEvent.Companion.SCREEN_OFF
import app.orbit.UsageEvent.Companion.SCREEN_ON
import app.orbit.UsageEvent.Companion.UNLOCKED
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class RulesTest {
    private fun e(kind: Int, app: String, minute: Double) = UsageEvent(kind, app, (minute * MINUTE).toLong())

    @Test fun `a day adds up`() {
        val day = addUp(
            listOf(
                e(RESUMED, "video", -10.0), // open since before midnight
                e(PAUSED, "video", 5.0),
                e(SCREEN_OFF, "", 5.0),
                e(SCREEN_ON, "", 59.0), e(UNLOCKED, "", 60.0),
                e(RESUMED, "home", 60.0), e(PAUSED, "home", 61.0),
                e(RESUMED, "chat", 61.0), e(PAUSED, "chat", 62.0), e(RESUMED, "chat", 62.0), // another screen of the same app
                e(LOCKED, "", 64.0), // no "paused" before the lock
                e(SCREEN_ON, "", 70.0), e(SCREEN_OFF, "", 71.0), // only a notification lit the screen
                e(UNLOCKED, "", 100.0), e(RESUMED, "video", 100.0), // still open at the end
            ),
            0, 110 * MINUTE, setOf("home"),
        )
        assertEquals(listOf(AppUse("video", 900, 1, 0), AppUse("chat", 180, 1, 61 * MINUTE)), day.apps)
        assertEquals(2, day.pickups)
    }

    @Test fun `without a lock the screen counts`() = assertEquals(1, addUp(listOf(e(SCREEN_ON, "", 1.0)), 0, 5 * MINUTE, emptySet()).pickups)

    @Test fun `the app in front is followed`() {
        val f = Front()
        f.take(listOf(e(RESUMED, "a", 1.0)))
        f.take(emptyList())
        assertEquals("a", f.app)
        f.take(listOf(e(PAUSED, "a", 2.0), e(RESUMED, "b", 2.1), e(PAUSED, "a", 2.2)))
        assertEquals("b", f.app)
        f.take(listOf(e(SCREEN_OFF, "", 3.0)))
        assertNull(f.app)
    }

    @Test fun `it asks only in focus or after the limit`() {
        val watched = setOf("video")
        fun ask(app: String = "video", focus: Boolean = false, used: Long = 0, limit: Int = 60, allowed: Long = 0) = shouldPause(app, watched, focus, used, limit, allowed, 1000)
        assertNull(ask())
        assertNull(ask(app = "maps", focus = true, used = 999))
        assertEquals(Why.FOCUS, ask(focus = true))
        assertEquals(Why.LIMIT, ask(used = 60))
        assertNull(ask(used = 999, limit = 0))
        assertNull("chosen to open", ask(focus = true, allowed = 2000))
        assertEquals("asks again later", Why.FOCUS, ask(focus = true, allowed = 1000))
    }

    @Test fun `focus ends by itself when the laptop is gone`() {
        val f = Focus("x", 0, 25)
        assertTrue(f.active(24 * MINUTE, 0))
        assertFalse(f.active(26 * MINUTE, 0))
        assertTrue("the laptop just said it goes on", f.active(26 * MINUTE, 25 * MINUTE))
    }

    @Test fun `only a whole link is taken`() {
        val f = "ab".repeat(32)
        val link = parsePairLink("orbit://pair?c=ABCD2345&f=$f&h=https%3A%2F%2Flaptop.local%3A4748&u=https%3A%2F%2F192.168.1.5%3A4748")
        assertEquals(PairLink(listOf("https://192.168.1.5:4748", "https://laptop.local:4748"), "ABCD2345", f), link)
        assertNull(parsePairLink("https://example.com"))
        assertNull(parsePairLink("orbit://pair?c=A&f=$f&u=http%3A%2F%2F192.168.1.5"))
        assertNull(parsePairLink("orbit://pair?c=A&f=12&u=https%3A%2F%2F192.168.1.5"))
    }

    @Test fun `time reads well`() = assertEquals(listOf("5 min", "1 h", "1 h 5 min"), listOf(5L, 60L, 65L).map(::minutesText))
}
