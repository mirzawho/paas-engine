package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	var settings Settings
	var namespaces string
	flags := flag.NewFlagSet("package", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&settings.Image, "image", "", "Operator image reference")
	flags.StringVar(&namespaces, "namespaces", "", "Comma-separated target namespaces")
	flags.BoolVar(&settings.AllNamespaces, "all-namespaces", false, "Reconcile Applications in all namespaces")
	flags.StringVar(&settings.IngressClass, "ingress-class", "", "Ingress class name")
	flags.StringVar(&settings.NetworkMode, "network-mode", "http", "Network mode")
	flags.StringVar(&settings.TraefikHTTPEntrypoint, "traefik-http-entrypoint", "web", "Traefik HTTP entrypoint")
	flags.StringVar(&settings.TraefikHTTPSEntrypoint, "traefik-https-entrypoint", "websecure", "Traefik HTTPS entrypoint")
	flags.StringVar(&settings.TraefikCertificateResolver, "traefik-certificate-resolver", "letsencrypt", "Traefik certificate resolver")
	if err := flags.Parse(os.Args[1:]); err != nil || flags.NArg() != 0 {
		return errors.New("invalid package renderer flags")
	}
	if settings.NetworkMode == "" || settings.TraefikHTTPEntrypoint == "" || settings.TraefikHTTPSEntrypoint == "" || settings.TraefikCertificateResolver == "" {
		return errors.New("network settings must not be empty")
	}
	supplied := map[string]bool{}
	flags.Visit(func(value *flag.Flag) { supplied[value.Name] = true })
	if supplied["all-namespaces"] && supplied["namespaces"] {
		return errors.New("all-namespaces and namespaces flags are mutually exclusive")
	}
	if supplied["namespaces"] {
		settings.Namespaces = strings.Split(namespaces, ",")
	}
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		return errors.New("installation input could not be read")
	}
	output, err := Render(input, settings)
	if err != nil {
		return err
	}
	if _, err := os.Stdout.Write(output); err != nil {
		return errors.New("installation output could not be written")
	}
	return nil
}
