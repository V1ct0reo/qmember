package io.github.v1ct0reo.qmember.upload

import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import java.security.MessageDigest

/** Sharing in and out (ADR 0026 §7, §8), as far as it needs no phone. */
class SharingTest {
  @get:Rule val tmp = TemporaryFolder()
  private lateinit var server: MockWebServer
  private val pkg = "io.github.v1ct0reo.qmember.dev"

  @Before fun setUp() { server = MockWebServer().apply { start() } }
  @After fun tearDown() { server.shutdown() }

  private fun sha(b: ByteArray) = MessageDigest.getInstance("SHA-256").digest(b).joinToString("") { "%02x".format(it) }
  private fun item(bytes: ByteArray, name: String, path: String = "/m/x/original", sha: String = sha(bytes)) =
    ShareItem(server.url(path).toString(), name, "image/jpeg", bytes.size.toLong(), sha)
  private fun serve(bytes: ByteArray) = server.enqueue(MockResponse().setBody(Buffer().write(bytes)))

  @Test
  fun onlyOtherAppsProvidersAreRead() {
    assertTrue(SharedIn.acceptable("content", "media", pkg))
    assertTrue(SharedIn.acceptable("content", "com.google.android.apps.photos.contentprovider", pkg))
    assertTrue(SharedIn.acceptable("content", "10@media", pkg))
    // Our own files, named by somebody else.
    assertFalse(SharedIn.acceptable("file", null, pkg))
    assertFalse(SharedIn.acceptable("file", "", pkg))
    assertFalse(SharedIn.acceptable("content", "$pkg.qmember.share", pkg))
    assertFalse(SharedIn.acceptable("content", "0@$pkg.qmember.share", pkg))
    assertFalse(SharedIn.acceptable("content", pkg.uppercase(), pkg))
    assertFalse(SharedIn.acceptable("https", "example.invalid", pkg))
    assertFalse(SharedIn.acceptable(null, null, pkg))
  }

  @Test
  fun copyingStopsWhenThePhoneIsFullOrNobodyWantsIt() {
    val small = ByteArray(700_000) { (it % 251).toByte() }
    val out = java.io.ByteArrayOutputStream()
    SharedIn.copy(small.inputStream(), out, { 0 }, { false }) // small: looked at before
    assertArrayEquals(small, out.toByteArray())
    // An app that never stops sending.
    val endless = object : java.io.InputStream() {
      override fun read() = 0
      override fun read(b: ByteArray, off: Int, len: Int) = len
    }
    val nowhere = object : java.io.OutputStream() {
      override fun write(b: Int) {}
      override fun write(b: ByteArray, off: Int, len: Int) {}
    }
    var free = 300L * 1024 * 1024
    assertThrows(SharedIn.NoSpaceException::class.java) { SharedIn.copy(endless, nowhere, { free -= 16L * 1024 * 1024; free }, { false }) }
    var reads = 0
    assertThrows(java.io.IOException::class.java) { SharedIn.copy(endless, nowhere, { Long.MAX_VALUE }, { ++reads > 5 }) }
  }

  @Test
  fun onlyOurCopiesAreEverDeleted() {
    val dir = tmp.newFolder("shared-in")
    val copy = File(dir, "a").apply { writeText("x") }
    assertEquals(copy.canonicalFile, SharedIn.copyOf(dir, copy.toURI().toString()))
    assertNull(SharedIn.copyOf(dir, "content://media/external/images/media/1"))
    assertNull(SharedIn.copyOf(dir, File(tmp.root, "other").toURI().toString()))
    assertNull(SharedIn.copyOf(dir, "file://" + dir.toURI().path + "../other"))
    assertNull(SharedIn.copyOf(dir, dir.toURI().toString()))
  }

  @Test
  fun ulidsAreWhatTheServerTakes() {
    // The largest time and all bits set: the first symbol stays within 0 to 7.
    assertEquals("7ZZZZZZZZZZZZZZZZZZZZZZZZZ", Ulid.new((1L shl 48) - 1, ByteArray(10) { -1 }))
    assertEquals("00000000010000000000000001", Ulid.new(1, ByteArray(10).also { it[9] = 1 }))
    // The ULID specification's example time.
    assertTrue(Ulid.new(1469918176385).startsWith("01ARYZ6S41"))
    val many = List(1000) { Ulid.new() }
    assertEquals(1000, many.toSet().size)
    assertTrue(many.all { Regex("^[0-7][0-9A-HJKMNP-TV-Z]{25}$").matches(it) })
  }

