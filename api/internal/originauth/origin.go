// Package originauth verifies the bounded edge-to-origin receipt. It is
// independent of user identity: the wrapped handler still has to verify the
// JWT and live session. It reuses the audience's existing service credential
// as an HMAC key; the raw credential is never forwarded to the origin.
package originauth

import (
 "bytes"
 "crypto/hmac"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "net/http"
 "regexp"
 "strconv"
 "strings"
 "time"
)

const domain="shadowops:tactics:private-origin:v1"
const header="X-ShadowOps-Tactics-Origin"
const maxBody=4096
// v1 + separators + canonical int64 timestamp + SHA-256 hex. Bound
// the proof before splitting so arbitrary header input cannot grow allocations.
const maxProof=3+20+1+64
var secretPattern=regexp.MustCompile("^soc1_[A-Za-z0-9_-]{43}$")
var runPath=regexp.MustCompile("^/api/tactics/runs/run-[a-f0-9]{64}/(actions|bootstrap)$")

func digest(data []byte)string{
 sum:=sha256.Sum256(data);return hex.EncodeToString(sum[:])
}
func signature(secret,stamp,method,path,token string,body []byte)[]byte{
 mac:=hmac.New(sha256.New,[]byte(secret))
 _,_=mac.Write([]byte(strings.Join([]string{domain,stamp,method,path,digest([]byte(token)),digest(body)},"\n")))
 return mac.Sum(nil)
}
func deny(w http.ResponseWriter,status int){
 w.Header().Set("Content-Type","application/json")
 w.Header().Set("Cache-Control","no-store")
 w.Header().Set("X-ShadowOps-Tactics-Origin-Error","proof")
 w.WriteHeader(status)
 _=json.NewEncoder(w).Encode(map[string]string{"error":"private_origin_required"})
}

func New(next http.Handler,secret string,now func()time.Time)(http.Handler,error){
 if next==nil||now==nil||!secretPattern.MatchString(secret){
  return nil,errors.New("private origin configuration invalid")
 }
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  path:=r.URL.Path
  if (path!="/api/tactics/runs"&&!runPath.MatchString(path))||
   r.URL.RawQuery!=""||r.URL.ForceQuery||r.URL.EscapedPath()!=path {
   deny(w,http.StatusForbidden);return
  }
  method:=http.MethodPost
  if strings.HasSuffix(path,"/bootstrap"){method=http.MethodGet}
  contentTypes:=r.Header.Values("Content-Type")
  if r.Method!=method||(method==http.MethodPost&&(len(contentTypes)!=1||contentTypes[0]!="application/json")){
   deny(w,http.StatusForbidden);return
  }
  auth,proof:=r.Header.Values("Authorization"),r.Header.Values(header)
  if len(auth)!=1||len(proof)!=1||!strings.HasPrefix(auth[0],"Bearer ")||len(auth[0])>8192||len(proof[0])>maxProof{
   deny(w,http.StatusForbidden);return
  }
  token:=strings.TrimPrefix(auth[0],"Bearer ")
  if token==""||strings.ContainsAny(token," \t\r\n"){
   deny(w,http.StatusForbidden);return
  }
  parts:=strings.Split(proof[0],".")
  if len(parts)!=3||parts[0]!="v1"||len(parts[2])!=64{
   deny(w,http.StatusForbidden);return
  }
  ts,err:=strconv.ParseInt(parts[1],10,64)
  current:=now().Unix()
  if err!=nil||strconv.FormatInt(ts,10)!=parts[1]||ts<current-30||ts>current+5{
   deny(w,http.StatusForbidden);return
  }
  actual,err:=hex.DecodeString(parts[2]);if err!=nil||hex.EncodeToString(actual)!=parts[2]{
   deny(w,http.StatusForbidden);return
  }
  var body []byte
  if r.Body!=nil{
   body,err=io.ReadAll(io.LimitReader(r.Body,maxBody+1))
   closeErr:=r.Body.Close()
   if err!=nil||closeErr!=nil||len(body)>maxBody{
    deny(w,http.StatusForbidden);return
   }
  }
  if method==http.MethodGet&&len(body)>0{
   deny(w,http.StatusForbidden);return
  }
  expected:=signature(secret,parts[1],method,path,token,body)
  if !hmac.Equal(actual,expected){deny(w,http.StatusForbidden);return}
  r.Body=io.NopCloser(bytes.NewReader(body));r.ContentLength=int64(len(body))
  // The actual application still checks bearer authorization and ownership.
  next.ServeHTTP(w,r)
 }),nil
}
