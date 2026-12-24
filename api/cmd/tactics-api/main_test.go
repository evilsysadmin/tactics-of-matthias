package main

import (
 "bytes"
 "context"
 "encoding/base64"
 "errors"
 "net/http"
 "net/http/httptest"
 "path/filepath"
 "strings"
 "testing"
)
func TestStagingConfigRequiresIsolatedSecureAtlas(t *testing.T){
 env:=map[string]string{"ENVIRONMENT":"staging","TACTICS_MONGO_URI":"mongodb+srv://test-user:test-password@cluster0.example.mongodb.net/shadowops_tactics_staging?tls=true&authSource=admin&retryWrites=true&w=majority",
 "TACTICS_IDENTITY_FRESHNESS_CREDENTIAL":"soc1_"+base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{7},32)),
 "TACTICS_CONTENT_ROOT":"/srv/tactics/content/archivo-sellado","TACTICS_BUILD_SHA":strings.Repeat("a",40)}
 if _,err:=configuration(func(k string)string{return env[k]});err!=nil{t.Fatal(err)}
 for _,bad:=range []struct{key,val string}{
  {"ENVIRONMENT","production"},{"TACTICS_MONGO_URI",strings.Replace(env["TACTICS_MONGO_URI"],database,"shadowops_identity_staging",1)},
  {"TACTICS_MONGO_URI",strings.Replace(env["TACTICS_MONGO_URI"],"tls=true","tls=false",1)},
  {"TACTICS_MONGO_URI",env["TACTICS_MONGO_URI"]+"&tlsInsecure=true"},
  {"TACTICS_MONGO_URI",strings.Replace(env["TACTICS_MONGO_URI"],".mongodb.net",".untrusted.test",1)},
  {"TACTICS_MONGO_URI",env["TACTICS_MONGO_URI"]+"&tls=true"},
  {"TACTICS_CONTENT_ROOT","relative"},{"TACTICS_IDENTITY_FRESHNESS_CREDENTIAL","user-session"},{"TACTICS_BUILD_SHA","main"},
 }{
  if _,err:=configuration(func(k string)string{if k==bad.key{return bad.val};return env[k]});err==nil{t.Errorf("accepted unsafe %s",bad.key)}
 }
}
func TestRuntimeRoutesDoNotLeakOrAdvertiseReadinessOnFailure(t *testing.T){
 game:=http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(401)})
 h:=runtimeHTTP(game,strings.Repeat("b",40),func(context.Context)error{return errors.New("private diagnosis redacted")})
 for path,want:=range map[string]int{"/api/health":200,"/api/ready":503,"/api/release":200,
  "/api/tactics/runs/run-1/bootstrap":401,"/":404,"/api/chronicles/runs":404}{
  w:=httptest.NewRecorder();h.ServeHTTP(w,httptest.NewRequest("GET",path,nil))
  if w.Code!=want||strings.Contains(w.Body.String(),"private diagnosis"){t.Fatalf("%s status %d",path,w.Code)}
 }
 w:=httptest.NewRecorder();h.ServeHTTP(w,httptest.NewRequest("GET","/api/release",nil))
 if !strings.Contains(w.Body.String(),strings.Repeat("b",40))||!strings.Contains(w.Body.String(),"staging"){t.Fatal("release identity missing")}
}

func TestPackageAdmissionUsesRealAuthoredWorldAndExactBuiltRevision(t *testing.T){
 root,err:=filepath.Abs("../../../content/expeditions/archivo-sellado");if err!=nil{t.Fatal(err)}
 old:=buildSHA;buildSHA=strings.Repeat("a",40);t.Cleanup(func(){buildSHA=old})
 t.Setenv("ENVIRONMENT","staging");t.Setenv("TACTICS_BUILD_SHA",buildSHA);t.Setenv("TACTICS_CONTENT_ROOT",root)
 if err:=checkPackage();err!=nil{t.Fatal(err)}
 t.Setenv("TACTICS_BUILD_SHA",strings.Repeat("b",40))
 if err:=checkPackage();err==nil{t.Fatal("incorrect source revision admitted")}
 t.Setenv("TACTICS_BUILD_SHA",buildSHA);t.Setenv("TACTICS_CONTENT_ROOT",t.TempDir())
 if err:=checkPackage();err==nil{t.Fatal("missing authored content admitted")}
}
