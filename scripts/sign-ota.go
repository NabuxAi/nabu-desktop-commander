// Run with go run scripts/sign-ota.go VERSION OUTPUT_DIRECTORY.
// OTA_SIGNING_SEED is a base64 Ed25519 seed stored in a protected release secret.
package main
import (
 "crypto/ed25519"
 "crypto/sha256"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "os"
 "path/filepath"
 "strings"
 "time"
)
type asset struct { Name string `json:"name"`; SHA256 string `json:"sha256"`; Size int64 `json:"size"` }
func main(){
 if len(os.Args)!=3 {panic("usage: sign-ota VERSION OUTPUT_DIRECTORY")}
 seed,e:=base64.StdEncoding.DecodeString(os.Getenv("OTA_SIGNING_SEED"));if e!=nil||len(seed)!=ed25519.SeedSize {panic("release signing seed missing or invalid")}
 key:=ed25519.NewKeyFromSeed(seed)
 if base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey))!=os.Getenv("OTA_PUBLIC_KEY"){panic("signing key does not match pinned public key")}
 assets:=map[string]asset{}
 for _,platform:=range []string{"darwin","linux","windows"}{
  for _,arch:=range []string{"amd64","arm64"}{
   id:=platform+"-"+arch
   name:="nabu-commander-"+id+".zip"
   raw,e:=os.ReadFile(filepath.Join(os.Args[2],name));if e!=nil{panic(e)}
   h:=sha256.Sum256(raw)
   assets[id]=asset{name,hex.EncodeToString(h[:]),int64(len(raw))}
  }
 }
 payload,e:=json.Marshal(map[string]any{"version":strings.TrimPrefix(os.Args[1],"v"),"expires":time.Now().UTC().Add(90*24*time.Hour).Format(time.RFC3339),"assets":assets});if e!=nil{panic(e)}
 envelope,e:=json.Marshal(map[string]string{"payload":base64.StdEncoding.EncodeToString(payload),"signature":base64.StdEncoding.EncodeToString(ed25519.Sign(key,payload))});if e!=nil{panic(e)}
 if e=os.WriteFile(filepath.Join(os.Args[2],"ota-manifest.json"),envelope,0644);e!=nil{panic(e)}
 fmt.Println("Signed manifest for six target platforms")
}
