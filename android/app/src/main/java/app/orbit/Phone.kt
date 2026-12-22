package app.orbit

import android.app.AppOpsManager
import android.app.usage.UsageEvents
import android.app.usage.UsageStatsManager
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.Process
import android.provider.Settings
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.NetworkType
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.time.Instant
import java.time.LocalDate
import java.time.LocalDateTime
import java.time.ZoneId
import java.util.concurrent.TimeUnit

/** A day begins at four, as it does on the laptop. */
fun today(): LocalDate = LocalDateTime.now().minusHours(4).toLocalDate()

/** Reads the phone's own usage log, and brings it to the laptop. */
class Phone(private val context: Context) {
    val store = Store(context)
    private val usage = context.getSystemService(UsageStatsManager::class.java)

    val mayReadUsage: Boolean
        get() {
            val ops = context.getSystemService(AppOpsManager::class.java)
            @Suppress("DEPRECATION") // its replacement needs Android 10
            return ops.checkOpNoThrow(AppOpsManager.OPSTR_GET_USAGE_STATS, Process.myUid(), context.packageName) == AppOpsManager.MODE_ALLOWED
        }
    val mayShowOverApps get() = Settings.canDrawOverlays(context)

    private val homes: Set<String> by lazy {
        context.packageManager.queryIntentActivities(Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME), 0).map { it.activityInfo.packageName }.toSet()
    }

    fun events(from: Long, to: Long): List<UsageEvent> {
        val log = usage.queryEvents(from, to) ?: return emptyList() // null before the first unlock
        val out = ArrayList<UsageEvent>()
        val e = UsageEvents.Event()
        while (log.getNextEvent(e)) out += UsageEvent(e.eventType, e.packageName.orEmpty(), e.timeStamp)
        return out
    }

    fun day(date: LocalDate, now: Long = System.currentTimeMillis()): DayUse {
        val from = date.atTime(4, 0).atZone(ZoneId.systemDefault()).toInstant().toEpochMilli()
        val to = minOf(now, date.plusDays(1).atTime(4, 0).atZone(ZoneId.systemDefault()).toInstant().toEpochMilli())
        // Look back a little, for an app that was already open when the day began.
        return addUp(events(from - 3 * 60 * MINUTE, to), from, to, homes + context.packageName + "com.android.systemui" + store.hidden)
    }

    fun watchedMinutes(use: DayUse) = use.apps.filter { it.app in store.watched }.sumOf { it.seconds } / 60

    fun label(app: String): String = runCatching { context.packageManager.run { getApplicationLabel(getApplicationInfo(app, 0)).toString() } }.getOrDefault(app)

    fun apps(): List<Pair<String, String>> =
        context.packageManager.queryIntentActivities(Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER), 0)
            .map { it.activityInfo.packageName }.distinct().filter { it != context.packageName }.map { it to label(it) }.sortedBy { it.second.lowercase() }

    private fun usageEvents(date: LocalDate): List<JSONObject> {
        val use = day(date)
        val out = use.apps.filter { it.seconds >= 60 }.map {
            JSONObject().put("kind", "phone_used").put("id", "$date|${it.app}".take(200)).put("at", Instant.ofEpochMilli(it.firstAt).toString()).put("title", label(it.app))
                .put("seconds", it.seconds).put("count", it.launches).put("marked", it.app in store.watched)
        }.toMutableList()
        if (use.pickups > 0) {
            val noon = date.atTime(12, 0).atZone(ZoneId.systemDefault()).toInstant()
            out += JSONObject().put("kind", "phone_pickups").put("id", "$date|pickups").put("at", minOf(noon, Instant.now()).toString()).put("title", "Pickups").put("count", use.pickups)
        }
        return out
    }

    /** Pairs with the laptop in the scanned link. The code works once. */
    suspend fun pair(link: PairLink) = withContext(Dispatchers.IO) {
        val token = Laptop(link.addresses, link.fingerprint, null).pair(link.code, listOf(Build.MANUFACTURER.replaceFirstChar { it.uppercase() }, Build.MODEL).joinToString(" "))
        store.addresses = link.addresses
        store.fingerprint = link.fingerprint
        store.token = token
        sync()
    }

    /** Returns null when all went well, or what to tell the user. */
    suspend fun sync(): String? = turn.withLock {
        withContext(Dispatchers.IO) {
            val token = store.token ?: return@withContext "Not connected to a laptop."
            val pauses = store.waiting("events")
            val thoughts = store.waiting("captures")
            val events = JSONArray()
            for (i in 0 until pauses.length()) events.put(pauses.get(i))
            // Android keeps a few days, so a day without the laptop loses nothing.
            if (mayReadUsage) for (back in 0L..4L) usageEvents(today().minusDays(back)).forEach { events.put(it) }
            try {
                store.keepContext(Laptop(store.addresses, store.fingerprint, token).sync(events, thoughts))
                store.delivered("events", pauses.length())
                store.delivered("captures", thoughts.length())
                null
            } catch (e: Refused) {
                if (e.status == 401) store.forgetLaptop()
                e.message
            } catch (_: IOException) {
                "Your laptop isn't reachable. Everything is kept here until it is."
            }
        }
    }

    suspend fun leave() = withContext(Dispatchers.IO) {
        store.token?.let { runCatching { Laptop(store.addresses, store.fingerprint, it).leave() } }
        store.forgetLaptop()
    }

    companion object {
        private val turn = Mutex()

        fun schedule(context: Context) {
            val work = PeriodicWorkRequestBuilder<SyncWorker>(30, TimeUnit.MINUTES)
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.UNMETERED).setRequiresBatteryNotLow(true).build()).build()
            WorkManager.getInstance(context).enqueueUniquePeriodicWork("sync", ExistingPeriodicWorkPolicy.KEEP, work)
        }
    }
}

class SyncWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        Phone(applicationContext).sync()
        return Result.success() // the next turn tries again anyway
    }
}
