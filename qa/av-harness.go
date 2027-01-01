package main
import("testing";"strings";"fmt";"io";"os";"net/http";"net/http/httptest";"shifrus/desktop/web";"os/exec";"path/filepath";"syscall";"time")
func TestReviewHarness(t *testing.T){
 name:=filepath.Join(t.TempDir(),"Проверка.exe")
 os.WriteFile(name,[]byte("abc"),0600)
 m:=newConnectionMonitor()
 m.snapshot=func()(map[string]int,bool,error){return map[string]int{name:2},false,nil}
 count:=0
 h:=&fileReview{monitor:m,picker:func(ru bool)(string,error){return name,nil},client:&http.Client{Transport:reviewTransport(func(req *http.Request)(*http.Response,error){
 count++
 if count>1{return &http.Response{StatusCode:[]int{0,0,401,404,429}[count],Body:io.NopCloser(strings.NewReader(""))},nil}
 body:=fmt.Sprintf(`{"data":{"id":"%s","attributes":{"last_analysis_date":1700000000,"last_analysis_stats":{"malicious":2,"suspicious":1,"undetected":54}}}}`,filepath.Base(req.URL.Path))
 return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader(body))},nil
 })}}
 defer h.clear()
 mux:=http.NewServeMux()
 mux.Handle("/api/privacy/review",h)
 mux.HandleFunc("/api/privacy/observe",func(w http.ResponseWriter,r *http.Request){
   b,_:=io.ReadAll(r.Body)
   if strings.Contains(string(b),"startup"){writeJSON(w,200,map[string]any{"first":false,"items":[]startupEntry{{Name:"Sample",Change:"new",Source:"HKCU · Run"}}});return}
   r.Body=io.NopCloser(strings.NewReader(string(b)))
   m.ServeHTTP(w,r)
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
