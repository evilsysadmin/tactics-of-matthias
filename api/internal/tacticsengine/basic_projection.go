package tacticsengine

import (
 "context"
 "errors"

 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsapi"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsrules"
)

// The browser displays these actions for the committed state, rather than
// predicting hits or initiative locally. The real Effects/revision gate
// revalidates every selected action when it arrives over HTTP.
func(e *BasicEffects)LegalActions(ctx context.Context,run tacticsapi.Run)(*tacticsapi.LegalActions,error){
 rules,state,board,err:=e.rules(ctx,run)
 if err!=nil{return nil,err}
 member:=""
 if state.Phase=="combat"{
  if state.TurnPhase!="party"||state.Initiative==nil{return nil,ErrCorruptRun}
  actor:=state.Initiative.Order[state.Initiative.Cursor]
  if actor.Kind!="party"{return nil,ErrCorruptRun}
  member=actor.ID
 }else{
  for _,hero:=range state.Party{if hero.HP>0{member=hero.ID;break}}
 }
 if member==""{return nil,ErrCorruptRun}
 moves,err:=tacticsrules.LegalMoves(board,member)
 if err!=nil{return nil,err}
 out:=&tacticsapi.LegalActions{MemberID:member,Moves:make([]tacticsapi.Action,0,len(moves)),
  Attacks:make([]tacticsapi.Action,0),Wait:state.Phase=="combat"}
 for _,move:=range moves{
  x,y:=move.To.X,move.To.Y
  out.Moves=append(out.Moves,tacticsapi.Action{Kind:"move",MemberID:member,X:&x,Y:&y})
 }
 ids:=state.EngagedEnemyIDs
 if state.Phase=="explore"{
  authored,_:=rules.encounter()
  ids,err=tacticsrules.EngagedEnemies(board,authored)
  if err!=nil{return nil,err}
 }
 profiles,bonuses,err:=e.AttackProfiles(ctx,run)
 if err!=nil{return nil,err}
 for _,enemy:=range ids{
  _,err:=tacticsrules.DecideAttack(tacticsrules.AttackInput{Board:board,Profiles:profiles,ReachBonus:bonuses},member,enemy)
  if errors.Is(err,tacticsrules.ErrIllegalAttack)||errors.Is(err,tacticsrules.ErrIllegalMove){continue}
  if err!=nil{return nil,err}
  out.Attacks=append(out.Attacks,tacticsapi.Action{Kind:"attack",MemberID:member,EnemyID:enemy})
 }
 return out,nil
}
