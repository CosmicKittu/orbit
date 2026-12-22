package app.orbit

import android.Manifest
import android.annotation.SuppressLint
import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import androidx.lifecycle.compose.LifecycleResumeEffect
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.IOException
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter

private val colors = darkColorScheme(
    primary = Color(0xFFA9D3BD), onPrimary = Color(0xFF10201A), background = Color(0xFF0F1615), surface = Color(0xFF0F1615), onBackground = Color(0xFFE6ECEA), onSurface = Color(0xFFE6ECEA),
    onSurfaceVariant = Color(0xFF9FB0AB), surfaceVariant = Color(0xFF182221), outline = Color(0xFF50605C), surfaceContainerHighest = Color(0xFF2A3735), error = Color(0xFFE0B36A),
)

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        Phone.schedule(this)
        val phone = Phone(this)
        setContent {
            MaterialTheme(colorScheme = colors) {
                Surface(Modifier.fillMaxSize()) {
                    var choosing by rememberSaveable { mutableStateOf(false) }
                    if (choosing) Apps(phone) { choosing = false; WatchService.update(this) } else Today(phone) { choosing = true }
                }
            }
        }
    }
}

@Composable
private fun Soft(text: String, modifier: Modifier = Modifier) = Text(text, modifier, color = MaterialTheme.colorScheme.onSurfaceVariant, style = MaterialTheme.typography.bodyMedium)

@Composable
private fun Heading(text: String) = Text(text, Modifier.padding(top = 20.dp), style = MaterialTheme.typography.titleMedium)

private fun clock(at: Long) = Instant.ofEpochMilli(at).atZone(ZoneId.systemDefault()).format(DateTimeFormatter.ofPattern("H:mm"))

@SuppressLint("InlinedApi") // asked only where the permission exists
@Composable
private fun Today(phone: Phone, choose: () -> Unit) {
    val store = phone.store
    val scope = rememberCoroutineScope()
    val context = androidx.compose.ui.platform.LocalContext.current
    var version by remember { mutableIntStateOf(0) } // read again after anything changes
    var problem by remember { mutableStateOf<String?>(null) }
    var thought by rememberSaveable { mutableStateOf("") }
    var saved by remember { mutableStateOf(false) }

    LifecycleResumeEffect(Unit) {
        version++
        WatchService.update(context)
        if (store.paired) scope.launch { problem = phone.sync(); version++ }
        onPauseOrDispose {}
    }
    val use by produceState<DayUse?>(null, version) { value = if (phone.mayReadUsage) withContext(Dispatchers.Default) { phone.day(LocalDate.now()) } else null }
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { version++ }
    val scan = rememberLauncherForActivityResult(ScanContract()) { result ->
        val raw = result.contents ?: return@rememberLauncherForActivityResult
        val link = parsePairLink(raw)
        if (link == null) problem = "That isn't a code from Orbit."
        else scope.launch {
            problem = try { phone.pair(link); null } catch (e: Refused) { e.message } catch (_: IOException) { "Your laptop didn't answer. Check that both are on the same Wi-Fi, and that its firewall lets Orbit through." }
            version++
        }
    }

    // Reading the version here makes the values below fresh.
    val now = remember(version) { System.currentTimeMillis() }
    val focusing = remember(version) { store.focusing(now) }
    LazyColumn(Modifier.fillMaxSize().safeDrawingPadding().imePadding().padding(horizontal = 22.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item(key = "now$version") {
            Column(Modifier.padding(top = 22.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                val focus = store.focus?.takeIf { it.active(now, store.contextAt) }
                Soft(if (focus != null) "You are focusing on" else if (store.nextTitle != null) "Do this next" else "Orbit")
                Text(focus?.title ?: store.nextTitle ?: "Keep a thought, or connect your laptop.", style = MaterialTheme.typography.headlineSmall)
                if (focus == null) store.smallStep?.let { Text("Start with: $it") }
                if (now < store.quietUntil) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text("Quiet until ${clock(store.quietUntil)}.", Modifier.weight(1f))
                        TextButton({ store.quietUntil = 0; version++ }) { Text("End") }
                    }
                } else if (!focusing && store.watched.isNotEmpty() && store.watching) {
                    Button({ store.quietUntil = System.currentTimeMillis() + 25 * MINUTE; version++ }) { Text("Quiet phone for 25 minutes") }
                }
            }
        }
        item(key = "thought") {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                OutlinedTextField(thought, { thought = it; saved = false }, Modifier.fillMaxWidth().padding(top = 12.dp), label = { Text("A thought to keep") }, placeholder = { Text("Messy is fine.") }, minLines = 2)
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Button({ store.addThought(thought.trim()); thought = ""; saved = true; scope.launch { if (store.paired) problem = phone.sync(); version++ } }, enabled = thought.isNotBlank()) { Text("Save") }
                    if (saved) Soft("Saved. You can let go of it now.")
                }
            }
        }
        problem?.let { item(key = "problem") { Text(it, color = MaterialTheme.colorScheme.error) } }

        if (!phone.mayReadUsage) item(key = "usage") {
            Step("Let Orbit see which app is open", "Needed for the pause and for the numbers. Orbit reads app names and times, never what is on the screen.", "Open settings") {
                context.startActivity(Intent(Settings.ACTION_USAGE_ACCESS_SETTINGS))
            }
        } else {
            item(key = "apps$version") {
                Column {
                    Heading("A pause before some apps")
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Soft(if (store.watched.isEmpty()) "Choose the apps that pull you in. In a focus session, or after your daily limit, Orbit asks first. You can always open them." else "${store.watched.size} chosen. In a focus session, or after ${minutesText(store.limitMinutes.toLong())} a day.", Modifier.weight(1f))
                        if (store.watched.isNotEmpty()) Switch(store.watching, { store.watching = it; WatchService.update(context); version++ }, Modifier.padding(start = 12.dp).semantics { contentDescription = "Pause before the chosen apps" })
                    }
                    TextButton(choose) { Text("Choose apps") }
                }
            }
            if (store.watched.isNotEmpty() && !phone.mayShowOverApps) item(key = "over") {
                Step("Let the pause show over other apps", "Without this, Orbit can only send a notification.", "Open settings") {
                    context.startActivity(Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION, "package:${context.packageName}".toUri()))
                }
            }
            if (Build.VERSION.SDK_INT >= 33 && store.watched.isNotEmpty() && context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != android.content.pm.PackageManager.PERMISSION_GRANTED) item(key = "notes") {
                Step("Let Orbit send notifications", "Used when the pause can't be shown.", "Allow") { ask.launch(Manifest.permission.POST_NOTIFICATIONS) }
            }
        }
        use?.let { day ->
            item(key = "numbers") {
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Heading("Today on this phone")
                    Text("${minutesText(day.seconds / 60)} in apps, ${day.pickups} pickups, ${day.apps.sumOf { it.launches }} app openings.")
                    if (store.watched.isNotEmpty()) Text("${minutesText(phone.watchedMinutes(day))} in the apps you chose.")
                    if (store.backToday > 0) Text("You went back after a pause ${if (store.backToday == 1) "once" else "${store.backToday} times"}.")
                }
            }
            items(day.apps.filter { it.seconds >= 60 }.take(6), key = { "use" + it.app }) {
                Row { Soft(phone.label(it.app), Modifier.weight(1f)); Soft(minutesText(it.seconds / 60)) }
            }
        }
        item(key = "laptop$version") {
            Column(Modifier.padding(bottom = 28.dp)) {
                Heading("Laptop")
                if (store.paired) {
                    Soft(if (store.contextAt > 0) "Last in touch at ${clock(store.contextAt)}." else "Connected.")
                    Row {
                        TextButton({ scope.launch { problem = phone.sync(); version++ } }) { Text("Sync now") }
                        TextButton({ scope.launch { phone.leave(); version++ } }) { Text("Disconnect") }
                    }
                } else {
                    Soft("In Orbit on your laptop, open Integrations, turn on the phone switch, and choose “Connect a phone”.")
                    Button({ scan.launch(ScanOptions().setDesiredBarcodeFormats(ScanOptions.QR_CODE).setBeepEnabled(false).setOrientationLocked(false).setPrompt("Scan the code on your laptop")) }, Modifier.padding(top = 8.dp)) { Text("Scan the code") }
                }
            }
        }
    }
}

