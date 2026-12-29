package com.nabuxai.commander.android

import android.Manifest
import android.app.*
import android.content.*
import android.content.pm.PackageManager
import android.media.AudioManager
import android.media.projection.MediaProjectionManager
import android.graphics.BitmapFactory
import android.net.Uri
import android.os.*
import android.provider.OpenableColumns
import android.speech.tts.TextToSpeech
import android.widget.*
import org.json.JSONObject
import org.json.JSONArray
import java.net.HttpURLConnection
import java.net.URL
import java.security.SecureRandom
import java.security.MessageDigest
import java.io.ByteArrayOutputStream
import java.util.concurrent.Executors

// Foreground, explicitly enrolled client. Each remote action is reviewed on the
// device before execution. No boot receiver, background capture or shell.
class DeviceControlsActivity : Activity() {
    private val root = "https://link.nabuxai.com"
    private val worker = Executors.newSingleThreadExecutor()
    private val prefs by lazy { getSharedPreferences("commander", MODE_PRIVATE) }
    private lateinit var status: TextView
    private lateinit var allowedApps: EditText
    private lateinit var allowedTasks: EditText
    private var visible = false
    private var busy = false
    private var reviewing = false
    private var accepting = false
    private var fileJob: JSONObject? = null
    private var fileDeadline = 0L
    private var screenJob:JSONObject?=null
    private var screenDeadline=0L
    private var pendingSnapshot:ByteArray?=null
    private var voice: TextToSpeech? = null
    @Volatile private var voiceReady = false
    private val timer = Handler(Looper.getMainLooper())
    private val tick = object: Runnable { override fun run() { if(visible && accepting && !reviewing) checkRequest(); if(visible) timer.postDelayed(this,2000) } }
    private val rng = SecureRandom()
    private fun randomHex(n: Int) = ByteArray(n).also(rng::nextBytes).joinToString("") { "%02x".format(it.toInt() and 255) }
    private fun id() = prefs.getString("id", "")!!
    private fun token() = prefs.getString("token", "")!!
    private fun list(s: String) = s.lines().map { it.trim() }.filter { it.isNotEmpty() }.toSet()
    private fun call(path: String, body: JSONObject? = null): JSONObject? {
        val connection = URL(root + path).openConnection() as HttpURLConnection
        connection.instanceFollowRedirects = false
        connection.requestMethod = "POST"
        connection.connectTimeout = 8000
        connection.readTimeout = 28000
        connection.setRequestProperty("X-Nabu-Agent-Version", BuildConfig.VERSION_NAME)
        connection.setRequestProperty("X-Device-ID", id())
        connection.setRequestProperty("Authorization", "Bearer " + token())
        connection.setRequestProperty("Content-Type", "application/json")
        if (body != null) { connection.doOutput = true; connection.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) } }
        try {
            check(connection.responseCode in 200..299) { "Gateway HTTP " + connection.responseCode }
            val text = connection.inputStream.bufferedReader().use { it.readText() }
            return if (text.trim() == "null" || text.isBlank()) null else JSONObject(text)
        } finally { connection.disconnect() }
    }
    private fun work(task: () -> Unit) {
        if (busy) return
        busy = true
        worker.execute {
            try { task() } catch (e: Exception) { runOnUiThread { status.text = "Not connected: " + (e.message ?: "request failed") } }
            finally { runOnUiThread { busy = false } }
        }
    }
    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        voice = TextToSpeech(this) { code -> voiceReady = code == TextToSpeech.SUCCESS }
        val layout = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(dp(20),dp(20),dp(20),dp(32)) }
        status = TextView(this).apply { text = "Not connected" }
        allowedApps = EditText(this).apply { hint = "Allowed app package names, one per line"; setText(prefs.getString("apps","")) }
        allowedTasks = EditText(this).apply { hint = "Allowed Tasker task names, one per line"; setText(prefs.getString("tasks","")) }
        fun button(label: String, f: () -> Unit) { layout.addView(Button(this).apply { text = label; styleAction(); setOnClickListener { f() } }) }
        layout.addView(TextView(this).apply { text = "Nabu Android Commander — foreground approval mode"; textSize = 22f })
        layout.addView(status); layout.addView(allowedApps); layout.addView(allowedTasks)
        button("Save local permissions") { prefs.edit().putString("apps",allowedApps.text.toString()).putString("tasks",allowedTasks.text.toString()).apply(); status.text = "Local allowlists saved" }
        button("Link device in NabuAuth") {
            if(id().isEmpty()) prefs.edit().putString("id",randomHex(12)).putString("token",randomHex(32)).apply()
            work {
                val reply=call("/v1/agent/register",JSONObject().put("name",Build.MODEL.take(70)+" / Device controls"))!!
                val verify=reply.optString("verify")
                runOnUiThread {
                    if(!visible)return@runOnUiThread
                    if(reply.optBoolean("linked")) status.text="Linked — check requests to connect"
                    else if(verify.matches(Regex("[a-f0-9]{64}"))) startActivity(Intent(Intent.ACTION_VIEW,Uri.parse(root+"/connect#verify="+verify)))
                }
            }
        }
        button("Start foreground connection") { accepting=true; prefs.edit().putBoolean("disabled",false).apply(); checkRequest() }
        button("Check requests now") { checkRequest() }
        button("Enable touch control in Android settings") { startActivity(Intent(android.provider.Settings.ACTION_ACCESSIBILITY_SETTINGS)) }
        button("Enable notifications") { if(Build.VERSION.SDK_INT>=33) requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS),7) }
        button("Disconnect locally") { accepting=false; prefs.edit().putBoolean("disabled",true).apply(); voice?.stop(); stopService(Intent(this,DeviceSnapshotService::class.java)); screenJob?.let{report(it,false,"Capture cancelled locally")};screenJob=null;pendingSnapshot=null; status.text="Disconnected"; notifyOffline() }
        button("Reconnect") { accepting=true; prefs.edit().putBoolean("disabled",false).apply(); checkRequest() }
        setContentView(ScrollView(this).apply { addView(layout); respectBars() })
    }
    override fun onResume() { super.onResume(); visible=true; timer.removeCallbacks(tick);timer.post(tick);showSnapshotPreview() }
    override fun onPause() { visible=false;timer.removeCallbacks(tick);notifyOffline();super.onPause() }
    override fun onDestroy() { timer.removeCallbacks(tick);voice?.shutdown();super.onDestroy() }
    private fun notifyOffline() { if(id().isNotEmpty())worker.execute{try{call("/v1/agent/disconnect")}catch(_:Exception){}} }
    private fun capabilities(): List<String> {
        val result=mutableListOf("status","open_url","volume","apps","file_info","file_share","screen_snapshot")
        if(voiceReady)result.add("speak")
        if(list(prefs.getString("apps","")!!).isNotEmpty())result.add("open_app")
        if(list(prefs.getString("tasks","")!!).isNotEmpty() && checkSelfPermission("net.dinglisch.android.tasker.PERMISSION_RUN_TASKS")==PackageManager.PERMISSION_GRANTED)result.add("tasker_run")
        if(CommanderAccessibility.active!=null&&list(prefs.getString("apps","")!!).isNotEmpty())result.addAll(listOf("tap","swipe","type"))
        if(Build.VERSION.SDK_INT<33||checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)==PackageManager.PERMISSION_GRANTED)result.add("notification")
        return result
    }
    private fun checkRequest() {
        if(!visible||!accepting||reviewing||id().isEmpty()||prefs.getBoolean("disabled",false))return
        work {
            val linked=call("/v1/agent/link-status")?.optBoolean("linked")==true
            check(linked){"Verify this device in the browser first"}
            val hb=JSONObject().put("host",Build.MODEL).put("os","android").put("arch",Build.SUPPORTED_ABIS.firstOrNull()?:"unknown").put("desktop_actions",JSONArray(capabilities().map{"mobile:"+it}))
            call("/v1/agent/heartbeat",hb)
            val job=call("/v1/agent/poll")
            runOnUiThread {
                if(!visible||!accepting||prefs.getBoolean("disabled",false)) { if(job!=null)report(job,false,"Device no longer accepting requests");return@runOnUiThread }
                status.text="Gateway reachable — "+if(job==null)"no queued requests" else "request awaiting local approval"
                if(job!=null)review(job)
            }
        }
    }
    private fun report(job: JSONObject,ok:Boolean,detail:String, bytes:ByteArray?=null) {
        runOnUiThread { reviewing=false }
        worker.execute { try {
            val result=JSONObject().put("exit_code",if(ok)0 else 1).put("stdout",if(ok)detail else "").put("error",if(ok)"" else detail)
            if(bytes!=null&&ok){
                result.put("data_base64",android.util.Base64.encodeToString(bytes,android.util.Base64.NO_WRAP))
                result.put("sha256",MessageDigest.getInstance("SHA-256").digest(bytes).joinToString(""){"%02x".format(it.toInt() and 255)})
            }
            call("/v1/agent/result/"+job.getString("id"),result)
        }
        catch(_:Exception){runOnUiThread{status.text="Result delivery unavailable; do not repeat the action automatically"}} }
    }
    private fun review(job: JSONObject) {
        if(job.optString("operation")!="mobile_action"||job.optString("device_id")!=id()){report(job,false,"Unsupported job");return}
        val cmd=try{JSONObject(job.getString("path"))}catch(_:Exception){report(job,false,"Invalid action");return}
        if(cmd.optString("device_id")!=id()){report(job,false,"Wrong device");return}
        val action=cmd.optString("action");val target=cmd.optString("target")
        if(action !in capabilities()){report(job,false,"Action not locally enabled");return}
        reviewing=true
        val deadline=SystemClock.elapsedRealtime()+30_000
        val dialog=AlertDialog.Builder(this).setTitle("Approve Nabu request?").setMessage("$action\n$target").setNegativeButton("Deny"){_,_->report(job,false,"Denied locally")}
            .setPositiveButton("Approve"){_,_->
                if(!visible||!accepting||prefs.getBoolean("disabled",false)||SystemClock.elapsedRealtime()>deadline){report(job,false,"Approval expired");return@setPositiveButton}
                try {
                    if(action=="screen_snapshot") {
                        screenJob=job;screenDeadline=deadline
                        val manager=getSystemService(MEDIA_PROJECTION_SERVICE) as MediaProjectionManager
                        startActivityForResult(manager.createScreenCaptureIntent(),52)
                    } else if(action=="file_info"||action=="file_share") {
                        fileJob=job;fileDeadline=deadline
                        startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*"), 51)
                    } else if(action in listOf("tap","swipe","type")) {
                        val app=target.substringBefore("|")
                        val data=target.substringAfter("|","")
                        require(app in list(prefs.getString("apps","")!!)&&data.isNotBlank())
                        val i=packageManager.getLaunchIntentForPackage(app)?:error("Target app unavailable")
                        startActivity(i)
                        Handler(Looper.getMainLooper()).postDelayed({
                            if(prefs.getBoolean("disabled",false)||SystemClock.elapsedRealtime()>deadline)report(job,false,"Approval expired")
                            else {
                                val service=CommanderAccessibility.active
                                if(service==null)report(job,false,"Accessibility disabled")
                                else service.performApproved(action,app,data){ok,detail->report(job,ok,detail)}
                            }
                        },1800)
                    } else report(job,true,execute(action,target))
                }catch(e:Exception){report(job,false,e.message?:"Action failed")}
            }.setOnCancelListener{report(job,false,"Denied locally")}.show()
        timer.postDelayed({ if(dialog.isShowing)dialog.cancel() },30_000)
    }
    override fun onActivityResult(requestCode:Int,resultCode:Int,data:Intent?) {
        super.onActivityResult(requestCode,resultCode,data)
        if(requestCode==52){
            val job=screenJob?:return
            if(resultCode!=RESULT_OK||data==null||!accepting||SystemClock.elapsedRealtime()>screenDeadline){screenJob=null;report(job,false,"Screen capture denied or expired");return}
            try {
                val receiver=object:ResultReceiver(timer){override fun onReceiveResult(code:Int, resultData:Bundle?){
                    if(screenJob==null)return
                    val bytes=resultData?.getByteArray("snapshot")
                    if(code!=RESULT_OK||bytes==null||!accepting||SystemClock.elapsedRealtime()>screenDeadline){screenJob=null;report(job,false,"Screen capture cancelled or unavailable");return}
                    pendingSnapshot=bytes;showSnapshotPreview()
                }}
                startForegroundService(Intent(this,DeviceSnapshotService::class.java).putExtra("receiver",receiver).putExtra("consent",data))
            }catch(_:Exception){screenJob=null;report(job,false,"Unable to start approved capture")}
            timer.postDelayed({if(screenJob===job){screenJob=null;pendingSnapshot=null;stopService(Intent(this,DeviceSnapshotService::class.java));report(job,false,"Screen request expired")}},maxOf(0L,screenDeadline-SystemClock.elapsedRealtime()))
            return
        }
        if(requestCode!=51)return
        val job=fileJob?:return
        fileJob=null
        val uri=data?.data
        if(resultCode!=RESULT_OK||uri==null||!accepting||prefs.getBoolean("disabled",false)||SystemClock.elapsedRealtime()>fileDeadline){report(job,false,"File selection cancelled or expired");return}
        try {
            var name="Selected document";var size=-1L
            contentResolver.query(uri,arrayOf(OpenableColumns.DISPLAY_NAME,OpenableColumns.SIZE),null,null,null)?.use { c ->
                if(c.moveToFirst()){if(!c.isNull(0))name=c.getString(0);if(!c.isNull(1))size=c.getLong(1)}
            }
            val cmd=JSONObject(job.getString("path"))
            val safeName=name.replace(Regex("[/\\\\\\r\\n\\u0000]"),"_").take(80).ifBlank{"Document"}
            val mime=contentResolver.getType(uri)?:"unknown"
            if(cmd.optString("action")!="file_share"){
                report(job,true,JSONObject().put("name",safeName).put("size_bytes",size).put("mime",mime).toString());return
            }
            if(size>524288){report(job,false,"File exceeds 512 KiB");return}
            val confirmation=AlertDialog.Builder(this).setTitle("Share selected file with your linked account?")
                .setMessage("$safeName\n$size bytes (if known). Up to 512 KiB; temporary server memory for 10 minutes. Only your linked account can download it.")
                .setNegativeButton("Cancel"){_,_->report(job,false,"File sharing denied")}
                .setPositiveButton("Share"){_,_->
                    if(!visible||!accepting||prefs.getBoolean("disabled",false)||SystemClock.elapsedRealtime()>fileDeadline){report(job,false,"Sharing expired");return@setPositiveButton}
                    worker.execute {
                        try{
                            val bytes=contentResolver.openInputStream(uri)?.use{ input->
                                val output=ByteArrayOutputStream();val buffer=ByteArray(8192)
                                while(true){val n=input.read(buffer);if(n<0)break;if(output.size()+n>524288)error("File exceeds 512 KiB");output.write(buffer,0,n)}
                                output.toByteArray()
                            }?:error("File unavailable")
                            report(job,true,JSONObject().put("name",safeName).put("size_bytes",bytes.size).put("mime",mime).toString(),bytes)
                        }catch(e:Exception){report(job,false,"Unable to share selected file")}
                    }
                }.setOnCancelListener{report(job,false,"File sharing denied")}.show()
            timer.postDelayed({if(confirmation.isShowing)confirmation.cancel()},maxOf(0L,fileDeadline-SystemClock.elapsedRealtime()))
        }catch(e:Exception){report(job,false,"File metadata unavailable")}
    }
    private fun showSnapshotPreview(){
        val job=screenJob?:return
        val bytes=pendingSnapshot?:return
        if(!visible)return
        pendingSnapshot=null
        if(!accepting||SystemClock.elapsedRealtime()>screenDeadline){screenJob=null;report(job,false,"Screen approval expired");return}
        val bitmap=BitmapFactory.decodeByteArray(bytes,0,bytes.size)
        if(bitmap==null){screenJob=null;report(job,false,"Snapshot unavailable");return}
        val image=ImageView(this).apply{setImageBitmap(bitmap);adjustViewBounds=true;maxHeight=720}
        val dialog=AlertDialog.Builder(this).setTitle("Share this exact snapshot?")
            .setMessage("Review the image. Your linked account can download it for 10 minutes. No audio or live stream.")
            .setView(image)
            .setNegativeButton("Discard"){_,_->if(screenJob===job){screenJob=null;report(job,false,"Snapshot discarded")}}
            .setPositiveButton("Share"){_,_->
                if(screenJob!==job)return@setPositiveButton
                screenJob=null
                if(!visible||!accepting||SystemClock.elapsedRealtime()>screenDeadline){report(job,false,"Snapshot sharing expired");return@setPositiveButton}
                report(job,true,JSONObject().put("name","screen-snapshot.jpg").put("size_bytes",bytes.size).put("mime","image/jpeg").toString(),bytes)
            }.setOnCancelListener{if(screenJob===job){screenJob=null;report(job,false,"Snapshot discarded")}}.show()
        timer.postDelayed({if(dialog.isShowing)dialog.cancel()},maxOf(0L,screenDeadline-SystemClock.elapsedRealtime()))
    }
    private fun execute(action:String,target:String):String {
        check(action in capabilities()){"Action disabled"}
        check(!(getSystemService(KEYGUARD_SERVICE) as KeyguardManager).isDeviceLocked){"Unlock the device locally"}
        return when(action) {
            "speak" -> { require(target.isNotBlank()&&target.length<=1024);check(voiceReady);check(voice?.speak(target,TextToSpeech.QUEUE_FLUSH,null,"nabu-"+SystemClock.elapsedRealtime())==TextToSpeech.SUCCESS); "Speech queued on device; playback completion not verified" }
            "status" -> "Android "+Build.VERSION.RELEASE+"; battery "+(getSystemService(BATTERY_SERVICE) as BatteryManager).getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY)+"%"
            "apps" -> list(prefs.getString("apps","")!!).joinToString("\n").ifBlank{"No apps allowlisted"}
            "open_url" -> { val u=Uri.parse(target);require(u.scheme in listOf("https","http")&&!u.host.isNullOrEmpty()&&u.userInfo==null);startActivity(Intent(Intent.ACTION_VIEW,u));"URL handed to Android; page outcome not verified" }
            "open_app" -> { require(target in list(prefs.getString("apps","")!!));val i=packageManager.getLaunchIntentForPackage(target)?:error("App unavailable");startActivity(i);"App launch requested" }
            "volume" -> { val percent=target.toInt();require(percent in 0..100);val a=getSystemService(AUDIO_SERVICE) as AudioManager;val max=a.getStreamMaxVolume(AudioManager.STREAM_MUSIC);a.setStreamVolume(AudioManager.STREAM_MUSIC,(max*percent+50)/100,0);"Media volume readback: "+a.getStreamVolume(AudioManager.STREAM_MUSIC)+"/"+max }
            "notification" -> { require(target.length in 1..1024);val nm=getSystemService(NOTIFICATION_SERVICE) as NotificationManager;nm.createNotificationChannel(NotificationChannel("requests","Nabu requests",NotificationManager.IMPORTANCE_DEFAULT));nm.notify(9,Notification.Builder(this,"requests").setSmallIcon(android.R.drawable.ic_dialog_info).setContentTitle("Nabu Commander").setContentText(target).build());"Notification posted" }
            "tasker_run" -> { require(target in list(prefs.getString("tasks","")!!));sendBroadcast(Intent("net.dinglisch.android.tasker.ACTION_TASK").setPackage("net.dinglisch.android.taskerm").putExtra("task_name",target));"Tasker broadcast submitted; task completion NOT verified" }
            else -> error("Unsupported action")
        }
    }
}
