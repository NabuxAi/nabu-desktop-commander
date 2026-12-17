package com.nabuxai.commander.android

import android.app.*
import android.content.*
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
import kotlin.math.max

// Single-frame, user-consented capture. No network access or audio recording
// here. The activity must show a preview and receive another explicit approval.
class ScreenSnapshotService:Service(){
    private val handler=Handler(Looper.getMainLooper())
    private var projection:MediaProjection?=null
    private var display:VirtualDisplay?=null
    private var reader:ImageReader?=null
    private var receiver:ResultReceiver?=null
    private var finished=false
    override fun onBind(intent:Intent?)=null
    override fun onStartCommand(intent:Intent?,flags:Int,startId:Int):Int{
        if(intent?.action=="STOP"){finish(null,"Stopped locally");return START_NOT_STICKY}
        if(receiver!=null||finished)return START_NOT_STICKY
        @Suppress("DEPRECATION")
        val target=intent?.getParcelableExtra<ResultReceiver>("receiver")
        receiver=target
        if(target==null){stopSelf();return START_NOT_STICKY}
        try{
            val nm=getSystemService(NOTIFICATION_SERVICE) as NotificationManager
            nm.createNotificationChannel(NotificationChannel("screen_snapshot","Nabu screen snapshot",NotificationManager.IMPORTANCE_LOW))
            val stop=PendingIntent.getService(this,0,Intent(this,ScreenSnapshotService::class.java).setAction("STOP"),PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            val n=Notification.Builder(this,"screen_snapshot").setSmallIcon(android.R.drawable.ic_menu_camera)
                .setContentTitle("Nabu: taking one screen snapshot")
                .setContentText("No audio. Review the image before sharing.")
                .setOngoing(true).addAction(Notification.Action.Builder(null,"Stop",stop).build()).build()
            if(Build.VERSION.SDK_INT>=29)startForeground(18,n,ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROJECTION)
            else startForeground(18,n)
            @Suppress("DEPRECATION")
            val consent=intent?.getParcelableExtra<Intent>("consent")?:error("Missing system consent")
            val manager=getSystemService(MEDIA_PROJECTION_SERVICE) as MediaProjectionManager
            val p=manager.getMediaProjection(Activity.RESULT_OK,consent)?:error("Screen capture unavailable")
            projection=p
            p.registerCallback(object:MediaProjection.Callback(){override fun onStop(){finish(null,"System stopped capture")}},handler)
            val metrics=resources.displayMetrics
            val scale=minOf(1f,720f/max(metrics.widthPixels,metrics.heightPixels))
            val width=max(1,(metrics.widthPixels*scale).toInt())
            val height=max(1,(metrics.heightPixels*scale).toInt())
            val r=ImageReader.newInstance(width,height,PixelFormat.RGBA_8888,2);reader=r
            r.setOnImageAvailableListener({ source ->
                if(!finished){
                    try{
                        val image=source.acquireLatestImage()?:return@setOnImageAvailableListener
                        val bytes=image.use{
                            val plane=it.planes[0]
                            val padded=plane.rowStride/plane.pixelStride
                            val backing=Bitmap.createBitmap(padded,it.height,Bitmap.Config.ARGB_8888)
                            try{
                                plane.buffer.rewind()
                                backing.copyPixelsFromBuffer(plane.buffer)
                                val cropped=Bitmap.createBitmap(backing,0,0,it.width,it.height)
                                try{
                                    ByteArrayOutputStream().use{out->
                                        check(cropped.compress(Bitmap.CompressFormat.JPEG,75,out))
                                        out.toByteArray().also{data->require(data.size in 1..524288)}
                                    }
                                }finally{if(cropped!==backing)cropped.recycle()}
                            }finally{backing.recycle()}
                        }
                        finish(bytes,"Snapshot ready")
                    }catch(_:Exception){finish(null,"Could not capture a supported frame")}
                }
            },handler)
            display=p.createVirtualDisplay("Nabu approved snapshot",width,height,metrics.densityDpi,DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR,r.surface,null,handler)
            handler.postDelayed({finish(null,"Capture timed out")},8000)
        }catch(_:Exception){finish(null,"System screen capture could not start")}
        return START_NOT_STICKY
    }
    private fun finish(bytes:ByteArray?,message:String){
        if(finished)return
        finished=true
        handler.removeCallbacksAndMessages(null)
        display?.release();display=null
        reader?.close();reader=null
        projection?.stop();projection=null
        val result=Bundle().apply{putString("message",message);if(bytes!=null)putByteArray("snapshot",bytes)}
        receiver?.send(if(bytes!=null)Activity.RESULT_OK else Activity.RESULT_CANCELED,result)
        receiver=null
        stopForeground(STOP_FOREGROUND_REMOVE);stopSelf()
    }
    override fun onDestroy(){finish(null,"Capture ended");super.onDestroy()}
}
