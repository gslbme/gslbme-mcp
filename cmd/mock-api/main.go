// Command mock-api is a stand-in for the GSLB.me REST API v3.0, to try the
// MCP server without an account. It keeps everything in memory and must not be
// used for anything else.
package main

import (
	"flag"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gslbme/gslbme-mcp/internal/mockapi"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:9090", "address to listen on")
	zones := flag.String("zones", "example.com", "zones that exist, separated by commas")
	username := flag.String("username", "demo@example.com", "accepted username")
	password := flag.String("password", "demo", "accepted API password")
	flag.Parse()

	api := mockapi.New(*username, *password, strings.Split(*zones, ",")...)
	api.Log = func(line string) { log.Print(line) }
	log.Printf("mock GSLB.me API on http://%s/3.0, zones %s, login %s / %s", *listen, *zones, *username, *password)
	srv := &http.Server{Addr: *listen, Handler: api, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
