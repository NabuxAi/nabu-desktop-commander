package com.nabuxai.commander.android

import android.app.Activity
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.speech.RecognizerIntent
import android.util.Base64
import android.view.ViewGroup
import android.webkit.*
import android.widget.Toast
import org.json.JSONObject

/** Local-only board. No account credentials, cookie sharing or arbitrary navigation. */
class PilotActivity : Activity() {
    companion object { const val SIMPLE = "quick_sketch" }
    private var browser: WebView? = null
    private var exporting = false
    private var picker: ValueCallback<Array<Uri>>? = null
    private var png: ByteArray? = null
    private val home = "https://pilot.local.invalid/"
    private fun hint(s:String) = Toast.makeText(this,s,Toast.LENGTH_LONG).show()

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        if (intent.getBooleanExtra(SIMPLE, false)) {
            showSketch(false)
            return
        }
        val web = try { WebView(this) } catch (_: RuntimeException) {
            showSketch(true)
            return
        }
        browser = web
        // Early Android WebViews can lose the canvas texture while compositing the rest of the page.
        val engine = WebView.getCurrentWebViewPackage()?.versionName?.substringBefore('.')?.toIntOrNull()
        if (engine != null && engine < 80) {
            web.setLayerType(android.view.View.LAYER_TYPE_SOFTWARE, null)
        }
        setContentView(web)
        web.respectBars()
        web.settings.apply {
            javaScriptEnabled = true
            allowFileAccess = false
            allowContentAccess = false
            blockNetworkLoads = true
            javaScriptCanOpenWindowsAutomatically = false
            mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
        }
        web.webViewClient = object: WebViewClient() {
            override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
                if (view === browser) {
                    releaseBrowser()
                    if (!isFinishing && !isDestroyed) showSketch(true)
                }
                return true
            }

            override fun shouldOverrideUrlLoading(view:WebView, req:WebResourceRequest):Boolean {
                if (!req.isForMainFrame || !req.hasGesture()) return true
                val url = req.url.toString()
                if (url=="nabu://voice") {
                    try {
                        startActivityForResult(Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
                            .putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL,RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
                            .putExtra(RecognizerIntent.EXTRA_LANGUAGE,"fa-IR")
                            .putExtra(RecognizerIntent.EXTRA_PREFER_OFFLINE,true)
                            .putExtra(RecognizerIntent.EXTRA_MAX_RESULTS,1), 42)
                    } catch (_:Exception) { web.evaluateJavascript("dictate()",null) }
                } else if (url=="https://link.nabuxai.com/connect" ||
                    url=="https://link.nabuxai.com/#platforms") {
                    try { startActivity(Intent(Intent.ACTION_VIEW,req.url)) }
                    catch (_:Exception) { hint("مرورگر پیدا نشد") }
                }
                return true
            }
        }
        web.webChromeClient = object: WebChromeClient() {
            override fun onShowFileChooser(v:WebView, cb:ValueCallback<Array<Uri>>, options:FileChooserParams):Boolean {
                picker?.onReceiveValue(null)
                picker=cb
                try {
                    startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT)
                        .addCategory(Intent.CATEGORY_OPENABLE).setType("image/*")
                        .putExtra(Intent.EXTRA_MIME_TYPES,arrayOf("image/jpeg","image/png","image/webp")),41)
                } catch (_:Exception) { picker=null; cb.onReceiveValue(null) }
                return true
            }
            override fun onJsPrompt(v:WebView,url:String,msg:String,value:String?,result:JsPromptResult):Boolean {
                if(url!=home || msg!="nabu-save" || png!=null || value==null ||
                    value.length>24000000 || !value.startsWith("data:image/png;base64,iVBORw0KGgo")) {
                    result.cancel();hint("امکان ذخیرهٔ این تصویر نیست");return true
                }
                try {
                    if (savePng(Base64.decode(value.substringAfter(","),Base64.NO_WRAP))) {
                        result.confirm("ok")
                    } else result.cancel()
                } catch (_:Exception) { png=null; result.cancel();hint("ذخیره ممکن نشد") }
                return true
            }
        }
        val page=assets.open("pilot.html").bufferedReader().use{it.readText()}
            .replace("<html lang=", "<html data-app=\"android\" lang=")
            .replace("target=\"_blank\"", "target=\"_self\"")
        web.loadDataWithBaseURL(home,page,"text/html","utf-8",null)
    }

    private fun releaseBrowser() {
        val old = browser ?: return
        browser = null
        picker?.onReceiveValue(null)
        picker = null
        (old.parent as? ViewGroup)?.removeView(old)
        old.destroy()
    }

    private fun showSketch(recovered: Boolean) {
        setContentView(QuickSketch(this, recovered) { board ->
            if (png == null && !exporting) {
                val snapshot = board.snapshot()
                exporting = true
                Thread {
                    val bytes = runCatching { snapshot() }.getOrNull()
                    runOnUiThread {
                        exporting = false
                        if (!isFinishing && !isDestroyed) {
                            if (bytes != null) savePng(bytes) else hint(getString(R.string.export_failed))
                        }
                    }
                }.start()
            }
        })
    }

    private fun savePng(bytes: ByteArray): Boolean {
        if (png != null) return false
        png = bytes
        return try {
            startActivityForResult(Intent(Intent.ACTION_CREATE_DOCUMENT)
                .addCategory(Intent.CATEGORY_OPENABLE).setType("image/png")
                .putExtra(Intent.EXTRA_TITLE,"Nabu-Pilot.png"),43)
            true
        } catch (_: Exception) {
            png = null
            hint(getString(R.string.export_failed))
            false
        }
    }

    @Deprecated("System activity result")
    override fun onActivityResult(code:Int, rc:Int, data:Intent?) {
        super.onActivityResult(code,rc,data)
        val uri=data?.data?.takeIf { rc==RESULT_OK && it.scheme=="content" }
        when (code) {
            41 -> {
                picker?.onReceiveValue(uri?.let{arrayOf(it)})
                picker=null
            }
            42 -> if(rc==RESULT_OK) {
                val s=data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()
                if(!s.isNullOrBlank()) browser?.evaluateJavascript("receiveSpeech("+JSONObject.quote(s.take(220))+")",null)
            }
            43 -> {
                val bytes=png
                png=null
                if(uri!=null && bytes!=null) Thread {
                    val ok=runCatching { requireNotNull(contentResolver.openOutputStream(uri,"wt")).use{it.write(bytes)} }.isSuccess
                    runOnUiThread{hint(if(ok) "تصویر ذخیره شد" else "ذخیره ممکن نشد")}
                }.start()
            }
        }
    }

    override fun onDestroy() {
        releaseBrowser()
        png=null
        super.onDestroy()
    }
}
