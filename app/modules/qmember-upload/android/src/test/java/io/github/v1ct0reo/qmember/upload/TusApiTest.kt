package io.github.v1ct0reo.qmember.upload

import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test
import java.io.IOException
import java.io.InputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.util.concurrent.atomic.AtomicBoolean

class TusApiTest {
  /**
   * A server that accepts the connection and never reads from it, like a peer behind a network
   * that just went away: once the socket buffers are full, the client's write blocks.
   */
  private lateinit var silent: ServerSocket
  private val accepted = mutableListOf<Socket>()

  @Before
  fun setUp() {
    silent = ServerSocket()
    silent.receiveBufferSize = 4096
    silent.bind(java.net.InetSocketAddress(InetAddress.getLoopbackAddress(), 0))
    Thread {
      try {
        while (true) synchronized(accepted) { accepted.add(silent.accept()) }
      } catch (_: IOException) {
        // closed in tearDown
      }
    }.apply { isDaemon = true; start() }
  }

  @After
  fun tearDown() {
    silent.close()
    synchronized(accepted) { accepted.forEach { it.close() } }
  }

  private val origin get() = "http://127.0.0.1:${silent.localPort}"

  private fun api(readTimeoutMs: Int = 60_000) =
    TusApi(origin, "qmd_test", "ua", readTimeoutMs = readTimeoutMs)

  /** A body that never ends. */
  private val endless = object : InputStream() {
    override fun read(): Int = 0
    override fun read(b: ByteArray, off: Int, len: Int): Int = len
  }

  @Test(timeout = 30_000)
  fun aStoppedRunUnblocksThePatch() {
    val stop = AtomicBoolean(false)
    Thread { Thread.sleep(1500); stop.set(true) }.apply { isDaemon = true; start() }
    val started = System.currentTimeMillis()
    try {
      api().patch("$origin/api/v1/uploads/x", 0, 1L shl 40, endless, {}, { stop.get() })
      fail("expected the PATCH to stop")
    } catch (e: TusApi.CancelledException) {
      // expected
    }
    assertTrue("stopped promptly", System.currentTimeMillis() - started < 10_000)
  }

  @Test(timeout = 30_000)
  fun aStalledPatchTimesOut() {
    val started = System.currentTimeMillis()
    try {
      api(readTimeoutMs = 2_000).patch("$origin/api/v1/uploads/x", 0, 1L shl 40, endless, {}, { false })
      fail("expected the PATCH to fail")
    } catch (e: TusApi.CancelledException) {
      fail("a timeout is not a cancellation")
    } catch (e: IOException) {
      // expected: the engine treats it like a dropped connection and resumes with HEAD.
    }
    assertTrue("timed out promptly", System.currentTimeMillis() - started < 15_000)
  }

  @Test
  fun metadataIsStandardBase64() {
    assertEquals("sha256 YWJj,filename w6Rw", TusApi.encodeMetadata(linkedMapOf("sha256" to "abc", "filename" to "äp")))
  }

  @Test
  fun uploadIdIsTheLastSegment() {
    assertEquals("5f0c", TusApi.uploadIdOf("http://h.local:8781/api/v1/uploads/5f0c"))
    assertEquals("5f0c", TusApi.uploadIdOf("http://h.local:8781/api/v1/uploads/5f0c/"))
  }
}
