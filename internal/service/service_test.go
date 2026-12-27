package service

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestLoginText(t *testing.T) {
	mac := LoginText("darwin", "/Users/a & b/sidetrack", 4747)
	if err := xml.Unmarshal([]byte(mac), new(struct{})); err != nil || !strings.Contains(mac, "a &amp; b") {
		t.Fatal(err, mac)
	}
	if got := LoginText("linux", `/home/a b/50%/sidetrack`, 4747); !strings.Contains(got, `ExecStart="/home/a b/50%%/sidetrack" serve --port 4747`) {
		t.Fatal(got)
	}
	if got := LoginText("windows", `C:\Users\A B\sidetrack.exe`, 4747); !strings.HasPrefix(got, `CreateObject("WScript.Shell").Run """C:\Users\A B\sidetrack.exe"" serve --port 4747", 0, False`) {
		t.Fatal(got)
	}
}
