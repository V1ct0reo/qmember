package io.github.v1ct0reo.qmember.upload

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class OriginsTest {
  @Test
  fun privateHostsMayUsePlainHttp() {
    for (o in listOf(
      "http://localhost:8781", "http://127.0.0.1:8781", "http://10.0.2.2:8781", "http://172.16.0.5",
      "http://172.31.255.1", "http://192.168.1.20:8781", "http://100.64.12.34:8781", "http://100.127.0.1",
      "http://[::1]:8781", "http://[fd12:3456::1]:8781", "http://nas.local:8781", "http://qmember.lan",
      "http://box.home.arpa", "http://dev.example.internal:8781", "http://nas.netbird.cloud:8781",
    )) assertTrue(o, Origins.allowed(o))
  }

  @Test
  fun publicHostsNeedHttps() {
    for (o in listOf(
      "http://example.com", "http://8.8.8.8", "http://172.32.0.1", "http://100.128.0.1", "http://192.169.0.1",
      "http://[2001:db8::1]", "http://lan", "http://.lan", "http://evil.lan.example.com", "http://10.0.0",
      "http://999.1.1.1", "ftp://nas.local", "not a url",
    )) assertFalse(o, Origins.allowed(o))
    assertTrue(Origins.allowed("https://family.example.com"))
  }
}
