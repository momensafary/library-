package main

// libraryd — the Z-Library daemon. Talks to the Z-library app API for the Z-Library KUAL page.
//
//   page -> daemon:  GET http://127.0.0.1:PORT/cmd?op=...   (fire-and-forget image beacon)
//   daemon -> page:  JSON files in <root>/data/ (status.json, settings.json, res.json, covers/...),
//                    read by the page with same-folder XHR and also served over HTTP at /data/.

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

func main() {
	root := flag.String("root", "/mnt/us/library", "install/data directory")
	port := flag.Int("port", 8744, "HTTP port on 127.0.0.1")
	fg := flag.Bool("n", false, "stay in the foreground (do not detach)")
	ping := flag.Bool("ping", false, "exit 0 if a daemon answers on the port, 1 otherwise")
	waf := flag.String("waf", "/var/local/mesquite/library", "WAF folder (nav.json for the page buttons is written here)")
	child := flag.Bool("child", false, "internal: detached child")
	send := flag.String("send", "", "send a command to the running daemon, e.g. -send op=discover")
	flag.Parse()

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	if *send != "" {
		c := http.Client{Timeout: 10 * time.Second}
		resp, err := c.Get("http://" + addr + "/api?" + *send)
		if err != nil {
			fmt.Fprintln(os.Stderr, "daemon not reachable:", err)
			os.Exit(1)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		fmt.Println(string(b))
		os.Exit(0)
	}
	if *ping {
		c := http.Client{Timeout: 3 * time.Second}
		resp, err := c.Get("http://" + addr + "/ping")
		if err != nil {
			os.Exit(1)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(b) == "pong" {
			os.Exit(0)
		}
		os.Exit(1)
	}

	// Detach: re-exec in a new session so the daemon outlives the launching shell.
	if !*fg && !*child {
		exe, _ := os.Executable()
		cmd := exec.Command(exe, "-child", "-root", *root, "-port", strconv.Itoa(*port), "-waf", *waf)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			log.Fatalf("cannot start: %v", err)
		}
		os.Exit(0)
	}

	os.MkdirAll(filepath.Join(*root, "var"), 0o755)
	if lf, err := os.OpenFile(filepath.Join(*root, "var", "libraryd.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		if st, _ := lf.Stat(); st != nil && st.Size() > 512<<10 {
			lf.Truncate(0)
		}
		log.SetOutput(lf)
	}
	log.SetFlags(log.LstdFlags)

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("listen %s: %v (already running?)", addr, err)
	}
	pid := filepath.Join(*root, "var", "libraryd.pid")
	os.WriteFile(pid, []byte(strconv.Itoa(os.Getpid())), 0o644)

	app := newApp(*root)
	app.publishAll()
	app.watchKeys(*waf)
	log.Printf("libraryd %s listening on %s, root %s", version, addr, *root)

	mux := http.NewServeMux()
	cors := func(w http.ResponseWriter) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Cache-Control", "no-store")
	}
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) { cors(w); io.WriteString(w, "pong") })
	mux.HandleFunc("/cmd", func(w http.ResponseWriter, r *http.Request) {
		cors(w)
		q := r.URL.Query()
		op := q.Get("op")
		res := app.Handle(op, q.Get)
		if op != "touch" {
			log.Printf("cmd %s -> %s", op, res) // never log the query: it can hold a password
		}
		w.Header().Set("Content-Type", "image/gif") // beacon-friendly; the body is not used
		w.Write([]byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;"))
	})
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		cors(w)
		q := r.URL.Query()
		io.WriteString(w, app.Handle(q.Get("op"), q.Get))
	})
	fs := http.StripPrefix("/data/", http.FileServer(http.Dir(app.data)))
	mux.HandleFunc("/data/", func(w http.ResponseWriter, r *http.Request) { cors(w); fs.ServeHTTP(w, r) })

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
		<-sig
		log.Printf("stopping")
		os.Remove(pid)
		os.Exit(0)
	}()
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.Serve(ln))
}
