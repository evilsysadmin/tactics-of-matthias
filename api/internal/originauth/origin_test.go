package originauth

import (
 "encoding/hex"
 "io"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)
const stamp="1700000000"
const token="test.id.token"
const body=`{"requestId":"0123456789abcdef0123456789abcdef"}`
var proof="soc1_"+strings.Repeat("Q",43)
func now()time.Time{return time.Unix(1700000000,0)}

func TestProtocolMatchesWorkerGoldenVector(t *testing.T){
 received:=hex.EncodeToString(signature(proof,stamp,"POST","/api/tactics/runs",token,[]byte(body)))
 if received!="53c52fd1b332874741130b6446b8ce80aa5f008e63b6c8af796e69d88695ed39"{t.Fatalf("cross-runtime origin signature changed: %s",received)}
}
func signed(method,path,raw,when string)*http.Request{
 r:=httptest.NewRequest(method,"https://tactics-api-staging.shadowops.dpdns.org"+path,strings.NewReader(raw))
 r.Header.Set("Authorization","Bearer "+token)
 r.Header.Set("Content-Type","application/json")
 r.Header.Set(header,"v1."+when+"."+hex.EncodeToString(signature(proof,when,method,r.URL.Path,token,[]byte(raw))))
 return r
}
func TestPrivateOriginBeforeHandlerAndRetainExactBody(t *testing.T){
 calls:=0
 h,err:=New(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  calls++;got,_:=io.ReadAll(r.Body);if string(got)!=body{t.Fatalf("body changed %s",got)}
  if r.Header.Get("Authorization")!="Bearer "+token{t.Fatal("identity token not preserved")}
  w.WriteHeader(201)
 }),proof,now)
 if err!=nil{t.Fatal(err)}
 for i,mutate:=range []func(*http.Request){
  func(r *http.Request){r.Header.Del(header)},
  func(r *http.Request){r.Header.Set(header,"v1."+stamp+"."+strings.Repeat("0",64))},
  func(r *http.Request){r.Header.Set("Authorization","Bearer other.token")},
  func(r *http.Request){r.Body=io.NopCloser(strings.NewReader("changed body"))},
  func(r *http.Request){r.URL.RawQuery="target=other"},
  func(r *http.Request){r.URL.Path="/api/tactics/runs/run-"+strings.Repeat("b",64)+"/actions"},
  func(r *http.Request){r.Method=http.MethodGet},
  func(r *http.Request){r.Header.Add(header,r.Header.Get(header))},
  func(r *http.Request){r.Header.Set("Content-Type","text/plain")},
  func(r *http.Request){r.Header.Add("Content-Type","text/plain")},
  func(r *http.Request){r.Header.Add("Authorization","Bearer "+token)},
  func(r *http.Request){r.Header.Set(header,strings.Repeat(".",maxProof+1))},
 }{
  r:=signed("POST","/api/tactics/runs",body,stamp);mutate(r)
  w:=httptest.NewRecorder();h.ServeHTTP(w,r)
  if w.Code!=403||w.Header().Get("X-ShadowOps-Tactics-Origin-Error")!="proof"{t.Fatalf("denial %d %d",i,w.Code)}
 }
 for _,when:=range []string{"1699999969","1700000006","01700000000","+1700000000"}{
  w:=httptest.NewRecorder();h.ServeHTTP(w,signed("POST","/api/tactics/runs",body,when))
  if w.Code!=403{t.Fatalf("stale/future receipt %d",w.Code)}
 }
 if calls!=0{t.Fatal("denied requests reached gameplay")}
 w:=httptest.NewRecorder();h.ServeHTTP(w,signed("POST","/api/tactics/runs",body,stamp))
 if w.Code!=201||calls!=1{t.Fatal("valid signed command not forwarded")}
}
func TestAuthorizedExactRunRoutesAndInvalidConfig(t *testing.T){
 if _,err:=New(nil,proof,now);err==nil{t.Fatal("nil handler accepted")}
 if _,err:=New(http.NotFoundHandler(),"bad proof",now);err==nil{t.Fatal("bad service key accepted")}
 h,err:=New(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(200)}),proof,now)
 if err!=nil{t.Fatal(err)}
 id:="/api/tactics/runs/run-"+strings.Repeat("a",64)
 for _,r:=range []*http.Request{signed("GET",id+"/bootstrap","",stamp), signed("POST",id+"/actions",body,stamp)}{
  w:=httptest.NewRecorder();h.ServeHTTP(w,r);if w.Code!=200{t.Fatalf("valid exact route %d",w.Code)}
 }
 for _,r:=range []*http.Request{signed("GET",id+"/bootstrap","{}",stamp),
  signed("POST","/api/tactics/runs/other/actions",body,stamp),signed("POST",id+"/actions",strings.Repeat("x",maxBody+1),stamp)}{
  w:=httptest.NewRecorder();h.ServeHTTP(w,r);if w.Code!=403{t.Fatalf("unsafe route %d",w.Code)}
 }
}

// Both allowed clock edges use the exact same Worker signing domain and body.
// This protects rollback compatibility without creating or changing any run.
func TestCanonicalProofLimitsAndClockEdges(t *testing.T){
 calls:=0
 h,err:=New(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  calls++
  data,err:=io.ReadAll(r.Body)
  if err!=nil||len(data)!=int(r.ContentLength){t.Fatal("body not preserved")}
  w.WriteHeader(http.StatusNoContent)
 }),proof,now)
 if err!=nil{t.Fatal(err)}
 path:="/api/tactics/runs/run-"+strings.Repeat("a",64)+"/bootstrap"
 for _,when:=range []string{"1699999970","1700000005"}{
  for _,r:=range []*http.Request{signed("GET",path,"",when),signed("POST","/api/tactics/runs",strings.Repeat("x",maxBody),when)}{
   if len(r.Header.Get(header))>maxProof{t.Fatal("valid receipt exceeds limit")}
   w:=httptest.NewRecorder();h.ServeHTTP(w,r)
   if w.Code!=http.StatusNoContent{t.Fatalf("valid compatible receipt rejected: %d",w.Code)}
  }
 }
 if calls!=4{t.Fatalf("expected four accepted requests, got %d",calls)}
 for _,r:=range []*http.Request{signed("GET",strings.Replace(path,"/runs/","/%72uns/",1),"",stamp),signed("POST","/api/tactics/runs?",body,stamp)}{
  w:=httptest.NewRecorder();h.ServeHTTP(w,r)
  if w.Code!=http.StatusForbidden||w.Header().Get("Cache-Control")!="no-store"{t.Fatal("noncanonical request escaped closed gate")}
 }
 if calls!=4{t.Fatal("noncanonical request reached handler")}
}
