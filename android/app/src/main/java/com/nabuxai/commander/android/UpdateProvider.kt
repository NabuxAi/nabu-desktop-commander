package com.nabuxai.commander.android

import android.content.ContentProvider
import android.content.ContentValues
import android.database.Cursor
import android.database.MatrixCursor
import android.net.Uri
import android.os.ParcelFileDescriptor
import android.provider.OpenableColumns
import java.io.File

// Non-exported, single-file read-only provider. Only OS installer receives a temporary URI grant.
class UpdateProvider:ContentProvider(){
    private fun file(uri:Uri):File{
        val ctx=context?:error("No context")
        check(uri.authority==ctx.packageName+".updates"&&uri.path=="/verified-update.apk")
        return File(ctx.cacheDir,"verified-update.apk").also{check(it.isFile)}
    }
    override fun onCreate()=true
    override fun getType(uri:Uri):String="application/vnd.android.package-archive"
    override fun openFile(uri:Uri,mode:String):ParcelFileDescriptor{
        check(mode=="r")
        return ParcelFileDescriptor.open(file(uri),ParcelFileDescriptor.MODE_READ_ONLY)
    }
    override fun query(uri:Uri,projection:Array<out String>?,selection:String?,selectionArgs:Array<out String>?,sortOrder:String?):Cursor{
        val f=file(uri)
        val columns=projection?.toList()?.toTypedArray()?:arrayOf(OpenableColumns.DISPLAY_NAME,OpenableColumns.SIZE)
        return MatrixCursor(columns).apply{addRow(columns.map{when(it){OpenableColumns.DISPLAY_NAME->f.name;OpenableColumns.SIZE->f.length();else->null}})}
    }
    override fun insert(uri:Uri,values:ContentValues?):Uri?=throw UnsupportedOperationException()
    override fun delete(uri:Uri,selection:String?,selectionArgs:Array<out String>?):Int=throw UnsupportedOperationException()
    override fun update(uri:Uri,values:ContentValues?,selection:String?,selectionArgs:Array<out String>?):Int=throw UnsupportedOperationException()
}
