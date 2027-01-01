package main
import("testing";"net";"os";"net/http";"net/http/httptest";"shifrus/desktop/web";"os/exec";"syscall";"time")
func TestReviewHarness(t *testing.T){
 mux:=http.NewServeMux()
 for _,b:=range macFixture(t){
  mux.Handle("/api/"+b.family,b)
  mux.HandleFunc("/api/qa/"+b.family,func(w http.ResponseWriter,r *http.Request){
   c,s:=net.Pipe()
   go func(){defer s.Close();b.session(s,30*time.Millisecond,5*time.Second)}()
   c.SetDeadline(time.Now().Add(15*time.Second))
   var mode firefoxMode
   nativePacket(t,c,&mode)
   writeFirefoxFrame(c,map[string]string{"state":"on","claude":"on"})
   go func(){defer c.Close();var p [512]byte;c.Read(p[:]);writeFirefoxFrame(c,map[string]string{"state":"off","claude":"off"})}()
   w.WriteHeader(204)
  })
 }
 mux.HandleFunc("/api/state",func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Content-Type","application/json")
  w.Write([]byte(`{"macBridge":true,"browsers":[{"id":"chrome","name":"Chrome"},{"id":"edge","name":"Edge"},{"id":"firefox","name":"Firefox"},{"id":"brave","name":"Brave"}],"selectedBrowserId":"chrome","activeBrowsers":[]}`))
 })
 mux.HandleFunc("/api/",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)})
 mux.Handle("/",http.FileServer(http.FS(web.Assets)))
 server:=httptest.NewUnstartedServer(nil)
 host:=server.Listener.Addr().String()
 server.Config.Handler=withSecurityMiddleware(mux,host,"http://"+host,"__APP_TOKEN__")
 server.Start()
 defer server.Close()
 cmd:=exec.Command("python","-B",os.Getenv("QASCRIPT"),server.URL)
 cmd.SysProcAttr=&syscall.SysProcAttr{HideWindow:true}
 cmd.WaitDelay=time.Second
 if output,err:=cmd.CombinedOutput();err!=nil{t.Fatal(err,string(output))}else{t.Log(string(output))}
}
