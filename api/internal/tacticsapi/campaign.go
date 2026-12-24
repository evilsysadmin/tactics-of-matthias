package tacticsapi

// Creation is a separate capability: the existing read/action handler does
// not accidentally become a campaign generator by receiving a mock loader.
import (
    "context"
    "crypto/sha256"
    "encoding/hex"
    "encoding/json"
    "errors"
    "io"
    "net/http"
    "strings"
)

type CampaignStore interface {
    Store
    // InsertNew must atomically insert a previously absent run, never upsert
    // or overwrite a run, and return false for a duplicate run ID.
    InsertNew(context.Context, string, Run) (bool, error)
}

type CampaignStarter interface {
    // Start must construct a validated initial world from private authored
    // content. No client-supplied state, map, stats or owner is accepted.
    Start(context.Context, string, string) (Run, error)
}

func NewCampaignHandler(auth Authenticator, store CampaignStore, engine Engine, starter CampaignStarter) (*Handler, error) {
    h, err := NewHandler(auth,store,engine)
    if err != nil { return nil,err }
    if starter == nil { return nil,ErrCampaignUnavailable }
    h.campaignStore=store
    h.starter=starter
    return h,nil
}

type campaignRequest struct {
    RequestID string `json:"requestId"`
}

func validRequestID(id string) bool {
    if len(id)!=32 { return false }
    for _,c:=range id {
        if !(c>='0'&&c<='9'||c>='a'&&c<='f') { return false }
    }
    return true
}

// Domain-separated and owner-bound idempotency key. A repeated request for
// the same owner never restarts, resets or creates a second campaign.
func campaignRunID(owner,requestID string) string {
    digest:=sha256.Sum256([]byte("shadowops:tactics:campaign-v1\x00"+owner+"\x00"+requestID))
    return "run-"+hex.EncodeToString(digest[:])
}

func (h *Handler) createCampaign(w http.ResponseWriter,r *http.Request) {
    if h.campaignStore==nil||h.starter==nil {problem(w,http.StatusNotFound,"Not found");return}
    if r.Method!=http.MethodPost {w.Header().Set("Allow",http.MethodPost);problem(w,http.StatusMethodNotAllowed,"Method not allowed");return}
    values:=r.Header.Values("Authorization")
    if len(values)!=1||len(values[0])>8192||!strings.HasPrefix(values[0],"Bearer ") {
        problem(w,http.StatusUnauthorized,"Not authenticated");return
    }
    token:=strings.TrimSpace(strings.TrimPrefix(values[0],"Bearer "))
    if token=="" {problem(w,http.StatusUnauthorized,"Not authenticated");return}
    owner,err:=h.auth.Authenticate(r.Context(),token)
    if errors.Is(err,ErrAuthenticationUnavailable){problem(w,http.StatusServiceUnavailable,"Identity unavailable");return}
    if err!=nil||!validID(owner){problem(w,http.StatusUnauthorized,"Not authenticated");return}
    r.Body=http.MaxBytesReader(w,r.Body,1024)
    decoder:=json.NewDecoder(r.Body)
    decoder.DisallowUnknownFields()
    var request campaignRequest
    if err:=decoder.Decode(&request);err!=nil {problem(w,http.StatusBadRequest,"Invalid campaign request");return}
    var trailing any
    if err:=decoder.Decode(&trailing);err!=io.EOF||!validRequestID(request.RequestID) {
        problem(w,http.StatusBadRequest,"Invalid campaign request");return
    }
    id:=campaignRunID(owner,request.RequestID)
    respond:=func(run Run,code int) {
        if !validRun(run)||run.Owner!=owner||run.ID!=id {
            problem(w,http.StatusServiceUnavailable,"Invalid stored Tactics run");return
        }
        response,err:=h.projectWorld(r.Context(),run)
        if err!=nil{problem(w,http.StatusServiceUnavailable,"Tactics scene unavailable");return}
        writeJSON(w,code,response)
    }
    current,found,err:=h.campaignStore.Load(r.Context(),owner,id)
    if err!=nil {problem(w,http.StatusServiceUnavailable,"Tactics storage unavailable");return}
    if found {respond(current,http.StatusOK);return}
    initial,err:=h.starter.Start(r.Context(),owner,id)
    if err!=nil||initial.ID!=id||initial.Owner!=owner||initial.WorldVersion!=0||
        initial.Status!="active"||!validRun(initial) {
        problem(w,http.StatusServiceUnavailable,"Campaign unavailable");return
    }
    response,err:=h.projectWorld(r.Context(),initial)
    if err!=nil{problem(w,http.StatusServiceUnavailable,"Tactics scene unavailable");return}
    created,err:=h.campaignStore.InsertNew(r.Context(),owner,initial)
    if err!=nil {problem(w,http.StatusServiceUnavailable,"Tactics storage unavailable");return}
    if created {writeJSON(w,http.StatusCreated,response);return}
    // Race or replay after a successful insert: only an owner-scoped
    // read of the original persisted world can satisfy the request.
    current,found,err=h.campaignStore.Load(r.Context(),owner,id)
    if err!=nil||!found {problem(w,http.StatusServiceUnavailable,"Tactics storage unavailable");return}
    respond(current,http.StatusOK)
}
