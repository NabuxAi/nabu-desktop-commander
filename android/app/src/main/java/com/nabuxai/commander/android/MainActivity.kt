package com.nabuxai.commander.android

import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Bundle
import android.os.Build
import android.os.BatteryManager
import android.media.AudioManager
import android.content.Context
import android.app.KeyguardManager
import android.app.NotificationManager
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.provider.OpenableColumns
import android.content.ClipData
import android.widget.*
import org.json.JSONObject
import org.json.JSONArray
import java.net.URL
import javax.net.ssl.HttpsURLConnection
import java.security.SecureRandom

private const val ORIGIN = "https://link.nabuxai.com"
private const val TASKER = "net.dinglisch.android.taskerm"
private const val TASKER_PERMISSION = "net.dinglisch.android.tasker.PERMISSION_SEND_COMMAND"
private val NATIVE_ACTIONS = setOf("battery_status","media_volume_up","media_volume_down","media_mute","media_unmute")
private val ALIAS = Regex("^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$")

class MainActivity : Activity() {
    private val accountStore by lazy { getSharedPreferences("local_profiles", MODE_PRIVATE) }
    private var profileId = "default"
    private val prefs get() = getSharedPreferences(if(profileId=="default") "device" else "device_"+profileId, MODE_PRIVATE)
    private val profileList = mutableListOf<Pair<String,String>>()
    private lateinit var profilePicker: Spinner
    private lateinit var addAccount: Button
    private var loadingProfiles = false
    private fun loadProfiles() {
        profileList.clear()
        profileList.add("default" to "Default account")
        val saved=JSONArray(accountStore.getString("profiles","[]"))
        for(i in 0 until saved.length()){
            val item=saved.getJSONObject(i)
            val id=item.getString("id")
            if(id.matches(Regex("^[a-f0-9]{32}$")))profileList.add(id to item.getString("label"))
        }
        profileId=accountStore.getString("active","default")?.takeIf{ id->profileList.any{it.first==id} }?:"default"
    }
    private fun persistProfiles(){
        val list=JSONArray()
        profileList.filter{it.first!="default"}.forEach{list.put(JSONObject().put("id",it.first).put("label",it.second))}
        check(accountStore.edit().putString("profiles",list.toString()).putString("active",profileId).commit())
    }
    private fun renderProfiles(){
        loadingProfiles=true
        profilePicker.adapter=ArrayAdapter(this,android.R.layout.simple_spinner_dropdown_item,profileList.map{it.second})
        profilePicker.setSelection(profileList.indexOfFirst{it.first==profileId}.coerceAtLeast(0),false)
        loadingProfiles=false
    }
    private fun showNewAccount(){
        if(ConnectionService.active() || active || worker?.isAlive==true || profileList.size>=10)return
        val name=EditText(this).apply{hint="Personal or work"}
        AlertDialog.Builder(this).setTitle("Add local account profile").setView(name)
            .setPositiveButton("Add"){_,_->
                val label=name.text.toString().trim()
                if(label.isNotEmpty()&&label.length<=60&&profileList.none{it.second.equals(label,true)}){
                    profileList.add(randomHex(16) to label)
                    persistProfiles()
                    renderProfiles()
                    status.text="Profile created. Select it, then verify the intended NabuAuth account."
                }
            }.setNegativeButton("Cancel",null).show()
    }
    private lateinit var status: TextView
    private lateinit var aliases: EditText
    private lateinit var connect: Button
    private lateinit var pair: Button
    private lateinit var stop: Button
    private lateinit var nativeEnabled: CheckBox
    private lateinit var fileEnabled:CheckBox
    private var selectedDocument:Uri?=null
    private lateinit var documentStatus:TextView
    private lateinit var shareDocument:Button
    private var updateReady:AndroidUpdater.Ready?=null
    private var checkingUpdate=false
    private lateinit var updateStatus:TextView
    private lateinit var installUpdate:Button
    private var captureProfile:String?=null
    private var liveProfile:String?=null
    private var liveConnection:ConnectionService?=null
    private var savingPreview:ScreenSnapshotService.Preview?=null
    private data class Incoming(val profile:String,val service:ConnectionService,val client:AndroidInbox,val item:AndroidInbox.Item)
    private var incoming:Incoming?=null
    private var inboxBusy=false
    @Volatile private var epoch = 0
    @Volatile private var active = false
    @Volatile private var resumed = false
    @Volatile private var connection: HttpsURLConnection? = null
    private var approval: AlertDialog? = null
    private var shown: ConnectionService.Request?=null
    private val ui=Handler(Looper.getMainLooper())
    private val tick=object:Runnable{
        override fun run(){
            refreshConnection()
            if(resumed)ui.postDelayed(this,300)
        }
    }
    private var worker: Thread? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        loadProfiles()
        val view = LinearLayout(this).apply { orientation=LinearLayout.VERTICAL; setPadding(dp(20),dp(20),dp(20),dp(32)) }
        fun label(t:String) = TextView(this).apply {
            text=t; textSize=15f; setTextColor(0xff493f63.toInt())
            setPadding(0,dp(4),0,dp(6)); view.addView(this)
        }
        fun button(t:String, action:()->Unit) = Button(this).apply {
            text=t; styleAction(); setOnClickListener { action() }; view.addView(this)
        }
        label("Nabu Commander").apply { textSize=28f; setTypeface(typeface,android.graphics.Typeface.BOLD) }
        label("Android  ·  "+BuildConfig.VERSION_NAME)
        status = label(ConnectionService.lastStatus).apply { textSize=18f; setTextColor(0xff5531a5.toInt()) }
        profilePicker=Spinner(this).apply { minimumHeight=dp(48); contentDescription="Account profile"; view.addView(this) }
        renderProfiles()
        pair=button("Link account in browser") { startPairing() }
        connect=button("Connect this phone") { startSession() }.apply { styleAction(true) }
        stop=button("Disconnect") { stopSession() }
        label("Confirm your account in the browser, then return here to connect. Keep notifications enabled. Each action needs your approval.")
        addAccount=button("Add account profile"){showNewAccount()}
        view.section("Tools")
        button("Nabu Pilot · نقاشی و فرمان صوتی") { startActivity(Intent(this, PilotActivity::class.java)) }
        button(getString(R.string.quick_sketch)) {
            startActivity(Intent(this, PilotActivity::class.java).putExtra(PilotActivity.SIMPLE, true))
        }
        button("Open device controls") { startActivity(Intent(this, DeviceControlsActivity::class.java)) }
        label("Device controls use a separate foreground link. Review the device name before confirming it.")
        view.section("Connection permissions")
        label("Choose before connecting. With no actions selected the phone sends its online status only.")
        nativeEnabled = CheckBox(this).apply { text="Battery and media volume requests"; isChecked=prefs.getBoolean("native",false); view.addView(this) }
        fileEnabled=CheckBox(this).apply{text="Selected files up to 128 KiB";isChecked=prefs.getBoolean("selected_file",false);view.addView(this)}
        aliases = EditText(this).apply { hint="Optional Tasker aliases, one per line"; setText(prefs.getString("aliases","")); minLines=2; view.addView(this) }
        button("Grant Tasker permission") { requestPermissions(arrayOf(TASKER_PERMISSION), 10) }
        view.section("Local files")
        label("Select only the file you want to share.")
        documentStatus=label("No file selected")
        button("Choose file"){chooseDocument()}
        shareDocument=button("Review and share selected file"){shareSelectedDocument()}
        shareDocument.isEnabled=false
        button("Clear selected file"){clearDocument()}
        button("Check incoming files"){checkInbox()}
        view.section("Screen snapshot")
        label("Review locally before sharing.")
        button("Capture with Android consent"){requestSnapshot()}
        button("Preview or save snapshot"){previewSnapshot()}
        button("Discard snapshot"){ScreenSnapshotService.clear();savingPreview=null}
        view.section("Live preview")
        label("Your paired account only · 60 seconds")
        button("Start live preview with consent"){requestLivePreview()}
        button("Stop live preview"){stopService(Intent(this,LivePreviewService::class.java))}
        view.section("Software updates")
        updateStatus=label(if(BuildConfig.ANDROID_OTA_PUBLIC_KEY.isEmpty())"Use your distribution channel for updates." else "Check for a signed APK update")
        val checkButton=button("Check and download signed update"){checkUpdate()}
        installUpdate=button("Install verified update"){installVerifiedUpdate()}
        installUpdate.isEnabled=false
        if (BuildConfig.ANDROID_OTA_PUBLIC_KEY.isEmpty()) {
            checkButton.visibility=android.view.View.GONE
            installUpdate.visibility=android.view.View.GONE
        }
        setContentView(ScrollView(this).apply { addView(view); respectBars() })
        profilePicker.onItemSelectedListener=object:AdapterView.OnItemSelectedListener{
            override fun onNothingSelected(parent:AdapterView<*>?){}
            override fun onItemSelected(parent:AdapterView<*>?,view:android.view.View?,position:Int,id:Long){
                if(loadingProfiles)return
                val selected=profileList.getOrNull(position)?.first?:return
                if(selected==profileId)return
                if(ConnectionService.active()||active||worker?.isAlive==true){renderProfiles();return}
                profileId=selected
                ScreenSnapshotService.clear();savingPreview=null
                clearDocument()
                persistProfiles()
                aliases.setText(prefs.getString("aliases",""))
                nativeEnabled.isChecked=prefs.getBoolean("native",false);fileEnabled.isChecked=prefs.getBoolean("selected_file",false)
                status.text="Disconnected · select Link account or Connect"
            }
        }
        controls(ConnectionService.active())
    }
    override fun onResume(){super.onResume();resumed=true;ui.removeCallbacks(tick);ui.post(tick)}
    override fun onPause(){
        resumed=false;ui.removeCallbacks(tick)
        approval?.dismiss();approval=null;shown=null
        // Leaving the Activity does not stop the explicitly started foreground service.
        if(active){++epoch;active=false;connection?.disconnect()}
        super.onPause()
    }
    private fun refreshConnection(){
        val service=ConnectionService.current
        if(service!=null&&service.profile!=profileId){
            profileId=service.profile;ScreenSnapshotService.clear();savingPreview=null;clearDocument();persistProfiles();renderProfiles()
            aliases.setText(prefs.getString("aliases",""));nativeEnabled.isChecked=prefs.getBoolean("native",false);fileEnabled.isChecked=prefs.getBoolean("selected_file",false)
        }
        if(ConnectionService.active()){
            controls(true)
            status.text=ConnectionService.lastStatus
        }else if(!active&&worker?.isAlive!=true){
            controls(false)
            if(status.text.toString().startsWith("Connected")||status.text.toString().startsWith("Connecting")||status.text.toString().startsWith("Request pending")||status.text.toString().startsWith("Disconnecting"))status.text=ConnectionService.lastStatus
        }
        val pending=service?.pending
        if(pending!==shown|| (pending!=null&&SystemClock.elapsedRealtime()>=pending.expires)){
            approval?.dismiss();approval=null;shown=null
            if(pending!=null&&SystemClock.elapsedRealtime()<pending.expires&&resumed&&!(getSystemService(Context.KEYGUARD_SERVICE) as KeyguardManager).isKeyguardLocked)showApproval(service,pending)
        }
    }
    private fun controls(running:Boolean){
        connect.visibility=if(running) android.view.View.GONE else android.view.View.VISIBLE
        stop.visibility=if(running) android.view.View.VISIBLE else android.view.View.GONE
        pair.alpha=if(running) 0.5f else 1f
        connect.isEnabled=!running; pair.isEnabled=!running; aliases.isEnabled=!running; nativeEnabled.isEnabled=!running;fileEnabled.isEnabled=!running; profilePicker.isEnabled=!running; addAccount.isEnabled=!running&&profileList.size<10; stop.isEnabled=running }
    private fun randomHex(n:Int):String = ByteArray(n).also { SecureRandom().nextBytes(it) }.joinToString("") { "%02x".format(it.toInt() and 255) }
    private fun credentials():Pair<String,String>{
        val id=prefs.getString("id",null)
        val key=prefs.getString("token",null)
        if(id!=null && key!=null)return Pair(id,key)
        val newId=randomHex(12);val newKey=randomHex(32)
        check(prefs.edit().putString("id",newId).putString("token",newKey).commit())
        return Pair(newId,newKey)
    }
    private fun post(path:String, data:JSONObject?=null):String {
        val (id,key)=credentials()
        val conn=URL(ORIGIN+path).openConnection() as HttpsURLConnection
        connection=conn
        try {
            conn.instanceFollowRedirects=false
            conn.requestMethod="POST";conn.connectTimeout=8000;conn.readTimeout=26000
            conn.setRequestProperty("X-Device-ID",id)
            conn.setRequestProperty("Authorization","Bearer "+key)
            conn.setRequestProperty("Content-Type","application/json")
            if(data!=null){conn.doOutput=true;conn.outputStream.use { it.write(data.toString().toByteArray(Charsets.UTF_8)) }}
            val code=conn.responseCode
            if(code !in 200..299)throw IllegalStateException("Gateway HTTP "+code)
            return conn.inputStream.bufferedReader().use { it.readText() }
        } finally { conn.disconnect();if(connection===conn)connection=null }
    }
    private fun startPairing(){
        if(ConnectionService.active() || active || worker?.isAlive==true)return
        credentials()
        active=true;controls(true);status.text="Requesting verification…"
        val current=++epoch
        worker=Thread {
            try {
                val r=JSONObject(post("/v1/agent/register",JSONObject().put("name",(Build.MODEL+" / "+(profileList.firstOrNull{it.first==profileId}?.second?:"Default account")).take(90))))
                val code=r.optString("verify")
                if (r.optBoolean("linked")) {
                    runOnUiThread { if (resumed && epoch==current) {
                        active=false; controls(false); status.text="Already linked. Tap Connect this phone."
                    } }
                    return@Thread
                }
                val uri=run {
                    check(code.matches(Regex("^[a-f0-9]{64}$")));ORIGIN+"/connect#verify="+code
                }
                runOnUiThread { if(resumed && epoch==current){active=false;controls(false);status.text="Verify in browser, then return and connect";try { startActivity(Intent(Intent.ACTION_VIEW,Uri.parse(uri))) } catch (_:android.content.ActivityNotFoundException) { status.text="Install a browser to verify your account." }} }
            }catch(e:Exception){runOnUiThread { if(epoch==current){active=false;controls(false);status.text="Pairing failed. Try again."} }}
        }.also{it.start()}
    }
    private fun stopSession(){
        incoming=null
        liveProfile=null;liveConnection=null;stopService(Intent(this,LivePreviewService::class.java))
        ++epoch;active=false
        approval?.dismiss();approval=null;shown=null
        connection?.disconnect()
        ConnectionService.current?.requestStop()
        if(ConnectionService.starting)startService(Intent(this,ConnectionService::class.java).setAction(ConnectionService.STOP))
        status.text=if(ConnectionService.active())"Disconnecting" else "Disconnected"
        controls(ConnectionService.active())
    }
    private fun allowedTasks():Set<String> = aliases.text.toString().lineSequence().map{it.trim()}.filter{it.isNotEmpty()}.toSet()
    private fun hasTaskerPermission()=checkSelfPermission(TASKER_PERMISSION)==PackageManager.PERMISSION_GRANTED
    override fun onRequestPermissionsResult(code:Int, names:Array<out String>, results:IntArray) {
        super.onRequestPermissionsResult(code,names,results)
        if (code==11) {
            status.text=if (results.firstOrNull()==PackageManager.PERMISSION_GRANTED)
                "Notifications enabled. Tap Connect this phone." else "Notifications are required for the visible connection."
        }
    }
    private fun startSession(){
        if(ConnectionService.active()||active||worker?.isAlive==true)return
        val tasks=allowedTasks()
        if(tasks.size>50||tasks.any{!ALIAS.matches(it)||it in NATIVE_ACTIONS||it=="selected_document"}){status.text="Use up to 50 valid aliases: letters, numbers, hyphen or underscore";return}
        if(tasks.isNotEmpty()&&!hasTaskerPermission()){status.text="Grant Tasker permission first";return}
        if(Build.VERSION.SDK_INT>=33&&checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS)!=PackageManager.PERMISSION_GRANTED){
            requestPermissions(arrayOf(android.Manifest.permission.POST_NOTIFICATIONS),11);status.text="Allow notifications, then tap Connect again";return
        }
        if(!getSystemService(NotificationManager::class.java).areNotificationsEnabled()){status.text="Enable connection notifications first";return}
        if(!prefs.edit().putString("aliases",aliases.text.toString()).putBoolean("native",nativeEnabled.isChecked).putBoolean("selected_file",fileEnabled.isChecked).commit()){status.text="Cannot save profile";return}
        credentials()
        ConnectionService.starting=true
        ConnectionService.lastStatus="Connecting"
        controls(true);status.text="Connecting…"
        try{startForegroundService(Intent(this,ConnectionService::class.java).setAction(ConnectionService.START).putExtra("profile",profileId))}
        catch(_:Exception){ConnectionService.starting=false;controls(false);status.text="Cannot start foreground connection"}
    }
    private fun inboxAllowed():Boolean=resumed&&!(getSystemService(Context.KEYGUARD_SERVICE) as KeyguardManager).isKeyguardLocked
    private fun checkInbox(){
        if(inboxBusy||incoming!=null)return
        val service=ConnectionService.current?:run{status.text="Connect this phone first";return}
        if(!inboxAllowed()||service.profile!=profileId||!fileEnabled.isChecked){status.text="Enable selected-file requests and connect";return}
        val (id,key)=credentials()
        val client=AndroidInbox(id,key);val selected=profileId
        inboxBusy=true
        Thread{
            try{
                val item=client.peek()
                runOnUiThread{
                    inboxBusy=false
                    if(isFinishing||isDestroyed||!inboxAllowed()||profileId!=selected||ConnectionService.current!==service)return@runOnUiThread
                    if(item==null){status.text="No incoming file";return@runOnUiThread}
                    AlertDialog.Builder(this).setTitle("Receive selected file?")
                        .setMessage(item.name+" · "+item.size+" bytes. Choose a destination yourself. File contents will not be opened or executed.")
                        .setPositiveButton("Choose save location"){_,_->
                            if(!inboxAllowed()||profileId!=selected||ConnectionService.current!==service)return@setPositiveButton
                            incoming=Incoming(selected,service,client,item)
                            try{startActivityForResult(Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("application/octet-stream").putExtra(Intent.EXTRA_TITLE,item.name),47)}
                            catch(_:Exception){incoming=null;status.text="Unable to open save picker"}
                        }.setNegativeButton("Cancel",null).show()
                }
            }catch(_:Exception){runOnUiThread{inboxBusy=false;status.text="Unable to check inbox"}}
        }.start()
    }
    private fun saveInbox(data:Intent?,resultCode:Int){
        val transfer=incoming;incoming=null
        val uri=data?.data
        if(transfer==null||resultCode!=RESULT_OK||uri==null||uri.scheme!="content"||transfer.profile!=profileId||ConnectionService.current!==transfer.service||(getSystemService(Context.KEYGUARD_SERVICE) as KeyguardManager).isKeyguardLocked)return
        inboxBusy=true
        Thread{
            var saved=false
            try{
                val bytes=transfer.client.fetch(transfer.item)
                check(ConnectionService.current===transfer.service&&!(getSystemService(Context.KEYGUARD_SERVICE) as KeyguardManager).isKeyguardLocked)
                contentResolver.openOutputStream(uri,"w")?.use{it.write(bytes)}?:error("Unable to open destination")
                saved=true
                val removed=transfer.client.acknowledge(transfer.item)
                runOnUiThread{status.text=if(removed)"File saved; inbox cleared" else "File saved; inbox acknowledgement unavailable"}
            }catch(_:Exception){runOnUiThread{status.text=if(saved)"File saved; inbox acknowledgement unavailable" else "File not saved"}}
            finally{runOnUiThread{inboxBusy=false}}
        }.start()
    }
    private fun requestLivePreview(){
        val service=ConnectionService.current?:run{status.text="Connect this phone first";return}
        if(service.profile!=profileId||!inboxAllowed()||LivePreviewService.running||ScreenSnapshotService.running||!ConnectionService.lastStatus.startsWith("Connected"))return
        AlertDialog.Builder(this).setTitle("Share your screen for 60 seconds?")
            .setMessage("Anyone signed into this paired account can view the preview. Choose the app to share in the Android system dialog. Avoid private information. A visible notification lets you stop. No audio or recording.")
            .setPositiveButton("Continue to Android consent"){_,_->
                if(!inboxAllowed()||ConnectionService.current!==service||service.profile!=profileId)return@setPositiveButton
                liveProfile=profileId;liveConnection=service
                try{startActivityForResult(getSystemService(android.media.projection.MediaProjectionManager::class.java).createScreenCaptureIntent(),48)}
                catch(_:Exception){liveProfile=null;liveConnection=null;status.text="Live preview unavailable"}
            }.setNegativeButton("Cancel",null).show()
    }
    private fun requestSnapshot(){
        if(ScreenSnapshotService.running||LivePreviewService.running){status.text="Screen capture already running";return}
        if(Build.VERSION.SDK_INT>=33&&checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS)!=PackageManager.PERMISSION_GRANTED){
            requestPermissions(arrayOf(android.Manifest.permission.POST_NOTIFICATIONS),11);return
        }
        if(!getSystemService(NotificationManager::class.java).areNotificationsEnabled())return
        captureProfile=profileId;ScreenSnapshotService.clear()
        try{startActivityForResult(getSystemService(android.media.projection.MediaProjectionManager::class.java).createScreenCaptureIntent(),45)}
        catch(_:Exception){status.text="Screen capture unavailable"}
    }
    private fun previewSnapshot(){
        val p=ScreenSnapshotService.current(profileId)?:run{status.text="No current screen preview";return}
        val bitmap=android.graphics.BitmapFactory.decodeByteArray(p.jpeg,0,p.jpeg.size)?:return
        val image=ImageView(this).apply{setImageBitmap(bitmap);adjustViewBounds=true}
        AlertDialog.Builder(this).setTitle("Review screen image").setView(image)
            .setMessage("This image has not been uploaded. Save it only if you want to share it.")
            .setPositiveButton("Save with file picker"){_,_->
                if(ScreenSnapshotService.current(profileId)!==p)return@setPositiveButton
                savingPreview=p
                startActivityForResult(Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("image/jpeg").putExtra(Intent.EXTRA_TITLE,"nabu-screen.jpg"),46)
            }.setNegativeButton("Close",null).show()
    }
    private fun checkUpdate(){
        if(checkingUpdate||ConnectionService.active()||active){updateStatus.text="Disconnect before checking updates";return}
        if(BuildConfig.ANDROID_OTA_PUBLIC_KEY.isEmpty()){updateStatus.text="OTA signing key not configured in this build";return}
        checkingUpdate=true;updateReady=null;installUpdate.isEnabled=false;updateStatus.text="Checking signed release…"
        Thread{
            val ready=try{AndroidUpdater.fetch(this)}catch(_:Exception){null}
            runOnUiThread{
                checkingUpdate=false
                if(isFinishing||isDestroyed)return@runOnUiThread
                updateReady=ready;installUpdate.isEnabled=ready!=null
                updateStatus.text=if(ready!=null)"Verified update "+ready.version+" ready" else "No verified update available or verification failed"
            }
        }.start()
    }
    private fun installVerifiedUpdate(){
        val ready=updateReady?:return
        if(ConnectionService.active()||active||!ready.file.isFile||System.currentTimeMillis()/1000>=ready.expires){updateStatus.text="Disconnect and check for updates again";return}
        if(!packageManager.canRequestPackageInstalls()){
            AlertDialog.Builder(this).setTitle("Allow APK installation?")
                .setMessage("Android must permit this app to request an installation. Only enable it if you trust this distribution channel.")
                .setPositiveButton("Open Android settings"){_,_->startActivity(Intent(android.provider.Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,Uri.parse("package:"+packageName)))}
                .setNegativeButton("Cancel",null).show();return
        }
        AlertDialog.Builder(this).setTitle("Install verified version "+ready.version+"?")
            .setMessage("Android will ask for final installation confirmation.")
            .setPositiveButton("Open installer"){_,_->
                if(ConnectionService.active()||System.currentTimeMillis()/1000>=ready.expires)return@setPositiveButton
                try{
                    val uri=Uri.parse("content://"+packageName+".updates/verified-update.apk")
                    startActivity(Intent(Intent.ACTION_VIEW).setDataAndType(uri,"application/vnd.android.package-archive").addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION))
                }catch(_:Exception){updateStatus.text="Android installer unavailable"}
            }.setNegativeButton("Cancel",null).show()
    }
    private fun chooseDocument(){
        // ACTION_OPEN_DOCUMENT grants only the selected document, not a directory.
        val intent=Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*")
            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        try{startActivityForResult(intent,44)}catch(_:Exception){documentStatus.text="No system file picker available"}
    }
    @Deprecated("Legacy activity result API retained for minimal native preview")
    override fun onActivityResult(requestCode:Int,resultCode:Int,data:Intent?){
        super.onActivityResult(requestCode,resultCode,data)
        if(requestCode==48){
            val selected=liveProfile;val service=liveConnection;liveProfile=null;liveConnection=null
            if(resultCode==RESULT_OK&&data!=null&&selected==profileId&&service!=null&&ConnectionService.current===service&&!(getSystemService(Context.KEYGUARD_SERVICE) as KeyguardManager).isKeyguardLocked&&!LivePreviewService.running&&!ScreenSnapshotService.running){
                try{startForegroundService(Intent(this,LivePreviewService::class.java).setAction("START").putExtra("profile",profileId).putExtra("consent",data))}
                catch(_:Exception){status.text="Unable to start live preview"}
            }
            return
        }
        if(requestCode==47){saveInbox(data,resultCode);return}
        if(requestCode==45){
            val chosen=captureProfile;captureProfile=null
            if(resultCode==RESULT_OK&&data!=null&&chosen==profileId&&!ScreenSnapshotService.running){
                try{startForegroundService(Intent(this,ScreenSnapshotService::class.java).setAction("CAPTURE").putExtra("profile",profileId).putExtra("consent",data))}
                catch(_:Exception){status.text="Unable to start screen capture"}
            }
            return
        }
        if(requestCode==46){
            val p=savingPreview;savingPreview=null
            val dest=data?.data
            if(resultCode==RESULT_OK&&p!=null&&p.profile==profileId&&dest!=null&&dest.scheme=="content"&&ScreenSnapshotService.current(profileId)===p){
                Thread{try{contentResolver.openOutputStream(dest)?.use{it.write(p.jpeg)}?:error("No destination");runOnUiThread{status.text="Snapshot saved locally"}}catch(_:Exception){runOnUiThread{status.text="Unable to save snapshot"}}}.start()
            }
            return
        }
        if(requestCode!=44||resultCode!=RESULT_OK)return
        val uri=data?.data?:return
        if(uri.scheme!="content")return
        clearDocument()
        try{
            var name="Selected file";var size:Long?=null
            contentResolver.query(uri,arrayOf(OpenableColumns.DISPLAY_NAME,OpenableColumns.SIZE),null,null,null)?.use{c->
                if(c.moveToFirst()){
                    val n=c.getColumnIndex(OpenableColumns.DISPLAY_NAME);val z=c.getColumnIndex(OpenableColumns.SIZE)
                    if(n>=0&&!c.isNull(n))name=c.getString(n).take(160)
                    if(z>=0&&!c.isNull(z))size=c.getLong(z)
                }
            }
            selectedDocument=uri
            documentStatus.text=name+" · "+(size?.let{"$it bytes"}?:"size unavailable")
            shareDocument.isEnabled=true
        }catch(_:Exception){documentStatus.text="Cannot access selected file"}
    }
    private fun clearDocument(){
        selectedDocument=null
        if(::documentStatus.isInitialized)documentStatus.text="No file selected"
        if(::shareDocument.isInitialized)shareDocument.isEnabled=false
    }
    private fun shareSelectedDocument(){
        val uri=selectedDocument?:return
        AlertDialog.Builder(this).setTitle("Share selected file?")
            .setMessage("Only the file shown here will be shared. Choose the receiving app yourself. Nothing is uploaded to Commander.")
            .setPositiveButton("Choose app"){_,_->
                if(selectedDocument!=uri)return@setPositiveButton
                try{
                    val intent=Intent(Intent.ACTION_SEND).setType(contentResolver.getType(uri)?:"application/octet-stream")
                        .putExtra(Intent.EXTRA_STREAM,uri).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                    intent.clipData=ClipData.newUri(contentResolver,"Selected file",uri)
                    startActivity(Intent.createChooser(intent,"Share selected file"))
                }catch(_:Exception){documentStatus.text="Cannot share selected file"}
            }.setNegativeButton("Cancel",null).show()
    }
    private fun runNative(action:String):String {
        if(action=="battery_status"){
            val b=getSystemService(Context.BATTERY_SERVICE) as BatteryManager
            val level=b.getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY)
            check(level in 0..100)
            return JSONObject().put("battery_percent",level).put("charging",b.isCharging).toString()
        }
        val audio=getSystemService(Context.AUDIO_SERVICE) as AudioManager
        val stream=AudioManager.STREAM_MUSIC
        val direction=when(action){
            "media_volume_up"->AudioManager.ADJUST_RAISE
            "media_volume_down"->AudioManager.ADJUST_LOWER
            "media_mute"->AudioManager.ADJUST_MUTE
            "media_unmute"->AudioManager.ADJUST_UNMUTE
            else->error("Not approved")
        }
        check(!audio.isVolumeFixed)
        audio.adjustStreamVolume(stream,direction,0)
        val muted=audio.isStreamMute(stream)
        if(action=="media_mute")check(muted)
        if(action=="media_unmute")check(!muted)
        return JSONObject().put("media_volume",audio.getStreamVolume(stream)).put("maximum",audio.getStreamMaxVolume(stream)).put("muted",muted).toString()
    }
    private fun showApproval(service:ConnectionService,request:ConnectionService.Request){
        shown=request
        val approvedUri=if(request.op=="android_file")selectedDocument else null
        if(request.op=="android_file"&&approvedUri==null){request.deny();status.text="Choose a file before requesting transfer";return}
        approval=AlertDialog.Builder(this)
            .setTitle("Approve device request?")
            .setMessage((if(request.op=="android_file") "Send "+documentStatus.text+" to your paired Commander workspace? Temporary server memory: 10 minutes." else if(request.op=="android_tasker") "Run Tasker command nabu_"+request.task else "Execute "+request.task)+"\nOnly approve actions you recognize.")
            .setPositiveButton("Run"){_,_->
                if(resumed&&ConnectionService.current===service&&service.profile==profileId&&service.pending===request&&!(getSystemService(Context.KEYGUARD_SERVICE) as KeyguardManager).isKeyguardLocked&&getSystemService(NotificationManager::class.java).areNotificationsEnabled()){
                    request.decide{
                        if(request.op=="android_tasker"){
                            check(hasTaskerPermission())
                            val intent=Intent().setClassName(TASKER,"com.joaomgcd.taskerm.command.ServiceSendCommand").putExtra("command",if(request.task.startsWith("ack_")) "nabu_"+request.task+"=:="+request.id+"=:="+request.prepareAck() else "nabu_"+request.task)
                            check(startForegroundService(intent)!=null)
                            "Handed off to Tasker; task completion not verified"
                        }else if(request.op=="android_action")runNative(request.task) else if(request.op=="android_file"&&approvedUri!=null&&selectedDocument==approvedUri){request.fileUri=approvedUri; "Selected file approved"}else null
                    }
                }else request.deny()
            }.setNegativeButton("Deny"){_,_->request.deny()}
            .setOnCancelListener{request.deny()}.show()
    }
}
