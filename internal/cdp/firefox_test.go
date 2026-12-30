package cdp

import (
	"bufio"
	"encoding/json"
	"net"
	"testing"
	"time"

	"shifrus/internal/geo"
)

func TestFirefoxUnavailableDoesNotKeepCoordinates(t *testing.T) {
	valid := firefoxOverrides(geo.Info{HasCoordinates: true, Lat: 0, Lon: 0, Timezone: "Europe/Berlin", Locale: "de-DE"})
	if valid[0].value == nil || valid[1].value != "Europe/Berlin" || valid[2].value != "de-DE" {
		t.Fatal(valid)
	}
	partial := firefoxOverrides(geo.Info{Timezone: "Asia/Tokyo", Lat: 52, Lon: 13})
	if partial[0].value != nil || partial[0].property != "coordinates" || partial[1].value != "Asia/Tokyo" {
		t.Fatal(partial)
	}
	lost := firefoxOverrides(geo.Info{HasCoordinates: true, Lat: 52, Lon: 13})
	if len(lost) != 1 || lost[0] != (override{"Geolocation", "coordinates", nil}) {
		t.Fatal("outage reset the browser clock or retained the last position", lost)
	}
	recovered := firefoxOverrides(geo.Info{Timezone: "Pacific/Honolulu"})
	if len(recovered) != 3 || recovered[1].value != "Pacific/Honolulu" || recovered[0].value != nil {
		t.Fatal(recovered)
	}
}

func TestFirefoxBrowserRepliesAndErrors(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	defer client.Close()
	f := &Firefox{ws: &WSConn{conn: client, reader: bufio.NewReader(client)}, connected: true}
	go func() {
		r := bufio.NewReader(server)
		for i := 1; i <= 6; i++ {
			_, _, msg, err := readFrame(r)
			if err != nil {
				return
			}
			var sent struct {
				ID     int
				Method string
				Params struct{ UserContexts []string }
			}
			if json.Unmarshal(msg, &sent) != nil || sent.ID != i || len(sent.Params.UserContexts) != 1 || sent.Params.UserContexts[0] != "default" {
				t.Errorf("unexpected BiDi request %s", msg)
				return
			}
			_, _ = server.Write(encodeFrame(1, []byte("{\"type\":\"event\",\"method\":\"other\"}"), false))
			reply := map[string]any{"type": "success", "id": i}
			if i == 2 {
				reply["type"] = "error"
				reply["error"] = "invalid argument"
			}
			b, _ := json.Marshal(reply)
			_, _ = server.Write(encodeFrame(1, b, false))
		}
	}()
	_ = server.SetDeadline(time.Now().Add(4 * time.Second))
	f.UpdateGeo(geo.Info{Timezone: "UTC"})
	if f.LastError() == "" || f.ActiveSessions() != 1 {
		t.Error("command rejection not reported")
	}
	f.UpdateGeo(geo.Info{Timezone: "Europe/London"})
	if f.LastError() != "" {
		t.Fatal(f.LastError())
	}
}
