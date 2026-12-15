// Command artisan-payment-wage-ledger keeps a craft collective's account with
// every maker on its panel in one append-only register — advances handed over,
// material issued on credit, work received at a piece rate, deductions and
// payments sent — and reconciles those payments against the UPI, GCash or bank
// payout file the account actually produced.
//
// It answers the two questions a cooperative treasurer has: what does this
// panel still owe each artisan, and did the money we say we sent actually
// leave the account.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything in
// a plain JSON file on the same machine. It makes no outbound network
// connection of any kind: there is no telemetry, no update check, and no
// connection to any bank, wallet or payment system.
//
// A wage is a legally significant record, so the register is append-only. A
// line is never edited and never deleted; a mistake is corrected by a reversal
// that points back at the line it cancels, and the corrected figure goes in as
// a fresh line. Nothing can be dated into the future, and nothing can be
// written behind a payment that still stands.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./artisan-payment-wage-ledger-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("artisan-payment-wage-ledger: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("Artisan payment and wage ledger")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  readable  by this account only (mode 0600), and by anyone who copies the file")
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
