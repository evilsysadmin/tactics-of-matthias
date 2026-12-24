package tacticscatalog

import (
 "context"
 "encoding/json"
 "errors"
 "os"
 "path/filepath"
 "strings"
 "testing"

 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsapi"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsengine"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsrules"
)
var ashGrid=[]string{
 "#########","#...#..X#","#.#.#.#.#","#.......#",
 "#.###.#.#","#P......#","#########",
}
func manifestFixture()map[string]any{
 return map[string]any{
  "schemaVersion":1,"mapRevision":3,"mapId":"ash-vault","grid":ashGrid,
  "traps":[]any{map[string]any{
   "id":"vault-slag-vent",
   "cell":map[string]int{"x":5,"y":5},
   "when":[]any{map[string]any{"key":"vaultSlagVentSpent","equals":false}},
   "effects":[]any{
    map[string]any{"type":"set","key":"vaultSlagVentSpent","value":true},
    map[string]any{"type":"damage-party","amount":1},
   },
  }},
 }
}
func writeManifest(t *testing.T,dir,id string,m any){
 t.Helper()
 b,err:=json.Marshal(m);if err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(filepath.Join(dir,id+".json"),b,0600);err!=nil{t.Fatal(err)}
}
func TestCatalogUsesAshVaultRevision3AndKeepsTrapHidden(t *testing.T){
 dir:=t.TempDir()
 writeManifest(t,dir,"ash-vault",manifestFixture())
 c,err:=NewDirectory(dir);if err!=nil{t.Fatal(err)}
 defer c.Close()
 loaded,err:=c.LoadMapContent(context.Background(),"ash-vault")
 if err!=nil||loaded.MapID!="ash-vault"||loaded.Revision!=3||len(loaded.Traps)!=1{
  t.Fatalf("invalid source parity: %+v %v",loaded,err)
 }
 state:=tacticsengine.StateV1{
  Version:1,MapID:"ash-vault",X:4,Y:5,Phase:"explore",TurnPhase:"party",
  Flags:map[string]bool{"vaultSlagVentSpent":false},
  Party:[]tacticsrules.PartyMember{{ID:"matthias",HP:7}},
  Enemies:[]tacticsrules.Enemy{},
 }
 raw,_:=json.Marshal(state)
 run:=tacticsapi.Run{
  ID:"owner-run",Owner:"alice",MapID:"ash-vault",WorldVersion:8,
  Status:"active",Map:tacticsapi.Map{ID:"ash-vault",Version:3,Grid:ashGrid},
  State:raw,
 }
 _,board,err:=tacticsengine.DecodeState(run)
 if err!=nil{t.Fatal(err)}
 move,err:=tacticsrules.DecideMove(board,"matthias",tacticsrules.Cell{X:5,Y:5})
 if err!=nil{t.Fatal(err)}
 staged,err:=tacticsengine.StageMoveEntry(context.Background(),run,move,c)
 if err!=nil{t.Fatal(err)}
 next,_,err:=tacticsengine.DecodeState(staged.Pending)
 if err!=nil||staged.TriggeredTrapID!="vault-slag-vent"||
  next.Party[0].HP!=6||!next.Flags["vaultSlagVentSpent"]||
  staged.Pending.WorldVersion!=8{
  t.Fatalf("expected uncommitted real trap effect: %+v %+v %v",next,staged,err)
 }
 wire,_:=json.Marshal(staged.Pending)
 if strings.Contains(string(wire),"vault-slag-vent")||
  strings.Contains(string(wire),"damage-party"){t.Fatal("private trap leaked")}
 run.Map.Version=4
 if _,err:=tacticsengine.StageMoveEntry(context.Background(),run,move,c);
  !errors.Is(err,tacticsengine.ErrInvalidContent){
  t.Fatalf("map revision drift accepted: %v",err)
 }
}
func TestFailClosedForUnknownAuthoredContent(t *testing.T){
 dir:=t.TempDir()
 c,err:=NewDirectory(dir);if err!=nil{t.Fatal(err)}
 defer c.Close()
 for _,id:=range []string{"absent","../secret","/tmp","a/b","bad.json",""}{
  if _,err:=c.LoadMapContent(context.Background(),id);!errors.Is(err,ErrCatalog){
   t.Errorf("invalid or missing map %q accepted: %v",id,err)
  }
 }
 tests:=map[string]func(map[string]any){
  "unknown-feature":func(m map[string]any){m["treasures"]=[]any{map[string]any{"id":"relic"}}},
  "unknown-effect":func(m map[string]any){
   m["traps"].([]any)[0].(map[string]any)["effects"]=[]any{map[string]any{"type":"grant-gold"}}
  },
  "wrong-revision":func(m map[string]any){m["mapRevision"]=0},
  "wrong-ID":func(m map[string]any){m["mapId"]="impostor"},
  "wrong-schema":func(m map[string]any){m["schemaVersion"]=2},
  "uneven-grid":func(m map[string]any){m["grid"]=[]string{"##","#..#"}},
  "wall-trap":func(m map[string]any){
   m["traps"].([]any)[0].(map[string]any)["cell"]=map[string]int{"x":0,"y":0}
  },
 }
 for name,edit:=range tests{
  m:=manifestFixture();edit(m)
  writeManifest(t,dir,"ash-vault",m)
  if _,err:=c.LoadMapContent(context.Background(),"ash-vault");
   !errors.Is(err,ErrCatalog){t.Errorf("bad %s accepted: %v",name,err)}
 }
}
func TestCatalogDirectoryIsolationAndSize(t *testing.T){
 if _,err:=NewDirectory("relative/maps");!errors.Is(err,ErrCatalog){
  t.Fatal("relative path accepted")
 }
 if _,err:=NewDirectory(filepath.Join(t.TempDir(),"missing"));!errors.Is(err,ErrCatalog){
  t.Fatal("nonexistent root accepted")
 }
 outside:=t.TempDir();inside:=t.TempDir()
 writeManifest(t,outside,"secret",manifestFixture())
 if err:=os.Symlink(filepath.Join(outside,"secret.json"),
  filepath.Join(inside,"secret.json"));err!=nil{t.Skip("symlinks unavailable")}
 c,err:=NewDirectory(inside);if err!=nil{t.Fatal(err)}
 defer c.Close()
 if _,err:=c.LoadMapContent(context.Background(),"secret");
  !errors.Is(err,ErrCatalog){t.Fatalf("symlink escaped private root: %v",err)}
 if err:=os.WriteFile(filepath.Join(inside,"large.json"),
  []byte(strings.Repeat(" ",maxManifestBytes+1)),0600);err!=nil{t.Fatal(err)}
 if _,err:=c.LoadMapContent(context.Background(),"large");
  !errors.Is(err,ErrCatalog){t.Fatalf("oversized manifest accepted: %v",err)}
}

