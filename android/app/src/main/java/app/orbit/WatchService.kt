package app.orbit

import android.app.Application
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private const val QUIET = "watch"
private const val PAUSE = "pause"

class OrbitApp : Application() {
    override fun onCreate() {
        super.onCreate()
        val m = getSystemService(NotificationManager::class.java)
        m.createNotificationChannel(NotificationChannel(QUIET, "Watching for chosen apps", NotificationManager.IMPORTANCE_MIN))
        m.createNotificationChannel(NotificationChannel(PAUSE, "A pause before chosen apps", NotificationManager.IMPORTANCE_HIGH))
    }
}

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action == Intent.ACTION_BOOT_COMPLETED) WatchService.update(context)
    }
}

/**
 * Notices when a chosen app comes to the front. It looks only while the
 * screen is on, and stops completely while it is off.
 */
class WatchService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private var loop: Job? = null
    private lateinit var phone: Phone
    private lateinit var pause: PauseScreen
    private val allowed = HashMap<String, Long>()

    private val screen = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            if (intent.action == Intent.ACTION_SCREEN_ON) begin() else { loop?.cancel(); pause.hide() }
        }
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        phone = Phone(this)
        pause = PauseScreen(this)
        registerReceiver(screen, IntentFilter(Intent.ACTION_SCREEN_ON).apply { addAction(Intent.ACTION_SCREEN_OFF) })
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val note = NotificationCompat.Builder(this, QUIET).setSmallIcon(R.drawable.ic_note).setContentTitle("Orbit is watching for the apps you chose")
            .setContentIntent(PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)).setOngoing(true).build()
        ServiceCompat.startForeground(this, 1, note, if (Build.VERSION.SDK_INT >= 34) ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE else 0)
        if (getSystemService(PowerManager::class.java).isInteractive) begin()
        return START_STICKY
    }

    override fun onDestroy() {
        unregisterReceiver(screen)
        pause.hide()
        scope.cancel()
        super.onDestroy()
    }

    private fun begin() {
        if (loop?.isActive == true) return
        loop = scope.launch {
            val front = Front()
            var seen = System.currentTimeMillis() - 60 * MINUTE
            var before: String? = null
            var contextAt = 0L
            while (isActive) {
                val now = System.currentTimeMillis()
                if (now - contextAt > MINUTE && onWifi()) { // learn about a focus session that began on the laptop
                    contextAt = now
                    if (phone.store.paired) scope.launch { phone.sync() }
                }
                val from = seen - 5000 // Android may write an event down a little late; reading one twice changes nothing
                front.take(withContext(Dispatchers.Default) { runCatching { phone.events(from, now) }.getOrDefault(emptyList()) })
                seen = now
                val app = front.app
                if (app != null && app != packageName) {
                    if (app != before) check(app, now) else if (allowed[app]?.let { now in it..(it + 5000) } == true) check(app, now)
                    before = app
                } else if (app == null) before = null
                delay(1500)
            }
        }
    }

    private suspend fun check(app: String, now: Long) {
        val store = phone.store
        if (app !in store.watched) return pause.hide()
        val used = withContext(Dispatchers.Default) { phone.watchedMinutes(phone.day(today(), now)) }
        val why = shouldPause(app, store.watched, store.focusing(now), used, store.limitMinutes, allowed[app] ?: 0, now) ?: return
        val name = phone.label(app)
        val task = store.focus?.takeIf { it.active(now, store.contextAt) }?.title
        val head = when {
            why == Why.LIMIT -> "You have spent ${minutesText(used)} in the apps you chose today."
            task != null -> "You were working on: $task"
            else -> "You wanted a quiet phone for now."
        }
        val answer = { back: Boolean ->
            store.addPause(name, back)
            if (back) startActivity(home()) else allowed[app] = System.currentTimeMillis() + ALLOWED_FOR
        }
        if (phone.mayShowOverApps) pause.show(head, if (task == null) store.nextTitle?.let { "Next could be: $it" } else null, name, answer) else remind(head, name)
    }

    /** Without permission to show over other apps, a notification has to do. */
    private fun remind(head: String, name: String) {
        val back = PendingIntent.getActivity(this, 1, home(), PendingIntent.FLAG_IMMUTABLE)
        val note = NotificationCompat.Builder(this, PAUSE).setSmallIcon(R.drawable.ic_note).setContentTitle(head).setContentText("You opened $name.")
            .setPriority(NotificationCompat.PRIORITY_HIGH).setContentIntent(back).addAction(0, "Go back", back).setAutoCancel(true).setTimeoutAfter(30_000).build()
        runCatching { getSystemService(NotificationManager::class.java).notify(2, note) }
    }

    private fun onWifi(): Boolean {
        val c = getSystemService(ConnectivityManager::class.java)
        return c.getNetworkCapabilities(c.activeNetwork)?.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) == true
    }

    companion object {
        fun home(): Intent = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)

        /** Starts or stops to match what the user wants. */
        fun update(context: Context) {
            val phone = Phone(context)
            val intent = Intent(context, WatchService::class.java)
            if (phone.store.watching && phone.store.watched.isNotEmpty() && phone.mayReadUsage) ContextCompat.startForegroundService(context, intent) else context.stopService(intent)
        }
    }
}
