// An example receiver for `ocluso log --to https://HOST:8443/`. Each device
// gets its own file, which is only ever added to. Gaps in the numbers and
// devices that went silent are printed. Keep the files where nobody can
// change them afterwards.
//
//	TOKEN=... go run . -cert cert.pem -key key.pem -dir /var/log/ocluso
package main

import (
	"bufio"
	"crypto/subtle"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

type line struct {
	Device string `json:"device"`
	Seq    int64  `json:"seq"`
}

func main() {
	addr, dir := flag.String("addr", ":8443", ""), flag.String("dir", "ocluso-logs", "")
	cert, key := flag.String("cert", "cert.pem", ""), flag.String("key", "key.pem", "")
	flag.Parse()
	want, device := "Bearer "+os.Getenv("TOKEN"), regexp.MustCompile(`^[0-9a-f]{16}$`)
	var mu sync.Mutex
	last, heard := map[string]int64{}, map[string]time.Time{}
	go func() {
		for range time.Tick(time.Hour) {
			mu.Lock()
			for d, t := range heard {
				if time.Since(t) > 72*time.Hour { // a sign of life comes once a day of use
					log.Printf("SILENT %s since %s", d, t.Format(time.DateTime))
				}
			}
			mu.Unlock()
		}
	}()
	http.HandleFunc("POST /", func(w http.ResponseWriter, r *http.Request) {
		if len(want) < 20 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(want)) != 1 {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		sc := bufio.NewScanner(http.MaxBytesReader(w, r.Body, 4<<20))
		for sc.Scan() {
			var l line
			if json.Unmarshal(sc.Bytes(), &l) != nil || !device.MatchString(l.Device) || l.Seq < 1 {
				continue // also the test message, which has no number
			}
			f, err := os.OpenFile(filepath.Join(*dir, l.Device+".ndjson"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			if err == nil {
				_, err = f.Write(append(sc.Bytes(), '\n'))
				f.Close()
			}
			if err != nil { // the laptop keeps it and tries again
				http.Error(w, "not stored", http.StatusInternalServerError)
				return
			}
			if n := last[l.Device]; n > 0 && l.Seq > n+1 {
				log.Printf("GAP %s: %d to %d are missing", l.Device, n+1, l.Seq-1)
			}
			last[l.Device], heard[l.Device] = max(last[l.Device], l.Seq), time.Now()
		}
		if sc.Err() != nil { // not all of it was read
			http.Error(w, "not stored", http.StatusBadRequest)
		}
	})
	log.Fatal(http.ListenAndServeTLS(*addr, *cert, *key, nil))
}
