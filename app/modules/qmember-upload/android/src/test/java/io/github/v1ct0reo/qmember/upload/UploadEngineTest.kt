package io.github.v1ct0reo.qmember.upload

import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okhttp3.mockwebserver.SocketPolicy
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.FileNotFoundException
import java.io.InputStream
import java.security.MessageDigest
import java.util.Base64
import java.util.concurrent.ConcurrentHashMap

/**
 * The engine against a small fake tus server (MockWebServer), following api.md §3.3–§3.4 and
 * the "what the app does" table of §5.
 */
class UploadEngineTest {
  private lateinit var server: MockWebServer
  private val fake = FakeTusServer()
  private val store = MemoryStore()
  private val files = HashMap<String, ByteArray>()
  private var metered = false

  private val fileSource = object : FileSource {
    override fun open(uri: String, offset: Long): InputStream {
      val bytes = files[uri] ?: throw FileNotFoundException(uri)
      return ByteArrayInputStream(bytes, offset.toInt(), bytes.size - offset.toInt())
    }
  }

  private fun engine() = UploadEngine(store, fileSource, { metered }, sleep = {})
  private fun config() = ServerConfig(server.url("/").toString().trimEnd('/'), "qmd_test", "qmember-app/test (android; api v1)")

  @Before
  fun setUp() {
    server = MockWebServer()
    server.dispatcher = fake
    server.start()
    fake.origin = server.url("/").toString().trimEnd('/')
  }

  @After
  fun tearDown() {
    server.shutdown()
  }

  private fun enqueue(bytes: ByteArray, id: String = "item-1", allowMetered: Boolean = false, precision: String = "exact"): UploadItem {
    files["content://test/$id"] = bytes
    val item = UploadItem(
      id = id, fileUri = "content://test/$id", filename = "VID_1.mp4", recordedAt = "2026-12-12T15:04:12+01:00",
      recordedAtPrecision = precision, title = "Grandpa", note = null, allowMetered = allowMetered,
      state = UploadItem.WAITING, waitingReason = null, failedReason = null, bytesSent = 0, bytesTotal = 0,
      sha256 = null, uploadUrl = null, memoryId = null, hashMismatches = 0, createdAt = "2026-12-12T15:05:00+01:00",
      updatedAt = "2026-12-12T15:05:00+01:00",
    )
    store.insert(item)
    return item
  }

