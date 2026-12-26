package io.github.v1ct0reo.qmember.upload

import java.security.SecureRandom

/** ULIDs as the server accepts them (api.md §3.10 `id`): 48 bits of time, 80 random bits, Crockford base32. */
object Ulid {
  private const val ALPHABET = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
  private val random = SecureRandom()

  fun new(nowMs: Long = System.currentTimeMillis(), entropy: ByteArray = ByteArray(10).also { random.nextBytes(it) }): String {
    require(entropy.size == 10) { "80 random bits" }
    val out = CharArray(26)
    var time = nowMs
    for (i in 9 downTo 0) {
      out[i] = ALPHABET[(time and 31).toInt()]
      time = time shr 5
    }
    // Twice 40 bits, 8 symbols each.
    for (half in 0..1) {
      var bits = 0L
      for (i in 0..4) bits = (bits shl 8) or (entropy[half * 5 + i].toLong() and 0xff)
      for (i in 7 downTo 0) {
        out[10 + half * 8 + i] = ALPHABET[(bits and 31).toInt()]
        bits = bits shr 5
      }
    }
    return String(out)
  }
}
