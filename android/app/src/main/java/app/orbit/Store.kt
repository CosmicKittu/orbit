package app.orbit

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import androidx.core.content.edit
import org.json.JSONArray
import org.json.JSONObject
import java.security.KeyStore
import java.time.Instant
import java.util.UUID
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** Everything the app remembers. It works from here when the laptop is away. */
class Store(context: Context) {
    private val prefs = context.getSharedPreferences("orbit", Context.MODE_PRIVATE)

    var watched: Set<String>
        get() = prefs.getStringSet("watched", emptySet())!!.toSet()
        set(v) = prefs.edit { putStringSet("watched", v) }

    /** Apps that are never counted, not even here. */
    var hidden: Set<String>
        get() = prefs.getStringSet("hidden", emptySet())!!.toSet()
        set(v) = prefs.edit { putStringSet("hidden", v) }

    var limitMinutes: Int
        get() = prefs.getInt("limit", 60)
        set(v) = prefs.edit { putInt("limit", v) }

    var watching: Boolean
        get() = prefs.getBoolean("watching", false)
        set(v) = prefs.edit { putBoolean("watching", v) }

    /** A focus that was started on the phone itself. */
    var quietUntil: Long
        get() = prefs.getLong("quiet_until", 0)
        set(v) = prefs.edit { putLong("quiet_until", v) }

    var addresses: List<String>
        get() = prefs.getString("addresses", "")!!.split("\n").filter { it.isNotEmpty() }
        set(v) = prefs.edit { putString("addresses", v.joinToString("\n")) }

    var fingerprint: String
        get() = prefs.getString("fingerprint", "")!!
        set(v) = prefs.edit { putString("fingerprint", v) }

    var token: String?
        get() = prefs.getString("token", null)?.let { runCatching { Vault.open(it) }.getOrNull() }
        set(v) = prefs.edit { if (v == null) remove("token") else putString("token", Vault.seal(v)) }

    val paired get() = prefs.contains("token")

    /** What the laptop said last, and when. */
    val context: JSONObject? get() = prefs.getString("context", null)?.let { JSONObject(it) }
    val contextAt: Long get() = prefs.getLong("context_at", 0)
    fun keepContext(json: JSONObject) = prefs.edit { putString("context", json.toString()).putLong("context_at", System.currentTimeMillis()) }

    val focus: Focus?
        get() = context?.optJSONObject("focus")?.let {
            val goal = it.optString("goal")
            Focus(goal.ifEmpty { it.optString("title") }, Instant.parse(it.getString("started_at")).toEpochMilli(), it.optInt("planned_minutes"))
        }

    fun focusing(now: Long) = now < quietUntil || focus?.active(now, contextAt) == true

    val nextTitle: String? get() = context?.optJSONObject("action")?.optString("title")?.ifEmpty { null }
    val smallStep: String? get() = context?.optJSONObject("action")?.optString("small_step")?.ifEmpty { null }

    // Things waiting for the laptop.
    @Synchronized fun waiting(name: String): JSONArray = JSONArray(prefs.getString("queue_$name", "[]"))

    @Synchronized private fun push(name: String, item: JSONObject) = prefs.edit(commit = true) { putString("queue_$name", waiting(name).put(item).toString()) }

    /** Removes what was delivered, and keeps anything that was added meanwhile. */
    @Synchronized fun delivered(name: String, count: Int) {
        val all = waiting(name)
        val rest = JSONArray()
        for (i in count until all.length()) rest.put(all.get(i))
        prefs.edit(commit = true) { putString("queue_$name", rest.toString()) }
    }

    fun addThought(text: String) = push("captures", JSONObject().put("id", UUID.randomUUID().toString()).put("body", text).put("at", Instant.now().toString()))

    fun addPause(app: String, wentBack: Boolean) {
        push("events", JSONObject().put("kind", "phone_pause").put("id", "pause|${UUID.randomUUID()}").put("at", Instant.now().toString())
            .put("title", app).put("choice", if (wentBack) "back" else "open").put("marked", true))
        val today = java.time.LocalDate.now().toString()
        val before = if (prefs.getString("pause_day", "") == today) backToday else 0
        prefs.edit { putString("pause_day", today).putInt("back_today", before + if (wentBack) 1 else 0) }
    }

    val backToday: Int get() = if (prefs.getString("pause_day", "") == java.time.LocalDate.now().toString()) prefs.getInt("back_today", 0) else 0

    fun forgetLaptop() = prefs.edit { remove("token").remove("addresses").remove("fingerprint").remove("context").remove("context_at") }
}

/** Encrypts the token with a key that never leaves the phone's Keystore. */
object Vault {
    private const val NAME = "orbit-token"
    private const val MODE = "AES/GCM/NoPadding"

    private fun key(): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (store.getKey(NAME, null) as? SecretKey)?.let { return it }
        val spec = KeyGenParameterSpec.Builder(NAME, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build()
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").apply { init(spec) }.generateKey()
    }

    fun seal(text: String): String {
        val c = Cipher.getInstance(MODE).apply { init(Cipher.ENCRYPT_MODE, key()) }
        return Base64.encodeToString(c.iv + c.doFinal(text.toByteArray()), Base64.NO_WRAP)
    }

    fun open(sealed: String): String {
        val raw = Base64.decode(sealed, Base64.NO_WRAP)
        val c = Cipher.getInstance(MODE).apply { init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, raw, 0, 12)) }
        return String(c.doFinal(raw, 12, raw.size - 12))
    }
}