  private fun sha(bytes: ByteArray) = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }

  @Test
  fun wordsWrittenDuringTheUploadAndTheAlbumsReachFinalise() {
    val bytes = ByteArray(700_000) { (it % 251).toByte() }
    val item = enqueue(bytes)
    store.update(item.copy(groups = listOf("01M9QBZ3K4D7N8P2R5S6T9V0WX")))
    var written = false
    engine().run(config(), { false }) {
      if (!written) {
        written = true
        store.setText(item.id, "Grandpa and the bicycle", null)
      }
    }
    assertEquals("Grandpa and the bicycle", fake.finalisedTitle)
    assertEquals(listOf("01M9QBZ3K4D7N8P2R5S6T9V0WX"), fake.finalisedGroups)
    assertEquals("Grandpa and the bicycle", store.get(item.id)!!.title)
  }

  private val lake = NewAlbum("01M9QBZ3K4D7N8P2R5S6T9V0WX", "The lake")

  @Test
  fun anAlbumMadeOnThePhoneExistsBeforeFinalise() {
    for (id in listOf("item-1", "item-2")) store.update(enqueue(id.toByteArray(), id).copy(newAlbum = lake))
    assertEquals(UploadEngine.Result.IDLE, engine().run(config(), { false }) {})
    // Named by both, made once.
    assertEquals(mapOf(lake.id to lake.title), fake.albums)
    assertEquals(listOf(lake.id), fake.finalisedGroups)
    assertEquals(2, fake.finalises)
  }

  @Test
  fun aServerInTroubleKeepsTheNewAlbumWaiting() {
    store.update(enqueue("x".toByteArray()).copy(newAlbum = lake))
    fake.albumStatus = 503
    assertEquals(UploadEngine.Result.RETRY, engine().run(config(), { false }) {})
    assertEquals(0, fake.finalises)
    assertEquals(UploadItem.WAITING, store.get("item-1")!!.state)
    fake.albumStatus = null
    engine().run(config(), { false }) {}
    assertEquals(UploadItem.UPLOADED, store.get("item-1")!!.state)
    assertEquals(1, fake.creations) // the bytes went only once
    assertEquals(listOf(lake.id), fake.finalisedGroups)
  }

  @Test
  fun anAlbumTheServerWillNeverTakeDoesNotHoldTheMemoryBack() {
    for ((i, status) in listOf(400, 403, 404).withIndex()) {
      fake.albumStatus = status
      store.update(enqueue("x$i".toByteArray(), "item-$i").copy(newAlbum = lake))
      assertEquals(UploadEngine.Result.IDLE, engine().run(config(), { false }) {})
      assertEquals("HTTP $status", UploadItem.UPLOADED, store.get("item-$i")!!.state)
      assertEquals(i + 1, fake.creations)
    }
  }

  @Test
  fun uploadsAndFinalises() {
    val bytes = ByteArray(700_000) { (it % 251).toByte() }
    enqueue(bytes)
    val result = engine().run(config(), { false }) {}
    assertEquals(UploadEngine.Result.IDLE, result)
    val item = store.get("item-1")!!
    assertEquals(UploadItem.UPLOADED, item.state)
    assertEquals("01M9NB4PXRV8N2QK4R7T1W9XAB", item.memoryId)
    assertNull(item.uploadUrl)
    assertTrue(fake.received.values.single().contentEquals(bytes))
    // Creation declared the file's facts (api.md §3.3).
    val meta = fake.lastMetadata
    assertEquals(sha(bytes), meta["sha256"])
    assertEquals("2026-12-12T15:04:12+01:00", meta["recorded_at"])
    assertEquals("exact", meta["recorded_at_precision"])
    assertEquals("VID_1.mp4", meta["filename"])
    assertEquals("Bearer qmd_test", fake.lastAuth)
    assertEquals(sha(bytes), fake.finalisedSha)
    assertEquals("Grandpa", fake.finalisedTitle)
  }

  @Test
  fun resumesAfterADroppedConnection() {
    val bytes = ByteArray(2_000_000) { (it % 13).toByte() }
    enqueue(bytes)
    fake.dropFirstPatchAfter = 300_000
    val result = engine().run(config(), { false }) {}
    assertEquals(UploadEngine.Result.IDLE, result)
    assertEquals(UploadItem.UPLOADED, store.get("item-1")!!.state)
    assertTrue(fake.received.values.single().contentEquals(bytes))
    assertTrue("resumed with a second PATCH", fake.patches >= 2)
  }

  @Test
  fun resumesAStoredUploadUrlWithHead() {
    val bytes = ByteArray(100_000) { 7 }
    enqueue(bytes)
    // A previous process created the upload and sent part of it, then was killed.
    val id = fake.createDirect(bytes.size.toLong())
    fake.received[id] = bytes.copyOf(40_000)
    store.update(store.get("item-1")!!.copy(sha256 = sha(bytes), bytesTotal = bytes.size.toLong(), uploadUrl = "${fake.origin}/api/v1/uploads/$id"))
    engine().run(config(), { false }) {}
    assertEquals(UploadItem.UPLOADED, store.get("item-1")!!.state)
    assertEquals(0, fake.creations)
    assertTrue(fake.received["done-$id"]!!.contentEquals(bytes))
  }

  @Test
  fun startsAgainWhenTheUploadIsGone() {
    val bytes = ByteArray(50_000) { 3 }
    enqueue(bytes)
    store.update(store.get("item-1")!!.copy(sha256 = sha(bytes), bytesTotal = bytes.size.toLong(), uploadUrl = "${fake.origin}/api/v1/uploads/expired"))
    engine().run(config(), { false }) {}
    assertEquals(UploadItem.UPLOADED, store.get("item-1")!!.state)
    assertEquals(1, fake.creations)
  }

  @Test
  fun waitsForUnmeteredNetworkByDefault() {
    enqueue(ByteArray(10) { 1 })
    metered = true
    assertEquals(UploadEngine.Result.WAIT_UNMETERED, engine().run(config(), { false }) {})
    val item = store.get("item-1")!!
    assertEquals(UploadItem.WAITING, item.state)
    assertEquals(UploadItem.W_UNMETERED, item.waitingReason)
    assertEquals(0, fake.creations)
    // The per-item override (ADR 0016).
    store.update(item.copy(allowMetered = true))
    assertEquals(UploadEngine.Result.IDLE, engine().run(config(), { false }) {})
    assertEquals(UploadItem.UPLOADED, store.get("item-1")!!.state)
  }

  @Test
  fun unauthorizedPausesEverything() {
    enqueue(ByteArray(10) { 1 }, "a")
    enqueue(ByteArray(10) { 2 }, "b")
    fake.unauthorized = true
    assertEquals(UploadEngine.Result.UNAUTHORIZED, engine().run(config(), { false }) {})
    for (id in listOf("a", "b")) {
      val item = store.get(id)!!
      assertEquals(UploadItem.WAITING, item.state)
      assertEquals(UploadItem.W_NOT_PAIRED, item.waitingReason)
    }
  }

  @Test
  fun notPairedWithoutConfig() {
    enqueue(ByteArray(10) { 1 })
    assertEquals(UploadEngine.Result.UNAUTHORIZED, engine().run(null, { false }) {})
    assertEquals(UploadItem.W_NOT_PAIRED, store.get("item-1")!!.waitingReason)
  }

  @Test
  fun outOfSpaceIsQueued() {
    enqueue(ByteArray(10) { 1 })
    fake.createStatus = 507
    assertEquals(UploadEngine.Result.RETRY, engine().run(config(), { false }) {})
    assertEquals(UploadItem.W_OUT_OF_SPACE, store.get("item-1")!!.waitingReason)
  }

  @Test
  fun unreachableServerIsQueued() {
    enqueue(ByteArray(10) { 1 })
    val dead = ServerConfig("http://127.0.0.1:1", "qmd_test", "ua")
    assertEquals(UploadEngine.Result.RETRY, engine().run(dead, { false }) {})
    val item = store.get("item-1")!!
    assertEquals(UploadItem.WAITING, item.state)
    assertEquals(UploadItem.W_UNREACHABLE, item.waitingReason)
  }

  @Test
  fun tooLargeAndUnsupportedFail() {
    enqueue(ByteArray(10) { 1 }, "big")
    fake.createStatus = 413
    engine().run(config(), { false }) {}
    assertEquals(UploadItem.F_TOO_LARGE, store.get("big")!!.failedReason)

    fake.createStatus = 201
    fake.finaliseError = 422 to "unsupported_media"
    enqueue(ByteArray(10) { 2 }, "odd")
    engine().run(config(), { false }) {}
    assertEquals(UploadItem.FAILED, store.get("odd")!!.state)
    assertEquals(UploadItem.F_UNSUPPORTED, store.get("odd")!!.failedReason)
  }

  @Test
  fun hashMismatchGetsOneFreshUploadThenFails() {
    enqueue(ByteArray(10) { 1 })
    fake.finaliseError = 422 to "hash_mismatch"
    engine().run(config(), { false }) {}
    val item = store.get("item-1")!!
    assertEquals(UploadItem.FAILED, item.state)
    assertEquals(UploadItem.F_HASH, item.failedReason)
    assertEquals(2, fake.creations)
  }

  @Test
  fun missingFileFails() {
    enqueue(ByteArray(10) { 1 })
    files.clear()
    engine().run(config(), { false }) {}
    assertEquals(UploadItem.F_FILE, store.get("item-1")!!.failedReason)
  }

  @Test
  fun finaliseRetryAfterTimeoutGets200() {
    enqueue(ByteArray(1000) { 9 })
    fake.dropFirstFinalise = true
    engine().run(config(), { false }) {}
    assertEquals(UploadItem.UPLOADED, store.get("item-1")!!.state)
    assertEquals(2, fake.finalises)
  }

  @Test
  fun cancelledItemIsLeftAlone() {
    enqueue(ByteArray(10) { 1 })
    store.update(store.get("item-1")!!.copy(state = UploadItem.CANCELLED))
    assertEquals(UploadEngine.Result.IDLE, engine().run(config(), { false }) {})
    assertEquals(0, fake.creations)
  }

  @Test
  fun stoppedRunReportsStopped() {
    enqueue(ByteArray(10) { 1 })
    assertEquals(UploadEngine.Result.STOPPED, engine().run(config(), { true }) {})
  }

  @Test
  fun refusesAnUploadUrlOnAnotherHost() {
    val bytes = ByteArray(10) { 1 }
    enqueue(bytes)
    fake.foreignLocation = true
    engine().run(config(), { false }) {}
    // The token never goes to the other host; the item ends up queued, not uploaded.
    val item = store.get("item-1")!!
    assertTrue(item.state == UploadItem.WAITING)
    assertEquals(0, fake.patches)
  }

  @Test
  fun unknownPrecisionSendsNoRecordedAt() {
    enqueue(ByteArray(10) { 1 }, precision = "unknown")
    engine().run(config(), { false }) {}
    assertNull(fake.lastMetadata["recorded_at"])
    assertEquals("unknown", fake.lastMetadata["recorded_at_precision"])
  }
}

