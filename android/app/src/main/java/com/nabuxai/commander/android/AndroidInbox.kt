package com.nabuxai.commander.android

import android.util.Base64
import org.json.JSONObject
import java.net.URL
import java.security.MessageDigest
import javax.net.ssl.HttpsURLConnection

internal class AndroidInbox(private val device:String,private val token:String) {
    data class Item(val id:String,val name:String,val size:Int,val sha:String)
    private fun call(suffix:String=""):JSONObject? {
        check(device.matches(Regex("^[a-f0-9]{24}$"))&&token.matches(Regex("^[a-f0-9]{64}$")))
        val conn=URL("https://link.nabuxai.com/v1/agent/android-inbox"+suffix).openConnection() as HttpsURLConnection
        try {
            conn.instanceFollowRedirects=false
            conn.requestMethod="POST";conn.connectTimeout=8000;conn.readTimeout=10000
            conn.setRequestProperty("X-Device-ID",device);conn.setRequestProperty("Authorization","Bearer "+token)
            check(conn.responseCode in 200..299){"Inbox unavailable"}
            val text=conn.inputStream.use{input->
                val out=java.io.ByteArrayOutputStream();val buf=ByteArray(8192)
                while(true){val n=input.read(buf);if(n<0)break;check(out.size()+n<=200000);out.write(buf,0,n)}
                out.toString("UTF-8")
            }
            return if(text.trim()=="null"||text.isBlank())null else JSONObject(text)
        }finally{conn.disconnect()}
    }
    private fun parse(j:JSONObject):Item {
        val id=j.getString("id");val name=j.getString("name");val size=j.getInt("size");val sha=j.getString("sha256")
        check(id.matches(Regex("^[a-f0-9]{24}$"))&&sha.matches(Regex("^[a-f0-9]{64}$"))&&size in 0..131072)
        check(name.isNotBlank()&&name.length<=160&&name!="."&&name!=".."&&name.none{it=='/'||it=='\\'||it==':'||it.isISOControl()})
        return Item(id,name,size,sha)
    }
    fun peek():Item?=call()?.let{parse(it)}
    fun fetch(item:Item):ByteArray {
        val j=call("/"+item.id)?:error("File expired")
        check(parse(j)==item)
        val encoded=j.getString("data_base64");check(encoded.length<=174764)
        val data=Base64.decode(encoded,Base64.DEFAULT);check(data.size==item.size)
        val sha=MessageDigest.getInstance("SHA-256").digest(data).joinToString(""){"%02x".format(it.toInt() and 255)}
        check(sha==item.sha){"File checksum mismatch"}
        return data
    }
    fun acknowledge(item:Item):Boolean=call("/"+item.id+"/ack")?.optString("status")=="removed"
}
