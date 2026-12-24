package tacticsapi

import (
 "context"
 "encoding/json"
 "net/http"
 "strings"
 "sync"
 "testing"
)

type campaignMemory struct{*memoryStore; insertions int}
func(s *campaignMemory)InsertNew(_ context.Context,owner string,r Run)(bool,error){
 s.mu.Lock();defer s.mu.Unlock()
 key:=owner+":"+r.ID
 if _,ok:=s.runs[key];ok{return false,nil}
 s.insertions++
 s.runs[key]=r
 return true,nil
}
type testStarter struct{}
func(testStarter)Start(_ context.Context,owner,id string)(Run,error){
 return Run{ID:id,Owner:owner,MapID:"crypt",WorldVersion:0,Status:"active",
 Map:Map{ID:"crypt",Version:1,Title:"Test-only fixture",Grid:[]string{"####","#..#","####"}},
 State:json.RawMessage(`{"test":true}`)},nil
}

const seedRequest=`{"requestId":"0123456789abcdef0123456789abcdef"}`
func TestCampaignCreationOwnerAndIdempotency(t *testing.T){
 store:=&campaignMemory{memoryStore:newStore()}
 h,err:=NewCampaignHandler(tokenAuth{},store,&rules{},testStarter{})
 if err!=nil{t.Fatal(err)}
 var wg sync.WaitGroup
 codes:=make(chan int,12)
 for i:=0;i<12;i++{wg.Add(1);go func(){defer wg.Done()
  res:=call(h,req("POST","/api/tactics/runs","signed-alice",seedRequest))
  codes<-res.Code
 }()}
 wg.Wait();close(codes)
 created:=0
 for c:=range codes{if c==201{created++}else if c!=200{t.Fatalf("status %d",c)}}
 if created!=1||store.insertions!=1{t.Fatalf("duplicate campaign %d %d",created,store.insertions)}
 id:=campaignRunID("alice","0123456789abcdef0123456789abcdef")
 // Persisted checkpoint must survive a retry rather than get replaced.
 store.mu.Lock();saved:=store.runs["alice:"+id];saved.WorldVersion=3;saved.State=json.RawMessage(`{"checkpoint":true}`);store.runs["alice:"+id]=saved;store.mu.Unlock()
 replay:=call(h,req("POST","/api/tactics/runs","signed-alice",seedRequest))
 if replay.Code!=200||!strings.Contains(replay.Body.String(),"\"checkpoint\":true")||strings.Contains(replay.Body.String(),"\"owner\""){
  t.Fatalf("replay did not preserve state: %d %s",replay.Code,replay.Body)
 }
 other:=call(h,req("POST","/api/tactics/runs","signed-bob",seedRequest))
 if other.Code!=201||strings.Contains(other.Body.String(),id)||store.insertions!=2{t.Fatal("request ID collision crossed owner scope")}
 if w:=call(h,req("GET","/api/tactics/runs/"+id+"/bootstrap","signed-bob",""));w.Code!=404{t.Fatal("cross-owner bootstrap")}
}
func TestCampaignRejectsUntrustedStateAndUnavailableStarter(t *testing.T){
 store:=&campaignMemory{memoryStore:newStore()}
 h,_:=NewCampaignHandler(tokenAuth{},store,&rules{},testStarter{})
 for _,tc:=range []struct{token,body string;status int}{
  {"",seedRequest,401},{"signed-alice",`{"requestId":"bad"}`,400},
  {"signed-alice",`{"requestId":"0123456789abcdef0123456789abcdef","owner":"bob","state":{}}`,400},
  {"signed-alice",seedRequest+" {}",400},
 }{
  w:=call(h,req(http.MethodPost,"/api/tactics/runs",tc.token,tc.body));if w.Code!=tc.status{t.Errorf("%d want %d",w.Code,tc.status)}
 }
 if store.insertions!=0{t.Fatal("malformed creation wrote state")}
 original,_:=NewHandler(tokenAuth{},store,&rules{})
 if w:=call(original,req("POST","/api/tactics/runs","signed-alice",seedRequest));w.Code!=404{t.Fatal("legacy handler exposed creation")}
 if _,err:=NewCampaignHandler(tokenAuth{},store,&rules{},nil);err==nil{t.Fatal("missing starter accepted")}
}

type unavailableIdentity struct{}
func(unavailableIdentity)Authenticate(_ context.Context,_ string)(string,error){return "",ErrAuthenticationUnavailable}
func TestIdentityFailureIsServiceUnavailableNotRelogin(t *testing.T){
 store:=&campaignMemory{memoryStore:newStore()}
 h,err:=NewCampaignHandler(unavailableIdentity{},store,&rules{},testStarter{})
 if err!=nil{t.Fatal(err)}
 for _,test:=range []struct{method,path,body string}{
  {"POST","/api/tactics/runs",seedRequest},
  {"GET","/api/tactics/runs/run-1/bootstrap",""},
  {"POST","/api/tactics/runs/run-1/actions",`{"expectedWorldVersion":0,"action":{"kind":"wait","memberId":"matthias"}}`},
 }{
  r:=call(h,req(test.method,test.path,"signed",test.body))
  if r.Code!=503{t.Fatalf("authority downtime forced login: %d",r.Code)}
 }
 if store.loaded!=0||store.insertions!=0||store.swaps!=0{t.Fatal("unavailable authority accessed storage")}
}
