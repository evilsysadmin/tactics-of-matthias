package tacticsengine

// A complete bounded expedition reducer for the independent Tactics game.
// The legacy unmodified class profiles and deterministic damage formulas
// come from Chronicles, but the explicit defeat-all objective is Tactics'
// own authored first-expedition contract. No unsupported legacy content
// (equipment modifiers, abilities, patrol, paralysis, multi-strike, rewards,
// exits) is silently ignored or treated as a successful action.
import (
 "context"
 "encoding/json"
 "io"
 "math"
 "reflect"

 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsapi"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsrules"
)

const BasicObjective="defeat-all"
type BasicParty struct{
 Agility int64 `json:"agility"`
 DamageReduction int `json:"damageReduction"`
}
type BasicEnemy struct{
 Agility int64 `json:"agility"`
 Retaliation int `json:"retaliation"`
 Movement string `json:"movement"`
 Reach int `json:"reach"`
 EngageRange int `json:"engageRange"`
 RequiresLineOfSight *bool `json:"requiresLineOfSight"`
}
type BasicCombat struct{
 SchemaVersion int `json:"schemaVersion"`
 MapID string `json:"mapId"`
 MapRevision int `json:"mapRevision"`
 Objective string `json:"objective"`
 RewardPolicy string `json:"rewardPolicy"`
 Party map[string]BasicParty `json:"party"`
 Enemies map[string]BasicEnemy `json:"enemies"`
}
type BasicCatalog interface{
 ContentCatalog
 LoadBasicCombat(context.Context,string)(BasicCombat,error)
}
type BasicEffects struct{catalog BasicCatalog; entropy io.Reader}
var _ Effects=(*BasicEffects)(nil)
func NewBasicEffects(catalog BasicCatalog,entropy io.Reader)(*BasicEffects,error){
 if catalog==nil{return nil,ErrInvalidContent}
 return &BasicEffects{catalog:catalog,entropy:entropy},nil
}

type baseClass struct{profile tacticsrules.AttackProfile; damage int}
func canonicalClass(id string)(baseClass,bool){
 // Exact unmodified Tactics class profiles from src/tacticsProfiles.js.
 switch id{
 case "matthias":return baseClass{tacticsrules.AttackProfile{Pattern:"adjacent",Reach:1},2},true
 case "rook":return baseClass{tacticsrules.AttackProfile{Pattern:"orthogonal",Reach:2},2},true
 case "bishop":return baseClass{tacticsrules.AttackProfile{Pattern:"diagonal",Reach:4},2},true
 case "knight":return baseClass{tacticsrules.AttackProfile{Pattern:"line",Reach:3},1},true
 default:return baseClass{},false
 }
}
func (e *BasicEffects) rules(ctx context.Context,run tacticsapi.Run)(BasicCombat,StateV1,tacticsrules.Snapshot,error){
 var zero BasicCombat
 state,board,err:=DecodeState(run)
 if err!=nil||e==nil||e.catalog==nil||ctx.Err()!=nil||run.Status!="active"||state.Objective!=BasicObjective||allDefeated(state.Enemies){
  return zero,state,board,ErrInvalidContent
 }
 if state.Phase=="combat" && (state.Initiative==nil||
    state.Initiative.Order[state.Initiative.Cursor].Kind!=state.TurnPhase){
  return zero,state,board,ErrCorruptRun
 }
 content,err:=e.catalog.LoadMapContent(ctx,run.MapID)
 if err!=nil||content.MapID!=run.MapID||content.Revision!=run.Map.Version||!reflect.DeepEqual(content.Grid,run.Map.Grid)||
  tacticsrules.ValidateAuthoredTraps(content.Grid,content.Traps)!=nil{return zero,state,board,ErrInvalidContent}
 // A basic expedition has only floor, walls and the optional spawn label.
 // Traps are explicit server-private coordinate content, not glyph guesses.
 for _,row:=range content.Grid{for _,cell:=range row{if cell!='.'&&cell!='#'&&cell!='P'{return zero,state,board,ErrInvalidContent}}}
 rules,err:=e.catalog.LoadBasicCombat(ctx,run.MapID)
 if err!=nil||rules.SchemaVersion!=1||rules.MapID!=run.MapID||rules.MapRevision!=run.Map.Version||
  rules.Objective!=BasicObjective||rules.RewardPolicy!="none"||len(rules.Party)!=len(state.Party)||
  len(rules.Enemies)!=len(state.Enemies)||len(rules.Enemies)==0{return zero,state,board,ErrInvalidContent}
 for _,member:=range state.Party{
  stats,ok:=rules.Party[member.ID]
  if _,known:=canonicalClass(member.ID);!known||!ok||stats.Agility<0||stats.Agility>100||
   stats.DamageReduction<0||stats.DamageReduction>100{return zero,state,board,ErrInvalidContent}
 }
 for _,enemy:=range state.Enemies{
  stats,ok:=rules.Enemies[enemy.ID]
  if !ok||stats.Agility<0||stats.Agility>100||stats.Retaliation<1||stats.Retaliation>100||
   (stats.Movement!="hold"&&stats.Movement!="cardinal-chase")||stats.Reach<1||stats.Reach>16||
   stats.EngageRange<1||stats.EngageRange>64||stats.RequiresLineOfSight==nil{return zero,state,board,ErrInvalidContent}
 }
 return rules,state,board,nil
}
func (e *BasicEffects) AttackProfiles(ctx context.Context,run tacticsapi.Run)(map[string]tacticsrules.AttackProfile,map[string]int,error){
 _,state,_,err:=e.rules(ctx,run)
 if err!=nil{return nil,nil,err}
 profiles:=make(map[string]tacticsrules.AttackProfile,len(state.Party))
 for _,member:=range state.Party{class,_:=canonicalClass(member.ID);profiles[member.ID]=class.profile}
 return profiles,map[string]int{},nil
}

