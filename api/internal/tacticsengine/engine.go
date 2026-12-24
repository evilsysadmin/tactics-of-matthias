// Package tacticsengine bridges authenticated API runs to the real Tactics
// legality rules. This is not a complete game engine: the mandatory Effects
// port must resolve initiative, AI, authored content, damage and rewards.
// A caller cannot construct an engine without a complete effects resolver.
package tacticsengine

import (
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "reflect"

 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsapi"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsrules"
)

var ErrCorruptRun=errors.New("invalid server-authored Tactics state")
var ErrInvalidOutcome=errors.New("invalid authoritative Tactics outcome")
const MaxStateBytes=256*1024

type Initiative struct{
 Round int `json:"round"`
 Cursor int `json:"cursor"`
 Order []tacticsrules.Actor `json:"order"`
}

// StateV1 is exclusively a server-persisted world. It is NEVER supplied to
// Apply by HTTP callers. The grid is not stored here: it comes from Run.Map,
// which belongs to the server-authorized run.
type StateV1 struct{
 Version int `json:"version"`
 Objective string `json:"objective,omitempty"`
 MapID string `json:"mapId"`
 X int `json:"x"`
 Y int `json:"y"`
 Phase string `json:"phase"`
 TurnPhase string `json:"turnPhase"`
 Turns int `json:"turns,omitempty"`
 Direction int `json:"direction,omitempty"`
 Flags map[string]bool `json:"flags,omitempty"`
 Party []tacticsrules.PartyMember `json:"party"`
 PartyMaxHP map[string]int `json:"partyMaxHp,omitempty"`
 PartyPositions map[string]tacticsrules.Cell `json:"partyPositions,omitempty"`
 Enemies []tacticsrules.Enemy `json:"enemies"`
 // This server-persisted encounter subset is not supplied by HTTP actions.
 // Distant, non-engaged living enemies must never receive a combat turn.
 EngagedEnemyIDs []string `json:"engagedEnemyIds,omitempty"`
 Initiative *Initiative `json:"initiative,omitempty"`
}

// Effects must implement all consequences of an already validated action.
// There is no production default: trap handling, content, enemy AI, status,
// rewards and actual scheduler advancement must be explicit.
type Effects interface{
 AttackProfiles(context.Context,tacticsapi.Run)(map[string]tacticsrules.AttackProfile,map[string]int,error)
 ResolveMove(context.Context,tacticsapi.Run,tacticsrules.Decision)(tacticsapi.Run,error)
 ResolveAttack(context.Context,tacticsapi.Run,tacticsrules.AttackDecision)(tacticsapi.Run,error)
}
type WaitEffects interface{
 ResolveWait(context.Context,tacticsapi.Run,string)(tacticsapi.Run,error)
}
type Engine struct{effects Effects}
func(e *Engine)SupportsWait()bool{
 if e==nil{return false}
 _,ok:=e.effects.(WaitEffects)
 return ok
}
var _ tacticsapi.Engine=(*Engine)(nil)
var _ tacticsapi.ActionProjector=(*Engine)(nil)
func(e *Engine) LegalActions(ctx context.Context,run tacticsapi.Run)(*tacticsapi.LegalActions,error){
 if e==nil||e.effects==nil{return nil,ErrCorruptRun}
 if run.Status!="active"{return nil,nil}
 projection,ok:=e.effects.(tacticsapi.ActionProjector)
 if !ok{return nil,nil}
 return projection.LegalActions(ctx,run)
}

func New(effects Effects)(*Engine,error){
 if effects==nil{return nil,errors.New("real Tactics gameplay effects resolver is required")}
 return &Engine{effects:effects},nil
}
func present(known map[string]json.RawMessage,keys ...string)bool{
 for _,key:=range keys{
  data,ok:=known[key]
  if !ok || len(data)==0 || bytes.Equal(bytes.TrimSpace(data),[]byte("null")){return false}
 }
 return true
}
func inside(grid []string,cell tacticsrules.Cell)bool{
 if cell.Y<0 || cell.Y>=len(grid) || len(grid)==0{return false}
 if cell.X<0 || cell.X>=len(grid[cell.Y]){return false}
 return grid[cell.Y][cell.X]!='#' && grid[cell.Y][cell.X]!='X'
}
func validMap(run tacticsapi.Run)bool{
 if run.ID=="" || run.Owner=="" || run.MapID=="" || run.Map.ID!=run.MapID{return false}
 grid:=run.Map.Grid
 if len(grid)==0 || len(grid)>256 || len(grid[0])==0 || len(grid[0])>256{return false}
 width:=len(grid[0])
 for _,row:=range grid{
  if len(row)!=width{return false}
  for _,tile:=range []byte(row){if tile<33 || tile>126{return false}}
 }
 return true
}

