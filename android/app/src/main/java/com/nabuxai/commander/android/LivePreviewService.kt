package com.nabuxai.commander.android

import android.app.*
import android.content.Intent
import android.content.pm.ServiceInfo
import android.graphics.Bitmap
import android.graphics.PixelFormat
import android.hardware.display.DisplayManager
import android.hardware.display.VirtualDisplay
import android.media.ImageReader
import android.media.projection.MediaProjection
import android.media.projection.MediaProjectionManager
import android.os.*
import android.util.Base64
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.net.URL
import javax.net.ssl.HttpsURLConnection
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

// Local opt-in only. One frame per second, max 60 seconds, no audio or recording.
class LivePreviewService:Service(){
    companion object {
        @Volatile var running=false
            private set
    }
    private val handler=Handler(Looper.getMainLooper())
    private val network=Executors.newSingleThreadExecutor()
    private val sending=AtomicBoolean(false)
    @Volatile private var ended=false
    @Volatile private var session:String?=null
    private var ownerService:ConnectionService?=null
    private var projection:MediaProjection?=null
    private var display:VirtualDisplay?=null
    private var reader:ImageReader?=null
    private var lastFrame=0L
    private lateinit var device:String
    private lateinit var secret:String
    private var deadline=0L
    private val checkState=object:Runnable{
        override fun run(){
            if(!allowed()){finish();return}
            handler.postDelayed(this,250)
        }
    }
    override fun onBind(intent:Intent?)=null
    override fun onStartCommand(intent:Intent?,flags:Int,startId:Int):Int{
        if(intent?.action=="STOP"){finish();return START_NOT_STICKY}
        if(running)return START_NOT_STICKY
        val active=ConnectionService.current
        val profile=intent?.getStringExtra("profile")
        @Suppress("DEPRECATION")
        val consent=if(Build.VERSION.SDK_INT>=33)intent?.getParcelableExtra("consent",Intent::class.java) else intent?.getParcelableExtra<Intent>("consent")
        if(intent?.action!="START"||active==null||profile!=active.profile||consent==null){stopSelf();return START_NOT_STICKY}
        ownerService=active
        val prefs=getSharedPreferences(if(profile=="default")"device" else "device_"+profile,MODE_PRIVATE)
        device=prefs.getString("id","")?:"";secret=prefs.getString("token","")?:""
        deadline=SystemClock.elapsedRealtime()+60_000
        val nm=getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel("live_preview","Live screen preview",NotificationManager.IMPORTANCE_HIGH))
        try{
            check(device.matches(Regex("^[a-f0-9]{24}$"))&&secret.matches(Regex("^[a-f0-9]{64}$"))&&allowed())
            val stop=PendingIntent.getService(this,91,Intent(this,LivePreviewService::class.java).setAction("STOP"),PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            val notification=Notification.Builder(this,"live_preview").setSmallIcon(android.R.drawable.ic_menu_camera)
                .setContentTitle("Nabu is sharing your screen").setContentText("Your paired account can see the preview for up to 60 seconds. No audio.")
                .setOngoing(true).addAction(Notification.Action.Builder(null,"Stop sharing",stop).build()).build()
            if(Build.VERSION.SDK_INT>=29)startForeground(323,notification,ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROJECTION)else startForeground(323,notification)
            running=true
            val p=getSystemService(MediaProjectionManager::class.java).getMediaProjection(Activity.RESULT_OK,consent)?:error("Projection unavailable")
            projection=p
            p.registerCallback(object:MediaProjection.Callback(){override fun onStop(){finish()}},handler)
            val metrics=resources.displayMetrics
            val scale=minOf(1f,720f/maxOf(metrics.widthPixels,metrics.heightPixels))
            val w=(metrics.widthPixels*scale).toInt().coerceAtLeast(1);val h=(metrics.heightPixels*scale).toInt().coerceAtLeast(1)
            val r=ImageReader.newInstance(w,h,PixelFormat.RGBA_8888,2);reader=r
            r.setOnImageAvailableListener({source->
                val image=try{source.acquireLatestImage()}catch(_:Exception){null}?:return@setOnImageAvailableListener
                try{
                    if(!allowed()){finish();return@setOnImageAvailableListener}
                    val id=session?:return@setOnImageAvailableListener
                    val now=SystemClock.elapsedRealtime()
                    if(now-lastFrame<1100||!sending.compareAndSet(false,true))return@setOnImageAvailableListener
                    lastFrame=now
                    try{
                        val plane=image.planes[0];val stride=plane.rowStride/plane.pixelStride
                        val backing=Bitmap.createBitmap(stride,image.height,Bitmap.Config.ARGB_8888)
                        val bytes=try{
                            plane.buffer.rewind();backing.copyPixelsFromBuffer(plane.buffer)
                            val cropped=Bitmap.createBitmap(backing,0,0,image.width,image.height)
                            try{ByteArrayOutputStream().use{out->check(cropped.compress(Bitmap.CompressFormat.JPEG,60,out));out.toByteArray()}}
                            finally{if(cropped!==backing)cropped.recycle()}
                        }finally{backing.recycle()}
                        if(bytes.size>128*1024){sending.set(false);return@setOnImageAvailableListener}
                        network.execute{
                            try{
                                if(!allowed())return@execute
                                call("/"+id+"/frame",JSONObject().put("jpeg_base64",Base64.encodeToString(bytes,Base64.NO_WRAP)))
                            }catch(_:Exception){handler.post{finish()}}
                            finally{sending.set(false)}
                        }
                    }catch(_:Exception){sending.set(false);finish()}
                }finally{image.close()}
            },handler)
            display=p.createVirtualDisplay("Nabu visible preview",w,h,metrics.densityDpi,DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR,r.surface,null,handler)
            network.execute{
                try{
                    if(!allowed())return@execute
                    val id=call("").getString("id");check(id.matches(Regex("^[a-f0-9]{24}$")))
                    session=id
                    if(!allowed()){try{call("/"+id+"/stop")}catch(_:Exception){}}
                }catch(_:Exception){handler.post{finish()}}
            }
            handler.post(checkState)
        }catch(_:Exception){finish()}
        return START_NOT_STICKY
    }
    private fun allowed():Boolean{
        val nm=getSystemService(NotificationManager::class.java)
        return !ended&&SystemClock.elapsedRealtime()<deadline&&ownerService!=null&&ConnectionService.current===ownerService&&ConnectionService.lastStatus.startsWith("Connected")&&
            !getSystemService(KeyguardManager::class.java).isKeyguardLocked&&nm.areNotificationsEnabled()&&nm.getNotificationChannel("live_preview")?.importance!=NotificationManager.IMPORTANCE_NONE
    }
    private fun call(suffix:String,data:JSONObject?=null):JSONObject{
        val c=URL("https://link.nabuxai.com/v1/agent/android-live"+suffix).openConnection() as HttpsURLConnection
        try{
            c.instanceFollowRedirects=false;c.requestMethod="POST";c.connectTimeout=3000;c.readTimeout=3000
            c.setRequestProperty("X-Device-ID",device);c.setRequestProperty("Authorization","Bearer "+secret);c.setRequestProperty("Content-Type","application/json")
            if(data!=null){c.doOutput=true;c.outputStream.use{it.write(data.toString().toByteArray(Charsets.UTF_8))}}
            check(c.responseCode in 200..299)
            return JSONObject(c.inputStream.bufferedReader().use{it.readText()})
        }finally{c.disconnect()}
    }
    private fun finish(){
        if(ended)return
        ended=true;running=false
        handler.removeCallbacksAndMessages(null)
        try{display?.release()}catch(_:Exception){}
        try{reader?.close()}catch(_:Exception){}
        try{projection?.stop()}catch(_:Exception){}
        display=null;reader=null;projection=null
        network.execute{session?.let{try{call("/"+it+"/stop")}catch(_:Exception){}}}
        network.shutdown()
        stopForeground(STOP_FOREGROUND_REMOVE);stopSelf()
    }
    override fun onDestroy(){finish();super.onDestroy()}
}
