// Command registration renders only the public admission configuration for
// the disposable image test, using the same policy as the manager.
package main

import (
	"encoding/json"
	"log"
	"os"

	"github.com/mirzawho/paas-engine/modules/operator/internal/webhook"
	admissionv1 "k8s.io/api/admissionregistration/v1"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("Supply the public CA path")
	}
	ca, err := os.ReadFile(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	registration, err := webhook.Registration(ca)
	if err != nil {
		log.Fatal(err)
	}
	registration.APIVersion = admissionv1.SchemeGroupVersion.String()
	registration.Kind = "ValidatingWebhookConfiguration"
	if err := json.NewEncoder(os.Stdout).Encode(registration); err != nil {
		log.Fatal(err)
	}
}
