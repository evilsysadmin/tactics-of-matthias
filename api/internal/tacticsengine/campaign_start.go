package tacticsengine

// A private, authored campaign is mandatory. This builder does not create
// default heroes, derive a map from a browser request or enable gameplay
// without the independently supplied complete Effects engine.
import (
 "context"
 "encoding/json"
 "errors"

 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsapi"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsrules"
)

type CampaignStart struct {
 MapID string
 MapRevision int
 Title string
 State json.RawMessage
}
type CampaignCatalog interface {
 ContentCatalog
 LoadCampaignStart(context.Context)(CampaignStart,error)
}
type CampaignStarter struct{catalog CampaignCatalog}
var _ tacticsapi.CampaignStarter=(*CampaignStarter)(nil)
func NewCampaignStarter(catalog CampaignCatalog)(*CampaignStarter,error){
 if catalog==nil{return nil,errors.New("private authored campaign required")}
 return &CampaignStarter{catalog:catalog},nil
}

func (s *CampaignStarter) Start(ctx context.Context,owner,id string)(tacticsapi.Run,error){
 if s==nil||s.catalog==nil||ctx.Err()!=nil{return tacticsapi.Run{},ErrInvalidContent}
 start,err:=s.catalog.LoadCampaignStart(ctx)
 if err!=nil||start.MapID==""||start.MapRevision<1||start.MapRevision>1000000||start.Title==""||
  len(start.Title)>128||len(start.State)==0||len(start.State)>MaxStateBytes{
  return tacticsapi.Run{},ErrInvalidContent
 }
 content,err:=s.catalog.LoadMapContent(ctx,start.MapID)
 if err!=nil||content.MapID!=start.MapID||content.Revision!=start.MapRevision||
  tacticsrules.ValidateAuthoredTraps(content.Grid,content.Traps)!=nil {
  return tacticsapi.Run{},ErrInvalidContent
 }
 run:=tacticsapi.Run{ID:id,Owner:owner,MapID:start.MapID,WorldVersion:0,Status:"active",
  Map:tacticsapi.Map{ID:start.MapID,Version:start.MapRevision,Title:start.Title,Grid:append([]string(nil),content.Grid...)},State:append(json.RawMessage(nil),start.State...)}
 state,_,err:=DecodeState(run)
 if err!=nil||state.Phase!="explore"||state.Turns!=0||state.Initiative!=nil||
  len(state.EngagedEnemyIDs)!=0||len(state.PartyPositions)!=0||
  (state.TurnPhase!=""&&state.TurnPhase!="party"){return tacticsapi.Run{},ErrInvalidContent}
 for _,enemy:=range state.Enemies{
  if enemy.HP>0&&enemy.Cell.X==state.X&&enemy.Cell.Y==state.Y{return tacticsapi.Run{},ErrInvalidContent}
 }
 if state.Objective==BasicObjective{
  // Never create a basic campaign whose full reducer cannot admit its
  // private map, roster or rules. No default content-based fallback.
  basic,ok:=s.catalog.(BasicCatalog)
  if !ok{return tacticsapi.Run{},ErrInvalidContent}
  effects,err:=NewBasicEffects(basic,nil)
  if err!=nil{return tacticsapi.Run{},err}
  if _,_,_,err:=effects.rules(ctx,run);err!=nil{return tacticsapi.Run{},err}
 }
 if err:=ctx.Err();err!=nil{return tacticsapi.Run{},err}
 return run,nil
}
