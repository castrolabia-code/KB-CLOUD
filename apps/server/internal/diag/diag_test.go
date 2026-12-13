package diag

import (
	"net"
	"strconv"
	"testing"
)

func TestPortInUseIsReported(t *testing.T) {
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	r := checkPort(port)
	if r.Status != Fail {
		t.Fatalf("port %s in use not detected: %+v", strconv.Itoa(port), r)
	}
}

func TestRunProducesReport(t *testing.T) {
	rep := Run(Options{DataDir: t.TempDir(), Port: 0, SkipPort: true})
	if len(rep.Results) < 4 {
		t.Fatalf("too few results: %+v", rep)
	}
	for _, r := range rep.Results {
		if r.ID == "" || r.Status == "" || r.Message == "" {
			t.Fatalf("incomplete result %+v", r)
		}
	}
}
