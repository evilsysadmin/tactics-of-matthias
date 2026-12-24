package tacticsmongo

// Journey through the actual authored first independent expedition, using
// genuine Engine/BasicEffects, private catalog and disposable Mongo, with a
// synthetic authenticated account only. The test driver is never built into
// the game or used for real player decisions.
import (
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "net/http"
 "net/http/httptest"
 "reflect"
 "path/filepath"
 "strings"
 "testing"

 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsapi"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticscatalog"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsengine"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsrules"
)

type expeditionAuth struct{}
func(expeditionAuth)Authenticate(_ context.Context,token string)(string,error){
 if token=="synthetic-expedition-owner"{return "ci-expedition-owner",nil}
 return "",errors.New("not authorized")
}
func expeditionRequest(h http.Handler,method,path,token string,body any)*httptest.ResponseRecorder{
 var payload []byte
 if body!=nil{payload,_=json.Marshal(body)}
 req:=httptest.NewRequest(method,path,bytes.NewReader(payload))
 if token!=""{req.Header.Set("Authorization","Bearer "+token)}
 w:=httptest.NewRecorder();h.ServeHTTP(w,req);return w
}
func expeditionMove(member string,to tacticsrules.Cell)tacticsapi.Action{
 x,y:=to.X,to.Y
 return tacticsapi.Action{Kind:"move",MemberID:member,X:&x,Y:&y}
}
func expeditionBoardAt(board tacticsrules.Snapshot,member string,cell tacticsrules.Cell)tacticsrules.Snapshot{
 next:=board
 if board.Phase=="explore"{next.Anchor=cell;return next}
 next.PartyPositions=map[string]tacticsrules.Cell{}
 for id,p:=range board.PartyPositions{next.PartyPositions[id]=p}
 next.PartyPositions[member]=cell
 return next
}
func firstExpeditionStep(board tacticsrules.Snapshot,member string,goal func(tacticsrules.Snapshot)bool)(tacticsrules.Cell,bool){
 start:=board.Anchor
 if board.Phase=="combat"{start=board.PartyPositions[member]}
 type node struct{at,first tacticsrules.Cell;hasFirst bool}
 queue:=[]node{{at:start}}
 seen:=map[tacticsrules.Cell]bool{start:true}
 for i:=0;i<len(queue);i++{
  n:=queue[i];candidate:=expeditionBoardAt(board,member,n.at)
  if n.hasFirst&&goal(candidate){return n.first,true}
  moves,err:=tacticsrules.LegalMoves(candidate,member);if err!=nil{continue}
  for _,move:=range moves{
   if seen[move.To]{continue};seen[move.To]=true
   first:=n.first;if !n.hasFirst{first=move.To}
   queue=append(queue,node{at:move.To,first:first,hasFirst:true})
  }
 }
 return tacticsrules.Cell{},false
}
func chooseExpeditionAction(t *testing.T,run tacticsapi.Run,effects *tacticsengine.BasicEffects,combat tacticsengine.BasicCombat)tacticsapi.Action{
 t.Helper()
 state,board,err:=tacticsengine.DecodeState(run);if err!=nil{t.Fatal(err)}
 member:=""
 if state.Phase=="explore"{
  for _,hero:=range state.Party{if hero.HP>0{member=hero.ID;break}}
  engagement:=map[string]tacticsrules.EnemyEngagement{}
  for id,foe:=range combat.Enemies{distance:=foe.EngageRange;engagement[id]=tacticsrules.EnemyEngagement{AttackReach:foe.Reach,EngageRange:&distance}}
  goal:=func(b tacticsrules.Snapshot)bool{ids,err:=tacticsrules.EngagedEnemies(b,engagement);return err==nil&&len(ids)>0}
  if goal(board){
   moves,err:=tacticsrules.LegalMoves(board,member)
   if err!=nil||len(moves)==0{t.Fatal("no way to initiate encounter")}
   return expeditionMove(member,moves[0].To)
  }
  step,ok:=firstExpeditionStep(board,member,goal)
  if !ok{t.Fatal("authored expedition has no path to the next encounter")}
  return expeditionMove(member,step)
 }
 if state.Phase!="combat"||state.Initiative==nil||state.TurnPhase!="party"{t.Fatal("unresolved enemy action")}
 member=state.Initiative.Order[state.Initiative.Cursor].ID
 profiles,bonus,err:=effects.AttackProfiles(context.Background(),run);if err!=nil{t.Fatal(err)}
 attackable:=func(b tacticsrules.Snapshot)(string,bool){
  for _,id:=range state.EngagedEnemyIDs{
   if _,err:=tacticsrules.DecideAttack(tacticsrules.AttackInput{Board:b,Profiles:profiles,ReachBonus:bonus},member,id);err==nil{return id,true}
  }
  return "",false
 }
 if id,ok:=attackable(board);ok{return tacticsapi.Action{Kind:"attack",MemberID:member,EnemyID:id}}
 if step,ok:=firstExpeditionStep(board,member,func(b tacticsrules.Snapshot)bool{_,ok:=attackable(b);return ok});ok{
  return expeditionMove(member,step)
 }
 // A boxed-in actor must be able to yield, never force a discarded/free turn.
 return tacticsapi.Action{Kind:"wait",MemberID:member}
}