// DecodeState validates a SERVER-stored, versioned run and builds a rules
// snapshot from it. Unknown schema versions/properties and client-authored
// terrain are rejected rather than producing default heroes or positions.
func DecodeState(run tacticsapi.Run)(StateV1,tacticsrules.Snapshot,error){
 var zero StateV1
 if !validMap(run) || len(run.State)==0 || len(run.State)>MaxStateBytes ||
  !json.Valid(run.State){return zero,tacticsrules.Snapshot{},ErrCorruptRun}
 var keys map[string]json.RawMessage
 if err:=json.Unmarshal(run.State,&keys);err!=nil || !present(keys,
  "version","mapId","x","y","phase","party","enemies"){
  return zero,tacticsrules.Snapshot{},ErrCorruptRun
 }
 decoder:=json.NewDecoder(bytes.NewReader(run.State))
 decoder.DisallowUnknownFields()
 var state StateV1
 if err:=decoder.Decode(&state);err!=nil{return zero,tacticsrules.Snapshot{},ErrCorruptRun}
 var trailing any
 if err:=decoder.Decode(&trailing);err!=io.EOF{
  return zero,tacticsrules.Snapshot{},ErrCorruptRun
 }
 if state.Version!=1 || state.MapID!=run.MapID ||
  len(state.Party)==0 || len(state.Party)>16 || len(state.Enemies)>256 ||
  !inside(run.Map.Grid,tacticsrules.Cell{X:state.X,Y:state.Y}){
  return zero,tacticsrules.Snapshot{},ErrCorruptRun
 }
 if !((run.Status=="active"&&(state.Phase=="explore"||state.Phase=="combat")) ||
  (run.Status=="defeated"&&state.Phase=="defeated")||
  (run.Status=="completed"&&state.Phase=="completed"&&state.Objective==BasicObjective)) {
  return zero,tacticsrules.Snapshot{},ErrCorruptRun
 }
 if state.Objective!=""&&state.Objective!=BasicObjective{return zero,tacticsrules.Snapshot{},ErrCorruptRun}
 if state.Turns<0 || state.Direction<0 || state.Direction>3 || len(state.Flags)>256{
  return zero,tacticsrules.Snapshot{},ErrCorruptRun
 }
 for key:=range state.Flags {
  if len(key)<1||len(key)>64 {
   return zero,tacticsrules.Snapshot{},ErrCorruptRun
  }
  for _,c:=range key{
   if !(c>='a'&&c<='z'||c>='A'&&c<='Z'||c>='0'&&c<='9'||c=='_'||c=='-'){
    return zero,tacticsrules.Snapshot{},ErrCorruptRun
   }
  }
 }
 if state.TurnPhase!="" && state.TurnPhase!="party" && state.TurnPhase!="enemy"{
  return zero,tacticsrules.Snapshot{},ErrCorruptRun
 }
 unique:=map[string]bool{}
 occupied:=map[tacticsrules.Cell]bool{}
 aliveParty:=0
 if state.PartyMaxHP!=nil&&len(state.PartyMaxHP)!=len(state.Party){return zero,tacticsrules.Snapshot{},ErrCorruptRun}
 for _,member:=range state.Party{
  if state.PartyMaxHP!=nil {
   cap,ok:=state.PartyMaxHP[member.ID]
   if !ok||cap<1||member.HP>cap{return zero,tacticsrules.Snapshot{},ErrCorruptRun}
  }
  if member.ID=="" || member.HP<0 || unique["party:"+member.ID]{
   return zero,tacticsrules.Snapshot{},ErrCorruptRun
  }
  unique["party:"+member.ID]=true
  if member.HP>0{aliveParty++}
  if state.Phase=="combat" && member.HP>0{
   cell,ok:=state.PartyPositions[member.ID]
   if !ok || !inside(run.Map.Grid,cell) || occupied[cell]{
    return zero,tacticsrules.Snapshot{},ErrCorruptRun
   }
   occupied[cell]=true
  }
 }
 if run.Status=="active" && aliveParty==0{return zero,tacticsrules.Snapshot{},ErrCorruptRun}
 if run.Status=="defeated" && (aliveParty!=0||state.Initiative!=nil||
  len(state.PartyPositions)!=0||len(state.EngagedEnemyIDs)!=0||
  state.TurnPhase=="enemy"){
  return zero,tacticsrules.Snapshot{},ErrCorruptRun
 }
 for _,enemy:=range state.Enemies{
  if enemy.ID=="" || enemy.HP<0 || unique["enemy:"+enemy.ID]{
   return zero,tacticsrules.Snapshot{},ErrCorruptRun
  }
  unique["enemy:"+enemy.ID]=true
  if enemy.HP>0{
   if !inside(run.Map.Grid,enemy.Cell) || occupied[enemy.Cell]{
    return zero,tacticsrules.Snapshot{},ErrCorruptRun
   }
   occupied[enemy.Cell]=true
  }
 }
 if run.Status=="completed"&&(!allDefeated(state.Enemies)||aliveParty==0||state.Initiative!=nil||
  len(state.PartyPositions)!=0||len(state.EngagedEnemyIDs)!=0||state.TurnPhase!="party"){
  return zero,tacticsrules.Snapshot{},ErrCorruptRun
 }
 var order []tacticsrules.Actor
 var cursor int
 if state.Phase=="combat"{
  if state.Initiative==nil || len(state.Initiative.Order)==0 ||
   state.Initiative.Round<1 || state.Initiative.Cursor<0 ||
   state.Initiative.Cursor>=len(state.Initiative.Order) {
   return zero,tacticsrules.Snapshot{},ErrCorruptRun
  }
  seen:=map[string]bool{}
  for _,actor:=range state.Initiative.Order{
   key:=actor.Kind+":"+actor.ID
   if (actor.Kind!="party" && actor.Kind!="enemy") ||
    !unique[key] || seen[key]{return zero,tacticsrules.Snapshot{},ErrCorruptRun}
   seen[key]=true
  }
  // Only the persisted ENGAGED subset must occur in initiative, never
  // every live enemy on the map. Full roster/slot parity is verified below
  // by the same scheduler that advances real encounters.
  order=append([]tacticsrules.Actor(nil),state.Initiative.Order...)
  cursor=state.Initiative.Cursor
 }else if state.Initiative!=nil || len(state.EngagedEnemyIDs)!=0 ||
  len(state.PartyPositions)!=0 {
  // Terminal/exploration saves cannot retain a phantom combat roster.
  return zero,tacticsrules.Snapshot{},ErrCorruptRun
 }
 board:=tacticsrules.Snapshot{
  Grid:append([]string(nil),run.Map.Grid...),
  Anchor:tacticsrules.Cell{X:state.X,Y:state.Y},
  Phase:state.Phase,TurnPhase:state.TurnPhase,
  Party:append([]tacticsrules.PartyMember(nil),state.Party...),
  PartyPositions:state.PartyPositions,
  Enemies:append([]tacticsrules.Enemy(nil),state.Enemies...),
  Initiative:order,InitiativeCursor:cursor,
 }
 if state.Phase=="combat" {
  // Match the server's real engaged-turn contract. The scheduler rejects
  // duplicate/unknown IDs, absent living party/enemy slots, enemy actors
  // outside the engagement and bad turn boundaries. No automatic repair.
  step,err:=tacticsrules.AdvanceEngagedTurn(
   board,state.Initiative.Round,state.EngagedEnemyIDs)
  if err!=nil || step.Ended {
   // Finishing the last engaged enemy must collapse combat in the SAME
   // authoritative transition, not persist a stuck empty encounter.
   return zero,tacticsrules.Snapshot{},ErrCorruptRun
  }
  // Extra party-position keys must belong to a real member. The movement
  // rules already checked live-party positions for bounds/collisions.
  for id:=range state.PartyPositions {
   if !unique["party:"+id]{
    return zero,tacticsrules.Snapshot{},ErrCorruptRun
   }
  }
 }
 return state,board,nil
}
func validNext(before,next tacticsapi.Run)error{
 if next.ID!=before.ID || next.Owner!=before.Owner ||
  next.WorldVersion!=before.WorldVersion+1 || next.MapID=="" ||
  next.Map.ID!=next.MapID || next.MapID!=before.MapID ||
  !reflect.DeepEqual(next.Map,before.Map) {
  // Neither an ordinary move nor an attack is an authorized map migration.
  // Changes to grid, title or authored revision need their own explicit
  // transition handler. Reject even a well-formed replacement terrain.
  return ErrInvalidOutcome
 }
 if next.Status!="active"&&next.Status!="defeated"&&next.Status!="completed"{return ErrInvalidOutcome}
 prior,_,err:=DecodeState(before);if err!=nil{return ErrInvalidOutcome}
 state,_,err:=DecodeState(next);if err!=nil||state.Objective!=prior.Objective||!reflect.DeepEqual(state.PartyMaxHP,prior.PartyMaxHP){return ErrInvalidOutcome}
 if next.Status=="completed"&&prior.Objective!=BasicObjective{return ErrInvalidOutcome}
 if bytes.Equal(before.State,next.State) && before.MapID==next.MapID{
  return ErrInvalidOutcome
 }
 return nil
}
func (e *Engine) Apply(ctx context.Context,run tacticsapi.Run,action tacticsapi.Action)(tacticsapi.Run,error){
 if e==nil || e.effects==nil{return tacticsapi.Run{},errors.New("Tactics effects not configured")}
 _,board,err:=DecodeState(run)
 if err!=nil{return tacticsapi.Run{},err}
 var next tacticsapi.Run
 switch action.Kind{
 case "move":
  if action.X==nil || action.Y==nil || action.EnemyID!=""{
   return tacticsapi.Run{},tacticsapi.ErrIllegalAction
  }
  decision,err:=tacticsrules.DecideMove(board,action.MemberID,
   tacticsrules.Cell{X:*action.X,Y:*action.Y})
  if err!=nil{
   if errors.Is(err,tacticsrules.ErrIllegalMove){return tacticsapi.Run{},tacticsapi.ErrIllegalAction}
   return tacticsapi.Run{},fmt.Errorf("Tactics movement state: %w",err)
  }
  next,err=e.effects.ResolveMove(ctx,run,decision)
  if err!=nil{return tacticsapi.Run{},err}
 case "attack":
  if action.EnemyID=="" || action.X!=nil || action.Y!=nil{
   return tacticsapi.Run{},tacticsapi.ErrIllegalAction
  }
  profiles,bonus,err:=e.effects.AttackProfiles(ctx,run)
  if err!=nil{return tacticsapi.Run{},err}
  decision,err:=tacticsrules.DecideAttack(tacticsrules.AttackInput{
   Board:board,Profiles:profiles,ReachBonus:bonus,
  },action.MemberID,action.EnemyID)
  if err!=nil{
   if errors.Is(err,tacticsrules.ErrIllegalMove)||errors.Is(err,tacticsrules.ErrIllegalAttack){
    return tacticsapi.Run{},tacticsapi.ErrIllegalAction
   }
   return tacticsapi.Run{},fmt.Errorf("Tactics attack state: %w",err)
  }
  next,err=e.effects.ResolveAttack(ctx,run,decision)
  if err!=nil{return tacticsapi.Run{},err}
 case "wait":
  if action.X!=nil||action.Y!=nil||action.EnemyID!=""{return tacticsapi.Run{},tacticsapi.ErrIllegalAction}
  wait,ok:=e.effects.(WaitEffects)
  if !ok{return tacticsapi.Run{},tacticsapi.ErrIllegalAction}
  next,err=wait.ResolveWait(ctx,run,action.MemberID)
  if err!=nil{return tacticsapi.Run{},err}
 default:
  return tacticsapi.Run{},tacticsapi.ErrIllegalAction
 }
 if err:=validNext(run,next);err!=nil{return tacticsapi.Run{},err}
 return next,nil
}
