package main

import (
 "bytes"
 "context"
 "image"
 "image/jpeg"
 "image/png"
 "testing"
)

func TestBoundedCloudScreenshot(t *testing.T) {
 var raw bytes.Buffer
 if err:=png.Encode(&raw,image.NewRGBA(image.Rect(0,0,1920,1080)));err!=nil{t.Fatal(err)}
 result,err:=boundedCloudScreenshot(raw.Bytes())
 if err!=nil {t.Fatal(err)}
 if len(result)>maxCloudScreenshotBytes {t.Fatal("oversized result")}
 meta,err:=jpeg.DecodeConfig(bytes.NewReader(result))
 if err!=nil || meta.Width!=1280 || meta.Height!=720 {t.Fatalf("unexpected image: %+v %v",meta,err)}
 if _,err:=boundedCloudScreenshot([]byte("invalid"));err==nil {t.Fatal("invalid image accepted")}
}

func TestCloudScreenshotDefaultDenied(t *testing.T) {
 for _,cfg:=range []Config{
  {},
  {AllowRemoteScreenshot:true},
  {CloudAdvancedOptIns:[]CloudAdvancedCapability{cloudScreenshot}},
 }{
  if _,err:=captureCloudScreenshot(context.Background(),cfg);err==nil {t.Fatal("screenshot without both opt-ins accepted")}
 }
}
