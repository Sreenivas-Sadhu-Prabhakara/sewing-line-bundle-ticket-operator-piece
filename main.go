// Command sewing-line-bundle-ticket-operator-piece prints barcoded bundle
// tickets for a cut lot, records operators' scans against each operation as a
// bundle moves down a sewing line, and derives piece-rate earnings, live
// work-in-progress by operation, and a shift payout sheet an operator can
// check against their own coupons.
//
// It exists because coupon counting is slow, error-prone and argued about. So
// the whole tool is built around the argument:
//
//   - A bundle and operation pays ONE operator ONCE. Scan the same coupon
//     twice and the second scan says "already recorded" and is logged, not
//     paid. Scan a coupon another operator already holds and you are told who
//     holds it and when.
//   - The piece rate is snapshotted onto the scan. Revising the rate sheet
//     next Monday cannot change what was earned last Friday.
//   - Nothing is edited and nothing is deleted. A mistake is put right by
//     appending a correction that references the entry it supersedes, with a
//     reason, and earnings are worked out by replaying the register every
//     time they are asked for.
//   - A bundle scanned at step 5 with step 3 unrecorded is reported, with the
//     bundle and the gap. It is not assumed to be a skipped step and it is not
//     assumed to be a missed scan; both are possible and only a person can
//     say which.
//   - An operation with no scan is UNKNOWN, never "no work done", and an
//     operator with no scans is "nothing recorded", never "earned nought".
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and keeps everything in
// one plain JSON file on the same machine. It makes no outbound network
// connection of any kind.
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
	addr := flag.String("addr", "127.0.0.1:20615", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./sewing-line-bundle-ticket-operator-piece-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("sewing-line-bundle-ticket-operator-piece: %v", err)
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
	out.Printf("Sewing-line bundle ticket and operator piece-rate")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")
	out.Printf("  note      the data file holds operator names and wages; it is written 0600")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