class MemoryStore : UploadStore {
  private val items = LinkedHashMap<String, UploadItem>()
  @Synchronized override fun all() = items.values.toList()
  @Synchronized override fun get(id: String) = items[id]
  @Synchronized override fun insert(item: UploadItem) { items[item.id] = item }
  @Synchronized override fun update(item: UploadItem): UploadItem {
    val current = items[item.id] ?: return item
    if (current.state == UploadItem.CANCELLED && item.state != UploadItem.CANCELLED) return current
    val stored = item.copy(title = current.title, note = current.note)
    items[item.id] = stored
    return stored
  }
  @Synchronized override fun setText(id: String, title: String?, note: String?): UploadItem? {
    items[id] = (items[id] ?: return null).copy(title = title, note = note)
    return items[id]
  }
  @Synchronized override fun delete(id: String) { items.remove(id) }
}

/** Just enough of api.md §3.3–§3.4 to drive the engine. */
class FakeTusServer : Dispatcher() {
  var origin = ""
  val received = ConcurrentHashMap<String, ByteArray>()
  private val lengths = ConcurrentHashMap<String, Long>()
  private val shas = ConcurrentHashMap<String, String>()
  var creations = 0
  var patches = 0
  var finalises = 0
  var lastMetadata: Map<String, String> = emptyMap()
  var lastAuth: String? = null
  var finalisedSha: String? = null
  var finalisedTitle: String? = null
  var finalisedGroups: List<String>? = null
  var createStatus = 201
  var unauthorized = false
  var dropFirstPatchAfter = -1
  var dropFirstFinalise = false
  var finaliseError: Pair<Int, String>? = null
  var foreignLocation = false
  val albums = ConcurrentHashMap<String, String>()
  var albumStatus: Int? = null
  private var counter = 0

