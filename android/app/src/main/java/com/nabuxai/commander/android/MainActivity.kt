package com.nabuxai.commander.android

import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Bundle
import android.os.Build
import android.widget.*
import org.json.JSONObject
import org.json.JSONArray
import java.net.URL
import javax.net.ssl.HttpsURLConnection
import java.security.SecureRandom
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

private const val ORIGIN = "https://link.nabuxai.com"
private const val TASKER = "net.dinglisch.android.taskerm"
private const val TASKER_PERMISSION = "net.dinglisch.android.tasker.PERMISSION_SEND_COMMAND"
private val ALIAS = Regex("^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$")

class MainActivity : Activity() {
    private val prefs by lazy { getSharedPreferences("device", MODE_PRIVATE) }
    private lateinit var status: TextView
    private lateinit var aliases: EditText
    private lateinit var connect: Button
    private lateinit var pair: Button
    private lateinit var stop: Button
    @Volatile private var epoch = 0
    @Volatile private var active = false
    @Volatile private var resumed = false
    @Volatile private var connection: HttpsURLConnection? = null
    private var approval: AlertDialog? = null
    private var latch: CountDownLatch? = null
    private var worker: Thread? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val view = LinearLayout(this).apply { orientation=LinearLayout.VERTICAL; setPadding(32,48,32,32) }
        fun label(t:String) = TextView(this).apply { text=t; textSize=18f; view.addView(this) }
        fun button(t:String, action:()->Unit) = Button(this).apply { text=t; setOnClickListener { action() }; view.addView(this) }
        label("Nabu Android Commander")
        status = label("Disconnected")
        label("Approved Tasker aliases, one per line. Every request requires your confirmation.")
        aliases = EditText(this).apply { setText(prefs.getString("aliases","")); minLines=3; view.addView(this) }
        button("Grant Tasker permission") { requestPermissions(arrayOf(TASKER_PERMISSION), 10) }
        pair=button("Link account in browser") { startPairing() }
        connect=button("Connect this phone") { startSession() }
        stop=button("Disconnect") { stopSession() }
        label("Keep this screen open to receive commands. Leaving it disconnects this session.")
        setContentView(ScrollView(this).apply { addView(view) })
        controls(false)
    }
    override fun onResume(){ super.onResume(); resumed=true }
    override fun onPause(){ resumed=false; stopSession(); super.onPause() }
    private fun controls(running:Boolean){ connect.isEnabled=!running; pair.isEnabled=!running; aliases.isEnabled=!running; stop.isEnabled=running }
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
                val r=JSONObject(post("/v1/agent/register",JSONObject().put("name",Build.MODEL.take(90))))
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
        if(tasks.size>50||tasks.any{!ALIAS.matches(it)}){status.text="Use up to 50 valid aliases: letters, numbers, hyphen or underscore";return}
        if(tasks.isNotEmpty()&&!hasTaskerPermission()){status.text="Grant Tasker permission first";return}
        prefs.edit().putString("aliases",aliases.text.toString()).apply()
        val current=++epoch;active=true;controls(true);status.text="Connecting…"
        worker=Thread {
            try {
                val link=JSONObject(post("/v1/agent/link-status"))
                check(link.optBoolean("linked")){"Not linked"}
                while(active&&resumed&&epoch==current){
                    val hb=JSONObject().put("host",Build.MODEL.take(90)).put("os","android")
                        .put("arch",Build.SUPPORTED_ABIS.firstOrNull()?:"unknown").put("exec_enabled",false)
                        .put("file_enabled",false).put("desktop_actions",JSONArray(if(tasks.isNotEmpty()&&hasTaskerPermission()) listOf("android_tasker") else emptyList<String>()))
                        .put("desktop_apps",JSONArray(tasks.toList()))
                    post("/v1/agent/heartbeat",hb)
                    runOnUiThread { if(epoch==current&&active)status.text="Connected · waiting for approved requests" }
                    val raw=post("/v1/agent/poll")
                    if(!active||epoch!=current)break
                    if(raw.trim()=="null")continue
                    val job=JSONObject(raw)
                    val id=job.getString("id")
                    check(id.matches(Regex("^[a-f0-9]{24}$")))
                    val task=job.optString("path")
                    val valid=job.optString("device_id")==credentials().first && job.optString("operation")=="android_tasker" && task in tasks && ALIAS.matches(task)
                    val dispatched=valid&&confirmAndDispatch(task,current)
                    val result=JSONObject().put("exit_code",if(dispatched)0 else 1)
                    if(dispatched)result.put("stdout","Handed off to Tasker; task completion not verified")
                    else result.put("error","Request denied, expired or unavailable")
                    if(active&&epoch==current)post("/v1/agent/result/"+id,result)
                }
            }catch(e:Exception){
                runOnUiThread{if(epoch==current){active=false;controls(false);status.text="Disconnected · check account and network"}}
            }finally{runOnUiThread{if(epoch==current){active=false;controls(false)}}}
        }.also{it.start()}
    }
    private fun confirmAndDispatch(task:String,current:Int):Boolean{
        val done=CountDownLatch(1);val accepted=AtomicBoolean(false);val deadline=android.os.SystemClock.elapsedRealtime()+45000
        runOnUiThread {
            if(!active||!resumed||epoch!=current){done.countDown();return@runOnUiThread}
            latch=done
            approval=AlertDialog.Builder(this)
                .setTitle("Approve Tasker request?")
                .setMessage("Run your locally configured Tasker command: nabu_"+task+"\nOnly approve actions you recognize.")
                .setPositiveButton("Run"){_,_->
                    if(active&&resumed&&epoch==current&&hasTaskerPermission()&&android.os.SystemClock.elapsedRealtime()<deadline){
                        try {
                            val intent=Intent().setClassName(TASKER,"com.joaomgcd.taskerm.command.ServiceSendCommand")
                                .putExtra("command","nabu_"+task)
                            startForegroundService(intent)
                            accepted.set(true)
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
