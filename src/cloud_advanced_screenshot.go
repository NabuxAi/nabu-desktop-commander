package main

import (
 "bytes"
 "context"
 "errors"
 "image"
 "image/jpeg"
 _ "image/png"
 "slices"
 "time"
)

const maxCloudScreenshotBytes = 512 * 1024

// This adapter is deliberately not connected to remote dispatch yet. Cloud
// results need account-scoped ephemeral storage and revocation checks first.
func captureCloudScreenshot(ctx context.Context, cfg Config) ([]byte,error) {
 if !cfg.AllowRemoteScreenshot || !slices.Contains(normalizeCloudAdvancedOptIns(cfg.CloudAdvancedOptIns),cloudScreenshot) {
  return nil,errors.New("screen capture disabled locally")
 }
 approval,cancel:=context.WithTimeout(ctx,30*time.Second)
 err:=controlApprove(approval,ComputerCommand{DeviceID:cfg.DeviceID,Action:Action{Kind:"screenshot"}})
 cancel()
 if err!=nil {return nil,errors.New("local screen capture approval denied")}
 capture,stop:=context.WithTimeout(ctx,30*time.Second)
 defer stop()
 raw,err:=(sysDesktop{}).Screenshot(capture)
 if err!=nil {return nil,err}
 return boundedCloudScreenshot(raw)
}

// Bound decoded dimensions before allocation, resize to at most 1280 pixels,
// then encode a JPEG without original image metadata.
func boundedCloudScreenshot(raw []byte) ([]byte,error) {
 if len(raw)==0 || len(raw)>32*1024*1024 {return nil,errors.New("invalid screenshot size")}
 meta,_,err:=image.DecodeConfig(bytes.NewReader(raw))
 if err!=nil || meta.Width<1 || meta.Height<1 || meta.Width>8192 || meta.Height>8192 ||
  int64(meta.Width)*int64(meta.Height)>32*1024*1024 {return nil,errors.New("invalid screenshot dimensions")}
 src,_,err:=image.Decode(bytes.NewReader(raw))
 if err!=nil {return nil,errors.New("invalid screenshot image")}
 b:=src.Bounds()
 w,h:=b.Dx(),b.Dy()
 if w>1280 || h>1280 {
  if w>=h {h=max(1,h*1280/w);w=1280} else {w=max(1,w*1280/h);h=1280}
 }
 dst:=image.NewRGBA(image.Rect(0,0,w,h))
 for y:=0;y<h;y++ {
  for x:=0;x<w;x++ {
   dst.Set(x,y,src.At(b.Min.X+x*b.Dx()/w,b.Min.Y+y*b.Dy()/h))
  }
 }
 for _,quality:=range []int{75,55,35} {
  var out bytes.Buffer
  if err:=jpeg.Encode(&out,dst,&jpeg.Options{Quality:quality});err!=nil{return nil,err}
  if out.Len()<=maxCloudScreenshotBytes{return out.Bytes(),nil}
 }
 return nil,errors.New("screenshot exceeds result limit")
}
