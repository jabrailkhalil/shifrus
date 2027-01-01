package main
import("testing";"os";"strings";"net/http";"encoding/json";"time";"net/http/httptest")
func TestActualDesktop(t *testing.T){
 p:=os.Getenv("AV_BINARY")
 s:=&fileReview{picker:func(bool)(string,error){return p,nil},client:&http.Client{Transport:reviewTransport(func(req *http.Request)(*http.Response,error){t.Fatal("unexpected network request");return nil,nil})}}
 defer s.clear()
 h:=withSecurityMiddleware(s,"local","http://local","qa-only")
 if w:=reviewPost(h,`{"action":"choose"}`);w.Code==200{t.Fatal("missing app token")}
 var c fileCard
 w:=reviewPost(s,`{"action":"choose"}`)
 if json.Unmarshal(w.Body.Bytes(),&c)!=nil || c.Hash!=os.Getenv("AV_HASH") || c.Size<1000000 || c.Name!="Shifrus-preview.exe" || c.Signature=="valid"|| strings.Contains(w.Body.String(),p){t.Fatal("exe card")}
 t.Log(c.Name,c.Size,c.Hash,c.Signature)
 if !strings.Contains(reviewPost(s,`{"action":"lookup","token":"`+c.Token+`"}`).Body.String(),`"error":"key"`){t.Fatal("missing key")}
 req:=httptest.NewRequest("POST","http://local/api/privacy/review",strings.NewReader(`{"action":"choose"}`))
 req.Header.Set("Origin","http://local")
 req.Header.Set("Content-Type","application/json")
 w=httptest.NewRecorder()
 s.Lock()
 done:=make(chan struct{})
 go func(){s.ServeHTTP(w,req);close(done)}()
 select{case <-done:s.Unlock();case <-time.After(2*time.Second):s.Unlock();t.Fatal("blocking")}
 if !strings.Contains(w.Body.String(),"busy"){t.Fatal("expected busy")}
}