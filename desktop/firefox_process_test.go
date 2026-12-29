//go:build windows || darwin

package main

import (
    "bytes"
    "context"
    "io"
    "os"
    "os/exec"
    "path/filepath"
    "testing"
    "time"
)

const firefoxTestProfile = "SHIFRUS_TEST_NATIVE_DIRECTORY"

// Use the test binary as a real separate native process with anonymous OS
// pipes. There is deliberately no command-line or environment override in
// the application and no live Firefox profile or registry key in this test.
func TestFirefoxHelperProcess(t *testing.T) {
    dir:=os.Getenv(firefoxTestProfile)
    if dir==""{return}
    if !filepath.IsAbs(dir)||!firefoxPipes(){os.Exit(2)}
    if parent:=firefoxParentPath();parent!=""{
        exe,_:=os.Executable()
        this,err:=os.Stat(exe)
        caller,e:=os.Stat(parent)
        if err!=nil||e!=nil||!os.SameFile(this,caller){os.Exit(3)}
    }
    b:=firefoxProcessFixture(dir)
    c:=&controls{historyFile:filepath.Join(dir,"privacy-undo.json")}
    b.servePort(os.Stdin,os.Stdout,func()(firefoxMode,bool){
        if !b.sessionOpen(){return firefoxMode{Quit:true},false}
        h,err:=c.load()
        if err!=nil||h.Mode==""{return firefoxMode{},false}
        return firefoxProtectionMode(h),true
    },20*time.Millisecond,firefoxPulse)
    os.Exit(0) // The Go test runner must not write "PASS" into the wire format.
}

func TestFirefoxProcessProtocol(t *testing.T){
    dir:=t.TempDir()
    b:=firefoxProcessFixture(dir)
    c:=&controls{historyFile:filepath.Join(dir,"privacy-undo.json")}
    selectMode:=func(excluded string){
        t.Helper()
        if err:=c.save(changeHistory{Version:1,Before:map[string]int{},Mode:"on",Excluded:[]string{excluded}});err!=nil{
            t.Fatal(err)
        }
    }
    selectMode("claude")
    release:=b.beginSession()
    defer release()
    if !b.sessionOpen(){t.Fatal("session did not start")}
    ctx,cancel:=context.WithTimeout(context.Background(),12*time.Second)
    defer cancel()
    exe,err:=os.Executable()
    if err!=nil{t.Fatal(err)}
    cmd:=exec.CommandContext(ctx,exe,"-test.run=^TestFirefoxHelperProcess$")
    cmd.Env=append(os.Environ(),firefoxTestProfile+"="+dir)
    in,err:=cmd.StdinPipe()
    if err!=nil{t.Fatal(err)}
    out,err:=cmd.StdoutPipe()
    if err!=nil{t.Fatal(err)}
    var stderr bytes.Buffer
    cmd.Stderr=&stderr
    if err=cmd.Start();err!=nil{t.Fatal(err)}
    defer func(){
        if cmd.ProcessState==nil{
            _=in.Close()
            cancel()
            _=cmd.Wait()
            t.Log(cmd.ProcessState,stderr.String())
        }
    }()
    exchange:=func(want firefoxMode,reply string,state firefoxAck){
        t.Helper()
        var wire bytes.Buffer
        if err:=writeFirefoxMode(&wire,want);err!=nil{t.Fatal(err)}
        actual:=make([]byte,wire.Len())
        if _,err:=io.ReadFull(out,actual);err!=nil||!bytes.Equal(actual,wire.Bytes()){
            t.Fatalf("unexpected native frame %q %v",actual,err)
        }
        if _,err:=in.Write(firefoxFrame(reply));err!=nil{t.Fatal(err)}
        deadline:=time.Now().Add(2*time.Second)
        for time.Now().Before(deadline){
            if b.acknowledged()==state{return}
            time.Sleep(10*time.Millisecond)
        }
        t.Fatalf("wanted ACK %v got %v",state,b.acknowledged())
    }
    exchange(firefoxMode{Enabled:true},`{"state":"on","claude":"off"}`,firefoxAck{"on","off"})
    selectMode("browser")
    exchange(firefoxMode{Claude:true},`{"state":"off","claude":"on"}`,firefoxAck{"off","on"})
    release()
    exchange(firefoxMode{Quit:true},`{"state":"off","claude":"off"}`,firefoxAck{})
    _=in.Close()
    if extra,e:=io.ReadAll(out);e!=nil||len(extra)>0{t.Fatal(e,string(extra))}
    if err=cmd.Wait();err!=nil{t.Fatal(err,stderr.String())}
    if b.sessionOpen(){t.Fatal("session outlived its owner")}
}