@Composable
private fun Step(title: String, why: String, action: String, go: () -> Unit) = Column {
    Heading(title)
    Soft(why)
    Button(go, Modifier.padding(top = 8.dp)) { Text(action) }
}

@Composable
private fun Apps(phone: Phone, done: () -> Unit) {
    val store = phone.store
    var watched by remember { mutableStateOf(store.watched) }
    var hidden by remember { mutableStateOf(store.hidden) }
    var limit by remember { mutableIntStateOf(store.limitMinutes) }
    val apps by produceState(emptyList<Pair<String, String>>()) { value = withContext(Dispatchers.Default) { phone.apps() } }
    androidx.activity.compose.BackHandler(onBack = done)
    LaunchedEffect(watched) { if (watched.isNotEmpty() && store.watched.isEmpty()) store.watching = true; store.watched = watched }
    LazyColumn(Modifier.fillMaxSize().safeDrawingPadding().padding(horizontal = 22.dp)) {
        item {
            Row(Modifier.padding(vertical = 14.dp), verticalAlignment = Alignment.CenterVertically) {
                Text("Pause before these", Modifier.weight(1f), style = MaterialTheme.typography.headlineSmall)
                Button(done) { Text("Done") }
            }
            Row(Modifier.padding(bottom = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(if (limit == 0) "Only during focus" else "During focus, and after ${minutesText(limit.toLong())} a day", Modifier.weight(1f))
                TextButton({ limit = (limit - 15).coerceAtLeast(0); store.limitMinutes = limit }) { Text("Less") }
                TextButton({ limit = (limit + 15).coerceAtMost(600); store.limitMinutes = limit }) { Text("More") }
            }
        }
        items(apps, key = { it.first }) { (id, name) ->
            Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(name)
                    if (id in hidden) Soft("Never recorded")
                }
                if (id !in watched) TextButton({ hidden = if (id in hidden) hidden - id else hidden + id; store.hidden = hidden }) { Text(if (id in hidden) "Record" else "Don't record") }
                Switch(id in watched, { on -> watched = if (on) watched + id else watched - id; if (on) { hidden = hidden - id; store.hidden = hidden } }, Modifier.semantics { contentDescription = "Pause before $name" })
            }
        }
    }
}