func (r BasicCombat) encounter()(map[string]tacticsrules.EnemyEngagement,tacticsrules.Agility){
 profiles:=map[string]tacticsrules.EnemyEngagement{}
 agility:=tacticsrules.Agility{Party:map[string]int64{},Enemies:map[string]int64{}}
 for id,p:=range r.Party{agility.Party[id]=p.Agility}
 for id,u:=range r.Enemies{
  distance:=u.EngageRange
  profiles[id]=tacticsrules.EnemyEngagement{AttackReach:u.Reach,EngageRange:&distance}
  agility.Enemies[id]=u.Agility
 }
 return profiles,agility
}
func (r BasicCombat) enemyTurns()map[string]tacticsrules.EnemyTurnProfile{
 profiles:=map[string]tacticsrules.EnemyTurnProfile{}
 for id,u:=range r.Enemies{
  profiles[id]=tacticsrules.EnemyTurnProfile{Movement:u.Movement,AttackReach:u.Reach,RequiresLineOfSight:*u.RequiresLineOfSight}
 }
 return profiles
}
func persistState(run tacticsapi.Run,state StateV1)(tacticsapi.Run,error){
 data,err:=json.Marshal(state)
 if err!=nil{return tacticsapi.Run{},ErrCorruptRun}
 run.State=data
 if _,_,err:=DecodeState(run);err!=nil{return tacticsapi.Run{},err}
 return run,nil
}
func clearCombat(state *StateV1){
 state.Initiative=nil;state.EngagedEnemyIDs=nil;state.PartyPositions=nil;state.TurnPhase="party"
}
func allDefeated(enemies []tacticsrules.Enemy)bool{
 if len(enemies)==0{return false}
 for _,unit:=range enemies{if unit.HP>0{return false}}
 return true
}
func partyDown(party []tacticsrules.PartyMember)bool{
 for _,hero:=range party{if hero.HP>0{return false}}
 return true
}
// Advance from the old authoritative order after an actual HP/position
// change. Dead selected actors no longer need a slot in the next round;
// prune both the order and the matching engaged subset together.
func afterAction(run tacticsapi.Run,state StateV1)(tacticsapi.Run,error){
 if partyDown(state.Party){
  clearCombat(&state);state.Phase="defeated";run.Status="defeated"
  return persistState(run,state)
 }
 if allDefeated(state.Enemies){
  clearCombat(&state);state.Phase="completed";run.Status="completed"
  return persistState(run,state)
 }
 board:=tacticsrules.Snapshot{Grid:run.Map.Grid,Anchor:tacticsrules.Cell{X:state.X,Y:state.Y},
  Phase:state.Phase,TurnPhase:state.TurnPhase,Party:state.Party,PartyPositions:state.PartyPositions,
  Enemies:state.Enemies,Initiative:state.Initiative.Order,InitiativeCursor:state.Initiative.Cursor}
 step,err:=tacticsrules.AdvanceEngagedTurn(board,state.Initiative.Round,state.EngagedEnemyIDs)
 if err!=nil{return tacticsapi.Run{},err}
 if step.Ended{
  clearCombat(&state);state.Phase=step.Phase
 }else{
  alive:=map[string]bool{}
  for _,unit:=range state.Enemies{if unit.HP>0{alive[unit.ID]=true}}
  kept:=make([]string,0,len(state.EngagedEnemyIDs))
  for _,id:=range state.EngagedEnemyIDs{if alive[id]{kept=append(kept,id)}}
  state.EngagedEnemyIDs=kept
  state.Initiative=&Initiative{Round:step.Round,Cursor:step.Cursor,Order:step.Order}
  state.TurnPhase=step.Next.Kind
 }
 return persistState(run,state)
}

