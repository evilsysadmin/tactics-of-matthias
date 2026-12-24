package tacticsmongo

// Only compiled into the Go test binary. Runs the actual private authored
// catalog, Engine, HTTP handler and a disposable loopback Mongo. The browser
// harness simulates the protected edge's cookie exchange; no production
// listener, identity bypass, fixture world or deployment is introduced.
import (
 "bytes"
 "context"
 "errors"
 "net/http/httptest"
 "os"
 "os/exec"
 "path/filepath"
 "testing"
 "time"

 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsapi"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticscatalog"
 "github.com/evilsysadmin/tactics-of-matthias/api/internal/tacticsengine"
)

type browserIntegrationAuth struct{owner,token string}
func(a browserIntegrationAuth)Authenticate(_ context.Context,token string)(string,error){
 if token!=a.token{return "",errors.New("synthetic browser session not authorized")}
 return a.owner,nil
}

func TestProtectedBrowserAgainstAuthoredAPIAndMongo(t *testing.T){
 if os.Getenv("TACTICS_BROWSER_INTEGRATION")!="1"{t.Skip("explicit isolated browser integration only")}
 if os.Getenv("TACTICS_MONGO_INTEGRATION_URI")==""{t.Fatal("disposable Mongo required")}
 store,db,id:=dbFixture(t)
 raw:=id[3:]
 owner:=raw[:8]+"-"+raw[8:12]+"-4"+raw[13:16]+"-8"+raw[17:20]+"-"+raw[20:]
 token:="browser-fixture-"+raw
 t.Cleanup(func(){
  ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
  _,_=db.Collection(CollectionName).DeleteMany(ctx,map[string]string{"owner":owner})
 })
 root,err:=filepath.Abs("../../..");if err!=nil{t.Fatal(err)}
 catalog,err:=tacticscatalog.NewDirectory(filepath.Join(root,"content/expeditions/archivo-sellado"));if err!=nil{t.Fatal(err)}
 defer catalog.Close()
 starter,err:=tacticsengine.NewCampaignStarter(catalog);if err!=nil{t.Fatal(err)}
 effects,err:=tacticsengine.NewBasicEffects(catalog,bytes.NewReader(make([]byte,4096)));if err!=nil{t.Fatal(err)}
 engine,err:=tacticsengine.New(effects);if err!=nil{t.Fatal(err)}
 handler,err:=tacticsapi.NewCampaignHandler(browserIntegrationAuth{owner,token},store,engine,starter)
 if err!=nil{t.Fatal(err)}
 server:=httptest.NewServer(handler);defer server.Close()
 ctx,cancel:=context.WithTimeout(context.Background(),100*time.Second);defer cancel()
 cmd:=exec.CommandContext(ctx,"node","scripts/ci-browser-smoke.mjs")
 cmd.Dir=root
 cmd.Env=append(os.Environ(),"TACTICS_TEST_API_URL="+server.URL,"TACTICS_TEST_OWNER="+owner,
  "TACTICS_TEST_TOKEN="+token)
 output,err:=cmd.CombinedOutput()
 if err!=nil{t.Fatalf("real browser smoke failed: %v\n%s",err,output)}
 if !bytes.Contains(output,[]byte("TACTICS_BROWSER_MONGO_OK")){t.Fatal("browser checkpoint proof absent")}
 t.Log(string(output))
}
