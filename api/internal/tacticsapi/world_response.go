package tacticsapi

// The action list is an authoritative read-only projection of the SAME
// versioned server world. It is not stored, sent by the browser or a substitute
// for revalidating a later action.
import "context"

type LegalActions struct {
 MemberID string `json:"memberId"`
 Moves []Action `json:"moves"`
 Attacks []Action `json:"attacks"`
 Wait bool `json:"wait"`
}
type ActionProjector interface {
 LegalActions(context.Context,Run)(*LegalActions,error)
}
type worldResponse struct {
 Source string `json:"source"`
 Run
 Legal *LegalActions `json:"legalActions,omitempty"`
}
func(h *Handler) projectWorld(ctx context.Context,run Run)(worldResponse,error){
 response:=worldResponse{Source:"remote",Run:run}
 if run.Status!="active"{return response,nil}
 projector,ok:=h.engine.(ActionProjector)
 if !ok{return response,nil}
 legal,err:=projector.LegalActions(ctx,run)
 if err!=nil{return worldResponse{},err}
 response.Legal=legal
 return response,nil
}