func (e *BasicEffects) resolveEnemies(ctx context.Context,run tacticsapi.Run,rules BasicCombat)(tacticsapi.Run,error){
 profiles:=rules.enemyTurns()
 // Each iteration consumes exactly one enemy turn; the next living party
 // actor must be reached within a single traversal of the finite roster.
 for i:=0;i<=len(rules.Enemies);i++{
  if err:=ctx.Err();err!=nil{return tacticsapi.Run{},err}
  state,board,err:=DecodeState(run)
  if err!=nil{return tacticsapi.Run{},err}
  if run.Status!="active"||state.Phase!="combat"||state.TurnPhase=="party"{return run,nil}
  intent,err:=tacticsrules.DecideEnemyTurn(board,state.EngagedEnemyIDs,state.Initiative.Round,profiles)
  if err!=nil{return tacticsapi.Run{},err}
  if intent.Kind!="attack"{
   stage,err:=StageEnemyNonAttack(ctx,run,e.catalog,profiles)
   if err!=nil{return tacticsapi.Run{},err}
   run=stage.Pending
   continue
  }
  // Real deterministic non-MM3 damage: max(0, retaliation - reduction),
  // never a default miss, never an attack after moving in this actor's turn.
  found:=false
  for index,member:=range state.Party{
   if member.ID!=intent.TargetID||member.HP<1{continue}
   damage:=max(0,rules.Enemies[intent.EnemyID].Retaliation-rules.Party[member.ID].DamageReduction)
   state.Party[index].HP=max(0,member.HP-damage)
   found=true;break
  }
  if !found{return tacticsapi.Run{},ErrCorruptRun}
  run,err=afterAction(run,state)
  if err!=nil{return tacticsapi.Run{},err}
 }
 return tacticsapi.Run{},ErrInvalidOutcome
}
func (e *BasicEffects) engage(ctx context.Context,run tacticsapi.Run,rules BasicCombat)(tacticsapi.Run,error){
 profiles,agi:=rules.encounter()
 stage,err:=StageEncounterStart(ctx,run,e.catalog,profiles,agi,e.entropy)
 if err!=nil{return tacticsapi.Run{},err}
 return e.resolveEnemies(ctx,stage.Pending,rules)
}
func finishVersion(before,next tacticsapi.Run)(tacticsapi.Run,error){
 if before.WorldVersion==math.MaxInt64{return tacticsapi.Run{},ErrInvalidOutcome}
 next.WorldVersion=before.WorldVersion+1
 return next,nil
}

func (e *BasicEffects) ResolveMove(ctx context.Context,run tacticsapi.Run,decision tacticsrules.Decision)(tacticsapi.Run,error){
 rules,state,board,err:=e.rules(ctx,run)
 if err!=nil{return tacticsapi.Run{},err}
 actual,err:=tacticsrules.DecideMove(board,decision.MemberID,decision.Move.To)
 if err!=nil||actual!=decision{return tacticsapi.Run{},tacticsapi.ErrIllegalAction}
 profiles,_:=rules.encounter()
 if state.Phase=="explore"{
  ids,err:=tacticsrules.EngagedEnemies(board,profiles);if err!=nil{return tacticsapi.Run{},err}
  // Already in contact: roll initiative BEFORE committing a move, as in
  // tacticsResolvePlayerAction. No free movement in the enemy's reach.
  if len(ids)>0{next,err:=e.engage(ctx,run,rules);if err!=nil{return tacticsapi.Run{},err};return finishVersion(run,next)}
 }
 stage,err:=StageMoveEntry(ctx,run,decision,e.catalog)
 if err!=nil{return tacticsapi.Run{},err}
 next:=stage.Pending
 if next.Status!="active"{return finishVersion(run,next)}
 moved,board,err:=DecodeState(next);if err!=nil{return tacticsapi.Run{},err}
 if moved.Phase=="combat"{
  next,err=afterAction(next,moved)
  if err==nil{next,err=e.resolveEnemies(ctx,next,rules)}
 }else{
  ids,observeErr:=tacticsrules.EngagedEnemies(board,profiles);if observeErr!=nil{return tacticsapi.Run{},observeErr}
  if len(ids)>0{next,err=e.engage(ctx,next,rules)}
 }
 if err!=nil{return tacticsapi.Run{},err}
 return finishVersion(run,next)
}

