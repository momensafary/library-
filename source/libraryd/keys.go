package main

// Hardware page-turn buttons: Mesquite does not pass them to the page, so the daemon reads the kernel
// input device and writes nav.json {"seq":N,"dir":1|-1} into the WAF folder, which the page polls.
// (Same approach as the Daily Reads daemon.)

import (
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

var navSeq int64

var keyFwd = map[uint16]bool{109: true, 194: true, 108: true, 106: true}
var keyBack = map[uint16]bool{104: true, 193: true, 103: true, 105: true}

func writeNav(wafDir string, dir int) {
	seq := atomic.AddInt64(&navSeq, 1)
	b := []byte(fmt.Sprintf(`{"seq":%d,"dir":%d}`, seq, dir))
	if st, err := os.Stat(wafDir); err == nil && st.IsDir() {
		writeFileAtomic(filepath.Join(wafDir, "nav.json"), b)
	}
}

func (a *App) watchKeys(wafDir string) {
	cands := []string{"/dev/input/by-path/platform-gpio-keys-event", "/dev/input/event3"}
	if m, _ := filepath.Glob("/dev/input/by-path/*gpio*keys*-event"); len(m) > 0 {
		cands = append(m, cands...)
	}
	seen := map[string]bool{}
	for _, c := range cands {
		if seen[c] {
			continue
		}
		seen[c] = true
		go a.readKeys(c, wafDir)
	}
}

func (a *App) readKeys(dev, wafDir string) {
	logged := 0
	for {
		f, err := os.Open(dev)
		if err != nil {
			time.Sleep(10 * time.Second)
			continue
		}
		log.Printf("watching keys on %s", dev)
		buf := make([]byte, 16) // struct input_event on 32-bit ARM
		for {
			if _, err := io.ReadFull(f, buf); err != nil {
				break
			}
			typ := binary.LittleEndian.Uint16(buf[8:10])
			code := binary.LittleEndian.Uint16(buf[10:12])
			val := int32(binary.LittleEndian.Uint32(buf[12:16]))
			if typ != 1 || val != 1 {
				continue
			}
			if logged < 200 {
				logged++
				if lf, err := os.OpenFile(a.path("var", "keys.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
					fmt.Fprintf(lf, "%s %s code=%d\n", time.Now().Format("15:04:05"), dev, code)
					lf.Close()
				}
			}
			if keyFwd[code] {
				writeNav(wafDir, 1)
			} else if keyBack[code] {
				writeNav(wafDir, -1)
			}
		}
		f.Close()
		time.Sleep(3 * time.Second)
	}
}
