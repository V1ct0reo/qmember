package io.github.v1ct0reo.qmember.upload

import java.net.URI

/**
 * The plain-HTTP rule of ADR 0023 §7, the same as src/api/url.ts `isPrivateHost`: the device
 * token goes over `http://` only to a private host. The app checks the address before it
 * gets here; the module checks again, so a bug in JS can't send the token in clear text to
 * the internet.
 */
object Origins {
  val PRIVATE_NAME_SUFFIXES = listOf(".local", ".lan", ".home.arpa", ".internal", ".netbird.cloud")

  /** True for an `https://` origin, or an `http://` origin whose host is private. */
  fun allowed(origin: String): Boolean {
    val uri = try {
      URI(origin)
    } catch (_: Exception) {
      return false
    }
    val host = uri.host ?: return false
    return when (uri.scheme?.lowercase()) {
      "https" -> true
      "http" -> isPrivateHost(host)
      else -> false
    }
  }

  /** `host` as java.net.URI gives it: IPv6 in brackets. */
  fun isPrivateHost(host: String): Boolean {
    val h = host.lowercase().trimEnd('.')
    if (h == "localhost" || h.endsWith(".localhost")) return true
    if (h.startsWith("[") && h.endsWith("]")) {
      val v6 = h.substring(1, h.length - 1)
      if (v6 == "::1" || v6 == "0:0:0:0:0:0:0:1") return true
      return Regex("^f[cd][0-9a-f]{2}:").containsMatchIn(v6)
    }
    val v4 = Regex("^(\\d{1,3})\\.(\\d{1,3})\\.(\\d{1,3})\\.(\\d{1,3})$").find(h)
    if (v4 != null) {
      val parts = v4.groupValues.drop(1).map { it.toInt() }
      if (parts.any { it > 255 }) return false
      val (a, b) = parts
      return a == 127 || a == 10 || (a == 172 && b in 16..31) || (a == 192 && b == 168) || (a == 100 && b in 64..127)
    }
    if (Regex("^[0-9.]+$").matches(h)) return false
    return PRIVATE_NAME_SUFFIXES.any { h.endsWith(it) && h.length > it.length }
  }
}
