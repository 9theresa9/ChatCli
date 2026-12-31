// Command mailbox-lab is an isolated IPv4 loopback TLS test fixture.
// Supply temporary certificates and synthetic peer IDs. No public listener.
package main

import (
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/9theresa9/ChatCli/internal/mailbox"
)

func main() {
	path := flag.String("db", "", "temporary mailbox database")
	cert := flag.String("cert", "", "test TLS certificate")
	key := flag.String("key", "", "test TLS key")
	pair := flag.String("pair", "", "two synthetic peer IDs separated by a comma")
	addr := flag.Uint("port", 0, "loopback port")
	flag.Parse()
	ids := strings.Split(*pair, ",")
	if len(ids) != 2 || *path == "" || *cert == "" || *key == "" {
		flag.Usage()
		return
	}
	svc, e := mailbox.OpenService(*path, [][2]string{{ids[0], ids[1]}})
	if e != nil {
		log.Fatal(e)
	}
	defer svc.Close()
	ln, e := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *addr))
	if e != nil {
		log.Fatal(e)
	}
	defer ln.Close()
	server := &http.Server{Handler: svc, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13}, ReadTimeout: 20 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	fmt.Println("https://" + ln.Addr().String())
	if e = server.ServeTLS(ln, *cert, *key); e != nil {
		log.Fatal(e)
	}
}