func TestPrivateCampaignStartRequiresExactAuthoredMap(t *testing.T){
 dir:=t.TempDir()
 const mapData=`{"schemaVersion":1,"mapId":"crypt","mapRevision":2,"grid":["#####","#...#","#...#","#####"],"traps":[]}`
 const start=`{"schemaVersion":1,"mapId":"crypt","mapRevision":2,"title":"Test-only","state":{"version":1,"mapId":"crypt","x":1,"y":1,"phase":"explore","turnPhase":"party","party":[{"id":"matthias","hp":4}],"enemies":[]}}`
 if err:=os.WriteFile(filepath.Join(dir,"crypt.json"),[]byte(mapData),0600);err!=nil{t.Fatal(err)}
 catalog,err:=NewDirectory(dir);if err!=nil{t.Fatal(err)};defer catalog.Close()
 builder,err:=tacticsengine.NewCampaignStarter(catalog);if err!=nil{t.Fatal(err)}
 if _,err:=builder.Start(context.Background(),"alice","run-a");err==nil{t.Fatal("made up missing campaign")}
 if err:=os.WriteFile(filepath.Join(dir,"campaign-start.json"),[]byte(start),0600);err!=nil{t.Fatal(err)}
 run,err:=builder.Start(context.Background(),"alice","run-a")
 if err!=nil||run.Owner!="alice"||run.WorldVersion!=0||run.Map.Version!=2{t.Fatalf("start failed %v",err)}
 for _,bad:=range []string{
  strings.Replace(start,`"mapRevision":2`,`"mapRevision":3`,1),
  strings.Replace(start,`"x":1,`,"",1),
  strings.Replace(start,`"hp":4`,`"hp":0`,1),
 } {
  if err:=os.WriteFile(filepath.Join(dir,"campaign-start.json"),[]byte(bad),0600);err!=nil{t.Fatal(err)}
  if _,err:=builder.Start(context.Background(),"alice","run-a");err==nil{t.Fatal("invalid seed accepted")}
 }
}

