package main

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "os"
 "os/exec"
 "runtime"
 "slices"
 "strconv"
 "strings"
 "time"
)

type ComputerCommand struct {
 DeviceID string `json:"device_id"`
 Action Action `json:"action"`
 Volume *int `json:"volume,omitempty"`
 Muted *bool `json:"muted,omitempty"`
}
func validateComputerCommand(c *ComputerCommand)error{
 if c.DeviceID==""||len(c.DeviceID)>128{return errors.New("invalid device")}
 switch c.Action.Kind{
 case "set_volume":if c.Volume==nil||*c.Volume<0||*c.Volume>100||c.Muted!=nil{return errors.New("volume must be 0-100")}
 case "set_mute":if c.Muted==nil||c.Volume!=nil{return errors.New("muted boolean required")}
 case "volume_status":if c.Volume!=nil||c.Muted!=nil{return errors.New("no volume argument required")}
 case "move","click","drag","scroll","type","key":
  if c.Volume!=nil||c.Muted!=nil{return errors.New("unexpected audio arguments")}
  if len(c.Action.Text)>512{return errors.New("text exceeds local approval limit")}
  return validateAction(&c.Action)
 default:return errors.New("unsupported computer action")
 }
 return nil
}
func controlCapabilities(cfg Config)[]string{
 if !slices.Contains([]string{"darwin","windows","linux"},runtime.GOOS){return nil}
 if runtime.GOOS=="linux"{
  if os.Getenv("DISPLAY")==""{return nil}
  if _,e:=exec.LookPath("zenity");e!=nil{return nil}
 }
 var a []string
 if cfg.AllowRemoteInput{
  enabled:=true
  if runtime.GOOS=="linux"{_,e:=exec.LookPath("xdotool");enabled=e==nil}
  if enabled {for _,v:=range []string{"move","click","drag","scroll","type","key"}{a=append(a,"control:"+v)}}
 }
 if cfg.AllowRemoteAudio{
  enabled:=true
  if runtime.GOOS=="linux"{_,e:=exec.LookPath("pactl");enabled=e==nil}
  if enabled {for _,v:=range []string{"set_volume","set_mute","volume_status"}{a=append(a,"control:"+v)}}
 }
 return a
}
func desktopControlDispatchAllowed(d *Device,j *Job)bool{
 if j.Operation!="desktop_control"{return true}
 var p ComputerCommand
 return time.Since(j.Created)<2*time.Minute&&json.Unmarshal([]byte(j.Path),&p)==nil&&validateComputerCommand(&p)==nil&&d.ID==p.DeviceID&&d.Owner==j.Owner&&slices.Contains(d.DesktopActions,"control:"+p.Action.Kind)&&advancedComputerDispatchAllowed(d,j,p.Action.Kind)
}
func computerToolDefinition()map[string]any{
 return cloudTool("computer_action","Locally approved mouse, keyboard and sound action on an opted-in desktop. Coordinates 0–1000 relative to primary display. No arbitrary shell.",map[string]any{
 "device_id":map[string]string{"type":"string"},
 "action":map[string]any{"type":"object","additionalProperties":false,"required":[]string{"action"},"properties":map[string]any{
 "action":map[string]any{"type":"string","enum":[]string{"move","click","drag","scroll","type","key","set_volume","set_mute","volume_status"}},
 "x":map[string]string{"type":"integer"},"y":map[string]string{"type":"integer"},"x2":map[string]string{"type":"integer"},"y2":map[string]string{"type":"integer"},"dy":map[string]string{"type":"integer"},"count":map[string]string{"type":"integer"},"button":map[string]string{"type":"string"},"text":map[string]string{"type":"string"},"keys":map[string]any{"type":"array","items":map[string]string{"type":"string"}}}},
 "volume":map[string]string{"type":"integer"},"muted":map[string]string{"type":"boolean"}},[]string{"device_id","action"},false)
}
func (g *Gateway) cloudComputerCommand(c cloudClaims,grant cloudGrant,args json.RawMessage)map[string]any{
 if !grant.AllowDeviceCommands||!hasCloudScope(c.Scope,"commander:control"){return cloudError("explicit device command grant required")}
 var p ComputerCommand
 if pilotDecode(args,&p)!=nil||validateComputerCommand(&p)!=nil||!grant.permits(p.DeviceID){return cloudError("invalid or unauthorized action")}
 g.mu.Lock();defer g.mu.Unlock()
 d:=g.state.Devices[p.DeviceID]
 if d==nil||d.Owner!=c.Subject||!cloudOnline(d)||!slices.Contains(d.DesktopActions,"control:"+p.Action.Kind){return cloudError("device offline or capability disabled")}
 if cloudAdvancedControlEnabled() && (c.Exp<=time.Now().Unix() || !advancedComputerAllowed(d,c.Subject,c.Scope,p.Action.Kind)){return cloudError("independent capability grant required")}
 if len(g.state.Jobs)>=10000{return cloudError("job history full")}
 for _,j:=range g.state.Jobs{if j.DeviceID==d.ID&&j.Operation=="desktop_control"&&((j.Status=="running"&&time.Since(j.Started)<3*time.Minute)||(j.Status=="queued"&&time.Since(j.Created)<2*time.Minute)){return cloudError("device has an active control request")}}
 b,_:=json.Marshal(p);j:=&Job{ID:token()[:24],DeviceID:d.ID,Owner:c.Subject,CloudSubject:c.Subject,Operation:"desktop_control",Path:string(b),Timeout:90,Status:"queued",Created:time.Now().UTC()}
 if cloudAdvancedControlEnabled(){j.CloudAdvancedScope=advancedComputerCapability(p.Action.Kind).scope(); j.CloudAdvancedExpires=j.Created.Add(90*time.Second); if exp:=time.Unix(c.Exp,0);exp.Before(j.CloudAdvancedExpires){j.CloudAdvancedExpires=exp}}
 if e:=g.persistScopedCommand(j);e!=nil{return cloudError(e.Error())};return cloudText(cloudJobStatus(j))
}
func controlApprove(ctx context.Context,p ComputerCommand)error{
 raw,_:=json.Marshal(p)
 // The complete structured request is displayed. No executable code is
 // constructed from the remote request. Denial/timeouts fail closed.
 return approveLocalMessage(ctx,"Nabu Commander request:\n"+string(raw))
}
func approveLocalMessage(ctx context.Context,msg string)error{
 switch runtime.GOOS {
 case "darwin":
  script:=`on run argv
 display dialog (item 1 of argv) with title "Nabu Commander — Approve remote action" buttons {"Deny", "Approve"} default button "Deny" cancel button "Deny" giving up after 30
 if gave up of result then error "Approval expired"
end run`
  return exec.CommandContext(ctx,"/usr/bin/osascript","-e",script,msg).Run()
 case "linux":
  return exec.CommandContext(ctx,"/usr/bin/zenity","--question","--title=Nabu Commander","--text="+msg,"--no-wrap","--timeout=30","--default-cancel","--ok-label=Approve","--cancel-label=Deny").Run()
 case "windows":
  const script=`Add-Type -AssemblyName System.Windows.Forms
 $message=[Console]::In.ReadToEnd()
 if ([System.Windows.Forms.MessageBox]::Show($message,'Nabu Commander',[System.Windows.Forms.MessageBoxButtons]::YesNo,[System.Windows.Forms.MessageBoxIcon]::Question,[System.Windows.Forms.MessageBoxDefaultButton]::Button2) -ne 'Yes') {exit 1}`
  shell,e:=checkPowerShell();if e!=nil{return e}
  _,e=runTool(ctx,[]byte(msg),shell,"-NoProfile","-NonInteractive","-EncodedCommand",psEncoded(script));return e
 }
 return errors.New("approval unavailable")
}
func audioCommand(ctx context.Context,p ComputerCommand)(string,error){
 switch runtime.GOOS{
 case "darwin":
  args:=[]string{}
  if p.Action.Kind=="set_volume"{args=append(args,"-e","set volume output volume "+strconv.Itoa(*p.Volume))}
  if p.Action.Kind=="set_mute"{args=append(args,"-e","set volume output muted "+strconv.FormatBool(*p.Muted))}
  args=append(args,"-e","get volume settings")
  b,e:=runTool(ctx,nil,"/usr/bin/osascript",args...);return strings.TrimSpace(string(b)),e
 case "linux":
  if p.Action.Kind=="set_volume"{if _,e:=runTool(ctx,nil,"pactl","set-sink-volume","@DEFAULT_SINK@",strconv.Itoa(*p.Volume)+"%");e!=nil{return "",e}}
  if p.Action.Kind=="set_mute"{value:="0";if *p.Muted{value="1"};if _,e:=runTool(ctx,nil,"pactl","set-sink-mute","@DEFAULT_SINK@",value);e!=nil{return "",e}}
  vol,e:=runTool(ctx,nil,"pactl","get-sink-volume","@DEFAULT_SINK@");if e!=nil{return "",e}
  mute,e:=runTool(ctx,nil,"pactl","get-sink-mute","@DEFAULT_SINK@");return strings.TrimSpace(string(vol)+" "+string(mute)),e
 case "windows":
  raw,_:=json.Marshal(p)
  b,e:=runTool(ctx,raw,"powershell","-NoProfile","-NonInteractive","-EncodedCommand",psEncoded(windowsAudioScript));return strings.TrimSpace(string(b)),e
 }
 return "",errors.New("audio unavailable")
}
func executeDesktopControl(ctx context.Context,j *Job,cfg Config)Result{
 deny:=func(s string)Result{return Result{ExitCode:1,Error:s}}
 var p ComputerCommand
 if json.Unmarshal([]byte(j.Path),&p)!=nil||validateComputerCommand(&p)!=nil||p.DeviceID!=cfg.DeviceID||time.Since(j.Created)>=2*time.Minute||!slices.Contains(controlCapabilities(cfg),"control:"+p.Action.Kind){return deny("invalid, expired or locally disabled action")}
 if !advancedComputerLocalAllowed(cfg,j,p.Action.Kind){return deny("independent local capability disabled or expired")}
 if j.CloudAdvancedScope!="" {
  var stop context.CancelFunc
  ctx,stop=context.WithDeadline(ctx,j.CloudAdvancedExpires);defer stop()
 }
 approval,cancel:=context.WithTimeout(ctx,30*time.Second)
 e:=controlApprove(approval,p);cancel();if e!=nil{return deny("local approval denied or unavailable")}
 if !slices.Contains(controlCapabilities(cfg),"control:"+p.Action.Kind)||!advancedComputerLocalAllowed(cfg,j,p.Action.Kind){return deny("local capability no longer available or expired")}
 switch p.Action.Kind{
 case "set_volume","set_mute","volume_status":
  s,e:=audioCommand(ctx,p);if e!=nil{return deny(e.Error())};return Result{ExitCode:0,Stdout:s}
 default:
  if e:=(sysDesktop{}).Do(ctx,p.Action);e!=nil{return deny(e.Error())}
  return Result{ExitCode:0,Stdout:fmt.Sprintf("%s event dispatched; application outcome not verified",p.Action.Kind)}
 }
}
const windowsAudioScript=`$ErrorActionPreference='Stop'
Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
[ComImport, Guid("BCDE0395-E52F-467C-8E3D-C4579291692E")] class MMDeviceEnumerator {}
[ComImport, Guid("A95664D2-9614-4F35-A746-DE8DB63617E6"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)] interface IMMDeviceEnumerator {
 [PreserveSig] int EnumAudioEndpoints(int flow, int mask, out IntPtr devices);
 [PreserveSig] int GetDefaultAudioEndpoint(int flow, int role, out IMMDevice device);
}
[ComImport, Guid("D666063F-1587-4E43-81F1-B948E807363F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)] interface IMMDevice {
 [PreserveSig] int Activate(ref Guid iid,int ctx,IntPtr parameters,[MarshalAs(UnmanagedType.IUnknown)]out object result);
}
[ComImport, Guid("5CDF2C82-841E-4546-9722-0CF74078229A"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)] interface IAudioEndpointVolume {
 [PreserveSig] int RegisterControlChangeNotify(IntPtr callback); [PreserveSig] int UnregisterControlChangeNotify(IntPtr callback);
 [PreserveSig] int GetChannelCount(out uint channels); [PreserveSig] int SetMasterVolumeLevel(float db,ref Guid context);
 [PreserveSig] int SetMasterVolumeLevelScalar(float scalar,ref Guid context);
 [PreserveSig] int GetMasterVolumeLevel(out float db); [PreserveSig] int GetMasterVolumeLevelScalar(out float scalar);
 [PreserveSig] int SetChannelVolumeLevel(uint channel,float db,ref Guid context); [PreserveSig] int SetChannelVolumeLevelScalar(uint channel,float scalar,ref Guid context);
 [PreserveSig] int GetChannelVolumeLevel(uint channel,out float db); [PreserveSig] int GetChannelVolumeLevelScalar(uint channel,out float scalar);
 [PreserveSig] int SetMute([MarshalAs(UnmanagedType.Bool)] bool mute,ref Guid context); [PreserveSig] int GetMute([MarshalAs(UnmanagedType.Bool)] out bool mute);
}
public static class NabuAudio {
 public static string Apply(string action,int percent,bool mute){
 var en=(IMMDeviceEnumerator)new MMDeviceEnumerator(); IMMDevice d;
 Marshal.ThrowExceptionForHR(en.GetDefaultAudioEndpoint(0,1,out d));
 Guid iid=typeof(IAudioEndpointVolume).GUID;object o;
 Marshal.ThrowExceptionForHR(d.Activate(ref iid,23,IntPtr.Zero,out o));
 var a=(IAudioEndpointVolume)o;Guid ctx=Guid.Empty;
 if(action=="set_volume")Marshal.ThrowExceptionForHR(a.SetMasterVolumeLevelScalar(percent/100f,ref ctx));
 if(action=="set_mute")Marshal.ThrowExceptionForHR(a.SetMute(mute,ref ctx));
 float v;bool m;Marshal.ThrowExceptionForHR(a.GetMasterVolumeLevelScalar(out v));Marshal.ThrowExceptionForHR(a.GetMute(out m));
 return "Volume: "+Math.Round(v*100)+"%; muted: "+m;
 }
}
'@
$p=[Console]::In.ReadToEnd()|ConvertFrom-Json
[NabuAudio]::Apply([string]$p.action.action,[int]$p.volume,[bool]$p.muted)`
