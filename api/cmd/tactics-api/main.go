// Tactics staging-only API. Deployment ownership stays in ShadowOps Infra.
// No local auth, legacy database, fallback content or production switch.
package main

import (
 "context"
 "encoding/json"
 "errors"
 "log"
 "net/http"
 "net/url"
 "os"
 "os/signal"
 "path/filepath"
 "regexp"
 "strings"
 "syscall"
 "time"

 "github.com/evilsysadmin/tactics-of-matthias/api/internal/identityauth"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsapi"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticscatalog"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsengine"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsmongo"
 "go.mongodb.org/mongo-driver/v2/mongo"
 "go.mongodb.org/mongo-driver/v2/mongo/options"
 "go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const database="shadowops_tactics_staging"
// The image builder must bind this to the admitted source SHA.
var buildSHA string
var exactSHA=regexp.MustCompile(`^[a-f0-9]{40}$`)
var errConfig=errors.New("invalid or absent staging runtime configuration")

type config struct{
 uri,credential,content,source string
}

func strictURI(value string)bool{
 if len(value)>4096{return false}
 u,err:=url.Parse(value)
 if err!=nil||u.Scheme!="mongodb+srv"||u.User==nil||u.User.Username()==""||
   u.Port()!=""||u.Fragment!=""||u.RawPath!=""||u.Path!="/"+database||
   !strings.HasSuffix(strings.ToLower(u.Hostname()),".mongodb.net")||
   u.Hostname()!=u.Host{return false}
 password,ok:=u.User.Password();if !ok||password==""{return false}
 q,err:=url.ParseQuery(u.RawQuery);if err!=nil||q.Get("tls")!="true"{return false}
 for key,list:=range q{
  if len(list)!=1||list[0]==""{return false}
  val:=list[0]
  switch key{
  case "tls":if val!="true"{return false}
  case "authSource":if val!="admin"&&val!=database{return false}
  case "retryWrites":if val!="true"&&val!="false"{return false}
  case "w":if val!="majority"{return false}
  case "appName":if len(val)>128{return false}
  default:return false
  }
 }
 // Atlas credentials are verified against the staging database, and Atlas
 // SCRAM user authentication uses admin unless explicitly named otherwise.
 if q.Get("authSource")==""{return false}
 return true
}
func configuration(env func(string)string)(config,error){
 c:=config{uri:env("TACTICS_MONGO_URI"),credential:env("TACTICS_IDENTITY_FRESHNESS_CREDENTIAL"),
 content:env("TACTICS_CONTENT_ROOT"),source:env("TACTICS_BUILD_SHA")}
 if env("ENVIRONMENT")!="staging"||!strictURI(c.uri)||!filepath.IsAbs(c.content)||
   filepath.Clean(c.content)!=c.content||!exactSHA.MatchString(c.source){return config{},errConfig}
 if _,err:=identityauth.NewStagingVerifier("staging",c.credential);err!=nil{return config{},errConfig}
 return c,nil
}

func jsonResponse(w http.ResponseWriter,status int,data any){
 w.Header().Set("Content-Type","application/json; charset=utf-8")
 w.Header().Set("Cache-Control","no-store")
 w.Header().Set("X-Content-Type-Options","nosniff")
 w.WriteHeader(status)
 _=json.NewEncoder(w).Encode(data)
}
func runtimeHTTP(game http.Handler,source string,ping func(context.Context)error)http.Handler{
 mux:=http.NewServeMux()
 mux.Handle("/api/tactics/runs",game)
 mux.Handle("/api/tactics/runs/",game)
 mux.HandleFunc("GET /api/health",func(w http.ResponseWriter,r *http.Request){jsonResponse(w,200,map[string]bool{"ok":true})})
 mux.HandleFunc("GET /api/ready",func(w http.ResponseWriter,r *http.Request){
  ctx,cancel:=context.WithTimeout(r.Context(),2*time.Second);defer cancel()
  if ping(ctx)!=nil{jsonResponse(w,503,map[string]bool{"ok":false});return}
  jsonResponse(w,200,map[string]bool{"ok":true})
 })
 mux.HandleFunc("GET /api/release",func(w http.ResponseWriter,r *http.Request){
  jsonResponse(w,200,map[string]string{"service":"tactics-api","environment":"staging","source_sha":source})
 })
 return mux
}

func run()error{
 c,err:=configuration(os.Getenv);if err!=nil||buildSHA!=c.source{return errConfig}
 ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM);defer stop()
 startup,cancel:=context.WithTimeout(ctx,15*time.Second);defer cancel()
 catalog,err:=tacticscatalog.NewDirectory(c.content)
 if err!=nil{return errors.New("authored expedition unavailable")};defer catalog.Close()
 starter,err:=tacticsengine.NewCampaignStarter(catalog);if err!=nil{return errConfig}
 // Pure authored-content readiness proof. No user/account or run creation
 // occurs; startup cannot manufacture a world if content/rules are absent.
 sample,err:=starter.Start(startup,"00000000-0000-4000-8000-000000000001","preflight-only")
 if err!=nil{return errors.New("authored expedition failed preflight")}
 effects,err:=tacticsengine.NewBasicEffects(catalog,nil);if err!=nil{return errConfig}
 if _,_,err:=effects.AttackProfiles(startup,sample);err!=nil{return errors.New("authored combat rules failed preflight")}
 engine,err:=tacticsengine.New(effects);if err!=nil{return errConfig}
 verifier,err:=identityauth.NewStagingVerifier("staging",c.credential);if err!=nil{return errConfig}
 client,err:=mongo.Connect(options.Client().ApplyURI(c.uri).SetServerSelectionTimeout(4*time.Second).SetConnectTimeout(4*time.Second))
 if err!=nil{return errors.New("Mongo staging connection unavailable")}
 defer func(){closeCtx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel();_ = client.Disconnect(closeCtx)}()
 ping:=func(ctx context.Context)error{return client.Ping(ctx,readpref.Primary())}
 if err:=ping(startup);err!=nil{return errors.New("Mongo staging readiness unavailable")}
 store,err:=tacticsmongo.New(startup,client.Database(database),5*time.Second)
 if err!=nil{return errors.New("isolated Mongo staging store unavailable")}
 game,err:=tacticsapi.NewCampaignHandler(verifier,store,engine,starter)
 if err!=nil{return errConfig}
 if startup.Err()!=nil{return errors.New("Tactics staging startup timeout")}
 // The listener is intended only within the reviewed private container
 // network. No public routing, listener override or TLS bypass is provided.
 server:=&http.Server{Addr:":8080",Handler:runtimeHTTP(game,c.source,ping),
 ReadHeaderTimeout:5*time.Second,ReadTimeout:10*time.Second,WriteTimeout:12*time.Second,
 IdleTimeout:30*time.Second,MaxHeaderBytes:16*1024}
 done:=make(chan error,1)
 go func(){done<-server.ListenAndServe()}()
 select{
 case <-ctx.Done():
  end,cancel:=context.WithTimeout(context.Background(),8*time.Second);defer cancel()
  if err:=server.Shutdown(end);err!=nil{return errors.New("Tactics shutdown failed")}
  return nil
 case err:=<-done:
  if errors.Is(err,http.ErrServerClosed){return nil}
  return errors.New("Tactics staging listener unavailable")
 }
}
func main(){if err:=run();err!=nil{log.Print(err.Error());os.Exit(1)}}
