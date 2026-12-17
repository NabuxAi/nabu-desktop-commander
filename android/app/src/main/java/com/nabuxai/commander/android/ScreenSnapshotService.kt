package com.nabuxai.commander.android

import android.app.*
import android.content.Context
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
import java.io.ByteArrayOutputStream

// One consent token, one local preview. No remote trigger or automatic upload.
class ScreenSnapshotService:Service(){
    data class Preview(val profile:String,val jpeg:ByteArray,val expires:Long)
    companion object{
        @Volatile private var preview:Preview?=null
        @Volatile var running=false
            private set
        private const val CHANNEL="screen_preview"
        private const val ID=322
        fun clear(){preview=null}
        fun current(profile:String):Preview?{
            val p=preview?:return null
            if(SystemClock.elapsedRealtime()>=p.expires){preview=null;return null}
            return p.takeIf{it.profile==profile}
        }
    }
    private val handler=Handler(Looper.getMainLooper())
    private var projection:MediaProjection?=null
    private var reader:ImageReader?=null
    private var display:VirtualDisplay?=null
    private var finishing=false
    override fun onBind(intent:Intent?)=null
    override fun onStartCommand(intent:Intent?,flags:Int,startId:Int):Int{
        if(intent?.action=="STOP"){finish();return START_NOT_STICKY}
        if(running||intent?.action!="CAPTURE"){stopSelf();return START_NOT_STICKY}
        clear()
        val profile=intent.getStringExtra("profile")?:return START_NOT_STICKY.also{stopSelf()}
        @Suppress("DEPRECATION")
        val consent=if(Build.VERSION.SDK_INT>=33)intent.getParcelableExtra("consent",Intent::class.java)else intent.getParcelableExtra<Intent>("consent")
        if(consent==null){stopSelf();return START_NOT_STICKY}
        val nm=getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel(CHANNEL,"Screen snapshot",NotificationManager.IMPORTANCE_LOW))
        if(!nm.areNotificationsEnabled()||nm.getNotificationChannel(CHANNEL)?.importance==NotificationManager.IMPORTANCE_NONE){stopSelf();return START_NOT_STICKY}
        val stop=PendingIntent.getService(this,2,Intent(this,ScreenSnapshotService::class.java).setAction("STOP"),PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val notification=Notification.Builder(this,CHANNEL).setSmallIcon(android.R.drawable.ic_menu_camera).setContentTitle("Nabu screen snapshot")
            .setContentText("Capturing one local preview · no upload").setOngoing(true).addAction(Notification.Action.Builder(null,"Stop",stop).build()).build()
        try{
            if(Build.VERSION.SDK_INT>=29)startForeground(ID,notification,ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROJECTION)else startForeground(ID,notification)
            running=true
            val p=getSystemService(MediaProjectionManager::class.java).getMediaProjection(Activity.RESULT_OK,consent)?:error("No projection")
            projection=p
            p.registerCallback(object:MediaProjection.Callback(){override fun onStop(){finish()}},handler)
            val metrics=resources.displayMetrics
            val scale=minOf(1f,720f/maxOf(metrics.widthPixels,metrics.heightPixels))
            val w=(metrics.widthPixels*scale).toInt().coerceAtLeast(1)
            val h=(metrics.heightPixels*scale).toInt().coerceAtLeast(1)
            val r=ImageReader.newInstance(w,h,PixelFormat.RGBA_8888,2);reader=r
            val eligible=SystemClock.elapsedRealtime()+1500
            r.setOnImageAvailableListener({source->
                val image=try{source.acquireLatestImage()}catch(_:Exception){null}?:return@setOnImageAvailableListener
                try{
                    if(finishing||SystemClock.elapsedRealtime()<eligible)return@setOnImageAvailableListener
                    if(getSystemService(KeyguardManager::class.java).isKeyguardLocked){finish();return@setOnImageAvailableListener}
                    val plane=image.planes[0]
                    val stride=plane.rowStride/plane.pixelStride
                    val padded=Bitmap.createBitmap(stride,image.height,Bitmap.Config.ARGB_8888)
                    padded.copyPixelsFromBuffer(plane.buffer)
                    val bitmap=Bitmap.createBitmap(padded,0,0,image.width,image.height)
                    val out=ByteArrayOutputStream()
                    bitmap.compress(Bitmap.CompressFormat.JPEG,70,out)
                    if(bitmap!==padded)bitmap.recycle()
                    padded.recycle()
                    if(out.size()<=128*1024){
                        val saved=Preview(profile,out.toByteArray(),SystemClock.elapsedRealtime()+120_000)
                        preview=saved
                        handler.postDelayed({if(preview===saved)preview=null},120_000)
                    }
                    finish()
                }catch(_:Exception){finish()}finally{image.close()}
            },handler)
            display=p.createVirtualDisplay("Nabu snapshot",w,h,metrics.densityDpi,DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR,r.surface,null,handler)
            handler.postDelayed({finish()},8000)
        }catch(_:Exception){finish()}
        return START_NOT_STICKY
    }
    private fun finish(){
        if(finishing)return
        finishing=true
        try{display?.release()}catch(_:Exception){}
        try{reader?.close()}catch(_:Exception){}
        try{projection?.stop()}catch(_:Exception){}
        display=null;reader=null;projection=null
        running=false
        stopForeground(STOP_FOREGROUND_REMOVE);stopSelf()
    }
    override fun onDestroy(){finish();super.onDestroy()}
}
