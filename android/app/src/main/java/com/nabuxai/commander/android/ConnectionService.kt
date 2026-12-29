package com.nabuxai.commander.android

import android.app.*
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.BroadcastReceiver
import java.security.SecureRandom
import android.content.pm.ServiceInfo
import android.os.*
import org.json.JSONArray
import org.json.JSONObject
import java.net.URL
import javax.net.ssl.HttpsURLConnection
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

// The service receives jobs, never executes phone actions itself.
// A visible, unlocked Activity must explicitly approve each request.
class ConnectionService : Service() {
    class Request(val id:String,val op:String,val task:String) {
        val expires=SystemClock.elapsedRealtime()+45_000
        val done=CountDownLatch(1)
        @Volatile var result:String?=null
        @Volatile var fileUri:android.net.Uri?=null
        private var decided=false
        private val ackDone=CountDownLatch(1)
        @Volatile private var ackToken:String?=null
        @Volatile private var ackStatus:String?=null
        @Volatile private var ackExpires=0L
        fun prepareAck():String {
            check(op=="android_tasker"&&task.startsWith("ack_"))
            val token=ByteArray(32).also{SecureRandom().nextBytes(it)}.joinToString(""){"%02x".format(it.toInt() and 255)}
            ackExpires=SystemClock.elapsedRealtime()+30_000
            ackToken=token
            return token
        }
        @Synchronized fun acknowledge(id:String,token:String,status:String){
            val expected=ackToken?:return
            if(this.id!=id||SystemClock.elapsedRealtime()>=ackExpires||status !in setOf("success","failed")||!java.security.MessageDigest.isEqual(expected.toByteArray(),token.toByteArray()))return
            ackToken=null;ackStatus=status;ackDone.countDown()
        }
        fun awaitAck():String {
            ackDone.await((ackExpires-SystemClock.elapsedRealtime()).coerceIn(0L,30_000L),TimeUnit.MILLISECONDS)
            ackToken=null
            return when(ackStatus){"success"->"Tasker reported success";"failed"->"Tasker reported failure";else->"Handed off to Tasker; callback not received"}
        }
        fun cancelAck(){ackToken=null;ackDone.countDown()}
        @Synchronized fun decide(action:()->String?):Boolean {
            if(decided||SystemClock.elapsedRealtime()>=expires)return false
            decided=true
            try{result=action()}catch(_:Exception){}finally{done.countDown()}
            return true
        }
        @Synchronized fun deny(){decided=true;done.countDown()}
    }
    companion object {
        const val START="com.nabuxai.commander.android.START"
        const val STOP="com.nabuxai.commander.android.STOP"
        const val CHANNEL="commander_connection"
        const val TASKER_RESULT="com.nabuxai.commander.android.TASKER_RESULT"
        private const val NOTIFICATION=321
        @Volatile var current:ConnectionService?=null
            private set
        @Volatile var starting=false
        @Volatile var lastStatus="Disconnected"
        fun active()=starting||current!=null
    }
    @Volatile var profile="default"
        private set
    @Volatile var pending:Request?=null
        private set
    @Volatile private var stopping=false
    @Volatile private var conn:HttpsURLConnection?=null
    @Volatile private var worker:Thread?=null
    private val main=Handler(Looper.getMainLooper())
    private var receiverRegistered=false
    private val taskerReceiver=object:BroadcastReceiver(){
        override fun onReceive(context:Context?,intent:Intent?){
            if(intent?.action!=TASKER_RESULT||stopping)return
            val id=intent.getStringExtra("request_id")?:return
            val token=intent.getStringExtra("nonce")?:return
            val result=intent.getStringExtra("status")?:return
            if(id.length==24&&token.length==64)pending?.acknowledge(id,token,result)
        }
    }
    private lateinit var deviceId:String
    private lateinit var secret:String
    private var tasks=emptySet<String>()
    private var native=emptySet<String>()
    private var fileEnabled=false
    private val allowedNative=setOf("battery_status","media_volume_up","media_volume_down","media_mute","media_unmute")
    override fun onBind(intent:Intent?)=null
    override fun onStartCommand(intent:Intent?,flags:Int,startId:Int):Int {
        if(intent?.action==STOP){requestStop();return START_NOT_STICKY}
        if(worker!=null)return START_NOT_STICKY
        starting=false
        if(intent?.action!=START){stopSelf();return START_NOT_STICKY}
        val id=intent.getStringExtra("profile")?:""
        if(id!="default"&&!id.matches(Regex("^[a-f0-9]{32}$"))){stopSelf();return START_NOT_STICKY}
        profile=id
        val prefs=getSharedPreferences(if(id=="default")"device" else "device_"+id,MODE_PRIVATE)
        deviceId=prefs.getString("id","")?:""
        secret=prefs.getString("token","")?:""
        tasks=(prefs.getString("aliases","")?:"").lineSequence().map{it.trim()}.filter{it.isNotEmpty()}.toSet()
        native=if(prefs.getBoolean("native",false))allowedNative else emptySet()
        fileEnabled=prefs.getBoolean("selected_file",false)
        if(!deviceId.matches(Regex("^[a-f0-9]{24}$"))||!secret.matches(Regex("^[a-f0-9]{64}$"))||tasks.size>50||tasks.any{!it.matches(Regex("^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$"))||it in allowedNative||it=="selected_document"}){
            lastStatus="Link account and review approved actions first";stopSelf();return START_NOT_STICKY
        }
        val manager=getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(NotificationChannel(CHANNEL,"Commander connection",NotificationManager.IMPORTANCE_LOW))
        if(!manager.areNotificationsEnabled()||manager.getNotificationChannel(CHANNEL)?.importance==NotificationManager.IMPORTANCE_NONE){lastStatus="Enable connection notifications first";stopSelf();return START_NOT_STICKY}
        try {
            if(Build.VERSION.SDK_INT>=29)startForeground(NOTIFICATION,notification("Connecting"),ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
            else startForeground(NOTIFICATION,notification("Connecting"))
        }catch(_:Exception){lastStatus="Cannot start visible connection";stopSelf();return START_NOT_STICKY}
        try {
            if(Build.VERSION.SDK_INT>=33)registerReceiver(taskerReceiver,IntentFilter(TASKER_RESULT),Context.RECEIVER_EXPORTED)
            else registerLegacyTaskerReceiver()
            receiverRegistered=true
        }catch(_:Exception){stopForeground(STOP_FOREGROUND_REMOVE);stopSelf();return START_NOT_STICKY}
        current=this
        lastStatus="Connecting"
        worker=Thread{runSession()}.also{it.start()}
        return START_NOT_STICKY
    }
    // API 26–32 has no exported-state requirement. The callback is still capability-gated.
    @android.annotation.SuppressLint("UnspecifiedRegisterReceiverFlag")
    @Suppress("DEPRECATION")
    private fun registerLegacyTaskerReceiver(){
        check(Build.VERSION.SDK_INT<33)
        registerReceiver(taskerReceiver,IntentFilter(TASKER_RESULT))
    }
    private fun notification(message:String):Notification {
        val open=PendingIntent.getActivity(this,0,Intent(this,MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val stop=PendingIntent.getService(this,1,Intent(this,ConnectionService::class.java).setAction(STOP),PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        return Notification.Builder(this,CHANNEL).setSmallIcon(android.R.drawable.stat_notify_sync)
            .setContentTitle("Nabu Commander").setContentText(message).setContentIntent(open).setOngoing(true)
            .addAction(Notification.Action.Builder(null,"Disconnect",stop).build()).build()
    }
    private fun status(message:String){
        lastStatus=message
        main.post{if(current===this&&!stopping)getSystemService(NotificationManager::class.java).notify(NOTIFICATION,notification(message))}
    }
    private fun post(path:String,data:JSONObject?=null,disconnect:Boolean=false):String {
        check(!stopping||disconnect)
        val c=URL("https://link.nabuxai.com"+path).openConnection() as HttpsURLConnection
        conn=c
        try{
            check(!stopping||disconnect)
            c.instanceFollowRedirects=false;c.requestMethod="POST";c.connectTimeout=if(disconnect)2000 else 8000;c.readTimeout=if(disconnect)2000 else 26000
            c.setRequestProperty("X-Nabu-Agent-Version",BuildConfig.VERSION_NAME)
            c.setRequestProperty("X-Device-ID",deviceId);c.setRequestProperty("Authorization","Bearer "+secret)
            c.setRequestProperty("Content-Type","application/json")
            if(data!=null){c.doOutput=true;c.outputStream.use{it.write(data.toString().toByteArray(Charsets.UTF_8))}}
            val code=c.responseCode
            if(code !in 200..299)error("Gateway HTTP "+code)
            return c.inputStream.bufferedReader().use{it.readText()}
        }finally{c.disconnect();if(conn===c)conn=null}
    }
    private fun runSession(){
        try {
            if (!JSONObject(post("/v1/agent/link-status")).optBoolean("linked")) {
                lastStatus="Link account in browser and confirm this phone before connecting."
                return
            }
            while(!stopping){
                check(getSystemService(NotificationManager::class.java).areNotificationsEnabled())
                val tasker=checkSelfPermission("net.dinglisch.android.tasker.PERMISSION_SEND_COMMAND")==android.content.pm.PackageManager.PERMISSION_GRANTED
                post("/v1/agent/heartbeat",JSONObject().put("host",Build.MODEL.take(90)).put("os","android")
                    .put("arch",Build.SUPPORTED_ABIS.firstOrNull()?:"unknown").put("exec_enabled",false).put("file_enabled",false)
                    .put("desktop_actions",JSONArray(buildList<String>{if(tasks.isNotEmpty()&&tasker)add("android_tasker");if(native.isNotEmpty())add("android_action");if(fileEnabled)add("android_file")}))
                    .put("desktop_apps",JSONArray(((if(tasker)tasks else emptySet())+native+(if(fileEnabled)setOf("selected_document") else emptySet())).toList())))
                if (native.isEmpty() && !fileEnabled && (!tasker || tasks.isEmpty())) {
                    status("Connected · presence only")
                    // Empty capability sets return immediately from poll. Avoid a busy loop.
                    if (stopped.await(15,TimeUnit.SECONDS)) break
                    continue
                }
                status("Connected · local approval required")
                val raw=post("/v1/agent/poll")
                if(stopping)break
                if(raw.isBlank()||raw.trim()=="null")continue
                val j=JSONObject(raw)
                val id=j.getString("id");check(id.matches(Regex("^[a-f0-9]{24}$")))
                val op=j.optString("operation");val task=j.optString("path")
                val valid=j.optString("device_id")==deviceId&&((op=="android_tasker"&&tasker&&task in tasks)||(op=="android_action"&&task in native)||(op=="android_file"&&fileEnabled&&task=="selected_document"))
                var outcome:String?=null
                var file:ByteArray?=null
                if(valid){
                    val request=Request(id,op,task)
                    pending=request
                    status("Request pending · open app to approve")
                    request.done.await(45,TimeUnit.SECONDS)
                    request.deny()
                    outcome=request.result
                    if(outcome!=null&&op=="android_tasker"&&task.startsWith("ack_")&&!stopping){
                        status("Waiting for Tasker callback")
                        outcome=request.awaitAck()
                    }
                    request.cancelAck()
                    if(op=="android_file"&&outcome!=null&&!stopping){
                        try{file=request.fileUri?.let{readSelected(it)};if(file==null)outcome=null}catch(_:Exception){outcome=null}
                    }
                    request.fileUri=null
                    pending=null
                }
                if(!stopping){
                    val result=JSONObject().put("exit_code",if(outcome!=null&&outcome!="Tasker reported failure")0 else 1)
                    if(outcome!=null)result.put("stdout",outcome)else result.put("error","Request denied, expired or unavailable")
                    if(outcome=="Tasker reported failure")result.put("error","Tasker reported failure")
                    if(file!=null){result.put("data_base64",android.util.Base64.encodeToString(file,android.util.Base64.NO_WRAP));result.put("sha256",java.security.MessageDigest.getInstance("SHA-256").digest(file).joinToString(""){"%02x".format(it.toInt() and 255)})}
                    post("/v1/agent/result/"+id,result)
                }
            }
        }catch(_:Exception){if(!stopping)lastStatus="Disconnected · check account or network"}
        finally{
            pending?.deny();pending?.cancelAck();pending=null
            // Best effort; gateway heartbeat expiry is the fallback if offline.
            try{post("/v1/agent/android-disconnect",disconnect=true)}catch(_:Exception){}
            main.post{
                if(current===this)current=null
                starting=false
                if(stopping)lastStatus="Disconnected"
                stopForeground(STOP_FOREGROUND_REMOVE);stopSelf()
            }
        }
    }
    private fun readSelected(uri:android.net.Uri):ByteArray{
        check(uri.scheme=="content")
        return contentResolver.openInputStream(uri)?.use{input->
            val out=java.io.ByteArrayOutputStream()
            val buffer=ByteArray(8192)
            while(true){check(!stopping);val n=input.read(buffer);if(n<0)break;check(out.size()+n<=128*1024);out.write(buffer,0,n)}
            out.toByteArray()
        }?:error("Selected document unavailable")
    }
    private val stopped=CountDownLatch(1)
    fun requestStop(){
        stopping=true;stopped.countDown();lastStatus="Disconnecting"
        pending?.deny();pending?.cancelAck();conn?.disconnect()
        if(worker==null){starting=false;lastStatus="Disconnected";stopSelf()}
    }
    override fun onTimeout(startId:Int,fgsType:Int){requestStop();stopSelf()}
    override fun onDestroy(){
        if(current===this)requestStop()
        if(receiverRegistered){unregisterReceiver(taskerReceiver);receiverRegistered=false}
        super.onDestroy()
    }
}