func TestAuthoredExpeditionThroughHTTPAndMongo(t *testing.T){
 store,db,fixtureID:=dbFixture(t)
 path,err:=filepath.Abs("../../../content/expeditions/archivo-sellado")
 if err!=nil{t.Fatal(err)}
 catalog,err:=tacticscatalog.NewDirectory(path);if err!=nil{t.Fatal(err)};defer catalog.Close()
 starter,err:=tacticsengine.NewCampaignStarter(catalog);if err!=nil{t.Fatal(err)}
 effects,err:=tacticsengine.NewBasicEffects(catalog,bytes.NewReader(make([]byte,4096)));if err!=nil{t.Fatal(err)}
 engine,err:=tacticsengine.New(effects);if err!=nil{t.Fatal(err)}
 h,err:=tacticsapi.NewCampaignHandler(expeditionAuth{},store,engine,starter);if err!=nil{t.Fatal(err)}
 const owner="ci-expedition-owner"
 const token="synthetic-expedition-owner"
 request:=map[string]string{"requestId":strings.TrimPrefix(fixtureID,"ci-")}
 guest:=expeditionRequest(h,"POST","/api/tactics/runs","",request)
 if guest.Code!=401{t.Fatal("guest campaign created")}
 created:=expeditionRequest(h,"POST","/api/tactics/runs",token,request)
 if created.Code!=201{t.Fatalf("real authored start failed %d %s",created.Code,created.Body)}
 var initial tacticsapi.Run
 if err:=json.Unmarshal(created.Body.Bytes(),&initial);err!=nil||initial.ID==""{t.Fatal("creation receipt unavailable")}
 t.Cleanup(func(){_,_=db.Collection(CollectionName).DeleteOne(context.Background(),map[string]string{"_id":initial.ID,"owner":owner})})
 combat,err:=catalog.LoadBasicCombat(context.Background(),initial.MapID);if err!=nil{t.Fatal(err)}
 run,ok,err:=store.Load(context.Background(),owner,initial.ID)
 if err!=nil||!ok||run.MapID!="archivo-sellado"||run.WorldVersion!=0{t.Fatal("authored start not persisted")}
 route:="/api/tactics/runs/"+run.ID
 encountered:=map[string]bool{}
 for i:=0;i<160&&run.Status=="active";i++{
  action:=chooseExpeditionAction(t,run,effects,combat)
  bootstrap:=expeditionRequest(h,"GET",route+"/bootstrap",token,nil)
  var projected struct{Legal *tacticsapi.LegalActions `json:"legalActions"`}
  if bootstrap.Code!=200||json.Unmarshal(bootstrap.Body.Bytes(),&projected)!=nil||projected.Legal==nil||
   projected.Legal.MemberID!=action.MemberID{t.Fatal("authenticated projection missing for actual authored world")}
  allowed:=action.Kind=="wait"&&projected.Legal.Wait
  for _,candidate:=range append(projected.Legal.Moves,projected.Legal.Attacks...){
   if reflect.DeepEqual(candidate,action){allowed=true;break}
  }
  if !allowed{t.Fatalf("server did not offer actual legal action %s",action.Kind)}
  oldVersion:=run.WorldVersion
  body:=map[string]any{"expectedWorldVersion":oldVersion,"action":action}
  result:=expeditionRequest(h,"POST",route+"/actions",token,body)
  if result.Code!=200{t.Fatalf("authored action %d version %d rejected %d %s (kind=%s)",i,oldVersion,result.Code,result.Body,action.Kind)}
  replay:=expeditionRequest(h,"POST",route+"/actions",token,body)
  if replay.Code!=409{t.Fatalf("replayed turn %d: %d",i,replay.Code)}
  run,ok,err=store.Load(context.Background(),owner,run.ID)
  if err!=nil||!ok||run.WorldVersion!=oldVersion+1{t.Fatal("authored checkpoint missing")}
  s,_,err:=tacticsengine.DecodeState(run);if err!=nil{t.Fatal(err)}
  if !reflect.DeepEqual(s.PartyMaxHP,map[string]int{"matthias":7,"rook":10,"bishop":6,"knight":8}){t.Fatal("authored max HP lost during checkpoint")}
  for _,id:=range s.EngagedEnemyIDs{encountered[id]=true}
 }
 if run.Status!="completed"||!encountered["centinela"]||!encountered["custodio"]{
  t.Fatalf("authored expedition did not reach victory after %d actions, status %s, encounters %v",run.WorldVersion,run.Status,encountered)
 }
 state,_,err:=tacticsengine.DecodeState(run)
 if err!=nil||state.Phase!="completed"{t.Fatal("terminal authored world invalid")}
 for _,unit:=range state.Enemies{if unit.HP!=0{t.Fatal("victory with living enemies")}}
 // A lost initial response cannot reset even a completed authored campaign.
 retry:=expeditionRequest(h,"POST","/api/tactics/runs",token,request)
 if retry.Code!=200||!strings.Contains(retry.Body.String(),"\"runStatus\":\"completed\""){t.Fatal("terminal campaign reset by create retry")}
 terminal:=expeditionRequest(h,"GET",route+"/bootstrap",token,nil)
 if terminal.Code!=200||strings.Contains(terminal.Body.String(),"\"owner\""){t.Fatal("terminal archive unreadable or leaking owner")}
 t.Logf("AUTHORED_EXPEDITION_COMPLETED map=%s checkpoints=%d encounters=%d",run.MapID,run.WorldVersion,len(encountered))
}
