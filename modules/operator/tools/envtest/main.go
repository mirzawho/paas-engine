// Command envtest checks that the local API server and etcd can start and stop.
// It does not install the Operator or execute workloads.
package main

import (
	"fmt"
	"os"

	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

func main() {
	environment := &envtest.Environment{}
	if _, err := environment.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "envtest startup failed")
		os.Exit(1)
	}
	if err := environment.Stop(); err != nil {
		fmt.Fprintln(os.Stderr, "envtest shutdown failed")
		os.Exit(1)
	}
	fmt.Println("envtest API server and etcd started and stopped successfully")
}