func TestBasicCombatRequiresExplicitSupportedManifest(t *testing.T){
 dir:=t.TempDir();catalog,err:=NewDirectory(dir);if err!=nil{t.Fatal(err)};defer catalog.Close()
 if _,err:=catalog.LoadBasicCombat(context.Background(),"crypt");err==nil{t.Fatal("missing rules defaulted")}
 const data=`{"schemaVersion":1,"mapId":"crypt","mapRevision":1,"objective":"defeat-all","rewardPolicy":"none","party":{"matthias":{"agility":10,"damageReduction":0}},"enemies":{"a":{"agility":2,"retaliation":1,"movement":"hold","reach":1,"engageRange":2,"requiresLineOfSight":true}}}`
 path:=filepath.Join(dir,"crypt.combat.json")
 if err:=os.WriteFile(path,[]byte(data),0600);err!=nil{t.Fatal(err)}
 rules,err:=catalog.LoadBasicCombat(context.Background(),"crypt")
 if err!=nil||rules.Objective!=tacticsengine.BasicObjective||rules.Enemies["a"].Retaliation!=1{t.Fatal("supported rules unavailable")}
 for _,bad:=range []string{strings.Replace(data,`"rewardPolicy":"none"`,`"rewardPolicy":"legacy"`,1),
  strings.Replace(data,`"retaliation":1,`,`"retaliation":1,"multiStrike":2,`,1)} {
  if err:=os.WriteFile(path,[]byte(bad),0600);err!=nil{t.Fatal(err)}
  if _,err:=catalog.LoadBasicCombat(context.Background(),"crypt");err==nil{t.Fatal("unsupported content accepted")}
 }
}

func TestBasicCampaignCannotStartWithoutAdmittedRules(t *testing.T){
 dir:=t.TempDir()
 const mapData=`{"schemaVersion":1,"mapId":"crypt","mapRevision":1,"grid":["#####","#...#","#...#","#####"],"traps":[]}`
 const start=`{"schemaVersion":1,"mapId":"crypt","mapRevision":1,"title":"Test-only","state":{"version":1,"objective":"defeat-all","mapId":"crypt","x":1,"y":1,"phase":"explore","party":[{"id":"matthias","hp":4}],"enemies":[{"id":"a","hp":2,"cell":{"x":3,"y":2}}]}}`
 const combat=`{"schemaVersion":1,"mapId":"crypt","mapRevision":1,"objective":"defeat-all","rewardPolicy":"none","party":{"matthias":{"agility":10,"damageReduction":0}},"enemies":{"a":{"agility":2,"retaliation":1,"movement":"hold","reach":1,"engageRange":2,"requiresLineOfSight":true}}}`
 for path,content:=range map[string]string{"crypt.json":mapData,"campaign-start.json":start}{
  if err:=os.WriteFile(filepath.Join(dir,path),[]byte(content),0600);err!=nil{t.Fatal(err)}
 }
 catalog,err:=NewDirectory(dir);if err!=nil{t.Fatal(err)};defer catalog.Close()
 builder,err:=tacticsengine.NewCampaignStarter(catalog);if err!=nil{t.Fatal(err)}
 if _,err:=builder.Start(context.Background(),"alice","run-a");err==nil{t.Fatal("created incomplete basic campaign")}
 if err:=os.WriteFile(filepath.Join(dir,"crypt.combat.json"),[]byte(combat),0600);err!=nil{t.Fatal(err)}
 if _,err:=builder.Start(context.Background(),"alice","run-a");err!=nil{t.Fatal(err)}
}
