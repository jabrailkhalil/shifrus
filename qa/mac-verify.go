package main
import ("debug/macho";"fmt";"os")
func main(){
 f,e:=macho.OpenFat(os.Args[1]);if e!=nil{panic(e)};defer f.Close()
 if len(f.Arches)!=2 || f.Arches[0].Cpu!=macho.CpuAmd64 || f.Arches[1].Cpu!=macho.CpuArm64{panic("arch")}
 for _,a:=range f.Arches{if a.Type!=macho.TypeExec || a.Section("__text")==nil{panic("executable")};fmt.Println(a.Cpu,a.Size,a.Align)}
}
