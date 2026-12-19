package com.nabuxai.commander.android

import android.accessibilityservice.AccessibilityService
import android.accessibilityservice.GestureDescription
import android.app.KeyguardManager
import android.graphics.Path
import android.os.Bundle
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo

class CommanderAccessibility : AccessibilityService() {
    companion object { @Volatile var active: CommanderAccessibility? = null }
    override fun onServiceConnected() { active=this }
    override fun onAccessibilityEvent(event: AccessibilityEvent?) {}
    override fun onInterrupt() {}
    override fun onDestroy() { if(active===this)active=null;super.onDestroy() }
    fun performApproved(action:String, app:String, data:String, done:(Boolean,String)->Unit) {
        if((getSystemService(KEYGUARD_SERVICE) as KeyguardManager).isDeviceLocked){done(false,"Device locked");return}
        val root=rootInActiveWindow
        if(root==null||root.packageName?.toString()!=app){done(false,"Approved target app is not foreground");return}
        val focused=root.findFocus(AccessibilityNodeInfo.FOCUS_INPUT)
        if(focused?.isPassword==true){done(false,"Password fields are not supported");return}
        when(action) {
            "type" -> {
                if(focused==null||!focused.isEditable||data.isBlank()||data.length>512){done(false,"No supported editable field");return}
                val args=Bundle().apply{putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE,data)}
                val ok=focused.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT,args)
                done(ok,if(ok)"Text action accepted by target field" else "Target field rejected text")
            }
            "tap","swipe" -> {
                val values=data.split(",").mapNotNull{it.trim().toIntOrNull()}
                if(values.size!=(if(action=="tap")2 else 4)||values.any{it !in 0..1000}){done(false,"Invalid coordinates");return}
                val bounds=android.graphics.Rect();root.getBoundsInScreen(bounds)
                if(bounds.width()<=0||bounds.height()<=0){done(false,"Target window has no visible bounds");return}
                fun x(n:Int)=bounds.left+(bounds.width()-1)*n/1000f
                fun y(n:Int)=bounds.top+(bounds.height()-1)*n/1000f
                val p=Path().apply{moveTo(x(values[0]),y(values[1]));if(action=="swipe")lineTo(x(values[2]),y(values[3]))}
                val g=GestureDescription.Builder().addStroke(GestureDescription.StrokeDescription(p,0,if(action=="tap")80 else 350)).build()
                val ok=dispatchGesture(g,object:GestureResultCallback(){
                    override fun onCompleted(gestureDescription:GestureDescription?){done(true,"Gesture dispatched; application outcome not verified")}
                    override fun onCancelled(gestureDescription:GestureDescription?){done(false,"Gesture cancelled")}
                },null)
                if(!ok)done(false,"Gesture rejected by Android")
            }
            else -> done(false,"Unsupported accessibility action")
        }
    }
}
