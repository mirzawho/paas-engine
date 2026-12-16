// The Phase 1 runtime fixture is a test image, not Operator product code.
package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"runtime"
	"time"
)

func main() {
	switch os.Getenv("MODE") {
	case "", "http":
		server := &http.Server{Addr: ":8080", ReadHeaderTimeout: 5 * time.Second, ErrorLog: log.New(io.Discard, "", 0), Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/" {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			values := make(map[string]any)
			// This fixed synthetic allowlist deliberately excludes environment scanning.
			for _, name := range []string{"PHASE1_PUBLIC", "PHASE1_SECRET", "PHASE1_BASE", "PHASE1_EMPTY", "PHASE1_NULL", "PHASE1_BIG", "PHASE1_ARRAY", "PHASE1_OBJECT", "PHASE1_FLAG", "PHASE1_DUP", "PHASE1_CHECK"} {
				value, present := os.LookupEnv(name)
				values[name] = map[string]any{"present": present, "value": value}
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Phase1-Fixture", "runtime")
			_ = json.NewEncoder(w).Encode(map[string]any{"application": "phase1-runtime", "values": values})
		})}
		if err := server.ListenAndServe(); err != nil {
			os.Exit(1)
		}
	case "exit-zero":
		os.Exit(0)
	case "exit-error":
		os.Exit(1)
	case "oom":
		// The acceptance Pod must have a 64Mi limit. Allocation is bounded to 96Mi
		// and touches each page; the test removes its own Application after observing
		// OOMKilled. This never grows an unbounded allocation in the cluster.
		memory := make([]byte, 96*1024*1024)
		for i := 0; i < len(memory); i += 4096 {
			memory[i] = 1
		}
		for {
			time.Sleep(time.Second)
			runtime.KeepAlive(memory)
		}
	default:
		os.Exit(2)
	}
}
