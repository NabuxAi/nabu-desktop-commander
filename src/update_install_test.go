package main

import (
 "archive/zip"
 "os"
 "path/filepath"
 "runtime"
 "testing"
)

func TestOTAExtractRefusesTraversalAndSymlinks(t *testing.T) {
 for _,name:=range []string{"../bad","/absolute","bin/../bad","bin\\bad","link"}{
  dir:=t.TempDir()
  file,e:=os.Create(filepath.Join(dir,"test.zip"));if e!=nil{t.Fatal(e)}
  z:=zip.NewWriter(file)
  h:=&zip.FileHeader{Name:name}
  if name=="link"{h.SetMode(os.ModeSymlink|0777)}else{h.SetMode(0600)}
  w,e:=z.CreateHeader(h);if e!=nil{t.Fatal(e)}
  if _,e=w.Write([]byte("data"));e!=nil{t.Fatal(e)}
  if e=z.Close();e!=nil{t.Fatal(e)}
  if e=file.Close();e!=nil{t.Fatal(e)}
  dest:=filepath.Join(dir,"out");if e=os.Mkdir(dest,0700);e!=nil{t.Fatal(e)}
  if e=otaExtract(file.Name(),dest);e==nil{t.Fatalf("accepted unsafe entry %q",name)}
 }
}

func TestOTASwapRestoresPreviousBinaryAfterFailedProbe(t *testing.T) {
 if runtime.GOOS=="windows"{t.Skip("shell fixture is Unix-only")}
 dir:=t.TempDir()
 target:=filepath.Join(dir,"commander")
 staged:=filepath.Join(dir,"staged")
 old:=[]byte("#!/bin/sh\nprintf 'old\\n'\n")
 if e:=os.WriteFile(target,old,0700);e!=nil{t.Fatal(e)}
 if e:=os.WriteFile(staged,[]byte("#!/bin/sh\nexit 1\n"),0700);e!=nil{t.Fatal(e)}
 if e:=otaSwap(target,staged,"","9.9.9");e==nil{t.Fatal("failed update reported as successful")}
 got,e:=os.ReadFile(target);if e!=nil||string(got)!=string(old){t.Fatalf("rollback did not restore original: %q %v",got,e)}
}
