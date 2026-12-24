package tacticsengine

import (
 "bytes"
 "context"
 "encoding/json"
 "net/http/httptest"
 "strings"
 "testing"

 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsapi"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsrules"
)

type basicFixture struct{world PrivateMapContent; combat BasicCombat}
func (c basicFixture)LoadMapContent(_ context.Context,_ string)(PrivateMapContent,error){return c.world,nil}
func (c basicFixture)LoadBasicCombat(_ context.Context,_ string)(BasicCombat,error){return c.combat,nil}
func basicRun(t *testing.T,hp int)(tacticsapi.Run,basicFixture){
 t.Helper()
 grid:=[]string{"#######","#.....#","#.....#","#.....#","#.....#","#######"}
 state:=StateV1{Version:1,Objective:BasicObjective,MapID:"trial",X:2,Y:2,Phase:"combat",TurnPhase:"party",
 Party:[]tacticsrules.PartyMember{{ID:"matthias",HP:hp}},
 PartyPositions:map[string]tacticsrules.Cell{"matthias":{X:2,Y:2}},
 Enemies:[]tacticsrules.Enemy{{ID:"a",HP:2,Cell:tacticsrules.Cell{X:3,Y:2}},{ID:"b",HP:2,Cell:tacticsrules.Cell{X:2,Y:3}}},
 EngagedEnemyIDs:[]string{"a","b"},Initiative:&Initiative{Round:1,Cursor:0,Order:[]tacticsrules.Actor{
 {Kind:"party",ID:"matthias"},{Kind:"enemy",ID:"a"},{Kind:"enemy",ID:"b"}}}}
 raw,err:=json.Marshal(state);if err!=nil{t.Fatal(err)}
 run:=tacticsapi.Run{ID:"owned-run",Owner:"alice",MapID:"trial",WorldVersion:0,Status:"active",
 Map:tacticsapi.Map{ID:"trial",Version:1,Title:"Test-only trial",Grid:grid},State:raw}
 los:=true
 foe:=BasicEnemy{Agility:0,Retaliation:2,Movement:"hold",Reach:1,EngageRange:2,RequiresLineOfSight:&los}
 return run,basicFixture{PrivateMapContent{MapID:"trial",Revision:1,Grid:grid},
 BasicCombat{SchemaVersion:1,MapID:"trial",MapRevision:1,Objective:BasicObjective,RewardPolicy:"none",
 Party:map[string]BasicParty{"matthias":{Agility:100}},Enemies:map[string]BasicEnemy{"a":foe,"b":foe}}}
}
func basicEngine(t *testing.T,c basicFixture)*Engine{
 t.Helper()
 effects,err:=NewBasicEffects(c,bytes.NewReader(make([]byte,128)));if err!=nil{t.Fatal(err)}
 e,err:=New(effects);if err!=nil{t.Fatal(err)}
 return e
}
func attackEnemy(id string)tacticsapi.Action{return tacticsapi.Action{Kind:"attack",MemberID:"matthias",EnemyID:id}}
func TestBasicExpeditionActualDamageAndScopedTurnCompletion(t *testing.T){
 run,c:=basicRun(t,8);e:=basicEngine(t,c)
 first,err:=e.Apply(context.Background(),run,attackEnemy("a"));if err!=nil{t.Fatal(err)}
 state,_,err:=DecodeState(first);if err!=nil{t.Fatal(err)}
 if first.WorldVersion!=1||state.Enemies[0].HP!=0||state.Enemies[1].HP!=2||state.Party[0].HP!=6||
  state.TurnPhase!="party"||len(state.EngagedEnemyIDs)!=1||state.EngagedEnemyIDs[0]!="b"{
  t.Fatalf("first real turn incomplete: %+v",state)
 }
 second,err:=e.Apply(context.Background(),first,attackEnemy("b"));if err!=nil{t.Fatal(err)}
 end,_,err:=DecodeState(second);if err!=nil{t.Fatal(err)}
 if second.WorldVersion!=2||second.Status!="completed"||end.Phase!="completed"||end.Initiative!=nil||
  len(end.EngagedEnemyIDs)!=0||len(end.PartyPositions)!=0||end.Party[0].HP!=6{t.Fatalf("bad completion %+v",end)}
 initial,_,err:=DecodeState(run);if err!=nil||initial.Enemies[0].HP!=2||initial.Party[0].HP!=8{t.Fatal("mutated original snapshot")}
}
func TestBasicEnemyHitDefeatsPartyAndClosesBattle(t *testing.T){
 run,c:=basicRun(t,1);e:=basicEngine(t,c)
 next,err:=e.Apply(context.Background(),run,attackEnemy("a"));if err!=nil{t.Fatal(err)}
 state,_,err:=DecodeState(next);if err!=nil{t.Fatal(err)}
 if next.Status!="defeated"||next.WorldVersion!=1||state.Party[0].HP!=0||state.Enemies[1].HP!=2||
  state.Initiative!=nil||len(state.EngagedEnemyIDs)!=0||len(state.PartyPositions)!=0{t.Fatal("defeat was not resolved")}
}
func TestBasicMoveIntoContactRollsBeforeDamage(t *testing.T){
 run,c:=basicRun(t,8)
 state,_,_:=DecodeState(run);clearCombat(&state);state.Phase="explore";state.X=1;state.Y=2
 state.Enemies=[]tacticsrules.Enemy{{ID:"a",HP:3,Cell:tacticsrules.Cell{X:4,Y:2}}}
 delete(c.combat.Enemies,"b")
 data,_:=json.Marshal(state);run.State=data
 e:=basicEngine(t,c);x,y:=2,2
 next,err:=e.Apply(context.Background(),run,tacticsapi.Action{Kind:"move",MemberID:"matthias",X:&x,Y:&y})
 if err!=nil{t.Fatal(err)}
 after,_,err:=DecodeState(next);if err!=nil{t.Fatal(err)}
 if after.Phase!="combat"||after.X!=2||after.Y!=2||after.TurnPhase!="party"||
  after.Enemies[0].HP!=3||after.Party[0].HP!=8||next.WorldVersion!=1{t.Fatalf("bad encounter start %+v",after)}
}
func TestBasicHTTPPersistsActualCheckpointAndRejectsUnsupportedAuthoring(t *testing.T){
 run,c:=basicRun(t,8);store:=&memory{run:run}
 h,err:=tacticsapi.NewHandler(auth{},store,basicEngine(t,c));if err!=nil{t.Fatal(err)}
 send:=func(body string)*httptest.ResponseRecorder{
 r:=httptest.NewRequest("POST","/api/tactics/runs/owned-run/actions",strings.NewReader(body))
 r.Header.Set("Authorization","Bearer signed-alice");w:=httptest.NewRecorder();h.ServeHTTP(w,r);return w
 }
 action:=`{"expectedWorldVersion":0,"action":{"kind":"attack","memberId":"matthias","enemyId":"a"}}`
 if first:=send(action);first.Code!=200||store.writes!=1{t.Fatalf("actual checkpoint %d %s",first.Code,first.Body)}
 if stale:=send(action);stale.Code!=409||store.writes!=1{t.Fatal("replayed turn wrote state")}
 c.combat.RewardPolicy="unresolved-legacy-reward"
 if _,err:=basicEngine(t,c).Apply(context.Background(),run,attackEnemy("a"));err==nil{t.Fatal("unsupported reward silently omitted")}
 c.combat.RewardPolicy="none";delete(c.combat.Enemies,"b")
 if _,err:=basicEngine(t,c).Apply(context.Background(),run,attackEnemy("a"));err==nil{t.Fatal("missing authored enemy accepted")}
}