func (e *BasicEffects) ResolveAttack(ctx context.Context,run tacticsapi.Run,decision tacticsrules.AttackDecision)(tacticsapi.Run,error){
 rules,state,board,err:=e.rules(ctx,run)
 if err!=nil{return tacticsapi.Run{},err}
 profiles,bonus,err:=e.AttackProfiles(ctx,run)
 if err!=nil{return tacticsapi.Run{},err}
 actual,err:=tacticsrules.DecideAttack(tacticsrules.AttackInput{Board:board,Profiles:profiles,ReachBonus:bonus},decision.MemberID,decision.EnemyID)
 if err!=nil||actual!=decision{return tacticsapi.Run{},tacticsapi.ErrIllegalAction}
 if state.Phase=="explore"{
  authored,_:=rules.encounter()
  ids,err:=tacticsrules.EngagedEnemies(board,authored)
  if err!=nil{return tacticsapi.Run{},err}
  selected:=false;for _,id:=range ids{if id==decision.EnemyID{selected=true}}
  // Only the genuinely detected target can start this basic encounter.
  // The pending ranged/forced-contact extension must never grant a free hit.
  if !selected{return tacticsapi.Run{},tacticsapi.ErrIllegalAction}
  next,err:=e.engage(ctx,run,rules);if err!=nil{return tacticsapi.Run{},err}
  return finishVersion(run,next)
 }
 // Do not attack an unengaged living enemy using an existing initiative slot.
 selected:=false;for _,id:=range state.EngagedEnemyIDs{if id==decision.EnemyID{selected=true}}
 if !selected{return tacticsapi.Run{},tacticsapi.ErrIllegalAction}
 class,ok:=canonicalClass(decision.MemberID)
 if !ok||state.Turns==math.MaxInt{return tacticsapi.Run{},ErrCorruptRun}
 found:=false
 for i,enemy:=range state.Enemies{
  if enemy.ID==decision.EnemyID&&enemy.HP>0{
   state.Enemies[i].HP=max(0,enemy.HP-class.damage);found=true;break
  }
 }
 if !found{return tacticsapi.Run{},tacticsapi.ErrIllegalAction}
 state.Turns++
 next,err:=afterAction(run,state)
 if err==nil{next,err=e.resolveEnemies(ctx,next,rules)}
 if err!=nil{return tacticsapi.Run{},err}
 return finishVersion(run,next)
}

// Waiting is an actual player initiative action, never an exploration
// shortcut or a way to skip the enemy's response.
func(e *BasicEffects)ResolveWait(ctx context.Context,run tacticsapi.Run,memberID string)(tacticsapi.Run,error){
 rules,state,_,err:=e.rules(ctx,run)
 if err!=nil{return tacticsapi.Run{},err}
 if state.Phase!="combat"||state.TurnPhase!="party"||state.Initiative==nil||
  state.Initiative.Order[state.Initiative.Cursor].ID!=memberID{return tacticsapi.Run{},tacticsapi.ErrIllegalAction}
 living:=false
 for _,member:=range state.Party{if member.ID==memberID&&member.HP>0{living=true}}
 if !living||state.Turns==math.MaxInt{return tacticsapi.Run{},tacticsapi.ErrIllegalAction}
 state.Turns++
 next,err:=afterAction(run,state)
 if err==nil{next,err=e.resolveEnemies(ctx,next,rules)}
 if err!=nil{return tacticsapi.Run{},err}
 return finishVersion(run,next)
}
