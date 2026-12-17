package main
import (
 "crypto/ed25519"
 "crypto/rand"
 "encoding/base64"
 "encoding/json"
 "testing"
 "time"
)
func TestOTAManifestVerification(t *testing.T){
 pub,private,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
 now:=time.Now()
 makeEnvelope:=func(m otaManifest)[]byte{
  raw,_:=json.Marshal(m)
  env,_:=json.Marshal(otaEnvelope{base64.StdEncoding.EncodeToString(raw),base64.StdEncoding.EncodeToString(ed25519.Sign(private,raw))})
  return env
 }
 m:=otaManifest{Version:"0.6.1",Expires:now.Add(time.Hour).Format(time.RFC3339),Assets:map[string]otaAsset{"linux-amd64":{"nabu.zip","0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",1024}}}
 data:=makeEnvelope(m)
 if _,err=otaVerify(data,pub,now);err!=nil{t.Fatal(err)}
 var env otaEnvelope;_ =json.Unmarshal(data,&env)
 env.Payload=base64.StdEncoding.EncodeToString([]byte("{}"))
 tampered,_:=json.Marshal(env)
 if _,err=otaVerify(tampered,pub,now);err==nil{t.Fatal("tampering accepted")}
 if _,err=otaVerify(data,pub,now.Add(2*time.Hour));err==nil{t.Fatal("expired manifest accepted")}
 if _,err=otaVerify(data,nil,now);err==nil{t.Fatal("missing trusted key accepted")}
 m.Assets["linux-amd64"]=otaAsset{"../evil.zip","0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",1024}
 if _,err=otaVerify(makeEnvelope(m),pub,now);err==nil{t.Fatal("unsafe path accepted")}
 for _,tc:=range []struct{next,current string;want bool}{{"0.6.1","0.6.0",true},{"0.6.0","0.6.0",false},{"0.5.9","0.6.0",false},{"1.0.0","0.99.0",true}}{
  got,err:=otaNewer(tc.next,tc.current);if err!=nil||got!=tc.want{t.Fatalf("version comparison %v %v",got,err)}
 }
}
