package com.nabuxai.commander.android

import android.content.Context
import android.content.pm.PackageInfo
import android.content.pm.PackageManager
import android.os.Build
import org.json.JSONObject
import android.util.Base64
import java.io.File
import java.io.InputStream
import java.net.URL
import javax.net.ssl.HttpsURLConnection
import java.security.KeyFactory
import java.security.MessageDigest
import java.security.Signature
import java.security.spec.X509EncodedKeySpec

// Only signed manifests, fixed repository assets and the installed APK signer are trusted.
object AndroidUpdater {
    private const val ROOT="https://github.com/NabuxAi/nabu-desktop-commander/releases/"
    private const val MAX_APK=64L*1024*1024
    data class Ready(val file:File,val version:String,val expires:Long)
    private fun readBounded(input:InputStream,max:Int):ByteArray{
        val output=java.io.ByteArrayOutputStream()
        val buffer=ByteArray(8192)
        while(true){val n=input.read(buffer);if(n<0)break;check(output.size()+n<=max);output.write(buffer,0,n)}
        return output.toByteArray()
    }
    private fun <T> get(address:String, consume:(InputStream)->T):T{
        var url=URL(address)
        repeat(8){
            check(url.protocol=="https"&&url.userInfo==null&&url.port==-1&&url.host in setOf("github.com","release-assets.githubusercontent.com","objects.githubusercontent.com"))
            val c=url.openConnection() as HttpsURLConnection
            try{
                c.instanceFollowRedirects=false;c.connectTimeout=10000;c.readTimeout=30000
                when(c.responseCode){
                    200->return c.inputStream.use(consume)
                    301,302,303,307,308->{val location=c.getHeaderField("Location")?:error("Missing redirect");url=URL(url,location)}
                    else->error("Update HTTP "+c.responseCode)
                }
            }finally{c.disconnect()}
        }
        error("Too many redirects")
    }
    @Suppress("DEPRECATION")
    private fun signers(info:PackageInfo):Set<String>{
        val signatures=if(Build.VERSION.SDK_INT>=28)info.signingInfo?.apkContentsSigners else info.signatures
        return signatures?.map{hex(MessageDigest.getInstance("SHA-256").digest(it.toByteArray()))}?.toSet()?:emptySet()
    }
    private fun hex(bytes:ByteArray)=bytes.joinToString(""){"%02x".format(it.toInt() and 255)}
    @Suppress("DEPRECATION")
    private fun version(info:PackageInfo)=if(Build.VERSION.SDK_INT>=28)info.longVersionCode else info.versionCode.toLong()
    @Suppress("DEPRECATION")
    fun fetch(context:Context):Ready{
        val key=BuildConfig.ANDROID_OTA_PUBLIC_KEY
        check(key.isNotBlank()){"OTA key is not provisioned in this build"}
        val trusted=KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(Base64.decode(key,Base64.DEFAULT)))
        val envelope=JSONObject(get(ROOT+"latest/download/android-ota.json"){String(readBounded(it,65536),Charsets.UTF_8)})
        val raw=Base64.decode(envelope.getString("payload"),Base64.DEFAULT)
        check(raw.size<=32768)
        val verifier=Signature.getInstance("SHA256withECDSA");verifier.initVerify(trusted);verifier.update(raw)
        check(verifier.verify(Base64.decode(envelope.getString("signature"),Base64.DEFAULT))){"Invalid update signature"}
        val m=JSONObject(String(raw,Charsets.UTF_8))
        val expires=m.getLong("expires_epoch");check(System.currentTimeMillis()/1000<expires){"Expired update"}
        check(m.getString("package")==context.packageName){"Wrong package"}
        val name=m.getString("asset");val tag=m.getString("tag");val display=m.getString("version")
        check(name.matches(Regex("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,100}\\.apk$"))&&tag.matches(Regex("^v[0-9]+\\.[0-9]+\\.[0-9]+$"))&&display.matches(Regex("^[0-9]+\\.[0-9]+\\.[0-9]+$")))
        val bytes=m.getLong("size");val expected=m.getString("sha256");val targetVersion=m.getLong("version_code")
        check(bytes in 1..MAX_APK&&expected.matches(Regex("^[a-f0-9]{64}$")))
        val flags=if(Build.VERSION.SDK_INT>=28)PackageManager.GET_SIGNING_CERTIFICATES else PackageManager.GET_SIGNATURES
        val pm=context.packageManager;val installed=pm.getPackageInfo(context.packageName,flags)
        check(targetVersion>version(installed)){"No newer verified update"}
        val file=File(context.cacheDir,"verified-update.apk")
        val tmp=File.createTempFile("ota-",".apk",context.cacheDir)
        try{
            val digest=MessageDigest.getInstance("SHA-256")
            var total=0L
            get(ROOT+"download/"+tag+"/"+name){input->
                tmp.outputStream().use{out->
                    val buffer=ByteArray(32768)
                    while(true){val n=input.read(buffer);if(n<0)break;total+=n;check(total<=bytes);digest.update(buffer,0,n);out.write(buffer,0,n)}
                }
            }
            check(total==bytes&&hex(digest.digest())==expected){"APK checksum mismatch"}
            val archive=pm.getPackageArchiveInfo(tmp.absolutePath,flags)?:error("Invalid APK")
            val own=signers(installed)
            check(archive.packageName==context.packageName&&version(archive)==targetVersion&&own.isNotEmpty()&&signers(archive)==own){"APK identity or signing certificate mismatch"}
            check(System.currentTimeMillis()/1000<expires)
            check(tmp.renameTo(file)){"Cannot stage verified APK"}
            return Ready(file,display,expires)
        }finally{tmp.delete()}
    }
}
