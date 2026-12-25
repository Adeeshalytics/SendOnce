// Command fakepay is a fake payment API whose failures can be switched on.
// It exists so that lost replies and double charges can be reproduced on demand.
package main

import (
	"log"
	"net/http"
	"time"
)

func main() {
	srv := &http.Server{
		Addr:              ":8080",
		Handler:           newServer(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Println("fakepay listening on :8080")
	log.Fatal(srv.ListenAndServe())
}
