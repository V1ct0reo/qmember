package io.github.v1ct0reo.qmember.upload

import android.app.Activity
import android.content.Context
import android.os.Handler
import android.os.Looper
import android.print.PrintAttributes
import android.print.PrintJob
import android.print.PrintManager
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import expo.modules.kotlin.Promise
import expo.modules.kotlin.exception.CodedException
import kotlin.math.roundToInt

/**
 * Hands a page from the server (labels, api.md §3.16) to Android's print dialog and says what
 * became of it. `expo-print` doesn't report a dialog that was closed, and a print must only be
 * recorded when there was one. The page is self-contained: no script runs and nothing is loaded.
 */
internal object HtmlPrinter {
  private const val POLL_MS = 400L
  /** Held while the page is laid out: the print adapter reads from it. */
  private var web: WebView? = null

  fun print(activity: Activity, request: PrintHtmlRequest, promise: Promise) {
    val manager = activity.getSystemService(Context.PRINT_SERVICE) as? PrintManager
      ?: return promise.reject(CodedException("ERR_NO_PRINTING", "This phone can't print", null))
    val view = WebView(activity)
    web = view
    view.settings.javaScriptEnabled = false
    view.settings.allowFileAccess = false
    view.settings.allowContentAccess = false
    view.webViewClient = object : WebViewClient() {
      private var started = false
      override fun shouldOverrideUrlLoading(v: WebView, r: WebResourceRequest) = true
      override fun shouldInterceptRequest(v: WebView, r: WebResourceRequest): WebResourceResponse? =
        if (r.url.scheme == "data" || r.url.scheme == "about") null else WebResourceResponse("text/plain", "utf-8", null)

      override fun onPageFinished(v: WebView, url: String) {
        if (started) return
        started = true
        val mils = { mm: Double -> (mm / 25.4 * 1000).roundToInt() }
        val attributes = PrintAttributes.Builder()
          .setMediaSize(PrintAttributes.MediaSize("qmember", "Qmember", mils(request.widthMm), mils(request.heightMm)).let {
            // The standard name, so printers recognise their own paper.
            if (request.widthMm == 210.0 && request.heightMm == 297.0) PrintAttributes.MediaSize.ISO_A4 else it
          })
          .setMinMargins(PrintAttributes.Margins.NO_MARGINS)
          .build()
        try {
          val job = manager.print(request.jobName, v.createPrintDocumentAdapter(request.jobName), attributes)
          watch(job, promise)
        } catch (e: Exception) {
          web = null
          promise.reject(CodedException("ERR_PRINT", "Printing could not be started", e))
        }
      }
    }
    view.loadDataWithBaseURL(null, request.html, "text/html", "utf-8", null)
  }

  /** Polled, because PrintJob has no listener. `created` lasts as long as the dialog is open. */
  private fun watch(job: PrintJob, promise: Promise) {
    val handler = Handler(Looper.getMainLooper())
    handler.post(object : Runnable {
      override fun run() {
        val result = when {
          job.isCancelled -> "cancelled"
          job.isFailed -> "failed"
          // Accepted: what the printer does with it may take minutes, and the person is asked anyway.
          job.isQueued || job.isStarted || job.isBlocked || job.isCompleted -> "accepted"
          else -> null
        }
        if (result == null) {
          handler.postDelayed(this, POLL_MS)
        } else {
          // A job in the queue has its document already; the page can go.
          web = null
          promise.resolve(result)
        }
      }
    })
  }
}