  @Test
  fun fetchesTheOriginalsUnchanged() {
    val a = ByteArray(700_000) { (it % 251).toByte() }
    val b = "second".toByteArray()
    serve(a)
    serve(b)
    val progress = ArrayList<Long>()
    val files = ShareOut(tmp.root).fetch(listOf(item(a, "IMG_1.jpg"), item(b, "IMG_1.jpg")), true, { progress += it }, { false })
    assertEquals(listOf("IMG_1.jpg", "IMG_1 (2).jpg"), files.map { it.name })
    assertArrayEquals(a, files[0].readBytes())
    assertArrayEquals(b, files[1].readBytes())
    assertEquals((a.size + b.size).toLong(), progress.last())
    assertEquals("file", files[0].parentFile!!.parentFile!!.name)
    // Nothing that belongs to the admin plane goes to the viewer.
    assertNull(server.takeRequest().getHeader("Authorization"))
  }

  @Test
  fun leavesNothingBehindWhenItFails() {
    val a = "good".toByteArray()
    fun left() = tmp.root.walkTopDown().filter { it.isFile }.toList()
    serve(a)
    serve("bad".toByteArray())
    assertThrows(ShareOut.DamagedException::class.java) {
      ShareOut(tmp.root).fetch(listOf(item(a, "a"), item(a, "b")), false, {}, { false })
    }
    assertEquals(emptyList<File>(), left())
    server.enqueue(MockResponse().setResponseCode(410))
    assertEquals(410, assertThrows(ShareOut.HttpException::class.java) { ShareOut(tmp.root).fetch(listOf(item(a, "a")), false, {}, { false }) }.status)
    // A redirect isn't followed.
    server.enqueue(MockResponse().setResponseCode(302).setHeader("Location", server.url("/elsewhere")))
    assertThrows(ShareOut.HttpException::class.java) { ShareOut(tmp.root).fetch(listOf(item(a, "a")), false, {}, { false }) }
    serve(a)
    assertThrows(ShareOut.CancelledException::class.java) { ShareOut(tmp.root).fetch(listOf(item(a, "a")), false, {}, { true }) }
    assertThrows(ShareOut.NotAllowedException::class.java) {
      ShareOut(tmp.root).fetch(listOf(item(a, "a").copy(url = "http://93.184.216.34/m/x/original")), false, {}, { false })
    }
    assertThrows(ShareOut.NoSpaceException::class.java) {
      ShareOut(tmp.root).fetch(listOf(item(a, "a").copy(sizeBytes = Long.MAX_VALUE / 2)), false, {}, { false })
    }
    assertEquals(emptyList<File>(), left())
  }

  @Test
  fun oldFilesAreSweptAndNewOnesStay() {
    val old = File(tmp.root, "media/old").apply { mkdirs() }.also { File(it, "a").writeText("x"); it.setLastModified(1_000_000) }
    val fresh = File(tmp.root, "file/new").apply { mkdirs() }
    ShareOut(tmp.root).sweep()
    assertFalse(old.exists())
    assertTrue(fresh.exists())
  }

  @Test
  fun names() {
    assertEquals("a_b.jpg", ShareOut.cleanName("a/b.jpg"))
    assertEquals("_.._etc_passwd", ShareOut.cleanName("/../etc/passwd"))
    assertEquals("Qmember", ShareOut.cleanName(" .. "))
    assertEquals("Omas Küche.jpg", ShareOut.cleanName("Omas Küche.jpg"))
    val long = ShareOut.cleanName("x".repeat(300) + ".jpeg")
    assertEquals(120, long.length)
    assertTrue(long.endsWith(".jpeg"))
    assertEquals(listOf("a", "A (2)", "a (3)"), ShareOut.uniqueNames(listOf("a", "A", "a")))
  }

  @Test
  fun types() {
    assertEquals("image/jpeg", ShareOut.commonType(listOf("image/jpeg", "image/jpeg")))
    assertEquals("image/*", ShareOut.commonType(listOf("image/jpeg", "image/png")))
    assertEquals("*/*", ShareOut.commonType(listOf("image/jpeg", "video/mp4")))
    assertEquals("text/plain", ShareOut.commonType(listOf("text/plain; charset=utf-8")))
    assertNotNull(ShareOut.PLAIN_FILE)
  }
}