func TestBasicWaitConsumesExactlyOneActionAndEnemyResponse(t *testing.T){
 run,c:=basicRun(t,8);e:=basicEngine(t,c)
 next,err:=e.Apply(context.Background(),run,tacticsapi.Action{Kind:"wait",MemberID:"matthias"})
 if err!=nil{t.Fatal(err)}
 state,_,err:=DecodeState(next);if err!=nil{t.Fatal(err)}
 if state.Party[0].HP!=4||state.Turns!=1||next.WorldVersion!=1||state.TurnPhase!="party"||
  state.Enemies[0].HP!=2||state.Enemies[1].HP!=2{t.Fatalf("invalid wait result %+v",state)}
 if _,err:=e.Apply(context.Background(),run,tacticsapi.Action{Kind:"wait",MemberID:"wrong"});err==nil{t.Fatal("unowned actor waited")}
}

func TestBasicProjectionFollowsCommittedActorAndEnemyRoster(t *testing.T){
 run,c:=basicRun(t,8);e:=basicEngine(t,c)
 legal,err:=e.LegalActions(context.Background(),run)
 if err!=nil||legal.MemberID!="matthias"||len(legal.Attacks)!=2||!legal.Wait{t.Fatalf("bad initial projection %+v %v",legal,err)}
 next,err:=e.Apply(context.Background(),run,attackEnemy("a"));if err!=nil{t.Fatal(err)}
 legal,err=e.LegalActions(context.Background(),next)
 if err!=nil||len(legal.Attacks)!=1||legal.Attacks[0].EnemyID!="b"{t.Fatalf("dead target still offered %+v %v",legal,err)}
 done,err:=e.Apply(context.Background(),next,attackEnemy("b"));if err!=nil{t.Fatal(err)}
 legal,err=e.LegalActions(context.Background(),done)
 if err!=nil||legal!=nil{t.Fatal("terminal world had an action projection")}
}
