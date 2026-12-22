package app.orbit

import android.content.Intent
import android.net.Uri
import android.os.ParcelFileDescriptor
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.uiautomator.By
import androidx.test.uiautomator.UiDevice
import androidx.test.uiautomator.Until
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.io.IOException

/**
 * Runs on an emulator against a real Orbit daemon on the machine around it.
 * android/try.sh starts both, and passes the pairing link in.
 */
@RunWith(AndroidJUnit4::class)
class OnPhoneTest {
    private val tools = InstrumentationRegistry.getInstrumentation()
    private val app = tools.targetContext
    private val device = UiDevice.getInstance(tools)
    // Not Settings: Android hides everything that is drawn over it.
    private val watched = listOf("com.android.deskclock", "com.google.android.deskclock", "com.android.gallery3d", "com.android.calendar").first { app.packageManager.getLaunchIntentForPackage(it) != null }

    private fun shell(command: String) = ParcelFileDescriptor.AutoCloseInputStream(tools.uiAutomation.executeShellCommand(command)).use { it.readBytes().decodeToString() }
    private fun picture(name: String) = device.takeScreenshot(File(app.filesDir, "$name.png"))
    private fun see(text: String, seconds: Long = 15) = assertNotNull("not on screen: $text", device.wait(Until.findObject(By.textContains(text)), seconds * 1000))
    private fun openWatched() = app.startActivity(app.packageManager.getLaunchIntentForPackage(watched)!!.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))

    @Test fun wholeWay() {
        val phone = Phone(app)
        val link = parsePairLink(Uri.decode(InstrumentationRegistry.getArguments().getString("link")!!))!!
        app.startActivity(Intent(app, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        see("Let Orbit see which app is open")
        picture("1-start")

        // Another certificate is refused before anything is said.
        val other = link.copy(fingerprint = "00".repeat(32))
        assertTrue(runCatching { runBlocking { phone.pair(other) } }.exceptionOrNull() is IOException)
        assertFalse(phone.store.paired)

        phone.store.addThought("Written before pairing")
        runBlocking { phone.pair(link) }
        assertEquals("Write the lab report", phone.store.focus?.title)
        assertEquals(0, phone.store.waiting("captures").length())
        val kept = File(app.applicationInfo.dataDir, "shared_prefs/orbit.xml").readText()
        assertFalse("the token is encrypted", kept.contains(phone.store.token!!))

        shell("appops set app.orbit android:get_usage_stats allow")
        shell("appops set app.orbit SYSTEM_ALERT_WINDOW allow")
        shell("pm grant app.orbit android.permission.POST_NOTIFICATIONS")
        phone.store.watched = setOf(watched)
        phone.store.watching = true
        device.pressHome()
        app.startActivity(Intent(app, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        see("Write the lab report")
        see("Today on this phone")
        picture("2-today")

        openWatched()
        see("You were working on: Write the lab report")
        picture("3-pause")
        assertFalse(device.findObject(By.textContains("anyway")).isEnabled)
        device.findObject(By.text("Go back")).click()
        assertTrue("home again", device.wait(Until.gone(By.textContains("You were working on")), 5000))
        assertTrue(device.wait(Until.gone(By.pkg(watched)), 5000))

        Thread.sleep(2500) // the watcher has to see the home screen in between
        openWatched()
        val open = device.wait(Until.findObject(By.textContains("anyway").enabled(true)), 25_000)
        assertNotNull("can be opened after the countdown", open)
        open.click()
        assertTrue(device.wait(Until.gone(By.textContains("You were working on")), 5000))
        Thread.sleep(4000)
        assertNotNull("the app stays open", device.findObject(By.pkg(watched)))
        assertNull("it doesn't ask again at once", device.findObject(By.textContains("You were working on")))

        phone.store.addThought("Written on the phone")
        assertNull(runBlocking { phone.sync() })
        assertEquals(1, phone.store.backToday)
        assertEquals(0, phone.store.waiting("events").length())
    }
}
