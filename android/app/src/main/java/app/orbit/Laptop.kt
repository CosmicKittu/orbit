package app.orbit

import android.annotation.SuppressLint
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.net.URL
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLContext
import javax.net.ssl.X509TrustManager

class Refused(message: String, val status: Int) : IOException(message)

/**
 * Trusts exactly one certificate: the one whose fingerprint was in the code
 * the user scanned from their own screen. That is stricter than the usual
 * check, and is why the name in the certificate doesn't matter.
 */
@SuppressLint("CustomX509TrustManager")
class OnlyThisLaptop(private val fingerprint: String) : X509TrustManager {
    override fun checkServerTrusted(chain: Array<X509Certificate>, authType: String) {
        val seen = MessageDigest.getInstance("SHA-256").digest(chain.first().encoded)
        val want = fingerprint.chunked(2).map { it.toInt(16).toByte() }.toByteArray()
        if (!MessageDigest.isEqual(seen, want)) throw CertificateException("This isn't the laptop you paired with.")
    }

    override fun checkClientTrusted(chain: Array<X509Certificate>, authType: String): Unit = throw CertificateException()
    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}

/** Talks to Orbit on the laptop. Call it away from the main thread. */
class Laptop(private val addresses: List<String>, fingerprint: String, private val token: String?) {
    private val sockets = SSLContext.getInstance("TLS").apply { init(null, arrayOf(OnlyThisLaptop(fingerprint)), null) }.socketFactory

    fun pair(code: String, name: String): String = call("POST", "/pair", JSONObject().put("code", code).put("name", name)).getString("token")

    fun sync(events: JSONArray, captures: JSONArray): JSONObject = call("POST", "/sync", JSONObject().put("events", events).put("captures", captures))

    fun leave() { call("DELETE", "/device", null) }

    private fun call(method: String, path: String, body: JSONObject?): JSONObject {
        var problem: IOException = IOException("No address")
        for (address in addresses) {
            try {
                return callAt(address, method, path, body)
            } catch (e: Refused) {
                throw e // it answered, so another address won't help
            } catch (e: IOException) {
                problem = e
            }
        }
        throw problem
    }

    @SuppressLint("BadHostnameVerifier")
    private fun callAt(address: String, method: String, path: String, body: JSONObject?): JSONObject {
        val c = URL("$address/api/device/v1$path").openConnection() as HttpsURLConnection
        try {
            c.sslSocketFactory = sockets
            c.setHostnameVerifier { _, _ -> true } // the exact certificate is checked above
            c.requestMethod = method
            c.connectTimeout = 3000
            c.readTimeout = 8000
            c.instanceFollowRedirects = false
            token?.let { c.setRequestProperty("Authorization", "Bearer $it") }
            if (body != null) {
                c.doOutput = true
                c.setRequestProperty("Content-Type", "application/json")
                c.outputStream.use { it.write(body.toString().toByteArray()) }
            }
            val status = c.responseCode
            val text = (if (status < 400) c.inputStream else c.errorStream)?.bufferedReader()?.use { it.readText() }.orEmpty()
            val json = runCatching { JSONObject(text) }.getOrDefault(JSONObject())
            if (status >= 400) throw Refused(json.optJSONObject("error")?.optString("message") ?: "Orbit didn't accept that.", status)
            return json
        } finally {
            c.disconnect()
        }
    }
}