  fun createDirect(length: Long): String {
    val id = "up${++counter}"
    lengths[id] = length
    received[id] = ByteArray(0)
    return id
  }

  private fun json(status: Int, code: String) =
    MockResponse().setResponseCode(status).setHeader("Content-Type", "application/json")
      .setBody("""{"error":{"code":"$code","message":"x"}}""")

  override fun dispatch(request: RecordedRequest): MockResponse {
    lastAuth = request.getHeader("Authorization")
    if (unauthorized) return json(401, "unauthenticated")
    val path = request.path ?: ""
    when {
      request.method == "POST" && path == "/api/v1/uploads" -> {
        creations++
        lastMetadata = request.getHeader("Upload-Metadata")!!.split(",").associate {
          val (k, v) = it.split(" ")
          k to String(Base64.getDecoder().decode(v))
        }
        if (createStatus != 201) return json(createStatus, "x")
        val id = createDirect(request.getHeader("Upload-Length")!!.toLong())
        shas[id] = lastMetadata["sha256"]!!
        val location = if (foreignLocation) "http://other.example.invalid/api/v1/uploads/$id" else "/api/v1/uploads/$id"
        return MockResponse().setResponseCode(201).setHeader("Location", location).setHeader("Tus-Resumable", "1.0.0")
      }
      path.startsWith("/api/v1/uploads/") -> {
        val id = path.removePrefix("/api/v1/uploads/")
        val have = received[id] ?: return MockResponse().setResponseCode(404)
        when (request.method) {
          "HEAD" -> return MockResponse().setResponseCode(200)
            .setHeader("Upload-Offset", have.size).setHeader("Upload-Length", lengths[id]!!)
          "PATCH" -> {
            patches++
            val offset = request.getHeader("Upload-Offset")!!.toLong()
            if (offset != have.size.toLong()) return MockResponse().setResponseCode(409)
            val body = request.body.readByteArray()
            if (dropFirstPatchAfter >= 0) {
              // Keep part of the bytes, as tusd does when a connection drops mid-PATCH.
              received[id] = have + body.copyOf(minOf(dropFirstPatchAfter, body.size))
              dropFirstPatchAfter = -1
              return MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AT_START)
            }
            received[id] = have + body
            return MockResponse().setResponseCode(204).setHeader("Upload-Offset", received[id]!!.size)
          }
          "DELETE" -> {
            received.remove(id)
            return MockResponse().setResponseCode(204)
          }
        }
      }
      request.method == "POST" && path == "/api/v1/groups" -> {
        albumStatus?.let { return json(it, "x") }
        val body = org.json.JSONObject(request.body.readUtf8())
        val made = albums.putIfAbsent(body.getString("id"), body.getString("title")) == null
        return MockResponse().setResponseCode(if (made) 201 else 200).setBody("""{"group":{"id":"x"}}""")
      }
      request.method == "POST" && path == "/api/v1/memories" -> {
        finalises++
        val body = org.json.JSONObject(request.body.readUtf8())
        val id = body.getString("upload_id")
        finalisedSha = body.getString("sha256")
        finalisedTitle = body.optString("title")
        finalisedGroups = body.optJSONArray("groups")?.let { a -> List(a.length()) { a.getString(it) } }
        if (dropFirstFinalise) {
          dropFirstFinalise = false
          return MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST)
        }
        finaliseError?.let { (status, code) ->
          received.remove(id)
          return json(status, code)
        }
        val have = received[id] ?: return MockResponse().setResponseCode(200)
          .setBody("""{"memory":{"id":"01M9NB4PXRV8N2QK4R7T1W9XAB"}}""")
        if (have.size.toLong() != lengths[id]) return json(409, "upload_incomplete")
        received.remove(id)
        received["done-$id"] = have
        return MockResponse().setResponseCode(201).setHeader("Content-Type", "application/json")
          .setBody("""{"memory":{"id":"01M9NB4PXRV8N2QK4R7T1W9XAB"}}""")
      }
    }
    return MockResponse().setResponseCode(404)
  }
}
