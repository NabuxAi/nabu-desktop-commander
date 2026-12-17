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
import android.widget.*
import org.json.JSONObject
import org.json.JSONArray
import java.net.URL
import javax.net.ssl.HttpsURLConnection
import java.security.SecureRandom
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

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
        if(active || worker?.isAlive==true || profileList.size>=10)return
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
    @Volatile private var epoch = 0
    @Volatile private var active = false
    @Volatile private var resumed = false
    @Volatile private var connection: HttpsURLConnection? = null
    private var approval: AlertDialog? = null
    private var latch: CountDownLatch? = null
    private var worker: Thread? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        loadProfiles()
        val view = LinearLayout(this).apply { orientation=LinearLayout.VERTICAL; setPadding(32,48,32,32) }
        fun label(t:String) = TextView(this).apply { text=t; textSize=18f; view.addView(this) }
        fun button(t:String, action:()->Unit) = Button(this).apply { text=t; setOnClickListener { action() }; view.addView(this) }
        label("Nabu Android Commander")
        status = label("Disconnected")
        label("Local account profile")
        profilePicker=Spinner(this).apply { view.addView(this) }
        renderProfiles()
        addAccount=button("Add account profile"){showNewAccount()}
        label("Approved Tasker aliases, one per line. Every request requires your confirmation.")
        aliases = EditText(this).apply { setText(prefs.getString("aliases","")); minLines=3; view.addView(this) }
        nativeEnabled = CheckBox(this).apply { text="Allow battery and media volume requests (confirm each action)"; isChecked=prefs.getBoolean("native",false); view.addView(this) }
        button("Grant Tasker permission") { requestPermissions(arrayOf(TASKER_PERMISSION), 10) }
        pair=button("Link account in browser") { startPairing() }
        connect=button("Connect this phone") { startSession() }
        stop=button("Disconnect") { stopSession() }
        label("Keep this screen open to receive commands. Leaving it disconnects this session.")
        setContentView(ScrollView(this).apply { addView(view) })
        profilePicker.onItemSelectedListener=object:AdapterView.OnItemSelectedListener{
            override fun onNothingSelected(parent:AdapterView<*>?){}
            override fun onItemSelected(parent:AdapterView<*>?,view:android.view.View?,position:Int,id:Long){
                if(loadingProfiles)return
                val selected=profileList.getOrNull(position)?.first?:return
                if(selected==profileId)return
                if(active||worker?.isAlive==true){renderProfiles();return}
                profileId=selected
                persistProfiles()
                aliases.setText(prefs.getString("aliases",""))
                nativeEnabled.isChecked=prefs.getBoolean("native",false)
                status.text="Disconnected · select Link account or Connect"
            }
        }
        controls(false)
    }
    override fun onResume(){ super.onResume(); resumed=true }
    override fun onPause(){ resumed=false; stopSession(); super.onPause() }
    private fun controls(running:Boolean){ connect.isEnabled=!running; pair.isEnabled=!running; aliases.isEnabled=!running; nativeEnabled.isEnabled=!running; profilePicker.isEnabled=!running; addAccount.isEnabled=!running&&profileList.size<10; stop.isEnabled=running }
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
        if(active || worker?.isAlive==true)return
        credentials()
        controls(true);status.text="Requesting verification…"
        val current=++epoch
        worker=Thread {
            try {
                val r=JSONObject(post("/v1/agent/register",JSONObject().put("name",(Build.MODEL+" / "+(profileList.firstOrNull{it.first==profileId}?.second?:"Default account")).take(90))))
                val code=r.optString("verify")
                val uri=if(r.optBoolean("linked")) ORIGIN+"/" else {
                    check(code.matches(Regex("^[a-f0-9]{64}$")));ORIGIN+"/#verify="+code
                }
                runOnUiThread { if(resumed && epoch==current){controls(false);status.text="Verify in browser, then return and connect";startActivity(Intent(Intent.ACTION_VIEW,Uri.parse(uri)))} }
            }catch(e:Exception){runOnUiThread { if(epoch==current){controls(false);status.text="Pairing failed. Try again."} }}
        }.also{it.start()}
    }
    private fun stopSession(){
        ++epoch;active=false
        approval?.dismiss();approval=null;latch?.countDown();latch=null
        connection?.disconnect()
        if(::status.isInitialized){ status.text="Disconnected"; controls(false) }
    }
    private fun allowedTasks():Set<String> = aliases.text.toString().lineSequence().map{it.trim()}.filter{it.isNotEmpty()}.toSet()
    private fun hasTaskerPermission()=checkSelfPermission(TASKER_PERMISSION)==PackageManager.PERMISSION_GRANTED
    private fun startSession(){
        if(active||worker?.isAlive==true)return
        val tasks=allowedTasks()
        val native=if(nativeEnabled.isChecked) NATIVE_ACTIONS else emptySet<String>()
        if(tasks.size>50||tasks.any{!ALIAS.matches(it)||it in NATIVE_ACTIONS}){status.text="Use up to 50 valid aliases: letters, numbers, hyphen or underscore";return}
        if(tasks.isNotEmpty()&&!hasTaskerPermission()){status.text="Grant Tasker permission first";return}
        prefs.edit().putString("aliases",aliases.text.toString()).putBoolean("native",nativeEnabled.isChecked).apply()
        val current=++epoch;active=true;controls(true);status.text="Connecting…"
        worker=Thread {
            try {
                val link=JSONObject(post("/v1/agent/link-status"))
                check(link.optBoolean("linked")){"Not linked"}
                while(active&&resumed&&epoch==current){
                    val hb=JSONObject().put("host",Build.MODEL.take(90)).put("os","android")
                        .put("arch",Build.SUPPORTED_ABIS.firstOrNull()?:"unknown").put("exec_enabled",false)
                        .put("file_enabled",false).put("desktop_actions",JSONArray(buildList<String> {
                            if(tasks.isNotEmpty()&&hasTaskerPermission())add("android_tasker")
                            if(native.isNotEmpty())add("android_action")
                        })).put("desktop_apps",JSONArray((tasks+native).toList()))
                    post("/v1/agent/heartbeat",hb)
                    runOnUiThread { if(epoch==current&&active)status.text="Connected · waiting for approved requests" }
                    val raw=post("/v1/agent/poll")
                    if(!active||epoch!=current)break
                    if(raw.trim()=="null")continue
                    val job=JSONObject(raw)
                    val id=job.getString("id")
                    check(id.matches(Regex("^[a-f0-9]{24}$")))
                    val task=job.optString("path")
                    val op=job.optString("operation")
                    val valid=job.optString("device_id")==credentials().first && ((op=="android_tasker" && task in tasks && ALIAS.matches(task))||(op=="android_action" && task in native))
                    val outcome=if(valid)confirmAndDispatch(op,task,current) else null
                    val result=JSONObject().put("exit_code",if(outcome!=null)0 else 1)
                    if(outcome!=null)result.put("stdout",outcome)
                    else result.put("error","Request denied, expired or unavailable")
                    if(active&&epoch==current)post("/v1/agent/result/"+id,result)
                }
            }catch(e:Exception){
                runOnUiThread{if(epoch==current){active=false;controls(false);status.text="Disconnected · check account and network"}}
            }finally{runOnUiThread{if(epoch==current){active=false;controls(false)}}}
        }.also{it.start()}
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
    private fun confirmAndDispatch(op:String,task:String,current:Int):String?{
        val done=CountDownLatch(1);val accepted=java.util.concurrent.atomic.AtomicReference<String?>(null);val deadline=android.os.SystemClock.elapsedRealtime()+45000
        runOnUiThread {
            if(!active||!resumed||epoch!=current){done.countDown();return@runOnUiThread}
            latch=done
            approval=AlertDialog.Builder(this)
                .setTitle("Approve device request?")
                .setMessage((if(op=="android_tasker") "Run Tasker command nabu_"+task else "Execute "+task)+"\nOnly approve actions you recognize.")
                .setPositiveButton("Run"){_,_->
                    if(active&&resumed&&epoch==current&&!(getSystemService(Context.KEYGUARD_SERVICE) as KeyguardManager).isKeyguardLocked&&android.os.SystemClock.elapsedRealtime()<deadline){
                        try {
                            if(op=="android_tasker"){
                                check(hasTaskerPermission())
                                val intent=Intent().setClassName(TASKER,"com.joaomgcd.taskerm.command.ServiceSendCommand").putExtra("command","nabu_"+task)
                                check(startForegroundService(intent)!=null)
                                accepted.set("Handed off to Tasker; task completion not verified")
                            }else if(op=="android_action") accepted.set(runNative(task))
                        }catch(_:Exception){}
                    }
                    done.countDown()
                }.setNegativeButton("Deny"){_,_->done.countDown()}
                .setOnCancelListener{done.countDown()}.show()
        }
        done.await(45,TimeUnit.SECONDS)
        runOnUiThread{approval?.dismiss();approval=null;latch=null}
        return accepted.get()
    }
}
